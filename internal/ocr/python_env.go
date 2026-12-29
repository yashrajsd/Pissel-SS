package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// PythonInstallation describes an existing Python executable detected on the user's machine.
// Pixel to Structure NEVER downloads or installs Python automatically.
type PythonInstallation struct {
	Path               string            `json:"path"`
	Version            string            `json:"version"`
	Major              int               `json:"major"`
	Minor              int               `json:"minor"`
	Arch               string            `json:"arch"` // "64-bit", "32-bit"
	HasPip             bool              `json:"has_pip"`
	HasVenv            bool              `json:"has_venv"`
	CompatiblePaddle   bool              `json:"compatible_paddle"`
	CompatibleEasyOCR  bool              `json:"compatible_easyocr"`
	CompatibleDocTR    bool              `json:"compatible_doctr"`
	CompatibilityNotes string            `json:"compatibility_notes,omitempty"`
	Packages           map[string]string `json:"packages,omitempty"` // pkg -> version
	Source             string            `json:"source"`             // "selected", "venv", "py_launcher", "path", "standard_dir"
}

// IsCompatiblePythonVersion returns true for 64-bit Python 3.10–3.12 (matches stable
// Windows wheels for PaddlePaddle 3.x, PaddleOCR 3.x, EasyOCR, and docTR).
func IsCompatiblePythonVersion(major, minor int, arch string) (bool, string) {
	return isPython310to312(major, minor, arch)
}

func isPython310to312(major, minor int, arch string) (bool, string) {
	if arch != "" && !strings.Contains(arch, "64") {
		return false, fmt.Sprintf("Requires 64-bit Python (detected %s)", arch)
	}
	if major == 3 && minor >= 10 && minor <= 12 {
		return true, "Compatible (Python 3.10–3.12, 64-bit)"
	}
	return false, fmt.Sprintf("Requires Python 3.10–3.12 (detected %d.%d)", major, minor)
}

