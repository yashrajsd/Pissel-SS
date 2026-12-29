package ocr

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"sort"
	"sync"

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
	if opts.Auto {
		height, background, ink := screenTextStats(cur)
		if height > 0 {
			if background < 96 {
				// Normalize dark editor themes without discarding color contrast.
				for i := 0; i < len(cur.Pix); i += 4 {
					for c := 0; c < 3; c++ {
						cur.Pix[i+c] = 255 - cur.Pix[i+c]
					}
				}
				background, ink = 255-background, 255-ink
				res.AppliedSteps = append(res.AppliedSteps, "invert_dark_background")
			}
			if span := background - ink; span >= 24 && span < 145 && (opts.Contrast == 0 || opts.Contrast == 1) {
				// Stretch faint text relative to its background, preserving antialiasing.
				gain := min(3.0, 190/float64(span))
				var lut [256]byte
				for i := range lut {
					lut[i] = clampByte(245 + float64(i-background)*gain)
				}
				for i := 0; i < len(cur.Pix); i += 4 {
					for c := 0; c < 3; c++ {
						cur.Pix[i+c] = lut[cur.Pix[i+c]]
					}
				}
				res.AppliedSteps = append(res.AppliedSteps, "text_contrast")
			}
		}
		if scale == 1 {
			switch {
			case height > 0 && height <= 11:
				scale = 2
			case height > 0 && height <= 15:
				scale = 1.5
			case height == 0 && (origH < 80 || origW < 120):
				scale = 2
			case height == 0 && origH < 160 && origW < 600:
				scale = 1.5
			}
			// Bound automatic work for high-resolution desktops. Never downscale.
			scale = max(1.0, min(scale, math.Sqrt(4_000_000/float64(origW*origH)), 3200/float64(max(origW, origH))))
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

	if opts.Denoise && opts.Auto {
		smoothFlatAreas(cur)
		res.AppliedSteps = append(res.AppliedSteps, "edge_preserving_denoise")
	} else if opts.Denoise {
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
		for y := 0; y < n.Rect.Dy(); y++ {
			copy(cp.Pix[y*cp.Stride:(y+1)*cp.Stride], n.Pix[y*n.Stride:y*n.Stride+cp.Stride])
		}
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
	filter := func(first, end int) {
		var rs, gs, bs [9]int
		for y := first; y < end; y++ {
			for x := 1; x < w-1; x++ {
				// Five identical pixels guarantee the same median in all channels.
				center := y*src.Stride + x*4
				pix := src.Pix
				same := func(i int) bool {
					return pix[i] == pix[center] && pix[i+1] == pix[center+1] && pix[i+2] == pix[center+2]
				}
				if same(center-4) && same(center+4) && same(center-src.Stride) && same(center+src.Stride) {
					continue
				}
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

	}
	workers := min(runtime.GOMAXPROCS(0), 8, 1+w*h/(128*1024), h-2)
	if workers == 1 {
		filter(1, h-1)
		return dst
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		first, end := 1+(h-2)*i/workers, 1+(h-2)*(i+1)/workers
		wg.Add(1)
		go func() { defer wg.Done(); filter(first, end) }()
	}
	wg.Wait()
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

// Estimate text height from runs of rows containing several horizontal edges.
// Short strips prevent unrelated columns and sidebars from merging every row.
func screenTextStats(img *image.NRGBA) (height, background, ink int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	var heights [49]int
	var levels [256]int
	count := 0
	for x0 := 0; x0 < w; x0 += 256 {
		x1 := min(w, x0+256)
		run := 0
		for y := 0; y <= h; y++ {
			edges := 0
			if y < h {
				prev := -1
				for x := x0; x < x1; x++ {
					i := y*img.Stride + 4*x
					v := (int(img.Pix[i])*54 + int(img.Pix[i+1])*183 + int(img.Pix[i+2])*19) >> 8
					levels[v]++
					if prev >= 0 && (v-prev >= 18 || prev-v >= 18) {
						edges++
					}
					prev = v
				}
			}
			if edges >= 4 {
				run++
				continue
			}
			if run >= 5 && run < len(heights) {
				heights[run]++
				count++
			}
			run = 0
		}
	}
	if count == 0 {
		return 0, 0, 0
	}
	n := 0
	for v, freq := range heights {
		n += freq
		if n*2 >= count {
			height = v
			break
		}
	}
	// Only normalize tones on images with a dominant light or dark surface.
	var low, high int
	sum := 0
	for v, freq := range levels {
		sum += freq
		if sum*500 < w*h {
			low = v + 1
		}
		if sum*500 < w*h*499 {
			high = v + 1
		}
		if sum*2 >= w*h && (sum-freq)*2 < w*h {
			background = v
		}
	}
	if levels[background] < w*h/4 {
		return height, 255, 0
	}
	if background < 96 {
		return height, background, high
	}
	if background >= 160 {
		return height, background, low
	}
	return height, 255, 0
}

// Suppress small variations only in flat regions. Even a one-pixel feature
// with a contrasting neighbor is copied unchanged, including decimal points.
func smoothFlatAreas(img *image.NRGBA) {
	src := append([]byte(nil), img.Pix...)
	stride := img.Stride
	for y := 1; y < img.Rect.Dy()-1; y++ {
		for x := 1; x < img.Rect.Dx()-1; x++ {
			i := y*stride + x*4
			for c := i; c < i+3; c++ {
				v := int(src[c])
				a, b, d, e := int(src[c-4]), int(src[c+4]), int(src[c-stride]), int(src[c+stride])
				if max(v, a, b, d, e)-min(v, a, b, d, e) <= 8 {
					img.Pix[c] = byte((4*v + a + b + d + e + 4) / 8)
				}
			}
		}
	}
}
