package ocr

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed paddle_sidecar.py
var embeddedPaddleSidecarScript []byte

// Mutually compatible pinned package specs for PaddleOCR 3.x on Windows x64 Python 3.10–3.12 (CPU).
// Pixel to Structure NEVER downloads or installs Python automatically.
const (
	paddleCPUIndexURL         = "https://www.paddlepaddle.org.cn/packages/stable/cpu/"
	paddlePaddlePinnedVersion = "3.0.0"
	paddleOCRPinnedVersion    = "3.1.1"
	paddleXPinVersion         = "3.1.0"
	pillowPinnedSpec          = "pillow==11.3.0"
	numpyPinnedSpec           = "numpy==1.26.4"
)

// PaddleRuntimeManifest records verified runtime metadata persisted inside the paddle_ocr dir.
type PaddleRuntimeManifest struct {
	Kind             string `json:"kind"` // "binary", "venv", "user_python"
	Executable       string `json:"executable"`
	BasePythonPath   string `json:"base_python_path,omitempty"`
	Script           string `json:"script,omitempty"`
	PythonVersion    string `json:"python_version,omitempty"`
	PythonOK         bool   `json:"python_ok"`
	PaddleVersion    string `json:"paddle_version,omitempty"`
	PaddleOK         bool   `json:"paddle_ok"`
	PaddleOCRVersion string `json:"paddleocr_version,omitempty"`
	PaddleOCROK      bool   `json:"paddleocr_ok"`
	PaddleXVersion   string `json:"paddlex_version,omitempty"`
	PillowOK         bool   `json:"pillow_ok"`
	NumpyOK          bool   `json:"numpy_ok"`
	Device           string `json:"device"`
	LastTestPassed   bool   `json:"last_test_passed"`
	LastTestMs       int64  `json:"last_test_ms,omitempty"`
	LastTestText     string `json:"last_test_text,omitempty"`
	LastError        string `json:"last_error,omitempty"`
	InstalledAt      string `json:"installed_at"`
}

// PaddleRuntimeStatus summarizes live verification of the isolated PaddleOCR runtime.
type PaddleRuntimeStatus struct {
	Kind             string `json:"kind"` // "binary", "venv", "user_python", ""
	Executable       string `json:"executable,omitempty"`
	Script           string `json:"script,omitempty"`
	PythonExists     bool   `json:"python_exists"`
	PythonVersion    string `json:"python_version,omitempty"`
	PaddleInstalled  bool   `json:"paddle_installed"`
	PaddleVersion    string `json:"paddle_version,omitempty"`
	PaddleOCRInst    bool   `json:"paddleocr_installed"`
	PaddleOCRVersion string `json:"paddleocr_version,omitempty"`
	PaddleXInstalled bool   `json:"paddlex_installed"`
	PaddleXVersion   string `json:"paddlex_version,omitempty"`
	PillowInstalled  bool   `json:"pillow_installed"`
	NumpyInstalled   bool   `json:"numpy_installed"`
	Compatible       bool   `json:"compatible"`
	Valid            bool   `json:"valid"`
	LastTestPassed   bool   `json:"last_test_passed"`
	LastTestMs       int64  `json:"last_test_ms,omitempty"`
	ErrorCode        string `json:"error_code,omitempty"`
	ErrorMessage     string `json:"error_message,omitempty"`
}

// PaddleModelDirs holds validated extracted det/rec model directories for a specific model ID.
type PaddleModelDirs struct {
	ModelID     string
	Profile     EngineProfile
	RootDir     string
	DetDir      string
	RecDir      string
	DetExists   bool
	RecExists   bool
	ConfigValid bool
	Valid       bool
	Err         error
}

// ResolvePaddleModelID converts an EngineConfig into a canonical PaddleOCR catalog model ID.
func ResolvePaddleModelID(cfg EngineConfig) string {
	id := strings.TrimSpace(cfg.ModelID)
	if id != "" {
		return id
	}
	if NormalizeProfile(string(cfg.Profile)) == ProfileAccuracy {
		return "ppocr-v5-server"
	}
	return "ppocr-v5-mobile"
}

