//go:build !windows

package app

import (
	"context"
	"errors"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/notebook"
)

var errUIUnsupported = errors.New("Windows tray UI is only supported on Windows")

type TrayApp struct{ service *Service }

func NewTrayApp(service *Service) *TrayApp {
	t := &TrayApp{service: service}
	service.SetNotifier(t)
	return t
}

func (*TrayApp) SetOpenUIFunc(func(string)) {}
func (*TrayApp) Run(context.Context) error  { return errUIUnsupported }
func (*TrayApp) Notify(string, string)      {}

func ShowResultWindow(context.Context, *Service, *CaptureRecord, func()) error {
	return errUIUnsupported
}

func (*TrayApp) RequestTranslate() bool { return false }
func (*TrayApp) RequestStudy() bool     { return false }
func (*TrayApp) RequestGuide() bool     { return false }
func (*TrayApp) RequestDebug() bool     { return false }
func (*TrayApp) RequestExplain() bool   { return false }

func chooseInput(ctx context.Context, res *document.CaptureResult, cfg Config, title string) (string, error) {
	if cfg.CaptureInput == inputImage || cfg.CaptureInput == inputOCR {
		return cfg.CaptureInput, nil
	}
	return "", errUIUnsupported
}

func (s *Service) reviewOCR(ctx context.Context, res *document.CaptureResult, cfg Config) (string, error) {
	return "", errUIUnsupported
}

func chooseNotebook(context.Context, *document.CaptureResult, Config, []notebook.Book, string, bool) (string, string, error) {
	return "", "", errUIUnsupported
}
