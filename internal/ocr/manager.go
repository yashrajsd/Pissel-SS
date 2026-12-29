package ocr

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// Manager (OcrEngineManager) coordinates pluggable OCR engines:
//   - Cached initialization with optional desktop preloading.
//   - Only one active heavy engine/model kept loaded at a time (closed when switching).
//   - Runtime switching with explicit validation + health checks and clear error reporting
//     (never silently switches back to another engine without informing the user).
//   - Diagnostic ring-buffer recording for init, extraction, runtime setup, and inference.
//   - Side-by-side benchmarking and comparison across installed engines and models.
type Manager struct {
	lastCapture *captureMemo // guarded by useMu
	useMu       sync.Mutex   // Protect the loaded engine throughout inference, switches and shutdown.
	mu          sync.Mutex
	registry    *Registry
	installer   *Installer
	diag        *DiagnosticLog
	hw          HardwareInfo

	activeID  EngineID
	activeCfg EngineConfig
	activeEng ManagedEngine
	lastErr   string
	restoreWr string
}

// NewManager creates an OCR engine manager defaulting to PaddleOCR Server.
func NewManager(registry *Registry, installer *Installer, initialID EngineID, initialCfg EngineConfig) *Manager {
	if registry == nil {
		registry = DefaultRegistry()
	}
	if installer == nil {
		installer = NewInstaller(initialCfg.ModelsDir)
	}
	if initialCfg.ModelsDir == "" {
		initialCfg.ModelsDir = installer.BaseDir()
	}
	if initialID == "" {
		initialID = EnginePaddleOCR
		if initialCfg.Profile == "" {
			initialCfg.Profile = ProfileAccuracy
		}
	}
	initialCfg.Profile = NormalizeProfile(string(initialCfg.Profile))
	initialCfg.Execution = NormalizeExecution(string(initialCfg.Execution))
	id := NormalizeEngineID(string(initialID))
	if id == EnginePaddleOCR && initialCfg.ModelID == "" {
		initialCfg.ModelID = ResolvePaddleModelID(initialCfg)
	}

	return &Manager{
		registry:  registry,
		installer: installer,
		diag:      NewDiagnosticLog(nil),
		hw:        DetectHardware(),
		activeID:  id,
		activeCfg: initialCfg,
	}
}

// Ensure Manager satisfies document.OCREngine so Pipeline stays engine-agnostic.
var _ document.OCREngine = (*Manager)(nil)

func (m *Manager) Hardware() HardwareInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hw
}

func (m *Manager) Installer() *Installer { return m.installer }

func (m *Manager) Registry() *Registry { return m.registry }

func (m *Manager) Diagnostics() *DiagnosticLog { return m.diag }

func (m *Manager) SetLogger(logger *slog.Logger) {
	if m.diag != nil {
		m.diag.SetLogger(logger)
	}
}

func (m *Manager) ActiveID() EngineID {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeID
}

func (m *Manager) ActiveConfig() EngineConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeCfg
}

func (m *Manager) SetPythonPath(path string) {
	m.mu.Lock()
	m.activeCfg.PythonPath = path
	m.mu.Unlock()
}

func (m *Manager) LastError() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastErr
}

func (m *Manager) RestoreWarning() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.restoreWr
}

// PaddleRuntimeStatus returns the live fast verification status of the isolated PaddleOCR runtime.
func (m *Manager) PaddleRuntimeStatus() PaddleRuntimeStatus {
	return inspectPaddleRuntimeFast(m.installer.BaseDir())
}

