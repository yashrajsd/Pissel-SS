package layout

import (
	"context"
	"fmt"
	"testing"

	"github.com/yashrajsd/pissel/pkg/models"
)

func makeLine(text string, x, y, w, h int) models.OCRLine {
	return models.OCRLine{
		Text: text,
		BBox: models.BoundingBox{X: x, Y: y, Width: w, Height: h},
		Words: []models.OCRWord{
			{Text: text, BBox: models.BoundingBox{X: x, Y: y, Width: w, Height: h}},
		},
	}
}

func TestAnalyzer_HeadingAndParagraphs(t *testing.T) {
	raw := &models.OCRResult{
		ImageWidth:  800,
		ImageHeight: 400,
		Lines: []models.OCRLine{
			makeLine("Architecture Overview", 20, 20, 320, 36),
			makeLine("Pixel to Structure converts screenshots into structured documents.", 20, 74, 520, 16),
			makeLine("It runs offline using native Windows OCR APIs.", 20, 96, 400, 16),
			makeLine("No temporary screenshots are saved by default.", 20, 150, 400, 16),
		},
	}
	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) != 1 || doc.Elements[0].Type != models.ElementSection {
		t.Fatalf("expected 1 top-level section node, got %d: %+v", len(doc.Elements), doc.Elements)
	}
	sec := doc.Elements[0]
	if len(sec.Children) != 3 {
		t.Fatalf("expected 3 children inside section (heading + 2 paragraphs), got %d: %+v", len(sec.Children), sec.Children)
	}
	if sec.Children[0].Type != models.ElementHeading || sec.Children[0].GetMetaInt("level") < 1 {
		t.Fatalf("expected heading with level, got %+v", sec.Children[0])
	}
	if sec.Children[1].Type != models.ElementParagraph {
		t.Fatalf("expected paragraph, got %s", sec.Children[1].Type)
	}
	if sec.Children[2].GetMetaString("section") != "Architecture Overview" {
		t.Fatalf("expected section metadata, got %+v", sec.Children[2].Metadata)
	}
	if doc.RawOCR == nil || len(doc.RawOCR.Lines) != 4 {
		t.Fatalf("expected RawOCR preserved on document")
	}
}

func TestAnalyzer_TwoColumnReadingOrder(t *testing.T) {
	raw := &models.OCRResult{
		ImageWidth:  800,
		ImageHeight: 300,
		Lines: []models.OCRLine{
			// Left column (X=20..300)
			makeLine("Left line one", 20, 40, 220, 16),
			makeLine("Left line two", 20, 62, 220, 16),
			makeLine("Left line three", 20, 84, 220, 16),
			// Right column (X=460..700)
			makeLine("Right line one", 460, 40, 220, 16),
			makeLine("Right line two", 460, 62, 220, 16),
			makeLine("Right line three", 460, 84, 220, 16),
		},
	}
	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) < 2 {
		t.Fatalf("expected at least 2 column elements, got %d", len(doc.Elements))
	}
	if doc.Elements[0].Text != "Left line one Left line two Left line three" {
		t.Fatalf("expected left column first, got %q", doc.Elements[0].Text)
	}
	if doc.Elements[1].Text != "Right line one Right line two Right line three" {
		t.Fatalf("expected right column second, got %q", doc.Elements[1].Text)
	}
}

func TestAnalyzer_BorderlessTableReconstruction(t *testing.T) {
	raw := &models.OCRResult{
		ImageWidth:  700,
		ImageHeight: 260,
		Lines: []models.OCRLine{
			makeLine("Service", 20, 20, 70, 16),
			makeLine("Port", 220, 20, 40, 16),
			makeLine("Latency", 420, 20, 65, 16),

			makeLine("API", 20, 52, 40, 16),
			makeLine("8080", 220, 52, 42, 16),
			makeLine("12ms", 420, 52, 48, 16),

			makeLine("Worker", 20, 84, 60, 16),
			makeLine("9090", 220, 84, 42, 16),
			makeLine("28ms", 420, 84, 48, 16),
		},
	}
	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) != 1 || doc.Elements[0].Type != models.ElementTable {
		t.Fatalf("expected 1 table element, got %+v", doc.Elements)
	}
	tbl := doc.Elements[0].Table
	if tbl == nil || tbl.NumRows != 3 || tbl.NumCols != 3 || !tbl.HasHeader {
		t.Fatalf("unexpected table data: %+v", tbl)
	}
	if tbl.Rows[1][0].Text != "API" || tbl.Rows[1][1].Text != "8080" || tbl.Rows[2][2].Text != "28ms" {
		t.Fatalf("unexpected table cell contents: %+v", tbl.Rows)
	}
}

func TestAnalyzer_ListAndCodeIndentation(t *testing.T) {
	raw := &models.OCRResult{
		ImageWidth:  800,
		ImageHeight: 400,
		Lines: []models.OCRLine{
			makeLine("- First item", 20, 20, 120, 16),
			makeLine("- Second item", 20, 44, 130, 16),
			makeLine("func main() {", 20, 120, 140, 16),
			makeLine(`fmt.Println("hi")`, 56, 144, 180, 16),
			makeLine("}", 20, 168, 12, 16),
		},
	}
	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) != 2 {
		t.Fatalf("expected 2 elements (list + code), got %d: %+v", len(doc.Elements), doc.Elements)
	}
	if doc.Elements[0].Type != models.ElementList || len(doc.Elements[0].Children) != 2 {
		t.Fatalf("expected list with 2 children, got %+v", doc.Elements[0])
	}
	if doc.Elements[1].Type != models.ElementCode {
		t.Fatalf("expected code element, got %s", doc.Elements[1].Type)
	}
	if doc.Elements[1].Text == "func main() {\nfmt.Println(\"hi\")\n}" {
		t.Fatalf("expected indentation to be preserved for fmt.Println line, got %q", doc.Elements[1].Text)
	}
}

func TestAnalyzer_EmptyOCR(t *testing.T) {
	doc, err := NewGeometricAnalyzer().Process(context.Background(), &models.OCRResult{ImageWidth: 320, ImageHeight: 240})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(doc.Elements) != 0 || doc.Width != 320 || doc.Height != 240 {
		t.Fatalf("unexpected empty doc: %+v", doc)
	}
}

func BenchmarkLayoutProcess(b *testing.B) {
	lines := make([]models.OCRLine, 0, 120)
	for i := 0; i < 60; i++ {
		y := 20 + i*22
		lines = append(lines, makeLine(fmt.Sprintf("Left column sentence number %d here", i), 20, y, 300, 16))
		lines = append(lines, makeLine(fmt.Sprintf("Right column sentence number %d here", i), 440, y, 300, 16))
	}
	raw := &models.OCRResult{ImageWidth: 800, ImageHeight: 1400, Lines: lines}
	analyzer := NewGeometricAnalyzer()
	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := analyzer.Process(ctx, raw); err != nil {
			b.Fatal(err)
		}
	}
}
