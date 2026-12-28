package capture

import "errors"

var (
	// ErrCaptureCancelled is returned when the user aborts region selection (e.g. Escape).
	ErrCaptureCancelled = errors.New("screen capture cancelled by user")
	// ErrEmptySelection is returned when the selected rectangle has zero or tiny area.
	ErrEmptySelection = errors.New("selected screen region is empty")
	// ErrUnsupportedPlatform is returned on non-Windows platforms.
	ErrUnsupportedPlatform = errors.New("screen capture is only supported on Windows")
)
