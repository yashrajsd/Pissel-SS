package layout

import (
	"sort"
	"strings"

	"github.com/yashrajsd/pissel/pkg/models"
)

// lineSegment represents a contiguous horizontal run of OCR words on one visual row.
// Splitting wide gaps lets multi-column layouts and borderless tables stay intact.
type lineSegment struct {
	Text       string
	BBox       models.BoundingBox
	Confidence float64
	Words      []models.OCRWord
}

// visualRow groups segments that share the same vertical baseline.
type visualRow struct {
	BBox     models.BoundingBox
	Segments []lineSegment
}

// region represents a vertically ordered horizontal zone containing either full-width lines
// or left-to-right column slices (supports 2, 3, or more columns).
type region struct {
	BBox    models.BoundingBox
	Columns [][]lineSegment
}

// splitColumnsPartitions detects horizontal regions and vertical column gutters
// across segments, correctly supporting negative monitor/crop coordinates and
// overlapping bounding boxes.
func splitColumnsPartitions(segments []lineSegment, pageWidth int, medianH float64) []region {
	if len(segments) < 4 {
		return []region{{
			BBox:    segmentBounds(segments),
			Columns: [][]lineSegment{sortReadingOrderSimple(segments)},
		}}
	}

	rows := groupIntoVisualRows(segments, medianH)
	if len(rows) < 2 {
		return []region{{
			BBox:    segmentBounds(segments),
			Columns: [][]lineSegment{sortReadingOrderSimple(segments)},
		}}
	}

	// Compute actual coordinate span so negative X coordinates work identically to positive X.
	minX, maxX := segments[0].BBox.X, segments[0].BBox.Right()
	for _, s := range segments[1:] {
		if s.BBox.X < minX {
			minX = s.BBox.X
		}
		if s.BBox.Right() > maxX {
			maxX = s.BBox.Right()
		}
	}
	spanW := maxX - minX
	effectiveW := spanW
	if pageWidth > effectiveW {
		effectiveW = pageWidth
	}
	if effectiveW <= 0 || spanW <= 0 {
		return []region{{
			BBox:    segmentBounds(segments),
			Columns: [][]lineSegment{sortReadingOrderSimple(segments)},
		}}
	}

	gutterMin := max(int(medianH*2.2), effectiveW/18)
	if gutterMin < 28 {
		gutterMin = 28
	}

	// Separate candidate non-spanning segments. Prefer rows that already carry >= 2 segments
	// so wide single-line banners/headings (e.g. 60-67% of page width) never mask a real column gutter.
	var nonSpanning []lineSegment
	var multiRowSegs []lineSegment
	for _, row := range rows {
		if len(row.Segments) >= 2 {
			multiRowSegs = append(multiRowSegs, row.Segments...)
		} else if row.BBox.Width < int(float64(effectiveW)*0.50) {
			nonSpanning = append(nonSpanning, row.Segments...)
		}
	}
	if len(multiRowSegs) >= 4 {
		nonSpanning = multiRowSegs
	} else {
		nonSpanning = append(nonSpanning, multiRowSegs...)
	}
	if len(nonSpanning) < 4 {
		return []region{{
			BBox:    segmentBounds(segments),
			Columns: [][]lineSegment{sortReadingOrderSimple(segments)},
		}}
	}

	gutters := findVerticalGutters(nonSpanning, minX, maxX, gutterMin)
	if len(gutters) == 0 {
		return []region{{
			BBox:    segmentBounds(segments),
			Columns: [][]lineSegment{sortReadingOrderSimple(segments)},
		}}
	}

	numCols := len(gutters) + 1
	var regions []region
	var curSpanning []lineSegment
	curCols := make([][]lineSegment, numCols)

	flushSpanning := func() {
		if len(curSpanning) > 0 {
			regions = append(regions, region{
				BBox:    segmentBounds(curSpanning),
				Columns: [][]lineSegment{sortReadingOrderSimple(curSpanning)},
			})
			curSpanning = nil
		}
	}

	flushCols := func() {
		nonEmpty := 0
		var all []lineSegment
		for _, c := range curCols {
			if len(c) > 0 {
				nonEmpty++
				all = append(all, c...)
			}
		}
		if nonEmpty == 0 {
			return
		}
		if nonEmpty >= 2 {
			cols := make([][]lineSegment, 0, nonEmpty)
			for _, c := range curCols {
				if len(c) > 0 {
					cols = append(cols, sortReadingOrderSimple(c))
				}
			}
			// Keep table-like bands intact so table reconstruction sees all columns together.
			if looksLikeTableColumns(cols, medianH) {
				regions = append(regions, region{
					BBox:    segmentBounds(all),
					Columns: [][]lineSegment{sortReadingOrderSimple(all)},
				})
			} else {
				regions = append(regions, region{
					BBox:    segmentBounds(all),
					Columns: cols,
				})
			}
		} else {
			regions = append(regions, region{
				BBox:    segmentBounds(all),
				Columns: [][]lineSegment{sortReadingOrderSimple(all)},
			})
		}
		curCols = make([][]lineSegment, numCols)
	}

	for _, row := range rows {
		crosses := false
		for _, seg := range row.Segments {
			for _, gx := range gutters {
				if seg.BBox.X < gx && seg.BBox.Right() > gx {
					crosses = true
					break
				}
			}
			if crosses {
				break
			}
		}
		if crosses {
			flushCols()
			curSpanning = append(curSpanning, row.Segments...)
		} else {
			flushSpanning()
			for _, seg := range row.Segments {
				colIdx := 0
				for colIdx < len(gutters) && seg.BBox.X >= gutters[colIdx] {
					colIdx++
				}
				curCols[colIdx] = append(curCols[colIdx], seg)
			}
		}
	}
	flushCols()
	flushSpanning()

	if len(regions) == 0 {
		return []region{{
			BBox:    segmentBounds(segments),
			Columns: [][]lineSegment{sortReadingOrderSimple(segments)},
		}}
	}
	return regions
}

