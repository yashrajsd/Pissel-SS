package ocr

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DependencyItem describes a single Python package required by an optional OCR engine.
type DependencyItem struct {
	Name             string `json:"name"`
	ImportName       string `json:"import_name"`
	PinnedSpec       string `json:"pinned_spec"`
	InstalledVersion string `json:"installed_version,omitempty"`
	AlreadySatisfied bool   `json:"already_satisfied"`
	ApproxDownloadMB string `json:"approx_download_mb"`
	Description      string `json:"description"`
}

// DependencyPlan summarizes exact requirements, installed vs missing packages, and
// transparent storage/download estimates BEFORE asking the user for approval.
type DependencyPlan struct {
	EngineID              EngineID             `json:"engine_id"`
	EngineName            string               `json:"engine_name"`
	PythonRequired        bool                 `json:"python_required"`
	SupportedPython       string               `json:"supported_python"`
	PythonDetected        bool                 `json:"python_detected"`
	PythonCompatible      bool                 `json:"python_compatible"`
	SelectedPython        string               `json:"selected_python,omitempty"`
	SelectedPythonVersion string               `json:"selected_python_version,omitempty"`
	SelectedPythonNote    string               `json:"selected_python_note,omitempty"`
	DetectedPythons       []PythonInstallation `json:"detected_pythons,omitempty"`
	VenvPath              string               `json:"venv_path,omitempty"`
	VenvExists            bool                 `json:"venv_exists"`
	ReusingGlobalEnv      bool                 `json:"reusing_global_env"`
	Packages              []DependencyItem     `json:"packages,omitempty"`
	ApproxDownloadSummary string               `json:"approx_download_summary"`
	ModelDownloadSummary  string               `json:"model_download_summary"`
	ExpectedDiskUsage     string               `json:"expected_disk_usage"`
	ApproxRAMBudget       string               `json:"approx_ram_budget"`
	GPUOptional           bool                 `json:"gpu_optional"`
	AllSatisfied          bool                 `json:"all_satisfied"`
	CanInstallDeps        bool                 `json:"can_install_deps"`
	InstallBlockedReason  string               `json:"install_blocked_reason,omitempty"`
	InfoNotice            string               `json:"info_notice"`
}

func paddleVenvDir(modelsDir string) string {
	return filepath.Join(EngineDir(modelsDir, EnginePaddleOCR), "venv")
}

func paddleVenvPython(modelsDir string) string {
	return filepath.Join(paddleVenvDir(modelsDir), "Scripts", "python.exe")
}

