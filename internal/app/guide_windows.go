package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/pkg/models"
)

var (
	guideForeground = user32.NewProc("GetForegroundWindow")
	guideRect       = user32.NewProc("GetWindowRect")
	guideVisible    = user32.NewProc("IsWindowVisible")
	guideMinimized  = user32.NewProc("IsIconic")
	guideOwner      = user32.NewProc("GetWindowThreadProcessId")
	guideMove       = user32.NewProc("SetWindowPos")
	guideFlush      = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmFlush")
)

type guideResult struct {
	step ai.GuideStep
	err  error
}

type guideSession struct {
	target, thread uintptr
	config         ai.ExplainConfig
	key, goal      string
	work           winRect
	area           models.BoundingBox
	steps          []ai.GuideStep
	index          int
	pending        chan guideResult
	marked         bool
}

func (t *TrayApp) startGuide() {
	target, _, _ := guideForeground.Call()
	thread, _, _ := guideOwner.Call(target, 0)
	cfg := t.service.Config()
	g := &guideSession{target: target, thread: thread, config: cfg.Explain, index: -1}
	b, ok := g.bounds()
	if !ok {
		t.Notify("Pissel Guide", "Focus the app you want help with and try again.")
		return
	}
	if !t.explainMu.TryLock() {
		t.Notify("Pissel Guide", "Close the current AI panel first.")
		return
	}
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		defer t.explainMu.Unlock()
		key, err := ai.VisionKey(g.config.Provider)
		if err != nil {
			t.Notify("Pissel Guide", err.Error())
			return
		}
		g.key = key
		g.area = b
		scale := capture.GetDPIScaleForPoint(b.X+b.Width/2, b.Y+b.Height/2)
		if !runCard(t.ctx, b, scale, g.config.Model, cfg.ReducedMotion, false, nil, nil, nil, nil, nil, cardOptions{service: t.service, guide: g}) {
			t.Notify("Pissel Guide", "Could not open Guide.")
		}
	}()
}

func (g *guideSession) bounds() (models.BoundingBox, bool) {
	var r winRect
	thread, _, _ := guideOwner.Call(g.target, 0)
	visible, _, _ := guideVisible.Call(g.target)
	minimized, _, _ := guideMinimized.Call(g.target)
	ok, _, _ := guideRect.Call(g.target, uintptr(unsafe.Pointer(&r)))
	if ok == 0 || thread == 0 || thread != g.thread || visible == 0 || minimized != 0 {
		return models.BoundingBox{}, false
	}
	v := capture.GetVirtualScreenBounds()
	x, y := max(v.X, int(r.Left)), max(v.Y, int(r.Top))
	b := models.BoundingBox{X: x, Y: y, Width: min(v.Right(), int(r.Right)) - x, Height: min(v.Bottom(), int(r.Bottom)) - y}
	return b, b.Width >= 64 && b.Height >= 64
}

func (g *guideSession) caption() string {
	if g.index < 0 {
		return "Send & start"
	}
	if g.index < len(g.steps)-1 {
		return "Forward"
	}
	if g.steps[g.index].Done {
		return "Finish"
	}
	return "Send next view"
}

func (g *guideSession) clearMark(c *explainCard) {
	procShowWindow.Call(c.frame, 0)
	g.marked = false
	if c.pet != nil {
		c.pet.avoid = winRect{}
	}
	if g.index >= 0 {
		c.title = fmt.Sprintf("Pissel Guide   /   Step %02d", g.index+1)
		procInvalidateRect.Call(c.panel, 0, 0)
	}
}

func (g *guideSession) display(c *explainCard, title, text string, editable bool) {
	c.title = "Pissel Guide   /   " + title
	setWindowText(c.panel, c.title)
	setWindowText(c.edit, text)
	var ro uintptr = 1
	if editable {
		ro = 0
	}
	procSendMessageW.Call(c.edit, 0xcf, ro, 0)
	c.hover = 0
	procInvalidateRect.Call(c.panel, 0, 0)
}

func (g *guideSession) showStep(c *explainCard) {
	step := g.steps[g.index]
	mood := step.Mood
	if step.Done {
		mood = "happy"
	}
	c.pet.react(step.Topic, mood)
	title := fmt.Sprintf("Step %02d", g.index+1)
	if step.Done {
		title = "Goal reached"
	}
	g.display(c, title, step.Instruction, false)
}

