package ui

import (
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestWindowPicker(t *testing.T) {
	if os.Getenv("PIXEL_TEST_PICKER") != "1" {
		t.Skip("interactive desktop required")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := syscall.UTF16PtrFromString("STATIC")
	title, _ := syscall.UTF16PtrFromString("Pixel synthetic picker test")
	// Show an off-screen, non-activating test surface. Never foreground a user's window.
	hwnd, _, err := desktop.NewProc("CreateWindowExW").Call(0x08000000, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), 0x90000000, 60000, 60000, 20, 20, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	id := func() string {
		for _, target := range destinations() {
			if target.handle == hwnd && target.Title == "Pixel synthetic picker test" {
				return target.ID
			}
		}
		return ""
	}()
	desktop.NewProc("DestroyWindow").Call(hwnd)
	if id == "" {
		t.Fatal("missing test window")
	}
	if activateDestination(id) {
		t.Fatal("activated a closed window")
	}
}
