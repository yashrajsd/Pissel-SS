package layout

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/yashrajsd/pissel/pkg/models"
)

func makeWord(text string, x, y, w, h int, conf float64) models.OCRWord {
	return models.OCRWord{
		Text:       text,
		BBox:       models.BoundingBox{X: x, Y: y, Width: w, Height: h},
		Confidence: conf,
	}
}

func makeLineConf(text string, x, y, w, h int, conf float64) models.OCRLine {
	return models.OCRLine{
		Text:       text,
		BBox:       models.BoundingBox{X: x, Y: y, Width: w, Height: h},
		Confidence: conf,
		Words:      []models.OCRWord{makeWord(text, x, y, w, h, conf)},
	}
}

// --- Independent Algorithm Tests ---

func TestGroupWordsIntoLines_MixedFontsAndBaseline(t *testing.T) {
	// Words share bottom baseline y=60 despite 32px vs 16px heights,
	// plus a wide horizontal gap that should split into two segments.
	words := []models.OCRWord{
		makeWord("World", 120, 44, 60, 16, 0.9), // small font, bottom=60
		makeWord("Hello", 20, 28, 90, 32, 0.95), // big font, bottom=60
		makeWord("RightCol", 420, 44, 80, 16, 0.8),
		makeWord("NextLine", 20, 80, 90, 16, 0.85),
	}

	lines := GroupWordsIntoLines(words, 0)
	if len(lines) != 3 {
		t.Fatalf("expected 3 grouped lines (mixed-font left, split right, next line), got %d: %+v", len(lines), lines)
	}
	if lines[0].Text != "Hello World" {
		t.Fatalf("expected 'Hello World' grouped by baseline, got %q", lines[0].Text)
	}
	if lines[0].BBox != (models.BoundingBox{X: 20, Y: 28, Width: 160, Height: 32}) {
		t.Fatalf("expected union bbox preserving original coords, got %+v", lines[0].BBox)
	}
	if math.Abs(lines[0].Confidence-0.925) > 0.001 {
		t.Fatalf("expected averaged confidence 0.925, got %.4f", lines[0].Confidence)
	}
	if lines[1].Text != "RightCol" || lines[2].Text != "NextLine" {
		t.Fatalf("unexpected subsequent lines: %q, %q", lines[1].Text, lines[2].Text)
	}
}

func TestSplitColumnsPartitions_NegativeCoordsAndThreeColumns(t *testing.T) {
	// Entire region lies on a monitor left of primary (negative X coordinates!).
	segs := []lineSegment{
		// Spanning header across all 3 columns.
		{Text: "Dashboard Header", BBox: models.BoundingBox{X: -980, Y: 10, Width: 900, Height: 30}},
		// Col 1
		{Text: "Column one alpha text here", BBox: models.BoundingBox{X: -980, Y: 60, Width: 220, Height: 16}},
		{Text: "Column one beta text here", BBox: models.BoundingBox{X: -980, Y: 84, Width: 220, Height: 16}},
		// Col 2
		{Text: "Column two alpha text here", BBox: models.BoundingBox{X: -660, Y: 60, Width: 220, Height: 16}},
		{Text: "Column two beta text here", BBox: models.BoundingBox{X: -660, Y: 84, Width: 220, Height: 16}},
		// Col 3
		{Text: "Column three alpha text here", BBox: models.BoundingBox{X: -340, Y: 60, Width: 220, Height: 16}},
		{Text: "Column three beta text here", BBox: models.BoundingBox{X: -340, Y: 84, Width: 220, Height: 16}},
	}

	regions := splitColumnsPartitions(segs, 1000, 16)
	if len(regions) != 2 {
		t.Fatalf("expected 2 regions (header + 3-column band), got %d", len(regions))
	}
	if len(regions[1].Columns) != 3 {
		t.Fatalf("expected 3 detected columns on negative coordinates, got %d", len(regions[1].Columns))
	}
	if !strings.HasPrefix(regions[1].Columns[0][0].Text, "Column one") ||
		!strings.HasPrefix(regions[1].Columns[1][0].Text, "Column two") ||
		!strings.HasPrefix(regions[1].Columns[2][0].Text, "Column three") {
		t.Fatalf("unexpected column reading order: %+v", regions[1].Columns)
	}
}

