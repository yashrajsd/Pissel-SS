//go:build !windows

package ui

import "errors"

func OpenDesktopWindow(string) error {
	return errors.New("native Edge app window launcher is only supported on Windows")
}

func showSaveDialog(string, string, string) string { return "" }
