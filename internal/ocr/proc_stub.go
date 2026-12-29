//go:build !windows

package ocr

import "os/exec"

func hideWindowIfSupported(*exec.Cmd) {}
