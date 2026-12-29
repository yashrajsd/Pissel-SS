package layout

import (
	"math"
	"sort"
	"strings"

	"github.com/yashrajsd/pissel/pkg/models"
)

// sanitizeConfidence clamps malformed/NaN confidence values into [0, 1].
func sanitizeConfidence(c float64) float64 {
	if math.IsNaN(c) || math.IsInf(c, 0) || c < 0 {
		return 0
	}
	if c > 1 {
		// Some OCR engines report 0..100 percentages; normalize conservatively.
		if c <= 100 {
			return c / 100.0
		}
		return 1.0
	}
	return c
}

// sanitizeBox repairs negative width/height boxes (inverted corners) without shifting valid negative X/Y origins.
func sanitizeBox(b models.BoundingBox) models.BoundingBox {
	if b.Width < 0 {
		b.X += b.Width
		b.Width = -b.Width
	}
	if b.Height < 0 {
		b.Y += b.Height
		b.Height = -b.Height
	}
	return b
}

// sameLineBaseline reports whether word b belongs to the same visual line as lineBox
// considering vertical overlap, baseline alignment (crucial for mixed font sizes),
// and center proximity.
func sameLineBaseline(lineBox, wordBox models.BoundingBox, medianH float64) bool {
	if lineBox.IsEmpty() || wordBox.IsEmpty() {
		return false
	}

	minH := float64(min(lineBox.Height, wordBox.Height))
	if minH <= 0 {
		minH = medianH
	}
	maxH := float64(max(lineBox.Height, wordBox.Height))

	// 1. Strong vertical overlap relative to the smaller box handles mixed font sizes.
	overlapRatio := lineBox.VerticalOverlapRatio(wordBox)
	if overlapRatio >= 0.45 {
		return true
	}

	// 2. Baseline alignment (bottom edges close relative to font height).
	// Mixed-size glyphs on the same line (e.g. a 32px heading word beside an 16px word)
	// share roughly the same bottom edge even when their centers differ.
	baselineDiff := math.Abs(float64(lineBox.Bottom() - wordBox.Bottom()))
	baselineTol := math.Max(minH*0.35, 4.0)
	if overlapRatio >= 0.2 && baselineDiff <= baselineTol {
		return true
	}
	if maxH >= minH*1.5 && baselineDiff <= math.Max(minH*0.45, 5.0) {
		return true
	}

	// 3. Center-Y proximity fallback for slightly jittered OCR boxes of similar size.
	centerDiff := math.Abs(lineBox.CenterY() - wordBox.CenterY())
	if maxH <= minH*1.5 && centerDiff <= math.Max(minH*0.42, 4.0) {
		return true
	}

	return false
}

