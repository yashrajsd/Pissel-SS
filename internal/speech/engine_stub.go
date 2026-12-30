//go:build !windows

package speech

import (
	"context"
	"errors"
)

func GPUInstalled() bool                           { return false }
func Voices() ([]Voice, error)                     { return nil, errors.New("read aloud requires Windows") }
func speak(context.Context, Source, Options) error { _, err := Voices(); return err }

func ReleaseGPU() {}

func WarmGPU(context.Context, int) error { return nil }
