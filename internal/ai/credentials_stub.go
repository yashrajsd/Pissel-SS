//go:build !windows

package ai

import "errors"

func SaveVisionKey(string, string, bool) error {
	return errors.New("requires Windows Credential Manager")
}
func VisionKey(string) (string, error) { return "", errors.New("requires Windows Credential Manager") }
