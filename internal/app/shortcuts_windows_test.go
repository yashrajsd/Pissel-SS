package app

import (
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestLiveShortcutSwap(t *testing.T) {
	if os.Getenv("PIXEL_TEST_SHORTCUTS") != "1" {
		t.Skip("requires Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := syscall.UTF16PtrFromString("STATIC")
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer procDestroyWindow.Call(hwnd)
	tray := &TrayApp{}
	defer func() {
		for id := range tray.bindings {
			procUnregisterHotKey.Call(hwnd, id)
		}
	}()
	cfg := DefaultConfig()
	cfg.GuideHotkey = "Ctrl+Alt+Shift+F16"
	cfg.TranslateHotkey = "Ctrl+Alt+Shift+F23"
	cfg.Explain.Enabled = true
	cfg.Hotkey, cfg.ExplainHotkey, cfg.DebugHotkey, cfg.StudyHotkey = "Ctrl+Alt+Shift+F17", "Ctrl+Alt+Shift+F18", "Ctrl+Alt+Shift+F19", "Ctrl+Alt+Shift+F20"
	if err := tray.refreshShortcuts(hwnd, cfg, false); err != nil {
		t.Fatal(err)
	}
	_, first, _ := cfg.shortcuts()[0].parse()
	cfg.Hotkey, cfg.DebugHotkey = cfg.DebugHotkey, cfg.Hotkey
	if err := tray.refreshShortcuts(hwnd, cfg, false); err != nil || tray.bindings[first] != menuDebug {
		t.Fatal(err, tray.bindings)
	}
	next := cfg
	next.Hotkey = "Ctrl+Alt+Shift+F21"
	next.StudyHotkey = "Ctrl+Alt+Shift+F22"
	h, _, _ := next.shortcuts()[3].parse()
	if ok, _, err := procRegisterHotKey.Call(hwnd, 99, uintptr(h.Modifiers), uintptr(h.VK)); ok == 0 {
		t.Fatal(err)
	}
	defer procUnregisterHotKey.Call(hwnd, 99)
	if tray.refreshShortcuts(hwnd, next, false) == nil || len(tray.bindings) != len(cfg.shortcuts()) || tray.bindings[first] != menuDebug {
		t.Fatal("failed to preserve working bindings")
	}
	cfg.Hotkey = next.Hotkey
	cfg.Explain.Enabled = false
	if err := tray.refreshShortcuts(hwnd, cfg, false); err != nil || len(tray.bindings) != len(cfg.shortcuts()) {
		t.Fatal(err, tray.bindings)
	}
}

func TestChangedShortcutDispatch(t *testing.T) {
	if os.Getenv("PIXEL_TEST_SHORTCUTS") != "1" {
		t.Skip("requires Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ensureTrayClass(); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.GuideHotkey = "Ctrl+Alt+Shift+F16"
	cfg.TranslateHotkey = "Ctrl+Alt+Shift+F23"
	cfg.Explain.Enabled = false
	cfg.Hotkey, cfg.ExplainHotkey, cfg.DebugHotkey, cfg.StudyHotkey = "Ctrl+Alt+Shift+F17", "Ctrl+Alt+Shift+F18", "Ctrl+Alt+Shift+F19", "Ctrl+Alt+Shift+F20"
	svc := &Service{cfg: cfg, subs: make(map[chan ServiceEvent]struct{})}
	events, unsubscribe := svc.Subscribe()
	defer unsubscribe()
	tray := NewTrayApp(svc)
	class, _ := syscall.UTF16PtrFromString("PixelToStructureTrayWindow")
	inst, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer procDestroyWindow.Call(hwnd)
	tray.hwnd = hwnd
	trayMu.Lock()
	prev := activeTray
	activeTray = tray
	trayMu.Unlock()
	defer func() {
		trayMu.Lock()
		activeTray = prev
		trayMu.Unlock()
		for id := range tray.bindings {
			procUnregisterHotKey.Call(hwnd, id)
		}
	}()
	if err := tray.applyShortcuts(cfg); err != nil {
		t.Fatal(err)
	}
	_, old, _ := cfg.shortcuts()[2].parse()
	cfg.DebugHotkey = "Ctrl+Alt+Shift+F21"
	if err := tray.applyShortcuts(cfg); err != nil {
		t.Fatal(err)
	}
	_, translatorID, _ := cfg.shortcuts()[4].parse()
	if tray.bindings[translatorID] != menuTranslate {
		t.Fatal("translator not registered")
	}
	cfg.TranslateHotkey = "Ctrl+Alt+Shift+F24"
	if err := tray.applyShortcuts(cfg); err != nil {
		t.Fatal(err)
	}
	_, changedID, _ := cfg.shortcuts()[4].parse()
	if tray.bindings[changedID] != menuTranslate || tray.bindings[translatorID] != 0 {
		t.Fatal("translator shortcut did not move")
	}
	_, newID, _ := cfg.shortcuts()[2].parse()
	procSendMessageW.Call(hwnd, wmHotkey, old, 0)
	if len(events) != 0 {
		t.Fatal("previous shortcut still dispatched")
	}
	procSendMessageW.Call(hwnd, wmHotkey, newID, 0)
	select {
	case event := <-events:
		if event.Type != "setup_ai" {
			t.Fatal(event)
		}
	default:
		t.Fatal("new shortcut did not dispatch")
	}
}
