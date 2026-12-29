//go:build windows

package settings

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW   = advapi32.NewProc("RegOpenKeyExW")
	procRegCloseKey     = advapi32.NewProc("RegCloseKey")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW = advapi32.NewProc("RegDeleteValueW")
	procRegQueryValueEx = advapi32.NewProc("RegQueryValueExW")
)

const (
	hkcu          = 0x80000001
	keyQueryValue = 0x0001
	keySetValue   = 0x0002
	regSZ         = 1
	runKeyPath    = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName  = "PixelToStructure"
)

// IsAutoStartEnabled checks whether Pixel to Structure is configured to launch at Windows sign-in.
func IsAutoStartEnabled() bool {
	keyPath, _ := syscall.UTF16PtrFromString(runKeyPath)
	valName, _ := syscall.UTF16PtrFromString(runValueName)

	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(hkcu, uintptr(unsafe.Pointer(keyPath)), 0, keyQueryValue, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	var typ, size uint32
	r, _, _ = procRegQueryValueEx.Call(hKey, uintptr(unsafe.Pointer(valName)), 0, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size)))
	return r == 0 && size > 0
}

// SetAutoStart enables or disables launching exePath automatically on Windows sign-in.
func SetAutoStart(enabled bool, exePath string) error {
	keyPath, _ := syscall.UTF16PtrFromString(runKeyPath)
	valName, _ := syscall.UTF16PtrFromString(runValueName)

	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(hkcu, uintptr(unsafe.Pointer(keyPath)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 {
		return fmt.Errorf("open Run registry key failed: error %d", r)
	}
	defer procRegCloseKey.Call(hKey)

	if !enabled {
		r, _, _ = procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valName)))
		if r != 0 && r != 2 { // ERROR_FILE_NOT_FOUND
			return fmt.Errorf("remove autostart registry value failed: error %d", r)
		}
		return nil
	}
	if exePath == "" {
		return fmt.Errorf("executable path is empty")
	}
	quoted := `"` + exePath + `"`
	data, err := syscall.UTF16FromString(quoted)
	if err != nil {
		return err
	}
	sizeBytes := uintptr(len(data) * 2)
	r, _, _ = procRegSetValueExW.Call(hKey, uintptr(unsafe.Pointer(valName)), 0, regSZ, uintptr(unsafe.Pointer(&data[0])), sizeBytes)
	if r != 0 {
		return fmt.Errorf("set autostart registry value failed: error %d", r)
	}
	return nil
}
