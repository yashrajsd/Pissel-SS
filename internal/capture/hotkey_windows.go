//go:build windows

package capture

import (
	"context"
	"fmt"
	"runtime"
	"unsafe"
)

var (
	procRegisterHotKey   = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey = user32.NewProc("UnregisterHotKey")
	procPeekMessageW     = user32.NewProc("PeekMessageW")
	procPostThreadMsgW   = user32.NewProc("PostThreadMessageW")
	procGetCurrentThread = kernel32.NewProc("GetCurrentThreadId")
)

const (
	wmHotkey = 0x0312
	wmQuit   = 0x0012
	pmRemove = 0x0001
	hotkeyID = 1
)

// HotkeyListener registers a global Windows hotkey on a dedicated OS thread
// and invokes onTrigger whenever the user presses it.
type HotkeyListener struct {
	hotkey    Hotkey
	onTrigger func()
}

// NewHotkeyListener constructs a listener for the given hotkey specification.
func NewHotkeyListener(spec string, onTrigger func()) (*HotkeyListener, error) {
	hk, err := ParseHotkey(spec)
	if err != nil {
		return nil, err
	}
	return &HotkeyListener{
		hotkey:    hk,
		onTrigger: onTrigger,
	}, nil
}

// Run blocks until ctx is cancelled, cleanly unregistering the global hotkey before returning.
func (l *HotkeyListener) Run(ctx context.Context) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Ensure a message queue exists for this thread before registering.
	var peekMsg msgStruct
	procPeekMessageW.Call(uintptr(unsafe.Pointer(&peekMsg)), 0, 0, 0, 0)

	tid, _, _ := procGetCurrentThread.Call()
	ok, _, err := procRegisterHotKey.Call(0, hotkeyID, uintptr(l.hotkey.Modifiers), uintptr(l.hotkey.VK))
	if ok == 0 {
		return fmt.Errorf("RegisterHotKey(%q) failed: %w", l.hotkey.Raw, err)
	}
	defer procUnregisterHotKey.Call(0, hotkeyID)

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			procPostThreadMsgW.Call(tid, wmQuit, 0, 0)
		case <-stop:
		}
	}()

	var msg msgStruct
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			return nil
		}
		if msg.message == wmHotkey && msg.wParam == hotkeyID {
			if l.onTrigger != nil {
				l.onTrigger()
			}
		}
	}
}
