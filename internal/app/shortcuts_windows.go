package app

import (
	"fmt"
	"unsafe"
)

type shortcutRequest struct {
	config Config
	done   chan error
}

// Windows requires hotkey registrations to run on the window's owning thread.
// The settings writer serializes requests. Window messages carry no pointers.
func (t *TrayApp) applyShortcuts(cfg Config) error {
	t.mu.Lock()
	hwnd := t.hwnd
	t.mu.Unlock()
	if hwnd == 0 {
		return nil
	}
	req := shortcutRequest{cfg, make(chan error, 1)}
	t.shortcutRequests <- req
	procSendMessageW.Call(hwnd, wmShortcuts, 0, 0)
	select {
	case err := <-req.done:
		return err
	default:
		select {
		case <-t.shortcutRequests:
		default:
		}
		return fmt.Errorf("shortcut listener unavailable")
	}
}

func (t *TrayApp) refreshShortcuts(hwnd uintptr, cfg Config, startup bool) error {
	commands := [...]int{menuCapture, menuExplain, menuDebug, menuStudy, menuTranslate, menuGuide}
	next := make(map[uintptr]int)
	// Reserve new combinations first. Swapping existing ones only changes the
	// dispatch map, so a failed update cannot strand a partially changed layout.
	for i, k := range cfg.shortcuts() {
		h, id, err := k.parse()
		if _, dup := next[id]; dup {
			err = fmt.Errorf("%s is used twice", k.combo)
		}
		if err == nil {
			if _, held := t.bindings[id]; !held {
				ok, _, _ := procRegisterHotKey.Call(hwnd, id, uintptr(h.Modifiers), uintptr(h.VK))
				if ok == 0 {
					err = fmt.Errorf("%s is unavailable for %s. Choose a different shortcut.", k.combo, k.name)
				}
			}
		}
		if err != nil {
			if startup {
				if t.bindings == nil {
					t.Notify("Shortcut unavailable", err.Error())
				}
				continue
			}
			for added := range next {
				if _, held := t.bindings[added]; !held {
					procUnregisterHotKey.Call(hwnd, added)
				}
			}
			return err
		}
		next[id] = commands[i]
	}
	for old := range t.bindings {
		if _, keep := next[old]; !keep {
			procUnregisterHotKey.Call(hwnd, old)
		}
	}
	t.bindings = next
	if len(next) < len(commands) {
		user32.NewProc("SetTimer").Call(hwnd, 77, 3000, 0)
	} else {
		user32.NewProc("KillTimer").Call(hwnd, 77)
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifTip
	copyUTF16(nid.szTip[:], "Pissel — Press "+cfg.Hotkey)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	if startup && len(next) == len(commands) {
		for _, command := range next {
			if command == menuCapture {
				t.Notify("Pissel", "Running in background. Press "+cfg.Hotkey+" to capture a region.")
			}
		}
	}
	return nil
}
