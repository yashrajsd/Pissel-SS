package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func mockCatalog(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestProviderCatalogs(t *testing.T) {
	for _, tc := range []struct{ provider, path, first, second, want string }{
		{"openai", "/v1/models", `{"data":[{"id":"gpt-4o-mini"},{"id":"gpt-4o-mini-tts"},{"id":"o3-mini"}],"has_more":true,"last_id":"o3-mini"}`, `{"data":[{"id":"gpt-4o-mini"},{"id":"gpt-4.1-mini-2025-04-14"}]}`, "gpt-4.1-mini-2025-04-14,gpt-4o-mini"},
		{"gemini", "/v1beta/models", `{"models":[{"name":"models/gemini-2.5-flash","supportedGenerationMethods":["generateContent"]},{"name":"models/gemini-2.5-flash-image","supportedGenerationMethods":["generateContent"]}],"nextPageToken":"a+b"}`, `{"models":[{"name":"models/gemini-2.5-pro","supportedGenerationMethods":["embedContent"]}]}`, "gemini-2.5-flash"},
		{"openrouter", "/api/v1/models/user", `{"data":[{"id":"vendor/one","architecture":{"input_modalities":["text","image"],"output_modalities":["text"]}},{"id":"vendor/two","architecture":{"input_modalities":["text"],"output_modalities":["text"]}}]}`, "", "vendor/one"},
		{"ollama", "/api/tags", `{"models":[{"name":"local:4b"},{"name":"text:8b"}]}`, "", "local:4b"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: visionTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if strings.Contains(r.URL.String(), "fake") {
					t.Fatal("key leaked into URL")
				}
				bearer, google := r.Header.Get("Authorization"), r.Header.Get("x-goog-api-key")
				switch tc.provider {
				case "gemini":
					if bearer != "" || google != "fake" || calls == 2 && r.URL.Query().Get("pageToken") != "a+b" {
						t.Fatal("invalid Gemini request")
					}
				case "ollama":
					if bearer != "" || google != "" {
						t.Fatal("credential sent to local server")
					}
					if r.URL.Path == "/api/show" {
						body, _ := io.ReadAll(r.Body)
						if strings.Contains(string(body), "local:4b") {
							return mockCatalog(200, `{"capabilities":["vision","completion"]}`), nil
						}
						return mockCatalog(200, `{"capabilities":["completion"]}`), nil
					}
				default:
					if bearer != "Bearer fake" || google != "" {
						t.Fatal("wrong credential header")
					}
				}
				if r.URL.Path != tc.path || r.Method != "GET" {
					t.Fatal("unexpected catalog request")
				}
				if calls == 1 {
					return mockCatalog(200, tc.first), nil
				}
				return mockCatalog(200, tc.second), nil
			})}
			ids, err := listVisionModels(context.Background(), client, tc.provider, "fake")
			if err != nil || strings.Join(ids, ",") != tc.want {
				t.Fatal(ids, err)
			}
		})
	}
}

func TestVisionProbe(t *testing.T) {
	for _, tc := range []struct {
		code    int
		answer  string
		success bool
	}{{200, "Blue.", true}, {200, "red", false}, {401, "secret", false}, {429, "secret", false}} {
		client := &http.Client{Transport: visionTransport(func(r *http.Request) (*http.Response, error) {
			body, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || !strings.Contains(string(body), "data:image/png;base64,") || r.Header.Get("Authorization") != "Bearer fake" {
				t.Fatal("missing test image or key")
			}
			return mockCatalog(tc.code, `{"choices":[{"message":{"content":"`+tc.answer+`"}}]}`), nil
		})}
		err := testVision(context.Background(), client, "openai", "gpt-4o-mini", "fake")
		if (err == nil) != tc.success || err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatal(tc.code, err)
		}
	}
}
