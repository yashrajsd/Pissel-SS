package ocr

import (
	"context"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// EngineID uniquely identifies a pluggable OCR engine implementation.
type EngineID string

const (
	EngineWindowsOCR EngineID = "windows_ocr"
	EnginePaddleOCR  EngineID = "paddle_ocr"
	EngineTesseract  EngineID = "tesseract"
	EngineEasyOCR    EngineID = "easy_ocr"
	EngineDocTR      EngineID = "doctr"
)

// EngineProfile selects the accuracy-vs-resource tradeoff for engines supporting multiple models.
type EngineProfile string

const (
	ProfileLightweight EngineProfile = "lightweight"
	ProfileBalanced    EngineProfile = "balanced"
	ProfileAccuracy    EngineProfile = "accuracy"
)

// ExecutionProvider selects CPU or optional GPU inference.
type ExecutionProvider string

const (
	ExecAuto ExecutionProvider = "auto"
	ExecCPU  ExecutionProvider = "cpu"
	ExecGPU  ExecutionProvider = "gpu"
)

// InstallState represents the honest installation/model status of an OCR engine.
type InstallState string

const (
	// Distinct lifecycle states required for honest model vs runtime separation.
	InstallNotDownloaded     InstallState = "not_downloaded"
	InstallDownloading       InstallState = "downloading"
	InstallDownloaded        InstallState = "downloaded"
	InstallRuntimeMissing    InstallState = "runtime_missing"
	InstallInstallingRuntime InstallState = "installing_runtime"
	InstallInitializingModel InstallState = "initializing_model"
	InstallReady             InstallState = "ready"
	InstallFailed            InstallState = "failed"

	// Legacy aliases preserved for existing tests, manifest entries, and built-in engines.
	InstallInstalled       InstallState = "installed"
	InstallNotInstalled    InstallState = "not_installed"
	InstallInstalling      InstallState = "installing"
	InstallVerifying       InstallState = "verifying"
	InstallUpdateAvailable InstallState = "update_available"
	InstallCorrupted       InstallState = "corrupted"
	InstallUnavailable     InstallState = "unavailable"
	InstallError           InstallState = "error"
)

// ModelArtifact describes a single downloadable file with optional SHA-256 verification.
type ModelArtifact struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	RelPath     string `json:"rel_path"`
	SizeBytes   int64  `json:"size_bytes"`
	SHA256      string `json:"sha256,omitempty"`
	Description string `json:"description,omitempty"`
}

// EngineHealth reports whether an engine is ready to run OCR right now.
type EngineHealth struct {
	Healthy           bool   `json:"healthy"`
	Installed         bool   `json:"installed"`
	InstallState      string `json:"install_state"`
	ExecutionBackend  string `json:"execution_backend,omitempty"` // "native", "cpu", "gpu"
	Message           string `json:"message,omitempty"`
	FallbackAvailable bool   `json:"fallback_available,omitempty"`
}

