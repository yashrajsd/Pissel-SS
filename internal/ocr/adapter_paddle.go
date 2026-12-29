package ocr

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

const (
	paddleStartupTimeout   = 120 * time.Second
	paddleModelInitTimeout = 360 * time.Second
	paddleInferTimeout     = 120 * time.Second
)

// PaddleSidecarSpec defines the executable and arguments used to launch the isolated
// PaddleOCR (PP-OCRv5 Mobile / Server) local stdin/stdout sidecar process.
type PaddleSidecarSpec struct {
	Kind    string // "binary", "venv", "user_python", ""
	Command string
	Script  string
	Dir     string
	Args    []string
	Backend string // "cpu" or "gpu"
	ModelID string
	DetDir  string
	RecDir  string
}

// PaddleAdapter integrates PaddleOCR via an isolated local stdin/stdout JSON sidecar
// process (zero exposed network port, zero global Python package installation).
// Supports PP-OCRv5 Mobile (lightweight/balanced) and PP-OCRv5 Server (accuracy),
// with CPU default and graceful fallback to CPU when GPU runtime is unavailable.
type PaddleAdapter struct {
	mu      sync.Mutex
	cfg     EngineConfig
	hw      HardwareInfo
	spec    PaddleSidecarSpec
	diag    *DiagnosticLog
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  *bufio.Scanner
	stderr  *boundedBuffer
	version string
	backend string
	modelID string
	detDir  string
	recDir  string
	loaded  bool
	closed  bool
}

func newPaddleAdapter(cfg EngineConfig, hw HardwareInfo) (ManagedEngine, error) {
	if cfg.ModelsDir == "" {
		cfg.ModelsDir = DefaultModelsDir()
	}
	cfg.ModelID = ResolvePaddleModelID(cfg)
	_, prof := paddleModelSubdir(cfg.ModelID)
	cfg.Profile = prof
	if cfg.Execution == "" {
		cfg.Execution = ExecAuto
	}
	spec := resolvePaddleSidecar(cfg, hw)
	return &PaddleAdapter{
		cfg:     cfg,
		hw:      hw,
		spec:    spec,
		version: "PP-OCRv5",
		backend: spec.Backend,
		modelID: spec.ModelID,
		detDir:  spec.DetDir,
		recDir:  spec.RecDir,
	}, nil
}

// SetDiagnostics attaches the shared DiagnosticLog so runtime/init/inference failures
// are recorded with executable path, model dir, exit code, stderr, and init duration.
func (a *PaddleAdapter) SetDiagnostics(d *DiagnosticLog) {
	a.mu.Lock()
	a.diag = d
	a.mu.Unlock()
}

func resolvePaddleSidecar(cfg EngineConfig, hw HardwareInfo) PaddleSidecarSpec {
	dir := EngineDir(cfg.ModelsDir, EnginePaddleOCR)
	modelID := ResolvePaddleModelID(cfg)
	backend := "cpu"
	if cfg.Execution != ExecCPU && hw.GPUCompatible && directMLInstalled(cfg.ModelsDir) {
		backend = "gpu"
	}
	modelDirs := inspectPaddleModelDirs(cfg.ModelsDir, modelID)
	commonArgs := func(base []string) []string {
		args := append([]string(nil), base...)
		args = append(args,
			"--profile", string(modelDirs.Profile),
			"--model-id", modelID,
			"--device", backend,
			"--models-dir", dir,
		)
		if modelDirs.DetDir != "" {
			args = append(args, "--det-model-dir", modelDirs.DetDir)
		}
		if modelDirs.RecDir != "" {
			args = append(args, "--rec-model-dir", modelDirs.RecDir)
		}
		return args
	}

	// 1. Packaged standalone native/ONNX sidecar binary inside app-managed directory.
	bin := filepath.Join(dir, "paddleocr-sidecar.exe")
	if fileExists(bin) {
		return PaddleSidecarSpec{
			Kind:    "binary",
			Command: bin,
			Dir:     dir,
			Args:    commonArgs(nil),
			Backend: backend,
			ModelID: modelID,
			DetDir:  modelDirs.DetDir,
			RecDir:  modelDirs.RecDir,
		}
	}

	script := filepath.Join(dir, "paddle_sidecar.py")

	// App-managed virtual environment created from the selected existing Python.
	venvPy := filepath.Join(dir, "venv", "Scripts", "python.exe")
	if fileExists(venvPy) && fileExists(script) {
		return PaddleSidecarSpec{
			Kind:    "venv",
			Command: venvPy,
			Script:  script,
			Dir:     dir,
			Args:    commonArgs([]string{script}),
			Backend: backend,
			ModelID: modelID,
			DetDir:  modelDirs.DetDir,
			RecDir:  modelDirs.RecDir,
		}
	}
	if manifest, ok := ReadPaddleRuntimeManifest(cfg.ModelsDir); ok &&
		manifest.Kind == "user_python" && fileExists(manifest.Executable) && fileExists(script) {
		return PaddleSidecarSpec{
			Kind:    "user_python",
			Command: manifest.Executable,
			Script:  script,
			Dir:     dir,
			Args:    commonArgs([]string{script}),
			Backend: backend,
			ModelID: modelID,
			DetDir:  modelDirs.DetDir,
			RecDir:  modelDirs.RecDir,
		}
	}

	return PaddleSidecarSpec{
		Backend: backend,
		ModelID: modelID,
		DetDir:  modelDirs.DetDir,
		RecDir:  modelDirs.RecDir,
	}
}

