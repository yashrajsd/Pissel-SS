package layout

import (
	"context"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

var (
	reBulletPrefix   = regexp.MustCompile(`^(?:[-*•–—▪◦·]|\[\s?[xX ]\s?\])\s+`)
	reOrderedPrefix  = regexp.MustCompile(`^(?:\d+|[a-zA-Z])[.)]\s+`)
	reCodeLikeLine   = regexp.MustCompile(`(?i)^(?:\s*(?:func|package|import|def|class|return|const|let|var|public|private|fn|pub|struct|enum|if|else|for|while|switch|case|try|catch|except|fmt\.|console\.|std::|#include)\b|.*[{};]\s*$|.*\b=>\b.*|^\s*(?://|/\*|\*/|#\S))`)
	reTerminalPrompt = regexp.MustCompile(`^(?:\$\s+\S|>\s+\S|PS\s+[A-Za-z]:\\|C:\\[^>]*>|user@[\w.-]+[:~]|root@[\w.-]+[:~])`)
	reWarningLine    = regexp.MustCompile(`(?i)^(?:\[?\s*(?:warning|warn|error|err|fatal|critical|caution|alert|panic|exception|traceback)\s*\]?[:!]|\b(?:warning|error|fatal|panic|caution)\s*:)`)
	reLinkLine       = regexp.MustCompile(`^https?://\S+$`)
	reHasAlphaNum    = regexp.MustCompile(`[\p{L}\p{N}]`)
)

// GeometricAnalyzer implements deterministic layout analysis, column detection,
// table reconstruction, reading order, list grouping, heading detection, and code-block grouping.
type GeometricAnalyzer struct{}

// NewGeometricAnalyzer returns the default deterministic layout processor.
func NewGeometricAnalyzer() *GeometricAnalyzer { return &GeometricAnalyzer{} }

// Ensure GeometricAnalyzer satisfies document.LayoutProcessor.
var _ document.LayoutProcessor = (*GeometricAnalyzer)(nil)

// Process turns raw OCR output into a structured Document preserving original bounding boxes.
func (a *GeometricAnalyzer) Process(ctx context.Context, raw *models.OCRResult) (*models.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	doc := &models.Document{
		SchemaVersion: models.CurrentSchemaVersion,
		Elements:      []*models.Element{},
	}
	if raw == nil {
		return doc, nil
	}
	doc.Width = raw.ImageWidth
	doc.Height = raw.ImageHeight
	if len(raw.Lines) == 0 {
		return doc, nil
	}

	medianH := estimateBodyLineHeight(raw.Lines)
	if medianH <= 0 {
		medianH = 16
	}

	segments := buildSegments(raw.Lines, medianH)
	if len(segments) == 0 {
		return doc, nil
	}

	if doc.Width <= 0 || doc.Height <= 0 {
		boxes := make([]models.BoundingBox, len(segments))
		for i, s := range segments {
			boxes[i] = s.BBox
		}
		all := models.UnionBoxes(boxes)
		if doc.Width <= 0 {
			doc.Width = all.Right()
		}
		if doc.Height <= 0 {
			doc.Height = all.Bottom()
		}
	}

	seq := 0
	nextID := func() string {
		seq++
		return formatElemID("el", seq)
	}

	regions := splitColumnsPartitions(segments, doc.Width, medianH)
	var flat []*models.Element

	for regIdx, reg := range regions {
		for colIdx, colSegs := range reg.Columns {
			if len(colSegs) == 0 {
				continue
			}
			rows := groupIntoVisualRows(colSegs, medianH)
			elems := processColumnRows(rows, medianH, doc.Width, nextID)
			for _, el := range elems {
				el.SetMeta("region", regIdx+1)
				if len(reg.Columns) > 1 {
					el.SetMeta("column", colIdx+1)
				}
				flat = append(flat, el)
			}
		}
	}

	doc.Elements = BuildSectionTree(flat, nextID)
	doc.RawOCR = raw

	return doc, nil
}

// groupIntoVisualRows clusters horizontal segments that share the same visual baseline.
func groupIntoVisualRows(segs []lineSegment, medianH float64) []visualRow {
	if len(segs) == 0 {
		return nil
	}
	sorted := make([]lineSegment, len(segs))
	copy(sorted, segs)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sameLineBaseline(sorted[i].BBox, sorted[j].BBox, medianH) {
			return sorted[i].BBox.X < sorted[j].BBox.X
		}
		if sorted[i].BBox.Y != sorted[j].BBox.Y {
			return sorted[i].BBox.Y < sorted[j].BBox.Y
		}
		return sorted[i].BBox.X < sorted[j].BBox.X
	})

	var rows []visualRow
	for _, s := range sorted {
		placed := false
		for i := len(rows) - 1; i >= 0; i-- {
			if sameLineBaseline(rows[i].BBox, s.BBox, medianH) {
				rows[i].Segments = append(rows[i].Segments, s)
				rows[i].BBox = rows[i].BBox.Union(s.BBox)
				placed = true
				break
			}
			if rows[i].BBox.Bottom() < s.BBox.Y-int(medianH*2) {
				break
			}
		}
		if !placed {
			rows = append(rows, visualRow{
				BBox:     s.BBox,
				Segments: []lineSegment{s},
			})
		}
	}

	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].BBox.Y < rows[j].BBox.Y
	})
	for i := range rows {
		sort.SliceStable(rows[i].Segments, func(a, b int) bool {
			return rows[i].Segments[a].BBox.X < rows[i].Segments[b].BBox.X
		})
	}
	return rows
}

