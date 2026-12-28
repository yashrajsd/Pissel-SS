//go:build windows

package clipboard

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/document"
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procGetClipboardData = user32.NewProc("GetClipboardData")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

// WindowsClipboard implements document.ClipboardService via Win32 Unicode clipboard APIs.
type WindowsClipboard struct{}

func NewWindowsClipboard() *WindowsClipboard { return &WindowsClipboard{} }

var _ document.ClipboardService = (*WindowsClipboard)(nil)

// CopyText places UTF-16 text on the Windows clipboard with brief lock contention retries.
func (c *WindowsClipboard) CopyText(text string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var opened bool
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		r, _, err := procOpenClipboard.Call(0)
		if r != 0 {
			opened = true
			break
		}
		lastErr = err
		time.Sleep(15 * time.Millisecond)
	}
	if !opened {
		return fmt.Errorf("OpenClipboard failed: %w", lastErr)
	}
	defer procCloseClipboard.Call()

	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard failed: %w", err)
	}

	u16 := utf16.Encode([]rune(text))
	u16 = append(u16, 0) // null terminator
	sizeBytes := uintptr(len(u16) * 2)

	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, sizeBytes)
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc failed: %w", err)
	}

	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("GlobalLock failed: %w", err)
	}

	dst := *(*[]uint16)(unsafe.Pointer(&struct {
		data uintptr
		len  int
		cap  int
	}{ptr, len(u16), len(u16)}))
	copy(dst, u16)
	procGlobalUnlock.Call(hMem)

	// After SetClipboardData succeeds, ownership of hMem transfers to the system.
	if r, _, err := procSetClipboardData.Call(cfUnicodeText, hMem); r == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData failed: %w", err)
	}
	return nil
}
