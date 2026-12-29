package layout

import (
	"math"
	"sort"

	"github.com/yashrajsd/pissel/pkg/models"
)

// effectiveLineHeight returns a robust estimate of a line's font height using
// word-level bounding boxes when available (ignoring tiny punctuation boxes).
func effectiveLineHeight(seg lineSegment) float64 {
	if len(seg.Words) > 0 {
		heights := make([]float64, 0, len(seg.Words))
		for _, w := range seg.Words {
			if w.BBox.Height <= 0 {
				continue
			}
			// Skip single-character punctuation boxes so they do not skew height down.
			if len([]rune(w.Text)) == 1 && !reHasAlphaNum.MatchString(w.Text) {
				continue
			}
			heights = append(heights, float64(w.BBox.Height))
		}
		if len(heights) > 0 {
			// Upper-ish quartile resists tight-ink boxes from words lacking ascenders/descenders.
			sort.Float64s(heights)
			idx := (len(heights) * 3) / 4
			if idx >= len(heights) {
				idx = len(heights) - 1
			}
			return heights[idx]
		}
	}
	return float64(seg.BBox.Height)
}

// estimateNormalLinePitch computes the typical top-to-top vertical pitch between
// consecutive body lines inside the same column/region.
// Returns 0 if fewer than 2 tightly spaced pairs exist.
func estimateNormalLinePitch(lines []lineSegment, medianH float64) float64 {
	if len(lines) < 2 || medianH <= 0 {
		return 0
	}
	var pitches []float64
	for i := 1; i < len(lines); i++ {
		prev, cur := lines[i-1], lines[i]
		refH := math.Max(medianH, math.Max(effectiveLineHeight(prev), effectiveLineHeight(cur)))
		if refH <= 0 {
			continue
		}
		edgeGap := float64(cur.BBox.Y - prev.BBox.Bottom())
		pitch := float64(cur.BBox.Y - prev.BBox.Y)
		// Only sample plausible intra-paragraph line steps (ignore huge blank gaps and overlapping boxes).
		if pitch > 0 && edgeGap >= -refH*0.25 && edgeGap <= refH*1.15 {
			pitches = append(pitches, pitch)
		}
	}
	if len(pitches) == 0 {
		return 0
	}
	sort.Float64s(pitches)
	// Use lower median so occasional paragraph gaps do not inflate the baseline line pitch.
	idx := (len(pitches) - 1) / 2
	return pitches[idx]
}

// estimateNormalRowPitch computes normal top-to-top vertical pitch across visual rows
// in a column/region (considering only single-segment body-sized rows).
func estimateNormalRowPitch(rows []visualRow, medianH float64) float64 {
	if len(rows) < 2 || medianH <= 0 {
		return 0
	}
	var lines []lineSegment
	for _, r := range rows {
		if len(r.Segments) == 1 {
			lines = append(lines, r.Segments[0])
		}
	}
	return estimateNormalLinePitch(lines, medianH)
}

// isFontSizeChange reports whether next has a genuinely different font size from the
// current paragraph lines, tolerating tight-ink OCR height differences caused solely
// by ascenders/descenders (e.g., 12px no-descender vs 16px full-height = 1.33x).
func isFontSizeChange(para []lineSegment, next lineSegment, medianH float64, edgeGapRatio float64) bool {
	if len(para) == 0 {
		return false
	}
	// Compute reference font height across existing paragraph lines.
	var maxParaH float64
	var sumH float64
	var countH int
	for _, l := range para {
		h := effectiveLineHeight(l)
		if h <= 0 {
			continue
		}
		if h > maxParaH {
			maxParaH = h
		}
		sumH += h
		countH++
	}
	nextH := effectiveLineHeight(next)
	if countH == 0 || nextH <= 0 {
		return false
	}
	avgH := sumH / float64(countH)
	refH := math.Max(avgH, maxParaH)
	if refH <= 0 {
		return false
	}

	// Strong unambiguous font-size change (e.g. heading <-> body, body <-> footnote).
	ratioToRef := nextH / refH
	ratioToAvg := nextH / avgH
	if ratioToRef >= 1.48 || ratioToRef <= 0.60 {
		return true
	}
	// Moderate height jump only breaks a paragraph when ALSO supported by vertical spacing
	// or when the paragraph has already established consistent height across multiple lines.
	if ratioToAvg >= 1.35 && edgeGapRatio >= 0.70 {
		// Guard against a single descender-less first line (e.g., 12px -> 16px when medianH >= 14).
		if len(para) == 1 && medianH > 0 && nextH/medianH <= 1.25 {
			return false
		}
		return true
	}
	if ratioToRef <= 0.70 && edgeGapRatio >= 0.70 {
		return true
	}
	return false
}

