//go:build !windows

package ui

type desktopWindow struct{}

func (desktopWindow) focus() bool    { return false }
func (*desktopWindow) attach(string) {}