// VerifyPersistedState checks on startup that the persisted OCR engine/model/runtime still
// exist and are valid. If not, it records a diagnostic warning without falsely marking an
// unavailable model as active or crashing startup.
func (m *Manager) VerifyPersistedState() string {
	m.mu.Lock()
	id := m.activeID
	cfg := m.activeCfg
	m.mu.Unlock()

	if id != EnginePaddleOCR {
		return ""
	}
	baseDir := m.installer.BaseDir()
	rt := inspectPaddleRuntimeFast(baseDir)
	modelID := ResolvePaddleModelID(cfg)
	dirs := inspectPaddleModelDirs(baseDir, modelID)
	var msg string
	if !rt.Valid || !dirs.Valid {
		msg = fmt.Sprintf("Windows OCR is in use until %s is ready. Download the model to activate it automatically.", modelID)
		m.mu.Lock()
		m.activeID = EngineWindowsOCR
		m.activeCfg.ModelID = ""
		m.activeCfg.Profile = ProfileBalanced
		m.restoreWr = msg
		m.lastErr = msg
		m.mu.Unlock()
		m.diag.Record(DiagnosticRecord{
			EngineID:    EnginePaddleOCR,
			ModelID:     modelID,
			Operation:   "restore_startup",
			RuntimePath: rt.Executable,
			ModelDir:    dirs.RootDir,
			Success:     false,
			Reason:      msg,
		})
	}
	return msg
}

func (m *Manager) Name() string {
	m.mu.Lock()
	id := m.activeID
	eng := m.activeEng
	m.mu.Unlock()
	if eng != nil {
		return eng.Name()
	}
	return string(id)
}

func (m *Manager) attachDiag(eng ManagedEngine) {
	if pa, ok := eng.(*PaddleAdapter); ok && m.diag != nil {
		pa.SetDiagnostics(m.diag)
	}
}

// ListEngines returns up-to-date UI descriptors without loading any heavy engine models.
func (m *Manager) ListEngines() []EngineDescriptor {
	m.mu.Lock()
	cfg := m.activeCfg
	hw := m.hw
	activeID := m.activeID
	pa, _ := m.activeEng.(*PaddleAdapter)
	m.mu.Unlock()

	list := m.registry.List(cfg, hw)
	for i := range list {
		d := &list[i]
		if d.RuntimeState == "" {
			d.RuntimeState = d.InstallState
		}
		if d.ID != EngineWindowsOCR {
			d.DiskUsedBytes = DirSizeBytes(EngineDir(m.installer.BaseDir(), d.ID))
			d.ModelProfiles = m.installer.ProfilesForEngine(d.ID)
			for _, mp := range d.ModelProfiles {
				if mp.UpdateAvailable {
					d.UpdateAvailable = true
					d.LatestVersion = mp.Version
				}
				if mp.Installed && d.InstalledVersion == "" {
					d.InstalledVersion = mp.InstalledVer
				}
			}
			if d.UpdateAvailable && (d.InstallState == InstallInstalled || d.InstallState == InstallReady) {
				d.InstallState = InstallUpdateAvailable
			}
		}
		if d.ID == EnginePaddleOCR {
			d.CanInstall = true
			d.GPUInstalled = directMLInstalled(cfg.ModelsDir)
			if pa != nil && pa.mu.TryLock() {
				if pa.loaded {
					d.ActiveBackend = pa.backend
				}
				pa.mu.Unlock()
			}
			if activeID == EnginePaddleOCR {
				d.ActiveModelID = ResolvePaddleModelID(cfg)
			}
		}
		if d.DiskUsedBytes > 0 && d.ID != EngineWindowsOCR {
			d.CanUninstall = true
		}
		if rec, ok := m.diag.LatestForEngine(d.ID); ok && !rec.Success {
			if d.LastError == "" {
				d.LastError = rec.Reason
			}
		}
		if prog, ok := m.installer.Progress(d.ID); ok {
			switch prog.State {
			case InstallDownloading, InstallVerifying, InstallInstalling, InstallInstallingRuntime, InstallInitializingModel:
				d.InstallState = prog.State
				d.ModelStatus = prog.Message
				d.CanCancel = prog.CanCancel
				d.CanTest = false
				d.TestDisabledReason = prog.Message
			case InstallError, InstallCorrupted, InstallFailed:
				d.LastError = prog.Error
				if d.InstallState != InstallInstalled && d.InstallState != InstallReady {
					d.InstallState = prog.State
					d.ModelStatus = prog.Message
				}
			}
		}
	}
	return list
}