// paddleModelSubdir maps a canonical PaddleOCR model ID to its directory name under models/.
func paddleModelSubdir(modelID string) (string, EngineProfile) {
	switch strings.ToLower(strings.TrimSpace(modelID)) {
	case "ppocr-v5-server", "accuracy":
		return "accuracy", ProfileAccuracy
	default:
		return "lightweight", ProfileLightweight
	}
}

func paddleRuntimeManifestPath(modelsDir string) string {
	return filepath.Join(EngineDir(modelsDir, EnginePaddleOCR), "runtime-manifest.json")
}

// ReadPaddleRuntimeManifest loads runtime-manifest.json if present.
func ReadPaddleRuntimeManifest(modelsDir string) (PaddleRuntimeManifest, bool) {
	data, err := os.ReadFile(paddleRuntimeManifestPath(modelsDir))
	if err != nil {
		return PaddleRuntimeManifest{}, false
	}
	var m PaddleRuntimeManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return PaddleRuntimeManifest{}, false
	}
	return m, true
}

func writePaddleRuntimeManifest(modelsDir string, m PaddleRuntimeManifest) error {
	dir := EngineDir(modelsDir, EnginePaddleOCR)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if m.InstalledAt == "" {
		m.InstalledAt = time.Now().UTC().Format(time.RFC3339)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := paddleRuntimeManifestPath(modelsDir) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, paddleRuntimeManifestPath(modelsDir))
}

func updatePaddleManifestTestResult(modelsDir string, passed bool, ms int64, text, errMsg string) {
	m, ok := ReadPaddleRuntimeManifest(modelsDir)
	if !ok {
		return
	}
	m.LastTestPassed = passed
	m.LastTestMs = ms
	m.LastTestText = text
	m.LastError = errMsg
	_ = writePaddleRuntimeManifest(modelsDir, m)
}

// findPaddleExecutable discovers the inference executable for PaddleOCR:
//  1. Optional standalone packaged sidecar binary (paddleocr-sidecar.exe).
//  2. App-managed venv created from the user's EXISTING Python installation.
//  3. Previously verified user-selected Python executable (reused when compatible packages exist).
//
// Never auto-downloads Python and never guesses an arbitrary system Python.
func findPaddleExecutable(modelsDir string) (kind, exe, script string) {
	dir := EngineDir(modelsDir, EnginePaddleOCR)
	sc := filepath.Join(dir, "paddle_sidecar.py")
	bin := filepath.Join(dir, "paddleocr-sidecar.exe")
	if fileExists(bin) {
		return "binary", bin, ""
	}
	venvPy := paddleVenvPython(modelsDir)
	if fileExists(venvPy) {
		return "venv", venvPy, sc
	}
	if man, ok := ReadPaddleRuntimeManifest(modelsDir); ok && man.Kind == "user_python" && fileExists(man.Executable) {
		return "user_python", man.Executable, sc
	}
	return "", "", ""
}

// isCompatibleMajorVersion checks whether a version string like "3.1.1" has major >= minMajor.
func isCompatibleMajorVersion(ver string, minMajor int) bool {
	ver = strings.TrimSpace(ver)
	if ver == "" {
		return false
	}
	parts := strings.Split(ver, ".")
	maj, err := strconv.Atoi(parts[0])
	if err != nil {
		return false
	}
	return maj >= minMajor
}

func paddlePythonSitePackagesDir(kind, executable string) string {
	root := filepath.Dir(executable)
	if kind == "venv" && strings.EqualFold(filepath.Base(root), "Scripts") {
		root = filepath.Dir(root)
	}
	return filepath.Join(root, "Lib", "site-packages")
}

