// Package speech provides one cancellable, offline read-aloud session per app.
package speech

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

type Voice struct{ Name, Language string }
type Source func() (string, error)
type Options struct {
	Voice, Language string
	GPU             bool
	Adapter         int
	Fallback        func()
}
type Status struct {
	ID     uint64
	Active bool
	Error  string
}
type Player struct {
	mu     sync.Mutex
	worker sync.Mutex
	status Status
	cancel context.CancelFunc
}

func Text(text string) Source {
	return func() (string, error) {
		if text == "" {
			return "", io.EOF
		}
		part := text
		text = ""
		return part, nil
	}
}

func (p *Player) Status() Status { p.mu.Lock(); defer p.mu.Unlock(); return p.status }
func (p *Player) Stop(id uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil && id == p.status.ID {
		p.cancel()
		p.status.Active = false
	}
}
func (p *Player) Start(source Source, opt Options) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	id := p.status.ID + 1
	p.status = Status{ID: id, Active: true}
	go func() {
		p.worker.Lock()
		defer p.worker.Unlock()
		if ctx.Err() != nil {
			return
		}
		err := speak(ctx, source, opt)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.status.ID != id {
			return
		}
		p.status.Active = false
		if err != nil && ctx.Err() == nil {
			p.status.Error = err.Error()
		}
		cancel()
		p.cancel = nil
	}()
	return id
}

// Scan at most one utterance. Prefer complete sentences and never split UTF-8.
const chunkLimit = 280

func split(s string, limit, goal int) (string, string) {
	s = strings.TrimLeftFunc(s, unicode.IsSpace)
	end, word, sentence, count := 0, 0, 0, 0
	for i, r := range s {
		if count == limit {
			break
		}
		count++
		end = i + utf8.RuneLen(r)
		if unicode.IsSpace(r) {
			word = i
		}
		if strings.ContainsRune(".!?\n。！？।", r) && (r != '.' || end == len(s) || s[end] <= 32) {
			sentence = end
		}
		if sentence == end && count >= goal {
			break
		}
	}
	if end >= len(s) {
		return s, ""
	}
	if sentence > 0 {
		end = sentence
	} else if word > 0 {
		end = word
	}
	return strings.TrimSpace(s[:end]), s[end:]
}
func stream(ctx context.Context, source Source, emit func(string) error) error {
	return passages(ctx, source, emit, false)
}
func passages(ctx context.Context, source Source, emit func(string) error, neural bool) error {
	spoken := false
	for ctx.Err() == nil {
		s, err := source()
		if err == io.EOF {
			if !spoken {
				return errors.New("no text to read")
			}
			return nil
		}
		if err != nil {
			return err
		}
		for len(s) > 0 {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			limit, goal := chunkLimit, 150
			if neural {
				limit, goal = 145, 65
				if !spoken {
					limit, goal = 78, 24
				}
			}
			part, rest := split(s, limit, goal)
			s = rest
			if part == "" {
				continue
			}
			part = strings.NewReplacer("**", "", "`", "", "# ", "", "|", ", ", "\x00", " ").Replace(part)
			if err = emit(part); err != nil {
				return err
			}
			spoken = true
		}
	}
	return ctx.Err()
}

func preferred(voices []Voice, opt Options, text string) int {
	lang := strings.ToLower(strings.TrimSpace(opt.Language))
	if code := map[string]string{"english": "en", "hindi": "hi", "french": "fr", "german": "de", "spanish": "es", "italian": "it", "portuguese": "pt", "chinese (simplified)": "zh-cn", "chinese (traditional)": "zh-tw", "russian": "ru", "japanese": "ja", "korean": "ko", "arabic": "ar", "bengali": "bn", "dutch": "nl", "indonesian": "id", "kannada": "kn", "marathi": "mr", "tamil": "ta", "telugu": "te", "turkish": "tr", "ukrainian": "uk", "urdu": "ur", "vietnamese": "vi", "thai": "th"}[lang]; code != "" {
		lang = code
	}
	if lang == "" {
		for _, r := range text {
			switch {
			case unicode.In(r, unicode.Hiragana, unicode.Katakana):
				lang = "ja"
			case unicode.Is(unicode.Han, r):
				lang = "zh"
			case unicode.Is(unicode.Hangul, r):
				lang = "ko"
			case unicode.Is(unicode.Cyrillic, r):
				lang = "ru"
			case unicode.Is(unicode.Arabic, r):
				lang = "ar"
			case unicode.Is(unicode.Devanagari, r):
				lang = "hi"
			case unicode.Is(unicode.Thai, r):
				lang = "th"
			}
			if lang != "" && lang != "zh" {
				break
			}
		}
	}
	best, score := -1, 0
	for i, v := range voices {
		code := strings.ToLower(v.Language)
		n := 0
		if lang != "" {
			if code == lang {
				n = 40
			} else if strings.Split(code, "-")[0] == strings.Split(lang, "-")[0] {
				n = 20
			}
		}
		if v.Name == opt.Voice {
			n += 10
		}
		if n > score {
			best, score = i, n
		}
	}
	return best
}
