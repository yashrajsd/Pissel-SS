package ui

import (
	"fmt"
	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/pkg/models"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

func (w desktopWindow) minimize() {
	if w.pid != 0 && windowPID(w.hwnd) == w.pid {
		desktopUser.NewProc("ShowWindowAsync").Call(w.hwnd, 6)
		time.Sleep(300 * time.Millisecond)
	}
}

// A no-activate native timer stays visible even while the app is minimized.
func gifIndicator(box models.BoundingBox, seconds int) (func(int) bool, func()) {
	runtime.LockOSThread()
	screen := capture.GetVirtualScreenBounds()
	x := max(screen.X, min(box.X, screen.Right()-250))
	y := box.Y - 44
	if y < screen.Y {
		y = min(screen.Bottom()-40, box.Bottom()+6)
	}
	class, _ := syscall.UTF16PtrFromString("STATIC")
	hwnd, _, _ := desktopUser.NewProc("CreateWindowExW").Call(0x08000088, uintptr(unsafe.Pointer(class)), 0, 0x80800201, uintptr(x), uintptr(y), 240, 34, 0, 0, 0, 0)
	if hwnd != 0 {
		ok, _, _ := desktopUser.NewProc("SetWindowDisplayAffinity").Call(hwnd, 0x11)
		if ok != 0 || y >= box.Bottom() || y+34 <= box.Y {
			desktopUser.NewProc("ShowWindow").Call(hwnd, 4)
		}
	}
	last := ""
	esc := desktopUser.NewProc("GetAsyncKeyState")
	peek := desktopUser.NewProc("PeekMessageW")
	dispatch := desktopUser.NewProc("DispatchMessageW")
	tick := func(cs int) bool {
		key, _, _ := esc.Call(0x1b)
		if key&0x8000 != 0 {
			return true
		}
		if hwnd == 0 {
			return false
		}
		var msg [8]uintptr
		ptr := uintptr(unsafe.Pointer(&msg[0]))
		for {
			ok, _, _ := peek.Call(ptr, hwnd, 0, 0, 1)
			if ok == 0 {
				break
			}
			dispatch.Call(ptr)
		}
		label := fmt.Sprintf("REC   %ds    |    Esc to finish", seconds-cs/100)
		if cs < 0 {
			label = fmt.Sprintf("Starting in %d    |    Esc to cancel", (-cs+99)/100)
		}
		if last != label {
			last = label
			text, _ := syscall.UTF16PtrFromString(label)
			desktopUser.NewProc("SetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(text)))
			desktopUser.NewProc("UpdateWindow").Call(hwnd)
		}
		return false
	}
	return tick, func() {
		if hwnd != 0 {
			desktopUser.NewProc("DestroyWindow").Call(hwnd)
		}
		runtime.UnlockOSThread()
	}
}
