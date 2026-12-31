package ai

import (
	"context"
	"image"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCompanionResponses(t *testing.T) {
	old := visionClient
	defer func() { visionClient = old }()
	calls := 0
	visionClient = &http.Client{Transport: visionTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		data, _ := io.ReadAll(r.Body)
		if strings.Contains(string(data), "image_url") != (calls == 2) || !strings.Contains(string(data), "[[topic:mood]]") {
			t.Fatal("unexpected payload")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"Study this.\n[[study:thinking]]"}}]}`))}, nil
	})}
	cfg := ExplainConfig{true, "openai", "mock"}
	for _, img := range []image.Image{nil, image.NewRGBA(image.Rect(0, 0, 4, 4))} {
		answer, r, err := cfg.ExplainCompanion(context.Background(), img, "OCR sample", "mock")
		if err != nil || answer != "Study this." || r.Topic != "study" || r.Mood != "thinking" {
			t.Fatal(answer, r, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	step, err := parseGuide(`{"instruction":"Open your editor","type":"code","mood":"focused"}`)
	if err != nil || step.Topic != "code" || step.Mood != "focused" {
		t.Fatal(step, err)
	}
	for _, raw := range []string{"plain", "[[[", "plain\n[[unknown:bad]]"} {
		_, r := splitReaction(raw)
		if r.Topic != "general" || r.Mood != "curious" {
			t.Fatal(raw, r)
		}
	}
}
