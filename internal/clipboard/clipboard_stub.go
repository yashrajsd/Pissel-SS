//go:build !windows

package clipboard

import (
	"errors"

	"github.com/yashrajsd/pissel/internal/document"
)

var ErrUnsupportedPlatform = errors.New("clipboard integration is only supported on Windows")

type WindowsClipboard struct{}

func NewWindowsClipboard() *WindowsClipboard { return &WindowsClipboard{} }

var _ document.ClipboardService = (*WindowsClipboard)(nil)

func (*WindowsClipboard) CopyText(string) error { return ErrUnsupportedPlatform }
