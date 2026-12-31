package ai

import (
	"context"
	"errors"
	"image"
	"strings"
)

// Reaction is display-only. A model cannot choose a resource or action.
type Reaction struct {
	Topic string `json:"type"`
	Mood  string `json:"mood"`
}

func (r Reaction) Valid() Reaction {
	switch r.Topic {
	case "code", "study", "language", "creative":
	default:
		r.Topic = "general"
	}
	switch r.Mood {
	case "focused", "thinking", "concerned", "happy":
	default:
		r.Mood = "curious"
	}
	return r
}

const reactionPrompt = ` Append one metadata line at the very end using the format [[topic:mood]], for example [[code:focused]]. Choose topic from code, study, language, creative, general and mood from focused, thinking, concerned, happy, curious. Match the subject and tone of your answer.`

func splitReaction(answer string) (string, Reaction) {
	answer = strings.TrimSpace(answer)
	if i := strings.LastIndex(answer, "[["); i > 0 && i+4 <= len(answer) && strings.HasSuffix(answer, "]]") {
		tag := answer[i+2 : len(answer)-2]
		if topic, mood, ok := strings.Cut(tag, ":"); ok && len(tag) < 50 && !strings.ContainsAny(tag, "[]\r\n") {
			return strings.TrimSpace(answer[:i]), Reaction{strings.TrimSpace(topic), strings.TrimSpace(mood)}.Valid()
		}
	}
	return answer, Reaction{}.Valid()
}

// ExplainCompanion uses the same single provider request for text or image.
// The OCR path never sends image pixels.
func (c ExplainConfig) ExplainCompanion(ctx context.Context, img image.Image, text, key string) (string, Reaction, error) {
	if err := c.checkAccess(key); err != nil {
		return "", Reaction{}, err
	}
	var raw string
	var err error
	if img == nil {
		if strings.TrimSpace(text) == "" {
			return "", Reaction{}, errors.New("no text detected")
		}
		raw, err = c.chatRequest(ctx, visionClient, key, ocrExplanation+reactionPrompt, text)
	} else {
		raw, err = c.sendImage(ctx, visionClient, img, key, imageExplanation+reactionPrompt, "What does this region show?")
	}
	if err != nil {
		return "", Reaction{}, err
	}
	answer, reaction := splitReaction(raw)
	return answer, reaction, nil
}