// BuildDependencyPlan inspects existing system Python installations and the engine's
// managed venv (if present) to produce a transparent, honest installation plan.
func BuildDependencyPlan(ctx context.Context, engineID EngineID, modelsDir, preferredPython string) DependencyPlan {
	id := NormalizeEngineID(string(engineID))
	if modelsDir == "" {
		modelsDir = DefaultModelsDir()
	}

	switch id {
	case EngineWindowsOCR:
		return DependencyPlan{
			EngineID:              EngineWindowsOCR,
			EngineName:            "Windows OCR",
			PythonRequired:        false,
			ApproxDownloadSummary: "0 MB (built into Windows 10/11)",
			ModelDownloadSummary:  "0 MB",
			ExpectedDiskUsage:     "0 MB",
			ApproxRAMBudget:       "~20–60 MB",
			AllSatisfied:          true,
			InfoNotice:            "Native Windows engine — no additional installation required.",
		}
	case EngineTesseract:
		exe := findTesseractBinary(modelsDir)
		return DependencyPlan{
			EngineID:              EngineTesseract,
			EngineName:            "Tesseract OCR",
			PythonRequired:        false,
			ApproxDownloadSummary: "~30–60 MB standalone binary (external install)",
			ModelDownloadSummary:  "~1–4 MB per tessdata_fast language pack",
			ExpectedDiskUsage:     "~35–80 MB",
			ApproxRAMBudget:       "~80–250 MB",
			AllSatisfied:          exe != "",
			CanInstallDeps:        false,
			InfoNotice:            "Standalone Windows engine — no Python required. Language packs are downloaded separately.",
		}
	}

	installs := DiscoverPythonInstallations(ctx, preferredPython)
	chosen, found := PickBestPython(installs, preferredPython)
	plan := DependencyPlan{
		EngineID:        id,
		PythonRequired:  true,
		SupportedPython: "Python 3.10–3.12 (64-bit)",
		DetectedPythons: installs,
		PythonDetected:  found,
		InfoNotice:      "Requires Python 3.10–3.12 (64-bit). Pixel Structure will use your existing Python installation in an isolated venv. Python will not be downloaded automatically.",
	}
	if found {
		plan.SelectedPython = chosen.Path
		plan.SelectedPythonVersion = chosen.Version
		plan.SelectedPythonNote = chosen.CompatibilityNotes
		plan.PythonCompatible = chosen.CompatiblePaddle
	}

	// Select target engine package specs (honest approximate download estimates).
	switch id {
	case EnginePaddleOCR:
		plan.EngineName = "PaddleOCR (PP-OCRv5)"
		plan.VenvPath = paddleVenvDir(modelsDir)
		plan.VenvExists = fileExists(paddleVenvPython(modelsDir))
		plan.ModelDownloadSummary = "~21 MB (PP-OCRv5 Mobile) / ~175 MB (PP-OCRv5 Server) — downloaded separately"
		plan.ExpectedDiskUsage = "~600–900 MB for dependencies (separate from models)"
		plan.ApproxRAMBudget = "~1.5–2.5 GB RAM (CPU)"
		plan.Packages = paddleRequirements()
	case EngineEasyOCR:
		plan.EngineName = "EasyOCR"
		plan.VenvPath = filepath.Join(EngineDir(modelsDir, EngineEasyOCR), "venv")
		plan.VenvExists = fileExists(filepath.Join(plan.VenvPath, "Scripts", "python.exe"))
		plan.ModelDownloadSummary = "~100–400 MB per language pack — downloaded separately"
		plan.ExpectedDiskUsage = "~800 MB–2.5 GB (includes PyTorch)"
		plan.ApproxRAMBudget = "~2.0–4.0 GB RAM"
		plan.Packages = []DependencyItem{
			{Name: "torch", ImportName: "torch", PinnedSpec: "torch==2.6.0", ApproxDownloadMB: "~200 MB (CPU)", Description: "PyTorch CPU inference backend"},
			{Name: "easyocr", ImportName: "easyocr", PinnedSpec: "easyocr==1.7.2", ApproxDownloadMB: "~5–15 MB (+ OpenCV/scipy)", Description: "EasyOCR recognition toolkit"},
		}
	case EngineDocTR:
		plan.EngineName = "docTR"
		plan.VenvPath = filepath.Join(EngineDir(modelsDir, EngineDocTR), "venv")
		plan.VenvExists = fileExists(filepath.Join(plan.VenvPath, "Scripts", "python.exe"))
		plan.ModelDownloadSummary = "~100–300 MB pretrained weights — downloaded separately"
		plan.ExpectedDiskUsage = "~600 MB–1.8 GB"
		plan.ApproxRAMBudget = "~1.8–3.5 GB RAM"
		plan.Packages = []DependencyItem{
			{Name: "torch", ImportName: "torch", PinnedSpec: "torch==2.6.0", ApproxDownloadMB: "~200 MB (CPU)", Description: "PyTorch CPU inference backend"},
			{Name: "python-doctr", ImportName: "doctr", PinnedSpec: "python-doctr[torch]==0.11.0", ApproxDownloadMB: "~50–200 MB (+ dependencies)", Description: "docTR document OCR pipeline"},
		}
	}

	// Check which packages are already satisfied (prefer venv if present; else selected Python).
	var pkgMap map[string]string
	if plan.VenvExists {
		if vp, err := ProbePythonExecutable(ctx, filepath.Join(plan.VenvPath, "Scripts", "python.exe"), "venv"); err == nil {
			pkgMap = vp.Packages
		}
	}
	if pkgMap == nil && found && !plan.VenvExists {
		pkgMap = chosen.Packages
		if len(pkgMap) > 0 {
			allInGlobal := true
			for _, p := range plan.Packages {
				if !dependencyVersionSatisfied(pkgMap[p.ImportName], p.PinnedSpec) {
					allInGlobal = false
					break
				}
			}
			if allInGlobal {
				plan.ReusingGlobalEnv = true
			} else {
				pkgMap = nil
			}
		}
	}

	missingCount := 0
	for i := range plan.Packages {
		item := &plan.Packages[i]
		if ver, ok := pkgMap[item.ImportName]; ok && dependencyVersionSatisfied(ver, item.PinnedSpec) {
			item.InstalledVersion = ver
			item.AlreadySatisfied = true
		} else {
			missingCount++
		}
	}
	plan.AllSatisfied = missingCount == 0

	switch {
	case plan.AllSatisfied:
		plan.ApproxDownloadSummary = "All required packages already installed (0 MB to download)"
	case id == EnginePaddleOCR:
		plan.ApproxDownloadSummary = "~180–350 MB (estimated from missing PaddlePaddle CPU & PaddleOCR packages)"
	case id == EngineEasyOCR:
		plan.ApproxDownloadSummary = "~250 MB–800 MB (CPU PyTorch; estimated)"
	case id == EngineDocTR:
		plan.ApproxDownloadSummary = "~250–900 MB (CPU PyTorch; estimated)"
	}

	switch {
	case !found:
		plan.InstallBlockedReason = "No existing Python 3.10–3.12 (64-bit) installation detected. Install Python from python.org first — Pixel Structure will not download Python automatically."
	case !chosen.CompatiblePaddle:
		plan.InstallBlockedReason = chosen.CompatibilityNotes
	case !chosen.HasVenv && !plan.ReusingGlobalEnv && !plan.VenvExists:
		plan.InstallBlockedReason = "Selected Python does not provide venv, and its existing packages are incomplete. Install or select a Python build with venv enabled."
	default:
		plan.CanInstallDeps = id == EnginePaddleOCR || id == EngineEasyOCR || id == EngineDocTR
	}

	return plan
}

