package handoff

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

var (
	desktop         = syscall.NewLazyDLL("user32.dll")
	enumWindows     = desktop.NewProc("EnumWindows")
	windowTitle     = desktop.NewProc("GetWindowTextW")
	windowVisible   = desktop.NewProc("IsWindowVisible")
	windowOwner     = desktop.NewProc("GetWindow")
	windowProcess   = desktop.NewProc("GetWindowThreadProcessId")
	windowStyle     = desktop.NewProc("GetWindowLongW")
	windowAttribute = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
	enumCallback    = syscall.NewCallback(collectDestination)
	enumMu          sync.Mutex
	enumerated      []Destination
)

// EnumWindows invokes this callback synchronously while enumMu is held.
// Return only user-facing windows, excluding hidden windows and tool palettes.
func collectDestination(hwnd, shell uintptr) uintptr {
	if hwnd == shell {
		return 1
	}
	if ok, _, _ := windowVisible.Call(hwnd); ok == 0 {
		return 1
	}
	if owner, _, _ := windowOwner.Call(hwnd, 4); owner != 0 {
		return 1
	}
	if style, _, _ := windowStyle.Call(hwnd, ^uintptr(19)); style&0x80 != 0 {
		return 1
	}
	var cloaked uint32
	windowAttribute.Call(hwnd, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
	if cloaked != 0 {
		return 1
	}
	var buf [512]uint16
	if n, _, _ := windowTitle.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); n == 0 {
		return 1
	}
	var pid uint32
	windowProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	enumerated = append(enumerated, Destination{Assistant: assistantFor(processName(pid)), pid: pid, ID: fmt.Sprintf("%x-%x", pid, hwnd), Title: syscall.UTF16ToString(buf[:]), handle: hwnd})
	return 1
}

func List() []Destination {
	enumMu.Lock()
	defer enumMu.Unlock()
	shell, _, _ := desktop.NewProc("GetShellWindow").Call()
	enumerated = []Destination{}
	enumWindows.Call(enumCallback, shell)
	result := enumerated
	enumerated = nil
	return result
}

func Activate(id string) bool {
	// Resolve against the current desktop. Never execute user-supplied paths.
	for _, d := range List() {
		if d.ID != id {
			continue
		}
		if minimized, _, _ := desktop.NewProc("IsIconic").Call(d.handle); minimized != 0 {
			desktop.NewProc("ShowWindowAsync").Call(d.handle, 9)
		}
		ok, _, _ := desktop.NewProc("SetForegroundWindow").Call(d.handle)
		return ok != 0
	}
	return false
}