func installedPaddleModelIDs(modelsDir string) []string {
	var ids []string
	for _, id := range []string{"ppocr-v5-mobile", "ppocr-v5-server"} {
		dirs := inspectPaddleModelDirs(modelsDir, id)
		_, _, hasArch := hasDownloadedPaddleModelArchives(modelsDir, id)
		if dirs.Valid || hasArch {
			ids = append(ids, id)
		}
	}
	return ids
}

type paddleStatusInfo struct {
	state           InstallState
	runtimeState    InstallState
	modelsDown      bool
	runtimeReady    bool
	runtimePath     string
	runtimeVersion  string
	message         string
	canTest         bool
	testDisReason   string
	activeModelID   string
	installedModels []string
}

func inspectPaddleStatus(cfg EngineConfig) paddleStatusInfo {
	modelID := ResolvePaddleModelID(cfg)
	spec := resolvePaddleSidecar(cfg, DetectHardware())
	rt := inspectPaddleRuntimeFast(cfg.ModelsDir)
	installed := installedPaddleModelIDs(cfg.ModelsDir)
	modelDirs := inspectPaddleModelDirs(cfg.ModelsDir, modelID)
	detTar, recTar, _ := hasDownloadedPaddleModelArchives(cfg.ModelsDir, modelID)
	hasArch := detTar != "" && recTar != ""
	modelsDown := modelDirs.Valid || hasArch || len(installed) > 0
	runtimeReady := spec.Command != "" && rt.Valid

	info := paddleStatusInfo{
		modelsDown:      modelsDown,
		runtimeReady:    runtimeReady,
		runtimePath:     spec.Command,
		activeModelID:   modelID,
		installedModels: installed,
	}

	if rt.PythonVersion != "" || rt.PaddleVersion != "" || rt.PaddleOCRVersion != "" || rt.PaddleXVersion != "" {
		parts := []string{}
		if rt.PaddleOCRVersion != "" {
			parts = append(parts, "PaddleOCR "+rt.PaddleOCRVersion)
		}
		if rt.PaddleXVersion != "" {
			parts = append(parts, "PaddleX "+rt.PaddleXVersion)
		}
		if rt.PaddleVersion != "" {
			parts = append(parts, "Paddle "+rt.PaddleVersion)
		}
		if rt.PythonVersion != "" {
			parts = append(parts, "Py "+rt.PythonVersion)
		}
		info.runtimeVersion = strings.Join(parts, " · ")
	}

	if fileExists(filepath.Join(modelDirs.RootDir, "corrupted.flag")) {
		info.state = InstallFailed
		info.runtimeState = InstallRuntimeMissing
		if runtimeReady {
			info.runtimeState = InstallReady
		}
		info.message = fmt.Sprintf("Model %s is corrupted — redownload required", modelID)
		info.testDisReason = info.message
		return info
	}

	if spec.Command == "" {
		info.runtimeState = InstallRuntimeMissing
		if modelsDown {
			info.state = InstallRuntimeMissing
			info.message = fmt.Sprintf("Models downloaded (%s) — select an existing Python and install dependencies before activation.", strings.Join(installed, ", "))
			info.testDisReason = "PaddleOCR dependencies are not installed"
		} else {
			info.state = InstallNotDownloaded
			info.message = "Not downloaded — install the isolated PaddleOCR runtime and download a PP-OCRv5 model"
			info.testDisReason = "PaddleOCR runtime is not installed yet"
		}
		return info
	}

	// Executable exists, but verify packages (paddleocr, paddlepaddle, PIL, numpy) honestly!
	if !rt.Valid {
		info.runtimeState = InstallFailed
		info.state = InstallFailed
		if rt.ErrorCode == "paddleocr_missing" || rt.ErrorCode == "paddlepaddle_missing" || rt.ErrorCode == "deps_missing" {
			info.runtimeState = InstallRuntimeMissing
			info.state = InstallRuntimeMissing
		}
		info.message = rt.ErrorMessage
		info.testDisReason = rt.ErrorMessage
		return info
	}

	info.runtimeState = InstallReady
	if !modelDirs.Valid && !hasArch {
		info.state = InstallNotDownloaded
		info.message = fmt.Sprintf("Runtime ready (%s), but model %s is not downloaded yet", info.runtimeVersion, modelID)
		info.testDisReason = fmt.Sprintf("Model %s is not downloaded yet", modelID)
		return info
	}

	if !modelDirs.Valid && hasArch {
		info.state = InstallDownloaded
		info.message = fmt.Sprintf("Model %s archives downloaded and runtime ready — click Install / Activate or Apply to initialize", modelID)
		info.canTest = true
		return info
	}

	info.state = InstallReady
	info.canTest = true
	info.message = fmt.Sprintf("Ready (%s · %s · %s)", modelID, spec.Backend, filepath.Base(spec.Command))
	return info
}

