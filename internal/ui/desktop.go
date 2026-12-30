package ui

import (
	"sync"
	"time"

	"github.com/yashrajsd/pissel/internal/app"
)

// Track the native window independently of SSE. Minimized windows can
// temporarily lose the event stream and Edge can hand off its launcher PID.
type desktop struct {
	mu             sync.Mutex
	window         desktopWindow
	launchingUntil time.Time
	clients        int
	pending        string
}

func (s *Server) ShowDesktop(route string) error {
	url := s.URL()
	return s.desktop.show(route, func() bool {
		if s.desktop.window.focus() {
			return true
		}
		// A slow startup can outlast the launch guard before SSE connects.
		s.desktop.window.attach(s.windowTitle)
		return s.desktop.window.focus()
	}, func() error { return OpenDesktopWindow(url) }, func(kind string) bool {
		return s.svc.Broadcast(app.ServiceEvent{Type: kind})
	})
}

func (d *desktop) show(route string, focus func() bool, launch func() error, notify func(string) bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if route != "" {
		d.pending = route
	}
	if focus() || d.clients > 0 {
		if d.pending != "" && notify(d.pending) {
			d.pending = ""
		} else if d.pending == "" {
			notify("desktop_focus")
		}
		return nil
	}
	if time.Now().Before(d.launchingUntil) {
		return nil
	}
	if err := launch(); err != nil {
		d.pending = ""
		return err
	}
	d.launchingUntil = time.Now().Add(20 * time.Second)
	return nil
}

func (d *desktop) connected(title string) (string, func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.clients++
	d.launchingUntil = time.Time{}
	d.window.attach(title)
	pending := d.pending
	d.pending = ""
	return pending, func() { d.mu.Lock(); d.clients--; d.mu.Unlock() }
}
