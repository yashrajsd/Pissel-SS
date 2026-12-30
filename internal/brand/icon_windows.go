// Package brand provides the executable's icons for native windows.
package brand

import (
	"os"
	"sync"
	"syscall"
	"unsafe"
)

// Icons are shared by the window classes and notification area for the process lifetime.
var Icons = sync.OnceValues(func() (large, small uintptr) {
	path, err := os.Executable()
	if err != nil {
		return
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	syscall.NewLazyDLL("shell32.dll").NewProc("ExtractIconExW").Call(
		uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&large)), uintptr(unsafe.Pointer(&small)), 1)
	return
})
