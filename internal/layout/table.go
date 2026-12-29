package layout

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/yashrajsd/pissel/pkg/models"
)

// colCluster tracks an aligned X band discovered across table rows.
type colCluster struct {
	MinX int
	MaxX int
	SumX float64
	N    int
}

func (c *colCluster) center() float64 {
	if c.N == 0 {
		return float64(c.MinX)
	}
	return c.SumX / float64(c.N)
}

func (c *colCluster) add(b models.BoundingBox) {
	if c.N == 0 {
		c.MinX = b.X
		c.MaxX = b.Right()
	} else {
		if b.X < c.MinX {
			c.MinX = b.X
		}
		if b.Right() > c.MaxX {
			c.MaxX = b.Right()
		}
	}
	c.SumX += float64(b.X)
	c.N++
}

// tryBuildTable attempts to reconstruct a borderless or bordered table from consecutive visual rows.
// Returns (element, true) only when geometric column alignment is confident enough.
// If uncertain, returns (nil, false) so the caller preserves the original lines instead of inventing cells.
func tryBuildTable(rows []visualRow, medianH float64, nextID func() string) (*models.Element, bool) {
	if len(rows) < 2 {
		return nil, false
	}
	multiCount := 0
	for _, r := range rows {
		if len(r.Segments) >= 2 {
			multiCount++
		}
	}
	if multiCount < 2 {
		return nil, false
	}

	// Build column clusters from segment X positions using a tolerance proportional to text height.
	alignTol := max(int(math.Round(medianH*1.8)), 22)
	var clusters []colCluster

	for _, r := range rows {
		for _, seg := range r.Segments {
			best := -1
			bestDist := math.MaxFloat64
			for i := range clusters {
				dist := math.Abs(float64(seg.BBox.X) - clusters[i].center())
				overlaps := seg.BBox.X <= clusters[i].MaxX+alignTol/2 && seg.BBox.Right() >= clusters[i].MinX-alignTol/2
				if (dist <= float64(alignTol) || overlaps) && dist < bestDist {
					// Avoid merging two segments from the same row into the same column.
					if !segmentCollidesCluster(r, clusters[i], seg) {
						best = i
						bestDist = dist
					}
				}
			}
			if best >= 0 {
				clusters[best].add(seg.BBox)
			} else {
				var nc colCluster
				nc.add(seg.BBox)
				clusters = append(clusters, nc)
			}
		}
	}

	// Sort clusters left-to-right.
	sort.Slice(clusters, func(i, j int) bool {
		return clusters[i].MinX < clusters[j].MinX
	})

	numCols := len(clusters)
	if numCols < 2 || numCols > 16 {
		return nil, false
	}

	// Guard against misclassifying two-column prose paragraphs as a 2-column table.
	if numCols == 2 {
		wordSum, cellCount := 0, 0
		for _, r := range rows {
			for _, seg := range r.Segments {
				wordSum += len(strings.Fields(seg.Text))
				cellCount++
			}
		}
		if cellCount > 0 && float64(wordSum)/float64(cellCount) > 3.5 {
			return nil, false
		}
	}

	// Assign each segment in each row to its closest column cluster.
	grid := make([][]models.TableCell, len(rows))
	filled := 0
	total := len(rows) * numCols
	var allBoxes []models.BoundingBox

	for rIdx, r := range rows {
		rowCells := make([]models.TableCell, numCols)
		for cIdx := 0; cIdx < numCols; cIdx++ {
			rowCells[cIdx] = models.TableCell{Row: rIdx, Col: cIdx}
		}
		for _, seg := range r.Segments {
			cIdx := closestClusterIndex(clusters, seg.BBox)
			cell := &rowCells[cIdx]
			if cell.Text == "" {
				cell.Text = seg.Text
				cell.BBox = seg.BBox
				cell.Confidence = seg.Confidence
				filled++
			} else {
				// Concatenate two fragments falling in the same column slot without inventing data.
				cell.Text += " " + seg.Text
				cell.BBox = cell.BBox.Union(seg.BBox)
				if cell.Confidence > 0 && seg.Confidence > 0 {
					cell.Confidence = (cell.Confidence + seg.Confidence) / 2
				}
			}
			allBoxes = append(allBoxes, seg.BBox)
		}
		grid[rIdx] = rowCells
	}

	fillRatio := float64(filled) / float64(total)
	if fillRatio < 0.55 {
		// Too sparse / irregular to be confident — preserve original elements instead.
		return nil, false
	}

	// Require at least 2 columns with >= 2 populated rows.
	goodCols := 0
	for c := 0; c < numCols; c++ {
		pop := 0
		for r := 0; r < len(rows); r++ {
			if grid[r][c].Text != "" {
				pop++
			}
		}
		if pop >= 2 {
			goodCols++
		}
	}
	if goodCols < 2 {
		return nil, false
	}

	// Verify reasonable row spacing consistency.
	uncertain := false
	if len(rows) >= 3 {
		gaps := make([]float64, 0, len(rows)-1)
		for i := 1; i < len(rows); i++ {
			gaps = append(gaps, float64(rows[i].BBox.Y-rows[i-1].BBox.Bottom()))
		}
		medGap := medianFloat(gaps)
		for _, g := range gaps {
			if medGap > 0 && g > medGap*3.5+medianH*2 {
				uncertain = true
				break
			}
		}
	}

	hasHeader := detectHeaderRow(grid)
	var textRows []string
	for _, r := range grid {
		parts := make([]string, numCols)
		for c := 0; c < numCols; c++ {
			parts[c] = r[c].Text
		}
		textRows = append(textRows, strings.Join(parts, " | "))
	}

	bbox := models.UnionBoxes(allBoxes)
	el := &models.Element{
		ID:         nextID(),
		Type:       models.ElementTable,
		Text:       strings.Join(textRows, "\n"),
		BBox:       bbox,
		Confidence: averageRowConfidence(rows),
		Table: &models.TableData{
			HasHeader: hasHeader,
			Rows:      grid,
			NumRows:   len(rows),
			NumCols:   numCols,
			Uncertain: uncertain,
		},
	}
	el.SetMeta("rows", len(rows))
	el.SetMeta("cols", numCols)
	if uncertain {
		el.SetMeta("table_uncertain", true)
	}
	return el, true
}

