package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

func TestOpenAICompat_ExternalRequiresConsent(t *testing.T) {
	p := NewOpenAICompatProvider(OpenAICompatConfig{
		Name:     "remote",
		Endpoint: "https://api.example.com/v1/chat/completions",
		Model:    "gpt-test",
	})
	if !p.IsExternal() {
		t.Fatalf("expected remote endpoint to be marked external")
	}
	_, err := p.Enhance(context.Background(), &models.Document{}, document.AIRequest{AllowExternal: false})
	if !errors.Is(err, ErrConsentRequired) {
		t.Fatalf("expected ErrConsentRequired, got %v", err)
	}
}

func TestOpenAICompat_LocalEnhancementPreservesOriginal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]string{
						"content": `{"markdown":"# Clean Title\n\nFixed typo.","notes":["corrected 1 typo"]}`,
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	p := NewOpenAICompatProvider(OpenAICompatConfig{
		Name:     "local",
		Endpoint: srv.URL,
		Model:    "llama3",
	})
	if p.IsExternal() {
		t.Fatalf("expected localhost test server to be classified as local")
	}

	doc := &models.Document{
		Elements: []*models.Element{
			{ID: "1", Type: models.ElementHeading, Text: "C1ean Title"},
		},
	}
	enh, err := p.Enhance(context.Background(), doc, document.AIRequest{FixOCRErrors: true})
	if err != nil {
		t.Fatalf("Enhance failed: %v", err)
	}
	if doc.Elements[0].Text != "C1ean Title" {
		t.Fatalf("original element must never be overwritten")
	}
	if enh.Markdown != "# Clean Title\n\nFixed typo." || len(enh.Notes) != 1 {
		t.Fatalf("unexpected enhanced document: %+v", enh)
	}
}
