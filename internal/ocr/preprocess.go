package ocr

import (
	"image"
	"image/color"
	"math"
	"sort"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// PreprocessResult contains the preprocessed image and scaling factors back to original coordinates.
type PreprocessResult struct {
	Image        *image.NRGBA
	OrigWidth    int
	OrigHeight   int
	ScaleX       float64
	ScaleY       float64
	AppliedSteps []string
}

// Preprocess applies optional grayscale, denoise, contrast, and upscaling steps.
// When opts.Auto is true, it avoids expensive work on ordinary crisp screenshots.
func Preprocess(src image.Image, opts document.PreprocessOptions) PreprocessResult {
	bounds := src.Bounds()
	origW, origH := bounds.Dx(), bounds.Dy()
	res := PreprocessResult{
		OrigWidth:  origW,
		OrigHeight: origH,
		ScaleX:     1.0,
		ScaleY:     1.0,
	}
	if origW <= 0 || origH <= 0 {
		res.Image = image.NewNRGBA(image.Rect(0, 0, 0, 0))
		return res
	}

	cur := toNRGBA(src)

	scale := opts.UpscaleFactor
	if scale < 1.0 {
		scale = 1.0
	}
	if opts.Auto && scale == 1.0 {
		// Upscale small crops where OCR struggles with tiny glyph heights.
		if origH < 80 || origW < 120 {
			scale = 2.0
		} else if origH < 160 && origW < 600 {
			scale = 1.5
		}
	}
	if opts.MinDimensionPx > 0 {
		minDim := origW
		if origH < minDim {
			minDim = origH
		}
		if minDim < opts.MinDimensionPx {
			needed := float64(opts.MinDimensionPx) / float64(minDim)
			if needed > scale {
				scale = needed
			}
		}
	}
	// Cap upscale factor so we never blow up memory on huge regions.
	if scale > 3.0 {
		scale = 3.0
	}

	if opts.Grayscale {
		cur = toGrayscaleNRGBA(cur)
		res.AppliedSteps = append(res.AppliedSteps, "grayscale")
	}

	if opts.Denoise {
		cur = medianDenoise3x3(cur)
		res.AppliedSteps = append(res.AppliedSteps, "denoise_median3x3")
	}

	contrast := opts.Contrast
	if contrast > 0 && math.Abs(contrast-1.0) > 0.01 {
		cur = adjustContrast(cur, contrast)
		res.AppliedSteps = append(res.AppliedSteps, "contrast")
	}

	if scale > 1.01 {
		newW := int(math.Round(float64(cur.Bounds().Dx()) * scale))
		newH := int(math.Round(float64(cur.Bounds().Dy()) * scale))
		if newW > 0 && newH > 0 {
			cur = upscaleBilinear(cur, newW, newH)
			res.ScaleX = float64(newW) / float64(origW)
			res.ScaleY = float64(newH) / float64(origH)
			res.AppliedSteps = append(res.AppliedSteps, "upscale")
		}
	}

	res.Image = cur
	return res
}

// RescaleOCRResult maps bounding boxes from preprocessed coordinates back to original image pixels
// and clamps every box inside [0..origW, 0..origH].
func RescaleOCRResult(raw *models.OCRResult, origW, origH int, scaleX, scaleY float64) {
	if raw == nil || origW <= 0 || origH <= 0 {
		return
	}
	if scaleX <= 0 {
		scaleX = 1.0
	}
	if scaleY <= 0 {
		scaleY = 1.0
	}
	raw.ImageWidth = origW
	raw.ImageHeight = origH

	for i := range raw.Lines {
		raw.Lines[i].BBox = clampBox(rescaleBox(raw.Lines[i].BBox, scaleX, scaleY), origW, origH)
		for j := range raw.Lines[i].Words {
			raw.Lines[i].Words[j].BBox = clampBox(rescaleBox(raw.Lines[i].Words[j].BBox, scaleX, scaleY), origW, origH)
		}
	}
}

func rescaleBox(b models.BoundingBox, sx, sy float64) models.BoundingBox {
	if sx == 1.0 && sy == 1.0 {
		return b
	}
	return models.BoundingBox{
		X:      int(math.Round(float64(b.X) / sx)),
		Y:      int(math.Round(float64(b.Y) / sy)),
		Width:  max(1, int(math.Round(float64(b.Width)/sx))),
		Height: max(1, int(math.Round(float64(b.Height)/sy))),
	}
}

func clampBox(b models.BoundingBox, maxW, maxH int) models.BoundingBox {
	x0 := max(0, min(b.X, maxW))
	y0 := max(0, min(b.Y, maxH))
	x1 := max(x0, min(b.Right(), maxW))
	y1 := max(y0, min(b.Bottom(), maxH))
	return models.BoundingBox{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

// DownscaleToMaxDimension shrinks img proportionally if either side exceeds maxDim.
func DownscaleToMaxDimension(src *image.NRGBA, maxDim int) (*image.NRGBA, float64, float64) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if maxDim <= 0 || (w <= maxDim && h <= maxDim) {
		return src, 1.0, 1.0
	}
	ratio := float64(maxDim) / float64(max(w, h))
	nw := max(1, int(math.Floor(float64(w)*ratio)))
	nh := max(1, int(math.Floor(float64(h)*ratio)))
	dst := upscaleBilinear(src, nw, nh)
	return dst, float64(nw) / float64(w), float64(nh) / float64(h)
}

func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok && n.Rect.Min.X == 0 && n.Rect.Min.Y == 0 {
		// Return a copy so preprocessing never mutates caller's image.
		cp := image.NewNRGBA(n.Rect)
		copy(cp.Pix, n.Pix)
		return cp
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.SetNRGBA(x, y, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA))
		}
	}
	return dst
}