func segmentCollidesCluster(r visualRow, c colCluster, current lineSegment) bool {
	for _, other := range r.Segments {
		if other.BBox == current.BBox && other.Text == current.Text {
			continue
		}
		// If another segment on this same row sits cleanly inside cluster c, don't merge current into it.
		if other.BBox.X >= c.MinX-4 && other.BBox.X <= c.MaxX+4 && current.BBox.HorizontalGap(other.BBox) > 8 {
			return true
		}
	}
	return false
}

func closestClusterIndex(clusters []colCluster, b models.BoundingBox) int {
	best := 0
	bestScore := math.MaxFloat64
	for i, c := range clusters {
		dist := math.Abs(float64(b.X) - c.center())
		if b.X >= c.MinX && b.X <= c.MaxX {
			dist *= 0.25
		}
		if dist < bestScore {
			bestScore = dist
			best = i
		}
	}
	return best
}

func detectHeaderRow(grid [][]models.TableCell) bool {
	if len(grid) < 2 {
		return false
	}
	firstNumeric := 0
	restNumeric := 0
	firstCount := 0
	restCount := 0
	for c := 0; c < len(grid[0]); c++ {
		if t := strings.TrimSpace(grid[0][c].Text); t != "" {
			firstCount++
			if looksNumeric(t) {
				firstNumeric++
			}
		}
	}
	for r := 1; r < len(grid); r++ {
		for c := 0; c < len(grid[r]); c++ {
			if t := strings.TrimSpace(grid[r][c].Text); t != "" {
				restCount++
				if looksNumeric(t) {
					restNumeric++
				}
			}
		}
	}
	if firstCount > 0 && firstNumeric == 0 {
		// If body rows contain numbers or header row is all short labels, treat row 0 as header.
		if restNumeric > 0 {
			return true
		}
		allShort := true
		for c := 0; c < len(grid[0]); c++ {
			if len(strings.Fields(grid[0][c].Text)) > 4 {
				allShort = false
				break
			}
		}
		return allShort
	}
	return false
}

func looksNumeric(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	digits := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits++
		} else if r != '.' && r != ',' && r != '%' && r != '$' && r != '-' && r != '+' && r != '/' && r != ':' {
			return false
		}
	}
	return digits > 0
}

func averageRowConfidence(rows []visualRow) float64 {
	var sum float64
	var n int
	for _, r := range rows {
		for _, s := range r.Segments {
			if s.Confidence > 0 {
				sum += s.Confidence
				n++
			}
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

func formatElemID(prefix string, seq int) string {
	return fmt.Sprintf("%s-%d", prefix, seq)
}