// Switch activates engineID (and optional ModelID/Profile) after validating files and
// running a real health check. If creation or health check fails, the previously working
// active engine & config are PRESERVED and a clear error is returned (no silent fallback!).
func (m *Manager) Switch(ctx context.Context, engineID EngineID, cfg EngineConfig) error {
	m.useMu.Lock()
	defer m.useMu.Unlock()
	m.lastCapture = nil
	targetID := NormalizeEngineID(string(engineID))
	if cfg.ModelsDir == "" {
		cfg.ModelsDir = m.installer.BaseDir()
	}
	cfg.Execution = NormalizeExecution(string(cfg.Execution))
	if targetID == EnginePaddleOCR {
		cfg.ModelID = ResolvePaddleModelID(cfg)
		prof, ok := m.installer.FindCatalogProfile(targetID, cfg.ModelID)
		if !ok {
			return fmt.Errorf("unknown PaddleOCR model %q", cfg.ModelID)
		}
		cfg.ModelID = prof.ID
		if cfg.Execution == ExecGPU {
			if err := m.ensureDirectML(ctx); err != nil {
				return err
			}
		}
		_, cfg.Profile = paddleModelSubdir(prof.ID)
	} else {
		cfg.Profile = NormalizeProfile(string(cfg.Profile))
	}

	m.mu.Lock()
	hw := m.hw
	prevID := m.activeID
	prevCfg := m.activeCfg
	prevEng := m.activeEng
	m.mu.Unlock()

	// Step 1: If switching models on an already-running real PaddleOCR adapter, unload the old model
	// in-process via load_model so two heavyweight models are never loaded in RAM simultaneously.
	// If loading the new model fails, retain the previous config and reload the old model.
	if targetID == EnginePaddleOCR && prevID == EnginePaddleOCR {
		if pa, ok := prevEng.(*PaddleAdapter); ok {
			spec := resolvePaddleSidecar(cfg, hw)
			if spec.Command == "" {
				st := inspectPaddleStatus(cfg)
				m.diag.Record(DiagnosticRecord{
					EngineID:  targetID,
					ModelID:   cfg.ModelID,
					Operation: "switch_model",
					ModelDir:  EngineDir(cfg.ModelsDir, targetID),
					Success:   false,
					Reason:    st.message,
				})
				m.setLastError(st.message)
				return fmt.Errorf("%s is not ready: %s (previous model %q remains active)", targetID, st.message, ResolvePaddleModelID(prevCfg))
			}
			if spec.Kind != "" {
				start := time.Now()
				dirs, err := EnsurePaddleModelExtracted(cfg.ModelsDir, cfg.ModelID)
				if err != nil {
					m.diag.Record(DiagnosticRecord{
						EngineID:       targetID,
						ModelID:        cfg.ModelID,
						Operation:      "switch_model",
						RuntimePath:    spec.Command,
						ModelDir:       dirs.RootDir,
						InitDurationMs: time.Since(start).Milliseconds(),
						Success:        false,
						Reason:         err.Error(),
					})
					m.setLastError(err.Error())
					return fmt.Errorf("cannot switch to %s (%s): %w (previous model %q remains active)", targetID, cfg.ModelID, err, ResolvePaddleModelID(prevCfg))
				}
				loadCtx, cancel := context.WithTimeout(ctx, paddleModelInitTimeout)
				initMs, lerr := pa.loadModel(loadCtx, cfg.ModelID, dirs.DetDir, dirs.RecDir, spec.Backend, cfg.Language)
				cancel()
				if lerr != nil {
					m.diag.Record(DiagnosticRecord{
						EngineID:       targetID,
						ModelID:        cfg.ModelID,
						Operation:      "switch_model",
						RuntimePath:    spec.Command,
						ModelDir:       dirs.DetDir,
						Stderr:         pa.stderrString(),
						InitDurationMs: time.Since(start).Milliseconds(),
						Success:        false,
						Reason:         lerr.Error(),
					})
					// Attempt to restore previous model on the running sidecar.
					prevModelID := ResolvePaddleModelID(prevCfg)
					if pdirs, perr := EnsurePaddleModelExtracted(prevCfg.ModelsDir, prevModelID); perr == nil {
						rCtx, rcancel := context.WithTimeout(context.Background(), paddleModelInitTimeout)
						_, perr = pa.loadModel(rCtx, prevModelID, pdirs.DetDir, pdirs.RecDir, resolvePaddleSidecar(prevCfg, hw).Backend, prevCfg.Language)
						rcancel()
						if perr == nil {
							m.setLastError(lerr.Error())
							return fmt.Errorf("could not switch to %s: %w", cfg.ModelID, lerr)
						}
					}
					m.mu.Lock()
					m.activeEng = nil
					m.mu.Unlock()
					_ = pa.Close()
					msg := fmt.Sprintf("failed to load model %s: %v (previous model %q will reload on next capture)", cfg.ModelID, lerr, prevModelID)
					m.setLastError(msg)
					return fmt.Errorf("%s", msg)
				}
				pa.mu.Lock()
				pa.cfg = cfg
				pa.spec = spec
				pa.modelID = cfg.ModelID
				pa.detDir = dirs.DetDir
				pa.recDir = dirs.RecDir
				pa.mu.Unlock()

				m.mu.Lock()
				m.activeCfg = cfg
				m.restoreWr = ""
				m.lastErr = ""
				m.mu.Unlock()

				m.diag.Record(DiagnosticRecord{
					EngineID:       targetID,
					ModelID:        cfg.ModelID,
					Operation:      "switch_model",
					RuntimePath:    spec.Command,
					ModelDir:       dirs.DetDir,
					RuntimeVersion: pa.Version(),
					InitDurationMs: initMs,
					Success:        true,
				})
				return nil
			}
		}
	}

	// Step 2: General switch path — validate candidate (Health extracts & verifies real PaddleOCR
	// runtime/models before touching m.activeEng), then close the previous engine only on success.
	candidate, err := m.registry.Create(targetID, cfg, hw)
	if err != nil {
		m.setLastError(err.Error())
		m.diag.Record(DiagnosticRecord{
			EngineID:  targetID,
			ModelID:   cfg.ModelID,
			Operation: "switch_model",
			Success:   false,
			Reason:    err.Error(),
		})
		return fmt.Errorf("cannot initialize %s: %w (keeping previous engine %q)", targetID, err, prevID)
	}
	m.attachDiag(candidate)

	start := time.Now()
	health := candidate.Health(ctx)
	if !health.Healthy {
		_ = candidate.Close()
		msg := fmt.Sprintf("%s is not ready: %s (previous engine %q remains active)", targetID, health.Message, prevID)
		m.setLastError(msg)
		m.diag.Record(DiagnosticRecord{
			EngineID:       targetID,
			ModelID:        cfg.ModelID,
			Operation:      "switch_model",
			InitDurationMs: time.Since(start).Milliseconds(),
			Success:        false,
			Reason:         health.Message,
		})
		return fmt.Errorf("%s", msg)
	}

	m.mu.Lock()
	old := m.activeEng
	m.activeID = targetID
	m.activeCfg = cfg
	m.restoreWr = ""
	m.activeEng = candidate
	m.lastErr = ""
	m.mu.Unlock()

	if old != nil && old != candidate {
		_ = old.Close()
	}
	m.diag.Record(DiagnosticRecord{
		EngineID:       targetID,
		ModelID:        cfg.ModelID,
		Operation:      "switch_model",
		RuntimeVersion: candidate.Version(),
		InitDurationMs: time.Since(start).Milliseconds(),
		Success:        true,
	})
	return nil
}

