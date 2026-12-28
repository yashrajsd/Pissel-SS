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

// region represents a vertically ordered zone containing either full-width lines
// or left-to-right column slices.
type region struct {
	Columns [][]lineSegment
}

// splitColumnsPartitions detects vertical gutters across segments and splits
// the page into ordered regions (preserving spanning headers/footers above or below columns).
func splitColumnsPartitions(segments []lineSegment, pageWidth int, medianH float64) []region {
	if len(segments) < 4 || pageWidth <= 0 {
		return []region{{Columns: [][]lineSegment{sortReadingOrderSimple(segments)}}}
	}

	// Build visual rows first so we know which rows are spanning vs multi-column.
	rows := groupIntoVisualRows(segments, medianH)
	if len(rows) < 2 {
		return []region{{Columns: [][]lineSegment{sortReadingOrderSimple(segments)}}}
	}

	// Compute a gutter threshold wide enough to avoid splitting normal inter-word spaces.
	gutterMin := max(int(medianH*2.2), pageWidth/18)
	if gutterMin < 28 {
		gutterMin = 28
	}

	// Separate rows that contain multiple wide-gap segments or occupy a clear side.
	// Find candidate vertical gutter X using projection of segments belonging to
	// rows with >= 2 segments OR non-spanning single segments.
	var nonSpanning []lineSegment
	for _, row := range rows {
		if len(row.Segments) >= 2 || row.BBox.Width < int(float64(pageWidth)*0.68) {
			nonSpanning = append(nonSpanning, row.Segments...)
		}
	}
	if len(nonSpanning) < 4 {
		return []region{{Columns: [][]lineSegment{sortReadingOrderSimple(segments)}}}
	}

	// Find widest consistent vertical gap inside the central [20%..80%] of the page.
	gutterX, found := findVerticalGutter(nonSpanning, pageWidth, gutterMin)
	if !found {
		return []region{{Columns: [][]lineSegment{sortReadingOrderSimple(segments)}}}
	}

	// Partition rows into contiguous vertical bands: spanning vs columnar.
	// A row is columnar if no single segment crosses gutterX.
	var regions []region
	var curSpanning []lineSegment
	var curCols [2][]lineSegment

	flushSpanning := func() {
		if len(curSpanning) > 0 {
			regions = append(regions, region{Columns: [][]lineSegment{sortReadingOrderSimple(curSpanning)}})
			curSpanning = nil
		}
	}
	flushCols := func() {
		if len(curCols[0]) == 0 && len(curCols[1]) == 0 {
			return
		}
		// Only keep as 2 columns if both sides have content; otherwise merge.
		if len(curCols[0]) > 0 && len(curCols[1]) > 0 {
			regions = append(regions, region{
				Columns: [][]lineSegment{
					sortReadingOrderSimple(curCols[0]),
					sortReadingOrderSimple(curCols[1]),
				},
			})
		} else {
			combined := append(curCols[0], curCols[1]...)
			regions = append(regions, region{Columns: [][]lineSegment{sortReadingOrderSimple(combined)}})
		}
		curCols[0] = nil
		curCols[1] = nil
	}

	for _, row := range rows {
		crosses := false
		for _, seg := range row.Segments {
			if seg.BBox.X < gutterX && seg.BBox.Right() > gutterX {
				crosses = true
				break
			}
		}
		if crosses {
			flushCols()
			curSpanning = append(curSpanning, row.Segments...)
		} else {
			flushSpanning()
			for _, seg := range row.Segments {
				if seg.BBox.Right() <= gutterX {
					curCols[0] = append(curCols[0], seg)
				} else {
					curCols[1] = append(curCols[1], seg)
				}
			}
		}
	}
	flushCols()
	flushSpanning()

	// Sanity check: if a candidate 2-column band actually looks like a table
	// (matching Y baselines across rows AND short cell-like segments or 3+ aligned columns),
	// keep all segments together so table detection reconstructs every column!
	for i := range regions {
		if len(regions[i].Columns) == 2 && looksLikeTableBand(regions[i].Columns[0], regions[i].Columns[1], medianH) {
			merged := append([]lineSegment{}, regions[i].Columns[0]...)
			merged = append(merged, regions[i].Columns[1]...)
			regions[i].Columns = [][]lineSegment{sortReadingOrderSimple(merged)}
		}
	}

	if len(regions) == 0 {
		return []region{{Columns: [][]lineSegment{sortReadingOrderSimple(segments)}}}
	}
	return regions
}

