package app

import (
	"bytes"
	"context"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
	"image"
	"image/color"
	"image/gif"
	"testing"
)

func TestGifFrames(t *testing.T) {
	raw := image.NewNRGBA(image.Rect(0, 0, 1440, 720))
	first := gifFrame(raw, 720)
	if first.Rect.Dx() != 720 || first.Rect.Dy() != 360 {
		t.Fatal(first.Rect)
	}
	var g gif.GIF
	addFrame(&g, nil, first, 10)
	addFrame(&g, first, first, 10)
	raw.Set(21, 41, color.White)
	second := gifFrame(raw, 720)
	addFrame(&g, first, second, 10)
	if len(g.Image) != 2 || g.Delay[0] != 20 || g.Image[1].Rect != image.Rect(10, 20, 11, 21) {
		t.Fatalf("%v %v", g.Delay, g.Image[1].Rect)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &g); err != nil {
		t.Fatal(err)
	}
	got, err := gif.DecodeAll(&buf)
	if err != nil || got.LoopCount != 0 || got.Image[1].ColorIndexAt(10, 20) != 255 {
		t.Fatal("invalid GIF", err)
	}
}

type gifCapture struct{ frame int }

func (c *gifCapture) CaptureInteractive(context.Context) (*document.CaptureResult, error) {
	return &document.CaptureResult{ScreenRegion: models.BoundingBox{Width: 40, Height: 40}}, nil
}
func (c *gifCapture) CaptureRegion(context.Context, models.BoundingBox) (*document.CaptureResult, error) {
	raw := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	c.frame++
	raw.Set(c.frame, 7, color.White)
	return &document.CaptureResult{Image: raw}, nil
}
func TestGIFRecording(t *testing.T) {
	s := Service{capturer: &gifCapture{}}
	ended := false
	data, err := s.RecordGIF(context.Background(), 3, 720, func(models.BoundingBox) (func(int) bool, func()) {
		return func(cs int) bool { return cs >= 70 }, func() { ended = true }
	})
	if err != nil {
		t.Fatal(err)
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil || !ended || len(g.Image) < 2 || len(s.History()) > 0 {
		t.Fatal("recording failed", err)
	}
	total := 0
	for _, d := range g.Delay {
		total += d
	}
	if total < 60 || total > 100 {
		t.Fatal(total)
	}
}
