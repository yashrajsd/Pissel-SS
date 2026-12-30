package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestModelPrice(t *testing.T) {
	for _, tc := range []struct{ provider, id, raw, want string }{
		{"openrouter", "a:free", "{}", "free"},
		{"openrouter", "a", `{"pricing":{"prompt":"0.0","completion":0}}`, "free"},
		{"openrouter", "a", `{"pricing":{"prompt":"0","completion":"0","image":"0.001"}}`, "paid"},
		{"openrouter", "a:free", `{"pricing":{"request":"0.001"}}`, "paid"},
		{"openrouter", "a", `{"pricing":{"prompt":"0"}}`, "unknown"},
		{"openrouter", "a", `{"pricing":{"prompt":"-1","completion":"0"}}`, "unknown"},
		{"gemini", "gemini-3.1-pro-preview", "{}", "paid"},
		{"gemini", "gemini-3.1-flash-lite", "{}", "tier"},
		{"gemini", "gemini-flash-latest", "{}", "unknown"},
		{"openai", "gpt-4.1", "{}", "paid"},
		{"ollama", "local:7b", "{}", "local"},
		{"ollama", "model:cloud", "{}", "unknown"},
	} {
		var m catalogModel
		if err := json.Unmarshal([]byte(tc.raw), &m); err != nil {
			t.Fatal(err)
		}
		if got := modelPrice(tc.provider, tc.id, m); got != tc.want {
			t.Errorf("%+v got %s", tc, got)
		}
	}
}
func TestCatalogInfo(t *testing.T) {
	info := map[string]ModelInfo{}
	client := &http.Client{Transport: visionTransport(func(r *http.Request) (*http.Response, error) {
		return mockCatalog(200, `{"data":[{"id":"vision","architecture":{"input_modalities":["image"],"output_modalities":["text"]},"pricing":{"prompt":"0","completion":"0"},"context_length":16000},{"id":"text-only:free"}]}`), nil
	})}
	ids, err := catalogIDs(context.Background(), client, "openrouter", "fake", info)
	if err != nil || len(ids) != 1 || len(info) != 1 || info["vision"].Context != 16000 || info["vision"].Price != "free" {
		t.Fatal(err, ids, info)
	}
}
