package ai

import (
	"context"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestTranslatorInputs(t *testing.T) {
	old := visionClient
	defer func() { visionClient = old }()
	reply := `[{"text":"Bonjour","box":[10,20,400,80]}]`
	pixels := false
	visionClient = &http.Client{Transport: visionTransport(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		payload := string(data)
		if !strings.Contains(payload, "French") || strings.Contains(payload, "image_url") != pixels || strings.Contains(payload, "Hello") == pixels {
			t.Fatal("incorrect input")
		}
		content, _ := json.Marshal(reply)
		return mockCatalog(200, `{"choices":[{"message":{"content":`+string(content)+`}}]}`), nil
	})}
	cfg := ExplainConfig{Provider: "ollama", Enabled: true, Model: "mock"}
	ctx := context.Background()
	lines := []string{"Hello"}
	output, err := cfg.Translate(ctx, nil, lines, "French", "")
	if err != nil || len(output) != 1 || output[0].Text != "Bonjour" || output[0].Box != [4]int{} {
		t.Fatal(output, err)
	}
	if _, err := cfg.Translate(ctx, nil, []string{"Hello", "World"}, "French", ""); err == nil {
		t.Fatal("missing row accepted")
	}
	pixels = true
	img := image.NewRGBA(image.Rect(0, 0, 30, 10))
	output, err = cfg.Translate(ctx, img, nil, "French", "")
	if err != nil || len(output) != 1 || output[0].Box != [4]int{10, 20, 400, 80} {
		t.Fatal(output, err)
	}
	reply = `[{"text":"Bonjour","box":[0,0,1020,40]}]`
	output, err = cfg.Translate(ctx, img, nil, "French", "")
	if err != nil || len(output) != 1 || output[0].Box != [4]int{} {
		t.Fatal(output, err)
	}
	reply = "invalid"
	if _, err = cfg.Translate(ctx, img, nil, "French", ""); err == nil {
		t.Fatal("invalid response accepted")
	}
	cfg.Enabled = false
	if _, err = cfg.Translate(ctx, img, nil, "French", ""); err != ErrConsentRequired {
		t.Fatal(err)
	}
}
