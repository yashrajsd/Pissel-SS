package ocr

import (
	"context"
	"image"
	"runtime"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// WindowsAdapter wraps the existing WindowsOCREngine without modifying it.
type WindowsAdapter struct {
	inner *WindowsOCREngine
}

func newWindowsAdapter(cfg EngineConfig, hw HardwareInfo) (ManagedEngine, error) {
	return &WindowsAdapter{inner: NewWindowsOCREngine()}, nil
}

func describeWindowsOCR(cfg EngineConfig, hw HardwareInfo) EngineDescriptor {
	installed := runtime.GOOS == "windows"
	state := InstallReady
	status := "Native Windows engine ready (no download required)"
	reason := ""
	if !installed {
		state = InstallUnavailable
		status = "Only available on Windows 10/11"
		reason = status
	}
	return EngineDescriptor{
		ID:                 EngineWindowsOCR,
		Name:               "Windows OCR",
		Version:            "WinRT Windows.Media.Ocr",
		Description:        "Native offline Windows OCR built directly into Windows 10 and 11. Zero model download, very low memory overhead, and instant startup.",
		Positioning:        "Fast & Lightweight (Default)",
		Recommended:        true,
		Optional:           false,
		SupportsCPU:        true,
		SupportsGPU:        false,
		GPUAvailable:       false,
		ConfidenceReported: false,
		DependencyKind:     "native",
		DependencyBadge:    "Native – No installation required",
		DependencyNote:     "Built directly into Windows 10 and 11. Zero downloads or Python required.",
		DiskStorageMB:      "0 MB (built into Windows)",
		RuntimeRAMMB:       "~20–60 MB",
		Profiles:           []EngineProfile{ProfileLightweight, ProfileBalanced},
		SupportedLanguages: []string{"", "en-US", "ru", "zh-Hans-CN", "zh-Hant-TW"},
		InstalledLanguages: []string{"user-default"},
		InstallState:       state,
		RuntimeState:       state,
		ModelsDownloaded:   installed,
		RuntimeReady:       installed,
		RuntimeVersion:     "WinRT Windows.Media.Ocr",
		ModelStatus:        status,
		CanInstall:         false,
		CanUninstall:       false,
		CanTest:            installed,
		TestDisabledReason: reason,
	}
}

func (a *WindowsAdapter) ID() EngineID    { return EngineWindowsOCR }
func (a *WindowsAdapter) Name() string    { return a.inner.Name() }
func (a *WindowsAdapter) Version() string { return "WinRT" }
func (a *WindowsAdapter) Descriptor() EngineDescriptor {
	return describeWindowsOCR(EngineConfig{}, HardwareInfo{})
}
func (a *WindowsAdapter) Close() error { return nil }

func (a *WindowsAdapter) Health(ctx context.Context) EngineHealth {
	if runtime.GOOS != "windows" {
		return EngineHealth{
			Healthy:      false,
			Installed:    false,
			InstallState: string(InstallUnavailable),
			Message:      "Windows.Media.Ocr is only available on Windows",
		}
	}
	return EngineHealth{
		Healthy:          true,
		Installed:        true,
		InstallState:     string(InstallInstalled),
		ExecutionBackend: "native",
		Message:          "Native Windows OCR engine is ready",
	}
}

func (a *WindowsAdapter) Recognize(ctx context.Context, img image.Image, opts document.OCROptions) (*models.OCRResult, error) {
	res, err := a.inner.Recognize(ctx, img, opts)
	if err != nil {
		return nil, err
	}
	res.EngineVersion = a.Version()
	res.ExecutionProvider = "native"
	// Windows.Media.Ocr does not expose numeric confidence scores.
	res.ConfidenceReported = false
	ensureResultBBox(res)
	return res, nil
}
