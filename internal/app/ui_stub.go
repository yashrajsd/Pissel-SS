//go:build !windows

package app

import (
	"context"
	"errors"
)

var errUIUnsupported = errors.New("Windows tray UI is only supported on Windows")

type TrayApp struct{ service *Service }

func NewTrayApp(service *Service) *TrayApp {
	t := &TrayApp{service: service}
	service.SetNotifier(t)
	return t
}

func (*TrayApp) SetOpenUIFunc(func())      {}
func (*TrayApp) Run(context.Context) error { return errUIUnsupported }
func (*TrayApp) Notify(string, string)     {}

func ShowResultWindow(context.Context, *Service, *CaptureRecord, func()) error {
	return errUIUnsupported
}

func (*TrayApp) RequestDebug() bool { return false }
