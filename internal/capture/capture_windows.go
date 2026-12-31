//go:build windows

package capture

import (
	"context"
	"fmt"
	"image"
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

var (
	procGetDC              = user32.NewProc("GetDC")
	procReleaseDC          = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procBitBlt             = gdi32.NewProc("BitBlt")
	procGdiFlush           = gdi32.NewProc("GdiFlush")
)

const (
	dibRGBColors = 0
	biRGB        = 0
	srcCopy      = 0x00CC0020
	captureBlt   = 0x40000000
)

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

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

// Win32Capture implements document.CaptureProvider using in-memory Win32 GDI BitBlt
// and a per-monitor DPI-aware fullscreen selection overlay.
type Win32Capture struct{}

// NewWin32Capture creates a new Windows native screen capture provider.
func NewWin32Capture() *Win32Capture {
	EnablePerMonitorDPI()
	return &Win32Capture{}
}

// Ensure Win32Capture satisfies document.CaptureProvider.
var _ document.CaptureProvider = (*Win32Capture)(nil)

// captureRawBGRA captures region into a tightly packed top-down BGRA byte slice.
// No files are written to disk.
func captureRawBGRA(region models.BoundingBox) ([]byte, error) {
	return grabBGRA(region, false)
}
func grabBGRA(region models.BoundingBox, cursor bool) ([]byte, error) {
	if region.Width <= 0 || region.Height <= 0 {
		return nil, ErrEmptySelection
	}
	EnablePerMonitorDPI()

	screenDC, _, err := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("GetDC(0) failed: %w", err)
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, err := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC failed: %w", err)
	}
	defer procDeleteDC.Call(memDC)

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(region.Width)
	bi.bmiHeader.biHeight = -int32(region.Height) // negative => top-down DIB
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB

	var bits unsafe.Pointer
	hBitmap, _, err := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hBitmap == 0 || bits == nil {
		return nil, fmt.Errorf("CreateDIBSection failed: %w", err)
	}
	defer procDeleteObject.Call(hBitmap)

	oldObj, _, _ := procSelectObject.Call(memDC, hBitmap)
	defer procSelectObject.Call(memDC, oldObj)

	ok, _, err := procBitBlt.Call(
		memDC,
		0,
		0,
		uintptr(region.Width),
		uintptr(region.Height),
		screenDC,
		uintptr(int32(region.X)),
		uintptr(int32(region.Y)),
		srcCopy|captureBlt,
	)
	if ok == 0 {
		return nil, fmt.Errorf("BitBlt failed: %w", err)
	}
	if cursor {
		paintCursor(memDC, region)
	}
	procGdiFlush.Call()

	byteLen := region.Width * region.Height * 4
	src := unsafe.Slice((*byte)(bits), byteLen)
	dst := make([]byte, byteLen)
	copy(dst, src)
	return dst, nil
}

// bgraToNRGBA converts top-down BGRA pixels to an opaque *image.NRGBA.
func bgraToNRGBA(bgra []byte, w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	pix := img.Pix
	for i := 0; i < len(bgra); i += 4 {
		pix[i+0] = bgra[i+2] // R
		pix[i+1] = bgra[i+1] // G
		pix[i+2] = bgra[i+0] // B
		pix[i+3] = 255       // A
	}
	return img
}

// CaptureRegion captures the given virtual-screen rectangle directly into memory.
func (c *Win32Capture) CaptureRegion(ctx context.Context, region models.BoundingBox) (*document.CaptureResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bgra, err := captureRawBGRA(region)
	if err != nil {
		return nil, err
	}
	img := bgraToNRGBA(bgra, region.Width, region.Height)
	return &document.CaptureResult{
		Image:        img,
		ScreenRegion: region,
		DPIScale:     GetDPIScaleForPoint(region.X+region.Width/2, region.Y+region.Height/2),
	}, nil
}

