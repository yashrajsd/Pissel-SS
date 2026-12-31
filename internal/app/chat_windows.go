package app

import (
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/handoff"
)

func (c *explainCard) chooseChat() {
	if c.picking {
		c.closePicker()
		return
	}
	c.options = nil
	for _, d := range handoff.List() {
		if d.Assistant != "" {
			c.options = append(c.options, d)
		}
	}
	if len(c.options) == 0 {
		c.sendStatus = "Open a chat in Cursor, Codex, VS Code or Antigravity."
	} else {
		c.picking = true
		c.offset = 0
		procShowWindow.Call(c.edit, 0)
	}
	procInvalidateRect.Call(c.panel, 0, 0)
}

func (c *explainCard) closePicker() {
	c.picking = false
	procShowWindow.Call(c.edit, swShow)
	procInvalidateRect.Call(c.panel, 0, 0)
}

func (c *explainCard) submitPrompt() {
	if c.sentTo == c.target.ID || c.sendResult != nil || c.answer == "" {
		return
	}
	target, text := c.target, ai.DebugPrompt(c.answer)
	result := make(chan error, 1)
	c.sendResult = result
	c.sendStatus = "Checking the visible chat..."
	go func() { result <- c.chat.Send(c.ctx, target, text) }()
	procInvalidateRect.Call(c.panel, 0, 0)
}

type cardButton struct {
	id, caption         string
	x, y, right, bottom int
	bg, fg              uintptr
}

func (c *explainCard) rows() int { return max(1, (c.h-c.px(145))/c.px(48)) }

func (c *explainCard) buttons() []cardButton {
	px := c.px
	end := c.w - px(20)
	bottom := c.h - px(18)
	var out []cardButton
	const muted = 0xc9c2bd
	const surface = 0x302c29
	const white = 0xf8f6f5
	const accent = 0xffd0bc
	const ink = 0x2d2118
	add := func(id, caption string, left, top, right int, bg, fg uintptr) {
		out = append(out, cardButton{id, caption, left, top, right, top + px(36), bg, fg})
	}
	add("close", "\u00d7", end-px(36), px(13), end, surface, white)
	if g := c.guide; g != nil {
		if g.pending == nil {
			if len(g.steps) > 0 {
				add("reset", "New goal", px(20), bottom-px(36), px(115), surface, white)
			}
			if g.index > 0 {
				add("back", "Back", px(123), bottom-px(36), px(200), surface, white)
			}
			add("next", g.caption(), end-px(157), bottom-px(36), end, accent, ink)
		}
		return out
	}
	if c.book != nil {
		c.bookControls(add)
		return out
	}
	if c.review != nil {
		if c.answer != "" {
			add("approve", "Send text", end-px(123), bottom-px(36), end, accent, ink)
		}
		return out
	}
	if c.choice != nil {
		add(inputOCR, "OCR + AI", px(20), px(57), c.w/2-px(5), surface, white)
		add(inputImage, "AI", c.w/2+px(5), px(57), end, surface, white)
		return out
	}
	if c.picking {
		for i := c.offset; i < min(c.offset+c.rows(), len(c.options)); i++ {
			d := c.options[i]
			mark := ""
			if d.ID == c.target.ID {
				mark = "\u2713  "
			}
			add("session", mark+d.Assistant+"   /   "+d.Title, px(20), px(70)+(i-c.offset)*px(48), end, surface, white)
		}
		if c.offset > 0 {
			add("prev", "Previous", px(20), bottom-px(36), px(114), surface, white)
		}
		if c.offset+c.rows() < len(c.options) {
			add("next", "Next", px(124), bottom-px(36), px(206), surface, white)
		}
		add("cancel", "Back", end-px(90), bottom-px(36), end, surface, white)
		return out
	}
	if c.answer == "" {
		return out
	}
	a, b := uintptr(surface), uintptr(0)
	if c.showPrompt {
		a, b = b, a
	}
	if c.narrator != nil {
		add("listen", c.voiceLabel(), end-px(134), px(13), end-px(44), surface, accent)
	}
	add("report", "Diagnosis", px(20), px(13), px(126), a, white)
	add("prompt", "Fix prompt", px(130), px(13), px(244), b, white)
	title := "Choose session"
	if c.target.ID != "" {
		title = c.target.Assistant + "   /   " + c.target.Title
	}
	add("choose", title+"   \u2304", px(20), bottom-px(82), end, surface, white)
	caption := "Send prompt  \u2197"
	bg, fg := uintptr(accent), uintptr(ink)
	if c.sendResult != nil {
		caption = "Sending..."
	} else if c.target.ID == "" {
		bg, fg = surface, muted
	} else if c.sentTo == c.target.ID {
		caption = "Submitted"
		bg, fg = surface, 0xc4e4a4
	}
	add("copy", c.action, px(20), bottom-px(36), px(143), surface, white)
	if !c.showPrompt {
		add("copyPrompt", "Copy prompt", px(151), bottom-px(36), px(282), surface, white)
	}
	add("send", caption, max(px(290), end-px(158)), bottom-px(36), end, bg, fg)
	return out
}

func (c *explainCard) hit(x, y int) int {
	for i, b := range c.buttons() {
		if x >= b.x && x < b.right && y >= b.y && y < b.bottom {
			return i + 1
		}
	}
	return 0
}

