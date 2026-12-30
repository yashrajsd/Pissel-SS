package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/document"
)

type translationJob struct {
	language string
	blocks   []ai.Translation
}

func (t *TrayApp) translateSelection(res *document.CaptureResult, cfg Config, mode, key string) {
	s := t.service
	job := &translationJob{language: cfg.TranslateLanguage}
	var img image.Image
	var lines []string
	var boxes [][4]int
	if mode == inputOCR {
		var approved string
		ok := runCard(t.ctx, res.ScreenRegion, res.DPIScale, cfg.Explain.Provider, cfg.ReducedMotion, false, nil, nil, func(ctx context.Context) (string, error) {
			result, err := s.pipeline.OCR.Recognize(ctx, res.Image, document.OCROptions{Language: cfg.OCR.Language, Preprocess: cfg.Preprocess})
			if err != nil {
				return "", fmt.Errorf("local OCR failed. No image sent. %w", err)
			}
			text, err := recognizedText(result)
			if err != nil {
				return "", err
			}
			w, h := result.ImageWidth, result.ImageHeight
			if w <= 0 || h <= 0 {
				w, h = res.Image.Bounds().Dx(), res.Image.Bounds().Dy()
			}
			var source []string
			for _, line := range result.Lines {
				if strings.TrimSpace(line.Text) == "" {
					continue
				}
				source = append(source, strings.Join(strings.Fields(line.Text), " "))
				b := line.BBox
				boxes = append(boxes, [4]int{1000 * b.X / w, 1000 * b.Y / h, 1000 * b.Right() / w, 1000 * b.Bottom() / h})
			}
			if len(source) > 0 {
				text = strings.Join(source, "\n")
			}
			return text, nil
		}, nil, &approved)
		if !ok || approved == "" || t.ctx.Err() != nil {
			return
		}
		reviewed := strings.Split(approved, "\n")
		// Keep deleted lines out of the request. If rows were added or removed,
		// never guess their positions on the original image.
		aligned := len(reviewed) == len(boxes)
		var retained [][4]int
		for i, line := range reviewed {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, line)
				if aligned {
					retained = append(retained, boxes[i])
				}
			}
		}
		boxes = retained
	} else {
		img = res.Image
	}
	ask := func(ctx context.Context) (string, error) {
		current := s.Config()
		if current.Explain != cfg.Explain || current.CaptureInput != cfg.CaptureInput || current.TranslateLanguage != cfg.TranslateLanguage {
			return "", errors.New("translation settings changed. Select the region again")
		}
		blocks, err := cfg.Explain.Translate(ctx, img, lines, job.language, key)
		if err != nil {
			return "", err
		}
		var text []string
		for i := range blocks {
			if i < len(boxes) {
				blocks[i].Box = boxes[i]
			}
			text = append(text, blocks[i].Text)
		}
		// runCard consumes these only after receiving the completed response.
		job.blocks = blocks
		return strings.Join(text, "\n"), nil
	}
	if !runCard(t.ctx, res.ScreenRegion, res.DPIScale, cfg.Explain.Model, cfg.ReducedMotion, false, nil, s.CopyText, ask, nil, nil, cardOptions{translation: job, service: s}) {
		t.Notify("Smart Screen Translator", "Could not open translation panel.")
	}
}

type screenLabel struct {
	rect winRect
	text string
}

func translationLabels(blocks []ai.Translation, w, h int) []screenLabel {
	var labels []screenLabel
	for _, block := range blocks {
		b := block.Box
		if b[0] < 0 || b[1] < 0 || b[2] > 1000 || b[3] > 1000 || b[2] <= b[0] || b[3] <= b[1] {
			continue
		}
		r := winRect{int32(b[0] * w / 1000), int32(b[1] * h / 1000), int32((b[2]*w + 999) / 1000), int32((b[3]*h + 999) / 1000)}
		if r.Right-r.Left < 8 || r.Bottom-r.Top < 8 {
			continue
		}
		labels = append(labels, screenLabel{r, block.Text})
	}
	return labels
}

// Extend the hollow selection frame only over text. Other content remains visible.
func (c *explainCard) placeTranslation(blocks []ai.Translation, w, h int) {
	labels := translationLabels(blocks, w, h)
	if len(labels) == 0 {
		c.model = "Text view only"
		return
	}
	region, _, _ := gdi32.NewProc("CreateRectRgn").Call(0, 0, 0, 0)
	if region == 0 {
		return
	}
	defer func() {
		if region != 0 {
			procDeleteObject.Call(region)
		}
	}()
	if ok, _, _ := user32.NewProc("GetWindowRgn").Call(c.frame, region); ok == 0 {
		return
	}
	for _, l := range labels {
		r := l.rect
		cell, _, _ := gdi32.NewProc("CreateRectRgn").Call(uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
		if cell == 0 {
			return
		}
		ok, _, _ := combineRegion.Call(region, region, cell, 2) // RGN_OR
		procDeleteObject.Call(cell)
		if ok == 0 {
			return
		}
	}
	if ok, _, _ := setRegion.Call(c.frame, region, 0); ok == 0 {
		return
	}
	region = 0 // owned by Windows
	c.translated = labels
	procInvalidateRect.Call(c.frame, 0, 0)
}

func (c *explainCard) toggleTranslation() {
	c.original = !c.original
	var show uintptr = 4 // SW_SHOWNOACTIVATE
	if c.original {
		show = 0
	}
	procShowWindow.Call(c.frame, show)
	procInvalidateRect.Call(c.panel, 0, 0)
}

func (c *explainCard) paintTranslation(dc uintptr) {
	setBackgroundMode.Call(dc, 1)
	setInk.Call(dc, 0xf5f5f5)
	face, _ := syscall.UTF16PtrFromString("Segoe UI")
	fonts := map[int]uintptr{}
	defer func() {
		for _, f := range fonts {
			procDeleteObject.Call(f)
		}
	}()
	for _, l := range c.translated {
		r := l.rect
		procFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), c.brush)
		if r.Right-r.Left > 24 {
			r.Left += 2
			r.Right -= 2
		}
		text, _ := syscall.UTF16PtrFromString(l.text)
		height := int(r.Bottom - r.Top)
		// Measure using the actual Windows font, then fit longer translations
		// without spilling into adjacent cells. The panel always has the full text.
		for size := max(8, min(c.px(24), height-1)); size >= 8; size-- {
			if fonts[size] == 0 {
				fonts[size], _, _ = procCreateFontW.Call(uintptr(-size), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
			}
			old, _, _ := procSelectObject.Call(dc, fonts[size])
			measured := r
			const flags = 0x800 | 0x10 // DT_NOPREFIX | DT_WORDBREAK
			drawCaption.Call(dc, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(&measured)), flags|0x400)
			fits := measured.Right <= r.Right && measured.Bottom <= r.Bottom
			if fits || size == 8 {
				if fits {
					r.Top += (r.Bottom - measured.Bottom) / 2
				}
				drawCaption.Call(dc, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|0x8000)
			}
			procSelectObject.Call(dc, old)
			if fits {
				break
			}
		}
	}
}
