//go:build windows

package capture

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"github.com/yashrajsd/pissel/pkg/models"
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	gdi32                = syscall.NewLazyDLL("gdi32.dll")
	shcore               = syscall.NewLazyDLL("shcore.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procSetDPIAwareness  = shcore.NewProc("SetProcessDpiAwareness")
	procSetDPIAwareCtx   = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetDPIAware      = user32.NewProc("SetProcessDPIAware")
	procMonitorFromPoint = user32.NewProc("MonitorFromPoint")
	procGetDpiForMonitor = shcore.NewProc("GetDpiForMonitor")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

const (
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
	dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3)
	processPerMonitorDPIAware            = 2
	monitorDefaultToNearest              = 2
	mdtEffectiveDPI                      = 0
)

var dpiInitOnce sync.Once

// EnablePerMonitorDPI enables per-monitor DPI awareness (v2 when available)
// so screen coordinates and captures match physical pixels across monitors.
func EnablePerMonitorDPI() {
	dpiInitOnce.Do(func() {
		if procSetDPIAwareCtx.Find() == nil {
			r, _, _ := procSetDPIAwareCtx.Call(dpiAwarenessContextPerMonitorAwareV2)
			if r != 0 {
				return
			}
		}
		if procSetDPIAwareness.Find() == nil {
			r, _, _ := procSetDPIAwareness.Call(uintptr(processPerMonitorDPIAware))
			if r == 0 {
				return
			}
		}
		if procSetDPIAware.Find() == nil {
			_, _, _ = procSetDPIAware.Call()
		}
	})
}

// GetVirtualScreenBounds returns the bounding box covering all attached monitors,
// including monitors with negative X or Y coordinates.
func GetVirtualScreenBounds() models.BoundingBox {
	EnablePerMonitorDPI()
	vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)

	return models.BoundingBox{
		X:      int(int32(vx)),
		Y:      int(int32(vy)),
		Width:  int(int32(vw)),
		Height: int(int32(vh)),
	}
}

type winPoint struct {
	X int32
	Y int32
}

// GetDPIScaleForPoint returns the effective DPI scale factor (e.g. 1.0, 1.25, 1.5, 2.0)
// for the monitor containing (x, y).
func GetDPIScaleForPoint(x, y int) float64 {
	if procMonitorFromPoint.Find() != nil || procGetDpiForMonitor.Find() != nil {
		return 1.0
	}
	// On x64 Windows, POINT (two int32s = 8 bytes) is passed packed in a single register.
	packed := uintptr(uint32(int32(x))) | (uintptr(uint32(int32(y))) << 32)
	hMon, _, _ := procMonitorFromPoint.Call(packed, monitorDefaultToNearest)
	if hMon == 0 {
		return 1.0
	}
	var dpiX, dpiY uint32
	hr, _, _ := procGetDpiForMonitor.Call(
		hMon,
		mdtEffectiveDPI,
		uintptr(unsafe.Pointer(&dpiX)),
		uintptr(unsafe.Pointer(&dpiY)),
	)
	if hr != 0 || dpiX == 0 {
		return 1.0
	}
	return float64(dpiX) / 96.0
}

func getModuleHandle() (uintptr, error) {
	h, _, err := procGetModuleHandleW.Call(0)
	if h == 0 {
		return 0, fmt.Errorf("GetModuleHandleW failed: %w", err)
	}
	return h, nil
}
