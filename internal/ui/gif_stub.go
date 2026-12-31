//go:build !windows

package ui

import "github.com/yashrajsd/pissel/pkg/models"

func (desktopWindow) minimize() {}
func gifIndicator(models.BoundingBox, int) (func(int) bool, func()) {
	return func(int) bool { return true }, func() {}
}