// GroupWordsIntoLines groups individual OCR words into ordered OCRLine values using
// vertical overlap, baseline alignment, and horizontal distances.
// Original word bounding boxes and confidence values are preserved.
func GroupWordsIntoLines(words []models.OCRWord, medianH float64) []models.OCRLine {
	cleaned := make([]models.OCRWord, 0, len(words))
	heights := make([]float64, 0, len(words))
	for _, w := range words {
		txt := strings.TrimSpace(w.Text)
		if txt == "" {
			continue
		}
		cw := models.OCRWord{
			Text:       txt,
			BBox:       sanitizeBox(w.BBox),
			Confidence: sanitizeConfidence(w.Confidence),
		}
		if !cw.BBox.IsEmpty() {
			heights = append(heights, float64(cw.BBox.Height))
		}
		cleaned = append(cleaned, cw)
	}
	if len(cleaned) == 0 {
		return nil
	}

	if medianH <= 0 {
		medianH = medianFloat(heights)
		if medianH <= 0 {
			medianH = 16
		}
	}

	// Sort by baseline/top then X so mixed-font words sharing a bottom edge cluster naturally.
	sort.SliceStable(cleaned, func(i, j int) bool {
		bi, bj := cleaned[i].BBox, cleaned[j].BBox
		if sameLineBaseline(bi, bj, medianH) {
			if bi.X != bj.X {
				return bi.X < bj.X
			}
			return bi.Y < bj.Y
		}
		if bi.Bottom() != bj.Bottom() {
			return bi.Bottom() < bj.Bottom()
		}
		return bi.Y < bj.Y
	})

	type wordGroup struct {
		box   models.BoundingBox
		words []models.OCRWord
	}
	var groups []wordGroup

	for _, w := range cleaned {
		bestIdx := -1
		bestScore := math.MaxFloat64
		for i := len(groups) - 1; i >= 0; i-- {
			g := &groups[i]
			if !sameLineBaseline(g.box, w.BBox, medianH) {
				if g.box.Bottom() < w.BBox.Y-int(medianH*3) {
					break
				}
				continue
			}
			// Prefer the group with closest baseline alignment.
			score := math.Abs(float64(g.box.Bottom() - w.BBox.Bottom()))
			if score < bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			groups[bestIdx].words = append(groups[bestIdx].words, w)
			groups[bestIdx].box = groups[bestIdx].box.Union(w.BBox)
		} else {
			groups = append(groups, wordGroup{
				box:   w.BBox,
				words: []models.OCRWord{w},
			})
		}
	}

	// Within each visual line, sort words left-to-right and split wide horizontal gaps
	// so multi-column text or table cells on the same baseline remain distinct lines.
	splitGapBase := max(int(math.Round(medianH*1.9)), 24)
	lines := make([]models.OCRLine, 0, len(groups))

	for _, g := range groups {
		sort.SliceStable(g.words, func(i, j int) bool {
			if g.words[i].BBox.X != g.words[j].BBox.X {
				return g.words[i].BBox.X < g.words[j].BBox.X
			}
			return g.words[i].BBox.Y < g.words[j].BBox.Y
		})

		var cur []models.OCRWord
		flush := func() {
			if len(cur) == 0 {
				return
			}
			parts := make([]string, len(cur))
			boxes := make([]models.BoundingBox, 0, len(cur))
			var confSum float64
			var confN int
			for i, w := range cur {
				parts[i] = w.Text
				if !w.BBox.IsEmpty() {
					boxes = append(boxes, w.BBox)
				}
				if w.Confidence > 0 {
					confSum += w.Confidence
					confN++
				}
			}
			conf := 0.0
			if confN > 0 {
				conf = confSum / float64(confN)
			}
			lines = append(lines, models.OCRLine{
				Text:       strings.Join(parts, " "),
				BBox:       models.UnionBoxes(boxes),
				Confidence: conf,
				Words:      append([]models.OCRWord(nil), cur...),
			})
			cur = nil
		}

		for _, w := range g.words {
			if len(cur) > 0 {
				prev := cur[len(cur)-1]
				gap := prev.BBox.HorizontalGap(w.BBox)
				localH := float64(max(prev.BBox.Height, w.BBox.Height))
				threshold := splitGapBase
				if localH > 0 {
					if t := int(math.Round(localH * 1.9)); t > threshold {
						threshold = t
					}
				}
				if gap > threshold {
					flush()
				}
			}
			cur = append(cur, w)
		}
		flush()
	}

	sort.SliceStable(lines, func(i, j int) bool {
		if sameLineBaseline(lines[i].BBox, lines[j].BBox, medianH) {
			return lines[i].BBox.X < lines[j].BBox.X
		}
		return lines[i].BBox.Y < lines[j].BBox.Y
	})
	return lines
}

