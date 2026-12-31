package app

import (
	"math"
	"syscall"
	"time"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/jelly"
)

var (
	petDC     = gdi32.NewProc("CreateCompatibleDC")
	petFreeDC = gdi32.NewProc("DeleteDC")
	petBitmap = gdi32.NewProc("CreateDIBSection")
	petUpdate = user32.NewProc("UpdateLayeredWindow")
)

type companion struct {
	avoid                  winRect
	hwnd                   uintptr
	style                  jelly.Style
	work                   winRect
	size                   int
	topic, mood            string
	reduced, closed, dirty bool
	frames                 [2][]byte
	start, changed         time.Time
	last                   winPoint
}

// A transparent, non-activating owned window follows the panel. It never
// takes keyboard focus or intercepts a click meant for the application.
func newCompanion(c *explainCard, style jelly.Style, work winRect, reduced bool, topic, mood string) *companion {
	class, _ := syscall.UTF16PtrFromString("STATIC")
	hwnd, _, _ := procCreateWindowExW.Call(0x080800a8, uintptr(unsafe.Pointer(class)), 0, 0x80000000, 0, 0, 1, 1, c.panel, 0, 0, 0)
	if hwnd == 0 {
		return nil
	}
	p := &companion{hwnd: hwnd, style: style, work: work, size: min(240, c.px(96)), reduced: reduced, start: time.Now()}
	p.react(topic, mood)
	p.tick(c.panel)
	procShowWindow.Call(hwnd, 4)
	return p
}

func (p *companion) react(topic, mood string) {
	if p == nil || p.topic == topic && p.mood == mood {
		return
	}
	p.topic, p.mood = topic, mood
	p.changed = time.Now()
	p.frames = [2][]byte{}
	p.dirty = true
}

func (p *companion) tick(panel uintptr) {
	var r winRect
	if ok, _, _ := guideRect.Call(panel, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	n := int32(p.size)
	x, y := r.Left+n/10, r.Top-n*9/10
	if y < p.work.Top {
		y = r.Bottom - n/10
		if y+n > p.work.Bottom {
			y = r.Top
			x = r.Left - n
			if x < p.work.Left {
				x = r.Right
			}
		}
	}
	x = min(max(p.work.Left, x), p.work.Right-n)
	y = min(max(p.work.Top, y), p.work.Bottom-n)
	// Keep the companion out of the highlighted control, even when Guide
	// positions the panel directly below it.
	if a := p.avoid; a.Right > a.Left {
		for _, candidate := range []winPoint{{x, y}, {r.Right - n, y}, {r.Left, r.Bottom}, {r.Right - n, r.Bottom}, {r.Right, r.Top}, {r.Left - n, r.Top}} {
			cx, cy := candidate.X, candidate.Y
			if cx < p.work.Left || cx+n > p.work.Right || cy < p.work.Top || cy+n > p.work.Bottom {
				continue
			}
			if cx+n <= a.Left || cx >= a.Right || cy+n+n/20 <= a.Top || cy-n/20 >= a.Bottom {
				x, y = cx, cy
				break
			}
		}
	}
	offset, closed := p.motion(time.Since(p.start).Seconds(), time.Since(p.changed).Seconds())
	nx, ny := min(max(p.work.Left, x+offset.X), p.work.Right-n), min(max(p.work.Top, y+offset.Y), p.work.Bottom-n)
	if a := p.avoid; a.Right <= a.Left || nx+n <= a.Left || nx >= a.Right || ny+n <= a.Top || ny >= a.Bottom {
		x, y = nx, ny
	}
	pt := winPoint{x, y}
	if p.dirty || p.closed != closed {
		if !p.draw(pt, closed) {
			return
		}
		p.dirty = false
		p.closed = closed
	} else if p.last != pt {
		guideMove.Call(p.hwnd, 0, uintptr(x), uintptr(y), 0, 0, 0x15)
	}
	p.last = pt
}

// Generate just two frames per expression. Bobbing moves the window only.
func (p *companion) draw(pt winPoint, closed bool) bool {
	i := 0
	if closed {
		i = 1
	}
	if p.frames[i] == nil {
		pixels := jelly.Render(p.style, p.topic, p.mood, closed, p.size).Pix
		for k := 0; k < len(pixels); k += 4 {
			pixels[k], pixels[k+2] = pixels[k+2], pixels[k]
		}
		p.frames[i] = pixels
	}
	dc, _, _ := petDC.Call(0)
	if dc == 0 {
		return false
	}
	defer petFreeDC.Call(dc)
	n := int32(p.size)
	info := bitmapInfoHeader{biSize: 40, biWidth: n, biHeight: -n, biPlanes: 1, biBitCount: 32}
	var bits *byte
	bmp, _, _ := petBitmap.Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		return false
	}
	defer procDeleteObject.Call(bmp)
	if bits == nil {
		return false
	}
	copy(unsafe.Slice(bits, len(p.frames[i])), p.frames[i])
	old, _, _ := procSelectObject.Call(dc, bmp)
	defer procSelectObject.Call(dc, old)
	size, origin := winPoint{n, n}, winPoint{}
	blend := [4]byte{0, 0, 255, 1}
	ok, _, _ := petUpdate.Call(p.hwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&size)), dc, uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	return ok != 0
}

// Only move the cached sprite. A mood change triggers one short reaction
// before returning to the slower idle loop.
func (p *companion) motion(t, elapsed float64) (winPoint, bool) {
	if p.reduced {
		return winPoint{}, false
	}
	phase := math.Mod(t, 5.8)
	blink := phase > 2.96 && phase < 3.1 || phase > 5.05 && phase < 5.18
	dx, dy := .017*math.Sin(t*1.7), -.033*math.Sin(t*2.6)
	if p.mood == "thinking" {
		dx = .048 * math.Sin(t*2.3)
		dy = -.04 * math.Sin(t*4.6)
	}
	if elapsed < 1 {
		u := math.Max(0, elapsed)
		switch p.mood {
		case "happy":
			dy -= .17 * math.Abs(math.Sin(2*math.Pi*u)) * (1 - u)
		case "concerned":
			dx += .085 * math.Sin(6*math.Pi*u) * (1 - u) * (1 - u)
		case "focused":
			dy += .075 * math.Sin(4*math.Pi*u) * (1 - u)
		case "curious":
			dx -= .085 * math.Sin(math.Pi*u)
			dy -= .075 * math.Sin(math.Pi*u)
		}
	}
	return winPoint{int32(math.Round(dx * float64(p.size))), int32(math.Round(dy * float64(p.size)))}, blink
}
