package ocr

import (
	"context"
	"fmt"
	"image"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// futureAdapter provides a clean extension point for optional engines (EasyOCR, docTR)
// without forcing heavy runtimes such as PyTorch onto users who never select them.
type futureAdapter struct {
	id   EngineID
	name string
	desc EngineDescriptor
}

func newEasyOCRAdapter(cfg EngineConfig, hw HardwareInfo) (ManagedEngine, error) {
	return &futureAdapter{id: EngineEasyOCR, name: "easyocr", desc: describeEasyOCR(cfg, hw)}, nil
}

func describeEasyOCR(cfg EngineConfig, hw HardwareInfo) EngineDescriptor {
	return EngineDescriptor{
		ID:                 EngineEasyOCR,
		Name:               "EasyOCR",
		Version:            "Adapter Ready (Optional)",
		Description:        "PyTorch-based multilingual OCR supporting 80+ languages with CPU/GPU inference. Optional extension — PyTorch is never installed unless explicitly added.",
		Positioning:        "Future Extension (Multilingual / PyTorch)",
		Optional:           true,
		FutureExtension:    true,
		SupportsCPU:        true,
		SupportsGPU:        true,
		GPUAvailable:       hw.GPUCompatible,
		ConfidenceReported: true,
		DependencyKind:     "python_required",
		DependencyBadge:    "Python Required",
		DependencyNote:     "Requires Python 3.10–3.12 (64-bit). Pixel Structure will use your existing Python installation. Python will not be downloaded automatically.",
		DiskStorageMB:      "~800 MB–2.5 GB (with PyTorch runtime)",
		RuntimeRAMMB:       "~2.0–4.0 GB RAM",
		Profiles:           []EngineProfile{ProfileBalanced, ProfileAccuracy},
		SupportedLanguages: []string{"en", "fr", "de", "es", "ru", "ch_sim", "ja"},
		InstallState:       InstallUnavailable,
		ModelStatus:        "Python dependency installer available; OCR inference adapter is not yet available",
		InstallDir:         EngineDir(cfg.ModelsDir, EngineEasyOCR),
		CanInstall:         false,
		CanUninstall:       false,
	}
}

func newDocTRAdapter(cfg EngineConfig, hw HardwareInfo) (ManagedEngine, error) {
	return &futureAdapter{id: EngineDocTR, name: "doctr", desc: describeDocTR(cfg, hw)}, nil
}

func describeDocTR(cfg EngineConfig, hw HardwareInfo) EngineDescriptor {
	return EngineDescriptor{
		ID:                 EngineDocTR,
		Name:               "docTR",
		Version:            "Adapter Ready (Optional)",
		Description:        "Document Text Recognition transformer/CNN pipeline optimized for full-page document layouts. Prepared via ManagedEngine adapter without mandatory dependencies.",
		Positioning:        "Future Extension (Document Pipelines)",
		Optional:           true,
		FutureExtension:    true,
		SupportsCPU:        true,
		SupportsGPU:        true,
		GPUAvailable:       hw.GPUCompatible,
		ConfidenceReported: true,
		DependencyKind:     "python_required",
		DependencyBadge:    "Python Required",
		DependencyNote:     "Requires Python 3.10–3.12 (64-bit). Uses your existing Python installation only after explicit approval.",
		DiskStorageMB:      "~600 MB–1.8 GB (with runtime)",
		RuntimeRAMMB:       "~1.8–3.5 GB RAM",
		Profiles:           []EngineProfile{ProfileBalanced, ProfileAccuracy},
		SupportedLanguages: []string{"en", "fr", "de", "es"},
		InstallState:       InstallUnavailable,
		ModelStatus:        "Python dependency installer available; OCR inference adapter is not yet available",
		InstallDir:         EngineDir(cfg.ModelsDir, EngineDocTR),
		CanInstall:         false,
		CanUninstall:       false,
	}
}

func (f *futureAdapter) ID() EngineID                 { return f.id }
func (f *futureAdapter) Name() string                 { return f.name }
func (f *futureAdapter) Version() string              { return f.desc.Version }
func (f *futureAdapter) Descriptor() EngineDescriptor { return f.desc }
func (f *futureAdapter) Close() error                 { return nil }

func (f *futureAdapter) Health(context.Context) EngineHealth {
	return EngineHealth{
		Healthy:           false,
		Installed:         false,
		InstallState:      string(InstallUnavailable),
		Message:           fmt.Sprintf("%s adapter interface is registered, but no optional runtime is installed", f.desc.Name),
		FallbackAvailable: true,
	}
}

func (f *futureAdapter) Recognize(context.Context, image.Image, document.OCROptions) (*models.OCRResult, error) {
	return nil, fmt.Errorf("%s runtime is not installed (optional future extension)", f.desc.Name)
}
