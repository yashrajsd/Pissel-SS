package ocr

import (
	"image"
	"image/color"
)

// font5x7 stores uppercase/digit glyphs (5 columns x 7 rows) for generating a crisp
// synthetic OCR test image with zero external font or file dependencies.
var font5x7 = map[rune][7]uint8{
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x06, 0x08, 0x10, 0x1F},
	'3': {0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
}

// GenerateTestImage renders a high-contrast synthetic image containing "PIXEL OCR TEST 123"
// so Test Engine and post-install health checks execute real OCR inference even when the
// user has not captured a screenshot yet.
func GenerateTestImage() image.Image {
	const text = "PIXEL OCR TEST 123"
	const scale = 5
	const padX = 28
	const padY = 24
	const glyphW = 5
	const glyphH = 7
	const gap = 1

	w := padX*2 + len(text)*(glyphW+gap)*scale
	h := padY*2 + glyphH*scale

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	white := color.RGBA{255, 255, 255, 255}
	black := color.RGBA{18, 18, 22, 255}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, white)
		}
	}

	curX := padX
	for _, ch := range text {
		glyph, ok := font5x7[ch]
		if !ok {
			curX += (glyphW + gap) * scale
			continue
		}
		for row := 0; row < glyphH; row++ {
			bits := glyph[row]
			for col := 0; col < glyphW; col++ {
				if (bits>>(glyphW-1-col))&1 == 0 {
					continue
				}
				x0 := curX + col*scale
				y0 := padY + row*scale
				for dy := 0; dy < scale; dy++ {
					for dx := 0; dx < scale; dx++ {
						img.SetRGBA(x0+dx, y0+dy, black)
					}
				}
			}
		}
		curX += (glyphW + gap) * scale
	}
	return img
}
