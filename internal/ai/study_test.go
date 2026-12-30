package ai

import (
	"context"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yashrajsd/pissel/internal/notebook"
)

func TestStudyGate(t *testing.T) {
	store := notebook.New(t.TempDir())
	b, err := store.SaveBook("", "Language models", "Learn attention")
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Put(b, notebook.Note{Title: "Transformers", Summary: "Prior summary", Markdown: "Never upload the whole notebook"})
	if err != nil {
		t.Fatal(err)
	}
	b, _, _, err = store.Read(b.ID, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	cfg := ExplainConfig{Enabled: true, Provider: "ollama", Model: "mock"}
	old := visionClient
	defer func() { visionClient = old }()
	for _, tc := range []struct {
		first, second string
		success       bool
	}{
		{`{"relevant":false}`, "", false},
		{"malformed", "", false},
		{`{"relevant":true,"evidence":"attention"}`, `{"relevant":false}`, false},
		{`{"relevant":true,"evidence":"attention"}`, `{"relevant":true,"continuation":true,"title":"Keys","summary":"attention","markdown":"## Keys"}`, true},
	} {
		calls := 0
		visionClient = &http.Client{Transport: visionTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			data, _ := io.ReadAll(r.Body)
			text := string(data)
			if !strings.Contains(text, b.Goal) || strings.Contains(text, "Never upload") {
				t.Fatal("bad scope")
			}
			answer := tc.first
			if calls == 2 {
				answer = tc.second
				if !strings.Contains(text, "Current section: Transformers") || !strings.Contains(text, "Prior summary") || strings.Contains(text, "data:image") {
					t.Fatal("bad context")
				}
			} else if !strings.Contains(text, "data:image") || strings.Contains(text, "Prior summary") {
				t.Fatal("bad gate")
			}
			raw, _ := json.Marshal(answer)
			return mockCatalog(200, `{"choices":[{"message":{"content":`+string(raw)+`}}]}`), nil
		})}
		n, err := cfg.Study(context.Background(), image.NewRGBA(image.Rect(0, 0, 2, 2)), "", b, store, "summarizer")
		if (err == nil) != tc.success || (calls == 1) != (tc.second == "") || tc.success && (n.Title != "Keys" || !n.Continuation) {
			t.Fatal(tc, err, calls)
		}
	}
}

func TestStudyInstructions(t *testing.T) {
	for mode, want := range map[string]string{"summarizer": "central takeaway", "learning": "Recall questions", "developer": "verification step"} {
		_, prompt := studyInstructions(mode)
		if !strings.Contains(prompt, want) || !strings.Contains(prompt, "Reject unrelated") || (mode != "summarizer" && !strings.Contains(prompt, "flowchart")) {
			t.Fatal(mode)
		}
	}
}
