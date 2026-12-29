//go:build windows

package ocr

import (
	"os/exec"
	"syscall"
)

func hideWindowIfSupported(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
