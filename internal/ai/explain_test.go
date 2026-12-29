package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

type visionTransport func(*http.Request) (*http.Response, error)

func (f visionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestVisionRequests(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 7, 9))
	for provider, url := range visionURLs {
		t.Run(provider, func(t *testing.T) {
			c := ExplainConfig{true, provider, "test-model"}
			client := &http.Client{Transport: visionTransport(func(req *http.Request) (*http.Response, error) {
				expected := "Bearer fake"
				if provider == "ollama" {
					expected = ""
				}
				if req.URL.String() != url || req.Header.Get("Authorization") != expected || req.Method != "POST" {
					t.Fatal("provider or authentication mismatch")
				}
				var data struct {
					Model    string
					Messages []struct{ Content json.RawMessage }
				}
				if err := json.NewDecoder(req.Body).Decode(&data); err != nil || len(data.Messages) != 2 || data.Model != c.Model {
					t.Fatal("invalid payload")
				}
				var parts []struct {
					Image struct{ URL string } `json:"image_url"`
				}
				if err := json.Unmarshal(data.Messages[1].Content, &parts); err != nil || len(parts) != 2 {
					t.Fatal("missing image")
				}
				src := strings.TrimPrefix(parts[1].Image.URL, "data:image/png;base64,")
				decoded, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(src)))
				if err != nil || decoded.Bounds() != img.Bounds() {
					t.Fatal("incorrect image")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{\"choices\":[{\"message\":{\"content\":\" Answer \"}}]}"))}, nil
			})}
			got, err := c.request(context.Background(), client, img, "fake")
			if err != nil || got != "Answer" {
				t.Fatal(got, err)
			}
		})
	}
}

func TestVisionConsentAndErrors(t *testing.T) {
	c := ExplainConfig{false, "openai", "test"}
	if _, err := c.Explain(context.Background(), nil, ""); err != ErrConsentRequired {
		t.Fatal(err)
	}
	c.Enabled = true
	if _, err := c.Explain(context.Background(), nil, ""); err == nil {
		t.Fatal("missing key accepted")
	}
	client := &http.Client{Transport: visionTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("private"))}, nil
	})}
	if _, err := c.request(context.Background(), client, image.NewNRGBA(image.Rect(0, 0, 2, 2)), "fake"); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
}