func describePaddleOCR(cfg EngineConfig, hw HardwareInfo) EngineDescriptor {
	st := inspectPaddleStatus(cfg)
	rt := inspectPaddleRuntimeFast(cfg.ModelsDir)
	dir := EngineDir(cfg.ModelsDir, EnginePaddleOCR)
	return EngineDescriptor{
		ID:                  EnginePaddleOCR,
		Name:                "PaddleOCR (PP-OCRv5)",
		Version:             "PP-OCRv5 Mobile / Server",
		Description:         "High-accuracy multilingual OCR using an isolated venv created from your selected existing Python, or compatible packages already installed there.",
		Positioning:         "Recommended Alternative (High Accuracy)",
		Recommended:         true,
		Optional:            true,
		SupportsCPU:         true,
		SupportsGPU:         true,
		GPUAvailable:        hw.GPUCompatible,
		ConfidenceReported:  true,
		DependencyKind:      "python_required",
		DependencyBadge:     "Python Required",
		DependencyNote:      "Requires Python 3.10–3.12 (64-bit). Pixel Structure will use your existing Python installation. Python will not be downloaded automatically.",
		DiskStorageMB:       "~21–175 MB models + ~600–900 MB venv dependencies (separate)",
		RuntimeRAMMB:        "~1.5–2.5 GB RAM planning budget (Mobile CPU)",
		Profiles:            []EngineProfile{ProfileLightweight, ProfileBalanced, ProfileAccuracy},
		SupportedLanguages:  []string{"en", "ch", "fr", "german", "japan", "korean", "ru"},
		InstalledLanguages:  nil,
		InstallState:        st.state,
		RuntimeState:        st.runtimeState,
		RuntimeStatus:       &rt,
		ModelsDownloaded:    st.modelsDown,
		RuntimeReady:        st.runtimeReady,
		RuntimePath:         st.runtimePath,
		RuntimeVersion:      st.runtimeVersion,
		ActiveModelID:       st.activeModelID,
		InstalledModels:     st.installedModels,
		ModelStatus:         st.message,
		InstallDir:          dir,
		StatusMessage:       st.message,
		CanInstall:          true,
		CanUninstall:        dirExists(dir),
		CanTest:             st.canTest,
		TestDisabledReason:  st.testDisReason,
		DownloadSizeSummary: "~21 MB Mobile / ~175 MB Server models; dependencies downloaded separately",
	}
}