// InstallAndVerifyPaddle prepares a downloaded model and runs a real inference health check.
// Dependency installation is a separate, explicitly approved operation.
func (m *Manager) InstallAndVerifyPaddle(ctx context.Context, modelID string) (EngineHealth, *models.OCRResult, error) {
	baseDir := m.installer.BaseDir()
	if modelID == "" {
		modelID = ResolvePaddleModelID(m.ActiveConfig())
	}
	_, prof := paddleModelSubdir(modelID)

	// Model downloads and dependency installation are performed by separate actions.
	cfg := EngineConfig{
		ModelsDir:  baseDir,
		PythonPath: m.ActiveConfig().PythonPath,
		ModelID:    modelID,
		Profile:    prof,
		Execution:  m.ActiveConfig().Execution,
		Language:   m.ActiveConfig().Language,
	}
	rtStatus := inspectPaddleRuntimeFast(baseDir)
	if !rtStatus.Valid {
		return EngineHealth{
			Healthy:      false,
			Installed:    false,
			InstallState: string(InstallRuntimeMissing),
			Message:      "PaddleOCR dependencies are not installed. Select an existing Python and use Install Dependencies first.",
		}, nil, fmt.Errorf("PaddleOCR dependencies are not installed")
	}

	// Model archives may be extracted only after a functional runtime is available.
	m.installer.emit(InstallProgress{
		EngineID: EnginePaddleOCR,
		Target:   modelID,
		Phase:    "initializing_model",
		State:    InstallInitializingModel,
		Percent:  94,
		Message:  fmt.Sprintf("Validating runtime and initializing %s…", modelID),
	})

	// Execute full real validation: Python -> PaddleOCR -> PaddlePaddle -> Sidecar ->
	//    Model files -> Model init -> Real OCR on synthetic test image -> Result validation!
	health, res, err := m.TestEngine(ctx, EnginePaddleOCR, cfg, GenerateTestImage())
	if err != nil || !health.Healthy || res == nil || strings.TrimSpace(res.FullText) == "" {
		msg := health.Message
		if err != nil {
			msg = err.Error()
		} else if res == nil || strings.TrimSpace(res.FullText) == "" {
			msg = "Inference test ran but returned empty OCR text"
		}
		updatePaddleManifestTestResult(baseDir, false, 0, "", msg)
		m.installer.emit(InstallProgress{
			EngineID: EnginePaddleOCR,
			Target:   modelID,
			Phase:    "error",
			State:    InstallFailed,
			Message:  fmt.Sprintf("Model initialization or inference check failed for %s", modelID),
			Error:    msg,
		})
		return EngineHealth{
			Healthy:      false,
			Installed:    true,
			InstallState: string(InstallFailed),
			Message:      msg,
		}, res, fmt.Errorf("%s", msg)
	}

	updatePaddleManifestTestResult(baseDir, true, res.DurationMs, res.FullText, "")
	m.installer.emit(InstallProgress{
		EngineID: EnginePaddleOCR,
		Target:   modelID,
		Phase:    "complete",
		State:    InstallReady,
		Percent:  100,
		Message:  fmt.Sprintf("%s ready (%d ms real test inference)", modelID, res.DurationMs),
	})
	return health, res, nil
}

