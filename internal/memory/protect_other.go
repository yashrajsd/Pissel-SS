//go:build !windows

package memory

import "errors"

func transform([]byte, bool) ([]byte, error) {
	return nil, errors.New("Windows account encryption required")
}