func paddleRequirements() []DependencyItem {
	return []DependencyItem{
		{Name: "paddlepaddle", ImportName: "paddle", PinnedSpec: "paddlepaddle==" + paddlePaddlePinnedVersion, ApproxDownloadMB: "~100–250 MB (CPU wheel)", Description: "PaddlePaddle 3.x CPU inference backend"},
		{Name: "paddleocr", ImportName: "paddleocr", PinnedSpec: "paddleocr==" + paddleOCRPinnedVersion, ApproxDownloadMB: "~5–15 MB (+ dependencies)", Description: "PaddleOCR 3.x toolkit (PP-OCRv5 API)"},
		{Name: "paddlex", ImportName: "paddlex", PinnedSpec: "paddlex==" + paddleXPinVersion, ApproxDownloadMB: "~10–30 MB (+ dependencies)", Description: "PaddleX inference API compatible with PaddleOCR 3.1.1"},
		{Name: "pillow", ImportName: "PIL", PinnedSpec: pillowPinnedSpec, ApproxDownloadMB: "~3–5 MB", Description: "Image decoding and preprocessing"},
		{Name: "numpy", ImportName: "numpy", PinnedSpec: numpyPinnedSpec, ApproxDownloadMB: "~12–16 MB", Description: "Array representation for OCR input"},
		{Name: "setuptools", ImportName: "setuptools", PinnedSpec: "setuptools==75.8.2", Description: "Required by PaddlePaddle on Python 3.12"},
		{Name: "langchain", ImportName: "langchain", PinnedSpec: "langchain==0.3.27", Description: "PaddleX 3.1 uses langchain.docstore"},
		{Name: "langchain-community", ImportName: "langchain_community", PinnedSpec: "langchain-community==0.3.27", Description: "PaddleX integrations"},
		{Name: "langchain-openai", ImportName: "langchain_openai", PinnedSpec: "langchain-openai==0.3.35", Description: "PaddleX integrations"},
	}
}

func dependencyVersionSatisfied(installed, pinnedSpec string) bool {
	installed = strings.TrimSpace(installed)
	if installed == "" {
		return false
	}
	if _, pin, ok := strings.Cut(pinnedSpec, "=="); ok {
		return exactInstalledVersion(installed, pin)
	}
	return true
}

func exactInstalledVersion(installed, expected string) bool {
	return installed == expected || strings.HasPrefix(installed, expected+"+")
}

