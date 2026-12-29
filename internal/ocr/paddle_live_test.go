package ocr

import (
	"context"
	"github.com/yashrajsd/pissel/internal/document"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestLivePaddleOCR_EndToEnd installs dependencies from an explicitly selected existing
// Python, downloads PP-OCRv5 Mobile separately, then executes real OCR inference.
// Opt in with PIXEL_LIVE_PADDLE_TEST=1 and PIXEL_PYTHON_EXECUTABLE=<existing-python.exe>.
func TestLivePaddleOCR_EndToEnd(t *testing.T) {
	if os.Getenv("PIXEL_LIVE_PADDLE_TEST") != "1" {
		t.Skip("set PIXEL_LIVE_PADDLE_TEST=1 to run live dependency/model install + real PaddleOCR inference")
	}
	selectedPython := os.Getenv("PIXEL_PYTHON_EXECUTABLE")
	if selectedPython == "" {
		t.Skip("set PIXEL_PYTHON_EXECUTABLE to an existing compatible Python installation")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	ins := NewInstaller("")
	ins.SetProgressHandler(func(p InstallProgress) {
		t.Logf("[%s] %.0f%% %s", p.State, p.Percent, p.Message)
	})
	mgr := NewManager(DefaultRegistry(), ins, EngineWindowsOCR, EngineConfig{ModelsDir: ins.BaseDir()})
	defer mgr.Close()

	if err := ins.InstallPaddleDependencies(ctx, selectedPython, mgr.Diagnostics()); err != nil {
		t.Fatalf("InstallPaddleDependencies failed: %v\ndiag=%+v", err, mgr.Diagnostics().List())
	}
	if _, err := ins.DownloadProfile(ctx, EnginePaddleOCR, "ppocr-v5-mobile"); err != nil {
		t.Fatalf("DownloadProfile failed: %v", err)
	}
	health, res, err := mgr.InstallAndVerifyPaddle(ctx, "ppocr-v5-mobile")
	if err != nil {
		t.Fatalf("InstallAndVerifyPaddle failed: %v\nhealth=%+v\ndiag=%+v", err, health, mgr.Diagnostics().List())
	}
	if !health.Healthy || res == nil {
		t.Fatalf("unexpected unhealthy result: health=%+v res=%+v", health, res)
	}
	t.Logf("LIVE PADDLEOCR RESULT (%d ms, engine=%s, ver=%s, device=%s): %q",
		res.DurationMs, res.Engine, res.EngineVersion, res.ExecutionProvider, res.FullText)

	rt := ValidatePaddleRuntime(ctx, ins.BaseDir())
	t.Logf("RUNTIME VALIDATION: %+v", rt)
	if !rt.Valid {
		t.Fatalf("runtime validation failed after install: %+v", rt)
	}

	// Verify Switch -> Active -> Recognize works cleanly.
	if err := mgr.Switch(ctx, EnginePaddleOCR, EngineConfig{
		ModelsDir: ins.BaseDir(),
		ModelID:   "ppocr-v5-mobile",
		Profile:   ProfileLightweight,
		Execution: ExecCPU,
		Language:  "en",
	}); err != nil {
		t.Fatalf("Switch to ppocr-v5-mobile failed: %v", err)
	}
	if mgr.ActiveID() != EnginePaddleOCR {
		t.Fatalf("expected active engine paddle_ocr, got %s", mgr.ActiveID())
	}
	foundActive := false
	for _, m := range mgr.ListModels() {
		if m.ModelID == "ppocr-v5-mobile" && m.Status == ModelStateActive && m.Active {
			foundActive = true
		}
	}
	if !foundActive {
		t.Fatalf("expected ppocr-v5-mobile status=active in ModelRegistry: %+v", mgr.ListModels())
	}
}

// Reuse the local server archives and managed interpreter without downloading anything.
func TestLiveInstalledPaddleServer(t *testing.T) {
	if os.Getenv("PIXEL_TEST_INSTALLED_SERVER") != "1" {
		t.Skip("requires installed PaddleOCR Server files")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ins := NewInstaller("")
	rt := ValidatePaddleRuntime(ctx, ins.BaseDir())
	if !rt.Valid {
		t.Fatal(rt.ErrorMessage)
	}
	mgr := NewManager(nil, ins, EngineWindowsOCR, EngineConfig{ModelsDir: ins.BaseDir()})
	defer mgr.Close()
	const id = "ppocr-v5-server"
	if err := mgr.Switch(ctx, EnginePaddleOCR, EngineConfig{ModelID: id, Execution: ExecCPU}); err != nil {
		t.Fatalf("switch: %v, diagnostics: %+v", err, mgr.Diagnostics().List())
	}
	result, err := mgr.Recognize(ctx, GenerateTestImage(), defaultTestOCROpts())
	if err != nil || result == nil || result.FullText == "" {
		t.Fatalf("inference: %v, diagnostics: %+v", err, mgr.Diagnostics().List())
	}
	updatePaddleManifestTestResult(ins.BaseDir(), true, result.DurationMs, result.FullText, "")
	restored := NewManager(nil, ins, EnginePaddleOCR, EngineConfig{ModelID: id, Profile: ProfileAccuracy})
	defer restored.Close()
	if warn := restored.VerifyPersistedState(); warn != "" {
		t.Fatal(warn)
	}
	t.Logf("Server inference: %q", result.FullText)
}

func TestLiveDirectML(t *testing.T) {
	if os.Getenv("PIXEL_TEST_DIRECTML") != "1" {
		t.Skip("requires DirectML and Server weights")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	mgr := NewManager(nil, NewInstaller(""), EngineWindowsOCR, EngineConfig{})
	defer mgr.Close()
	t.Logf("hardware: %+v", mgr.Hardware())
	if !mgr.Hardware().GPUCompatible {
		t.Fatal("no DirectX 12 adapter")
	}
	if err := mgr.Switch(ctx, EnginePaddleOCR, EngineConfig{ModelID: "ppocr-v5-server", Execution: ExecAuto}); err != nil {
		t.Fatalf("load: %v, diagnostics: %+v", err, mgr.Diagnostics().List())
	}
	for i := 0; i < 2; i++ {
		result, err := mgr.Recognize(ctx, GenerateTestImage(), defaultTestOCROpts())
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("backend %s, %d ms: %q", result.ExecutionProvider, result.DurationMs, result.FullText)
		if result.ExecutionProvider != "gpu" || result.FullText == "" {
			t.Fatal("expected DirectML inference: ", mgr.activeEng.(*PaddleAdapter).stderrString())
		}
	}
}

func TestDirectMLSelection(t *testing.T) {
	base := t.TempDir()
	cfg := EngineConfig{ModelsDir: base, Execution: ExecGPU}
	hw := HardwareInfo{GPUCompatible: true, GPUIndex: 1}
	if resolvePaddleSidecar(cfg, hw).Backend != "cpu" {
		t.Fatal("missing runtime must fall back to CPU")
	}
	for _, file := range []string{"converter/paddle/__init__.py", "venv/Lib/site-packages/onnxruntime/capi/DirectML.dll", "venv/Lib/site-packages/paddle2onnx/__init__.py"} {
		path := filepath.Join(EngineDir(base, EnginePaddleOCR), file)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []ExecutionProvider{ExecAuto, ExecGPU, ExecCPU} {
		cfg.Execution = mode
		if got := resolvePaddleSidecar(cfg, hw).Backend; (got == "gpu") != (mode != ExecCPU) {
			t.Fatalf("%s selected %s", mode, got)
		}
		if resolvePaddleSidecar(cfg, HardwareInfo{}).Backend != "cpu" {
			t.Fatal("missing adapter must use CPU")
		}
	}
}

// PIXEL_TEXT_FIXTURES points to a directory of synthetic light, dark and faint
// screenshots rendered at the same size. Keep live inference opt-in.
func TestLiveSmallScreenText(t *testing.T) {
	dir := os.Getenv("PIXEL_TEXT_FIXTURES")
	if dir == "" {
		t.Skip("requires local synthetic screenshots")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	mgr := NewManager(nil, NewInstaller(""), EnginePaddleOCR, EngineConfig{ModelID: "ppocr-v5-server", Execution: ExecAuto})
	defer mgr.Close()
	for _, theme := range []string{"light", "dark", "faint"} {
		f, err := os.Open(filepath.Join(dir, theme+".png"))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, auto := range []bool{false, true} {
			opts := document.OCROptions{Preprocess: document.PreprocessOptions{Auto: auto, Denoise: true, Contrast: 1}}
			pre := Preprocess(img, opts.Preprocess)
			r, err := mgr.Recognize(ctx, img, opts)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s %s %v %.1fx %dms %q", theme, r.ExecutionProvider, pre.AppliedSteps, pre.ScaleX, r.DurationMs, r.FullText)
			if auto && r.FullText == "" {
				t.Error("no text recognized")
			}
		}
	}
}