// isParagraphBoundary decides whether next starts a new paragraph after para,
// using strictly line-height-normalized geometry (no fixed pixel thresholds):
//   - Vertical whitespace relative to local line pitch and effective line height.
//   - Font size change tolerant of tight-ink ascender/descender differences.
//   - Horizontal indentation and alignment shifts (allowing classic first-line indent).
//
// Sentence-ending punctuation ('.', '!', '?') NEVER independently triggers a break.
func isParagraphBoundary(para []lineSegment, next lineSegment, medianH, normalPitch float64) bool {
	if len(para) == 0 {
		return false
	}
	prev := para[len(para)-1]
	first := para[0]

	prevH := effectiveLineHeight(prev)
	nextH := effectiveLineHeight(next)
	// Use max of medianH and pair average so a tight descender-less line cannot inflate ratios.
	refH := math.Max(medianH, (prevH+nextH)/2.0)
	if refH <= 0 {
		refH = math.Max(prevH, nextH)
	}
	if refH <= 0 {
		return false
	}

	// 1. Vertical spacing relative to line height & local line pitch.
	edgeGap := float64(next.BBox.Y - prev.BBox.Bottom())
	edgeGapRatio := edgeGap / refH
	pitch := float64(next.BBox.Y - prev.BBox.Y)

	if normalPitch > 0 && pitch > 0 {
		pitchRatio := pitch / normalPitch
		// Clearly larger line-to-line step than typical wrapped lines in this column/region.
		if pitchRatio > 1.38 && edgeGapRatio > 0.65 {
			return true
		}
	}
	// Even without a reliable intra-paragraph pitch sample (e.g. two single-line paragraphs),
	// visible blank space wider than one full line height separates paragraphs.
	if edgeGapRatio > 1.08 {
		return true
	}

	// 2. Font-size change (descender-tolerant).
	if isFontSizeChange(para, next, medianH, edgeGapRatio) {
		return true
	}

	// 3. Indentation & horizontal alignment shift (normalized strictly by refH).
	indentTol := refH * 1.15
	dxFromFirst := float64(next.BBox.X - first.BBox.X)
	dxFromPrev := float64(next.BBox.X - prev.BBox.X)

	// Allow a classic first-line indent (line 1 indented right of line 2's margin).
	if len(para) == 1 && dxFromFirst < -indentTol && math.Abs(dxFromFirst) <= refH*4.5 {
		return false
	}

	// Sudden inward indent after a left-aligned line starts a new paragraph or block.
	if dxFromPrev > indentTol {
		return true
	}

	// Once body margin is established on line 2, an outward shift breaks the paragraph.
	if len(para) >= 2 {
		bodyMarginX := para[1].BBox.X
		if math.Abs(float64(next.BBox.X-bodyMarginX)) > indentTol {
			return true
		}
	}

	// 4. Horizontal alignment mismatch (e.g., left-aligned vs centered/right-aligned lines).
	if prev.BBox.Width > 0 && next.BBox.Width > 0 {
		widthRatio := float64(min(prev.BBox.Width, next.BBox.Width)) / float64(max(prev.BBox.Width, next.BBox.Width))
		centerShift := math.Abs(next.BBox.CenterX() - prev.BBox.CenterX())
		if widthRatio >= 0.70 && math.Abs(dxFromPrev) > indentTol && centerShift > refH*2.5 {
			return true
		}
	}

	return false
}

// GroupLinesIntoParagraphs partitions ordered line segments into logical paragraph groups
// using line-height-normalized vertical spacing, font size, indentation, and alignment.
// Original line text and bounding boxes are never discarded or altered.
func GroupLinesIntoParagraphs(lines []lineSegment, medianH float64) [][]lineSegment {
	if len(lines) == 0 {
		return nil
	}
	if medianH <= 0 {
		heights := make([]float64, 0, len(lines))
		for _, l := range lines {
			if h := effectiveLineHeight(l); h > 0 {
				heights = append(heights, h)
			}
		}
		medianH = medianFloat(heights)
		if medianH <= 0 {
			medianH = 16
		}
	}

	normalPitch := estimateNormalLinePitch(lines, medianH)

	var groups [][]lineSegment
	cur := []lineSegment{lines[0]}
	for _, next := range lines[1:] {
		if isParagraphBoundary(cur, next, medianH, normalPitch) {
			groups = append(groups, cur)
			cur = []lineSegment{next}
		} else {
			cur = append(cur, next)
		}
	}
	groups = append(groups, cur)
	return groups
}

// lineRefHeight computes the effective baseline height for a slice of OCR lines
// using the median of each line's upper-quartile word height.
func estimateBodyLineHeight(lines []models.OCRLine) float64 {
	heights := make([]float64, 0, len(lines))
	for _, l := range lines {
		b := sanitizeBox(l.BBox)
		if len(l.Words) > 0 {
			seg := lineSegment{BBox: b, Words: l.Words}
			if h := effectiveLineHeight(seg); h > 0 {
				heights = append(heights, h)
				continue
			}
		}
		if b.Height > 0 {
			heights = append(heights, float64(b.Height))
		}
	}
	return medianFloat(heights)
}