func TestGroupLinesIntoParagraphs_SpacingIndentAndAlignment(t *testing.T) {
	lines := []lineSegment{
		// Paragraph 1 with classic first-line indent (x=48 then x=20).
		{Text: "First sentence indented here.", BBox: models.BoundingBox{X: 48, Y: 20, Width: 260, Height: 16}},
		{Text: "Second line returns left margin.", BBox: models.BoundingBox{X: 20, Y: 42, Width: 288, Height: 16}},
		// Paragraph 2 starts via inward indent without large Y gap.
		{Text: "New indented paragraph start.", BBox: models.BoundingBox{X: 60, Y: 62, Width: 260, Height: 16}},
		// Paragraph 3 starts via vertical gap.
		{Text: "After vertical spacing gap.", BBox: models.BoundingBox{X: 20, Y: 120, Width: 260, Height: 16}},
		// Paragraph 4 starts via font-size jump.
		{Text: "Larger subheading line", BBox: models.BoundingBox{X: 20, Y: 142, Width: 260, Height: 28}},
	}

	groups := GroupLinesIntoParagraphs(lines, 16)
	if len(groups) != 4 {
		t.Fatalf("expected 4 paragraph groups, got %d: %+v", len(groups), groups)
	}
	if len(groups[0]) != 2 {
		t.Fatalf("expected first-line indent + continuation grouped together, got %d lines", len(groups[0]))
	}
}

func TestBuildSectionTree_NestedHeadings(t *testing.T) {
	seq := 0
	nextID := func() string { seq++; return formatElemID("t", seq) }

	flat := []*models.Element{
		{ID: "p0", Type: models.ElementParagraph, Text: "Intro before heading", BBox: models.BoundingBox{X: 10, Y: 0, Width: 100, Height: 16}, Confidence: 0.9},
		{ID: "h1", Type: models.ElementHeading, Text: "Chapter 1", BBox: models.BoundingBox{X: 10, Y: 30, Width: 200, Height: 34}, Confidence: 0.95, Metadata: map[string]any{"level": 1}},
		{ID: "p1", Type: models.ElementParagraph, Text: "Chapter intro", BBox: models.BoundingBox{X: 10, Y: 70, Width: 200, Height: 16}, Confidence: 0.85},
		{ID: "h2", Type: models.ElementHeading, Text: "Section 1.1", BBox: models.BoundingBox{X: 10, Y: 110, Width: 180, Height: 24}, Confidence: 0.9, Metadata: map[string]any{"level": 2}},
		{ID: "p2", Type: models.ElementParagraph, Text: "Section body", BBox: models.BoundingBox{X: 10, Y: 140, Width: 180, Height: 16}, Confidence: 0.8},
		{ID: "h3", Type: models.ElementHeading, Text: "Subsection 1.1.1", BBox: models.BoundingBox{X: 10, Y: 180, Width: 160, Height: 20}, Confidence: 0.9, Metadata: map[string]any{"level": 3}},
		{ID: "p3", Type: models.ElementParagraph, Text: "Deep detail", BBox: models.BoundingBox{X: 10, Y: 210, Width: 160, Height: 16}, Confidence: 0.9},
		{ID: "h2b", Type: models.ElementHeading, Text: "Section 1.2", BBox: models.BoundingBox{X: 10, Y: 250, Width: 180, Height: 24}, Confidence: 0.9, Metadata: map[string]any{"level": 2}},
	}

	tree := BuildSectionTree(flat, nextID)
	if len(tree) != 2 {
		t.Fatalf("expected 2 root nodes (intro + Chapter 1 section), got %d", len(tree))
	}
	ch1 := tree[1]
	if ch1.Type != models.ElementSection || ch1.Text != "Chapter 1" {
		t.Fatalf("expected Chapter 1 section, got %+v", ch1)
	}
	// Children of Chapter 1: h1, p1, Section 1.1, Section 1.2
	if len(ch1.Children) != 4 {
		t.Fatalf("expected 4 children in Chapter 1, got %d", len(ch1.Children))
	}
	sec11 := ch1.Children[2]
	if sec11.Type != models.ElementSection || sec11.Text != "Section 1.1" {
		t.Fatalf("expected nested Section 1.1, got %+v", sec11)
	}
	if sec11.Children[2].Type != models.ElementSection || sec11.Children[2].Text != "Subsection 1.1.1" {
		t.Fatalf("expected nested Subsection 1.1.1, got %+v", sec11.Children[2])
	}
	if ch1.BBox.Bottom() < 274 {
		t.Fatalf("expected section bbox to enclose descendants, got %+v", ch1.BBox)
	}
}

