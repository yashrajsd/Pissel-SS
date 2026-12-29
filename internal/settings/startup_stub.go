//go:build !windows

package settings

import "errors"

func IsAutoStartEnabled() bool { return false }

func SetAutoStart(bool, string) error {
	return errors.New("Windows autostart is only supported on Windows")
}