func (a *PaddleAdapter) ID() EngineID    { return EnginePaddleOCR }
func (a *PaddleAdapter) Name() string    { return "paddleocr" }
func (a *PaddleAdapter) Version() string { return a.version }
func (a *PaddleAdapter) Descriptor() EngineDescriptor {
	return describePaddleOCR(a.cfg, a.hw)
}

func (a *PaddleAdapter) recordDiag(rec DiagnosticRecord) {
	a.mu.Lock()
	d := a.diag
	if rec.EngineID == "" {
		rec.EngineID = EnginePaddleOCR
	}
	if rec.ModelID == "" {
		rec.ModelID = a.modelID
	}
	if rec.RuntimePath == "" {
		rec.RuntimePath = a.spec.Command
	}
	if rec.ModelDir == "" {
		rec.ModelDir = a.detDir
		if rec.ModelDir == "" {
			rec.ModelDir = EngineDir(a.cfg.ModelsDir, EnginePaddleOCR)
		}
	}
	if rec.RuntimeVersion == "" {
		rec.RuntimeVersion = a.version
	}
	a.mu.Unlock()
	if d != nil {
		d.Record(rec)
	}
}

// Health verifies the runtime executable exists, extracts/validates the selected model
// archives if needed, launches the sidecar, and initializes the selected model.
func (a *PaddleAdapter) Health(ctx context.Context) EngineHealth {
	a.mu.Lock()
	cfg := a.cfg
	hw := a.hw
	a.mu.Unlock()

	modelID := ResolvePaddleModelID(cfg)
	spec := resolvePaddleSidecar(cfg, hw)
	if spec.Command == "" {
		st := inspectPaddleStatus(cfg)
		return EngineHealth{
			Healthy:           false,
			Installed:         st.modelsDown,
			InstallState:      string(st.state),
			ExecutionBackend:  spec.Backend,
			Message:           st.message,
			FallbackAvailable: true,
		}
	}

	// Only run runtime package & archive validation for real managed sidecar runtimes (not custom test mocks).
	if spec.Kind != "" {
		if spec.Kind == "venv" || spec.Kind == "user_python" {
			rt := inspectPaddleRuntimeFast(cfg.ModelsDir)
			if !rt.Valid {
				a.recordDiag(DiagnosticRecord{
					ModelID:     modelID,
					Operation:   "health_check",
					RuntimePath: spec.Command,
					ModelDir:    EngineDir(cfg.ModelsDir, EnginePaddleOCR),
					Success:     false,
					Reason:      rt.ErrorMessage,
				})
				return EngineHealth{
					Healthy:           false,
					Installed:         false,
					InstallState:      string(InstallRuntimeMissing),
					ExecutionBackend:  spec.Backend,
					Message:           rt.ErrorMessage,
					FallbackAvailable: true,
				}
			}
		}

		startExtract := time.Now()
		modelDirs, err := EnsurePaddleModelExtracted(cfg.ModelsDir, modelID)
		if err != nil {
			a.recordDiag(DiagnosticRecord{
				ModelID:        modelID,
				Operation:      "extract_model",
				RuntimePath:    spec.Command,
				ModelDir:       modelDirs.RootDir,
				InitDurationMs: time.Since(startExtract).Milliseconds(),
				Success:        false,
				Reason:         err.Error(),
			})
			return EngineHealth{
				Healthy:           false,
				Installed:         false,
				InstallState:      string(InstallFailed),
				ExecutionBackend:  spec.Backend,
				Message:           err.Error(),
				FallbackAvailable: true,
			}
		}
		spec.DetDir = modelDirs.DetDir
		spec.RecDir = modelDirs.RecDir
		if spec.Kind == "venv" || spec.Kind == "user_python" {
			if scriptPath, err := deployEmbeddedPaddleSidecar(cfg.ModelsDir); err == nil {
				spec.Script = scriptPath
				if len(spec.Args) > 0 {
					spec.Args[0] = scriptPath
				}
			}
		}
		a.mu.Lock()
		a.spec = spec
		a.modelID = modelID
		a.detDir = modelDirs.DetDir
		a.recDir = modelDirs.RecDir
		a.mu.Unlock()
	}

	initStart := time.Now()
	startCtx, cancel := context.WithTimeout(ctx, paddleStartupTimeout)
	defer cancel()
	if err := a.ensureStarted(startCtx); err != nil {
		return EngineHealth{
			Healthy:           false,
			Installed:         true,
			InstallState:      string(InstallFailed),
			ExecutionBackend:  spec.Backend,
			Message:           err.Error(),
			FallbackAvailable: true,
		}
	}

	// Initialize the selected model explicitly so model switching is verified before returning Healthy.
	if spec.Kind != "" {
		loadCtx, lcancel := context.WithTimeout(ctx, paddleModelInitTimeout)
		defer lcancel()
		initMs, err := a.loadModel(loadCtx, modelID, spec.DetDir, spec.RecDir, spec.Backend, cfg.Language)
		if err != nil {
			a.recordDiag(DiagnosticRecord{
				ModelID:        modelID,
				Operation:      "init_model",
				RuntimePath:    spec.Command,
				ModelDir:       spec.DetDir,
				RuntimeVersion: a.version,
				Stderr:         a.stderrString(),
				InitDurationMs: time.Since(initStart).Milliseconds(),
				Success:        false,
				Reason:         err.Error(),
			})
			return EngineHealth{
				Healthy:           false,
				Installed:         true,
				InstallState:      string(InstallFailed),
				ExecutionBackend:  spec.Backend,
				Message:           fmt.Sprintf("Failed to initialize model %s: %v", modelID, err),
				FallbackAvailable: true,
			}
		}
		a.recordDiag(DiagnosticRecord{
			ModelID:        modelID,
			Operation:      "init_model",
			RuntimePath:    spec.Command,
			ModelDir:       spec.DetDir,
			RuntimeVersion: a.version,
			InitDurationMs: initMs,
			Success:        true,
		})
	}

	a.mu.Lock()
	backend := a.backend
	ver := a.version
	a.mu.Unlock()
	return EngineHealth{
		Healthy:          true,
		Installed:        true,
		InstallState:     string(InstallReady),
		ExecutionBackend: backend,
		Message:          fmt.Sprintf("PaddleOCR ready (%s · %s · %s)", modelID, backend, ver),
	}
}