// inspectPaddleRuntimeFast checks runtime executable + manifest without spawning Python
// (used for fast UI status refreshes). If python.exe exists without a valid manifest or
// site-packages\paddleocr, it honestly reports the specific missing component!
func inspectPaddleRuntimeFast(modelsDir string) PaddleRuntimeStatus {
	kind, exe, script := findPaddleExecutable(modelsDir)
	st := PaddleRuntimeStatus{
		Kind:       kind,
		Executable: exe,
		Script:     script,
	}
	if exe == "" {
		st.ErrorCode = "python_missing"
		st.ErrorMessage = "Python 3.10–3.12 (64-bit) required — select an existing Python installation and click Install Dependencies."
		return st
	}
	st.PythonExists = true

	if kind == "binary" {
		st.PaddleInstalled = true
		st.PaddleOCRInst = true
		st.PaddleXInstalled = true
		st.PillowInstalled = true
		st.NumpyInstalled = true
		st.Compatible = true
		st.Valid = true
		if man, ok := ReadPaddleRuntimeManifest(modelsDir); ok {
			st.LastTestPassed = man.LastTestPassed
			st.LastTestMs = man.LastTestMs
		}
		return st
	}

	// Check site-packages directory presence directly so partial/broken installs never look Ready.
	siteDir := paddlePythonSitePackagesDir(kind, exe)
	hasPaddleDir := dirExists(filepath.Join(siteDir, "paddle"))
	hasPaddleOCRDir := dirExists(filepath.Join(siteDir, "paddleocr"))
	hasPaddleXDir := dirExists(filepath.Join(siteDir, "paddlex"))
	hasPILDir := dirExists(filepath.Join(siteDir, "PIL"))
	hasNumpyDir := dirExists(filepath.Join(siteDir, "numpy"))

	man, hasMan := ReadPaddleRuntimeManifest(modelsDir)
	if hasMan {
		st.PythonVersion = man.PythonVersion
		st.PaddleVersion = man.PaddleVersion
		st.PaddleOCRVersion = man.PaddleOCRVersion
		st.PaddleXVersion = man.PaddleXVersion
		st.LastTestPassed = man.LastTestPassed
		st.LastTestMs = man.LastTestMs
	}

	st.PaddleInstalled = (hasMan && man.PaddleOK) || hasPaddleDir
	if !hasPaddleDir && hasMan && !man.PaddleOK {
		st.PaddleInstalled = false
	}
	st.PaddleOCRInst = (hasMan && man.PaddleOCROK) || hasPaddleOCRDir
	if !hasPaddleOCRDir && hasMan && !man.PaddleOCROK {
		st.PaddleOCRInst = false
	}
	st.PaddleXInstalled = (hasMan && man.PaddleXVersion != "") || hasPaddleXDir
	st.PillowInstalled = (hasMan && man.PillowOK) || hasPILDir
	st.NumpyInstalled = (hasMan && man.NumpyOK) || hasNumpyDir

	// Even if manifest claims OK, missing actual package directories must fail honestly.
	if !hasPaddleOCRDir {
		st.PaddleOCRInst = false
		st.ErrorCode = "paddleocr_missing"
		st.ErrorMessage = fmt.Sprintf("PaddleOCR package missing in isolated runtime (%s)", siteDir)
		return st
	}
	if !hasPaddleDir {
		st.PaddleInstalled = false
		st.ErrorCode = "paddlepaddle_missing"
		st.ErrorMessage = fmt.Sprintf("PaddlePaddle package missing in isolated runtime (%s)", siteDir)
		return st
	}
	if !hasPaddleXDir {
		st.PaddleXInstalled = false
		st.ErrorCode = "paddlex_missing"
		st.ErrorMessage = fmt.Sprintf("PaddleX package missing in isolated runtime (%s)", siteDir)
		return st
	}
	if !hasPILDir || !hasNumpyDir {
		st.ErrorCode = "deps_missing"
		st.ErrorMessage = "Required image dependencies (Pillow/NumPy) missing in isolated runtime"
		return st
	}
	if !hasMan || st.PaddleXVersion == "" || !exactInstalledVersion(st.PaddleXVersion, paddleXPinVersion) {
		st.ErrorCode = "incompatible_version"
		if st.PaddleXVersion == "" {
			st.ErrorMessage = fmt.Sprintf("PaddleX version is unverified; PaddleOCR %s requires PaddleX %s. Reinstall PaddleOCR dependencies.", paddleOCRPinnedVersion, paddleXPinVersion)
		} else {
			st.ErrorMessage = fmt.Sprintf("Incompatible runtime version: PaddleX %s found (PaddleOCR %s requires PaddleX %s)", st.PaddleXVersion, paddleOCRPinnedVersion, paddleXPinVersion)
		}
		return st
	}
	if hasMan && st.PaddleOCRVersion != "" && !isCompatibleMajorVersion(st.PaddleOCRVersion, 3) {
		st.ErrorCode = "incompatible_version"
		st.ErrorMessage = fmt.Sprintf("Incompatible runtime version: PaddleOCR %s found (PP-OCRv5 requires 3.x)", st.PaddleOCRVersion)
		return st
	}
	st.Compatible = true
	st.Valid = true
	return st
}

