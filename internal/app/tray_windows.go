//go:build windows

package app

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/internal/mcp"
)

var (
	user32                 = syscall.NewLazyDLL("user32.dll")
	shell32                = syscall.NewLazyDLL("shell32.dll")
	gdi32                  = syscall.NewLazyDLL("gdi32.dll")
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	comdlg32               = syscall.NewLazyDLL("comdlg32.dll")
	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW   = user32.NewProc("RegisterClassExW")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procDestroyWindow      = user32.NewProc("DestroyWindow")
	procDefWindowProcW     = user32.NewProc("DefWindowProcW")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procPostQuitMessage    = user32.NewProc("PostQuitMessage")
	procPostMessageW       = user32.NewProc("PostMessageW")
	procShellNotifyIconW   = shell32.NewProc("Shell_NotifyIconW")
	procCreatePopupMenu    = user32.NewProc("CreatePopupMenu")
	procDestroyMenu        = user32.NewProc("DestroyMenu")
	procAppendMenuW        = user32.NewProc("AppendMenuW")
	procTrackPopupMenu     = user32.NewProc("TrackPopupMenu")
	procGetCursorPos       = user32.NewProc("GetCursorPos")
	procSetForegroundWin   = user32.NewProc("SetForegroundWindow")
	procRegisterHotKey     = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	procCreateIconIndirect = user32.NewProc("CreateIconIndirect")
	procDestroyIcon        = user32.NewProc("DestroyIcon")
	procCreateBitmap       = gdi32.NewProc("CreateBitmap")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
)

const (
	wmDestroy    = 0x0002
	wmClose      = 0x0010
	wmCommand    = 0x0111
	wmHotkey     = 0x0312
	wmTrayIcon   = 0x8000 + 42
	wmLButtonUp  = 0x0202
	wmLButtonDbl = 0x0203
	wmRButtonUp  = 0x0205
	wmNull       = 0x0000

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010
	niifInfo   = 0x00000001

	mfString    = 0x00000000
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800
	tpmRightBtn = 0x0002
	tpmRetCmd   = 0x0100

	trayHotkeyID    = 101
	explainHotkeyID = 102
	debugHotkeyID   = 103
	menuDebug       = 1012
	wmExplainConfig = 0x8000 + 43
	menuExplain     = 1011

	menuOpenUI       = 1000
	menuCapture      = 1001
	menuShowResult   = 1002
	menuFmtMarkdown  = 1003
	menuFmtJSON      = 1004
	menuToggleDev    = 1005
	menuToggleAI     = 1006
	menuCopyMarkdown = 1007
	menuCopyJSON     = 1008
	menuExit         = 1009
	menuToggleMCP    = 1010
)

type winPoint struct {
	X int32
	Y int32
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

// TrayApp runs the native Windows system tray icon, global shortcut listener,
// balloon notifications, and dispatches capture/export actions off the UI thread.
type TrayApp struct {
	service           *Service
	explainMu         sync.Mutex
	explainRegistered bool
	debugRegistered   bool
	mu                sync.Mutex
	hwnd              uintptr
	hIcon             uintptr
	openUI            func()
	ctx               context.Context
	cancel            context.CancelFunc
	wg                sync.WaitGroup
}

// SetOpenUIFunc registers a callback that opens the main light-themed desktop window.
func (t *TrayApp) SetOpenUIFunc(fn func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.openUI = fn
}

var (
	trayMu        sync.Mutex
	activeTray    *TrayApp
	trayClassOnce sync.Once
	trayClassErr  error
	trayWndProcCB uintptr
)

// NewTrayApp constructs a Windows system tray host backed by service.
func NewTrayApp(service *Service) *TrayApp {
	t := &TrayApp{service: service}
	service.SetNotifier(t)
	return t
}

func ensureTrayClass() error {
	trayClassOnce.Do(func() {
		hInst, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("PixelToStructureTrayWindow")
		trayWndProcCB = syscall.NewCallback(trayWndProc)
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   trayWndProcCB,
			hInstance:     hInst,
			lpszClassName: className,
		}
		atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 {
			trayClassErr = fmt.Errorf("RegisterClassExW tray failed: %w", err)
		}
	})
	return trayClassErr
}

