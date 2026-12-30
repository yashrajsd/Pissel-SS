//go:build windows

package app

import (
	"context"
	"fmt"
	"github.com/yashrajsd/pissel/internal/speech"
	"image"
	"image/color"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/brand"

	"github.com/yashrajsd/pissel/pkg/models"
)

var (
	procSetWindowTextW   = user32.NewProc("SetWindowTextW")
	procMoveWindow       = user32.NewProc("MoveWindow")
	procSendMessageW     = user32.NewProc("SendMessageW")
	procBeginPaint       = user32.NewProc("BeginPaint")
	procEndPaint         = user32.NewProc("EndPaint")
	procShowWindow       = user32.NewProc("ShowWindow")
	procUpdateWindow     = user32.NewProc("UpdateWindow")
	procFillRect         = user32.NewProc("FillRect")
	procGetClientRect    = user32.NewProc("GetClientRect")
	procInvalidateRect   = user32.NewProc("InvalidateRect")
	procCreateFontW      = gdi32.NewProc("CreateFontW")
	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procStretchDIBits    = gdi32.NewProc("StretchDIBits")
	procSetStretchMode   = gdi32.NewProc("SetStretchBltMode")
	procGetSaveFileName  = comdlg32.NewProc("GetSaveFileNameW")
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsVScroll          = 0x00200000
	wsHScroll          = 0x00100000
	wsBorder           = 0x00800000
	esMultiline        = 0x0004
	esReadOnly         = 0x0800
	esAutoVScroll      = 0x0040
	esAutoHScroll      = 0x0080
	wmPaint            = 0x000F
	wmSize             = 0x0005
	wmSetFont          = 0x0030
	swShow             = 5
	colorWindow        = 5
	halftoneMode       = 4
	ofnOverwritePrompt = 0x00000002
	ofnPathMustExist   = 0x00000800

	btnTabMarkdown = 2001
	btnTabJSON     = 2002
	btnTabElements = 2003
	btnTabEnhanced = 2004
	btnCopyMD      = 2011
	btnCopyJSON    = 2012
	btnSaveMD      = 2013
	btnSaveJSON    = 2014
	btnToggleDev   = 2015
	btnToggleAI    = 2016
	btnRecapture   = 2017
	btnListen      = 2018
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     winRect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        unsafe.Pointer
	dwReserved        uint32
	flagsEx           uint32
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type resultWindowState struct {
	reading     uint64
	service     *Service
	record      *CaptureRecord
	onRecapture func()
	hwnd        uintptr
	editHwnd    uintptr
	statusHwnd  uintptr
	buttons     map[int]uintptr
	activeTab   int
	imgBGRA     []byte
	imgW        int
	imgH        int
	monoFont    uintptr
	uiFont      uintptr
}

var (
	rwMu        sync.Mutex
	activeRW    *resultWindowState
	rwClassOnce sync.Once
	rwClassErr  error
	rwWndProcCB uintptr
)

func ensureResultWindowClass() error {
	rwClassOnce.Do(func() {
		hInst, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("PixelToStructureResultWindow")
		rwWndProcCB = syscall.NewCallback(resultWndProc)
		large, small := brand.Icons()
		wc := wndClassExW{hIcon: large, hIconSm: small,
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   rwWndProcCB,
			hInstance:     hInst,
			hbrBackground: colorWindow + 1,
			lpszClassName: className,
		}
		atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 {
			rwClassErr = fmt.Errorf("RegisterClassExW result window failed: %w", err)
		}
	})
	return rwClassErr
}

// ShowResultWindow opens a lightweight native Win32 preview/inspection window
// displaying the in-memory screenshot alongside Markdown, JSON, Elements, and AI Enhanced tabs.
func ShowResultWindow(ctx context.Context, service *Service, rec *CaptureRecord, onRecapture func()) error {
	if rec == nil || rec.Document == nil {
		return fmt.Errorf("no capture result to display")
	}
	if err := ensureResultWindowClass(); err != nil {
		return err
	}

	rwMu.Lock()
	defer rwMu.Unlock()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	bgra, iw, ih := imageToBGRA(rec.Image)
	st := &resultWindowState{
		service:     service,
		record:      rec,
		onRecapture: onRecapture,
		buttons:     make(map[int]uintptr),
		activeTab:   btnTabMarkdown,
		imgBGRA:     bgra,
		imgW:        iw,
		imgH:        ih,
	}
	activeRW = st
	defer func() { activeRW = nil }()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("PixelToStructureResultWindow")
	title, _ := syscall.UTF16PtrFromString("Pissel — Result Preview")

	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow|wsVisible,
		100, 80, 1080, 680,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW result window failed: %w", err)
	}
	st.hwnd = hwnd

	monoFace, _ := syscall.UTF16PtrFromString("Consolas")
	uiFace, _ := syscall.UTF16PtrFromString("Segoe UI")
	st.monoFont, _, _ = procCreateFontW.Call(15, 0, 0, 0, 400, 0, 0, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(monoFace)))
	st.uiFont, _, _ = procCreateFontW.Call(14, 0, 0, 0, 400, 0, 0, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(uiFace)))
	if st.monoFont != 0 {
		defer procDeleteObject.Call(st.monoFont)
	}
	if st.uiFont != 0 {
		defer procDeleteObject.Call(st.uiFont)
	}

	editCls, _ := syscall.UTF16PtrFromString("EDIT")
	staticCls, _ := syscall.UTF16PtrFromString("STATIC")
	btnCls, _ := syscall.UTF16PtrFromString("BUTTON")

	st.editHwnd, _, _ = procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(editCls)), 0,
		wsChild|wsVisible|wsBorder|esMultiline|esReadOnly|esAutoVScroll,
		0, 0, 100, 100, hwnd, 0, hInst, 0,
	)
	st.statusHwnd, _, _ = procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(staticCls)), 0,
		wsChild|wsVisible,
		0, 0, 100, 24, hwnd, 0, hInst, 0,
	)
	if st.monoFont != 0 {
		procSendMessageW.Call(st.editHwnd, wmSetFont, st.monoFont, 1)
	}
	if st.uiFont != 0 {
		procSendMessageW.Call(st.statusHwnd, wmSetFont, st.uiFont, 1)
	}

	btns := []struct {
		id    int
		label string
	}{
		{btnTabMarkdown, "Markdown"},
		{btnTabJSON, "JSON"},
		{btnTabElements, "Elements"},
		{btnTabEnhanced, "AI Enhanced"},
		{btnCopyMD, "Copy MD"},
		{btnCopyJSON, "Copy JSON"},
		{btnSaveMD, "Save .md"},
		{btnSaveJSON, "Save .json"},
		{btnToggleDev, "Dev Mode"},
		{btnToggleAI, "AI"},
		{btnRecapture, "New Capture"},
		{btnListen, "Listen"},
	}
	for _, b := range btns {
		lbl, _ := syscall.UTF16PtrFromString(b.label)
		bh, _, _ := procCreateWindowExW.Call(
			0, uintptr(unsafe.Pointer(btnCls)), uintptr(unsafe.Pointer(lbl)),
			wsChild|wsVisible,
			0, 0, 80, 28, hwnd, uintptr(b.id), hInst, 0,
		)
		if st.uiFont != 0 {
			procSendMessageW.Call(bh, wmSetFont, st.uiFont, 1)
		}
		st.buttons[b.id] = bh
	}

	st.layoutChildren()
	st.refreshContent()
	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		case <-done:
		}
	}()

	var wheel int
	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		if msg.message == 0x20a && st.editHwnd != 0 {
			scrollEdit(st.editHwnd, msg.wParam, &wheel)
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	return nil
}