// TestEngine checks health and runs a REAL OCR pass on img (or a built-in synthetic test
// image when img is nil) without changing the active engine.
func (m *Manager) TestEngine(ctx context.Context, engineID EngineID, cfg EngineConfig, img image.Image) (EngineHealth, *models.OCRResult, error) {
	targetID := NormalizeEngineID(string(engineID))
	if cfg.ModelsDir == "" {
		cfg.ModelsDir = m.installer.BaseDir()
	}
	cfg.Execution = NormalizeExecution(string(cfg.Execution))
	if targetID == EnginePaddleOCR {
		cfg.ModelID = ResolvePaddleModelID(cfg)
		_, prof := paddleModelSubdir(cfg.ModelID)
		cfg.Profile = prof
	} else {
		cfg.Profile = NormalizeProfile(string(cfg.Profile))
	}

	m.useMu.Lock()
	defer m.useMu.Unlock()
	if err := ctx.Err(); err != nil {
		return EngineHealth{}, nil, err
	}
	m.mu.Lock()
	hw := m.hw
	current := m.activeCfg
	reuse := targetID == EnginePaddleOCR && m.activeID == targetID && current.ModelsDir == cfg.ModelsDir && current.ModelID == cfg.ModelID && current.Execution == cfg.Execution && current.Language == cfg.Language
	m.mu.Unlock()

	start := time.Now()
	var eng ManagedEngine
	var err error
	if reuse {
		eng, err = m.getOrLoadActive(ctx)
	} else {
		eng, err = m.registry.Create(targetID, cfg, hw)
	}
	if err != nil {
		m.diag.Record(DiagnosticRecord{
			EngineID:  targetID,
			ModelID:   cfg.ModelID,
			Operation: "health_check",
			Success:   false,
			Reason:    err.Error(),
		})
		return EngineHealth{Healthy: false, InstallState: string(InstallFailed), Message: err.Error()}, nil, err
	}
	if !reuse {
		m.attachDiag(eng)
		defer eng.Close()
	}
	health := eng.Health(ctx)
	if !health.Healthy {
		m.diag.Record(DiagnosticRecord{
			EngineID:       targetID,
			ModelID:        cfg.ModelID,
			Operation:      "health_check",
			RuntimeVersion: eng.Version(),
			InitDurationMs: time.Since(start).Milliseconds(),
			Success:        false,
			Reason:         health.Message,
		})
		return health, nil, fmt.Errorf("%s", health.Message)
	}

	testImg := img
	if testImg == nil {
		testImg = GenerateTestImage()
	}

	res, err := eng.Recognize(ctx, testImg, document.OCROptions{
		Language:   cfg.Language,
		Preprocess: document.DefaultPreprocessOptions(),
	})
	if err != nil {
		m.diag.Record(DiagnosticRecord{
			EngineID:       targetID,
			ModelID:        cfg.ModelID,
			Operation:      "health_check",
			RuntimeVersion: eng.Version(),
			DurationMs:     time.Since(start).Milliseconds(),
			Success:        false,
			Reason:         err.Error(),
		})
		return EngineHealth{
			Healthy:      false,
			Installed:    true,
			InstallState: string(InstallFailed),
			Message:      err.Error(),
		}, nil, err
	}

	if targetID == EnginePaddleOCR {
		updatePaddleManifestTestResult(cfg.ModelsDir, true, res.DurationMs, res.FullText, "")
	}
	m.diag.Record(DiagnosticRecord{
		EngineID:       targetID,
		ModelID:        cfg.ModelID,
		Operation:      "health_check",
		RuntimeVersion: res.EngineVersion,
		DurationMs:     res.DurationMs,
		Success:        true,
	})
	return health, res, nil
}

