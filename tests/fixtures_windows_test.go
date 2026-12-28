//go:build windows

package tests

import (
	"context"
	"encoding/json"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yashrajsd/pissel/internal/classifier"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/export"
	"github.com/yashrajsd/pissel/internal/layout"
	"github.com/yashrajsd/pissel/internal/ocr"
	"github.com/yashrajsd/pissel/pkg/models"
)

func loadFixture(t *testing.T, name string) image.Image {
	t.Helper()
	path := filepath.Join("fixtures", name)
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("fixture %s missing (run scripts/generate_fixtures.ps1): %v", name, err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
	return img
}

func TestFixturePipeline_EndToEnd(t *testing.T) {
	pipe := &document.Pipeline{
		OCR:        ocr.NewWindowsOCREngine(),
		Layout:     layout.NewGeometricAnalyzer(),
		Classifier: classifier.NewRuleClassifier(),
	}
	mdExp := export.NewMarkdownExporter()
	jsExp := export.NewJSONExporter()

	cases := []struct {
		file    string
		devMode bool
		wantAny []string
	}{
		{"documentation.png", false, []string{"Getting Started", "Pixel to Structure"}},
		{"two_column.png", false, []string{"Column one", "Column two"}},
		{"code_go.png", true, []string{"package main", "func"}},
		{"terminal.png", true, []string{"go test", "go build"}},
		{"table.png", false, []string{"Gateway", "8080", "Worker"}},
		{"error_message.png", true, []string{"ERROR", "connection refused"}},
		{"mixed_content.png", true, []string{"Deployment Checklist", "WARNING"}},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			img := loadFixture(t, tc.file)
			doc, err := pipe.Run(context.Background(), img, document.PipelineOptions{
				OCR: document.OCROptions{
					Language:   "en-US",
					Preprocess: document.DefaultPreprocessOptions(),
				},
				Classify: document.ClassifyOptions{DeveloperMode: tc.devMode},
			})
			if err != nil {
				t.Fatalf("pipeline failed on %s: %v", tc.file, err)
			}
			mdBytes, err := mdExp.Export(doc)
			if err != nil {
				t.Fatalf("markdown export failed: %v", err)
			}
			jsBytes, err := jsExp.Export(doc)
			if err != nil {
				t.Fatalf("json export failed: %v", err)
			}
			var decoded models.Document
			if err := json.Unmarshal(jsBytes, &decoded); err != nil {
				t.Fatalf("exported JSON invalid: %v", err)
			}
			if decoded.RawOCR == nil {
				t.Fatalf("expected raw_ocr preserved in JSON")
			}

			md := string(mdBytes)
			for _, sub := range tc.wantAny {
				if !strings.Contains(strings.ToLower(md), strings.ToLower(sub)) {
					t.Errorf("%s: expected markdown to contain %q\nGot:\n%s", tc.file, sub, md)
				}
			}
			t.Logf("%s: %d elements, %d ms OCR, %d ms total",
				tc.file, len(doc.Elements), doc.Metadata.OCRDurationMs, doc.Metadata.TotalDurationMs)
		})
	}
}
