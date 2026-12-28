//go:build windows

package capture

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/pkg/models"
)

var (
	procRegisterClassExW  = user32.NewProc("RegisterClassExW")
	procCreateWindowExW   = user32.NewProc("CreateWindowExW")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procShowWindow        = user32.NewProc("ShowWindow")
	procUpdateWindow      = user32.NewProc("UpdateWindow")
	procDefWindowProcW    = user32.NewProc("DefWindowProcW")
	procGetMessageW       = user32.NewProc("GetMessageW")
	procTranslateMessage  = user32.NewProc("TranslateMessage")
	procDispatchMessageW  = user32.NewProc("DispatchMessageW")
	procPostQuitMessage   = user32.NewProc("PostQuitMessage")
	procPostMessageW      = user32.NewProc("PostMessageW")
	procBeginPaint        = user32.NewProc("BeginPaint")
	procEndPaint          = user32.NewProc("EndPaint")
	procInvalidateRect    = user32.NewProc("InvalidateRect")
	procSetCapture        = user32.NewProc("SetCapture")
	procReleaseCapture    = user32.NewProc("ReleaseCapture")
	procSetForegroundWin  = user32.NewProc("SetForegroundWindow")
	procLoadCursorW       = user32.NewProc("LoadCursorW")
	procCreateSolidBrush  = gdi32.NewProc("CreateSolidBrush")
	procFrameRect         = user32.NewProc("FrameRect")
	procFillRect          = user32.NewProc("FillRect")
	procSetTextColor      = gdi32.NewProc("SetTextColor")
	procSetBkMode         = gdi32.NewProc("SetBkMode")
	procTextOutW          = gdi32.NewProc("TextOutW")
	procSetDIBitsToDevice = gdi32.NewProc("SetDIBitsToDevice")
	procStretchDIBits     = gdi32.NewProc("StretchDIBits")
	procCreateFontW       = gdi32.NewProc("CreateFontW")
)

const (
	wsPopup        = 0x80000000
	wsVisible      = 0x10000000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080

	wmDestroy     = 0x0002
	wmPaint       = 0x000F
	wmClose       = 0x0010
	wmEraseBkgnd  = 0x0014
	wmKeyDown     = 0x0100
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204

	vkReturn = 0x0D
	vkEscape = 0x1B

	swShow        = 5
	idcCross      = 32515
	transparentBk = 1
)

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

type msgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     winRect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type overlayState struct {
	width       int
	height      int
	origBGRA    []byte
	dimBGRA     []byte
	dragging    bool
	hasSelect   bool
	startX      int
	startY      int
	curX        int
	curY        int
	confirmed   bool
	cancelled   bool
	selected    models.BoundingBox
	hwnd        uintptr
	borderBrush uintptr
	badgeBrush  uintptr
	badgeFont   uintptr
}

var (
	overlayMu        sync.Mutex
	activeOverlay    *overlayState
	overlayClassOnce sync.Once
	overlayClassErr  error
	overlayClassName = "PixelToStructureSelectionOverlay"
	overlayWndProcCB uintptr
)

func ensureOverlayClass() error {
	overlayClassOnce.Do(func() {
		hInst, err := getModuleHandle()
		if err != nil {
			overlayClassErr = err
			return
		}
		className, err := makeUTF16Ptr(overlayClassName)
		if err != nil {
			overlayClassErr = err
			return
		}
		overlayWndProcCB = syscall.NewCallback(overlayWndProc)
		hCursor, _, _ := procLoadCursorW.Call(0, idcCross)
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   overlayWndProcCB,
			hInstance:     hInst,
			hCursor:       hCursor,
			lpszClassName: className,
		}
		atom, _, regErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 {
			overlayClassErr = fmt.Errorf("RegisterClassExW failed: %w", regErr)
		}
	})
	return overlayClassErr
}

func makeDimmedBGRA(orig []byte) []byte {
	dim := make([]byte, len(orig))
	// Fast 55% brightness darkening (multiply by 140/256 ≈ 0.547).
	for i := 0; i < len(orig); i += 4 {
		dim[i+0] = byte((int(orig[i+0]) * 140) >> 8)
		dim[i+1] = byte((int(orig[i+1]) * 140) >> 8)
		dim[i+2] = byte((int(orig[i+2]) * 140) >> 8)
		dim[i+3] = 255
	}
	return dim
}