func processColumnRows(rows []visualRow, medianH float64, pageWidth int, nextID func() string) []*models.Element {
	if len(rows) == 0 {
		return nil
	}

	normalPitch := estimateNormalRowPitch(rows, medianH)

	var out []*models.Element
	i := 0
	for i < len(rows) {
		// 1. Check for a consecutive run of multi-segment rows that form a table.
		if len(rows[i].Segments) >= 2 {
			j := i
			for j < len(rows) {
				if j > i {
					gap := rows[j].BBox.Y - rows[j-1].BBox.Bottom()
					if float64(gap) > medianH*3.5+16 {
						break
					}
				}
				if len(rows[j].Segments) >= 2 {
					j++
					continue
				}
				// Allow a single sparse row in the middle if the next row is multi-segment.
				if j+1 < len(rows) && len(rows[j+1].Segments) >= 2 {
					j++
					continue
				}
				break
			}
			if j-i >= 2 {
				if tbl, ok := tryBuildTable(rows[i:j], medianH, nextID); ok {
					out = append(out, tbl)
					i = j
					continue
				}
			}
		}

		// Collapse remaining single row into a single logical line preserving spacing.
		line := collapseRow(rows[i])

		// 2. Terminal block check (handled before generic code/paragraph).
		if isTerminalLine(line.Text) {
			j := i + 1
			group := []lineSegment{line}
			for j < len(rows) && len(rows[j].Segments) == 1 {
				gap := rows[j].BBox.Y - rows[j-1].BBox.Bottom()
				if float64(gap) > medianH*2.2 {
					break
				}
				nextLine := collapseRow(rows[j])
				if isHeadingCandidate(nextLine, medianH, i, rows) {
					break
				}
				group = append(group, nextLine)
				j++
			}
			out = append(out, buildIndentedBlock(models.ElementTerminal, group, nextID))
			i = j
			continue
		}

		// 3. Code block check.
		if isCodeLine(line.Text) {
			j := i + 1
			group := []lineSegment{line}
			for j < len(rows) {
				gap := rows[j].BBox.Y - rows[j-1].BBox.Bottom()
				if float64(gap) > medianH*2.0 {
					break
				}
				nextLine := collapseRow(rows[j])
				indented := nextLine.BBox.X > line.BBox.X+int(medianH*0.8)
				if !isCodeLine(nextLine.Text) && !indented && strings.TrimSpace(nextLine.Text) != "}" {
					break
				}
				group = append(group, nextLine)
				j++
			}
			if len(group) >= 2 || hasStrongCodeSignal(line.Text) {
				out = append(out, buildIndentedBlock(models.ElementCode, group, nextID))
				i = j
				continue
			}
		}

		// 4. List check (bullet or numbered, with indentation-based nesting).
		if isListItem(line.Text) {
			j := i + 1
			items := []lineSegment{line}
			for j < len(rows) {
				gap := rows[j].BBox.Y - rows[j-1].BBox.Bottom()
				if float64(gap) > medianH*2.2 {
					break
				}
				nextLine := collapseRow(rows[j])
				if isListItem(nextLine.Text) {
					items = append(items, nextLine)
					j++
					continue
				}
				// Wrapped continuation line tightly below and clearly indented past the item marker.
				if float64(gap) <= medianH*0.95 && nextLine.BBox.X >= items[len(items)-1].BBox.X+int(medianH*0.65) && !isHeadingCandidate(nextLine, medianH, j, rows) {
					last := &items[len(items)-1]
					last.Text += " " + nextLine.Text
					last.BBox = last.BBox.Union(nextLine.BBox)
					j++
					continue
				}
				break
			}
			out = append(out, buildListTree(items, medianH, nextID))
			i = j
			continue
		}

		// 4b. Standalone link or warning/error element.
		if isLinkLine(line.Text) {
			el := &models.Element{
				ID:         nextID(),
				Type:       models.ElementLink,
				Text:       strings.TrimSpace(line.Text),
				BBox:       line.BBox,
				Confidence: line.Confidence,
			}
			el.SetMeta("url", strings.TrimSpace(line.Text))
			out = append(out, el)
			i++
			continue
		}
		if isWarningLine(line.Text) {
			el := &models.Element{
				ID:         nextID(),
				Type:       models.ElementWarning,
				Text:       strings.TrimSpace(line.Text),
				BBox:       line.BBox,
				Confidence: line.Confidence,
			}
			lower := strings.ToLower(line.Text)
			if strings.Contains(lower, "error") || strings.Contains(lower, "fatal") || strings.Contains(lower, "panic") || strings.Contains(lower, "exception") {
				el.SetMeta("severity", "error")
			} else {
				el.SetMeta("severity", "warning")
			}
			out = append(out, el)
			i++
			continue
		}

		// 5. Heading check.
		if isHeadingCandidate(line, medianH, i, rows) {
			level := headingLevel(line.BBox.Height, medianH)
			el := &models.Element{
				ID:         nextID(),
				Type:       models.ElementHeading,
				Text:       line.Text,
				BBox:       line.BBox,
				Confidence: line.Confidence,
			}
			el.SetMeta("level", level)
			out = append(out, el)
			i++
			continue
		}

		// 6. Unclassifiable symbol-only noise -> unknown.
		if !reHasAlphaNum.MatchString(line.Text) {
			out = append(out, &models.Element{
				ID:         nextID(),
				Type:       models.ElementUnknown,
				Text:       line.Text,
				BBox:       line.BBox,
				Confidence: line.Confidence,
			})
			i++
			continue
		}

		// 7. Paragraph grouping (using line-height-normalized spacing, pitch, font size, indentation, and alignment).
		j := i + 1
		para := []lineSegment{line}
		for j < len(rows) {
			if len(rows[j].Segments) >= 2 {
				break
			}
			nextLine := collapseRow(rows[j])
			if isParagraphBoundary(para, nextLine, medianH, normalPitch) {
				break
			}
			// Do not absorb headings, list items, links, warnings, code lines, or terminal commands into a paragraph.
			if isHeadingCandidate(nextLine, medianH, j, rows) ||
				isListItem(nextLine.Text) ||
				isLinkLine(nextLine.Text) ||
				isWarningLine(nextLine.Text) ||
				isTerminalLine(nextLine.Text) ||
				hasStrongCodeSignal(nextLine.Text) ||
				!reHasAlphaNum.MatchString(nextLine.Text) {
				break
			}
			para = append(para, nextLine)
			j++
		}
		out = append(out, buildParagraphElement(para, nextID))
		i = j
	}

	return out
}

