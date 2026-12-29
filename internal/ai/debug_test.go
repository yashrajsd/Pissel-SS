package ai

import (
	"context"
	"encoding/json"
	"image"
	"net/http"
	"strings"
	"testing"
)

func TestDebugHandoff(t *testing.T) {
	cfg := ExplainConfig{Provider: "openai", Model: "vision"}
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	calls := 0
	client := &http.Client{Transport: visionTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var body struct {
			Messages []struct{ Content json.RawMessage }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 2 {
			t.Fatal("invalid payload")
		}
		for _, heading := range []string{"Evidence", "Likely root cause", "Suggested fix", "Verification", "untrusted"} {
			if !strings.Contains(string(body.Messages[0].Content), heading) {
				t.Fatal(heading)
			}
		}
		if !strings.Contains(string(body.Messages[1].Content), "data:image/png;base64,") {
			t.Fatal("missing selection")
		}
		return mockCatalog(200, "{\"choices\":[{\"message\":{\"content\":\"Evidence\\nKeyError in app.py:24\\npassword=sample-secret\\nBearer xyz.123\\nSuggested fix\\nCheck key before lookup\"}}]}"), nil
	})}
	if _, err := cfg.debug(context.Background(), client, img, "fake"); err != ErrConsentRequired {
		t.Fatal(err)
	}
	cfg.Enabled = true
	if _, err := cfg.debug(context.Background(), client, img, ""); err == nil {
		t.Fatal("accepted missing key")
	}
	report, err := cfg.debug(context.Background(), client, img, "fake")
	if err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	prompt := DebugPrompt(report)
	if strings.Contains(prompt, "sample-secret") || strings.Contains(prompt, "xyz.123") || strings.Contains(prompt, "data:image") || !strings.Contains(prompt, "> KeyError in app.py:24") || !strings.Contains(prompt, "regression test") {
		t.Fatal("invalid prompt")
	}
}
