package app

import (
	"context"
	"math"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/internal/handoff"
	"github.com/yashrajsd/pissel/pkg/models"
)

func (t *TrayApp) syncExplainShortcut(hwnd uintptr) {
	enabled := t.service.Config().Explain.Enabled
	syncKey := func(id uintptr, shortcut string, registered *bool, title, menu string) {
		if enabled == *registered {
			return
		}
		if !enabled {
			procUnregisterHotKey.Call(hwnd, id)
			*registered = false
			return
		}
		hk, err := capture.ParseHotkey(shortcut)
		if err != nil {
			return
		}
		ok, _, _ := procRegisterHotKey.Call(hwnd, id, uintptr(hk.Modifiers), uintptr(hk.VK))
		*registered = ok != 0
		if !*registered {
			t.Notify(title, shortcut+" is in use. Choose "+menu+" from the tray.")
		}
	}
	syncKey(explainHotkeyID, "Ctrl+Shift+Q", &t.explainRegistered, "Screen Explain", "Explain selection")
	syncKey(debugHotkeyID, "Ctrl+Alt+Shift+D", &t.debugRegistered, "Debug mode", "Debug error")
}

// Queue work on the tray thread so shutdown and the capture wait group stay serialized.
func (t *TrayApp) RequestDebug() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hwnd == 0 {
		return false
	}
	ok, _, _ := procPostMessageW.Call(t.hwnd, wmCommand, menuDebug, 0)
	return ok != 0
}

func (t *TrayApp) startExplainAsync(debug bool) {
	title := "Screen Explain"
	if debug {
		title = "Debug mode"
	}
	if !t.explainMu.TryLock() {
		t.Notify(title, "Close the current explanation first.")
		return
	}
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		defer t.explainMu.Unlock()
		s := t.service
		cfg := s.Config()
		c := cfg.Explain
		if !c.Enabled {
			t.Notify(title, "Enable Screen Explain in Settings and choose a vision model.")
			return
		}
		key, err := ai.VisionKey(c.Provider)
		if err != nil {
			t.Notify(title, err.Error())
			return
		}
		if !s.captureMu.TryLock() {
			t.Notify(title, "A capture is already in progress.")
			return
		}
		res, err := s.capturer.CaptureInteractive(t.ctx)
		s.captureMu.Unlock()
		if err != nil {
			if err != capture.ErrCaptureCancelled && err != capture.ErrEmptySelection {
				t.Notify(title, "Could not capture this selection.")
			}
			return
		}
		if s.Config().Explain != c || t.ctx.Err() != nil {
			return
		}
		if !showExplanation(t.ctx, res.ScreenRegion, res.DPIScale, c.Model, cfg.ReducedMotion, debug, &s.Chat, s.CopyText, func(ctx context.Context) (string, error) {
			if debug {
				return c.Debug(ctx, res.Image, key)
			}
			return c.Explain(ctx, res.Image, key)
		}) {
			t.Notify(title, "Could not open the explanation window.")
		}
	}()
}

var (
	explainClass   sync.Once
	explainWindows sync.Map
	roundRegion    = gdi32.NewProc("CreateRoundRectRgn")
	combineRegion  = gdi32.NewProc("CombineRgn")
	setRegion      = user32.NewProc("SetWindowRgn")
	drawCaption    = user32.NewProc("DrawTextW")
	setInk         = gdi32.NewProc("SetTextColor")
	setPaper       = gdi32.NewProc("SetBkColor")
)

var explainGradient = syscall.NewLazyDLL("msimg32.dll").NewProc("GradientFill")

// TRIVERTEX uses 16-bit channels, with the high byte specifying intensity.
type explainVertex struct {
	X, Y       int32
	R, G, B, A uint16
}

func glowPoint(x, y int32, phase float64) explainVertex {
	return explainVertex{x, y, uint16(160+75*math.Sin(phase)) << 8, uint16(168+71*math.Sin(phase+2.4)) << 8, 0xff00, 0}
}

const explainPaper = 0x1d1917