func collapseRow(r visualRow) lineSegment {
	if len(r.Segments) == 1 {
		return r.Segments[0]
	}
	parts := make([]string, len(r.Segments))
	var confSum float64
	var confN int
	var words []models.OCRWord
	for i, s := range r.Segments {
		parts[i] = s.Text
		words = append(words, s.Words...)
		if s.Confidence > 0 {
			confSum += s.Confidence
			confN++
		}
	}
	conf := 0.0
	if confN > 0 {
		conf = confSum / float64(confN)
	}
	return lineSegment{
		Text:       strings.Join(parts, "  "),
		BBox:       r.BBox,
		Confidence: conf,
		Words:      words,
	}
}

func buildParagraphElement(lines []lineSegment, nextID func() string) *models.Element {
	parts := make([]string, len(lines))
	boxes := make([]models.BoundingBox, len(lines))
	var confSum float64
	var confN int
	for i, l := range lines {
		parts[i] = l.Text
		boxes[i] = l.BBox
		if l.Confidence > 0 {
			confSum += l.Confidence
			confN++
		}
	}
	conf := 0.0
	if confN > 0 {
		conf = confSum / float64(confN)
	}
	el := &models.Element{
		ID:         nextID(),
		Type:       models.ElementParagraph,
		Text:       strings.Join(parts, " "),
		BBox:       models.UnionBoxes(boxes),
		Confidence: conf,
	}
	el.SetMeta("line_count", len(lines))
	return el
}