// findVerticalGutters finds all clear vertical column-separating gaps within [minX..maxX].
// Shifting coordinates by -minX guarantees correct behavior for negative monitor coordinates.
func findVerticalGutters(segs []lineSegment, minX, maxX, minGap int) []int {
	spanW := maxX - minX
	if spanW <= 0 || spanW > 32768 {
		return nil
	}

	occupied := make([]int, spanW)
	for _, s := range segs {
		x0 := max(0, min(s.BBox.X-minX, spanW-1))
		x1 := max(x0+1, min(s.BBox.Right()-minX, spanW))
		for x := x0; x < x1; x++ {
			occupied[x]++
		}
	}

	// Search away from outer margins ([12%..88%]) to support 2-column and 3-column layouts cleanly.
	searchStart := spanW / 8
	searchEnd := (spanW * 7) / 8
	if searchEnd <= searchStart {
		return nil
	}

	type gapRange struct {
		start int
		end   int
	}
	var gaps []gapRange
	inGap := false
	gStart := 0
	for x := searchStart; x < searchEnd; x++ {
		if occupied[x] == 0 {
			if !inGap {
				inGap = true
				gStart = x
			}
		} else if inGap {
			if x-gStart >= minGap {
				gaps = append(gaps, gapRange{gStart, x})
			}
			inGap = false
		}
	}
	if inGap && searchEnd-gStart >= minGap {
		gaps = append(gaps, gapRange{gStart, searchEnd})
	}
	if len(gaps) == 0 {
		return nil
	}

	// Require at least 2 segments in every column bucket formed by the accepted gutters.
	var candidates []int
	for _, g := range gaps {
		candidates = append(candidates, minX+(g.start+g.end)/2)
	}
	sort.Ints(candidates)

	var accepted []int
	for _, gx := range candidates {
		trial := append(append([]int(nil), accepted...), gx)
		sort.Ints(trial)
		counts := make([]int, len(trial)+1)
		for _, s := range segs {
			idx := 0
			for idx < len(trial) && s.BBox.X >= trial[idx] {
				idx++
			}
			counts[idx]++
		}
		allPopulated := true
		for _, c := range counts {
			if c < 2 {
				allPopulated = false
				break
			}
		}
		if allPopulated {
			accepted = trial
		}
	}

	return accepted
}

func looksLikeTableColumns(cols [][]lineSegment, medianH float64) bool {
	if len(cols) < 2 {
		return false
	}

	colRows := make([][]visualRow, len(cols))
	for i, c := range cols {
		colRows[i] = groupIntoVisualRows(c, medianH)
	}

	// If any column contains rows with multiple segments already (e.g. merged sub-columns),
	// keep the band together so table detection clusters all columns consistently.
	for _, rows := range colRows {
		multi := 0
		for _, r := range rows {
			if len(r.Segments) >= 2 {
				multi++
			}
		}
		if multi >= 2 {
			return true
		}
	}

	// Check whether all columns share the exact same number of baseline-aligned rows
	// and carry short cell-like text (<= 2.5 words on average per cell).
	rowCount := len(colRows[0])
	if rowCount < 2 {
		return false
	}
	for i := 1; i < len(colRows); i++ {
		if len(colRows[i]) != rowCount {
			return false
		}
	}

	totalWords := 0
	totalSegs := 0
	for r := 0; r < rowCount; r++ {
		ref := colRows[0][r].BBox
		for c := 0; c < len(colRows); c++ {
			if c > 0 && !sameLineBaseline(ref, colRows[c][r].BBox, medianH) {
				return false
			}
			for _, s := range colRows[c][r].Segments {
				totalWords += len(strings.Fields(s.Text))
				totalSegs++
			}
		}
	}
	if totalSegs == 0 {
		return false
	}
	avgWords := float64(totalWords) / float64(totalSegs)
	return avgWords <= 2.5
}

func segmentBounds(segs []lineSegment) models.BoundingBox {
	if len(segs) == 0 {
		return models.BoundingBox{}
	}
	boxes := make([]models.BoundingBox, len(segs))
	for i, s := range segs {
		boxes[i] = s.BBox
	}
	return models.UnionBoxes(boxes)
}

func sortReadingOrderSimple(segs []lineSegment) []lineSegment {
	out := make([]lineSegment, len(segs))
	copy(out, segs)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].BBox.VerticalOverlapRatio(out[j].BBox) >= 0.5 {
			if out[i].BBox.X != out[j].BBox.X {
				return out[i].BBox.X < out[j].BBox.X
			}
			return out[i].BBox.Y < out[j].BBox.Y
		}
		if out[i].BBox.Y != out[j].BBox.Y {
			return out[i].BBox.Y < out[j].BBox.Y
		}
		return out[i].BBox.X < out[j].BBox.X
	})
	return out
}
