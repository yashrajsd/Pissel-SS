//go:build windows

package ocr

import (
	"context"
	"image"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/document"
)

func renderTextImage(t *testing.T, lines []string, width, height int) *image.NRGBA {
	t.Helper()
	gdi32 := syscall.NewLazyDLL("gdi32.dll")
	user32 := syscall.NewLazyDLL("user32.dll")

	procCreateCompatibleDC := gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC := gdi32.NewProc("DeleteDC")
	procCreateDIBSection := gdi32.NewProc("CreateDIBSection")
	procSelectObject := gdi32.NewProc("SelectObject")
	procDeleteObject := gdi32.NewProc("DeleteObject")
	procCreateSolidBrush := gdi32.NewProc("CreateSolidBrush")
	procCreateFontW := gdi32.NewProc("CreateFontW")
	procSetTextColor := gdi32.NewProc("SetTextColor")
	procSetBkMode := gdi32.NewProc("SetBkMode")
	procTextOutW := gdi32.NewProc("TextOutW")
	procFillRect := user32.NewProc("FillRect")
	procGdiFlush := gdi32.NewProc("GdiFlush")

	memDC, _, err := procCreateCompatibleDC.Call(0)
	if memDC == 0 {
		t.Fatalf("CreateCompatibleDC failed: %v", err)
	}
	defer procDeleteDC.Call(memDC)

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
	var bi bitmapInfoHeader
	bi.biSize = uint32(unsafe.Sizeof(bi))
	bi.biWidth = int32(width)
	bi.biHeight = -int32(height)
	bi.biPlanes = 1
	bi.biBitCount = 32

	var bits unsafe.Pointer
	hBmp, _, err := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hBmp == 0 || bits == nil {
		t.Fatalf("CreateDIBSection failed: %v", err)
	}
	defer procDeleteObject.Call(hBmp)

	oldBmp, _, _ := procSelectObject.Call(memDC, hBmp)
	defer procSelectObject.Call(memDC, oldBmp)

	whiteBrush, _, _ := procCreateSolidBrush.Call(0x00FFFFFF)
	defer procDeleteObject.Call(whiteBrush)
	rc := struct{ Left, Top, Right, Bottom int32 }{0, 0, int32(width), int32(height)}
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&rc)), whiteBrush)

	face, _ := syscall.UTF16PtrFromString("Segoe UI")
	font, _, _ := procCreateFontW.Call(28, 0, 0, 0, 400, 0, 0, 0, 0, 0, 0, 4, 0, uintptr(unsafe.Pointer(face)))
	if font != 0 {
		oldFont, _, _ := procSelectObject.Call(memDC, font)
		defer procSelectObject.Call(memDC, oldFont)
		defer procDeleteObject.Call(font)
	}
	procSetTextColor.Call(memDC, 0x00000000)
	procSetBkMode.Call(memDC, 1) // TRANSPARENT

	for i, line := range lines {
		u16, _ := syscall.UTF16FromString(line)
		procTextOutW.Call(memDC, 24, uintptr(24+i*42), uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1))
	}
	procGdiFlush.Call()

	src := unsafe.Slice((*byte)(bits), width*height*4)
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(src); i += 4 {
		img.Pix[i+0] = src[i+2]
		img.Pix[i+1] = src[i+1]
		img.Pix[i+2] = src[i+0]
		img.Pix[i+3] = 255
	}
	return img
}

func TestWindowsOCREngine_LiveRecognition(t *testing.T) {
	img := renderTextImage(t, []string{
		"Pixel to Structure",
		"Offline Windows OCR test 2026",
	}, 640, 160)

	engine := NewWindowsOCREngine()
	res, err := engine.Recognize(context.Background(), img, document.OCROptions{
		Language:   "en-US",
		Preprocess: document.DefaultPreprocessOptions(),
	})
	if err != nil {
		t.Fatalf("Windows OCR failed: %v", err)
	}
	t.Logf("OCR output (%dms, %d lines): %q", res.DurationMs, len(res.Lines), res.FullText)
	if !strings.Contains(strings.ToLower(res.FullText), "pixel") {
		t.Fatalf("expected OCR text to contain 'pixel', got %q", res.FullText)
	}
	if !strings.Contains(strings.ToLower(res.FullText), "windows") {
		t.Fatalf("expected OCR text to contain 'windows', got %q", res.FullText)
	}
	if len(res.Lines) == 0 || len(res.Lines[0].Words) == 0 {
		t.Fatalf("expected lines and words with bounding boxes, got %+v", res.Lines)
	}
	for _, line := range res.Lines {
		if line.BBox.IsEmpty() {
			t.Fatalf("line %q has empty bounding box", line.Text)
		}
		if line.BBox.Right() > 640 || line.BBox.Bottom() > 160 {
			t.Fatalf("line %q bbox %+v exceeds image dimensions 640x160", line.Text, line.BBox)
		}
	}
}

func TestWindowsOCREngine_EmptyImage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	engine := NewWindowsOCREngine()
	res, err := engine.Recognize(context.Background(), img, document.OCROptions{
		Language:   "en-US",
		Preprocess: document.DefaultPreprocessOptions(),
	})
	if err != nil {
		t.Fatalf("empty image OCR failed: %v", err)
	}
	if strings.TrimSpace(res.FullText) != "" {
		t.Fatalf("expected empty text for blank image, got %q", res.FullText)
	}
}
