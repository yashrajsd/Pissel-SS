package export

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yashrajsd/pissel/pkg/models"
)

func sampleDocument() *models.Document {
	return &models.Document{
		SchemaVersion: models.CurrentSchemaVersion,
		Width:         800,
		Height:        600,
		Elements: []*models.Element{
			{ID: "1", Type: models.ElementHeading, Text: "Release Notes", Metadata: map[string]any{"level": 1}},
			{ID: "2", Type: models.ElementParagraph, Text: "Everything runs locally."},
			{ID: "3", Type: models.ElementList, Metadata: map[string]any{"ordered": false}, Children: []*models.Element{
				{ID: "3a", Type: models.ElementParagraph, Text: "Offline OCR"},
				{ID: "3b", Type: models.ElementParagraph, Text: "Table export"},
			}},
			{ID: "4", Type: models.ElementCode, Text: "func main() {}", Metadata: map[string]any{"language": "go"}},
			{ID: "5", Type: models.ElementTerminal, Text: "go test ./...", Metadata: map[string]any{"language": "bash"}},
			{ID: "6", Type: models.ElementWarning, Text: "WARN: disk space low", Metadata: map[string]any{"severity": "warning"}},
			{ID: "7", Type: models.ElementLink, Text: "https://example.com"},
			{
				ID:   "8",
				Type: models.ElementTable,
				Table: &models.TableData{
					HasHeader: true,
					NumRows:   2,
					NumCols:   2,
					Rows: [][]models.TableCell{
						{{Text: "Key", Row: 0, Col: 0}, {Text: "Value|Pipe", Row: 0, Col: 1}},
						{{Text: "Mode", Row: 1, Col: 0}, {Text: "Offline", Row: 1, Col: 1}},
					},
				},
			},
		},
		RawOCR: &models.OCRResult{Engine: "windows.media.ocr", FullText: "raw"},
	}
}

func TestMarkdownExporter(t *testing.T) {
	out, err := NewMarkdownExporter().Export(sampleDocument())
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	md := string(out)
	for _, want := range []string{
		"# Release Notes",
		"Everything runs locally.",
		"- Offline OCR",
		"```go\nfunc main() {}\n```",
		"```bash\ngo test ./...\n```",
		"> [!WARNING]\n> WARN: disk space low",
		"[https://example.com](https://example.com)",
		"| Key | Value\\|Pipe |",
		"| Mode | Offline |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("expected Markdown to contain %q\nGot:\n%s", want, md)
		}
	}
}

func TestJSONExporter_PreservesStructureAndRawOCR(t *testing.T) {
	out, err := NewJSONExporter().Export(sampleDocument())
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	var decoded models.Document
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if decoded.RawOCR == nil || decoded.RawOCR.FullText != "raw" {
		t.Fatalf("expected raw_ocr preserved")
	}
	if decoded.Elements[7].Table == nil || decoded.Elements[7].Table.NumRows != 2 {
		t.Fatalf("expected structured table preserved in JSON")
	}
}

func TestMarkdownExporter_SectionsAndNestedLists(t *testing.T) {
	doc := &models.Document{
		Elements: []*models.Element{
			{
				ID:   "sec-1",
				Type: models.ElementSection,
				Text: "Overview",
				Children: []*models.Element{
					{ID: "h-1", Type: models.ElementHeading, Text: "Overview", Metadata: map[string]any{"level": 1}},
					{
						ID:       "list-1",
						Type:     models.ElementList,
						Metadata: map[string]any{"ordered": false},
						Children: []*models.Element{
							{
								ID:   "li-1",
								Type: models.ElementParagraph,
								Text: "Parent item",
								Children: []*models.Element{
									{
										ID:       "list-2",
										Type:     models.ElementList,
										Metadata: map[string]any{"ordered": false},
										Children: []*models.Element{
											{ID: "li-1a", Type: models.ElementParagraph, Text: "Nested child"},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
	out, err := NewMarkdownExporter().Export(doc)
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	md := string(out)
	for _, want := range []string{"# Overview", "- Parent item", "  - Nested child"} {
		if !strings.Contains(md, want) {
			t.Errorf("expected Markdown to contain %q\nGot:\n%s", want, md)
		}
	}
}

func BenchmarkMarkdownExport(b *testing.B) {
	doc := sampleDocument()
	exp := NewMarkdownExporter()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := exp.Export(doc); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJSONExport(b *testing.B) {
	doc := sampleDocument()
	exp := NewJSONExporter()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := exp.Export(doc); err != nil {
			b.Fatal(err)
		}
	}
}