// CaptureInteractive freezes the virtual screen in memory, opens a dimmed selection
// overlay across all monitors (including negative coordinates), and returns the cropped image.
func (c *Win32Capture) CaptureInteractive(ctx context.Context) (*document.CaptureResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	virtualBounds := GetVirtualScreenBounds()
	if virtualBounds.IsEmpty() {
		return nil, fmt.Errorf("failed to query virtual screen bounds")
	}

	fullBGRA, err := captureRawBGRA(virtualBounds)
	if err != nil {
		return nil, fmt.Errorf("snapshot virtual screen: %w", err)
	}

	selLocal, err := runSelectionOverlay(ctx, virtualBounds, fullBGRA)
	if err != nil {
		return nil, err
	}
	if selLocal.Width < 4 || selLocal.Height < 4 {
		return nil, ErrEmptySelection
	}

	cropped := cropBGRAToNRGBA(fullBGRA, virtualBounds.Width, virtualBounds.Height, selLocal)
	screenRegion := models.BoundingBox{
		X:      virtualBounds.X + selLocal.X,
		Y:      virtualBounds.Y + selLocal.Y,
		Width:  selLocal.Width,
		Height: selLocal.Height,
	}
	return &document.CaptureResult{
		Image:        cropped,
		ScreenRegion: screenRegion,
		DPIScale:     GetDPIScaleForPoint(screenRegion.X+screenRegion.Width/2, screenRegion.Y+screenRegion.Height/2),
	}, nil
}

// cropBGRAToNRGBA extracts rect (in full image coordinates) into a new *image.NRGBA.
func cropBGRAToNRGBA(fullBGRA []byte, fullW, fullH int, rect models.BoundingBox) *image.NRGBA {
	x0 := max(0, rect.X)
	y0 := max(0, rect.Y)
	x1 := min(fullW, rect.Right())
	y1 := min(fullH, rect.Bottom())
	w := x1 - x0
	h := y1 - y0
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srcRow := ((y0+y)*fullW + x0) * 4
		dstRow := y * img.Stride
		for x := 0; x < w; x++ {
			si := srcRow + x*4
			di := dstRow + x*4
			img.Pix[di+0] = fullBGRA[si+2]
			img.Pix[di+1] = fullBGRA[si+1]
			img.Pix[di+2] = fullBGRA[si+0]
			img.Pix[di+3] = 255
		}
	}
	return img
}

func makeUTF16Ptr(s string) (*uint16, error) {
	return syscall.UTF16PtrFromString(s)
}

// Draw the native pointer only for animated recordings.
func paintCursor(dc uintptr, box models.BoundingBox) {
	var c struct {
		Size, Flags uint32
		Handle      uintptr
		X, Y        int32
	}
	c.Size = uint32(unsafe.Sizeof(c))
	ok, _, _ := user32.NewProc("GetCursorInfo").Call(uintptr(unsafe.Pointer(&c)))
	if ok == 0 || c.Flags&1 == 0 {
		return
	}
	var icon struct {
		IsIcon, HotX, HotY uint32
		Mask, Color        uintptr
	}
	ok, _, _ = user32.NewProc("GetIconInfo").Call(c.Handle, uintptr(unsafe.Pointer(&icon)))
	if ok == 0 {
		return
	}
	if icon.Mask != 0 {
		defer procDeleteObject.Call(icon.Mask)
	}
	if icon.Color != 0 {
		defer procDeleteObject.Call(icon.Color)
	}
	x, y := int(c.X)-box.X-int(icon.HotX), int(c.Y)-box.Y-int(icon.HotY)
	user32.NewProc("DrawIconEx").Call(dc, uintptr(x), uintptr(y), c.Handle, 0, 0, 0, 0, 3)
}
func (c *Win32Capture) GIFRegion(ctx context.Context, region models.BoundingBox) (*document.CaptureResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pixels, err := grabBGRA(region, true)
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+2], pixels[i+3] = pixels[i+2], pixels[i], 255
	}
	return &document.CaptureResult{Image: &image.NRGBA{Pix: pixels, Stride: region.Width * 4, Rect: image.Rect(0, 0, region.Width, region.Height)}, ScreenRegion: region}, nil
}
