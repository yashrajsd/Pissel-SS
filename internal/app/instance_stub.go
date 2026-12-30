//go:build !windows

package app

func AcquireDesktop(bool) (func(), error) { return func() {}, nil }