func (a *PaddleAdapter) stderrString() string {
	a.mu.Lock()
	buf := a.stderr
	a.mu.Unlock()
	if buf == nil {
		return ""
	}
	return buf.String()
}

func (a *PaddleAdapter) ensureStarted(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return errors.New("PaddleOCR adapter is closed")
	}
	if a.cmd != nil && a.cmd.Process != nil {
		return nil
	}
	if a.spec.Command == "" {
		return errors.New("PaddleOCR sidecar runtime is not installed")
	}

	cmd := exec.Command(a.spec.Command, a.spec.Args...)
	if a.spec.Dir != "" {
		cmd.Dir = a.spec.Dir
	}
	cmd.Env = append(isolatedPythonEnv(), fmt.Sprintf("PIXEL_DML_ADAPTER=%d", a.hw.GPUIndex))
	hideWindowIfSupported(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("sidecar stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("sidecar stdout pipe: %w", err)
	}
	stderrBuf := newBoundedBuffer(maxStderrTailBytes)
	cmd.Stderr = stderrBuf

	startTime := time.Now()
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		if a.diag != nil {
			a.diag.Record(DiagnosticRecord{
				EngineID:       EnginePaddleOCR,
				ModelID:        a.modelID,
				Operation:      "init_model",
				RuntimePath:    a.spec.Command,
				ModelDir:       a.detDir,
				InitDurationMs: time.Since(startTime).Milliseconds(),
				Success:        false,
				Reason:         fmt.Sprintf("failed to start sidecar: %v", err),
			})
		}
		return fmt.Errorf("start PaddleOCR sidecar %q: %w", a.spec.Command, err)
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 16<<20)

	a.cmd = cmd
	a.stdin = stdin
	a.stdout = scanner
	a.stderr = stderrBuf

	if err := a.sendLocked(ctx, map[string]any{"op": "ping"}); err != nil {
		exitCode := a.killLocked()
		stderrText := stderrBuf.String()
		if a.diag != nil {
			a.diag.Record(DiagnosticRecord{
				EngineID:       EnginePaddleOCR,
				ModelID:        a.modelID,
				Operation:      "init_model",
				RuntimePath:    a.spec.Command,
				ModelDir:       a.detDir,
				ExitCode:       exitCode,
				Stderr:         stderrText,
				InitDurationMs: time.Since(startTime).Milliseconds(),
				Success:        false,
				Reason:         fmt.Sprintf("ping send failed: %v", err),
			})
		}
		return fmt.Errorf("PaddleOCR sidecar failed health ping: %w (%s)", err, stderrText)
	}

	var pong struct {
		OK               bool   `json:"ok"`
		Version          string `json:"version"`
		PaddleVersion    string `json:"paddle_version"`
		PaddleOCRVersion string `json:"paddleocr_version"`
		Device           string `json:"device"`
		Error            string `json:"error"`
	}
	if err := a.recvLocked(ctx, &pong); err != nil {
		exitCode := a.killLocked()
		stderrText := stderrBuf.String()
		if a.diag != nil {
			a.diag.Record(DiagnosticRecord{
				EngineID:       EnginePaddleOCR,
				ModelID:        a.modelID,
				Operation:      "init_model",
				RuntimePath:    a.spec.Command,
				ModelDir:       a.detDir,
				ExitCode:       exitCode,
				Stderr:         stderrText,
				InitDurationMs: time.Since(startTime).Milliseconds(),
				Success:        false,
				Reason:         fmt.Sprintf("ping response failed: %v", err),
			})
		}
		return fmt.Errorf("PaddleOCR sidecar ping response failed: %w (%s)", err, stderrText)
	}
	if !pong.OK {
		exitCode := a.killLocked()
		stderrText := stderrBuf.String()
		if a.diag != nil {
			a.diag.Record(DiagnosticRecord{
				EngineID:       EnginePaddleOCR,
				ModelID:        a.modelID,
				Operation:      "init_model",
				RuntimePath:    a.spec.Command,
				ModelDir:       a.detDir,
				ExitCode:       exitCode,
				Stderr:         stderrText,
				InitDurationMs: time.Since(startTime).Milliseconds(),
				Success:        false,
				Reason:         pong.Error,
			})
		}
		return fmt.Errorf("PaddleOCR sidecar reported error: %s", pong.Error)
	}
	if pong.Version != "" {
		a.version = pong.Version
	}
	if pong.Device != "" {
		a.backend = pong.Device
	}
	return nil
}