func toGrayscaleNRGBA(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(b)
	for i := 0; i < len(src.Pix); i += 4 {
		r := float64(src.Pix[i+0])
		g := float64(src.Pix[i+1])
		bl := float64(src.Pix[i+2])
		lum := byte(clampByte(0.2126*r + 0.7152*g + 0.0722*bl))
		dst.Pix[i+0] = lum
		dst.Pix[i+1] = lum
		dst.Pix[i+2] = lum
		dst.Pix[i+3] = src.Pix[i+3]
	}
	return dst
}

func adjustContrast(src *image.NRGBA, factor float64) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(b)
	for i := 0; i < len(src.Pix); i += 4 {
		dst.Pix[i+0] = clampByte((float64(src.Pix[i+0])-128.0)*factor + 128.0)
		dst.Pix[i+1] = clampByte((float64(src.Pix[i+1])-128.0)*factor + 128.0)
		dst.Pix[i+2] = clampByte((float64(src.Pix[i+2])-128.0)*factor + 128.0)
		dst.Pix[i+3] = src.Pix[i+3]
	}
	return dst
}

func medianDenoise3x3(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(b)
	copy(dst.Pix, src.Pix)
	if w < 3 || h < 3 {
		return dst
	}
	var rs, gs, bs [9]int
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			k := 0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					off := (y+dy)*src.Stride + (x+dx)*4
					rs[k] = int(src.Pix[off+0])
					gs[k] = int(src.Pix[off+1])
					bs[k] = int(src.Pix[off+2])
					k++
				}
			}
			sort.Ints(rs[:])
			sort.Ints(gs[:])
			sort.Ints(bs[:])
			off := y*dst.Stride + x*4
			dst.Pix[off+0] = byte(rs[4])
			dst.Pix[off+1] = byte(gs[4])
			dst.Pix[off+2] = byte(bs[4])
			dst.Pix[off+3] = src.Pix[off+3]
		}
	}
	return dst
}

func upscaleBilinear(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	srcW, srcH := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(srcW-1) / float64(max(1, dstW-1))
	yRatio := float64(srcH-1) / float64(max(1, dstH-1))

	for y := 0; y < dstH; y++ {
		sy := float64(y) * yRatio
		y0 := int(sy)
		y1 := min(y0+1, srcH-1)
		fy := sy - float64(y0)
		for x := 0; x < dstW; x++ {
			sx := float64(x) * xRatio
			x0 := int(sx)
			x1 := min(x0+1, srcW-1)
			fx := sx - float64(x0)

			i00 := y0*src.Stride + x0*4
			i10 := y0*src.Stride + x1*4
			i01 := y1*src.Stride + x0*4
			i11 := y1*src.Stride + x1*4

			di := y*dst.Stride + x*4
			for c := 0; c < 4; c++ {
				top := float64(src.Pix[i00+c])*(1-fx) + float64(src.Pix[i10+c])*fx
				bot := float64(src.Pix[i01+c])*(1-fx) + float64(src.Pix[i11+c])*fx
				dst.Pix[di+c] = clampByte(top*(1-fy) + bot*fy)
			}
		}
	}
	return dst
}

func clampByte(v float64) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(math.Round(v))
}