type explainCard struct {
	picking                                  bool
	options                                  []handoff.Destination
	offset, hover                            int
	chat                                     *handoff.Router
	ctx                                      context.Context
	target                                   handoff.Destination
	sendResult                               chan error
	sendStatus, sentTo                       string
	panel, frame, edit, font, heading, brush uintptr
	w, h                                     int
	scale, phase                             float64
	model, answer, action                    string
	title                                    string
	debug, showPrompt                        bool
	copyText                                 func(string) error
}

func (c *explainCard) px(n int) int { return int(math.Round(float64(n) * c.scale)) }

func cardPosition(b models.BoundingBox, work winRect, w, h, g int) (int, int) {
	l, t, r, d := int(work.Left), int(work.Top), int(work.Right), int(work.Bottom)
	x, y := b.X, b.Bottom()+g
	if y+h > d {
		switch {
		case b.Right()+g+w <= r:
			x, y = b.Right()+g, b.Y
		case b.X-g-w >= l:
			x, y = b.X-g-w, b.Y
		case b.Y-g-h >= t:
			y = b.Y - g - h
		default:
			x, y = b.Right()-w-g, b.Bottom()-h-g
		}
	}
	return max(l, min(x, r-w)), max(t, min(y, d-h))
}

// The selection window has a hollow region. No screenshot copy is painted or saved.
func shapeExplain(hwnd uintptr, w, h, r, inset int) bool {
	region := func(i int) uintptr {
		a, _, _ := roundRegion.Call(uintptr(i), uintptr(i), uintptr(w-i+1), uintptr(h-i+1), uintptr(max(1, r-2*i)), uintptr(max(1, r-2*i)))
		return a
	}
	outer := region(0)
	if outer == 0 {
		return false
	}
	if inset > 0 {
		inner := region(inset)
		ok, _, _ := combineRegion.Call(outer, outer, inner, 4)
		procDeleteObject.Call(inner)
		if ok == 0 {
			procDeleteObject.Call(outer)
			return false
		}
	}
	ok, _, _ := setRegion.Call(hwnd, outer, 0)
	if ok == 0 {
		procDeleteObject.Call(outer)
	}
	return ok != 0
}