func buildListElement(items []lineSegment, ordered bool, nextID func() string) *models.Element {
	boxes := make([]models.BoundingBox, len(items))
	children := make([]*models.Element, len(items))
	textLines := make([]string, len(items))
	var confSum float64
	var confN int
	for i, item := range items {
		boxes[i] = item.BBox
		cleaned := stripListMarker(item.Text)
		textLines[i] = item.Text
		ch := &models.Element{
			ID:         nextID(),
			Type:       models.ElementParagraph,
			Text:       cleaned,
			BBox:       item.BBox,
			Confidence: item.Confidence,
		}
		ch.SetMeta("list_item", true)
		children[i] = ch
		if item.Confidence > 0 {
			confSum += item.Confidence
			confN++
		}
	}
	conf := 0.0
	if confN > 0 {
		conf = confSum / float64(confN)
	}
	el := &models.Element{
		ID:         nextID(),
		Type:       models.ElementList,
		Text:       strings.Join(textLines, "\n"),
		BBox:       models.UnionBoxes(boxes),
		Confidence: conf,
		Children:   children,
	}
	el.SetMeta("ordered", ordered)
	return el
}

func buildIndentedBlock(elType models.ElementType, lines []lineSegment, nextID func() string) *models.Element {
	minX := lines[0].BBox.X
	boxes := make([]models.BoundingBox, len(lines))
	var charWidthSum float64
	var charWidthN int
	var confSum float64
	var confN int

	for i, l := range lines {
		if l.BBox.X < minX {
			minX = l.BBox.X
		}
		boxes[i] = l.BBox
		if runeLen := len([]rune(l.Text)); runeLen > 0 && l.BBox.Width > 0 {
			charWidthSum += float64(l.BBox.Width) / float64(runeLen)
			charWidthN++
		}
		if l.Confidence > 0 {
			confSum += l.Confidence
			confN++
		}
	}
	estCharW := 8.0
	if charWidthN > 0 {
		estCharW = charWidthSum / float64(charWidthN)
		if estCharW < 4.0 {
			estCharW = 4.0
		}
	}

	outLines := make([]string, len(lines))
	for i, l := range lines {
		dx := l.BBox.X - minX
		indent := 0
		if dx > int(estCharW*1.5) {
			indent = int(math.Round(float64(dx) / estCharW))
			if indent > 24 {
				indent = 24
			}
		}
		outLines[i] = strings.Repeat(" ", indent) + l.Text
	}
	conf := 0.0
	if confN > 0 {
		conf = confSum / float64(confN)
	}
	return &models.Element{
		ID:         nextID(),
		Type:       elType,
		Text:       strings.Join(outLines, "\n"),
		BBox:       models.UnionBoxes(boxes),
		Confidence: conf,
	}
}