// buildSegments sanitizes raw OCR lines and produces horizontal segments while preserving
// original word bounding boxes and confidence. If a line carries ungrouped/mixed-font words,
// GroupWordsIntoLines is applied cleanly so word-to-line geometry stays accurate.
func buildSegments(lines []models.OCRLine, medianH float64) []lineSegment {
	var segs []lineSegment
	splitGap := max(int(math.Round(medianH*1.9)), 24)

	for _, line := range lines {
		lineBox := sanitizeBox(line.BBox)
		lineConf := sanitizeConfidence(line.Confidence)
		lineText := strings.TrimSpace(line.Text)

		if lineText == "" && len(line.Words) == 0 {
			continue
		}
		if len(line.Words) == 0 {
			if lineBox.IsEmpty() {
				continue
			}
			segs = append(segs, lineSegment{
				Text:       lineText,
				BBox:       lineBox,
				Confidence: lineConf,
			})
			continue
		}

		// Clean words preserving original boxes (repairing only inverted negative w/h).
		words := make([]models.OCRWord, 0, len(line.Words))
		for _, w := range line.Words {
			txt := strings.TrimSpace(w.Text)
			if txt == "" {
				continue
			}
			wb := sanitizeBox(w.BBox)
			wc := sanitizeConfidence(w.Confidence)
			if wc == 0 && lineConf > 0 {
				wc = lineConf
			}
			words = append(words, models.OCRWord{
				Text:       txt,
				BBox:       wb,
				Confidence: wc,
			})
		}
		if len(words) == 0 {
			if lineText != "" && !lineBox.IsEmpty() {
				segs = append(segs, lineSegment{
					Text:       lineText,
					BBox:       lineBox,
					Confidence: lineConf,
				})
			}
			continue
		}

		// Detect whether words within this line actually span multiple baselines
		// (e.g., an OCR engine that dumped ungrouped words into a single line).
		hasMultipleBaselines := false
		if len(words) >= 2 && !words[0].BBox.IsEmpty() {
			ref := words[0].BBox
			for _, w := range words[1:] {
				if !w.BBox.IsEmpty() && !sameLineBaseline(ref, w.BBox, medianH) {
					hasMultipleBaselines = true
					break
				}
			}
		}

		if hasMultipleBaselines {
			regrouped := GroupWordsIntoLines(words, medianH)
			for _, rl := range regrouped {
				segs = append(segs, lineSegment{
					Text:       rl.Text,
					BBox:       rl.BBox,
					Confidence: rl.Confidence,
					Words:      rl.Words,
				})
			}
			continue
		}

		sort.SliceStable(words, func(i, j int) bool {
			if words[i].BBox.X != words[j].BBox.X {
				return words[i].BBox.X < words[j].BBox.X
			}
			return words[i].BBox.Y < words[j].BBox.Y
		})

		var cur []models.OCRWord
		flush := func() {
			if len(cur) == 0 {
				return
			}
			parts := make([]string, len(cur))
			boxes := make([]models.BoundingBox, 0, len(cur))
			var confSum float64
			var confN int
			for i, w := range cur {
				parts[i] = w.Text
				if !w.BBox.IsEmpty() {
					boxes = append(boxes, w.BBox)
				}
				if w.Confidence > 0 {
					confSum += w.Confidence
					confN++
				}
			}
			conf := lineConf
			if confN > 0 {
				conf = confSum / float64(confN)
			}
			bbox := models.UnionBoxes(boxes)
			if bbox.IsEmpty() {
				bbox = lineBox
			}
			if bbox.IsEmpty() {
				cur = nil
				return
			}
			segs = append(segs, lineSegment{
				Text:       strings.TrimSpace(strings.Join(parts, " ")),
				BBox:       bbox,
				Confidence: conf,
				Words:      append([]models.OCRWord(nil), cur...),
			})
			cur = nil
		}

		for _, w := range words {
			if len(cur) > 0 && !w.BBox.IsEmpty() && !cur[len(cur)-1].BBox.IsEmpty() {
				prev := cur[len(cur)-1]
				gap := prev.BBox.HorizontalGap(w.BBox)
				localH := float64(max(prev.BBox.Height, w.BBox.Height))
				threshold := splitGap
				if localH > 0 {
					if t := int(math.Round(localH * 1.9)); t > threshold {
						threshold = t
					}
				}
				if gap > threshold {
					flush()
				}
			}
			cur = append(cur, w)
		}
		flush()
	}

	return segs
}