// --- 8 Fixture-Based Scenario Tests ---

func TestLayoutScenarios(t *testing.T) {
	analyzer := NewGeometricAnalyzer()
	ctx := context.Background()

	t.Run("1_SimpleDocumentation", func(t *testing.T) {
		raw := &models.OCRResult{
			ImageWidth:  800,
			ImageHeight: 400,
			Lines: []models.OCRLine{
				makeLineConf("User Guide", 24, 20, 200, 34, 0.97),
				makeLineConf("This tool extracts structured content offline.", 24, 70, 400, 16, 0.94),
				makeLineConf("WARNING: Check OCR output before deploying.", 24, 118, 380, 16, 0.91),
				makeLineConf("https://example.com/docs", 24, 164, 220, 16, 0.96),
			},
		}
		doc, err := analyzer.Process(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(doc.Elements) != 1 || doc.Elements[0].Type != models.ElementSection {
			t.Fatalf("expected 1 section root, got %+v", doc.Elements)
		}
		children := doc.Elements[0].Children
		wantTypes := []models.ElementType{
			models.ElementHeading,
			models.ElementParagraph,
			models.ElementWarning,
			models.ElementLink,
		}
		if len(children) != len(wantTypes) {
			t.Fatalf("expected %d children, got %d", len(wantTypes), len(children))
		}
		for i, wt := range wantTypes {
			if children[i].Type != wt {
				t.Errorf("child[%d].Type = %s, want %s", i, children[i].Type, wt)
			}
		}
		if doc.RawOCR == nil {
			t.Fatal("expected RawOCR preserved")
		}
	})

	t.Run("2_TwoColumnWebpage", func(t *testing.T) {
		raw := &models.OCRResult{
			ImageWidth:  900,
			ImageHeight: 350,
			Lines: []models.OCRLine{
				makeLineConf("Page Banner Title", 24, 18, 600, 34, 0.98),
				makeLineConf("Left column paragraph line one here.", 24, 80, 300, 16, 0.92),
				makeLineConf("Left column paragraph line two here.", 24, 102, 300, 16, 0.92),
				makeLineConf("Right column paragraph line one here.", 480, 80, 300, 16, 0.90),
				makeLineConf("Right column paragraph line two here.", 480, 102, 300, 16, 0.90),
				makeLineConf("Footer spanning full width of the page.", 24, 210, 620, 16, 0.93),
			},
		}
		doc, err := analyzer.Process(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		flat := models.FlattenElements(doc.Elements)
		var texts []string
		for _, el := range flat {
			if el.Type == models.ElementParagraph {
				texts = append(texts, el.Text)
			}
		}
		if len(texts) != 3 {
			t.Fatalf("expected 3 paragraphs (left, right, footer), got %v", texts)
		}
		if !strings.HasPrefix(texts[0], "Left column") || !strings.HasPrefix(texts[1], "Right column") || !strings.HasPrefix(texts[2], "Footer spanning") {
			t.Fatalf("wrong reading order: %v", texts)
		}
	})

	t.Run("3_MixedFontSizes", func(t *testing.T) {
		raw := &models.OCRResult{
			ImageWidth:  800,
			ImageHeight: 300,
			Lines: []models.OCRLine{
				{
					Text: "mixed",
					BBox: models.BoundingBox{X: 20, Y: 20, Width: 300, Height: 34},
					Words: []models.OCRWord{
						makeWord("BigTitle", 20, 20, 130, 34, 0.96),
						makeWord("v2", 158, 38, 28, 16, 0.91), // shares bottom=54
					},
				},
				makeLineConf("Small body line one here.", 20, 82, 240, 14, 0.93),
				makeLineConf("Small body line two here.", 20, 102, 240, 14, 0.93),
				makeLineConf("Medium Subheading", 20, 146, 200, 22, 0.95),
				makeLineConf("Body under subheading.", 20, 180, 220, 14, 0.92),
			},
		}
		doc, err := analyzer.Process(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		if doc.Elements[0].Type != models.ElementSection || doc.Elements[0].Text != "BigTitle v2" {
			t.Fatalf("expected mixed-font heading grouped on same baseline, got %+v", doc.Elements[0])
		}
		foundSub := false
		models.WalkElements(doc.Elements, func(el *models.Element, _ int) {
			if el.Type == models.ElementSection && el.Text == "Medium Subheading" {
				foundSub = true
			}
		})
		if !foundSub {
			t.Fatalf("expected nested Medium Subheading section")
		}
	})

	t.Run("4_CodeAndParagraphs", func(t *testing.T) {
		raw := &models.OCRResult{
			ImageWidth:  800,
			ImageHeight: 360,
			Lines: []models.OCRLine{
				makeLineConf("Example function below:", 20, 20, 200, 16, 0.95),
				makeLineConf("func add(a, b int) int {", 20, 68, 220, 16, 0.94),
				makeLineConf("return a + b", 56, 92, 110, 16, 0.94),
				makeLineConf("}", 20, 116, 12, 16, 0.94),
				makeLineConf("Returns the sum of both integers.", 20, 176, 280, 16, 0.93),
			},
		}
		doc, err := analyzer.Process(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(doc.Elements) != 3 {
			t.Fatalf("expected 3 elements (para, code, para), got %d: %+v", len(doc.Elements), doc.Elements)
		}
		if doc.Elements[1].Type != models.ElementCode || !strings.Contains(doc.Elements[1].Text, "   return a + b") {
			t.Fatalf("expected indented code block, got %+v", doc.Elements[1])
		}
	})

	t.Run("5_NestedBulletLists", func(t *testing.T) {
		raw := &models.OCRResult{
			ImageWidth:  800,
			ImageHeight: 320,
			Lines: []models.OCRLine{
				makeLineConf("- Capture", 20, 20, 100, 16, 0.95),
				makeLineConf("- Multi-monitor", 48, 44, 140, 16, 0.94),
				makeLineConf("- DPI scaling", 48, 68, 130, 16, 0.94),
				makeLineConf("- Export", 20, 92, 80, 16, 0.95),
			},
		}
		doc, err := analyzer.Process(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(doc.Elements) != 1 || doc.Elements[0].Type != models.ElementList {
			t.Fatalf("expected 1 root list, got %+v", doc.Elements)
		}
		rootList := doc.Elements[0]
		if len(rootList.Children) != 2 {
			t.Fatalf("expected 2 top-level items (Capture, Export), got %d", len(rootList.Children))
		}
		captureItem := rootList.Children[0]
		if len(captureItem.Children) != 1 || captureItem.Children[0].Type != models.ElementList {
			t.Fatalf("expected nested sublist under Capture item, got %+v", captureItem.Children)
		}
		if len(captureItem.Children[0].Children) != 2 {
			t.Fatalf("expected 2 nested items, got %d", len(captureItem.Children[0].Children))
		}
	})

	t.Run("6_TerminalScreenshot", func(t *testing.T) {
		raw := &models.OCRResult{
			ImageWidth:  800,
			ImageHeight: 220,
			Lines: []models.OCRLine{
				makeLineConf("$ go test ./...", 20, 20, 140, 16, 0.96),
				makeLineConf("ok github.com/yashrajsd/pissel/internal/layout 0.01s", 20, 44, 420, 16, 0.92),
				makeLineConf("PASS", 20, 68, 50, 16, 0.97),
			},
		}
		doc, err := analyzer.Process(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(doc.Elements) != 1 || doc.Elements[0].Type != models.ElementTerminal {
			t.Fatalf("expected 1 terminal block, got %+v", doc.Elements)
		}
		if !strings.Contains(doc.Elements[0].Text, "go test") || !strings.Contains(doc.Elements[0].Text, "PASS") {
			t.Fatalf("unexpected terminal text: %q", doc.Elements[0].Text)
		}
	})

	t.Run("7_OverlappingOCRBoundingBoxes", func(t *testing.T) {
		raw := &models.OCRResult{
			ImageWidth:  600,
			ImageHeight: 200,
			Lines: []models.OCRLine{
				{
					Text: "Overlap",
					BBox: models.BoundingBox{X: 20, Y: 20, Width: 200, Height: 22},
					Words: []models.OCRWord{
						makeWord("Alpha", 20, 20, 80, 22, 0.9),
						makeWord("Beta", 92, 22, 80, 22, 0.88), // overlaps Alpha by 8px horizontally & 20px vertically
						makeWord("Gamma", 160, 19, 80, 22, 0.91),
					},
				},
			},
		}
		doc, err := analyzer.Process(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(doc.Elements) != 1 || doc.Elements[0].Text != "Alpha Beta Gamma" {
			t.Fatalf("expected overlapping words cleanly merged left-to-right, got %+v", doc.Elements)
		}
	})

	t.Run("8_EmptyAndMalformedOCR", func(t *testing.T) {
		// Nil OCRResult.
		doc, err := analyzer.Process(ctx, nil)
		if err != nil || len(doc.Elements) != 0 {
			t.Fatalf("expected empty doc for nil input, got doc=%+v err=%v", doc, err)
		}

		// Malformed boxes, NaN/Inf/percentage confidence, blank lines, symbol-only noise.
		raw := &models.OCRResult{
			ImageWidth:  -100,
			ImageHeight: -50,
			Lines: []models.OCRLine{
				{Text: "   ", BBox: models.BoundingBox{X: 10, Y: 10, Width: 20, Height: 16}},
				{Text: "Valid text", BBox: models.BoundingBox{X: 100, Y: 40, Width: -80, Height: -16}, Confidence: math.NaN()},
				{Text: "High conf", BBox: models.BoundingBox{X: 20, Y: 80, Width: 80, Height: 16}, Confidence: 92},
				{Text: "---...", BBox: models.BoundingBox{X: 20, Y: 130, Width: 40, Height: 16}, Confidence: math.Inf(1)},
			},
		}
		doc, err = analyzer.Process(ctx, raw)
		if err != nil {
			t.Fatalf("malformed OCR should not crash: %v", err)
		}
		if len(doc.Elements) != 3 {
			t.Fatalf("expected 3 sanitized elements, got %d: %+v", len(doc.Elements), doc.Elements)
		}
		if doc.Elements[0].BBox.Width != 80 || doc.Elements[0].BBox.Height != 16 || doc.Elements[0].Confidence != 0 {
			t.Fatalf("expected repaired bbox and sanitized NaN confidence, got %+v", doc.Elements[0])
		}
		if math.Abs(doc.Elements[1].Confidence-0.92) > 0.001 {
			t.Fatalf("expected normalized confidence 0.92, got %v", doc.Elements[1].Confidence)
		}
		if doc.Elements[2].Type != models.ElementUnknown {
			t.Fatalf("expected symbol-only noise classified as unknown, got %s", doc.Elements[2].Type)
		}
	})
}
