package app

import (
	"syscall"
	"time"
	"unsafe"
)

// AcquireDesktop runs before service initialization so racing launches cannot
// compete for hotkeys, load OCR twice, or start a second tray.
func AcquireDesktop(trayOnly bool) (release func(), err error) {
	return acquireDesktop("Local\\Pissel.Desktop", trayOnly, activateTray)
}

func acquireDesktop(name string, trayOnly bool, activate func()) (func(), error) {
	key, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(key)))
	if h == 0 {
		return nil, err
	}
	closeHandle := func() { syscall.CloseHandle(syscall.Handle(h)) }
	if err == syscall.ERROR_ALREADY_EXISTS {
		closeHandle()
		if !trayOnly {
			activate()
		}
		return nil, nil
	}
	return closeHandle, nil
}

func activateTray() {
	class, _ := syscall.UTF16PtrFromString("PixelToStructureTrayWindow")
	// The first process may still be initializing its local services.
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		hwnd, _, _ := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), 0)
		if hwnd == 0 {
			continue
		}
		var pid uint32
		user32.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != 0 {
			user32.NewProc("AllowSetForegroundWindow").Call(uintptr(pid))
		}
		if ok, _, _ := procPostMessageW.Call(hwnd, wmCommand, menuOpenUI, 0); ok != 0 {
			return
		}
	}
}
