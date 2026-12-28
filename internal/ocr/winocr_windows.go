//go:build windows

package ocr

import (
	"context"
	"fmt"
	"image"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

var (
	combase                    = syscall.NewLazyDLL("combase.dll")
	procRoInitialize           = combase.NewProc("RoInitialize")
	procRoUninitialize         = combase.NewProc("RoUninitialize")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString    = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combase.NewProc("WindowsDeleteString")
	procWindowsGetStringRawBuf = combase.NewProc("WindowsGetStringRawBuffer")
)

const (
	roInitMultithreaded = 1
	sOK                 = 0
	sFalse              = 1
	rpcEChangedMode     = 0x80010106

	bitmapPixelFormatBgra8 = 87
	asyncStatusStarted     = 0
	asyncStatusCompleted   = 1
	asyncStatusCanceled    = 2
	asyncStatusError       = 3
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	iidIOcrEngineStatics = guid{0x5BFFA85A, 0x3384, 0x3540, [8]byte{0x99, 0x40, 0x69, 0x91, 0x20, 0xD4, 0x28, 0xA8}}
	iidILanguageFactory  = guid{0x9B0252AC, 0x0C27, 0x44F8, [8]byte{0xB7, 0x92, 0x97, 0x93, 0xFB, 0x66, 0xC6, 0x3E}}
	iidISoftwareBmpStat  = guid{0xDF0385DB, 0x672F, 0x4A9D, [8]byte{0x80, 0x6E, 0xC2, 0x44, 0x2F, 0x34, 0x3E, 0x86}}
	iidIBufferFactory    = guid{0x71AF914D, 0xC10F, 0x484B, [8]byte{0xBC, 0x50, 0x14, 0xBC, 0x62, 0x3B, 0x3A, 0x27}}
	iidIBufferByteAccess = guid{0x905A0FEF, 0xBC53, 0x11DF, [8]byte{0x8C, 0x49, 0x00, 0x1E, 0x4F, 0xC6, 0x86, 0xDA}}
	iidIAsyncInfo        = guid{0x00000036, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIClosable         = guid{0x30D5A829, 0x7FA4, 0x4026, [8]byte{0x83, 0xBB, 0xD7, 0x5B, 0xAE, 0x4E, 0xA9, 0x9E}}
)

type rectF struct {
	X      float32
	Y      float32
	Width  float32
	Height float32
}

// WindowsOCREngine invokes Windows.Media.Ocr offline directly in-process via
// combase.dll WinRT COM vtables (zero CGO, zero subprocesses, zero temp files).
type WindowsOCREngine struct{}

// NewWindowsOCREngine returns the native offline Windows.Media.Ocr engine.
func NewWindowsOCREngine() *WindowsOCREngine { return &WindowsOCREngine{} }

// Ensure WindowsOCREngine satisfies document.OCREngine.
var _ document.OCREngine = (*WindowsOCREngine)(nil)

func (e *WindowsOCREngine) Name() string { return "windows.media.ocr" }

// Recognize runs offline Windows OCR on img and returns lines, words, and boxes
// in the original image's coordinate space.
func (e *WindowsOCREngine) Recognize(ctx context.Context, img image.Image, opts document.OCROptions) (*models.OCRResult, error) {
	if img == nil {
		return nil, fmt.Errorf("ocr input image is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	start := time.Now()
	origBounds := img.Bounds()
	origW, origH := origBounds.Dx(), origBounds.Dy()
	if origW <= 0 || origH <= 0 {
		return &models.OCRResult{
			Engine:      e.Name(),
			Language:    opts.Language,
			ImageWidth:  origW,
			ImageHeight: origH,
			DurationMs:  time.Since(start).Milliseconds(),
		}, nil
	}

	pre := Preprocess(img, opts.Preprocess)
	procImg := pre.Image
	scaleX, scaleY := pre.ScaleX, pre.ScaleY

	// Run WinRT calls on a locked OS thread with MTA apartment initialization.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procRoInitialize.Call(roInitMultithreaded)
	hrCode := uint32(hr)
	if hrCode == sOK || hrCode == sFalse {
		defer procRoUninitialize.Call()
	} else if hrCode != rpcEChangedMode {
		return nil, fmt.Errorf("RoInitialize failed: 0x%08x", hrCode)
	}

	ocrStatics, err := getActivationFactory("Windows.Media.Ocr.OcrEngine", &iidIOcrEngineStatics)
	if err != nil {
		return nil, fmt.Errorf("get OcrEngine statics: %w", err)
	}
	defer comRelease(ocrStatics)

	var maxDim uint32
	if hr := callVTable(ocrStatics, 6, uintptr(unsafe.Pointer(&maxDim))); hr != sOK {
		maxDim = 4096
	}
	if maxDim > 0 {
		var dx, dy float64
		procImg, dx, dy = DownscaleToMaxDimension(procImg, int(maxDim))
		scaleX *= dx
		scaleY *= dy
	}

	engine, usedLang, err := createOcrEngine(ocrStatics, opts.Language)
	if err != nil {
		return nil, err
	}
	defer comRelease(engine)

	bmp, err := createSoftwareBitmapFromNRGBA(procImg)
	if err != nil {
		return nil, fmt.Errorf("create SoftwareBitmap: %w", err)
	}
	defer closeAndRelease(bmp)

	var asyncOp uintptr
	if hr := callVTable(engine, 6, bmp, uintptr(unsafe.Pointer(&asyncOp))); hr != sOK || asyncOp == 0 {
		return nil, fmt.Errorf("OcrEngine.RecognizeAsync failed: 0x%08x", hr)
	}
	defer comRelease(asyncOp)

	if err := waitAsyncOperation(ctx, asyncOp); err != nil {
		return nil, err
	}

	var ocrResult uintptr
	if hr := callVTable(asyncOp, 8, uintptr(unsafe.Pointer(&ocrResult))); hr != sOK || ocrResult == 0 {
		return nil, fmt.Errorf("IAsyncOperation.GetResults failed: 0x%08x", hr)
	}
	defer comRelease(ocrResult)

	res, err := extractOCRResult(ocrResult, e.Name(), usedLang)
	if err != nil {
		return nil, err
	}

	RescaleOCRResult(res, origW, origH, scaleX, scaleY)
	res.DurationMs = time.Since(start).Milliseconds()
	return NormalizeResult(res), nil
}

func createOcrEngine(ocrStatics uintptr, langTag string) (uintptr, string, error) {
	if langTag != "" {
		langFactory, err := getActivationFactory("Windows.Globalization.Language", &iidILanguageFactory)
		if err == nil {
			defer comRelease(langFactory)
			hTag, err := createHString(langTag)
			if err == nil {
				defer deleteHString(hTag)
				var lang uintptr
				if callVTable(langFactory, 6, hTag, uintptr(unsafe.Pointer(&lang))) == sOK && lang != 0 {
					defer comRelease(lang)
					var engine uintptr
					hr := callVTable(ocrStatics, 9, lang, uintptr(unsafe.Pointer(&engine)))
					if hr == sOK && engine != 0 {
						return engine, langTag, nil
					}
				}
			}
		}
		return 0, "", fmt.Errorf("requested OCR language %q is not installed or supported", langTag)
	}

	var engine uintptr
	hr := callVTable(ocrStatics, 10, uintptr(unsafe.Pointer(&engine)))
	if hr != sOK || engine == 0 {
		return 0, "", fmt.Errorf("TryCreateFromUserProfileLanguages failed (0x%08x); verify Windows OCR language packs are installed", hr)
	}
	return engine, "user-default", nil
}

func createSoftwareBitmapFromNRGBA(img *image.NRGBA) (uintptr, error) {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	byteLen := uint32(w * h * 4)

	bufFactory, err := getActivationFactory("Windows.Storage.Streams.Buffer", &iidIBufferFactory)
	if err != nil {
		return 0, fmt.Errorf("get Buffer factory: %w", err)
	}
	defer comRelease(bufFactory)

	var buf uintptr
	if hr := callVTable(bufFactory, 6, uintptr(byteLen), uintptr(unsafe.Pointer(&buf))); hr != sOK || buf == 0 {
		return 0, fmt.Errorf("IBufferFactory.Create failed: 0x%08x", hr)
	}
	defer comRelease(buf)

	byteAccess, err := queryInterface(buf, &iidIBufferByteAccess)
	if err != nil {
		return 0, fmt.Errorf("QI IBufferByteAccess: %w", err)
	}
	defer comRelease(byteAccess)

	var rawPtr unsafe.Pointer
	if hr := callVTable(byteAccess, 3, uintptr(unsafe.Pointer(&rawPtr))); hr != sOK || rawPtr == nil {
		return 0, fmt.Errorf("IBufferByteAccess.Buffer failed: 0x%08x", hr)
	}

	dst := unsafe.Slice((*byte)(rawPtr), int(byteLen))
	// Convert NRGBA -> BGRA with opaque alpha for optimal OCR accuracy.
	for y := 0; y < h; y++ {
		srcRow := y * img.Stride
		dstRow := y * w * 4
		for x := 0; x < w; x++ {
			si := srcRow + x*4
			di := dstRow + x*4
			dst[di+0] = img.Pix[si+2] // B
			dst[di+1] = img.Pix[si+1] // G
			dst[di+2] = img.Pix[si+0] // R
			dst[di+3] = 255           // A
		}
	}

	// IBuffer.put_Length (slot 8)
	if hr := callVTable(buf, 8, uintptr(byteLen)); hr != sOK {
		return 0, fmt.Errorf("IBuffer.put_Length failed: 0x%08x", hr)
	}

	bmpStatics, err := getActivationFactory("Windows.Graphics.Imaging.SoftwareBitmap", &iidISoftwareBmpStat)
	if err != nil {
		return 0, fmt.Errorf("get SoftwareBitmap statics: %w", err)
	}
	defer comRelease(bmpStatics)

	var bmp uintptr
	// ISoftwareBitmapStatics.CreateCopyFromBuffer(IBuffer, BitmapPixelFormat, int32 width, int32 height, SoftwareBitmap**)
	hr := callVTable(bmpStatics, 9, buf, bitmapPixelFormatBgra8, uintptr(int32(w)), uintptr(int32(h)), uintptr(unsafe.Pointer(&bmp)))
	if hr != sOK || bmp == 0 {
		return 0, fmt.Errorf("CreateCopyFromBuffer failed: 0x%08x", hr)
	}
	return bmp, nil
}

func waitAsyncOperation(ctx context.Context, asyncOp uintptr) error {
	info, err := queryInterface(asyncOp, &iidIAsyncInfo)
	if err != nil {
		return fmt.Errorf("QI IAsyncInfo: %w", err)
	}
	defer comRelease(info)

	for {
		var status int32
		if hr := callVTable(info, 7, uintptr(unsafe.Pointer(&status))); hr != sOK {
			return fmt.Errorf("IAsyncInfo.get_Status failed: 0x%08x", hr)
		}
		switch status {
		case asyncStatusCompleted:
			return nil
		case asyncStatusCanceled:
			return context.Canceled
		case asyncStatusError:
			var errCode int32
			_ = callVTable(info, 8, uintptr(unsafe.Pointer(&errCode)))
			return fmt.Errorf("OCR async operation failed: 0x%08x", uint32(errCode))
		}
		select {
		case <-ctx.Done():
			_ = callVTable(info, 9) // Cancel
			return ctx.Err()
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func extractOCRResult(ocrResult uintptr, engineName, lang string) (*models.OCRResult, error) {
	var hFull uintptr
	var fullText string
	if callVTable(ocrResult, 8, uintptr(unsafe.Pointer(&hFull))) == sOK && hFull != 0 {
		fullText = hstringToString(hFull)
		deleteHString(hFull)
	}

	var linesView uintptr
	if hr := callVTable(ocrResult, 6, uintptr(unsafe.Pointer(&linesView))); hr != sOK || linesView == 0 {
		return nil, fmt.Errorf("IOcrResult.get_Lines failed: 0x%08x", hr)
	}
	defer comRelease(linesView)

	var lineCount uint32
	if hr := callVTable(linesView, 7, uintptr(unsafe.Pointer(&lineCount))); hr != sOK {
		return nil, fmt.Errorf("lines get_Size failed: 0x%08x", hr)
	}

	res := &models.OCRResult{
		Engine:   engineName,
		Language: lang,
		FullText: fullText,
		Lines:    make([]models.OCRLine, 0, lineCount),
		// Windows.Media.Ocr does not expose per-word confidence scores.
		Confidence: 0,
	}

	for i := uint32(0); i < lineCount; i++ {
		var lineObj uintptr
		if callVTable(linesView, 6, uintptr(i), uintptr(unsafe.Pointer(&lineObj))) != sOK || lineObj == 0 {
			continue
		}
		ocrLine := extractOCRLine(lineObj)
		comRelease(lineObj)
		if ocrLine.Text != "" || len(ocrLine.Words) > 0 {
			res.Lines = append(res.Lines, ocrLine)
		}
	}

	return res, nil
}

func extractOCRLine(lineObj uintptr) models.OCRLine {
	var hText uintptr
	var lineText string
	if callVTable(lineObj, 7, uintptr(unsafe.Pointer(&hText))) == sOK && hText != 0 {
		lineText = hstringToString(hText)
		deleteHString(hText)
	}

	line := models.OCRLine{Text: lineText}
	var wordsView uintptr
	if callVTable(lineObj, 6, uintptr(unsafe.Pointer(&wordsView))) != sOK || wordsView == 0 {
		return line
	}
	defer comRelease(wordsView)

	var wordCount uint32
	if callVTable(wordsView, 7, uintptr(unsafe.Pointer(&wordCount))) != sOK {
		return line
	}

	var boxes []models.BoundingBox
	line.Words = make([]models.OCRWord, 0, wordCount)
	for j := uint32(0); j < wordCount; j++ {
		var wordObj uintptr
		if callVTable(wordsView, 6, uintptr(j), uintptr(unsafe.Pointer(&wordObj))) != sOK || wordObj == 0 {
			continue
		}
		var hWord uintptr
		var wordText string
		if callVTable(wordObj, 7, uintptr(unsafe.Pointer(&hWord))) == sOK && hWord != 0 {
			wordText = hstringToString(hWord)
			deleteHString(hWord)
		}
		var r rectF
		_ = callVTable(wordObj, 6, uintptr(unsafe.Pointer(&r)))
		comRelease(wordObj)

		box := models.BoundingBox{
			X:      int(r.X + 0.5),
			Y:      int(r.Y + 0.5),
			Width:  int(r.Width + 0.5),
			Height: int(r.Height + 0.5),
		}
		if !box.IsEmpty() {
			boxes = append(boxes, box)
		}
		line.Words = append(line.Words, models.OCRWord{
			Text:       wordText,
			BBox:       box,
			Confidence: 0,
		})
	}
	if len(boxes) > 0 {
		line.BBox = models.UnionBoxes(boxes)
	}
	return line
}

func getActivationFactory(className string, iid *guid) (uintptr, error) {
	hClass, err := createHString(className)
	if err != nil {
		return 0, err
	}
	defer deleteHString(hClass)

	var factory uintptr
	hr, _, _ := procRoGetActivationFactory.Call(hClass, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&factory)))
	if uint32(hr) != sOK || factory == 0 {
		return 0, fmt.Errorf("RoGetActivationFactory(%q) failed: 0x%08x", className, uint32(hr))
	}
	return factory, nil
}

func queryInterface(obj uintptr, iid *guid) (uintptr, error) {
	var out uintptr
	hr := callVTable(obj, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	if hr != sOK || out == 0 {
		return 0, fmt.Errorf("QueryInterface failed: 0x%08x", hr)
	}
	return out, nil
}

func comRelease(obj uintptr) {
	if obj != 0 {
		_ = callVTable(obj, 2)
	}
}

func closeAndRelease(obj uintptr) {
	if obj == 0 {
		return
	}
	if closable, err := queryInterface(obj, &iidIClosable); err == nil {
		_ = callVTable(closable, 6)
		comRelease(closable)
	}
	comRelease(obj)
}

// Note: COM object pointers are owned by Windows native memory, not the Go heap.
// Using go:uintptrescapes keeps pointer arithmetic compliant with go vet.

type comVTable struct {
	fn [32]uintptr
}

type comIface struct {
	vtbl *comVTable
}

func callVTable(obj uintptr, slot int, args ...uintptr) uint32 {
	iface := *(**comIface)(unsafe.Pointer(&obj))
	fn := iface.vtbl.fn[slot]
	callArgs := make([]uintptr, 1+len(args))
	callArgs[0] = obj
	copy(callArgs[1:], args)
	hr, _, _ := syscall.SyscallN(fn, callArgs...)
	return uint32(hr)
}

func createHString(s string) (uintptr, error) {
	u16 := utf16.Encode([]rune(s))
	if len(u16) == 0 {
		return 0, nil
	}
	var h uintptr
	hr, _, _ := procWindowsCreateString.Call(
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)),
		uintptr(unsafe.Pointer(&h)),
	)
	if uint32(hr) != sOK {
		return 0, fmt.Errorf("WindowsCreateString failed: 0x%08x", uint32(hr))
	}
	return h, nil
}

func deleteHString(h uintptr) {
	if h != 0 {
		procWindowsDeleteString.Call(h)
	}
}

func hstringToString(h uintptr) string {
	if h == 0 {
		return ""
	}
	var length uint32
	rawPtr, _, _ := procWindowsGetStringRawBuf.Call(h, uintptr(unsafe.Pointer(&length)))
	if rawPtr == 0 || length == 0 {
		return ""
	}
	u16 := *(*[]uint16)(unsafe.Pointer(&struct {
		data uintptr
		len  int
		cap  int
	}{rawPtr, int(length), int(length)}))
	return string(utf16.Decode(u16))
}
