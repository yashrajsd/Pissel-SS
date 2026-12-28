//go:build !windows

package capture

import (
	"context"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// StubCapture returns ErrUnsupportedPlatform on non-Windows operating systems.
type StubCapture struct{}

func NewWin32Capture() *StubCapture { return &StubCapture{} }

func (s *StubCapture) CaptureInteractive(context.Context) (*document.CaptureResult, error) {
	return nil, ErrUnsupportedPlatform
}

func (s *StubCapture) CaptureRegion(context.Context, models.BoundingBox) (*document.CaptureResult, error) {
	return nil, ErrUnsupportedPlatform
}

type HotkeyListener struct{}

func NewHotkeyListener(spec string, _ func()) (*HotkeyListener, error) {
	if _, err := ParseHotkey(spec); err != nil {
		return nil, err
	}
	return &HotkeyListener{}, nil
}

func (*HotkeyListener) Run(context.Context) error { return ErrUnsupportedPlatform }
