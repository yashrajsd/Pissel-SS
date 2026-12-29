package layout

import (
	"context"
	"strings"
	"testing"

	"github.com/yashrajsd/pissel/pkg/models"
)

func TestParagraphReconstruction_WrappedMultiLine(t *testing.T) {
	// 5 visual lines with realistic tight-ink OCR height variation (12px no-descender vs 16px descender)
	// and normal line pitch (24px) must merge into exactly ONE paragraph without losing text.
	raw := &models.OCRResult{
		ImageWidth:  800,
		ImageHeight: 260,
		Lines: []models.OCRLine{
			makeLineConf("Pixel to Structure extracts structured Markdown and JSON", 28, 24, 520, 12, 0.96),
			makeLineConf("from any selected Windows screen region completely offline", 28, 48, 530, 16, 0.95),
			makeLineConf("while preserving the original word-level bounding boxes", 28, 72, 510, 16, 0.94),
			makeLineConf("and keeping raw OCR output strictly separated from the", 28, 96, 505, 16, 0.93),
			makeLineConf("final hierarchical document structure for downstream tools.", 28, 120, 525, 16, 0.95),
		},
	}

	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) != 1 || doc.Elements[0].Type != models.ElementParagraph {
		t.Fatalf("expected 1 paragraph for 5 wrapped lines, got %d: %+v", len(doc.Elements), doc.Elements)
	}
	p := doc.Elements[0]
	if p.GetMetaInt("line_count") != 5 {
		t.Fatalf("expected line_count=5, got %d", p.GetMetaInt("line_count"))
	}
	for _, want := range []string{"Markdown and JSON", "completely offline", "bounding boxes", "downstream tools."} {
		if !strings.Contains(p.Text, want) {
			t.Errorf("paragraph lost text %q; got %q", want, p.Text)
		}
	}
	if p.BBox != (models.BoundingBox{X: 28, Y: 24, Width: 530, Height: 112}) {
		t.Fatalf("expected union bounding box preserving all 5 lines, got %+v", p.BBox)
	}
	if doc.RawOCR == nil || len(doc.RawOCR.Lines) != 5 {
		t.Fatalf("expected original 5 RawOCR lines preserved intact")
	}
}

func TestParagraphReconstruction_MultipleParagraphsWithWhitespace(t *testing.T) {
	raw := &models.OCRResult{
		ImageWidth:  800,
		ImageHeight: 360,
		Lines: []models.OCRLine{
			// Paragraph 1 (pitch 22px, edge gap 6px)
			makeLineConf("First paragraph opens with an introductory line", 24, 20, 420, 16, 0.95),
			makeLineConf("and continues onto a second wrapped visual line", 24, 42, 410, 16, 0.94),
			makeLineConf("before finishing cleanly on this third line.", 24, 64, 380, 16, 0.96),
			// Visible blank gap (40px = 2.5x line height)
			makeLineConf("Second paragraph begins after clear whitespace", 24, 120, 420, 16, 0.95),
			makeLineConf("and wraps neatly onto another visual line.", 24, 142, 370, 16, 0.94),
			// Third paragraph after blank gap
			makeLineConf("Third standalone paragraph stays distinct.", 24, 198, 360, 16, 0.97),
		},
	}

	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) != 3 {
		t.Fatalf("expected 3 distinct paragraphs, got %d: %+v", len(doc.Elements), doc.Elements)
	}
	for i, el := range doc.Elements {
		if el.Type != models.ElementParagraph {
			t.Errorf("element[%d].Type = %s, want paragraph", i, el.Type)
		}
	}
	if doc.Elements[0].GetMetaInt("line_count") != 3 || doc.Elements[1].GetMetaInt("line_count") != 2 || doc.Elements[2].GetMetaInt("line_count") != 1 {
		t.Fatalf("unexpected line counts: %d, %d, %d",
			doc.Elements[0].GetMetaInt("line_count"),
			doc.Elements[1].GetMetaInt("line_count"),
			doc.Elements[2].GetMetaInt("line_count"))
	}
}

func TestParagraphReconstruction_HeadingFollowedByParagraph(t *testing.T) {
	raw := &models.OCRResult{
		ImageWidth:  800,
		ImageHeight: 240,
		Lines: []models.OCRLine{
			makeLineConf("System Architecture", 24, 20, 280, 32, 0.98),
			makeLineConf("The layout engine processes OCR output in memory", 24, 62, 430, 16, 0.95),
			makeLineConf("and builds a hierarchical document tree cleanly.", 24, 84, 410, 16, 0.94),
		},
	}

	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) != 1 || doc.Elements[0].Type != models.ElementSection {
		t.Fatalf("expected 1 section containing heading + paragraph, got %+v", doc.Elements)
	}
	ch := doc.Elements[0].Children
	if len(ch) != 2 || ch[0].Type != models.ElementHeading || ch[1].Type != models.ElementParagraph {
		t.Fatalf("expected heading followed by single paragraph, got %+v", ch)
	}
	if ch[1].GetMetaInt("line_count") != 2 {
		t.Fatalf("expected wrapped paragraph to contain 2 lines, got %d", ch[1].GetMetaInt("line_count"))
	}
}