// Run starts the system tray icon and blocks until ctx is cancelled or the user clicks Exit.
func (t *TrayApp) Run(ctx context.Context) error {
	capture.EnablePerMonitorDPI()
	if err := ensureTrayClass(); err != nil {
		return err
	}

	trayMu.Lock()
	activeTray = t
	trayMu.Unlock()
	defer func() {
		trayMu.Lock()
		activeTray = nil
		trayMu.Unlock()
	}()

	t.ctx, t.cancel = context.WithCancel(ctx)
	defer t.cancel()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("PixelToStructureTrayWindow")
	title, _ := syscall.UTF16PtrFromString("Pixel to Structure")

	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW tray failed: %w", err)
	}
	t.mu.Lock()
	t.hwnd = hwnd
	t.mu.Unlock()
	defer func() { t.mu.Lock(); t.hwnd = 0; t.mu.Unlock() }()

	t.hIcon = createAppIcon()
	if t.hIcon != 0 {
		defer procDestroyIcon.Call(t.hIcon)
	}

	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayIcon
	nid.hIcon = t.hIcon
	copyUTF16(nid.szTip[:], "Pixel to Structure — Press "+t.service.Config().Hotkey)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	defer func() {
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	}()

	// Register configured global hotkey.
	hk, err := capture.ParseHotkey(t.service.Config().Hotkey)
	if err != nil {
		t.service.logger.Warn("invalid hotkey, falling back to Ctrl+Shift+X", "err", err)
		hk, _ = capture.ParseHotkey("Ctrl+Shift+X")
	}
	if ok, _, regErr := procRegisterHotKey.Call(hwnd, trayHotkeyID, uintptr(hk.Modifiers), uintptr(hk.VK)); ok == 0 {
		t.service.logger.Warn("failed to register global hotkey", "hotkey", hk.Raw, "err", regErr)
		t.Notify("Pixel to Structure", "Could not register "+hk.Raw+". Use the tray icon to capture.")
	} else {
		defer procUnregisterHotKey.Call(hwnd, trayHotkeyID)
		t.Notify("Pixel to Structure", "Running in background. Press "+hk.Raw+" to capture a region.")
	}

	events, unsubscribe := t.service.Subscribe()
	defer unsubscribe()
	t.syncExplainShortcut(hwnd)
	defer procUnregisterHotKey.Call(hwnd, explainHotkeyID)
	defer procUnregisterHotKey.Call(hwnd, debugHotkeyID)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case event, ok := <-events:
				if !ok {
					return
				}
				if event.Type == "config_updated" {
					procPostMessageW.Call(hwnd, wmExplainConfig, 0, 0)
				}
			}
		}
	}()
	defer close(done)
	go func() {
		select {
		case <-t.ctx.Done():
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		case <-done:
		}
	}()

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	t.cancel()
	t.wg.Wait()
	return nil
}

// Notify displays a lightweight native Windows notification balloon.
func (t *TrayApp) Notify(title, message string) {
	t.mu.Lock()
	hwnd := t.hwnd
	t.mu.Unlock()
	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifInfo
	nid.dwInfoFlags = niifInfo
	copyUTF16(nid.szInfoTitle[:], title)
	copyUTF16(nid.szInfo[:], message)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (t *TrayApp) startCaptureAsync() {
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		rec, err := t.service.TriggerCapture(t.ctx)
		if err != nil {
			if err != capture.ErrCaptureCancelled && err != capture.ErrEmptySelection {
				t.service.logger.Warn("capture error", "err", err)
			}
			return
		}
		if t.service.Config().ShowResultWindow && rec != nil {
			t.openResultWindowAsync(rec)
		}
	}()
}

func (t *TrayApp) openResultWindowAsync(rec *CaptureRecord) {
	if rec == nil {
		rec = t.service.LastResult()
	}
	if rec == nil {
		t.Notify("Pixel to Structure", "No capture result yet. Press "+t.service.Config().Hotkey+" first.")
		return
	}
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		if err := ShowResultWindow(t.ctx, t.service, rec, func() {
			t.startCaptureAsync()
		}); err != nil {
			t.service.logger.Warn("result window error", "err", err)
		}
	}()
}

