package ai

import (
	"context"
	"github.com/yashrajsd/pissel/internal/notebook"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOCRInputNeverAttachesImage(t *testing.T) {
	old := visionClient
	defer func() { visionClient = old }()
	var calls int
	visionClient = &http.Client{Transport: visionTransport(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		body := string(data)
		calls++
		if strings.Contains(body, "image_url") || strings.Contains(body, "data:image") || calls <= 3 && !strings.Contains(body, "OCR sample") {
			t.Fatal("unexpected provider payload", calls)
		}
		switch calls {
		case 1, 2:
			return mockCatalog(200, `{"choices":[{"message":{"content":"Explanation"}}]}`), nil
		case 3:
			return mockCatalog(200, `{"choices":[{"message":{"content":"{\"relevant\":true,\"evidence\":\"attention\"}"}}]}`), nil
		default:
			return mockCatalog(200, `{"choices":[{"message":{"content":"{\"relevant\":true,\"title\":\"Keys\",\"summary\":\"attention\",\"markdown\":\"## Keys\"}"}}]}`), nil
		}
	})}
	cfg := ExplainConfig{Provider: "ollama", Enabled: true, Model: "mock"}
	ctx := context.Background()
	if _, err := cfg.ExplainText(ctx, " ", ""); err == nil {
		t.Fatal("empty OCR sent")
	}
	if _, err := cfg.ExplainText(ctx, "OCR sample", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.DebugText(ctx, "OCR sample", ""); err != nil {
		t.Fatal(err)
	}
	store := notebook.New(t.TempDir())
	b, err := store.SaveBook("", "LLMs", "Learn attention")
	if err != nil {
		t.Fatal(err)
	}
	n, err := cfg.StudyText(ctx, "OCR sample", "", b, store, "summarizer")
	if err != nil || calls != 4 || n.Title != "Keys" {
		t.Fatal(err, calls, n)
	}
}