// WarmPaddle loads the configured model without processing or recording a capture.
// A capture that arrived first already owns initialization.
func (m *Manager) WarmPaddle(ctx context.Context) error {
	if !m.useMu.TryLock() {
		return nil
	}
	defer m.useMu.Unlock()
	if ctx.Err() != nil || m.ActiveID() != EnginePaddleOCR {
		return nil
	}
	_, err := m.getOrLoadActive(ctx)
	return err
}

// Recognize lazily loads the active engine and executes OCR with cancellation support.
func (m *Manager) Recognize(ctx context.Context, img image.Image, opts document.OCROptions) (*models.OCRResult, error) {
	m.useMu.Lock()
	defer m.useMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	eng, err := m.getOrLoadActive(ctx)
	if err != nil {
		m.setLastError(err.Error())
		return nil, err
	}
	// Apply configured default language only if caller did not override.
	if opts.Language == "" {
		m.mu.Lock()
		opts.Language = m.activeCfg.Language
		m.mu.Unlock()
	}
	var key captureKey
	pixels, ok := img.(*image.NRGBA)
	cacheable := ok && eng.ID() == EnginePaddleOCR && pixels.Stride == pixels.Rect.Dx()*4 && len(pixels.Pix) == pixels.Stride*pixels.Rect.Dy()
	if cacheable {
		start := time.Now()
		key = captureKey{bounds: pixels.Rect, options: opts, digest: sha256.Sum256(pixels.Pix)}
		if prev := m.lastCapture; prev != nil && prev.key == key {
			result := copyResult(prev.result)
			result.DurationMs = time.Since(start).Milliseconds()
			return result, nil
		}
	}
	m.lastCapture = nil
	res, err := eng.Recognize(ctx, img, opts)
	if err != nil {
		m.setLastError(err.Error())
		return nil, err
	}
	ensureResultBBox(res)
	if cacheable && res != nil {
		m.lastCapture = &captureMemo{key, copyResult(res)}
	}
	m.setLastError("")
	return res, nil
}