// InstallPythonDependencies installs optional Python OCR packages only in the selected
// existing environment or an app-managed venv created from that Python.
func (ins *Installer) InstallPythonDependencies(ctx context.Context, engineID EngineID, selectedPython string, diag *DiagnosticLog) (retErr error) {
	if engineID == EnginePaddleOCR {
		return ins.InstallPaddleDependencies(ctx, selectedPython, diag)
	}
	if engineID != EngineEasyOCR && engineID != EngineDocTR {
		return fmt.Errorf("Python dependency installation is not supported for %s", engineID)
	}

	plan := BuildDependencyPlan(ctx, engineID, ins.BaseDir(), selectedPython)
	if !plan.PythonCompatible || plan.InstallBlockedReason != "" {
		return fmt.Errorf("%s", plan.InstallBlockedReason)
	}
	baseDir := ins.BaseDir()
	engineDir := EngineDir(baseDir, engineID)
	venvDir := filepath.Join(engineDir, "venv")
	venvPython := filepath.Join(venvDir, "Scripts", "python.exe")
	packages := plan.Packages

	ins.mu.Lock()
	if _, active := ins.cancels[engineID]; active {
		ins.mu.Unlock()
		return fmt.Errorf("an installation for %s is already in progress", engineID)
	}
	rtCtx, cancel := context.WithCancel(ctx)
	ins.cancels[engineID] = cancel
	ins.mu.Unlock()
	defer func() {
		cancel()
		ins.mu.Lock()
		delete(ins.cancels, engineID)
		ins.mu.Unlock()
	}()
	defer func() {
		if retErr == nil {
			return
		}
		if diag != nil {
			diag.Record(DiagnosticRecord{
				EngineID:    engineID,
				Operation:   "install_dependencies",
				RuntimePath: selectedPython,
				Success:     false,
				Reason:      retErr.Error(),
			})
		}
		ins.emit(InstallProgress{
			EngineID: engineID,
			Target:   "OCR Dependencies",
			Phase:    "error",
			State:    InstallFailed,
			Message:  "OCR dependency installation failed",
			Error:    retErr.Error(),
		})
	}()

	pyInst, err := ProbePythonExecutable(rtCtx, selectedPython, "selected")
	if err != nil {
		return fmt.Errorf("validate selected Python: %w", err)
	}
	if !pyInst.CompatibleEasyOCR {
		return fmt.Errorf("selected Python must be 64-bit Python 3.10–3.12")
	}
	allGlobal := true
	for _, pkg := range packages {
		if !dependencyVersionSatisfied(pyInst.Packages[pkg.ImportName], pkg.PinnedSpec) {
			allGlobal = false
			break
		}
	}
	if allGlobal && !fileExists(venvPython) {
		if err := os.MkdirAll(engineDir, 0o755); err != nil {
			return err
		}
		if err := verifyPythonPackageImports(rtCtx, pyInst.Path, engineDir, packages); err != nil {
			return fmt.Errorf("verify existing Python package imports: %w", err)
		}
		if err := writePythonDependencyManifest(engineDir, "user_python", pyInst.Path, packages, pyInst.Packages); err != nil {
			return err
		}
		if diag != nil {
			diag.Record(DiagnosticRecord{EngineID: engineID, Operation: "install_dependencies", RuntimePath: pyInst.Path, RuntimeVersion: pyInst.Version, Success: true, Reason: "reused compatible packages in selected Python"})
		}
		ins.emit(InstallProgress{EngineID: engineID, Target: "OCR Dependencies", Phase: "complete", State: InstallReady, Percent: 100, Message: "Reused compatible packages in the selected Python"})
		return nil
	}
	if !pyInst.HasVenv && !fileExists(venvPython) {
		return fmt.Errorf("selected Python does not include venv and required packages are not already installed")
	}
	if err := os.MkdirAll(engineDir, 0o755); err != nil {
		return err
	}
	if fileExists(venvPython) {
		manifestPath := filepath.Join(engineDir, "python-runtime-manifest.json")
		manifest, readErr := os.ReadFile(manifestPath)
		var saved struct {
			BasePythonPath string `json:"base_python_path"`
		}
		if readErr != nil || json.Unmarshal(manifest, &saved) != nil ||
			!strings.EqualFold(filepath.Clean(saved.BasePythonPath), filepath.Clean(pyInst.Path)) {
			if err := os.RemoveAll(venvDir); err != nil {
				return fmt.Errorf("replace managed venv: %w", err)
			}
		}
	}
	if !fileExists(venvPython) {
		ins.emit(InstallProgress{EngineID: engineID, Target: "OCR Dependencies", Phase: "installing_runtime", State: InstallInstallingRuntime, Percent: 10, CanCancel: true, Message: fmt.Sprintf("Creating isolated venv with Python %s", pyInst.Version)})
		if code, stderr, err := runLoggedCommand(rtCtx, engineDir, pyInst.Path, []string{"-m", "venv", venvDir}); err != nil {
			return fmt.Errorf("create app-managed venv (exit %d): %s", code, compactErr(stderr, err))
		}
	}

	venvInfo, _ := ProbePythonExecutable(rtCtx, venvPython, "venv")
	var missing []string
	for _, pkg := range packages {
		if !dependencyVersionSatisfied(venvInfo.Packages[pkg.ImportName], pkg.PinnedSpec) {
			missing = append(missing, pkg.PinnedSpec)
		}
	}
	if len(missing) > 0 {
		ins.emit(InstallProgress{EngineID: engineID, Target: "OCR Dependencies", Phase: "installing_runtime", State: InstallInstallingRuntime, Percent: 45, CanCancel: true, Message: "Installing pinned CPU inference dependencies into the app-managed venv"})
		args := []string{
			"-m", "pip", "install", "--no-warn-script-location", "--prefer-binary",
			"--extra-index-url", "https://download.pytorch.org/whl/cpu",
		}
		args = append(args, missing...)
		if code, stderr, err := runLoggedCommand(rtCtx, venvDir, venvPython, args); err != nil {
			return fmt.Errorf("install OCR dependencies (exit %d): %s", code, compactErr(stderr, err))
		}
	}
	verified, err := ProbePythonExecutable(rtCtx, venvPython, "venv")
	if err != nil {
		return fmt.Errorf("verify installed Python packages: %w", err)
	}
	for _, pkg := range packages {
		if !dependencyVersionSatisfied(verified.Packages[pkg.ImportName], pkg.PinnedSpec) {
			return fmt.Errorf("dependency verification failed for %s: expected %s, found %s", pkg.Name, pkg.PinnedSpec, verified.Packages[pkg.ImportName])
		}
	}
	if err := verifyPythonPackageImports(rtCtx, venvPython, engineDir, packages); err != nil {
		return fmt.Errorf("verify installed Python package imports: %w", err)
	}
	if err := writePythonDependencyManifest(engineDir, "venv", venvPython, packages, verified.Packages); err != nil {
		return err
	}
	if diag != nil {
		diag.Record(DiagnosticRecord{EngineID: engineID, Operation: "install_dependencies", RuntimePath: venvPython, RuntimeVersion: fmt.Sprintf("Python %s", verified.Version), Success: true})
	}
	ins.emit(InstallProgress{EngineID: engineID, Target: "OCR Dependencies", Phase: "complete", State: InstallReady, Percent: 100, Message: "Pinned dependencies installed and verified"})
	return nil
}