func (g *guideSession) action(c *explainCard, id string) {
	if g.pending != nil {
		return
	}
	g.clearMark(c)
	switch {
	case id == "reset":
		g.index = -1
		g.steps = nil
		g.goal = ""
		c.pet.react("general", "curious")
		g.display(c, "What do you want to do?", "", true)
		user32.NewProc("SetFocus").Call(c.edit)
		return
	case id == "back" && g.index > 0:
		g.index--
		g.showStep(c)
		return
	case g.index < len(g.steps)-1:
		g.index++
		g.showStep(c)
		return
	case g.index >= 0 && g.steps[g.index].Done:
		procPostMessageW.Call(c.panel, wmClose, 0, 0)
		return
	}
	if g.index < 0 {
		var buf [501]uint16
		procSendMessageW.Call(c.edit, 13, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
		g.goal = strings.TrimSpace(syscall.UTF16ToString(buf[:]))
		if g.goal == "" {
			g.display(c, "Enter a goal first", "", true)
			return
		}
	}
	g.request(c)
}

// Only an explicit send action reaches this path. Capture on the owning UI
// thread while our panel is hidden, then encode and send off-thread.
func (g *guideSession) request(c *explainCard) {
	s := c.narrator
	if !s.captureMu.TryLock() {
		g.fail(c, "Finish the other capture first.")
		return
	}
	defer s.captureMu.Unlock()
	area, ok := g.bounds()
	if !ok {
		g.fail(c, "Restore the original window.")
		return
	}
	if s.Config().Explain != g.config {
		g.fail(c, "AI settings changed. Reopen Guide.")
		return
	}
	procSetForegroundWin.Call(g.target)
	if c.pet != nil {
		procShowWindow.Call(c.pet.hwnd, 0)
		defer procShowWindow.Call(c.pet.hwnd, 4)
	}
	procShowWindow.Call(c.panel, 0)
	defer procShowWindow.Call(c.panel, 4)
	guideFlush.Call()
	valid := func() bool {
		fg, _, _ := guideForeground.Call()
		b, visible := g.bounds()
		return visible && fg == g.target && b == area && s.Config().Explain == g.config
	}
	if !valid() {
		g.fail(c, "Focus the original app and retry.")
		return
	}
	res, err := s.capturer.CaptureRegion(c.ctx, area)
	if err != nil || !valid() {
		g.fail(c, "Window changed. Please retry.")
		return
	}
	g.area = area
	out := make(chan guideResult, 1)
	g.pending = out
	if c.pet != nil {
		c.pet.react(c.pet.topic, "thinking")
	}
	history := []string{}
	for _, step := range g.steps[max(0, len(g.steps)-4):] {
		history = append(history, step.Instruction)
	}
	g.display(c, "Finding your next step…", "Checking the current view. You stay in control of every click.", false)
	go func() {
		ctx, cancel := context.WithTimeout(c.ctx, 45*time.Second)
		defer cancel()
		step, err := g.config.Guide(ctx, res.Image, g.key, g.goal, history)
		out <- guideResult{step, err}
	}()
}

func (g *guideSession) fail(c *explainCard, message string) {
	c.pet.react("general", "concerned")
	if g.index < 0 {
		g.display(c, "Try again", g.goal, true)
		c.title = message
		setWindowText(c.panel, c.title)
	} else {
		g.display(c, "Try again", message, false)
	}
}

func guideBox(area models.BoundingBox, box []int, pad int) models.BoundingBox {
	x := area.X + box[0]*area.Width/1000 - pad
	y := area.Y + box[1]*area.Height/1000 - pad
	return models.BoundingBox{X: x, Y: y, Width: area.X + (box[2]*area.Width+999)/1000 + pad - x, Height: area.Y + (box[3]*area.Height+999)/1000 + pad - y}
}

func (g *guideSession) tick(c *explainCard) {
	if g.pending == nil && !g.marked {
		return
	}
	select {
	case r := <-g.pending:
		g.pending = nil
		if r.err != nil {
			msg := r.err.Error()
			if len([]rune(msg)) > 120 {
				msg = "Check the vision model and retry."
			}
			if errors.Is(r.err, context.DeadlineExceeded) {
				msg = "Request timed out. Retry."
			}
			g.fail(c, msg)
			return
		}
		g.steps = append(g.steps, r.step)
		g.index++
		g.showStep(c)
		if len(r.step.Box) != 4 {
			return
		}
		b := guideBox(g.area, r.step.Box, c.px(6))
		guideMove.Call(c.frame, ^uintptr(0), uintptr(b.X), uintptr(b.Y), uintptr(b.Width), uintptr(b.Height), 0x10)
		if !shapeExplain(c.frame, b.Width, b.Height, c.px(14), c.px(3)) {
			return
		}
		x, y := cardPosition(b, g.work, c.w, c.h, c.px(12))
		guideMove.Call(c.panel, ^uintptr(0), uintptr(x), uintptr(y), 0, 0, 0x11)
		arrow := "↑"
		switch {
		case x >= b.Right():
			arrow = "←"
		case y+c.h <= b.Y:
			arrow = "↓"
		case x+c.w <= b.X:
			arrow = "→"
		}
		c.title += "    " + arrow
		g.marked = true
		if c.pet != nil {
			c.pet.avoid = winRect{int32(b.X), int32(b.Y), int32(b.Right()), int32(b.Bottom())}
		}
		procShowWindow.Call(c.frame, 4)
	default:
	}
	if g.marked {
		fg, _, _ := guideForeground.Call()
		b, ok := g.bounds()
		if !ok || b != g.area || (fg != g.target && fg != c.panel) {
			g.clearMark(c)
			return
		}
	}
}
