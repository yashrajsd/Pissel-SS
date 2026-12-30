package ui

import (
	"strings"
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/brand"
)

var desktopUser = syscall.NewLazyDLL("user32.dll")

type desktopWindow struct {
	hwnd uintptr
	pid  uint32
}

func windowPID(hwnd uintptr) uint32 {
	var pid uint32
	desktopUser.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// The server gives the initial document a unique, non-secret title until
// the first event stream connects. Never match another window by brand alone.
func (w *desktopWindow) attach(title string) {
	if title == "" {
		return
	}
	class, _ := syscall.UTF16PtrFromString("Chrome_WidgetWin_1")
	var hwnd uintptr
	for {
		hwnd, _, _ = desktopUser.NewProc("FindWindowExW").Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0)
		if hwnd == 0 {
			return
		}
		var text [256]uint16
		desktopUser.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
		if strings.Contains(syscall.UTF16ToString(text[:]), title) {
			next := desktopWindow{hwnd, windowPID(hwnd)}
			if *w != next {
				*w = next
				w.maximize()
			}
			// WM_SETICON for the Edge app window, with a bounded wait.
			large, small := brand.Icons()
			for kind, icon := range []uintptr{small, large} {
				if icon != 0 {
					desktopUser.NewProc("SendMessageTimeoutW").Call(hwnd, 0x80, uintptr(kind), icon, 2, 200, 0)
				}
			}
			return
		}
	}
}

func (w desktopWindow) focus() bool {
	if w.pid == 0 || windowPID(w.hwnd) != w.pid {
		return false
	}
	w.maximize()
	desktopUser.NewProc("SetForegroundWindow").Call(w.hwnd)
	return true
}

// SW_MAXIMIZE restores hidden and minimized windows as well as normal ones.
func (w desktopWindow) maximize() {
	desktopUser.NewProc("ShowWindowAsync").Call(w.hwnd, 3)
}