// EngineDescriptor powers the Settings UI cards and engine discovery without loading heavy models.
type EngineDescriptor struct {
	ActiveBackend       string               `json:"active_backend,omitempty"`
	GPUInstalled        bool                 `json:"gpu_installed,omitempty"`
	ID                  EngineID             `json:"id"`
	Name                string               `json:"name"`
	Version             string               `json:"version"`
	InstalledVersion    string               `json:"installed_version,omitempty"`
	LatestVersion       string               `json:"latest_version,omitempty"`
	UpdateAvailable     bool                 `json:"update_available,omitempty"`
	Description         string               `json:"description"`
	Positioning         string               `json:"positioning"` // e.g. "Fast & native", "High accuracy"
	Recommended         bool                 `json:"recommended,omitempty"`
	Optional            bool                 `json:"optional"`
	FutureExtension     bool                 `json:"future_extension,omitempty"`
	DependencyKind      string               `json:"dependency_kind,omitempty"`
	DependencyBadge     string               `json:"dependency_badge,omitempty"`
	DependencyNote      string               `json:"dependency_note,omitempty"`
	SupportsCPU         bool                 `json:"supports_cpu"`
	SupportsGPU         bool                 `json:"supports_gpu"`
	GPUAvailable        bool                 `json:"gpu_available"`
	ConfidenceReported  bool                 `json:"confidence_reported"`
	DiskStorageMB       string               `json:"disk_storage_mb"` // Distinct from runtime RAM!
	DiskUsedBytes       int64                `json:"disk_used_bytes"`
	RuntimeRAMMB        string               `json:"runtime_ram_mb"` // Distinct from disk storage!
	Profiles            []EngineProfile      `json:"profiles"`
	ModelProfiles       []ModelProfileInfo   `json:"model_profiles,omitempty"`
	SupportedLanguages  []string             `json:"supported_languages"`
	InstalledLanguages  []string             `json:"installed_languages,omitempty"`
	InstallState        InstallState         `json:"install_state"`
	RuntimeState        InstallState         `json:"runtime_state"`
	RuntimeStatus       *PaddleRuntimeStatus `json:"runtime_status,omitempty"`
	ModelsDownloaded    bool                 `json:"models_downloaded"`
	RuntimeReady        bool                 `json:"runtime_ready"`
	RuntimePath         string               `json:"runtime_path,omitempty"`
	RuntimeVersion      string               `json:"runtime_version,omitempty"`
	ActiveModelID       string               `json:"active_model_id,omitempty"`
	InstalledModels     []string             `json:"installed_models,omitempty"`
	ModelStatus         string               `json:"model_status"`
	InstallDir          string               `json:"install_dir,omitempty"`
	StatusMessage       string               `json:"status_message,omitempty"`
	LastError           string               `json:"last_error,omitempty"`
	CanInstall          bool                 `json:"can_install"`
	CanUninstall        bool                 `json:"can_uninstall"`
	CanCancel           bool                 `json:"can_cancel,omitempty"`
	CanTest             bool                 `json:"can_test"`
	TestDisabledReason  string               `json:"test_disabled_reason,omitempty"`
	DownloadSizeSummary string               `json:"download_size_summary,omitempty"`
}

// EngineConfig supplies per-engine runtime settings when instantiating an adapter.
type EngineConfig struct {
	ModelsDir  string            `json:"models_dir"`
	PythonPath string            `json:"python_path,omitempty"`
	ModelID    string            `json:"model_id,omitempty"`
	Profile    EngineProfile     `json:"profile"`
	Execution  ExecutionProvider `json:"execution"`
	Language   string            `json:"language"`
}

// ManagedEngine is the unified IOcrEngine contract extending document.OCREngine
// with identity, versioning, metadata, health probing, and resource cleanup.
type ManagedEngine interface {
	document.OCREngine
	ID() EngineID
	Version() string
	Descriptor() EngineDescriptor
	Health(ctx context.Context) EngineHealth
	Close() error
}

// InstallProgress reports live download/verification/installation status to the UI over SSE.
type InstallProgress struct {
	EngineID         EngineID     `json:"engine_id"`
	Target           string       `json:"target,omitempty"` // e.g. language pack "deu" or profile "lightweight"
	Phase            string       `json:"phase"`            // "downloading", "verifying", "installing", "complete", "error", "cancelled", "uninstalled"
	State            InstallState `json:"state"`
	Percent          float64      `json:"percent"`
	BytesDone        int64        `json:"bytes_done"`
	BytesTotal       int64        `json:"bytes_total"`
	SpeedBytesPerSec int64        `json:"speed_bytes_per_sec,omitempty"`
	ETASeconds       int64        `json:"eta_seconds,omitempty"`
	CanCancel        bool         `json:"can_cancel,omitempty"`
	Message          string       `json:"message"`
	Error            string       `json:"error,omitempty"`
}

// ModelProfileInfo describes a selectable/downloadable model profile or language pack.
type ModelProfileInfo struct {
	ID              string          `json:"id"`
	EngineID        EngineID        `json:"engine_id"`
	Kind            string          `json:"kind"` // "model", "language_pack", "runtime"
	Name            string          `json:"name"`
	Profile         EngineProfile   `json:"profile,omitempty"`
	Description     string          `json:"description"`
	Version         string          `json:"version"`
	InstalledVer    string          `json:"installed_version,omitempty"`
	SizeBytes       int64           `json:"size_bytes"`
	ActualSizeBytes int64           `json:"actual_size_bytes,omitempty"`
	Installed       bool            `json:"installed"`
	UpdateAvailable bool            `json:"update_available,omitempty"`
	RuntimeRequired bool            `json:"runtime_required,omitempty"`
	Artifacts       []ModelArtifact `json:"artifacts,omitempty"`
}