func (t *TrayApp) showContextMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	cfg := t.service.Config()
	if t.openUI != nil {
		appendMenuItem(menu, mfString, menuOpenUI, "Open Pixel → Structure")
	}
	appendMenuItem(menu, mfString, menuDebug, "Debug error (Ctrl+Alt+Shift+D)")
	appendMenuItem(menu, mfString, menuExplain, "Explain selection (Ctrl+Shift+Q)")
	appendMenuItem(menu, mfString, menuCapture, "Capture Region ("+cfg.Hotkey+")")
	appendMenuItem(menu, mfString, menuShowResult, "Show Last Result (Quick)")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)

	mcpStatus := t.service.MCP().Status()
	mcpFlags := uintptr(mfString)
	mcpLabel := "Enable AI Integration (MCP)"
	if mcpStatus.State == mcp.StateRunning {
		mcpFlags |= mfChecked
		mcpLabel = fmt.Sprintf("MCP Running (:%d)", mcpStatus.Port)
	}
	appendMenuItem(menu, mcpFlags, menuToggleMCP, mcpLabel)
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)

	mdFlags := uintptr(mfString)
	jsFlags := uintptr(mfString)
	if cfg.DefaultFormat == FormatMarkdown {
		mdFlags |= mfChecked
	} else {
		jsFlags |= mfChecked
	}
	appendMenuItem(menu, mdFlags, menuFmtMarkdown, "Default Format: Markdown")
	appendMenuItem(menu, jsFlags, menuFmtJSON, "Default Format: JSON")

	devFlags := uintptr(mfString)
	if cfg.DeveloperMode {
		devFlags |= mfChecked
	}
	appendMenuItem(menu, devFlags, menuToggleDev, "Developer Mode")

	aiFlags := uintptr(mfString)
	if cfg.AI.Enabled {
		aiFlags |= mfChecked
	}
	appendMenuItem(menu, aiFlags, menuToggleAI, "AI Enhancement (optional)")

	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	appendMenuItem(menu, mfString, menuCopyMarkdown, "Copy Last Markdown")
	appendMenuItem(menu, mfString, menuCopyJSON, "Copy Last JSON")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	appendMenuItem(menu, mfString, menuExit, "Exit")

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWin.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmRightBtn|tpmRetCmd, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)

	t.handleCommand(int(cmd))
}

