package ocr

import (
	"image"
	"image/color"
	"testing"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

func TestPreprocessAndRescale(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	for y := 0; y < 50; y++ {
		for x := 0; x < 100; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}

	res := Preprocess(src, document.PreprocessOptions{
		Auto:      true,
		Grayscale: true,
		Contrast:  1.2,
		Denoise:   true,
	})
	if res.Image.Bounds().Dx() <= 100 || res.ScaleX <= 1.0 {
		t.Fatalf("expected small image to auto-upscale, got %dx%d scale=%.2f", res.Image.Bounds().Dx(), res.Image.Bounds().Dy(), res.ScaleX)
	}
	c := res.Image.NRGBAAt(10, 10)
	if c.R != c.G || c.G != c.B {
		t.Fatalf("expected grayscale pixel, got %+v", c)
	}

	raw := &models.OCRResult{
		Lines: []models.OCRLine{
			{
				Text: "Hello",
				BBox: models.BoundingBox{X: 20, Y: 10, Width: 80, Height: 30},
				Words: []models.OCRWord{
					{Text: "Hello", BBox: models.BoundingBox{X: 20, Y: 10, Width: 80, Height: 30}},
				},
			},
		},
	}
	RescaleOCRResult(raw, 100, 50, res.ScaleX, res.ScaleY)
	if raw.ImageWidth != 100 || raw.ImageHeight != 50 {
		t.Fatalf("expected original image dimensions, got %dx%d", raw.ImageWidth, raw.ImageHeight)
	}
	if raw.Lines[0].BBox.X != 10 || raw.Lines[0].BBox.Width != 40 {
		t.Fatalf("unexpected rescaled box: %+v", raw.Lines[0].BBox)
	}
}

func TestNormalizeResult_InvalidAndEmpty(t *testing.T) {
	in := &models.OCRResult{
		Lines: []models.OCRLine{
			{Text: "   "},
			{
				Text: "",
				Words: []models.OCRWord{
					{Text: "Alpha", BBox: models.BoundingBox{X: 10, Y: 50, Width: 40, Height: 16}},
					{Text: "  ", BBox: models.BoundingBox{X: 55, Y: 50, Width: 5, Height: 16}},
					{Text: "Beta", BBox: models.BoundingBox{X: 60, Y: 50, Width: -5, Height: 16}},
				},
			},
			{
				Text: "Title",
				BBox: models.BoundingBox{X: 10, Y: 10, Width: 60, Height: 24},
			},
		},
	}
	got := NormalizeResult(in)
	if len(got.Lines) != 2 {
		t.Fatalf("expected 2 cleaned lines, got %d", len(got.Lines))
	}
	if got.Lines[0].Text != "Alpha Beta" {
		t.Fatalf("expected reconstructed line text 'Alpha Beta', got %q", got.Lines[0].Text)
	}
	if got.Lines[0].Words[1].BBox.Width != 0 {
		t.Fatalf("expected negative width clamped to 0")
	}
	if got.FullText != "Title\nAlpha Beta" {
		t.Fatalf("expected Y-sorted FullText, got %q", got.FullText)
	}
}
