package jelly

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"
)

func TestSprites(t *testing.T) {
	sheet := image.NewRGBA(image.Rect(0, 0, 800, 200))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{31, 31, 31, 255}), image.Point{}, draw.Src)
	for i, style := range []Style{{}, {"8a74ff", "pair", "ears", false}, {"68d5b5", "sparkle", "sprout", false}, {"ff9944", "pair", "smooth", false}} {
		im := Render(style, []string{"general", "code", "study", "creative"}[i], []string{"curious", "focused", "thinking", "happy"}[i], false, 200)
		if im.RGBAAt(100, 100).A != 255 || im.RGBAAt(0, 0).A != 0 {
			t.Fatal("bad mask")
		}
		draw.Draw(sheet, image.Rect(i*200, 0, (i+1)*200, 200), im, image.Point{}, draw.Over)
	}
	if path := os.Getenv("JELLY_PREVIEW"); path != "" {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, sheet); err != nil {
			t.Fatal(err)
		}
	}
}
