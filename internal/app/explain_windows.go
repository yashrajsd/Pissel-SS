package app

import (
	"context"
	"github.com/yashrajsd/pissel/internal/speech"
	"math"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/brand"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/handoff"
	"github.com/yashrajsd/pissel/internal/jelly"
	"github.com/yashrajsd/pissel/pkg/models"
)

// Queue work on the tray thread so shutdown and the capture wait group stay serialized.
func (t *TrayApp) RequestStudy() bool     { return t.requestCommand(menuStudy) }
func (t *TrayApp) RequestGuide() bool     { return t.requestCommand(menuGuide) }
func (t *TrayApp) RequestDebug() bool     { return t.requestCommand(menuDebug) }
func (t *TrayApp) RequestExplain() bool   { return t.requestCommand(menuExplain) }
func (t *TrayApp) RequestTranslate() bool { return t.requestCommand(menuTranslate) }
func (t *TrayApp) requestCommand(command uintptr) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hwnd == 0 {
		return false
	}
	ok, _, _ := procPostMessageW.Call(t.hwnd, wmCommand, command, 0)
	return ok != 0
}

func (t *TrayApp) startExplainAsync(command int) {
	debug := command == menuDebug
	title := "Screen Explain"
	if command == menuTranslate {
		title = "Translate to " + t.service.Config().TranslateLanguage
	}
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
		mode := inputImage
		if err == nil {
			mode, err = chooseInput(t.ctx, res, cfg, title)
		}
		s.captureMu.Unlock()
		if err != nil {
			if err != capture.ErrCaptureCancelled && err != capture.ErrEmptySelection {
				t.Notify(title, "Could not capture this selection.")
			}
			return
		}
		if s.Config().Explain != c || s.Config().CaptureInput != cfg.CaptureInput || t.ctx.Err() != nil {
			return
		}
		if command == menuTranslate {
			t.translateSelection(res, cfg, mode, key)
			return
		}
		var text string
		if mode == inputOCR {
			text, err = s.reviewOCR(t.ctx, res, cfg)
			if err != nil || s.Config().Explain != c {
				return
			}
		}
		var reaction ai.Reaction
		if !runCard(t.ctx, res.ScreenRegion, res.DPIScale, c.Model, cfg.ReducedMotion, debug, &s.Chat, s.CopyText, func(ctx context.Context) (string, error) {
			if mode == inputOCR {
				if debug {
					return c.DebugText(ctx, text, key)
				}
				if cfg.Character.Hidden {
					return c.ExplainText(ctx, text, key)
				}
				answer, r, e := c.ExplainCompanion(ctx, nil, text, key)
				reaction = r
				return answer, e
			}
			if debug {
				return c.Debug(ctx, res.Image, key)
			}
			if cfg.Character.Hidden {
				return c.Explain(ctx, res.Image, key)
			}
			answer, r, e := c.ExplainCompanion(ctx, res.Image, "", key)
			reaction = r
			return answer, e
		}, nil, nil, cardOptions{service: s, reaction: &reaction}) {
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

type cardOptions struct {
	style       *jelly.Style
	reaction    *ai.Reaction
	guide       *guideSession
	service     *Service
	book        *bookPicker
	translation *translationJob
}
type explainCard struct {
	pet                                      *companion
	guide                                    *guideSession
	narrator                                 *Service
	reading                                  uint64
	language                                 string
	translated                               []screenLabel
	original                                 bool
	book                                     *bookPicker
	review                                   *string
	choice                                   *string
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
	return runCard(parent, b, scale, model, reduced, debug, router, copyText, ask, nil, nil)
}

func chooseInput(ctx context.Context, res *document.CaptureResult, cfg Config, title string) (string, error) {
	if cfg.CaptureInput == inputImage || cfg.CaptureInput == inputOCR {
		return cfg.CaptureInput, nil
	}
	var mode string
	if !runCard(ctx, res.ScreenRegion, res.DPIScale, title, cfg.ReducedMotion, false, nil, nil, nil, &mode, nil, cardOptions{style: &cfg.Character}) || mode == "" || ctx.Err() != nil {
		return "", capture.ErrCaptureCancelled
	}
	return mode, nil
}

func (s *Service) reviewOCR(ctx context.Context, res *document.CaptureResult, cfg Config) (string, error) {
	var text string
	ok := runCard(ctx, res.ScreenRegion, res.DPIScale, cfg.Explain.Provider, cfg.ReducedMotion, false, nil, nil, func(ctx context.Context) (string, error) {
		return s.selectionText(ctx, res.Image)
	}, nil, &text, cardOptions{style: &cfg.Character})
	if !ok || text == "" || ctx.Err() != nil {
		return "", capture.ErrCaptureCancelled
	}
	return text, nil
}

func runCard(parent context.Context, b models.BoundingBox, scale float64, model string, reduced, debug bool, router *handoff.Router, copyText func(string) error, ask func(context.Context) (string, error), choice, review *string, options ...cardOptions) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	instance, _, _ := procGetModuleHandleW.Call(0)
	class, _ := syscall.UTF16PtrFromString("PixelScreenExplain")
	explainClass.Do(func() {
		cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
		large, small := brand.Icons()
		wc := wndClassExW{hIcon: large, hIconSm: small, hInstance: instance, lpszClassName: class, hCursor: cursor, lpfnWndProc: syscall.NewCallback(explainProc)}
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
	c := &explainCard{review: review, choice: choice, chat: router, ctx: ctx, model: model, debug: debug, title: "Screen Explain", scale: max(1, scale), copyText: copyText}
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
	if review != nil {
		c.title = "Review OCR text"
		c.w = min(px(534), int(work.Right-work.Left))
		c.h = min(px(398), int(work.Bottom-work.Top))
	}
	if choice != nil {
		c.title = model
		c.w = min(px(398), int(work.Right-work.Left))
		c.h = min(px(142), int(work.Bottom-work.Top))
	}
	var opts cardOptions
	if len(options) > 0 {
		opts = options[0]
	}
	c.narrator = opts.service
	c.guide = opts.guide
	if c.guide != nil {
		c.guide.work = work
		c.title = "Pissel Guide   /   What do you want to do?"
		c.w = min(px(470), int(work.Right-work.Left))
		c.h = min(px(246), int(work.Bottom-work.Top))
	}
	defer c.stopReading()
	if opts.translation != nil {
		c.language = opts.translation.language
		c.title = "Translate to " + opts.translation.language
	}
	if opts.book != nil {
		c.book = opts.book
		c.w = min(px(412), int(work.Right-work.Left))
		c.h = min(px(255), int(work.Bottom-work.Top))
	}
	x, y := cardPosition(b, work, c.w, c.h, px(12))
	create := func(ex uintptr, x, y, w, h int) uintptr {
		hwnd, _, _ := procCreateWindowExW.Call(ex|0x88, uintptr(unsafe.Pointer(class)), 0, 0x82000000, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, instance, 0)
		return hwnd
	}
	g := max(1, min(px(3), b.Width/4, b.Height/4))
	fw, fh := max(1, b.Width), max(1, b.Height)
	frameStyle := uintptr(0x08000000)
	if c.guide != nil {
		frameStyle |= 0x80020
	} // layered, transparent to mouse input
	c.frame = create(frameStyle, b.X, b.Y, fw, fh)
	if c.frame == 0 {
		return false
	}
	defer procDestroyWindow.Call(c.frame)
	if c.guide != nil {
		if ok, _, _ := user32.NewProc("SetLayeredWindowAttributes").Call(c.frame, 0, 255, 2); ok == 0 {
			return false
		}
	}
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
	if choice == nil {
		reserved, top := 102, 54
		if c.guide != nil {
			reserved, top = 154, 62
		}
		if review != nil {
			reserved, top = 138, 62
		}
		if c.debug && router != nil {
			reserved, top = 202, 64
			c.target = router.Selected()
		}
		edit, _ := syscall.UTF16PtrFromString("EDIT")
		c.edit, _, _ = procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(edit)), 0, wsChild|wsVisible|esReadOnly|esMultiline|esAutoVScroll, uintptr(px(20)), uintptr(px(top)), uintptr(c.w-px(40)), uintptr(c.h-px(reserved)), c.panel, 0, instance, 0)
		if c.edit == 0 {
			return false
		}
		if debug || review != nil {
			darkScroll(c.edit)
		}
		procSendMessageW.Call(c.edit, wmSetFont, c.font, 0)
		if c.guide != nil {
			procSendMessageW.Call(c.edit, 0xcf, 0, 0)
			procSendMessageW.Call(c.edit, 0xc5, 500, 0)
		} else if review != nil {
			setWindowText(c.edit, "Recognizing text locally...")
		} else if opts.translation != nil {
			setWindowText(c.edit, "Translating selection...")
		} else if debug {
			setWindowText(c.edit, "Tracing the error and checking possible causes...")
		} else {
			setWindowText(c.edit, "Reading your selection\u2026")
		}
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
	if c.guide != nil {
		c.guide.marked = true
	}
	if b.Width > 0 && b.Height > 0 {
		procShowWindow.Call(c.frame, 4)
	}
	procShowWindow.Call(c.panel, swShow)
	procSetForegroundWin.Call(c.panel)
	if opts.service != nil {
		style := opts.service.Config().Character
		opts.style = &style
	}
	if opts.style != nil && !opts.style.Hidden {
		topic, mood := "general", "thinking"
		switch {
		case c.guide != nil:
			mood = "curious"
		case debug || model == "Debug mode":
			topic = "code"
		case c.book != nil:
			topic, mood = "study", "focused"
		case opts.translation != nil || strings.HasPrefix(model, "Translate to "):
			topic = "language"
		}
		c.pet = newCompanion(c, *opts.style, work, reduced, topic, mood)
		if c.pet != nil && c.guide == nil {
			c.pet.avoid = bounds
		}
		if c.pet != nil {
			defer procDestroyWindow.Call(c.pet.hwnd)
		}
	}
	type response struct {
		text string
		err  error
	}
	result := make(chan response, 1)
	if c.guide != nil {
		user32.NewProc("SetFocus").Call(c.edit)
	} else if choice == nil {
		go func() { answer, err := ask(ctx); result <- response{answer, err} }()
	}
	var wheel int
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
		if c.guide != nil && msg.message == 0x100 && msg.wParam == 13 {
			c.guide.action(c, "next")
			continue
		}
		if choice != nil && msg.message == 0x100 {
			buttons := c.buttons()
			switch msg.wParam {
			case 9, 37, 38, 39, 40:
				if c.book != nil {
					c.book.seconds = 0
				}
				if msg.wParam == 37 || msg.wParam == 38 {
					c.hover--
					if c.hover < 2 {
						c.hover = len(buttons)
					}
				} else {
					c.hover++
					if c.hover < 2 || c.hover > len(buttons) {
						c.hover = 2
					}
				}
				procInvalidateRect.Call(c.panel, 0, 0)
			case 13, 32:
				if c.hover >= 2 && c.hover <= len(buttons) {
					button := buttons[c.hover-1]
					c.click(button.x+1, button.y+1)
					if *choice != "" {
						return true
					}
				}
			}
		}
		// A multiline edit still supports line scrolling without a native gutter.
		if msg.message == 0x20a && c.edit != 0 && !c.picking {
			scrollEdit(c.edit, msg.wParam, &wheel)
			continue
		}
		if review != nil && msg.message == 0x100 && (msg.wParam == 13 || msg.wParam == 65) {
			ctrl, _, _ := user32.NewProc("GetKeyState").Call(17)
			if ctrl&0x8000 != 0 {
				if msg.wParam == 65 {
					procSendMessageW.Call(c.edit, 0xb1, 0, ^uintptr(0))
					continue
				}
				if c.acceptReview() {
					break
				}
				continue
			}
		}
		if len(c.translated) > 0 && msg.message == 0x100 && msg.wParam == 9 {
			c.toggleTranslation()
			continue
		}
		if c.debug && msg.message == 0x100 && msg.wParam == 9 {
			c.togglePrompt()
			continue
		}
		if msg.message == 0x113 && msg.hwnd == c.panel {
			if c.reading != 0 {
				status := c.narrator.Speech.Status()
				if status.ID != c.reading || !status.Active {
					if status.ID == c.reading && status.Error != "" {
						c.narrator.notify("Read aloud", status.Error)
					}
					c.reading = 0
					procInvalidateRect.Call(c.panel, 0, 0)
				}
			}
			if c.guide != nil {
				c.guide.tick(c)
			}
			if c.book != nil && c.bookTick() {
				break
			}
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
				if c.pet != nil {
					switch {
					case r.err != nil:
						c.pet.react(c.pet.topic, "concerned")
					case debug:
						c.pet.react("code", "focused")
					case opts.reaction != nil:
						c.pet.react(opts.reaction.Topic, opts.reaction.Mood)
					default:
						c.pet.react(c.pet.topic, "happy")
					}
				}
				if r.err != nil {
					r.text = r.err.Error()
				} else {
					c.answer = r.text
					if opts.translation != nil {
						c.placeTranslation(opts.translation.blocks, fw, fh)
					}
					c.action = c.copyLabel()
				}
				setWindowText(c.edit, strings.ReplaceAll(strings.ReplaceAll(r.text, "\r\n", "\n"), "\n", "\r\n"))
				if review != nil && r.err == nil {
					procSendMessageW.Call(c.edit, 0xcf, 0, 0) // EM_SETREADONLY
					procSendMessageW.Call(c.edit, 0xc5, 256000, 0)
					user32.NewProc("SetFocus").Call(c.edit)
				}
				procInvalidateRect.Call(c.panel, 0, 0)
			default:
			}
			if c.pet != nil {
				c.pet.tick(c.panel)
			}
			if !reduced && len(c.translated) == 0 && (c.guide == nil || c.guide.marked) {
				c.phase += 0.07
				procInvalidateRect.Call(c.frame, 0, 0)
			}
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		if (choice != nil && *choice != "") || (review != nil && *review != "") {
			break
		}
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
	c.stopReading()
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
		case 0x201:
			if c.guide != nil && hwnd == c.panel && int(int16(lp>>16)) < c.px(50) && c.hit(int(int16(lp)), int(int16(lp>>16))) == 0 {
				procSendMessageW.Call(hwnd, 0xa1, 2, 0)
				return 0
			}
		case 0x138, 0x133:
			setInk.Call(wp, 0xfff4ed)
			setPaper.Call(wp, explainPaper)
			return c.brush
		case 0x200:
			if hwnd == c.panel && (c.guide != nil || c.review != nil || c.choice != nil || c.debug && c.chat != nil) {
				n := c.hit(int(int16(lp)), int(int16(lp>>16)))
				if c.book != nil && c.book.seconds > 0 && n > 0 && c.buttons()[n-1].id == "books" {
					c.book.seconds = 0
					procInvalidateRect.Call(c.panel, 0, 0)
				}
				if n != c.hover {
					c.hover = n
					procInvalidateRect.Call(c.panel, 0, 0)
				}
			}
		case wmLButtonUp:
			x, y := int(int16(lp)), int(int16(lp>>16))
			if hwnd == c.panel {
				if c.guide != nil || c.review != nil || c.choice != nil || c.debug && c.chat != nil {
					c.click(x, y)
					return 0
				}
				if y < c.px(48) && x >= c.w-c.px(169) && x < c.w-c.px(88) {
					c.toggleReading()
					return 0
				}
				if y < c.px(48) && x >= c.w-c.px(88) {
					procPostMessageW.Call(hwnd, 0x100, 27, 0)
				}
				if y > c.h-c.px(45) && c.answer != "" {
					if len(c.translated) > 0 && x < c.px(236) {
						c.toggleTranslation()
					} else if c.debug && x < c.px(236) {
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
		if len(c.translated) > 0 {
			c.paintTranslation(dc)
		}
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
	if c.guide != nil || c.review != nil || c.choice != nil || c.debug && c.chat != nil {
		c.paintDebug(dc, label)
		return
	}
	label("\u2726  "+c.title, px(20), px(9), c.w-px(170), c.heading, 0xffc2bd, 0)
	if c.narrator != nil && c.answer != "" {
		label(c.voiceLabel(), c.w-px(169), px(9), c.w-px(88), c.heading, 0xefdf80, 1)
	}
	label("Close  \u00d7", c.w-px(88), px(9), c.w-px(19), c.font, 0xf6e5dd, 2)
	if len(c.translated) > 0 {
		toggle := "Show original  [Tab]"
		if c.original {
			toggle = "Show translation  [Tab]"
		}
		label(toggle, px(20), c.h-px(42), c.w-px(142), c.font, 0xffc2bd, 0)
	} else if c.debug && c.answer != "" {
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

func (t *TrayApp) startStudy() {
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		s := t.service
		err := s.CaptureStudy(t.ctx, true)
		if err == capture.ErrCaptureCancelled || err == capture.ErrEmptySelection || t.ctx.Err() != nil {
			return
		}
		st := s.StudyStatus()
		if st.NeedsInput() {
			t.mu.Lock()
			open := t.openUI
			t.mu.Unlock()
			if open != nil {
				open("study_pending")
			} else {
				s.Broadcast(ServiceEvent{Type: "study_pending"})
			}
			return
		}
		if err != nil {
			t.Notify("Notebooks", err.Error())
			s.Broadcast(ServiceEvent{Type: "study_error", Payload: err.Error()})
			return
		}
		t.Notify("Notebooks", "Study note added")
		s.Broadcast(ServiceEvent{Type: "study_saved", Payload: st.Active})
	}()
}

func (c *explainCard) acceptReview() bool {
	if c.review == nil || c.answer == "" {
		return false
	}
	length, _, _ := procSendMessageW.Call(c.edit, 14, 0, 0)
	buf := make([]uint16, length+1)
	procSendMessageW.Call(c.edit, 13, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	text := strings.ReplaceAll(syscall.UTF16ToString(buf), "\r\n", "\n")
	if strings.TrimSpace(text) == "" {
		c.sendStatus = "Enter some text before sending."
		procInvalidateRect.Call(c.panel, 0, 0)
		return false
	}
	*c.review = text
	return true
}

func (c *explainCard) voiceLabel() string {
	if c.reading != 0 {
		return "Stop"
	}
	return "Listen"
}
func (c *explainCard) stopReading() {
	if c.reading != 0 {
		c.narrator.Speech.Stop(c.reading)
		c.reading = 0
	}
}
func (c *explainCard) toggleReading() {
	if c.narrator == nil || c.answer == "" {
		return
	}
	if c.reading != 0 {
		c.stopReading()
	} else {
		c.reading = c.narrator.Speech.Start(speech.Text(c.currentText()), c.narrator.SpeechOptions(c.language))
	}
	procInvalidateRect.Call(c.panel, 0, 0)
}
