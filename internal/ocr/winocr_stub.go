//go:build !windows

package ocr

import (
	"context"
	"errors"
	"image"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// ErrUnsupportedPlatform is returned when native Windows OCR is invoked outside Windows.
var ErrUnsupportedPlatform = errors.New("Windows.Media.Ocr is only supported on Windows")

type WindowsOCREngine struct{}

func NewWindowsOCREngine() *WindowsOCREngine { return &WindowsOCREngine{} }

func (e *WindowsOCREngine) Name() string { return "windows.media.ocr" }

func (e *WindowsOCREngine) Recognize(context.Context, image.Image, document.OCROptions) (*models.OCRResult, error) {
	return nil, ErrUnsupportedPlatform
}
