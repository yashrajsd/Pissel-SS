package ocr

import (
	"sort"
	"strings"

	"github.com/yashrajsd/pissel/pkg/models"
)

// NormalizeResult sanitizes raw OCR results by removing empty words/lines,
// ensuring bounding boxes are valid and ordered naturally by vertical position,
// and computing FullText if missing.
func NormalizeResult(res *models.OCRResult) *models.OCRResult {
	if res == nil {
		return &models.OCRResult{}
	}
	cleaned := make([]models.OCRLine, 0, len(res.Lines))
	for _, line := range res.Lines {
		words := make([]models.OCRWord, 0, len(line.Words))
		var boxes []models.BoundingBox
		for _, w := range line.Words {
			txt := strings.TrimSpace(w.Text)
			if txt == "" {
				continue
			}
			w.Text = txt
			if w.BBox.Width < 0 {
				w.BBox.Width = 0
			}
			if w.BBox.Height < 0 {
				w.BBox.Height = 0
			}
			if !w.BBox.IsEmpty() {
				boxes = append(boxes, w.BBox)
			}
			words = append(words, w)
		}
		lineText := strings.TrimSpace(line.Text)
		if lineText == "" && len(words) > 0 {
			parts := make([]string, len(words))
			for i, w := range words {
				parts[i] = w.Text
			}
			lineText = strings.Join(parts, " ")
		}
		if lineText == "" {
			continue
		}
		line.Text = lineText
		line.Words = words
		if line.BBox.IsEmpty() && len(boxes) > 0 {
			line.BBox = models.UnionBoxes(boxes)
		}
		cleaned = append(cleaned, line)
	}

	res.Lines = cleaned
	if strings.TrimSpace(res.FullText) == "" && len(cleaned) > 0 {
		// Deterministic text joining preserving line breaks.
		sorted := make([]models.OCRLine, len(cleaned))
		copy(sorted, cleaned)
		sort.SliceStable(sorted, func(i, j int) bool {
			if sorted[i].BBox.Y != sorted[j].BBox.Y {
				return sorted[i].BBox.Y < sorted[j].BBox.Y
			}
			return sorted[i].BBox.X < sorted[j].BBox.X
		})
		lines := make([]string, len(sorted))
		for i, l := range sorted {
			lines[i] = l.Text
		}
		res.FullText = strings.Join(lines, "\n")
	}
	return res
}