// ValidatePaddleRuntime runs a REAL Python import probe against the isolated executable
// and returns exact per-package status and actionable error codes.
func ValidatePaddleRuntime(ctx context.Context, modelsDir string) PaddleRuntimeStatus {
	kind, exe, script := findPaddleExecutable(modelsDir)
	st := PaddleRuntimeStatus{
		Kind:       kind,
		Executable: exe,
		Script:     script,
	}
	if exe == "" {
		st.ErrorCode = "python_missing"
		st.ErrorMessage = "Python 3.10–3.12 (64-bit) required — select an existing Python installation and click Install Dependencies."
		return st
	}
	st.PythonExists = true
	if kind == "binary" {
		st.PaddleInstalled = true
		st.PaddleOCRInst = true
		st.PaddleXInstalled = true
		st.PillowInstalled = true
		st.NumpyInstalled = true
		st.Compatible = true
		st.Valid = true
		return st
	}

	probeCode := strings.Join([]string{
		"import importlib.metadata as metadata, json, os, sys",
		"root = os.path.dirname(os.path.abspath(sys.executable))",
		"if os.path.basename(root).lower() == 'scripts': root = os.path.dirname(root)",
		"sp = os.path.join(root, 'Lib', 'site-packages')",
		"if os.path.isdir(sp) and sp not in sys.path: sys.path.insert(0, sp)",
		"out = {'python_version': sys.version.split()[0], 'paddle_ok': False, 'paddle_version': '', 'paddleocr_ok': False, 'paddleocr_version': '', 'paddlex_ok': False, 'paddlex_version': '', 'pil_ok': False, 'numpy_ok': False}",
		"try:\n import paddle\n out['paddle_ok']=True\n out['paddle_version']=getattr(paddle,'__version__','')\nexcept Exception as e:\n out['paddle_err']=str(e)",
		"try:\n import paddleocr\n out['paddleocr_ok']=True\n out['paddleocr_version']=getattr(paddleocr,'__version__','')\nexcept Exception as e:\n out['paddleocr_err']=str(e)",
		"try:\n out['paddlex_version']=metadata.version('paddlex')\n out['paddlex_ok']=True\nexcept Exception as e:\n out['paddlex_err']=str(e)",
		"try:\n import PIL\n out['pil_ok']=True\nexcept Exception as e:\n out['pil_err']=str(e)",
		"try:\n import numpy\n out['numpy_ok']=True\nexcept Exception as e:\n out['numpy_err']=str(e)",
		"print(json.dumps(out))",
	}, "\n")

	pctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, exe, "-c", probeCode)
	cmd.Dir = EngineDir(modelsDir, EnginePaddleOCR)
	cmd.Env = isolatedPythonEnv()
	hideWindowIfSupported(cmd)
	stderrBuf := newBoundedBuffer(maxStderrTailBytes)
	cmd.Stderr = stderrBuf
	started := time.Now()
	out, err := cmd.Output()
	if err != nil {
		st.ErrorCode = "runtime_crash"
		detail := stderrBuf.String()
		if strings.TrimSpace(detail) == "" {
			detail = string(out)
		}
		st.ErrorMessage = fmt.Sprintf("Failed to run Python runtime probe (exit %d): %s", exitCodeOf(err), compactErr(detail, err))
		if pctx.Err() != nil {
			st.ErrorMessage = fmt.Sprintf("Python import check interrupted after %s: %v", time.Since(started).Round(time.Second), pctx.Err())
		}
		return st
	}

	var parsed struct {
		PythonVersion    string `json:"python_version"`
		PaddleOK         bool   `json:"paddle_ok"`
		PaddleVersion    string `json:"paddle_version"`
		PaddleErr        string `json:"paddle_err"`
		PaddleOCROK      bool   `json:"paddleocr_ok"`
		PaddleOCRVersion string `json:"paddleocr_version"`
		PaddleOCRErr     string `json:"paddleocr_err"`
		PaddleXOK        bool   `json:"paddlex_ok"`
		PaddleXVersion   string `json:"paddlex_version"`
		PaddleXErr       string `json:"paddlex_err"`
		PILOK            bool   `json:"pil_ok"`
		PILErr           string `json:"pil_err"`
		NumpyOK          bool   `json:"numpy_ok"`
		NumpyErr         string `json:"numpy_err"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &parsed); err != nil {
		st.ErrorCode = "runtime_crash"
		st.ErrorMessage = fmt.Sprintf("Invalid runtime probe response: %v", err)
		return st
	}

	st.PythonVersion = parsed.PythonVersion
	st.PaddleInstalled = parsed.PaddleOK
	st.PaddleVersion = parsed.PaddleVersion
	st.PaddleOCRInst = parsed.PaddleOCROK
	st.PaddleOCRVersion = parsed.PaddleOCRVersion
	st.PaddleXInstalled = parsed.PaddleXOK
	st.PaddleXVersion = parsed.PaddleXVersion
	st.PillowInstalled = parsed.PILOK
	st.NumpyInstalled = parsed.NumpyOK

	switch {
	case !parsed.PaddleOK:
		st.ErrorCode = "paddlepaddle_missing"
		st.ErrorMessage = fmt.Sprintf("PaddlePaddle import failed (%s)", parsed.PaddleErr)
	case !parsed.PaddleOCROK:
		st.ErrorCode = "paddleocr_missing"
		st.ErrorMessage = fmt.Sprintf("PaddleOCR import failed (%s)", parsed.PaddleOCRErr)
	case !parsed.PaddleXOK:
		st.ErrorCode = "paddlex_missing"
		st.ErrorMessage = fmt.Sprintf("PaddleX package missing (%s)", parsed.PaddleXErr)
	case !parsed.PILOK:
		st.ErrorCode = "deps_missing"
		st.ErrorMessage = fmt.Sprintf("Pillow package missing (%s)", parsed.PILErr)
	case !parsed.NumpyOK:
		st.ErrorCode = "deps_missing"
		st.ErrorMessage = fmt.Sprintf("NumPy package missing (%s)", parsed.NumpyErr)
	case parsed.PaddleOCRVersion != "" && !isCompatibleMajorVersion(parsed.PaddleOCRVersion, 3):
		st.ErrorCode = "incompatible_version"
		st.ErrorMessage = fmt.Sprintf("Incompatible runtime version: PaddleOCR %s (PP-OCRv5 requires 3.x)", parsed.PaddleOCRVersion)
	case !exactInstalledVersion(parsed.PaddleXVersion, paddleXPinVersion):
		st.ErrorCode = "incompatible_version"
		st.ErrorMessage = fmt.Sprintf("Incompatible runtime version: PaddleX %s found (PaddleOCR %s requires PaddleX %s)", parsed.PaddleXVersion, paddleOCRPinnedVersion, paddleXPinVersion)
	default:
		st.Compatible = true
		st.Valid = true
	}

	previous, _ := ReadPaddleRuntimeManifest(modelsDir)
	if kind == "venv" {
		if base := venvBasePython(paddleVenvDir(modelsDir)); base != "" {
			previous.BasePythonPath = base
		}
	}
	_ = writePaddleRuntimeManifest(modelsDir, PaddleRuntimeManifest{
		BasePythonPath:   previous.BasePythonPath,
		Kind:             kind,
		Executable:       exe,
		Script:           script,
		PythonVersion:    st.PythonVersion,
		PythonOK:         st.PythonExists,
		PaddleVersion:    st.PaddleVersion,
		PaddleOK:         st.PaddleInstalled,
		PaddleOCRVersion: st.PaddleOCRVersion,
		PaddleOCROK:      st.PaddleOCRInst,
		PaddleXVersion:   st.PaddleXVersion,
		PillowOK:         st.PillowInstalled,
		NumpyOK:          st.NumpyInstalled,
		Device:           "cpu",
		LastError:        st.ErrorMessage,
	})
	return st
}

// isolatedPythonEnv prevents pip and python from leaking into or loading global/user site-packages.
func isolatedPythonEnv() []string {
	env := make([]string, 0, len(os.Environ())+7)
	for _, kv := range os.Environ() {
		upper := strings.ToUpper(kv)
		if strings.HasPrefix(upper, "PYTHONPATH=") ||
			strings.HasPrefix(upper, "PYTHONHOME=") ||
			strings.HasPrefix(upper, "PYTHONUSERBASE=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"PYTHONNOUSERSITE=1",
		"PYTHONUNBUFFERED=1",
		"PYTHONIOENCODING=utf-8",
		"PIP_DISABLE_PIP_VERSION_CHECK=1",
		"PADDLE_PDX_DISABLE_MODEL_SOURCE_CHECK=True",
		"DISABLE_MODEL_SOURCE_CHECK=True",
		"FLAGS_use_mkldnn=0",
		"GLOG_minloglevel=3",
	)
}

// deployEmbeddedPaddleSidecar writes the latest embedded paddle_sidecar.py to the engine dir
// whenever missing or out of date so script/Go protocol versions never drift apart.
func deployEmbeddedPaddleSidecar(modelsDir string) (string, error) {
	dir := EngineDir(modelsDir, EnginePaddleOCR)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create PaddleOCR engine dir: %w", err)
	}
	scriptPath := filepath.Join(dir, "paddle_sidecar.py")
	if existing, err := os.ReadFile(scriptPath); err == nil && bytes.Equal(existing, embeddedPaddleSidecarScript) {
		return scriptPath, nil
	}
	tmp := scriptPath + ".tmp"
	if err := os.WriteFile(tmp, embeddedPaddleSidecarScript, 0o644); err != nil {
		return "", fmt.Errorf("write paddle_sidecar.py: %w", err)
	}
	if err := os.Rename(tmp, scriptPath); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("install paddle_sidecar.py: %w", err)
	}
	return scriptPath, nil
}

// hasPaddleModelFiles checks whether dir contains valid Paddle Inference model files
// (Paddle 3.x inference.json + inference.pdiparams OR legacy inference.pdmodel + inference.pdiparams).
func hasPaddleModelFiles(dir string) bool {
	if !dirExists(dir) {
		return false
	}
	if !fileExists(filepath.Join(dir, "inference.pdiparams")) {
		return false
	}
	return fileExists(filepath.Join(dir, "inference.json")) || fileExists(filepath.Join(dir, "inference.pdmodel"))
}

// findModelSubdirWithFiles locates a directory containing Paddle inference files under root
// (supporting both flat extraction and single nested folder from upstream .tar archives).
func findModelSubdirWithFiles(root string) string {
	if hasPaddleModelFiles(root) {
		return root
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		cand := filepath.Join(root, e.Name())
		if hasPaddleModelFiles(cand) {
			return cand
		}
	}
	return ""
}

// inspectPaddleModelDirs reports whether extracted det/rec inference files exist and are valid.
func inspectPaddleModelDirs(modelsDir, modelID string) PaddleModelDirs {
	sub, prof := paddleModelSubdir(modelID)
	root := filepath.Join(EngineDir(modelsDir, EnginePaddleOCR), "models", sub)
	out := PaddleModelDirs{
		ModelID: modelID,
		Profile: prof,
		RootDir: root,
	}
	if !dirExists(root) {
		out.Err = fmt.Errorf("model directory %q does not exist", root)
		return out
	}
	if fileExists(filepath.Join(root, "corrupted.flag")) {
		out.Err = fmt.Errorf("model %s is marked corrupted — retry download required", modelID)
		return out
	}

	detDir := findModelSubdirWithFiles(filepath.Join(root, "det"))
	recDir := findModelSubdirWithFiles(filepath.Join(root, "rec"))
	if detDir == "" || recDir == "" {
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := strings.ToLower(e.Name())
			full := filepath.Join(root, e.Name())
			if detDir == "" && strings.Contains(name, "det") && hasPaddleModelFiles(full) {
				detDir = full
			}
			if recDir == "" && strings.Contains(name, "rec") && hasPaddleModelFiles(full) {
				recDir = full
			}
		}
	}
	out.DetDir = detDir
	out.RecDir = recDir
	out.DetExists = detDir != ""
	out.RecExists = recDir != ""
	out.ConfigValid = out.DetExists && out.RecExists
	out.Valid = out.ConfigValid
	if !out.DetExists {
		out.Err = fmt.Errorf("Detection model missing for %s (not extracted or incomplete in %s)", modelID, root)
	} else if !out.RecExists {
		out.Err = fmt.Errorf("Recognition model missing for %s (not extracted or incomplete in %s)", modelID, root)
	}
	return out
}

// hasDownloadedPaddleModelArchives reports whether det & rec .tar archives exist on disk.
func hasDownloadedPaddleModelArchives(modelsDir, modelID string) (detTar, recTar string, ok bool) {
	sub, _ := paddleModelSubdir(modelID)
	root := filepath.Join(EngineDir(modelsDir, EnginePaddleOCR), "models", sub)
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", "", false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.ToLower(e.Name())
		if !strings.HasSuffix(name, ".tar") {
			continue
		}
		info, err := e.Info()
		if err != nil || info.Size() == 0 {
			continue
		}
		full := filepath.Join(root, e.Name())
		if strings.Contains(name, "det") && detTar == "" {
			detTar = full
		}
		if strings.Contains(name, "rec") && recTar == "" {
			recTar = full
		}
	}
	return detTar, recTar, detTar != "" && recTar != ""
}

// EnsurePaddleModelExtracted extracts downloaded det/rec .tar archives if needed and
// verifies both directories contain valid Paddle Inference files.
func EnsurePaddleModelExtracted(modelsDir, modelID string) (PaddleModelDirs, error) {
	dirs := inspectPaddleModelDirs(modelsDir, modelID)
	if dirs.Valid {
		return dirs, nil
	}
	if fileExists(filepath.Join(dirs.RootDir, "corrupted.flag")) {
		return dirs, dirs.Err
	}
	detTar, recTar, _ := hasDownloadedPaddleModelArchives(modelsDir, modelID)
	if detTar == "" {
		return dirs, fmt.Errorf("Detection model missing for %s — download the model archive first", modelID)
	}
	if recTar == "" {
		return dirs, fmt.Errorf("Recognition model missing for %s — download the model archive first", modelID)
	}
	if err := extractModelArchive(detTar, filepath.Join(dirs.RootDir, "det")); err != nil {
		return dirs, fmt.Errorf("extract detection model %s: %w", filepath.Base(detTar), err)
	}
	if err := extractModelArchive(recTar, filepath.Join(dirs.RootDir, "rec")); err != nil {
		return dirs, fmt.Errorf("extract recognition model %s: %w", filepath.Base(recTar), err)
	}
	dirs = inspectPaddleModelDirs(modelsDir, modelID)
	if !dirs.Valid {
		return dirs, dirs.Err
	}
	return dirs, nil
}

// A truncated archive must not be reused as a completed download on Retry.
func extractModelArchive(path, dest string) error {
	err := extractTarSafely(path, dest)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		partial := path + ".part"
		if !fileExists(partial) {
			if moveErr := os.Rename(path, partial); moveErr != nil {
				return fmt.Errorf("save incomplete archive: %w", moveErr)
			}
		} else {
			if moveErr := os.Rename(path, path+".incomplete"); moveErr != nil {
				return fmt.Errorf("isolate incomplete archive: %w", moveErr)
			}
		}
		return fmt.Errorf("incomplete archive, retry to resume: %w", err)
	}
	return err
}

// extractTarSafely extracts a .tar archive into destDir with zip-slip path traversal protection.
func extractTarSafely(tarPath, destDir string) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)

	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.FromSlash(strings.TrimPrefix(hdr.Name, "./"))
		if name == "" || name == "." {
			continue
		}
		target := filepath.Clean(filepath.Join(destDir, name))
		if target != filepath.Clean(destDir) && !strings.HasPrefix(target, cleanDest) {
			return fmt.Errorf("unsafe tar entry path: %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				_ = os.Remove(target)
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		}
	}
}

// extractZipSafely extracts a .zip archive into destDir with zip-slip path traversal protection.
func extractZipSafely(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	root := filepath.Clean(destDir)
	cleanDest := root + string(os.PathSeparator)
	for _, file := range zr.File {
		name := filepath.FromSlash(file.Name)
		target := filepath.Clean(filepath.Join(root, name))
		if target != root && !strings.HasPrefix(target, cleanDest) {
			return fmt.Errorf("unsafe zip entry path: %q", file.Name)
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if file.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsupported symlink in zip archive: %q", file.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		src, err := file.Open()
		if err != nil {
			return err
		}
		dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = src.Close()
			return err
		}
		_, copyErr := io.Copy(dst, src)
		closeDstErr := dst.Close()
		closeSrcErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeDstErr != nil {
			return closeDstErr
		}
		if closeSrcErr != nil {
			return closeSrcErr
		}
	}
	return nil
}

// boundedBuffer retains the last maxBytes written while remaining safe for concurrent use.
type boundedBuffer struct {
	mu       sync.Mutex
	buf      []byte
	maxBytes int
}

func newBoundedBuffer(maxBytes int) *boundedBuffer {
	return &boundedBuffer{maxBytes: maxBytes}
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.maxBytes {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-b.maxBytes:]...)
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(string(b.buf))
}

func (b *boundedBuffer) Reset() {
	b.mu.Lock()
	b.buf = nil
	b.mu.Unlock()
}

func runLoggedCommand(ctx context.Context, dir, exe string, args []string) (int, string, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	cmd.Env = isolatedPythonEnv()
	hideWindowIfSupported(cmd)
	stderrBuf := newBoundedBuffer(maxStderrTailBytes)
	stdoutBuf := newBoundedBuffer(maxStderrTailBytes)
	cmd.Stderr = stderrBuf
	cmd.Stdout = stdoutBuf
	err := cmd.Run()
	if err != nil {
		combined := stderrBuf.String()
		if combined == "" {
			combined = stdoutBuf.String()
		}
		return exitCodeOf(err), combined, err
	}
	return 0, stderrBuf.String(), nil
}

func exitCodeOf(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func compactErr(stderr string, err error) string {
	s := strings.TrimSpace(stderr)
	if s != "" {
		lines := strings.Split(s, "\n")
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		return strings.Join(lines, " | ")
	}
	return err.Error()
}