func TestParagraphReconstruction_TwoColumnsDoNotMerge(t *testing.T) {
	raw := &models.OCRResult{
		ImageWidth:  900,
		ImageHeight: 260,
		Lines: []models.OCRLine{
			makeLineConf("Left column line one describes capture", 24, 30, 320, 12, 0.95),
			makeLineConf("and continues cleanly onto line two here", 24, 54, 330, 16, 0.94),
			makeLineConf("finishing left column on line three.", 24, 78, 300, 16, 0.95),

			makeLineConf("Right column line one describes export", 480, 30, 320, 12, 0.95),
			makeLineConf("and continues cleanly onto line two here", 480, 54, 330, 16, 0.94),
			makeLineConf("finishing right column on line three.", 480, 78, 300, 16, 0.95),
		},
	}

	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) != 2 {
		t.Fatalf("expected 2 separate column paragraphs, got %d: %+v", len(doc.Elements), doc.Elements)
	}
	if !strings.HasPrefix(doc.Elements[0].Text, "Left column") || strings.Contains(doc.Elements[0].Text, "Right column") {
		t.Fatalf("left column merged incorrectly: %q", doc.Elements[0].Text)
	}
	if !strings.HasPrefix(doc.Elements[1].Text, "Right column") || strings.Contains(doc.Elements[1].Text, "Left column") {
		t.Fatalf("right column merged incorrectly: %q", doc.Elements[1].Text)
	}
}

func TestParagraphReconstruction_PunctuationDoesNotSplit(t *testing.T) {
	raw := &models.OCRResult{
		ImageWidth:  800,
		ImageHeight: 240,
		Lines: []models.OCRLine{
			makeLineConf("Sentence one ends with a period.", 24, 24, 300, 16, 0.95),
			makeLineConf("Sentence two also ends right here!", 24, 46, 310, 16, 0.95),
			makeLineConf("Does sentence three break the block?", 24, 68, 320, 16, 0.95),
			makeLineConf("No, all four lines belong together.", 24, 90, 305, 16, 0.95),
		},
	}

	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) != 1 || doc.Elements[0].Type != models.ElementParagraph {
		t.Fatalf("expected sentence-ending punctuation NOT to split paragraph, got %d: %+v", len(doc.Elements), doc.Elements)
	}
	if doc.Elements[0].GetMetaInt("line_count") != 4 {
		t.Fatalf("expected 4 lines merged into 1 paragraph, got %d", doc.Elements[0].GetMetaInt("line_count"))
	}
}

func TestParagraphReconstruction_ListDoesNotMergeIntoParagraph(t *testing.T) {
	raw := &models.OCRResult{
		ImageWidth:  800,
		ImageHeight: 260,
		Lines: []models.OCRLine{
			makeLineConf("Introductory paragraph line one explains features", 24, 24, 420, 16, 0.95),
			makeLineConf("and wraps cleanly onto line two before the list.", 24, 46, 400, 16, 0.95),
			makeLineConf("- Offline OCR recognition", 24, 70, 220, 16, 0.96),
			makeLineConf("- Geometric layout analysis", 24, 94, 240, 16, 0.96),
			makeLineConf("Closing paragraph remains separate from bullets.", 24, 142, 400, 16, 0.95),
		},
	}

	doc, err := NewGeometricAnalyzer().Process(context.Background(), raw)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(doc.Elements) != 3 {
		t.Fatalf("expected 3 elements (paragraph, list, paragraph), got %d: %+v", len(doc.Elements), doc.Elements)
	}
	if doc.Elements[0].Type != models.ElementParagraph || doc.Elements[0].GetMetaInt("line_count") != 2 {
		t.Fatalf("expected 2-line intro paragraph, got %+v", doc.Elements[0])
	}
	if doc.Elements[1].Type != models.ElementList || len(doc.Elements[1].Children) != 2 {
		t.Fatalf("expected separate 2-item list, got %+v", doc.Elements[1])
	}
	if doc.Elements[2].Type != models.ElementParagraph {
		t.Fatalf("expected separate closing paragraph, got %+v", doc.Elements[2])
	}
}

func TestParagraphReconstruction_ScaleInvariance(t *testing.T) {
	// Verify identical grouping behavior at 12px (low DPI) and 48px (4x high DPI) — zero fixed pixel thresholds.
	for _, scale := range []int{1, 2, 4} {
		h := 12 * scale
		pitch := 18 * scale
		lines := []lineSegment{
			{Text: "Line one wraps cleanly", BBox: models.BoundingBox{X: 20 * scale, Y: 20 * scale, Width: 200 * scale, Height: h}},
			{Text: "Line two continues text", BBox: models.BoundingBox{X: 20 * scale, Y: 20*scale + pitch, Width: 210 * scale, Height: h}},
			{Text: "Second para after blank", BBox: models.BoundingBox{X: 20 * scale, Y: 20*scale + pitch*3, Width: 200 * scale, Height: h}},
		}
		groups := GroupLinesIntoParagraphs(lines, float64(h))
		if len(groups) != 2 || len(groups[0]) != 2 || len(groups[1]) != 1 {
			t.Errorf("scale=%dx: expected [2,1] groups, got %d groups", scale, len(groups))
		}
	}
}
