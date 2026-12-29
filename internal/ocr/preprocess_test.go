package ocr

import (
	"image"
	"image/color"
	"slices"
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

func TestParallelDenoiseMatchesMedian(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 640, 320))
	for i := range src.Pix {
		if i%400 > 60 {
			src.Pix[i] = byte((i*31 + i/113) % 251)
		}
	}
	out := medianDenoise3x3(src)
	for y := 1; y < src.Rect.Dy()-1; y++ {
		for x := 1; x < src.Rect.Dx()-1; x++ {
			for c := 0; c < 3; c++ {
				var vals [9]byte
				for i := range vals {
					vals[i] = src.Pix[(y+i/3-1)*src.Stride+(x+i%3-1)*4+c]
				}
				slices.Sort(vals[:])
				if out.Pix[y*out.Stride+x*4+c] != vals[4] {
					t.Fatalf("wrong median at %d,%d", x, y)
				}
			}
		}
	}
}

func TestAdaptToScreenText(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bg, ink byte
		height  int
		scale   float64
		step    string
	}{
		{"small", 255, 20, 9, 2, "upscale"},
		{"dark", 32, 235, 10, 2, "invert_dark_background"},
		{"faint", 245, 178, 12, 1.5, "text_contrast"},
		{"large", 255, 0, 22, 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := image.NewNRGBA(image.Rect(0, 0, 800, 320))
			for y := 0; y < 320; y++ {
				for x := 0; x < 800; x++ {
					v := tc.bg
					if x >= 30 && x < 210 && x%5 == 0 && y%32 < tc.height {
						v = tc.ink
					}
					src.SetNRGBA(x, y, color.NRGBA{v, v, v, 255})
				}
			}
			before := slices.Clone(src.Pix)
			got := Preprocess(src, document.PreprocessOptions{Auto: true, Denoise: true})
			if got.ScaleX != tc.scale || got.ScaleY != tc.scale || (tc.step != "" && !slices.Contains(got.AppliedSteps, tc.step)) {
				t.Fatalf("scale %v steps %v", got.ScaleX, got.AppliedSteps)
			}
			if !slices.Equal(src.Pix, before) {
				t.Fatal("changed the original capture")
			}
			if got.Image.NRGBAAt(5, 5).R < 180 {
				t.Fatal("background not normalized")
			}
		})
	}
}

func TestAutomaticNoiseReductionPreservesPunctuation(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 320, 200))
	for i := range src.Pix {
		src.Pix[i] = 255
	}
	black := color.NRGBA{A: 255}
	src.SetNRGBA(40, 41, black)
	for x := 50; x < 60; x++ {
		src.SetNRGBA(x, 41, black)
	}
	got := Preprocess(src, document.PreprocessOptions{Auto: true, Denoise: true})
	if !slices.Equal(got.Image.Pix, src.Pix) {
		t.Fatal("lost punctuation or one-pixel strokes")
	}
	manual := Preprocess(src, document.PreprocessOptions{Denoise: true})
	if !slices.Contains(manual.AppliedSteps, "denoise_median3x3") {
		t.Fatal("manual filter missing")
	}
}

func TestAutoScaleLimitAndStride(t *testing.T) {
	canvas := image.NewNRGBA(image.Rect(0, 0, 3400, 180))
	for y := 10; y < 20; y++ {
		for x := 0; x < 150; x += 4 {
			canvas.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	crop := canvas.SubImage(image.Rect(0, 0, 3300, 160))
	got := Preprocess(crop, document.DefaultPreprocessOptions())
	if got.ScaleX != 1 || got.Image.NRGBAAt(8, 15).R != 0 || got.Image.NRGBAAt(9, 15).R != 255 {
		t.Fatal("wide capture enlarged or misaligned")
	}
}
