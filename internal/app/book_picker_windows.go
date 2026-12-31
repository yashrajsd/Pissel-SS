package app

import (
	"context"
	"fmt"
	"time"

	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/notebook"
)

type bookPicker struct {
	books    []notebook.Book
	selected int
	expanded bool
	mode     string
	deadline time.Time
	seconds  int
}

func chooseNotebook(ctx context.Context, res *document.CaptureResult, cfg Config, books []notebook.Book, active string, shortcut bool) (string, string, error) {
	p := &bookPicker{books: books, selected: -1, mode: cfg.CaptureInput}
	if !cfg.Explain.Enabled {
		p.mode = inputLocal
	}
	for i, b := range books {
		if b.ID == active {
			p.selected = i
			break
		}
	}
	p.expanded = p.selected < 0
	var mode string
	if shortcut && p.selected >= 0 && (p.mode == inputOCR || p.mode == inputImage) {
		// Keep existing auto-add, with a short opportunity to switch or cancel.
		p.seconds = 3
	}
	if !runCard(ctx, res.ScreenRegion, res.DPIScale, "Study note", cfg.ReducedMotion, false, nil, nil, nil, &mode, nil, cardOptions{book: p, style: &cfg.Character}) || mode == "" || ctx.Err() != nil {
		return "", "", capture.ErrCaptureCancelled
	}
	if mode == "new-book" {
		return p.mode, "", nil
	}
	if p.selected < 0 {
		return "", "", capture.ErrCaptureCancelled
	}
	return mode, p.books[p.selected].ID, nil
}

func (c *explainCard) bookControls(add func(string, string, int, int, int, uintptr, uintptr)) {
	p, px := c.book, c.px
	end := c.w - px(20)
	const bg = 0x302c29
	const fg = 0xf8f6f5
	if p.expanded {
		for i := c.offset; i < min(len(p.books), c.offset+3); i++ {
			name := p.books[i].Title
			if i == p.selected {
				name = "\u2713  " + name
			}
			add("book", name, px(20), px(57)+(i-c.offset)*px(42), end, bg, fg)
		}
		y := c.h - px(52)
		add("new-book", "New notebook", px(20), y, px(152), bg, 0xffd0bc)
		if c.offset > 0 {
			add("prev", "<", end-px(163), y, end-px(125), bg, fg)
		}
		if c.offset+3 < len(p.books) {
			add("next", ">", end-px(119), y, end-px(81), bg, fg)
		}
		if p.selected >= 0 {
			add("back", "Back", end-px(75), y, end, bg, fg)
		}
		return
	}
	if p.mode == inputLocal {
		add(inputLocal, "Save OCR text", px(20), px(60), end, 0xffd0bc, 0x2d2118)
	} else if p.mode == inputOCR || p.mode == inputImage {
		name := "OCR + AI"
		if p.mode == inputImage {
			name = "Image + AI"
		}
		if p.seconds > 0 {
			name += fmt.Sprintf("  (%ds)", p.seconds)
		}
		add(p.mode, name, px(20), px(60), end, 0xffd0bc, 0x2d2118)
	} else {
		add(inputOCR, "OCR + AI", px(20), px(60), c.w/2-px(4), bg, fg)
		add(inputImage, "AI", c.w/2+px(4), px(60), end, bg, fg)
	}
	if p.mode != inputLocal {
		add(inputLocal, "OCR only · Save locally", px(20), px(106), end, bg, fg)
	}
	add("books", "\u2304    "+p.books[p.selected].Title, px(20), c.h-px(54), end, bg, 0xffd0bc)
}

func (c *explainCard) bookClick(b cardButton) {
	p := c.book
	p.seconds = 0
	switch b.id {
	case "books":
		p.expanded = true
		c.offset = p.selected / 3 * 3
	case "book":
		p.selected = c.offset + (b.y-c.px(57))/c.px(42)
		p.expanded = false
	case "prev":
		c.offset -= 3
	case "next":
		c.offset += 3
	case "back":
		p.expanded = false
	case inputLocal, inputImage, inputOCR, "new-book":
		*c.choice = b.id
	}
	procInvalidateRect.Call(c.panel, 0, 0)
}
func (c *explainCard) bookTick() bool {
	p := c.book
	if p.seconds == 0 {
		return false
	}
	if p.deadline.IsZero() {
		p.deadline = time.Now().Add(3 * time.Second)
	}
	remaining := time.Until(p.deadline)
	if remaining <= 0 {
		*c.choice = p.mode
		return true
	}
	if sec := int(remaining/time.Second) + 1; sec != p.seconds {
		p.seconds = sec
		procInvalidateRect.Call(c.panel, 0, 0)
	}
	return false
}
func (c *explainCard) paintBook(label func(string, int, int, int, uintptr, uintptr, uintptr)) {
	p, px := c.book, c.px
	title := "Study note"
	if p.expanded {
		title = "Choose notebook"
	}
	label(title, px(20), px(15), c.w-px(70), c.heading, 0xffd0bc, 0)
	if p.expanded {
		if len(p.books) == 0 {
			label("Create a notebook to keep this selection.", px(20), px(87), c.w-px(20), c.font, 0xccc4bb, 0)
		}
		return
	}
	if p.mode == inputLocal {
		label("On this device · No AI", px(20), px(110), c.w-px(20), c.font, 0xccc4bb, 0)
	}
	hint := "Remembered for this session"
	if p.seconds > 0 && p.mode == inputImage {
		hint = "Future shortcuts send here after 3 seconds"
	}
	label(hint, px(20), c.h-px(90), c.w-px(20), c.font, 0xc6ab9f, 0)
}