// UninstallPythonDependencies removes only an app-managed Python venv and its manifest.
func (ins *Installer) UninstallPythonDependencies(engineID EngineID) error {
	if engineID != EngineEasyOCR && engineID != EngineDocTR {
		return fmt.Errorf("Python dependency uninstall is not supported for %s", engineID)
	}
	engineDir := EngineDir(ins.BaseDir(), engineID)
	if err := os.RemoveAll(filepath.Join(engineDir, "venv")); err != nil {
		return fmt.Errorf("remove %s venv: %w", engineID, err)
	}
	if err := os.Remove(filepath.Join(engineDir, "python-runtime-manifest.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s runtime manifest: %w", engineID, err)
	}
	return nil
}

func writePythonDependencyManifest(engineDir, kind, executable string, packages []DependencyItem, installed map[string]string) error {
	versions := make(map[string]string, len(packages))
	for _, pkg := range packages {
		versions[pkg.ImportName] = installed[pkg.ImportName]
	}
	data, err := json.MarshalIndent(map[string]any{
		"kind": kind, "executable": executable, "base_python_path": executable, "packages": versions,
	}, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(engineDir, "python-runtime-manifest.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func verifyPythonPackageImports(ctx context.Context, executable, dir string, packages []DependencyItem) error {
	imports := make([]string, 0, len(packages))
	seen := make(map[string]struct{}, len(packages))
	for _, pkg := range packages {
		if _, ok := seen[pkg.ImportName]; ok {
			continue
		}
		seen[pkg.ImportName] = struct{}{}
		imports = append(imports, pkg.ImportName)
	}
	lines := []string{"import importlib"}
	for _, name := range imports {
		lines = append(lines, "importlib.import_module("+strconv.Quote(name)+")")
	}
	script := strings.Join(lines, "\n")
	pctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, executable, "-c", script)
	cmd.Dir = dir
	cmd.Env = isolatedPythonEnv()
	hideWindowIfSupported(cmd)
	stderr := newBoundedBuffer(maxStderrTailBytes)
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Python package import probe failed (exit %d): %s", exitCodeOf(err), compactErr(stderr.String(), err))
	}
	return nil
}

// InstallPaddleDependencies creates an app-managed virtual environment strictly from the
// user's selected EXISTING compatible Python installation and installs only missing
// pinned PaddleOCR dependencies. NEVER downloads Python or modifies global packages.
func (ins *Installer) InstallPaddleDependencies(ctx context.Context, selectedPython string, diag *DiagnosticLog) error {
	ins.mu.Lock()
	if _, active := ins.cancels[EnginePaddleOCR]; active {
		ins.mu.Unlock()
		return fmt.Errorf("an installation or download for %s is already in progress", EnginePaddleOCR)
	}
	rtCtx, cancel := context.WithCancel(ctx)
	ins.cancels[EnginePaddleOCR] = cancel
	ins.mu.Unlock()
	defer func() {
		cancel()
		ins.mu.Lock()
		delete(ins.cancels, EnginePaddleOCR)
		ins.mu.Unlock()
	}()

	return ins.installPaddleDependencies(rtCtx, selectedPython, diag)
}

