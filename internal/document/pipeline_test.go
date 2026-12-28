package document_test

import (
	"context"
	"image"
	"testing"

	"github.com/yashrajsd/pissel/internal/classifier"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/layout"
	"github.com/yashrajsd/pissel/pkg/models"
)

type fixedOCR struct {
	res *models.OCRResult
}

func (f fixedOCR) Name() string { return "test-ocr" }
func (f fixedOCR) Recognize(context.Context, image.Image, document.OCROptions) (*models.OCRResult, error) {
	return f.res, nil
}

type externalSpyAI struct{ called bool }

func (e *externalSpyAI) Name() string     { return "spy-external" }
func (e *externalSpyAI) Available() bool  { return true }
func (e *externalSpyAI) IsExternal() bool { return true }
func (e *externalSpyAI) Enhance(context.Context, *models.Document, document.AIRequest) (*models.EnhancedDocument, error) {
	e.called = true
	return &models.EnhancedDocument{Provider: "spy-external", Markdown: "enhanced"}, nil
}

func TestPipeline_PreservesRawOCRAndEnforcesConsent(t *testing.T) {
	spy := &externalSpyAI{}
	p := &document.Pipeline{
		OCR: fixedOCR{res: &models.OCRResult{
			Engine:      "test-ocr",
			ImageWidth:  400,
			ImageHeight: 200,
			FullText:    "ERROR: failed",
			Lines: []models.OCRLine{
				{Text: "ERROR: failed", BBox: models.BoundingBox{X: 10, Y: 10, Width: 120, Height: 16}},
			},
		}},
		Layout:     layout.NewGeometricAnalyzer(),
		Classifier: classifier.NewRuleClassifier(),
		AI:         spy,
	}

	img := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	doc, err := p.Run(context.Background(), img, document.PipelineOptions{
		Classify: document.ClassifyOptions{DeveloperMode: true},
		EnableAI: true,
		AI:       document.AIRequest{AllowExternal: false},
	})
	if err != nil {
		t.Fatalf("pipeline failed: %v", err)
	}
	if spy.called {
		t.Fatalf("external AI must not be called without AllowExternal=true")
	}
	if doc.RawOCR == nil || doc.RawOCR.FullText != "ERROR: failed" {
		t.Fatalf("RawOCR must be preserved")
	}
	if doc.Elements[0].Type != models.ElementWarning {
		t.Fatalf("expected classified warning, got %s", doc.Elements[0].Type)
	}
	if len(doc.Metadata.Warnings) == 0 {
		t.Fatalf("expected warning explaining skipped external AI")
	}
}
