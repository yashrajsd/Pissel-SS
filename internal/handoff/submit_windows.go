package handoff

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var getProcessImage = kernel.NewProc("QueryFullProcessImageNameW")

func processName(pid uint32) string {
	h, err := syscall.OpenProcess(0x1000, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	var buf [1024]uint16
	n := uint32(len(buf))
	ok, _, _ := getProcessImage.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if ok == 0 {
		return ""
	}
	return filepath.Base(syscall.UTF16ToString(buf[:n]))
}

//go:embed chat.ps1
var chatScript string

func powershellPath() string {
	var buf [512]uint16
	n, _, _ := kernel.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		return ""
	}
	return filepath.Join(syscall.UTF16ToString(buf[:n]), "WindowsPowerShell", "v1.0", "powershell.exe")
}

func submit(ctx context.Context, d Destination, text string) error {
	if d.Assistant == "" || assistantFor(processName(d.pid)) != d.Assistant {
		return errChanged
	}
	Activate(d.ID)
	return automate(ctx, d, text)
}

func automate(ctx context.Context, d Destination, text string) error {
	// Prompt and title are data on stdin, never interpolated into script or argv.
	body, err := json.Marshal(map[string]any{"window": d.handle, "pid": d.pid, "title": d.Title, "prompt": text})
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, powershellPath(), "-NoLogo", "-NoProfile", "-NonInteractive", "-STA", "-Command", chatScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdin = bytes.NewReader(body)
	out, err := cmd.Output()
	if err == nil {
		switch strings.TrimSpace(string(out)) {
		case "submitted":
			return nil
		case "changed":
			return errChanged
		case "draft":
			return errors.New("Existing draft. Clear it before sending.")
		case "input":
			return errors.New("Show one accessible chat input in that window.")
		case "pending":
			return errors.New("Chat did not clear. Check the draft before retrying.")
		case "inactive":
			return errors.New("Bring the selected chat to the front and retry.")
		case "focus":
			return errors.New("Window lost focus. Check the chat draft.")
		case "mismatch":
			return errors.New("Editor changed the prompt. Check the draft before sending.")
		case "filled":
			return errors.New("Check the chat draft. Send was not clicked.")
		}
	}
	return errors.New("Delivery unconfirmed. Check the chat before retrying.")
}
