//go:build windows

package ocr

import (
	"runtime"

	"syscall"

	"unsafe"
)

var (
	kernel32Hardware         = syscall.NewLazyDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32Hardware.NewProc("GlobalMemoryStatusEx")
)

type memoryStatusEx struct {
	dwLength                uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
}

// DetectHardware inspects CPU, RAM, and DirectX 12 hardware adapters safely.
// Never panics or fails if GPU drivers or tools are missing.
func DetectHardware() HardwareInfo {
	info := HardwareInfo{
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		LogicalCPUs: runtime.NumCPU(),
		GPUNotes:    "No compatible GPU runtime detected; CPU inference will be used.",
	}

	var ms memoryStatusEx
	ms.dwLength = uint32(unsafe.Sizeof(ms))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms))); r != 0 {
		info.TotalRAMMB = int64(ms.ullTotalPhys / (1024 * 1024))
		info.AvailableRAMMB = int64(ms.ullAvailPhys / (1024 * 1024))
	}

	// DirectML device IDs use IDXGIFactory::EnumAdapters order. Prefer the
	// hardware adapter with the most dedicated VRAM on hybrid laptops.
	create := syscall.NewLazyDLL("dxgi.dll").NewProc("CreateDXGIFactory1")
	check := syscall.NewLazyDLL("d3d12.dll").NewProc("D3D12CreateDevice")
	if create.Find() != nil || check.Find() != nil {
		return info
	}
	factoryIID := syscall.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	deviceIID := syscall.GUID{Data1: 0x189819f1, Data2: 0x1db6, Data3: 0x4b57, Data4: [8]byte{0xbe, 0x54, 0x18, 0x21, 0x33, 0x9b, 0x85, 0xf7}}
	var factory *dxgiObject
	if hr, _, _ := create.Call(uintptr(unsafe.Pointer(&factoryIID)), uintptr(unsafe.Pointer(&factory))); int32(hr) < 0 || factory == nil {
		return info
	}
	defer factory.release()
	for i := 0; i < 32; i++ {
		var adapter *dxgiObject
		hr, _, _ := syscall.SyscallN(factory.table[12], uintptr(unsafe.Pointer(factory)), uintptr(i), uintptr(unsafe.Pointer(&adapter)))
		if int32(hr) < 0 || adapter == nil {
			break
		}
		var desc struct {
			Name                                [128]uint16
			Vendor, Device, Subsystem, Revision uint32
			Video, System, Shared               uintptr
			Luid                                [2]uint32
			Flags                               uint32
		}
		hr, _, _ = syscall.SyscallN(adapter.table[10], uintptr(unsafe.Pointer(adapter)), uintptr(unsafe.Pointer(&desc)))
		if int32(hr) >= 0 && desc.Flags&2 == 0 {
			// A nil output pointer checks feature support without allocating a device.
			hr, _, _ = check.Call(uintptr(unsafe.Pointer(adapter)), 0xb000, uintptr(unsafe.Pointer(&deviceIID)), 0)
			mb := int64(desc.Video >> 20)
			if int32(hr) >= 0 && (!info.GPUCompatible || mb > info.GPUMemoryMB) {
				info.GPUDetected = true
				info.GPUCompatible = true
				info.GPUIndex = i
				info.GPUName = syscall.UTF16ToString(desc.Name[:])
				info.GPUMemoryMB = mb
				info.GPUVendor = map[uint32]string{0x10de: "NVIDIA", 0x1002: "AMD", 0x8086: "Intel"}[desc.Vendor]
				info.GPUNotes = "DirectX 12 adapter available. DirectML is verified when the model loads."
			}
		}
		adapter.release()
	}
	return info
}

type dxgiObject struct{ table *[13]uintptr }

func (x *dxgiObject) release() { syscall.SyscallN(x.table[2], uintptr(unsafe.Pointer(x))) }