// Benchmark executes each requested engine sequentially on img (avoiding simultaneous
// heavy model RAM spikes) and returns side-by-side comparison metrics.
func (m *Manager) Benchmark(ctx context.Context, img image.Image, ids []EngineID, opts document.OCROptions) *ComparisonResult {
	targets := make([]BenchmarkTarget, len(ids))
	for i, id := range ids {
		targets[i] = BenchmarkTarget{EngineID: id}
	}
	return m.BenchmarkTargets(ctx, img, targets, opts)
}

// BenchmarkTargets runs OCR sequentially across arbitrary engine/model targets
// (including comparing PP-OCRv5 Mobile vs PP-OCRv5 Server on the same image).
func (m *Manager) BenchmarkTargets(ctx context.Context, img image.Image, targets []BenchmarkTarget, opts document.OCROptions) *ComparisonResult {
	m.useMu.Lock()
	defer m.useMu.Unlock()
	bounds := img.Bounds()
	out := &ComparisonResult{
		ImageWidth:  bounds.Dx(),
		ImageHeight: bounds.Dy(),
		Note:        "Confidence scores are engine-specific and are NOT directly comparable accuracy percentages across different OCR engines.",
		Entries:     make([]BenchmarkEntry, 0, len(targets)),
	}

	m.mu.Lock()
	baseCfg := m.activeCfg
	hw := m.hw
	activeID := m.activeID
	activeEng := m.activeEng
	m.mu.Unlock()

	for _, t := range targets {
		id := NormalizeEngineID(string(t.EngineID))
		tCfg := baseCfg
		if t.ModelID != "" {
			tCfg.ModelID = t.ModelID
		}
		if t.Profile != "" {
			tCfg.Profile = NormalizeProfile(t.Profile)
		}
		if id == EnginePaddleOCR {
			tCfg.ModelID = ResolvePaddleModelID(tCfg)
			_, tCfg.Profile = paddleModelSubdir(tCfg.ModelID)
		}

		entry := BenchmarkEntry{EngineID: id, ModelID: tCfg.ModelID}
		if desc, ok := m.registry.Describe(id, tCfg, hw); ok {
			entry.EngineName = desc.Name
			if id == EnginePaddleOCR && tCfg.ModelID != "" {
				entry.EngineName = fmt.Sprintf("%s (%s)", desc.Name, tCfg.ModelID)
			}
			entry.EngineVersion = desc.Version
		} else {
			entry.EngineName = string(id)
		}

		if err := ctx.Err(); err != nil {
			entry.Error = err.Error()
			out.Entries = append(out.Entries, entry)
			continue
		}

		var eng ManagedEngine
		shouldClose := false
		sameActive := id == activeID && activeEng != nil && (id != EnginePaddleOCR || ResolvePaddleModelID(baseCfg) == tCfg.ModelID)
		if sameActive {
			eng = activeEng
		} else {
			created, err := m.registry.Create(id, tCfg, hw)
			if err != nil {
				entry.Error = err.Error()
				out.Entries = append(out.Entries, entry)
				continue
			}
			m.attachDiag(created)
			eng = created
			shouldClose = true
		}

		health := eng.Health(ctx)
		if !health.Healthy {
			entry.Error = health.Message
			if shouldClose {
				_ = eng.Close()
			}
			out.Entries = append(out.Entries, entry)
			continue
		}

		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		res, err := eng.Recognize(ctx, img, opts)
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)

		if shouldClose {
			_ = eng.Close()
		}

		entry.DurationMs = elapsed.Milliseconds()
		if after.TotalAlloc >= before.TotalAlloc {
			entry.AllocDeltaKB = int64((after.TotalAlloc - before.TotalAlloc) / 1024)
		}
		if err != nil {
			entry.Error = err.Error()
			out.Entries = append(out.Entries, entry)
			continue
		}
		if res != nil {
			entry.EngineVersion = res.EngineVersion
			entry.ExecutionProvider = res.ExecutionProvider
			entry.FullText = res.FullText
			entry.LineCount = len(res.Lines)
			entry.WordCount = countResultWords(res)
			entry.AvgConfidence = res.Confidence
			entry.ConfidenceReported = res.ConfidenceReported
			entry.Result = res
		}
		out.Entries = append(out.Entries, entry)
	}
	return out
}