// InstalledModelInfo summarizes an individual file/model stored in the managed directory.
type InstalledModelInfo struct {
	EngineID        EngineID      `json:"engine_id"`
	ModelID         string        `json:"model_id"`
	Name            string        `json:"name"`
	Kind            string        `json:"kind"` // "runtime", "model", "language_pack"
	Profile         EngineProfile `json:"profile,omitempty"`
	Version         string        `json:"version,omitempty"`
	LatestVersion   string        `json:"latest_version,omitempty"`
	UpdateAvailable bool          `json:"update_available,omitempty"`
	SizeBytes       int64         `json:"size_bytes"`
	RelPath         string        `json:"rel_path"`
	InstalledAt     string        `json:"installed_at,omitempty"`
}

// ModelStorageSummary aggregates disk usage and installed/updatable items for Model Management.
type ModelStorageSummary struct {
	ModelsDir  string               `json:"models_dir"`
	TotalBytes int64                `json:"total_bytes"`
	Items      []InstalledModelInfo `json:"items"`
}

// HardwareInfo summarizes detected CPU, RAM, and GPU capabilities.
type HardwareInfo struct {
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	LogicalCPUs    int    `json:"logical_cpus"`
	TotalRAMMB     int64  `json:"total_ram_mb"`
	AvailableRAMMB int64  `json:"available_ram_mb"`
	GPUIndex       int    `json:"gpu_index"`
	GPUDetected    bool   `json:"gpu_detected"`
	GPUName        string `json:"gpu_name,omitempty"`
	GPUVendor      string `json:"gpu_vendor,omitempty"`
	GPUMemoryMB    int64  `json:"gpu_memory_mb,omitempty"`
	GPUCompatible  bool   `json:"gpu_compatible"`
	GPUNotes       string `json:"gpu_notes,omitempty"`
}

// BenchmarkEntry records a single engine's output and resource usage on a test image.
type BenchmarkEntry struct {
	EngineID           EngineID          `json:"engine_id"`
	ModelID            string            `json:"model_id,omitempty"`
	EngineName         string            `json:"engine_name"`
	EngineVersion      string            `json:"engine_version"`
	ExecutionProvider  string            `json:"execution_provider,omitempty"`
	DurationMs         int64             `json:"duration_ms"`
	WordCount          int               `json:"word_count"`
	LineCount          int               `json:"line_count"`
	AvgConfidence      float64           `json:"avg_confidence"`
	ConfidenceReported bool              `json:"confidence_reported"`
	AllocDeltaKB       int64             `json:"alloc_delta_kb"`
	FullText           string            `json:"full_text"`
	Result             *models.OCRResult `json:"result,omitempty"`
	Error              string            `json:"error,omitempty"`
}

// BenchmarkTarget identifies a specific engine and optional model ID to benchmark.
type BenchmarkTarget struct {
	EngineID EngineID `json:"engine_id"`
	ModelID  string   `json:"model_id,omitempty"`
	Profile  string   `json:"profile,omitempty"`
}

// ComparisonResult holds side-by-side results from running multiple engines on the same image.
type ComparisonResult struct {
	ImageWidth  int              `json:"image_width"`
	ImageHeight int              `json:"image_height"`
	Note        string           `json:"note"`
	Entries     []BenchmarkEntry `json:"entries"`
}

// NormalizeEngineID canonicalizes string inputs to a valid EngineID.
func NormalizeEngineID(raw string) EngineID {
	switch EngineID(raw) {
	case EngineWindowsOCR, "windows.media.ocr", "winocr", "":
		return EngineWindowsOCR
	case EnginePaddleOCR, "paddle", "paddleocr":
		return EnginePaddleOCR
	case EngineTesseract:
		return EngineTesseract
	case EngineEasyOCR, "easyocr":
		return EngineEasyOCR
	case EngineDocTR:
		return EngineDocTR
	default:
		return EngineID(raw)
	}
}

// NormalizeProfile canonicalizes an EngineProfile.
func NormalizeProfile(raw string) EngineProfile {
	switch EngineProfile(raw) {
	case ProfileLightweight:
		return ProfileLightweight
	case ProfileAccuracy:
		return ProfileAccuracy
	default:
		return ProfileBalanced
	}
}

// NormalizeExecution canonicalizes an ExecutionProvider.
func NormalizeExecution(raw string) ExecutionProvider {
	switch ExecutionProvider(raw) {
	case ExecCPU:
		return ExecCPU
	case ExecGPU:
		return ExecGPU
	default:
		return ExecAuto
	}
}