// isStoreStub identifies the Windows Microsoft Store python.exe redirector stub.
func isStoreStub(path string) bool {
	low := strings.ToLower(path)
	return strings.Contains(low, `\microsoft\windowsapps\`)
}

// DiscoverPythonInstallations scans the user's machine for real existing Python installations
// without modifying the system or downloading anything.
func DiscoverPythonInstallations(ctx context.Context, preferredPath string) []PythonInstallation {
	type cand struct {
		path   string
		source string
	}
	seen := make(map[string]struct{})
	var cands []cand
	add := func(p, src string) {
		p = strings.TrimSpace(strings.Trim(p, `"`))
		if p == "" || isStoreStub(p) || !fileExists(p) {
			return
		}
		norm := strings.ToLower(filepath.Clean(p))
		if _, ok := seen[norm]; ok {
			return
		}
		seen[norm] = struct{}{}
		cands = append(cands, cand{path: filepath.Clean(p), source: src})
	}

	if preferredPath != "" {
		add(preferredPath, "selected")
	}

	// 1. Windows Python Launcher (`py -0p`).
	if runtime.GOOS == "windows" {
		lctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		cmd := exec.CommandContext(lctx, "py", "-0p")
		hideWindowIfSupported(cmd)
		if out, err := cmd.Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				line = strings.TrimSpace(line)
				if idx := strings.Index(strings.ToLower(line), `:\`); idx > 0 {
					add(line[idx-1:], "py_launcher")
				}
			}
		}
		cancel()
	}

	// 2. PATH lookups (`where.exe` finds ALL matches, not just the first).
	if runtime.GOOS == "windows" {
		for _, name := range []string{"python.exe", "python3.exe"} {
			lctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			cmd := exec.CommandContext(lctx, "where.exe", name)
			hideWindowIfSupported(cmd)
			if out, err := cmd.Output(); err == nil {
				for _, line := range strings.Split(string(out), "\n") {
					add(line, "path")
				}
			}
			cancel()
		}
	} else {
		for _, name := range []string{"python3", "python"} {
			if p, err := exec.LookPath(name); err == nil {
				add(p, "path")
			}
		}
	}

	// 3. Common Windows installation directories.
	if runtime.GOOS == "windows" {
		globs := []string{}
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			globs = append(globs,
				filepath.Join(local, "Programs", "Python", "Python3*", "python.exe"),
				filepath.Join(local, "miniconda3", "python.exe"),
				filepath.Join(local, "anaconda3", "python.exe"),
			)
		}
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			globs = append(globs, filepath.Join(pf, "Python3*", "python.exe"))
		}
		globs = append(globs, `C:\Python3*\python.exe`)
		for _, g := range globs {
			if matches, err := filepath.Glob(g); err == nil {
				for _, m := range matches {
					add(m, "standard_dir")
				}
			}
		}
	}

	var results []PythonInstallation
	for _, c := range cands {
		if info, err := ProbePythonExecutable(ctx, c.path, c.source); err == nil {
			results = append(results, info)
		}
	}

	// Sort: selected first, then compatible first, then newest compatible version.
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Source == "selected" && results[j].Source != "selected" {
			return true
		}
		if results[j].Source == "selected" && results[i].Source != "selected" {
			return false
		}
		if results[i].CompatiblePaddle != results[j].CompatiblePaddle {
			return results[i].CompatiblePaddle
		}
		if results[i].Major != results[j].Major {
			return results[i].Major > results[j].Major
		}
		return results[i].Minor > results[j].Minor
	})
	return results
}

// ProbePythonExecutable inspects a single Python executable for version, arch, pip, venv,
// compatibility, and installed OCR package versions.
func ProbePythonExecutable(ctx context.Context, exe, source string) (PythonInstallation, error) {
	if exe == "" || !fileExists(exe) {
		return PythonInstallation{}, fmt.Errorf("Python executable not found: %s", exe)
	}
	script := strings.Join([]string{
		"import importlib.util, json, platform, sys",
		"pkgs = {}",
		"for name, dist in [('paddle','paddlepaddle'),('paddleocr','paddleocr'),('paddlex','paddlex'),('setuptools','setuptools'),('langchain','langchain'),('langchain_community','langchain-community'),('langchain_openai','langchain-openai'),('torch','torch'),('easyocr','easyocr'),('doctr','python-doctr'),('PIL','pillow'),('numpy','numpy')]:",
		"    try:",
		"        if importlib.util.find_spec(name) is not None:",
		"            import importlib.metadata as md",
		"            try:",
		"                pkgs[name] = md.version(dist)",
		"            except Exception:",
		"                pkgs[name] = 'installed'",
		"    except Exception:",
		"        pass",
		"has_pip = importlib.util.find_spec('pip') is not None",
		"has_venv = importlib.util.find_spec('venv') is not None",
		"print(json.dumps({",
		"    'version': sys.version.split()[0],",
		"    'major': sys.version_info.major,",
		"    'minor': sys.version_info.minor,",
		"    'arch': platform.architecture()[0],",
		"    'has_pip': has_pip,",
		"    'has_venv': has_venv,",
		"    'packages': pkgs,",
		"}))",
	}, "\n")

	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, exe, "-c", script)
	hideWindowIfSupported(cmd)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	out, err := cmd.Output()
	if err != nil {
		return PythonInstallation{}, fmt.Errorf("probe %s failed: %w (%s)", exe, err, strings.TrimSpace(errBuf.String()))
	}
	var parsed struct {
		Version  string            `json:"version"`
		Major    int               `json:"major"`
		Minor    int               `json:"minor"`
		Arch     string            `json:"arch"`
		HasPip   bool              `json:"has_pip"`
		HasVenv  bool              `json:"has_venv"`
		Packages map[string]string `json:"packages"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &parsed); err != nil {
		return PythonInstallation{}, fmt.Errorf("parse python probe output: %w", err)
	}
	compat, note := isPython310to312(parsed.Major, parsed.Minor, parsed.Arch)
	if compat && !parsed.HasPip {
		note = "Compatible version, but pip module is missing"
	} else if compat && !parsed.HasVenv {
		note = "Compatible version (venv module unavailable)"
	}
	return PythonInstallation{
		Path:               exe,
		Version:            parsed.Version,
		Major:              parsed.Major,
		Minor:              parsed.Minor,
		Arch:               parsed.Arch,
		HasPip:             parsed.HasPip,
		HasVenv:            parsed.HasVenv,
		CompatiblePaddle:   compat,
		CompatibleEasyOCR:  compat,
		CompatibleDocTR:    compat,
		CompatibilityNotes: note,
		Packages:           parsed.Packages,
		Source:             source,
	}, nil
}

// PickBestPython selects the user's preferred Python if valid, or the best compatible
// existing Python detected on the system. Never returns a Store stub.
func PickBestPython(installs []PythonInstallation, preferredPath string) (PythonInstallation, bool) {
	if preferredPath != "" {
		clean := strings.ToLower(filepath.Clean(preferredPath))
		for _, p := range installs {
			if strings.ToLower(filepath.Clean(p.Path)) == clean {
				return p, true
			}
		}
	}
	for _, p := range installs {
		if p.CompatiblePaddle {
			return p, true
		}
	}
	if len(installs) > 0 {
		return installs[0], true
	}
	return PythonInstallation{}, false
}