func (s *overlayState) selectionRect() models.BoundingBox {
	x0, x1 := s.startX, s.curX
	if x1 < x0 {
		x0, x1 = x1, x0
	}
	y0, y1 := s.startY, s.curY
	if y1 < y0 {
		y0, y1 = y1, y0
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > s.width {
		x1 = s.width
	}
	if y1 > s.height {
		y1 = s.height
	}
	return models.BoundingBox{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

func overlayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	s := activeOverlay
	if s == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case wmEraseBkgnd:
		return 1

	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			s.paint(hdc)
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0

	case wmLButtonDown:
		s.dragging = true
		s.hasSelect = true
		s.startX = int(int16(lParam & 0xFFFF))
		s.startY = int(int16((lParam >> 16) & 0xFFFF))
		s.curX = s.startX
		s.curY = s.startY
		procSetCapture.Call(hwnd)
		procInvalidateRect.Call(hwnd, 0, 0)
		return 0

	case wmMouseMove:
		if s.dragging {
			s.curX = int(int16(lParam & 0xFFFF))
			s.curY = int(int16((lParam >> 16) & 0xFFFF))
			procInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0

	case wmLButtonUp:
		if s.dragging {
			s.dragging = false
			procReleaseCapture.Call()
			s.curX = int(int16(lParam & 0xFFFF))
			s.curY = int(int16((lParam >> 16) & 0xFFFF))
			s.selected = s.selectionRect()
			if s.selected.Width >= 4 && s.selected.Height >= 4 {
				s.confirmed = true
				procDestroyWindow.Call(hwnd)
			} else {
				s.hasSelect = false
				procInvalidateRect.Call(hwnd, 0, 0)
			}
		}
		return 0

	case wmRButtonDown:
		s.cancelled = true
		procDestroyWindow.Call(hwnd)
		return 0

	case wmKeyDown:
		switch wParam {
		case vkEscape:
			s.cancelled = true
			procDestroyWindow.Call(hwnd)
		case vkReturn:
			if s.hasSelect {
				s.selected = s.selectionRect()
				if s.selected.Width >= 4 && s.selected.Height >= 4 {
					s.confirmed = true
					procDestroyWindow.Call(hwnd)
				}
			}
		}
		return 0

	case wmClose:
		if !s.confirmed {
			s.cancelled = true
		}
		procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (s *overlayState) paint(hdc uintptr) {
	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		return
	}
	defer procDeleteDC.Call(memDC)

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(s.width)
	bi.bmiHeader.biHeight = -int32(s.height)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB

	var backBits unsafe.Pointer
	backBmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
		uintptr(unsafe.Pointer(&backBits)),
		0,
		0,
	)
	if backBmp == 0 || backBits == nil {
		return
	}
	defer procDeleteObject.Call(backBmp)

	oldBmp, _, _ := procSelectObject.Call(memDC, backBmp)
	defer procSelectObject.Call(memDC, oldBmp)

	backSlice := unsafe.Slice((*byte)(backBits), len(s.dimBGRA))
	copy(backSlice, s.dimBGRA)

	if s.hasSelect {
		r := s.selectionRect()
		if r.Width > 0 && r.Height > 0 {
			// Copy crisp undimmed pixels inside the selected rectangle.
			for y := r.Y; y < r.Bottom(); y++ {
				off := (y*s.width + r.X) * 4
				end := off + r.Width*4
				copy(backSlice[off:end], s.origBGRA[off:end])
			}
			// Draw 2px bright cyan border (#00A8FF => COLORREF 0x00FFA800).
			if s.borderBrush != 0 {
				outer := winRect{Left: int32(r.X), Top: int32(r.Y), Right: int32(r.Right()), Bottom: int32(r.Bottom())}
				procFrameRect.Call(memDC, uintptr(unsafe.Pointer(&outer)), s.borderBrush)
				if r.Width > 2 && r.Height > 2 {
					inner := winRect{Left: outer.Left + 1, Top: outer.Top + 1, Right: outer.Right - 1, Bottom: outer.Bottom - 1}
					procFrameRect.Call(memDC, uintptr(unsafe.Pointer(&inner)), s.borderBrush)
				}
			}
			// Draw compact dimension badge above (or inside top-left of) the selection.
			label := fmt.Sprintf("%d × %d px", r.Width, r.Height)
			bx := r.X
			by := r.Y - 24
			if by < 4 {
				by = r.Y + 4
			}
			bw := len(label)*8 + 14
			if bx+bw > s.width-4 {
				bx = s.width - bw - 4
			}
			badgeRect := winRect{Left: int32(bx), Top: int32(by), Right: int32(bx + bw), Bottom: int32(by + 20)}
			if s.badgeBrush != 0 {
				procFillRect.Call(memDC, uintptr(unsafe.Pointer(&badgeRect)), s.badgeBrush)
			}
			if s.badgeFont != 0 {
				oldFont, _, _ := procSelectObject.Call(memDC, s.badgeFont)
				defer procSelectObject.Call(memDC, oldFont)
			}
			procSetBkMode.Call(memDC, transparentBk)
			procSetTextColor.Call(memDC, 0x00FFFFFF)
			if utf16, err := syscall.UTF16FromString(label); err == nil && len(utf16) > 1 {
				procTextOutW.Call(memDC, uintptr(bx+7), uintptr(by+3), uintptr(unsafe.Pointer(&utf16[0])), uintptr(len(utf16)-1))
			}
		}
	}

	procBitBlt.Call(hdc, 0, 0, uintptr(s.width), uintptr(s.height), memDC, 0, 0, srcCopy)
}

func runSelectionOverlay(ctx context.Context, bounds models.BoundingBox, origBGRA []byte) (models.BoundingBox, error) {
	overlayMu.Lock()
	defer overlayMu.Unlock()

	if err := ensureOverlayClass(); err != nil {
		return models.BoundingBox{}, err
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, err := getModuleHandle()
	if err != nil {
		return models.BoundingBox{}, err
	}
	className, err := makeUTF16Ptr(overlayClassName)
	if err != nil {
		return models.BoundingBox{}, err
	}
	title, _ := makeUTF16Ptr("Pixel to Structure — Select Region")
	face, _ := makeUTF16Ptr("Segoe UI")

	borderBrush, _, _ := procCreateSolidBrush.Call(0x00FFA800) // BGR for #00A8FF
	badgeBrush, _, _ := procCreateSolidBrush.Call(0x002B221B)
	badgeFont, _, _ := procCreateFontW.Call(
		14, 0, 0, 0, 600, 0, 0, 0, 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(face)),
	)
	if borderBrush != 0 {
		defer procDeleteObject.Call(borderBrush)
	}
	if badgeBrush != 0 {
		defer procDeleteObject.Call(badgeBrush)
	}
	if badgeFont != 0 {
		defer procDeleteObject.Call(badgeFont)
	}

	state := &overlayState{
		width:       bounds.Width,
		height:      bounds.Height,
		origBGRA:    origBGRA,
		dimBGRA:     makeDimmedBGRA(origBGRA),
		borderBrush: borderBrush,
		badgeBrush:  badgeBrush,
		badgeFont:   badgeFont,
	}
	activeOverlay = state
	defer func() { activeOverlay = nil }()

	hwnd, _, createErr := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup|wsVisible,
		uintptr(int32(bounds.X)),
		uintptr(int32(bounds.Y)),
		uintptr(int32(bounds.Width)),
		uintptr(int32(bounds.Height)),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return models.BoundingBox{}, fmt.Errorf("CreateWindowExW overlay failed: %w", createErr)
	}
	state.hwnd = hwnd

	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)
	procSetForegroundWin.Call(hwnd)

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		case <-done:
		}
	}()

	var msg msgStruct
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	if err := ctx.Err(); err != nil {
		return models.BoundingBox{}, err
	}
	if state.cancelled || !state.confirmed {
		return models.BoundingBox{}, ErrCaptureCancelled
	}
	return state.selected, nil
}