func showExplanation(parent context.Context, b models.BoundingBox, scale float64, model string, reduced, debug bool, router *handoff.Router, copyText func(string) error, ask func(context.Context) (string, error)) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	instance, _, _ := procGetModuleHandleW.Call(0)
	class, _ := syscall.UTF16PtrFromString("PixelScreenExplain")
	explainClass.Do(func() {
		cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
		wc := wndClassExW{hInstance: instance, lpszClassName: class, hCursor: cursor, lpfnWndProc: syscall.NewCallback(explainProc)}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
	c := &explainCard{chat: router, ctx: ctx, model: model, debug: debug, title: "Screen Explain", scale: max(1, scale), copyText: copyText}
	px := c.px
	bounds := winRect{int32(b.X), int32(b.Y), int32(b.Right()), int32(b.Bottom())}
	mon, _, _ := user32.NewProc("MonitorFromRect").Call(uintptr(unsafe.Pointer(&bounds)), 2)
	var info struct {
		Size          uint32
		Monitor, Work winRect
		Flags         uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := user32.NewProc("GetMonitorInfoW").Call(mon, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return false
	}
	work := info.Work
	c.w = min(px(418), int(work.Right-work.Left))
	c.h = min(px(264), int(work.Bottom-work.Top))
	if debug {
		c.title = "Debug mode"
		c.w = min(px(556), int(work.Right-work.Left))
		c.h = min(px(536), int(work.Bottom-work.Top))
	}
	x, y := cardPosition(b, work, c.w, c.h, px(12))
	create := func(ex uintptr, x, y, w, h int) uintptr {
		hwnd, _, _ := procCreateWindowExW.Call(ex|0x88, uintptr(unsafe.Pointer(class)), 0, 0x82000000, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, instance, 0)
		return hwnd
	}
	g := max(1, min(px(3), b.Width/4, b.Height/4))
	fw, fh := b.Width, b.Height
	c.frame = create(0x08000000, b.X, b.Y, fw, fh)
	if c.frame == 0 {
		return false
	}
	defer procDestroyWindow.Call(c.frame)
	if !shapeExplain(c.frame, fw, fh, px(16), g) {
		return false
	}
	c.panel = create(0, x, y, c.w, c.h)
	if c.panel == 0 {
		return false
	}
	defer func() {
		procDestroyWindow.Call(c.panel)
		procDeleteObject.Call(c.font)
		procDeleteObject.Call(c.heading)
		procDeleteObject.Call(c.brush)
	}()
	shapeExplain(c.panel, c.w, c.h, px(32), 0)
	setWindowText(c.panel, c.title)
	face, _ := syscall.UTF16PtrFromString("Segoe UI")
	font := func(size, weight int) uintptr {
		f, _, _ := procCreateFontW.Call(uintptr(-px(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
		return f
	}
	c.font = font(15, 400)
	c.heading = font(16, 600)
	c.brush, _, _ = procCreateSolidBrush.Call(explainPaper)
	reserved, top := 102, 54
	if c.debug && router != nil {
		reserved, top = 202, 64
		c.target = router.Selected()
	}
	edit, _ := syscall.UTF16PtrFromString("EDIT")
	c.edit, _, _ = procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(edit)), 0, wsChild|wsVisible|esReadOnly|esMultiline|esAutoVScroll|wsVScroll, uintptr(px(20)), uintptr(px(top)), uintptr(c.w-px(34)), uintptr(c.h-px(reserved)), c.panel, 0, instance, 0)
	if c.edit == 0 {
		return false
	}
	if debug {
		darkScroll(c.edit)
	}
	procSendMessageW.Call(c.edit, wmSetFont, c.font, 0)
	if debug {
		setWindowText(c.edit, "Tracing the error and checking possible causes...")
	} else {
		setWindowText(c.edit, "Reading your selection\u2026")
	}
	interval := uintptr(40)
	if reduced {
		interval = 150
	}
	if id, _, _ := user32.NewProc("SetTimer").Call(c.panel, 1, interval, 0); id == 0 {
		return false
	}
	explainWindows.Store(c.frame, c)
	explainWindows.Store(c.panel, c)
	defer explainWindows.Delete(c.frame)
	defer explainWindows.Delete(c.panel)
	procShowWindow.Call(c.frame, 4)
	procShowWindow.Call(c.panel, swShow)
	procSetForegroundWin.Call(c.panel)
	type response struct {
		text string
		err  error
	}
	result := make(chan response, 1)
	go func() { answer, err := ask(ctx); result <- response{answer, err} }()
	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		if c.picking && msg.message == 0x100 && msg.wParam == 27 {
			c.closePicker()
			continue
		}
		if ctx.Err() != nil || (msg.message == 0x100 && msg.wParam == 27) {
			break
		}
		if c.debug && msg.message == 0x100 && msg.wParam == 9 {
			c.togglePrompt()
			continue
		}
		if msg.message == 0x113 && msg.hwnd == c.panel {
			select {
			case err := <-c.sendResult:
				c.sendResult = nil
				if err != nil {
					c.sendStatus = err.Error()
				} else {
					c.sentTo = c.target.ID
					c.sendStatus = "Submitted. Check the chat for its response."
				}
				procInvalidateRect.Call(c.panel, 0, 0)
			case r := <-result:
				if r.err != nil {
					r.text = r.err.Error()
				} else {
					c.answer = r.text
					c.action = c.copyLabel()
				}
				setWindowText(c.edit, strings.ReplaceAll(strings.ReplaceAll(r.text, "\r\n", "\n"), "\n", "\r\n"))
				procInvalidateRect.Call(c.panel, 0, 0)
			default:
			}
			if !reduced {
				c.phase += 0.07
				procInvalidateRect.Call(c.frame, 0, 0)
			}
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	return true
}

func (c *explainCard) copyLabel() string {
	if !c.debug {
		return "Copy"
	}
	if c.showPrompt {
		return "Copy prompt"
	}
	return "Copy report"
}

func (c *explainCard) currentText() string {
	if c.debug && c.showPrompt {
		return ai.DebugPrompt(c.answer)
	}
	return c.answer
}

func (c *explainCard) togglePrompt() {
	if c.picking || !c.debug || c.answer == "" {
		return
	}
	if c.sendResult != nil {
		return
	}
	c.showPrompt = !c.showPrompt
	if c.chat != nil && c.showPrompt {
		c.target = c.chat.Selected()
	}
	c.action = c.copyLabel()
	setWindowText(c.edit, strings.ReplaceAll(c.currentText(), "\n", "\r\n"))
	procInvalidateRect.Call(c.panel, 0, 0)
}

func (c *explainCard) copyCurrent() {
	if c.answer == "" {
		return
	}
	c.action = "Copied"
	if c.copyText(c.currentText()) != nil {
		c.action = "Copy failed"
	}
	procInvalidateRect.Call(c.panel, 0, 0)
}

func explainProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	if v, ok := explainWindows.Load(hwnd); ok {
		c := v.(*explainCard)
		switch msg {
		case wmClose:
			// Also wake the message loop for synchronous WM_CLOSE (e.g. Alt+F4).
			procPostMessageW.Call(c.panel, 0x100, 27, 0)
			return 0
		case 0x84:
			if hwnd == c.frame {
				return ^uintptr(0)
			}
		case 0x138, 0x133:
			setInk.Call(wp, 0xfff4ed)
			setPaper.Call(wp, explainPaper)
			return c.brush
		case 0x200:
			if hwnd == c.panel && c.debug && c.chat != nil {
				n := c.hit(int(int16(lp)), int(int16(lp>>16)))
				if n != c.hover {
					c.hover = n
					procInvalidateRect.Call(c.panel, 0, 0)
				}
			}
		case wmLButtonUp:
			x, y := int(int16(lp)), int(int16(lp>>16))
			if hwnd == c.panel {
				if c.debug && c.chat != nil {
					c.click(x, y)
					return 0
				}
				if y < c.px(48) && x >= c.w-c.px(88) {
					procPostMessageW.Call(hwnd, 0x100, 27, 0)
				}
				if y > c.h-c.px(45) && c.answer != "" {
					if c.debug && x < c.px(236) {
						c.togglePrompt()
					} else if x >= c.w-c.px(135) {
						c.copyCurrent()
					}
				}
			}
			return 0
		case wmPaint:
			var ps paintStruct
			dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			c.paint(hwnd, dc)
			procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func (c *explainCard) paint(hwnd, dc uintptr) {
	var rect winRect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	if hwnd == c.frame {
		// Paint only the hollow window region. Sweep the gradient along its long axis.
		vertices := [2]explainVertex{glowPoint(0, 0, c.phase), glowPoint(rect.Right, rect.Bottom, c.phase+2.5)}
		indices := [2]uint32{0, 1}
		var direction uintptr
		if rect.Bottom > rect.Right {
			direction = 1
		}
		explainGradient.Call(dc, uintptr(unsafe.Pointer(&vertices)), 2, uintptr(unsafe.Pointer(&indices)), 1, direction)
		return
	}
	procFillRect.Call(dc, uintptr(unsafe.Pointer(&rect)), c.brush)
	setPaper.Call(dc, explainPaper)
	label := func(text string, x, y, right int, font, ink, align uintptr) {
		str, _ := syscall.UTF16PtrFromString(text)
		r := winRect{int32(x), int32(y), int32(right), int32(y + c.px(32))}
		old, _, _ := procSelectObject.Call(dc, font)
		setInk.Call(dc, ink)
		drawCaption.Call(dc, uintptr(unsafe.Pointer(str)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x8824|align)
		procSelectObject.Call(dc, old)
	}
	px := c.px
	if c.debug && c.chat != nil {
		c.paintDebug(dc, label)
		return
	}
	label("\u2726  "+c.title, px(20), px(9), c.w-px(90), c.heading, 0xffc2bd, 0)
	label("Close  \u00d7", c.w-px(88), px(9), c.w-px(19), c.font, 0xf6e5dd, 2)
	if c.debug && c.answer != "" {
		toggle := "Review fix prompt  [Tab]"
		if c.showPrompt {
			toggle = "Back to diagnosis  [Tab]"
		}
		label(toggle, px(20), c.h-px(42), c.w-px(142), c.font, 0xffc2bd, 0)
	} else {
		label(c.model, px(20), c.h-px(42), c.w-px(96), c.font, 0xc6ab9f, 0)
	}
	label(c.action, c.w-px(137), c.h-px(42), c.w-px(20), c.heading, 0xefdf80, 2)
}
