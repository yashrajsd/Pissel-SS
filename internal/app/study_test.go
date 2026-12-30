package app

import (
	"context"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
	"image"
	"path/filepath"
	"testing"

	"github.com/yashrajsd/pissel/internal/notebook"
)

func TestPendingStudy(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 3))
	s := &Service{Books: notebook.New(t.TempDir()), history: []*CaptureRecord{{ID: "ss", Image: img}}}
	b, err := s.Books.SaveBook("", "LLMs", "Study attention")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.StudyFromHistory("ss"); err != nil {
		t.Fatal(err)
	}
	st := s.StudyStatus()
	if st.Active != "" || st.Pending == "" || s.StudyPreview(st.Pending) != img {
		t.Fatal("no pending screenshot")
	}
	if s.StudyFromHistory("ss") == nil || s.DiscardStudy("wrong") == nil || s.StudyPreview("wrong") != nil {
		t.Fatal("pending capture protection")
	}
	if err = s.GenerateStudy(context.Background(), b.ID, st.Pending, inputOCR); err == nil {
		t.Fatal("missing consent")
	}
	if s.StudyPreview(st.Pending) != nil {
		t.Fatal("screenshot retained")
	}
	if err = s.PinBook(b.ID); err != nil || s.StudyStatus().Active != b.ID {
		t.Fatal("missing shortcut target")
	}
	s.cfg.Explain.Provider = "different"
	if s.StudyStatus().Active != "" {
		t.Fatal("reused opt-in on provider change")
	}
}

func TestInputPreference(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.CaptureInput != inputAsk {
		t.Fatal("unexpected default")
	}
	for _, mode := range []string{"", "invalid", inputOCR, inputImage} {
		cfg.CaptureInput = mode
		path := filepath.Join(t.TempDir(), "cfg.json")
		if err := SaveConfig(path, cfg); err != nil {
			t.Fatal(err)
		}
		got, err := LoadConfig(path)
		if mode == "" || mode == "invalid" {
			mode = inputAsk
		}
		if err != nil || got.CaptureInput != mode {
			t.Fatal(err, got.CaptureInput)
		}
	}
	if _, err := recognizedText(&models.OCRResult{}); err == nil {
		t.Fatal("accepted empty OCR")
	}
	text, err := recognizedText(&models.OCRResult{Lines: []models.OCRLine{{Text: "a"}, {Text: "b"}}})
	if err != nil || text != "a\nb" {
		t.Fatal(text, err)
	}
}

func TestGlobalNoteMode(t *testing.T) {
	s := &Service{cfg: DefaultConfig(), cfgPath: filepath.Join(t.TempDir(), "config.json")}
	if s.Config().NoteMode != "summarizer" {
		t.Fatal("wrong default")
	}
	for _, mode := range []string{"learning", "developer", "summarizer"} {
		if err := s.SetNoteMode(mode); err != nil {
			t.Fatal(err)
		}
		c, err := LoadConfig(s.cfgPath)
		if err != nil || c.NoteMode != mode || c.DeveloperMode != s.cfg.DeveloperMode {
			t.Fatal("mode not persisted", err)
		}
	}
	if s.SetNoteMode("invalid") == nil {
		t.Fatal("accepted invalid mode")
	}
}

func TestLocalStudyWithoutAI(t *testing.T) {
	const text = "Attention and context\n   keep indent <tag> & **literal**"
	s := &Service{Books: notebook.New(t.TempDir()), history: []*CaptureRecord{{ID: "local", Image: image.NewRGBA(image.Rect(0, 0, 3, 3)), PlainText: text}}}
	b, err := s.Books.SaveBook("", "Language models", "Learn attention")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Books.Put(b, notebook.Note{Title: "Previous", Markdown: "Some earlier content", Summary: "Earlier"}); err != nil {
		t.Fatal(err)
	}
	if err = s.StudyFromHistory("local"); err != nil {
		t.Fatal(err)
	}
	token := s.StudyStatus().Pending
	if err = s.GenerateStudy(context.Background(), b.ID, token, inputLocal); err != nil {
		t.Fatal(err)
	}
	if s.StudyStatus().Pending != "" {
		t.Fatal("pending capture not cleared")
	}
	b, notes, _, err := s.Books.Read(b.ID, "", 0, 10)
	if err != nil || len(notes) != 2 || notes[1].Markdown != text || !notes[1].LocalOnly {
		t.Fatal(notes, err)
	}
	notes[1].LocalOnly = false
	if _, err = s.Books.Put(b, notes[1]); err != nil {
		t.Fatal(err)
	}
	b, _, _, err = s.Books.Read(b.ID, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := s.Books.Context(b, "attention")
	if err != nil || len(lines) != 1 || lines[0] != "Current section: Previous | Latest entry: Previous — Earlier" {
		t.Fatal(lines, err)
	}
}

type studyOCR struct{}

func (studyOCR) Name() string { return "local test" }
func (studyOCR) Recognize(context.Context, image.Image, document.OCROptions) (*models.OCRResult, error) {
	return &models.OCRResult{FullText: "First line\nSecond line"}, nil
}

func TestFreshLocalStudy(t *testing.T) {
	s := &Service{Books: notebook.New(t.TempDir()), pipeline: &document.Pipeline{OCR: studyOCR{}}}
	b, err := s.Books.SaveBook("", "Samples", "Test")
	if err != nil {
		t.Fatal(err)
	}
	token := s.queueStudy(document.CaptureResult{Image: image.NewRGBA(image.Rect(0, 0, 10, 10))}, inputLocal, false, "")
	if err = s.GenerateStudy(context.Background(), b.ID, token, ""); err != nil {
		t.Fatal(err)
	}
	_, notes, _, err := s.Books.Read(b.ID, "", 0, 10)
	if err != nil || len(notes) != 1 || notes[0].Markdown != "First line\nSecond line" || !notes[0].LocalOnly {
		t.Fatal(notes, err)
	}
}
