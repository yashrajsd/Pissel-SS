package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"sync"
	"time"

	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// Six levels per channel plus a high-resolution gray ramp for desktop text.
var screenPalette = sync.OnceValue(func() color.Palette {
	p := make(color.Palette, 0, 256)
	for i := 0; i < 216; i++ {
		p = append(p, color.RGBA{byte(i / 36 * 51), byte(i / 6 % 6 * 51), byte(i % 6 * 51), 255})
	}
	for i := 0; i < 40; i++ {
		v := byte(i * 255 / 39)
		p = append(p, color.RGBA{v, v, v, 255})
	}
	return p
})

func gifFrame(src *image.NRGBA, limit int) *image.Paletted {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	scale := max(w, h, limit)
	dst := image.NewPaletted(image.Rect(0, 0, max(1, w*limit/scale), max(1, h*limit/scale)), screenPalette())
	for y := 0; y < dst.Rect.Dy(); y++ {
		row := src.Pix[(2*y+1)*h/(2*dst.Rect.Dy())*src.Stride:]
		for x := 0; x < dst.Rect.Dx(); x++ {
			i := (2*x + 1) * w / (2 * dst.Rect.Dx()) * 4
			r, g, b := int(row[i]), int(row[i+1]), int(row[i+2])
			index := ((r+25)/51)*36 + ((g+25)/51)*6 + (b+25)/51
			if max(r, g, b)-min(r, g, b) < 13 {
				index = 216 + ((r+g+b)*13+127)/255
			}
			dst.Pix[y*dst.Stride+x] = byte(index)
		}
	}
	return dst
}

// Retain only the rectangle that changed. Identical frames extend the last delay.
func addFrame(g *gif.GIF, prev, next *image.Paletted, delay int) {
	if prev == nil {
		g.Config = image.Config{ColorModel: next.Palette, Width: next.Rect.Dx(), Height: next.Rect.Dy()}
	} else {
		w, h := next.Rect.Dx(), next.Rect.Dy()
		left, top, right, bottom := w, h, 0, 0
		for y := 0; y < h; y++ {
			a, b := prev.Pix[y*w:(y+1)*w], next.Pix[y*w:(y+1)*w]
			if bytes.Equal(a, b) {
				continue
			}
			top = min(top, y)
			bottom = y + 1
			for x := 0; x < left; x++ {
				if a[x] != b[x] {
					left = x
					break
				}
			}
			for x := w - 1; x >= right; x-- {
				if a[x] != b[x] {
					right = x + 1
					break
				}
			}
		}
		if bottom == 0 {
			g.Delay[len(g.Delay)-1] += delay
			return
		}
		if left > 0 || top > 0 || right < w || bottom < h {
			rect := image.Rect(left, top, right, bottom)
			cropped := image.NewPaletted(rect, next.Palette)
			for y := top; y < bottom; y++ {
				copy(cropped.Pix[(y-top)*cropped.Stride:], next.Pix[y*w+left:y*w+right])
			}
			next = cropped
		}
	}
	g.Image = append(g.Image, next)
	g.Delay = append(g.Delay, delay)
	g.Disposal = append(g.Disposal, gif.DisposalNone)
}

// RecordGIF bypasses OCR, AI, the clipboard and Screen Memory.
func (s *Service) RecordGIF(ctx context.Context, seconds, limit int, indicator func(models.BoundingBox) (func(int) bool, func())) ([]byte, error) {
	if seconds < 1 || seconds > 15 || (limit != 720 && limit != 1080) {
		return nil, errors.New("invalid GIF settings")
	}
	if !s.captureMu.TryLock() {
		return nil, errors.New("another capture is running")
	}
	defer s.captureMu.Unlock()
	selected, err := s.capturer.CaptureInteractive(ctx)
	if err != nil {
		return nil, err
	}
	box := selected.ScreenRegion
	selected = nil
	if box.Width*box.Height > 16000000 {
		return nil, errors.New("select a smaller area for GIF recording")
	}
	tick, closeIndicator := indicator(box)
	defer closeIndicator()
	grab := s.capturer.CaptureRegion
	if native, ok := s.capturer.(interface {
		GIFRegion(context.Context, models.BoundingBox) (*document.CaptureResult, error)
	}); ok {
		grab = native.GIFRegion
	}
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	start := time.Now().Add(2 * time.Second)
	var prev *image.Paletted
	var g gif.GIF
	last := 0
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
		elapsed := time.Since(start)
		cs := min(seconds*100, int(elapsed/(10*time.Millisecond)))
		if tick(cs) || cs >= seconds*100 {
			if prev == nil {
				return nil, capture.ErrCaptureCancelled
			}
			g.Delay[len(g.Delay)-1] += max(1, cs-last)
			break
		}
		if elapsed < 0 || prev != nil && cs-last < 10 {
			continue
		}
		frame, err := grab(ctx, box)
		if err != nil {
			return nil, err
		}
		raw, ok := frame.Image.(*image.NRGBA)
		if !ok {
			return nil, errors.New("unsupported capture format")
		}
		if prev != nil {
			g.Delay[len(g.Delay)-1] += cs - last
		}
		next := gifFrame(raw, limit)
		addFrame(&g, prev, next, 0)
		prev = next
		last = cs
	}
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, &g); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
