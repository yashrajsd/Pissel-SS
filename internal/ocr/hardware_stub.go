//go:build !windows

package ocr

import "runtime"

func DetectHardware() HardwareInfo {
	return HardwareInfo{
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		LogicalCPUs: runtime.NumCPU(),
		GPUNotes:    "Hardware GPU detection is only implemented on Windows.",
	}
}