func isListItem(text string) bool {
	t := strings.TrimSpace(text)
	return reBulletPrefix.MatchString(t) || reOrderedPrefix.MatchString(t)
}

func stripListMarker(text string) string {
	t := strings.TrimSpace(text)
	t = reBulletPrefix.ReplaceAllString(t, "")
	t = reOrderedPrefix.ReplaceAllString(t, "")
	return strings.TrimSpace(t)
}

func isCodeLine(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	return reCodeLikeLine.MatchString(t)
}

func hasStrongCodeSignal(text string) bool {
	t := strings.TrimSpace(text)
	if strings.Contains(t, "=>") || strings.Contains(t, ":=") || strings.Contains(t, "::") ||
		strings.Contains(t, "->") || strings.HasPrefix(t, "func ") ||
		strings.HasPrefix(t, "def ") || strings.HasPrefix(t, "#include") ||
		strings.HasPrefix(t, "package ") || strings.HasPrefix(t, "import ") ||
		strings.HasPrefix(t, "fn ") || strings.HasSuffix(t, ";") || strings.HasSuffix(t, "{") {
		return true
	}
	return false
}

func isTerminalLine(text string) bool {
	return reTerminalPrompt.MatchString(strings.TrimSpace(text))
}

func isWarningLine(text string) bool {
	return reWarningLine.MatchString(strings.TrimSpace(text))
}

func isLinkLine(text string) bool {
	return reLinkLine.MatchString(strings.TrimSpace(text))
}

func isHeadingCandidate(line lineSegment, medianH float64, idx int, rows []visualRow) bool {
	t := strings.TrimSpace(line.Text)
	if t == "" || len(t) > 120 {
		return false
	}
	if isListItem(t) || isTerminalLine(t) || hasStrongCodeSignal(t) || isLinkLine(t) || isWarningLine(t) || !reHasAlphaNum.MatchString(t) {
		return false
	}
	lineH := effectiveLineHeight(line)
	ratio := lineH / medianH
	// Require a clear size jump so tight-ink descender variation (e.g. 12px vs 16px)
	// never promotes a normal body line to a heading.
	if ratio >= 1.42 {
		return true
	}
	// Short standalone line with no ending punctuation and generous gap above & below.
	if strings.HasSuffix(t, ".") || strings.HasSuffix(t, ",") || strings.HasSuffix(t, ";") {
		return false
	}
	if len(strings.Fields(t)) <= 8 && idx+1 < len(rows) {
		gapBelow := float64(rows[idx+1].BBox.Y - line.BBox.Bottom())
		gapAbove := medianH * 2
		if idx > 0 {
			gapAbove = float64(line.BBox.Y - rows[idx-1].BBox.Bottom())
		}
		if ratio >= 1.18 && gapBelow >= medianH*0.75 && gapAbove >= medianH*0.75 {
			return true
		}
	}
	return false
}

func headingLevel(height int, medianH float64) int {
	if medianH <= 0 {
		return 2
	}
	ratio := float64(height) / medianH
	switch {
	case ratio >= 1.85:
		return 1
	case ratio >= 1.38:
		return 2
	default:
		return 3
	}
}

func estimateMedianLineHeight(lines []models.OCRLine) float64 {
	heights := make([]float64, 0, len(lines))
	for _, l := range lines {
		b := sanitizeBox(l.BBox)
		if b.Height > 0 {
			heights = append(heights, float64(b.Height))
		} else {
			for _, w := range l.Words {
				wb := sanitizeBox(w.BBox)
				if wb.Height > 0 {
					heights = append(heights, float64(wb.Height))
				}
			}
		}
	}
	return medianFloat(heights)
}

func medianFloat(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := make([]float64, len(vals))
	copy(cp, vals)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 0 {
		return (cp[mid-1] + cp[mid]) / 2.0
	}
	return cp[mid]
}