func (ins *Installer) installPaddleDependencies(rtCtx context.Context, selectedPython string, diag *DiagnosticLog) error {
	baseDir := ins.BaseDir()
	engDir := EngineDir(baseDir, EnginePaddleOCR)
	venvDir := paddleVenvDir(baseDir)
	venvPy := paddleVenvPython(baseDir)
	start := time.Now()

	fail := func(step string, exitCode *int, stderr string, err error) error {
		if diag != nil {
			diag.Record(DiagnosticRecord{
				EngineID:       EnginePaddleOCR,
				Operation:      "install_dependencies",
				RuntimePath:    venvPy,
				ModelDir:       engDir,
				ExitCode:       exitCode,
				Stderr:         stderr,
				InitDurationMs: time.Since(start).Milliseconds(),
				Success:        false,
				Reason:         fmt.Sprintf("%s: %v", step, err),
			})
		}
		ins.emit(InstallProgress{
			EngineID: EnginePaddleOCR,
			Target:   "PaddleOCR Dependencies",
			Phase:    "error",
			State:    InstallFailed,
			Message:  fmt.Sprintf("Dependency installation failed (%s)", step),
			Error:    err.Error(),
		})
		return err
	}

	// Step 1: Validate the user's selected existing Python (never download Python!).
	pyInst, err := ProbePythonExecutable(rtCtx, selectedPython, "selected")
	if err != nil {
		return fail("validate selected Python", nil, "", fmt.Errorf("Python runtime not found or invalid (%s): %w", selectedPython, err))
	}
	if !pyInst.CompatiblePaddle {
		return fail("check Python version", nil, "", fmt.Errorf("incompatible Python version: %s", pyInst.CompatibilityNotes))
	}
	globalRequirements := paddleRequirements()
	globalReady := !fileExists(venvPy)
	for _, requirement := range globalRequirements {
		if !dependencyVersionSatisfied(pyInst.Packages[requirement.ImportName], requirement.PinnedSpec) {
			globalReady = false
			break
		}
	}
	if globalReady {
		if _, err := deployEmbeddedPaddleSidecar(baseDir); err != nil {
			return fail("deploy sidecar script", nil, "", err)
		}
		if err := writePaddleRuntimeManifest(baseDir, PaddleRuntimeManifest{
			Kind:           "user_python",
			Executable:     pyInst.Path,
			BasePythonPath: pyInst.Path,
			PythonVersion:  pyInst.Version,
			PythonOK:       true,
			PaddleOK:       true,
			PaddleOCROK:    true,
			PillowOK:       true,
			NumpyOK:        true,
			Device:         "cpu",
		}); err != nil {
			return fail("save selected Python runtime", nil, "", err)
		}
		rtStatus := ValidatePaddleRuntime(rtCtx, baseDir)
		if !rtStatus.Valid {
			return fail("verify existing Python packages", nil, "", errors.New(rtStatus.ErrorMessage))
		}
		ins.emit(InstallProgress{
			EngineID: EnginePaddleOCR,
			Target:   "PaddleOCR Dependencies",
			Phase:    "complete",
			State:    InstallReady,
			Percent:  100,
			Message:  fmt.Sprintf("Reused compatible packages in Python %s", pyInst.Version),
		})
		return nil
	}
	if !pyInst.HasVenv && !fileExists(venvPy) {
		return fail("check venv module", nil, "", errors.New("selected Python installation does not include the standard venv module; compatible packages were not already installed"))
	}

	// Step 2: Create app-managed virtual environment based on the user's existing Python.
	if fileExists(venvPy) {
		// A failed first import may leave no manifest. Read the interpreter
		// recorded by Python itself before deciding to replace a managed venv.
		base := venvBasePython(venvDir)
		if base == "" {
			if man, ok := ReadPaddleRuntimeManifest(baseDir); ok && man.Kind == "venv" {
				base = man.BasePythonPath
			}
		}
		if base != "" && !strings.EqualFold(filepath.Clean(base), filepath.Clean(pyInst.Path)) {
			if err := os.RemoveAll(venvDir); err != nil {
				return fail("replace managed virtual environment", nil, "", err)
			}
		}
	}
	if !fileExists(venvPy) {
		if err := os.MkdirAll(engDir, 0o755); err != nil {
			return fail("create engine directory", nil, "", err)
		}
		ins.emit(InstallProgress{
			EngineID:  EnginePaddleOCR,
			Target:    "PaddleOCR Dependencies",
			Phase:     "installing_runtime",
			State:     InstallInstallingRuntime,
			Percent:   12,
			CanCancel: true,
			Message:   fmt.Sprintf("Creating isolated venv using Python %s…", pyInst.Version),
		})
		if code, stderr, err := runLoggedCommand(rtCtx, engDir, pyInst.Path, []string{"-m", "venv", venvDir}); err != nil {
			return fail("create virtual environment", intPtr(code), stderr, fmt.Errorf("venv creation failed (exit %d): %s", code, compactErr(stderr, err)))
		}
	}

	// Resolve all pins together to avoid installing NumPy twice.
	vp, _ := ProbePythonExecutable(rtCtx, venvPy, "venv")
	var pins []string
	missing := false
	for _, pkg := range globalRequirements {
		pins = append(pins, pkg.PinnedSpec)
		if !dependencyVersionSatisfied(vp.Packages[pkg.ImportName], pkg.PinnedSpec) {
			missing = true
		}
	}
	if missing {
		if err := ins.installPaddlePackages(rtCtx, venvDir, venvPy, pins, vp); err != nil {
			return fail("install OCR packages", nil, "", err)
		}
	}

	// Step 5: Deploy embedded paddle_sidecar.py.
	ins.emit(InstallProgress{
		EngineID:  EnginePaddleOCR,
		Target:    "PaddleOCR Dependencies",
		Phase:     "installing_runtime",
		State:     InstallInstallingRuntime,
		Percent:   92,
		CanCancel: true,
		Message:   "Deploying sidecar script and verifying imports…",
	})
	if _, err := deployEmbeddedPaddleSidecar(baseDir); err != nil {
		return fail("deploy sidecar script", nil, "", err)
	}

	// Step 6: Verify real imports inside the venv.
	rtStatus := ValidatePaddleRuntime(rtCtx, baseDir)
	if !rtStatus.Valid {
		return fail("verify imports", nil, "", errors.New(rtStatus.ErrorMessage))
	}
	manifest, ok := ReadPaddleRuntimeManifest(baseDir)
	if !ok {
		return fail("verify runtime manifest", nil, "", errors.New("runtime validation did not persist its manifest"))
	}
	manifest.Kind = "venv"
	manifest.BasePythonPath = pyInst.Path
	if err := writePaddleRuntimeManifest(baseDir, manifest); err != nil {
		return fail("save selected Python", nil, "", err)
	}

	if diag != nil {
		diag.Record(DiagnosticRecord{
			EngineID:       EnginePaddleOCR,
			Operation:      "install_dependencies",
			RuntimePath:    venvPy,
			ModelDir:       engDir,
			RuntimeVersion: fmt.Sprintf("Python %s · Paddle %s · PaddleOCR %s · PaddleX %s", rtStatus.PythonVersion, rtStatus.PaddleVersion, rtStatus.PaddleOCRVersion, rtStatus.PaddleXVersion),
			InitDurationMs: time.Since(start).Milliseconds(),
			Success:        true,
		})
	}
	ins.emit(InstallProgress{
		EngineID: EnginePaddleOCR,
		Target:   "PaddleOCR Dependencies",
		Phase:    "complete",
		State:    InstallReady,
		Percent:  100,
		Message:  fmt.Sprintf("Dependencies installed (Paddle %s · PaddleOCR %s · PaddleX %s)", rtStatus.PaddleVersion, rtStatus.PaddleOCRVersion, rtStatus.PaddleXVersion),
	})
	return nil
}