// Close releases resources for any loaded engine cleanly.
func (m *Manager) Close() error {
	m.useMu.Lock()
	defer m.useMu.Unlock()
	m.lastCapture = nil
	m.mu.Lock()
	eng := m.activeEng
	m.activeEng = nil
	m.mu.Unlock()
	if eng != nil {
		return eng.Close()
	}
	return nil
}

func (m *Manager) getOrLoadActive(ctx context.Context) (ManagedEngine, error) {
	m.mu.Lock()
	if m.activeEng != nil {
		eng := m.activeEng
		m.mu.Unlock()
		return eng, nil
	}
	id := m.activeID
	cfg := m.activeCfg
	hw := m.hw
	m.mu.Unlock()

	eng, err := m.registry.Create(id, cfg, hw)
	if err != nil {
		return nil, err
	}
	m.attachDiag(eng)
	if h := eng.Health(ctx); !h.Healthy {
		_ = eng.Close()
		return nil, fmt.Errorf("OCR engine %s is not ready: %s", id, h.Message)
	}

	m.mu.Lock()
	if m.activeEng != nil {
		existing := m.activeEng
		m.mu.Unlock()
		_ = eng.Close()
		return existing, nil
	}
	m.activeEng = eng
	m.mu.Unlock()
	return eng, nil
}

func (m *Manager) setLastError(msg string) {
	m.mu.Lock()
	m.lastErr = msg
	m.mu.Unlock()
}

func countResultWords(res *models.OCRResult) int {
	if res == nil {
		return 0
	}
	count := 0
	for _, l := range res.Lines {
		if len(l.Words) > 0 {
			count += len(l.Words)
		} else {
			count += len(strings.Fields(l.Text))
		}
	}
	return count
}

// Reuse only the last identical capture. Switching engines invalidates the memo.
type captureKey struct {
	bounds  image.Rectangle
	options document.OCROptions
	digest  [32]byte
}
type captureMemo struct {
	key    captureKey
	result *models.OCRResult
}

func copyResult(r *models.OCRResult) *models.OCRResult {
	out := *r
	out.Lines = slices.Clone(r.Lines)
	for i := range out.Lines {
		out.Lines[i].Words = slices.Clone(r.Lines[i].Words)
	}
	return &out
}
