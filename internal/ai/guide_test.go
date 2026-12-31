package ai

import (
	"context"
	"image"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestGuideResponse(t *testing.T) {
	step, err := parseGuide("```json\n{\"instruction\":\"Open File\",\"box\":[3,5,40,60]}\n```")
	if err != nil || len(step.Box) != 4 || step.Instruction != "Open File" {
		t.Fatal(step, err)
	}
	for _, box := range []string{"null", "[]", "[1,2]", "[0,0,1000,1000]", "[-1,2,3,4]", "[30,20,10,10]", "[30,20,1001,33]", "[2,2,4,5],\"done\":true"} {
		step, err = parseGuide(`{"instruction":"Open File","box":` + box + "}")
		if err != nil || step.Box != nil {
			t.Fatal(box, step, err)
		}
	}
	for _, invalid := range []string{"", "no", "{}", `{"instruction":"\u0000"}`} {
		if _, err := parseGuide(invalid); err == nil {
			t.Fatal(invalid)
		}
	}
}

func TestGuideRequest(t *testing.T) {
	old := visionClient
	defer func() { visionClient = old }()
	calls := 0
	visionClient = &http.Client{Transport: visionTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		for _, s := range []string{"Export PDF", "Open File", "data:image/png"} {
			if !strings.Contains(string(body), s) {
				t.Fatal(s)
			}
		}
		if strings.Contains(string(body), "obsolete") {
			t.Fatal("long history")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"{\"instruction\":\"Exported\",\"done\":true}"}}]}`))}, nil
	})}
	cfg := ExplainConfig{false, "openai", "demo"}
	ask := func() (GuideStep, error) {
		return cfg.Guide(context.Background(), image.NewRGBA(image.Rect(0, 0, 10, 10)), "mock", "Export PDF", []string{"obsolete", "a", "b", "c", "Open File"})
	}
	if _, err := ask(); err == nil || calls != 0 {
		t.Fatal("missing consent")
	}
	cfg.Enabled = true
	if step, err := ask(); err != nil || !step.Done || calls != 1 {
		t.Fatal(step, err, calls)
	}
}