// UninstallPaddleDependencies removes ONLY the app-managed virtual environment and
// runtime manifest, leaving the user's system Python and downloaded models untouched.
func (ins *Installer) UninstallPaddleDependencies() error {
	baseDir := ins.BaseDir()
	venvDir := paddleVenvDir(baseDir)
	if err := os.RemoveAll(venvDir); err != nil {
		return fmt.Errorf("remove PaddleOCR virtual environment: %w", err)
	}
	if err := os.RemoveAll(filepath.Join(EngineDir(baseDir, EnginePaddleOCR), "converter")); err != nil {
		return fmt.Errorf("remove model converter: %w", err)
	}
	if err := os.RemoveAll(filepath.Join(EngineDir(baseDir, EnginePaddleOCR), "runtime")); err != nil {
		return fmt.Errorf("remove legacy PaddleOCR runtime: %w", err)
	}
	if err := os.Remove(paddleRuntimeManifestPath(baseDir)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove PaddleOCR runtime manifest: %w", err)
	}
	ins.emit(InstallProgress{
		EngineID: EnginePaddleOCR,
		Target:   "PaddleOCR Dependencies",
		Phase:    "uninstalled",
		State:    InstallNotDownloaded,
		Percent:  0,
		Message:  "Removed PaddleOCR virtual environment (models preserved)",
	})
	return nil
}

// Generated with uv pip compile --python-version 3.12 on Windows x64
// from paddleRequirements(). Refresh when changing those pins.
//go:embed paddle-win-py312.txt
var paddleWindows312 string

func paddleInstallArgs(py PythonInstallation, pins []string) []string {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" || py.Major != 3 || py.Minor != 12 {
		return pins
	}
	locked := strings.Fields(paddleWindows312)
	for _, pin := range pins {
		if !slices.Contains(locked, pin) {
			return pins
		}
	}
	return append([]string{"--no-deps"}, locked...)
}