func (c *explainCard) click(x, y int) {
	n := c.hit(x, y)
	if n == 0 {
		return
	}
	b := c.buttons()[n-1]
	c.hover = 0
	if b.id == "close" {
		procPostMessageW.Call(c.panel, wmClose, 0, 0)
		return
	}
	if c.guide != nil {
		c.guide.action(c, b.id)
		return
	}
	if b.id == "listen" {
		c.toggleReading()
		return
	}
	if c.book != nil {
		c.bookClick(b)
		return
	}
	if c.review != nil {
		c.acceptReview()
		return
	}
	if c.choice != nil {
		*c.choice = b.id
		return
	}
	if c.sendResult != nil {
		return
	}
	switch b.id {
	case "report", "prompt":
		if c.showPrompt != (b.id == "prompt") {
			c.togglePrompt()
		}
	case "choose", "cancel":
		c.chooseChat()
	case "session":
		d := c.options[c.offset+(b.y-c.px(70))/c.px(48)]
		if err := c.chat.Select(d); err != nil {
			c.sendStatus = err.Error()
		} else {
			c.target = d
			c.sendStatus = ""
		}
		c.closePicker()
	case "next":
		c.offset += c.rows()
	case "prev":
		c.offset = max(0, c.offset-c.rows())
	case "send":
		if c.target.ID == "" {
			c.chooseChat()
		} else {
			c.submitPrompt()
		}
	case "copy":
		c.copyCurrent()
	case "copyPrompt":
		c.sendStatus = "Fix prompt copied."
		if c.copyText(ai.DebugPrompt(c.answer)) != nil {
			c.sendStatus = "Copy failed."
		}
	}
	procInvalidateRect.Call(c.panel, 0, 0)
}

var fillRegion = gdi32.NewProc("FillRgn")
var setBackgroundMode = gdi32.NewProc("SetBkMode")

func (c *explainCard) paintDebug(dc uintptr, label func(string, int, int, int, uintptr, uintptr, uintptr)) {
	px := c.px
	setBackgroundMode.Call(dc, 1)
	if g := c.guide; g != nil {
		label(c.title, px(20), px(15), c.w-px(70), c.heading, 0xffd0bc, 0)
		label("Visible area incl. overlaps → "+g.config.Provider+"   ·   Hide secrets", px(20), c.h-px(91), c.w-px(16), c.font, 0xccc4bb, 0)
	} else if c.book != nil {
		c.paintBook(label)
	} else if c.review != nil {
		label(c.title, px(20), px(15), c.w-px(70), c.heading, 0xffd0bc, 0)
		status := c.sendStatus
		if status == "" {
			status = "Text only to " + c.model + "   /   Ctrl + Enter"
		}
		label(status, px(20), c.h-px(53), c.w-px(156), c.font, 0xccc4bb, 0)
	} else if c.choice != nil {
		label(c.title, px(20), px(15), c.w-px(70), c.heading, 0xffd0bc, 0)
		label("Review text", px(20), px(94), c.w/2-px(5), c.font, 0xccc4bb, 1)
		label("Send image", c.w/2+px(5), px(94), c.w-px(20), c.font, 0xccc4bb, 1)
	} else if c.picking {
		label("Choose session", px(20), px(15), c.w-px(70), c.heading, 0xf8f6f5, 0)
	} else if c.answer == "" {
		label("Debug mode", px(20), px(15), c.w-px(70), c.heading, 0xffd0bc, 0)
		label(c.model, px(20), c.h-px(54), c.w-px(20), c.font, 0xafa6a0, 0)
	} else {
		status := c.sendStatus
		if status == "" {
			status = "Send uses the visible chat and may start code edits."
		}
		label(status, px(20), c.h-px(136), c.w-px(20), c.font, 0xccc4bb, 0)
	}
	for i, b := range c.buttons() {
		bg := b.bg
		if i+1 == c.hover {
			if bg == 0xffd0bc {
				bg = 0xffe1d6
			} else {
				bg = 0x443e38
			}
		}
		if bg != 0 {
			r, _, _ := roundRegion.Call(uintptr(b.x), uintptr(b.y), uintptr(b.right+1), uintptr(b.bottom+1), uintptr(px(18)), uintptr(px(18)))
			brush, _, _ := procCreateSolidBrush.Call(bg)
			fillRegion.Call(dc, r, brush)
			procDeleteObject.Call(brush)
			procDeleteObject.Call(r)
		}
		align := uintptr(1)
		pad := px(4)
		if b.id == "choose" || b.id == "session" || b.id == "book" || b.id == "books" {
			align = 0
			pad = px(12)
		}
		font := c.font
		if b.id == "send" || b.id == "close" {
			font = c.heading
		}
		label(b.caption, b.x+pad, b.y+px(2), b.right-pad, font, b.fg, align)
	}
}

func darkScroll(hwnd uintptr) {
	theme := syscall.NewLazyDLL("uxtheme.dll").NewProc("SetWindowTheme")
	if theme.Find() == nil {
		name, _ := syscall.UTF16PtrFromString("DarkMode_Explorer")
		theme.Call(hwnd, uintptr(unsafe.Pointer(name)), 0)
	}
}