func (t *TrayApp) handleCommand(cmd int) {
	switch cmd {
	case menuOpenUI:
		t.mu.Lock()
		fn := t.openUI
		t.mu.Unlock()
		if fn != nil {
			go fn()
		}
	case menuDebug:
		t.startExplainAsync(true)
	case menuExplain:
		t.startExplainAsync(false)
	case menuCapture:
		t.startCaptureAsync()
	case menuShowResult:
		t.openResultWindowAsync(t.service.LastResult())
	case menuToggleMCP:
		running := t.service.MCP().Status().State == mcp.StateRunning
		t.wg.Add(1)
		go func() {
			defer t.wg.Done()
			st, err := t.service.SetMCPEnabled(t.ctx, !running)
			if err != nil {
				t.Notify("Pixel to Structure", "MCP error: "+err.Error())
			} else if st.State == mcp.StateRunning {
				t.Notify("Pixel to Structure", fmt.Sprintf("MCP server running on 127.0.0.1:%d", st.Port))
			} else {
				t.Notify("Pixel to Structure", "MCP server stopped.")
			}
		}()
	case menuFmtMarkdown:
		t.service.SetDefaultFormat(FormatMarkdown)
		t.Notify("Pixel to Structure", "Default format set to Markdown.")
	case menuFmtJSON:
		t.service.SetDefaultFormat(FormatJSON)
		t.Notify("Pixel to Structure", "Default format set to JSON.")
	case menuToggleDev:
		on := t.service.ToggleDeveloperMode()
		state := "OFF"
		if on {
			state = "ON"
		}
		t.Notify("Pixel to Structure", "Developer mode: "+state)
	case menuToggleAI:
		on := t.service.ToggleAI()
		state := "OFF"
		if on {
			state = "ON"
		}
		t.Notify("Pixel to Structure", "AI enhancement: "+state)
	case menuCopyMarkdown:
		if err := t.service.CopyMarkdown(t.service.LastResult()); err != nil {
			t.Notify("Pixel to Structure", err.Error())
		} else {
			t.Notify("Pixel to Structure", "Copied Markdown to clipboard.")
		}
	case menuCopyJSON:
		if err := t.service.CopyJSON(t.service.LastResult()); err != nil {
			t.Notify("Pixel to Structure", err.Error())
		} else {
			t.Notify("Pixel to Structure", "Copied JSON to clipboard.")
		}
	case menuExit:
		if t.cancel != nil {
			t.cancel()
		}
		procDestroyWindow.Call(t.hwnd)
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	trayMu.Lock()
	t := activeTray
	trayMu.Unlock()
	if t == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case wmExplainConfig:
		t.syncExplainShortcut(hwnd)
		return 0
	case wmHotkey:
		if wParam == debugHotkeyID {
			t.startExplainAsync(true)
			return 0
		}
		if wParam == explainHotkeyID {
			t.startExplainAsync(false)
			return 0
		}
		if wParam == trayHotkeyID {
			t.startCaptureAsync()
		}
		return 0
	case wmTrayIcon:
		switch uint32(lParam) {
		case wmRButtonUp:
			t.showContextMenu(hwnd)
		case wmLButtonUp:
			t.startCaptureAsync()
		case wmLButtonDbl:
			t.mu.Lock()
			fn := t.openUI
			t.mu.Unlock()
			if fn != nil {
				go fn()
			} else {
				t.openResultWindowAsync(t.service.LastResult())
			}
		}
		return 0
	case wmCommand:
		t.handleCommand(int(wParam & 0xFFFF))
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func appendMenuItem(menu uintptr, flags uintptr, id uintptr, label string) {
	u16, _ := syscall.UTF16PtrFromString(label)
	procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(u16)))
}

func copyUTF16(dst []uint16, s string) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	n := len(dst) - 1
	if len(u16)-1 < n {
		n = len(u16) - 1
	}
	copy(dst[:n], u16[:n])
	dst[n] = 0
}

// createAppIcon draws a crisp 16x16 blue-cyan structured-grid icon in memory (no .ico file needed).
func createAppIcon() uintptr {
	const size = 16
	pixels := make([]byte, size*size*4) // BGRA
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			off := (y*size + x) * 4
			// Dark navy background with rounded corners.
			corner := (x == 0 || x == size-1) && (y == 0 || y == size-1)
			if corner {
				pixels[off+3] = 0
				continue
			}
			r, g, b := byte(24), byte(42), byte(72)
			// Bright cyan border / frame.
			if x == 1 || x == size-2 || y == 1 || y == size-2 {
				r, g, b = 0, 178, 255
			}
			// Inner "structured rows" bars.
			if x >= 4 && x <= 11 && (y == 4 || y == 5) {
				r, g, b = 255, 255, 255
			} else if x >= 4 && x <= 8 && y == 8 {
				r, g, b = 135, 225, 255
			} else if x >= 4 && x <= 11 && y == 11 {
				r, g, b = 135, 225, 255
			}
			pixels[off+0] = b
			pixels[off+1] = g
			pixels[off+2] = r
			pixels[off+3] = 255
		}
	}
	hColor, _, _ := procCreateBitmap.Call(size, size, 1, 32, uintptr(unsafe.Pointer(&pixels[0])))
	if hColor == 0 {
		return 0
	}
	defer procDeleteObject.Call(hColor)

	mask := make([]byte, size*2)
	hMask, _, _ := procCreateBitmap.Call(size, size, 1, 1, uintptr(unsafe.Pointer(&mask[0])))
	if hMask == 0 {
		return 0
	}
	defer procDeleteObject.Call(hMask)

	ii := iconInfo{fIcon: 1, hbmMask: hMask, hbmColor: hColor}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return hIcon
}
