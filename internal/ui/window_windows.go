//go:build windows

package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	comdlg32            = syscall.NewLazyDLL("comdlg32.dll")
	procGetSaveFileName = comdlg32.NewProc("GetSaveFileNameW")
)

const (
	ofnOverwritePrompt = 0x00000002
	ofnPathMustExist   = 0x00000800
)

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        unsafe.Pointer
	dwReserved        uint32
	flagsEx           uint32
}

// OpenDesktopWindow launches the light-themed UI in a dedicated frameless-style
// Microsoft Edge WebView2 app window (no address bar, no browser tabs).
// Falls back to the system default browser if Edge is not installed.
func OpenDesktopWindow(url string) error {
	edgePaths := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		edgePaths = append(edgePaths, filepath.Join(local, "Microsoft", "Edge", "Application", "msedge.exe"))
	}
	for _, p := range edgePaths {
		if _, err := os.Stat(p); err == nil {
			profileDir := filepath.Join(os.TempDir(), "PixelToStructure-WebView")
			if local := os.Getenv("LOCALAPPDATA"); local != "" {
				profileDir = filepath.Join(local, "PixelToStructure", "webview")
			}
			_ = os.MkdirAll(profileDir, 0o700)
			cmd := exec.Command(p,
				"--app="+url,
				"--window-size=1160,730",
				"--user-data-dir="+profileDir,
				"--disable-features=msEdgeSidebarV2",
				"--no-first-run",
				"--no-default-browser-check",
			)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			if err := cmd.Start(); err != nil {
				return err
			}
			go cmd.Wait()
			return nil
		}
	}

	// Fallback: open in default browser.
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func showSaveDialog(filter, defExt, defaultName string) string {
	buf := make([]uint16, 260)
	defU16, _ := syscall.UTF16FromString(defaultName)
	copy(buf, defU16)

	filterU16 := syscall.StringToUTF16(filter)
	extU16, _ := syscall.UTF16PtrFromString(defExt)
	titleU16, _ := syscall.UTF16PtrFromString(fmt.Sprintf("Save %s Export", defExt))

	ofn := openFileNameW{
		lStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		lpstrFilter: &filterU16[0],
		lpstrFile:   &buf[0],
		nMaxFile:    uint32(len(buf)),
		lpstrTitle:  titleU16,
		flags:       ofnOverwritePrompt | ofnPathMustExist,
		lpstrDefExt: extU16,
	}
	ok, _, _ := procGetSaveFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}