func (a *PaddleAdapter) loadModel(ctx context.Context, modelID, detDir, recDir, device, lang string) (int64, error) {
	if lang == "" {
		lang = "en"
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cmd == nil || a.stdin == nil {
		return 0, errors.New("PaddleOCR sidecar is not running")
	}
	if err := a.sendLocked(ctx, map[string]any{
		"op":            "load_model",
		"model_id":      modelID,
		"det_model_dir": detDir,
		"rec_model_dir": recDir,
		"device":        device,
		"language":      lang,
	}); err != nil {
		_ = a.killLocked()
		return 0, err
	}
	var resp struct {
		OK             bool   `json:"ok"`
		Version        string `json:"version"`
		ModelID        string `json:"model_id"`
		Device         string `json:"device"`
		InitDurationMs int64  `json:"init_duration_ms"`
		Error          string `json:"error"`
	}
	if err := a.recvLocked(ctx, &resp); err != nil {
		_ = a.killLocked()
		return 0, err
	}
	if !resp.OK {
		return resp.InitDurationMs, errors.New(resp.Error)
	}
	if resp.Version != "" {
		a.version = resp.Version
	}
	if resp.Device != "" {
		a.backend = resp.Device
	}
	if resp.ModelID != "" && resp.ModelID != modelID {
		return 0, fmt.Errorf("requested %s but runtime loaded %s", modelID, resp.ModelID)
	}
	if resp.ModelID != "" {
		a.modelID = resp.ModelID
	}
	a.detDir = detDir
	a.recDir = recDir
	a.loaded = true
	return resp.InitDurationMs, nil
}

func (a *PaddleAdapter) sendLocked(ctx context.Context, payload any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = a.stdin.Write(b)
	return err
}

func (a *PaddleAdapter) recvLocked(ctx context.Context, out any) error {
	type scanRes struct {
		ok   bool
		data []byte
		err  error
	}
	ch := make(chan scanRes, 1)
	go func() {
		if a.stdout.Scan() {
			cp := make([]byte, len(a.stdout.Bytes()))
			copy(cp, a.stdout.Bytes())
			ch <- scanRes{ok: true, data: cp}
			return
		}
		ch <- scanRes{ok: false, err: a.stdout.Err()}
	}()

	select {
	case <-ctx.Done():
		_ = a.killLocked()
		return ctx.Err()
	case r := <-ch:
		if !r.ok {
			if r.err != nil {
				return r.err
			}
			return io.EOF
		}
		return json.Unmarshal(r.data, out)
	}
}

func (a *PaddleAdapter) killLocked() *int {
	if a.stdin != nil {
		_ = a.stdin.Close()
		a.stdin = nil
	}
	var exitCode *int
	if a.cmd != nil && a.cmd.Process != nil {
		_ = a.cmd.Process.Kill()
		waitErr := a.cmd.Wait()
		if waitErr != nil {
			exitCode = intPtr(exitCodeOf(waitErr))
		} else {
			exitCode = intPtr(0)
		}
	}
	a.cmd = nil
	a.stdout = nil
	a.loaded = false
	return exitCode
}

// Recognize sends an in-memory PNG to the local PaddleOCR sidecar over stdin/stdout,
// normalizes all coordinates back to the original screenshot dimensions, and clamps
// confidence scores to [0, 1].
func (a *PaddleAdapter) Recognize(ctx context.Context, img image.Image, opts document.OCROptions) (*models.OCRResult, error) {
	if img == nil {
		return nil, errors.New("ocr input image is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	start := time.Now()
	origW, origH := img.Bounds().Dx(), img.Bounds().Dy()
	if origW <= 0 || origH <= 0 {
		return &models.OCRResult{
			Engine:             a.Name(),
			EngineVersion:      a.version,
			ExecutionProvider:  a.backend,
			ImageWidth:         origW,
			ImageHeight:        origH,
			ConfidenceReported: true,
			DurationMs:         time.Since(start).Milliseconds(),
		}, nil
	}

	pre := Preprocess(img, opts.Preprocess)
	var pngBuf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&pngBuf, pre.Image); err != nil {
		return nil, fmt.Errorf("encode PNG for PaddleOCR: %w", err)
	}

	startCtx, scancel := context.WithTimeout(ctx, paddleStartupTimeout)
	defer scancel()
	if err := a.ensureStarted(startCtx); err != nil {
		return nil, err
	}

	lang := opts.Language
	if lang == "" {
		lang = a.cfg.Language
	}
	if lang == "" {
		lang = "en"
	}

	inferCtx, icancel := context.WithTimeout(ctx, paddleInferTimeout)
	defer icancel()

	a.mu.Lock()
	modelID := a.modelID
	detDir := a.detDir
	recDir := a.recDir
	backend := a.backend
	stderrBuf := a.stderr
	err := a.sendLocked(inferCtx, map[string]any{
		"op":            "recognize",
		"image_b64":     base64.StdEncoding.EncodeToString(pngBuf.Bytes()),
		"model_id":      modelID,
		"det_model_dir": detDir,
		"rec_model_dir": recDir,
		"language":      lang,
		"profile":       string(NormalizeProfile(string(a.cfg.Profile))),
		"device":        backend,
	})
	var resp struct {
		OK             bool   `json:"ok"`
		Error          string `json:"error"`
		Version        string `json:"version"`
		ModelID        string `json:"model_id"`
		Device         string `json:"device"`
		InitDurationMs int64  `json:"init_duration_ms"`
		Lines          []struct {
			Text       string  `json:"text"`
			Confidence float64 `json:"confidence"`
			BBox       struct {
				X      float64 `json:"x"`
				Y      float64 `json:"y"`
				Width  float64 `json:"width"`
				Height float64 `json:"height"`
			} `json:"bbox"`
			Words []struct {
				Text       string  `json:"text"`
				Confidence float64 `json:"confidence"`
				BBox       struct {
					X      float64 `json:"x"`
					Y      float64 `json:"y"`
					Width  float64 `json:"width"`
					Height float64 `json:"height"`
				} `json:"bbox"`
			} `json:"words"`
		} `json:"lines"`
	}
	if err == nil {
		err = a.recvLocked(inferCtx, &resp)
		if err == nil && resp.OK && resp.ModelID != "" && resp.ModelID != modelID {
			err = fmt.Errorf("expected inference from %s, received %s", modelID, resp.ModelID)
		}
	}
	if err != nil {
		exitCode := a.killLocked()
		stderrText := ""
		if stderrBuf != nil {
			stderrText = stderrBuf.String()
		}
		a.mu.Unlock()
		a.recordDiag(DiagnosticRecord{
			ModelID:    modelID,
			Operation:  "recognize",
			ExitCode:   exitCode,
			Stderr:     stderrText,
			DurationMs: time.Since(start).Milliseconds(),
			Success:    false,
			Reason:     err.Error(),
		})
		return nil, fmt.Errorf("PaddleOCR sidecar request failed: %w", err)
	}
	if resp.Device != "" {
		a.backend = resp.Device
	}
	if resp.Version != "" {
		a.version = resp.Version
	}
	if resp.ModelID != "" {
		a.modelID = resp.ModelID
	}
	backend = a.backend
	version := a.version
	a.mu.Unlock()

	if !resp.OK {
		a.recordDiag(DiagnosticRecord{
			ModelID:        modelID,
			Operation:      "recognize",
			Stderr:         a.stderrString(),
			InitDurationMs: resp.InitDurationMs,
			DurationMs:     time.Since(start).Milliseconds(),
			Success:        false,
			Reason:         resp.Error,
		})
		return nil, fmt.Errorf("PaddleOCR error: %s", resp.Error)
	}

	res := &models.OCRResult{
		Engine:             a.Name(),
		EngineVersion:      version,
		Language:           lang,
		ExecutionProvider:  backend,
		ImageWidth:         origW,
		ImageHeight:        origH,
		ConfidenceReported: true,
		Lines:              make([]models.OCRLine, 0, len(resp.Lines)),
	}

	var confSum float64
	var confN int
	for _, rl := range resp.Lines {
		line := models.OCRLine{
			Text:       strings.TrimSpace(rl.Text),
			Confidence: clampConfidence(rl.Confidence),
			BBox: models.BoundingBox{
				X:      int(math.Round(rl.BBox.X)),
				Y:      int(math.Round(rl.BBox.Y)),
				Width:  int(math.Round(rl.BBox.Width)),
				Height: int(math.Round(rl.BBox.Height)),
			},
		}
		for _, rw := range rl.Words {
			line.Words = append(line.Words, models.OCRWord{
				Text:       strings.TrimSpace(rw.Text),
				Confidence: clampConfidence(rw.Confidence),
				BBox: models.BoundingBox{
					X:      int(math.Round(rw.BBox.X)),
					Y:      int(math.Round(rw.BBox.Y)),
					Width:  int(math.Round(rw.BBox.Width)),
					Height: int(math.Round(rw.BBox.Height)),
				},
			})
		}
		if line.Confidence > 0 {
			confSum += line.Confidence
			confN++
		}
		res.Lines = append(res.Lines, line)
	}
	if confN > 0 {
		res.Confidence = confSum / float64(confN)
	}

	RescaleOCRResult(res, origW, origH, pre.ScaleX, pre.ScaleY)
	ensureResultBBox(res)
	res.DurationMs = time.Since(start).Milliseconds()

	a.recordDiag(DiagnosticRecord{
		ModelID:        a.modelID,
		Operation:      "recognize",
		RuntimeVersion: version,
		InitDurationMs: resp.InitDurationMs,
		DurationMs:     res.DurationMs,
		Success:        true,
	})
	return NormalizeResult(res), nil
}

// Close shuts down the sidecar process gracefully without leaving orphans.
func (a *PaddleAdapter) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	if a.cmd != nil && a.stdin != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = a.sendLocked(ctx, map[string]any{"op": "shutdown"})
		cancel()
	}
	_ = a.killLocked()
	return nil
}

func clampConfidence(c float64) float64 {
	if math.IsNaN(c) || math.IsInf(c, 0) || c < 0 {
		return 0
	}
	if c > 1 {
		if c <= 100 {
			return c / 100.0
		}
		return 1.0
	}
	return c
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