// Use an existing uv for parallel transfers. Standard Python installations
// use pip's cache and default index before trying the vendor CPU wheel.
func (ins *Installer) installPaddlePackages(ctx context.Context, dir, python string, pins []string, py PythonInstallation) error {
	packages := paddleInstallArgs(py, pins)
	report := func(percent float64, msg string) {
		ins.emit(InstallProgress{EngineID: EnginePaddleOCR, Target: "PaddleOCR Dependencies", Phase: "installing_runtime", State: InstallInstallingRuntime, Percent: percent, CanCancel: true, Message: msg})
	}
	if uv, err := exec.LookPath("uv"); err == nil {
		report(30, "Downloading OCR packages in parallel")
		args := []string{"pip", "install", "--python", python, "--no-python-downloads", "--no-progress", "--no-config", "--only-binary", "paddlepaddle"}
		if _, _, err := runLoggedCommand(ctx, dir, uv, append(args, packages...)); err == nil {
			return nil
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	report(40, "Installing OCR packages with pip")
	pip := []string{"-m", "pip", "install", "--no-warn-script-location", "--prefer-binary", "--only-binary=paddlepaddle", "--retries", "2"}
	if len(packages) > len(pins) {
		if _, _, err := runLoggedCommand(ctx, dir, python, append(pip, packages...)); err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if _, output, err := runLoggedCommand(ctx, dir, python, append(pip, pins...)); err == nil {
		return nil
	} else if !strings.Contains(strings.ToLower(output), "paddlepaddle") {
		return fmt.Errorf("install OCR packages: %s", compactErr(output, err))
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	report(55, "Trying the Paddle CPU package server")
	args := append(pip, "--no-deps", "-i", paddleCPUIndexURL, "paddlepaddle=="+paddlePaddlePinnedVersion)
	if _, output, err := runLoggedCommand(ctx, dir, python, args); err != nil {
		return fmt.Errorf("download CPU package: %s", compactErr(output, err))
	}
	report(75, "Finishing package installation")
	if _, output, err := runLoggedCommand(ctx, dir, python, append(pip, pins...)); err != nil {
		return fmt.Errorf("install OCR packages: %s", compactErr(output, err))
	}
	return nil
}

func venvBasePython(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "pyvenv.cfg"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "executable" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func directMLInstalled(base string) bool {
	site := paddlePythonSitePackagesDir("venv", paddleVenvPython(base))
	return fileExists(filepath.Join(EngineDir(base, EnginePaddleOCR), "converter", "paddle", "__init__.py")) && fileExists(filepath.Join(site, "onnxruntime", "capi", "DirectML.dll")) && fileExists(filepath.Join(site, "paddle2onnx", "__init__.py"))
}

// Only explicit GPU selection may install optional packages. Never change system Python.
func (m *Manager) ensureDirectML(ctx context.Context) error {
	base := m.installer.BaseDir()
	if !m.hw.GPUCompatible || directMLInstalled(base) {
		return nil
	}
	py := paddleVenvPython(base)
	if !fileExists(py) {
		return fmt.Errorf("GPU setup requires the managed PaddleOCR environment")
	}
	ins := m.installer
	ins.mu.Lock()
	if _, busy := ins.cancels[EnginePaddleOCR]; busy {
		ins.mu.Unlock()
		return fmt.Errorf("wait for PaddleOCR setup to finish")
	}
	ctx, cancel := context.WithCancel(ctx)
	ins.cancels[EnginePaddleOCR] = cancel
	ins.mu.Unlock()
	defer func() { cancel(); ins.mu.Lock(); delete(ins.cancels, EnginePaddleOCR); ins.mu.Unlock() }()
	pins := []string{"onnxruntime-directml==1.24.4", "paddle2onnx==2.1.0", "onnx==1.17.0", numpyPinnedSpec}
	exe := py
	args := []string{"-m", "pip", "install", "--prefer-binary"}
	if uv, err := exec.LookPath("uv"); err == nil {
		exe = uv
		args = []string{"pip", "install", "--python", py, "--no-config", "--no-python-downloads"}
	}
	if _, out, err := runLoggedCommand(ctx, paddleVenvDir(base), exe, append(args, pins...)); err != nil {
		return fmt.Errorf("GPU setup failed: %s", compactErr(out, err))
	}
	converter := filepath.Join(EngineDir(base, EnginePaddleOCR), "converter")
	args = append(args, "--target", converter, "--no-deps", "paddlepaddle==3.1.1")
	if _, out, err := runLoggedCommand(ctx, paddleVenvDir(base), exe, args); err != nil {
		return fmt.Errorf("converter setup failed: %s", compactErr(out, err))
	}
	if !directMLInstalled(base) {
		return fmt.Errorf("DirectML files unavailable after installation")
	}
	return nil
}
