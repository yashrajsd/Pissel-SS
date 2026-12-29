package ocr

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIsCompatiblePythonVersion(t *testing.T) {
	tests := []struct {
		name  string
		major int
		minor int
		arch  string
		want  bool
	}{
		{name: "python 3.10 x64", major: 3, minor: 10, arch: "64bit", want: true},
		{name: "python 3.12 x64", major: 3, minor: 12, arch: "64bit", want: true},
		{name: "python 3.9", major: 3, minor: 9, arch: "64bit", want: false},
		{name: "python 3.13", major: 3, minor: 13, arch: "64bit", want: false},
		{name: "python 3.11 x86", major: 3, minor: 11, arch: "32bit", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := IsCompatiblePythonVersion(tt.major, tt.minor, tt.arch)
			if got != tt.want {
				t.Fatalf("IsCompatiblePythonVersion(%d, %d, %q) = %v, want %v", tt.major, tt.minor, tt.arch, got, tt.want)
			}
		})
	}
}

func TestDependencyVersionSatisfied(t *testing.T) {
	tests := []struct {
		name      string
		installed string
		spec      string
		want      bool
	}{
		{name: "exact pin matches", installed: "3.1.1", spec: "paddleocr==3.1.1", want: true},
		{name: "exact pin differs", installed: "3.0.0", spec: "paddleocr==3.1.1", want: false},
		{name: "PaddleX compatible pin matches", installed: "3.1.0", spec: "paddlex==3.1.0", want: true},
		{name: "PaddleX newer incompatible version differs", installed: "3.8.0", spec: "paddlex==3.1.0", want: false},
		{name: "CPU wheel local version", installed: "2.6.0+cpu", spec: "torch==2.6.0", want: true},
		{name: "missing package", installed: "", spec: "paddlepaddle==3.0.0", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dependencyVersionSatisfied(tt.installed, tt.spec); got != tt.want {
				t.Fatalf("dependencyVersionSatisfied(%q, %q) = %v, want %v", tt.installed, tt.spec, got, tt.want)
			}
		})
	}
}

func TestPaddlePythonSitePackagesDirForVenv(t *testing.T) {
	executable := filepath.Join("root", "paddle_ocr", "venv", "Scripts", "python.exe")
	got := paddlePythonSitePackagesDir("venv", executable)
	want := filepath.Join("root", "paddle_ocr", "venv", "Lib", "site-packages")
	if got != want {
		t.Fatalf("paddlePythonSitePackagesDir() = %q, want %q", got, want)
	}
}

func TestBuildDependencyPlanNativeWindowsOCR(t *testing.T) {
	plan := BuildDependencyPlan(context.Background(), EngineWindowsOCR, t.TempDir(), "")
	if plan.PythonRequired || !plan.AllSatisfied || plan.ApproxDownloadSummary != "0 MB (built into Windows 10/11)" {
		t.Fatalf("unexpected native Windows OCR dependency plan: %+v", plan)
	}
}

func TestPaddleCompatibilityPins(t *testing.T) {
	locked := strings.Fields(paddleWindows312)
	for _, pkg := range paddleRequirements() {
		if !slices.Contains(locked, pkg.PinnedSpec) {
			t.Errorf("missing Windows pin %s", pkg.PinnedSpec)
		}
	}
	if dependencyVersionSatisfied("1.7.1", "langchain==0.3.27") {
		t.Fatal("LangChain 1.x lacks langchain.docstore")
	}
	if !slices.Contains(locked, "setuptools==75.8.2") {
		t.Fatal("Python 3.12 needs setuptools for Paddle imports")
	}
}