func findVerticalGutter(segs []lineSegment, pageWidth, minGap int) (int, bool) {
	if pageWidth <= 0 || pageWidth > 16384 {
		return 0, false
	}
	// Mark occupied X coordinates using segments.
	occupied := make([]int, pageWidth)
	for _, s := range segs {
		x0 := max(0, min(s.BBox.X, pageWidth-1))
		x1 := max(x0+1, min(s.BBox.Right(), pageWidth))
		for x := x0; x < x1; x++ {
			occupied[x]++
		}
	}

	searchStart := pageWidth / 5
	searchEnd := (pageWidth * 4) / 5
	bestStart, bestEnd := -1, -1
	inGap := false
	gStart := 0

	for x := searchStart; x < searchEnd; x++ {
		if occupied[x] == 0 {
			if !inGap {
				inGap = true
				gStart = x
			}
		} else if inGap {
			if x-gStart > bestEnd-bestStart {
				bestStart, bestEnd = gStart, x
			}
			inGap = false
		}
	}
	if inGap && searchEnd-gStart > bestEnd-bestStart {
		bestStart, bestEnd = gStart, searchEnd
	}
	if bestEnd-bestStart < minGap {
		return 0, false
	}

	gutter := (bestStart + bestEnd) / 2
	// Require substantial content on both sides so a single indented line doesn't trigger a column split.
	leftCount, rightCount := 0, 0
	for _, s := range segs {
		if s.BBox.Right() <= gutter {
			leftCount++
		} else if s.BBox.X >= gutter {
			rightCount++
		}
	}
	if leftCount < 2 || rightCount < 2 {
		return 0, false
	}
	return gutter, true
}

func looksLikeTableBand(left, right []lineSegment, medianH float64) bool {
	if len(left) < 2 || len(right) < 2 {
		return false
	}
	leftRows := groupIntoVisualRows(left, medianH)
	rightRows := groupIntoVisualRows(right, medianH)

	// If either side already has >= 2 columns on matching rows (e.g. a 3+ column table),
	// definitely keep the band together as a table!
	leftMulti, rightMulti := 0, 0
	for _, r := range leftRows {
		if len(r.Segments) >= 2 {
			leftMulti++
		}
	}
	for _, r := range rightRows {
		if len(r.Segments) >= 2 {
			rightMulti++
		}
	}
	if leftMulti >= 2 || rightMulti >= 2 {
		return true
	}

	if len(leftRows) != len(rightRows) {
		return false
	}
	matched := 0
	totalWords := 0
	totalSegs := 0
	for i := range leftRows {
		if leftRows[i].BBox.VerticalOverlapRatio(rightRows[i].BBox) >= 0.45 {
			matched++
		}
		for _, s := range leftRows[i].Segments {
			totalWords += len(strings.Fields(s.Text))
			totalSegs++
		}
		for _, s := range rightRows[i].Segments {
			totalWords += len(strings.Fields(s.Text))
			totalSegs++
		}
	}
	if totalSegs == 0 {
		return false
	}
	avgWords := float64(totalWords) / float64(totalSegs)
	// Tables have matching row baselines and short cell strings (<= 2.5 words avg).
	// Prose columns have longer lines (e.g. 3-10 words per line).
	return matched == len(leftRows) && avgWords <= 2.5
}

func sortReadingOrderSimple(segs []lineSegment) []lineSegment {
	out := make([]lineSegment, len(segs))
	copy(out, segs)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].BBox.VerticalOverlapRatio(out[j].BBox) >= 0.5 {
			return out[i].BBox.X < out[j].BBox.X
		}
		return out[i].BBox.Y < out[j].BBox.Y
	})
	return out
}