func (s *resultWindowState) layoutChildren() {
	var rc winRect
	procGetClientRect.Call(s.hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w < 400 || h < 260 {
		return
	}

	// Top tab bar on right side, bottom action bar across full width.
	leftW := w * 40 / 100
	rightX := leftW + 12
	rightW := w - rightX - 10

	tx := rightX
	for _, id := range []int{btnTabMarkdown, btnTabJSON, btnTabElements, btnTabEnhanced} {
		bw := 96
		procMoveWindow.Call(s.buttons[id], uintptr(tx), 10, uintptr(bw), 28, 1)
		tx += bw + 6
	}

	editH := h - 46 - 72
	procMoveWindow.Call(s.editHwnd, uintptr(rightX), 44, uintptr(rightW), uintptr(editH), 1)
	procMoveWindow.Call(s.statusHwnd, 12, uintptr(h-64), uintptr(w-24), 22, 1)

	bx := 12
	by := h - 38
	for _, id := range []int{btnCopyMD, btnCopyJSON, btnSaveMD, btnSaveJSON, btnToggleDev, btnToggleAI, btnRecapture, btnListen} {
		bw := 96
		if id == btnRecapture {
			bw = 110
		}
		procMoveWindow.Call(s.buttons[id], uintptr(bx), uintptr(by), uintptr(bw), 28, 1)
		bx += bw + 6
	}
	procInvalidateRect.Call(s.hwnd, 0, 1)
}

func (s *resultWindowState) refreshContent() {
	doc := s.record.Document
	var text string
	switch s.activeTab {
	case btnTabJSON:
		text = s.record.JSON
	case btnTabElements:
		var sb strings.Builder
		idx := 0
		models.WalkElements(doc.Elements, func(el *models.Element, depth int) {
			idx++
			pad := strings.Repeat("  ", depth)
			fmt.Fprintf(&sb, "%s[%d] %-10s bbox=(%d,%d %dx%d)", pad, idx, el.Type, el.BBox.X, el.BBox.Y, el.BBox.Width, el.BBox.Height)
			if lang := el.GetMetaString("language"); lang != "" {
				fmt.Fprintf(&sb, " lang=%s", lang)
			}
			if el.Table != nil {
				fmt.Fprintf(&sb, " table=%dx%d", el.Table.NumRows, el.Table.NumCols)
			}
			if el.Confidence > 0 {
				fmt.Fprintf(&sb, " conf=%.2f", el.Confidence)
			}
			sb.WriteString("\r\n" + pad + "    ")
			preview := strings.ReplaceAll(el.Text, "\n", " / ")
			if len(preview) > 120 {
				preview = preview[:120] + "..."
			}
			sb.WriteString(preview + "\r\n")
		})
		if idx == 0 {
			sb.WriteString("(no elements detected)")
		}
		text = sb.String()
	case btnTabEnhanced:
		if doc.Enhanced != nil {
			text = fmt.Sprintf("Provider: %s (%s)\n\n%s", doc.Enhanced.Provider, doc.Enhanced.Model, doc.Enhanced.Markdown)
		} else {
			text = "No AI enhancement was run for this capture.\nEnable AI Enhancement from the tray or toggle button to compare original vs enhanced output."
		}
	default:
		text = s.record.Markdown
	}

	// Win32 multiline EDIT expects CRLF line endings.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\n", "\r\n")
	setWindowText(s.editHwnd, text)

	cfg := s.service.Config()
	confText := "N/A (not reported by engine)"
	if doc.Metadata.AverageConfidence > 0 {
		confText = fmt.Sprintf("%.1f%%", doc.Metadata.AverageConfidence*100)
	}
	devText := "OFF"
	if cfg.DeveloperMode {
		devText = "ON"
	}
	aiText := "OFF"
	if cfg.AI.Enabled {
		aiText = "ON"
	}
	status := fmt.Sprintf("%dx%d px  |  %d elements  |  OCR: %s (%d ms)  |  Conf: %s  |  Dev: %s  |  AI: %s",
		doc.Width, doc.Height, len(doc.Elements), doc.Metadata.OCREngine, doc.Metadata.TotalDurationMs, confText, devText, aiText)
	setWindowText(s.statusHwnd, status)
}

func (s *resultWindowState) paintPreview(hdc uintptr) {
	var rc winRect
	procGetClientRect.Call(s.hwnd, uintptr(unsafe.Pointer(&rc)))
	panelW := int(rc.Right-rc.Left)*40/100 - 16
	panelH := int(rc.Bottom-rc.Top) - 86
	if panelW <= 10 || panelH <= 10 || s.imgW <= 0 || s.imgH <= 0 || len(s.imgBGRA) == 0 {
		return
	}

	bgBrush, _, _ := procCreateSolidBrush.Call(0x00F2F2F2)
	frame := winRect{Left: 10, Top: 10, Right: int32(10 + panelW), Bottom: int32(10 + panelH)}
	if bgBrush != 0 {
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&frame)), bgBrush)
		procDeleteObject.Call(bgBrush)
	}

	scaleX := float64(panelW-8) / float64(s.imgW)
	scaleY := float64(panelH-8) / float64(s.imgH)
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}
	if scale > 1.0 {
		scale = 1.0
	}
	dw := max(1, int(float64(s.imgW)*scale))
	dh := max(1, int(float64(s.imgH)*scale))
	dx := 10 + (panelW-dw)/2
	dy := 10 + (panelH-dh)/2

	var bi bitmapInfoHeader
	bi.biSize = uint32(unsafe.Sizeof(bi))
	bi.biWidth = int32(s.imgW)
	bi.biHeight = -int32(s.imgH)
	bi.biPlanes = 1
	bi.biBitCount = 32

	procSetStretchMode.Call(hdc, halftoneMode)
	procStretchDIBits.Call(
		hdc,
		uintptr(dx), uintptr(dy), uintptr(dw), uintptr(dh),
		0, 0, uintptr(s.imgW), uintptr(s.imgH),
		uintptr(unsafe.Pointer(&s.imgBGRA[0])),
		uintptr(unsafe.Pointer(&bi)),
		0,
		0x00CC0020,
	)
}

func resultWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	s := activeRW
	if s == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case wmSize:
		s.layoutChildren()
		return 0
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			s.paintPreview(hdc)
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmCommand:
		switch int(wParam & 0xFFFF) {
		case btnTabMarkdown, btnTabJSON, btnTabElements, btnTabEnhanced:
			s.activeTab = int(wParam & 0xFFFF)
			s.refreshContent()
		case btnListen:
			if s.reading != 0 {
				s.service.Speech.Stop(s.reading)
			} else {
				s.reading = s.service.Speech.Start(speech.Text(s.record.PlainText), s.service.SpeechOptions(""))
				setWindowText(s.buttons[btnListen], "Stop")
				user32.NewProc("SetTimer").Call(hwnd, 42, 180, 0)
			}
		case btnCopyMD:
			_ = s.service.CopyMarkdown(s.record)
		case btnCopyJSON:
			_ = s.service.CopyJSON(s.record)
		case btnSaveMD:
			if p := saveFileDialog(hwnd, "Markdown Files\x00*.md\x00All Files\x00*.*\x00\x00", "md", "capture.md"); p != "" {
				_ = s.service.SaveMarkdown(p, s.record)
			}
		case btnSaveJSON:
			if p := saveFileDialog(hwnd, "JSON Files\x00*.json\x00All Files\x00*.*\x00\x00", "json", "capture.json"); p != "" {
				_ = s.service.SaveJSON(p, s.record)
			}
		case btnToggleDev:
			s.service.ToggleDeveloperMode()
			s.refreshContent()
		case btnToggleAI:
			s.service.ToggleAI()
			s.refreshContent()
		case btnRecapture:
			if s.onRecapture != nil {
				s.onRecapture()
			}
		}
		return 0
	case 0x113:
		if wParam == 42 {
			st := s.service.Speech.Status()
			if st.ID != s.reading || !st.Active {
				if st.ID == s.reading && st.Error != "" {
					setWindowText(s.statusHwnd, st.Error)
				}
				s.reading = 0
				setWindowText(s.buttons[btnListen], "Listen")
				user32.NewProc("KillTimer").Call(hwnd, 42)
			}
		}
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		s.service.Speech.Stop(s.reading)
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func saveFileDialog(owner uintptr, filter, defExt, defaultName string) string {
	buf := make([]uint16, 260)
	defU16, _ := syscall.UTF16FromString(defaultName)
	copy(buf, defU16)

	filterU16 := syscall.StringToUTF16(filter)
	extU16, _ := syscall.UTF16PtrFromString(defExt)
	titleU16, _ := syscall.UTF16PtrFromString("Save Export")

	ofn := openFileNameW{
		lStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		hwndOwner:   owner,
		lpstrFilter: &filterU16[0],
		lpstrFile:   &buf[0],
		nMaxFile:    uint32(len(buf)),
		lpstrTitle:  titleU16,
		flags:       ofnOverwritePrompt | ofnPathMustExist,
		lpstrDefExt: extU16,
	}
	ok, _, _ := procGetSaveFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func setWindowText(hwnd uintptr, text string) {
	if hwnd == 0 {
		return
	}
	u16, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(u16)))
}

func imageToBGRA(img image.Image) ([]byte, int, int) {
	if img == nil {
		return nil, 0, 0
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			off := (y*w + x) * 4
			out[off+0] = c.B
			out[off+1] = c.G
			out[off+2] = c.R
			out[off+3] = 255
		}
	}
	return out, w, h
}

// Preserve partial wheel deltas from precision touchpads between messages.
func scrollEdit(hwnd, wParam uintptr, pending *int) {
	*pending += int(int16(wParam >> 16))
	if lines := *pending / 40; lines != 0 {
		*pending %= 40
		procSendMessageW.Call(hwnd, 0xb6, 0, uintptr(-lines)) // EM_LINESCROLL
	}
}
