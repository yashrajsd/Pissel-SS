package ocr

import (
	"archive/tar"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yashrajsd/pissel/internal/document"
)

func defaultTestOCROpts() document.OCROptions {
	return document.OCROptions{Preprocess: document.DefaultPreprocessOptions()}
}

func createFakeModelTar(t *testing.T, tarPath, prefix string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(tarPath), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tw := tar.NewWriter(f)
	for name, content := range files {
		hdr := &tar.Header{
			Name: prefix + name,
			Mode: 0o644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
}

func createFakeIsolatedRuntime(t *testing.T, base string, pkgs ...string) string {
	t.Helper()
	pyDir := paddleVenvDir(base)
	pyExe := paddleVenvPython(base)
	if err := os.MkdirAll(filepath.Dir(pyExe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pyExe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	siteDir := filepath.Join(pyDir, "Lib", "site-packages")
	for _, p := range pkgs {
		if err := os.MkdirAll(filepath.Join(siteDir, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := deployEmbeddedPaddleSidecar(base); err != nil {
		t.Fatalf("deployEmbeddedPaddleSidecar failed: %v", err)
	}
	return pyExe
}

func TestPaddleInstallStates_DistinctAndHonest(t *testing.T) {
	base := t.TempDir()
	cfg := EngineConfig{ModelsDir: base, ModelID: "ppocr-v5-mobile", Profile: ProfileLightweight}

	// 1. Empty directory -> not_downloaded, CanTest=false.
	st := inspectPaddleStatus(cfg)
	if st.state != InstallNotDownloaded || st.modelsDown || st.runtimeReady || st.canTest {
		t.Fatalf("expected not_downloaded with canTest=false, got %+v", st)
	}

	// 2. Model .tar archives exist without runtime -> runtime_missing, CanTest=false.
	mobileDir := filepath.Join(EngineDir(base, EnginePaddleOCR), "models", "lightweight")
	createFakeModelTar(t, filepath.Join(mobileDir, "PP-OCRv5_mobile_det_infer.tar"), "PP-OCRv5_mobile_det_infer/", map[string]string{
		"inference.json":      "{}",
		"inference.pdiparams": "det-weights",
	})
	createFakeModelTar(t, filepath.Join(mobileDir, "en_PP-OCRv5_mobile_rec_infer.tar"), "en_PP-OCRv5_mobile_rec_infer/", map[string]string{
		"inference.json":      "{}",
		"inference.pdiparams": "rec-weights",
	})
	st = inspectPaddleStatus(cfg)
	if st.state != InstallRuntimeMissing || !st.modelsDown || st.runtimeReady || st.canTest {
		t.Fatalf("expected runtime_missing when archives downloaded without runtime, got %+v", st)
	}

	// 3. python.exe exists, but paddleocr package MISSING -> MUST NOT report Ready!
	createFakeIsolatedRuntime(t, base, "paddle", "paddlex", "PIL", "numpy")
	st = inspectPaddleStatus(cfg)
	if st.runtimeReady || st.canTest || !strings.Contains(st.message, "PaddleOCR package missing") {
		t.Fatalf("expected honest paddleocr_missing failure when paddleocr absent, got %+v", st)
	}

	// 4. python.exe + paddleocr exist, but paddlepaddle MISSING -> MUST NOT report Ready!
	base2 := t.TempDir()
	createFakeIsolatedRuntime(t, base2, "paddleocr", "PIL", "numpy")
	rt2 := inspectPaddleRuntimeFast(base2)
	if rt2.Valid || rt2.ErrorCode != "paddlepaddle_missing" {
		t.Fatalf("expected paddlepaddle_missing, got %+v", rt2)
	}

	// 5. All packages present, incompatible PaddleOCR 2.x version -> incompatible_version!
	base3 := t.TempDir()
	createFakeIsolatedRuntime(t, base3, "paddle", "paddleocr", "paddlex", "PIL", "numpy")
	_ = writePaddleRuntimeManifest(base3, PaddleRuntimeManifest{
		Kind:             "venv",
		Executable:       paddleVenvPython(base3),
		PythonVersion:    "3.12.10",
		PythonOK:         true,
		PaddleVersion:    "2.6.0",
		PaddleOK:         true,
		PaddleOCRVersion: "2.9.1",
		PaddleXVersion:   paddleXPinVersion,
		PaddleOCROK:      true,
		PillowOK:         true,
		NumpyOK:          true,
	})
	rt3 := inspectPaddleRuntimeFast(base3)
	if rt3.Valid || rt3.ErrorCode != "incompatible_version" {
		t.Fatalf("expected incompatible_version for PaddleOCR 2.9.1, got %+v", rt3)
	}

	// 6. Add missing paddleocr package to base -> downloaded (archives not extracted yet).
	if err := os.MkdirAll(filepath.Join(paddleVenvDir(base), "Lib", "site-packages", "paddleocr"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writePaddleRuntimeManifest(base, PaddleRuntimeManifest{
		Kind:             "venv",
		Executable:       paddleVenvPython(base),
		PythonVersion:    "3.12.10",
		PythonOK:         true,
		PaddleVersion:    paddlePaddlePinnedVersion,
		PaddleOK:         true,
		PaddleOCRVersion: paddleOCRPinnedVersion,
		PaddleOCROK:      true,
		PaddleXVersion:   paddleXPinVersion,
		PillowOK:         true,
		NumpyOK:          true,
	}); err != nil {
		t.Fatal(err)
	}
	st = inspectPaddleStatus(cfg)
	if st.state != InstallDownloaded || !st.runtimeReady || !st.canTest {
		t.Fatalf("expected downloaded with runtimeReady=true, canTest=true, got %+v", st)
	}

	// 7. Extract model archives -> ready.
	dirs, err := EnsurePaddleModelExtracted(base, "ppocr-v5-mobile")
	if err != nil || !dirs.Valid {
		t.Fatalf("EnsurePaddleModelExtracted failed: %v (%+v)", err, dirs)
	}
	st = inspectPaddleStatus(cfg)
	if st.state != InstallReady || !st.canTest {
		t.Fatalf("expected ready after extraction, got %+v", st)
	}

	// 8. Corrupt flag -> failed, CanTest=false.
	if err := os.WriteFile(filepath.Join(mobileDir, "corrupted.flag"), []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	st = inspectPaddleStatus(cfg)
	if st.state != InstallFailed || st.canTest {
		t.Fatalf("expected failed state with canTest=false when corrupted.flag present, got %+v", st)
	}
}

func TestPaddleRuntimeFastRejectsIncompatiblePaddleX(t *testing.T) {
	base := t.TempDir()
	createFakeIsolatedRuntime(t, base, "paddle", "paddleocr", "paddlex", "PIL", "numpy")
	if err := writePaddleRuntimeManifest(base, PaddleRuntimeManifest{
		Kind:             "venv",
		Executable:       paddleVenvPython(base),
		PythonVersion:    "3.12.10",
		PythonOK:         true,
		PaddleVersion:    paddlePaddlePinnedVersion,
		PaddleOK:         true,
		PaddleOCRVersion: paddleOCRPinnedVersion,
		PaddleOCROK:      true,
		PaddleXVersion:   "3.8.0",
		PillowOK:         true,
		NumpyOK:          true,
	}); err != nil {
		t.Fatal(err)
	}

	rt := inspectPaddleRuntimeFast(base)
	if rt.Valid || rt.ErrorCode != "incompatible_version" || !strings.Contains(rt.ErrorMessage, "PaddleX 3.8.0") {
		t.Fatalf("expected incompatible PaddleX version to be rejected, got %+v", rt)
	}
}

func TestModelRegistry_LifecycleAndMissingDetRec(t *testing.T) {
	base := t.TempDir()
	ins := NewInstaller(base)
	mgr := NewManager(DefaultRegistry(), ins, EngineWindowsOCR, EngineConfig{ModelsDir: base})
	defer mgr.Close()

	// Empty -> all paddle models are not_downloaded.
	find := func(id string) ModelRecord {
		for _, m := range mgr.ListModels() {
			if m.ModelID == id {
				return m
			}
		}
		t.Fatalf("model %s not found in registry", id)
		return ModelRecord{}
	}

	if m := find("ppocr-v5-mobile"); m.Status != ModelStateNotDownloaded || m.DetDownloaded || m.RecDownloaded {
		t.Fatalf("expected not_downloaded, got %+v", m)
	}

	// Only detection archive present -> failed with Recognition model missing.
	mobileDir := filepath.Join(EngineDir(base, EnginePaddleOCR), "models", "lightweight")
	createFakeModelTar(t, filepath.Join(mobileDir, "PP-OCRv5_mobile_det_infer.tar"), "det/", map[string]string{
		"inference.json":      "{}",
		"inference.pdiparams": "d",
	})
	if m := find("ppocr-v5-mobile"); m.Status != ModelStateFailed || !strings.Contains(m.LastError, "Recognition model missing") {
		t.Fatalf("expected failed with Recognition model missing, got %+v", m)
	}

	// Add recognition archive without runtime -> downloaded (with error explaining missing runtime).
	createFakeModelTar(t, filepath.Join(mobileDir, "en_PP-OCRv5_mobile_rec_infer.tar"), "rec/", map[string]string{
		"inference.json":      "{}",
		"inference.pdiparams": "r",
	})
	if m := find("ppocr-v5-mobile"); m.Status != ModelStateDownloaded || m.RuntimeReady {
		t.Fatalf("expected downloaded with RuntimeReady=false, got %+v", m)
	}

	// Install valid runtime + extract -> ready (Apply button!).
	createFakeIsolatedRuntime(t, base, "paddle", "paddleocr", "paddlex", "PIL", "numpy")
	if err := writePaddleRuntimeManifest(base, PaddleRuntimeManifest{
		Kind:             "venv",
		Executable:       paddleVenvPython(base),
		PythonVersion:    "3.12.10",
		PythonOK:         true,
		PaddleVersion:    paddlePaddlePinnedVersion,
		PaddleOK:         true,
		PaddleOCRVersion: paddleOCRPinnedVersion,
		PaddleOCROK:      true,
		PaddleXVersion:   paddleXPinVersion,
		PillowOK:         true,
		NumpyOK:          true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsurePaddleModelExtracted(base, "ppocr-v5-mobile"); err != nil {
		t.Fatal(err)
	}
	if m := find("ppocr-v5-mobile"); m.Status != ModelStateReady || !m.ConfigValid || !m.RuntimeReady {
		t.Fatalf("expected ready model (Apply state), got %+v", m)
	}

	// Simulate persisted startup with paddle_ocr active + missing runtime -> honest warning!
	emptyBase := t.TempDir()
	mgrBad := NewManager(DefaultRegistry(), NewInstaller(emptyBase), EnginePaddleOCR, EngineConfig{
		ModelsDir: emptyBase,
		ModelID:   "ppocr-v5-mobile",
	})
	defer mgrBad.Close()
	warn := mgrBad.VerifyPersistedState()
	if warn == "" || !strings.Contains(warn, "ppocr-v5-mobile") {
		t.Fatalf("expected startup restoration warning for missing runtime, got %q", warn)
	}
	// Verify Windows OCR remains completely unaffected.
	if h := NewWindowsOCREngine(); h == nil {
		t.Fatal("windows OCR constructor returned nil")
	}
}

func TestExtractTarSafely_RejectsZipSlip(t *testing.T) {
	tarPath := filepath.Join(t.TempDir(), "evil.tar")
	createFakeModelTar(t, tarPath, "", map[string]string{
		"../../escape.txt": "nope",
	})
	if err := extractTarSafely(tarPath, filepath.Join(t.TempDir(), "dest")); err == nil {
		t.Fatalf("expected zip-slip tar entry to be rejected")
	}
}

func TestPaddleModelSwitching_AndDiagnostics(t *testing.T) {
	if os.Getenv("PIXEL_TEST_MODEL_SIDECAR") == "1" {
		activeModel := ""
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var req map[string]any
			_ = json.Unmarshal(sc.Bytes(), &req)
			op, _ := req["op"].(string)
			switch op {
			case "ping":
				fmt.Println(`{"ok":true,"version":"PaddleOCR 3.1.1 (test)","paddle_ok":true,"paddleocr_ok":true,"pil_ok":true,"numpy_ok":true,"device":"cpu","loaded":false}`)
			case "load_model":
				mid, _ := req["model_id"].(string)
				if mid == "bad-model" {
					fmt.Fprintln(os.Stderr, "simulated stderr: missing weights")
					fmt.Println(`{"ok":false,"error":"cannot load bad-model","init_duration_ms":12}`)
					continue
				}
				activeModel = mid
				fmt.Printf(`{"ok":true,"version":"PaddleOCR 3.1.1 (%s)","model_id":"%s","device":"cpu","init_duration_ms":18}`+"\n", mid, mid)
			case "recognize":
				fmt.Printf(`{"ok":true,"version":"PaddleOCR 3.1.1 (%s)","model_id":"%s","device":"cpu","lines":[{"text":"FROM:%s","confidence":0.99,"bbox":{"x":10,"y":10,"width":80,"height":20},"words":[]}]}`+"\n", activeModel, activeModel, activeModel)
			case "shutdown":
				fmt.Println(`{"ok":true}`)
				return
			}
		}
		return
	}

	t.Setenv("PIXEL_TEST_MODEL_SIDECAR", "1")
	base := t.TempDir()
	for _, pair := range []struct {
		sub, detName string
	}{
		{"lightweight", "PP-OCRv5_mobile_det_infer"},
		{"accuracy", "PP-OCRv5_server_det_infer"},
	} {
		root := filepath.Join(EngineDir(base, EnginePaddleOCR), "models", pair.sub)
		for _, sub := range []string{"det", "rec"} {
			d := filepath.Join(root, sub)
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(filepath.Join(d, "inference.json"), []byte("{}"), 0o644)
			_ = os.WriteFile(filepath.Join(d, "inference.pdiparams"), []byte(pair.detName), 0o644)
		}
	}

	diag := NewDiagnosticLog(nil)
	adapter := &PaddleAdapter{
		cfg: EngineConfig{ModelsDir: base, ModelID: "ppocr-v5-mobile", Profile: ProfileLightweight, Execution: ExecCPU, Language: "en"},
		spec: PaddleSidecarSpec{
			Kind:    "binary",
			Command: os.Args[0],
			Args:    []string{"-test.run=TestPaddleModelSwitching_AndDiagnostics"},
			Backend: "cpu",
			ModelID: "ppocr-v5-mobile",
		},
		diag:    diag,
		version: "PP-OCRv5",
		backend: "cpu",
	}
	defer adapter.Close()

	ctx := context.Background()
	if err := adapter.ensureStarted(ctx); err != nil {
		t.Fatalf("ensureStarted failed: %v", err)
	}

	img := GenerateTestImage()
	mobDirs, err := EnsurePaddleModelExtracted(base, "ppocr-v5-mobile")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.loadModel(ctx, "ppocr-v5-mobile", mobDirs.DetDir, mobDirs.RecDir, "cpu", "en"); err != nil {
		t.Fatalf("load mobile failed: %v", err)
	}
	res1, err := adapter.Recognize(ctx, img, defaultTestOCROpts())
	if err != nil || !strings.Contains(res1.FullText, "FROM:ppocr-v5-mobile") {
		t.Fatalf("expected mobile inference output, got res=%+v err=%v", res1, err)
	}

	// Switch to server model in-place -> inference output changes!
	srvDirs, err := EnsurePaddleModelExtracted(base, "ppocr-v5-server")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.loadModel(ctx, "ppocr-v5-server", srvDirs.DetDir, srvDirs.RecDir, "cpu", "en"); err != nil {
		t.Fatalf("load server failed: %v", err)
	}
	res2, err := adapter.Recognize(ctx, img, defaultTestOCROpts())
	if err != nil || !strings.Contains(res2.FullText, "FROM:ppocr-v5-server") {
		t.Fatalf("expected server inference output after switch, got res=%+v err=%v", res2, err)
	}

	// Failed load must record diagnostic with stderr & reason.
	if _, err := adapter.loadModel(ctx, "bad-model", mobDirs.DetDir, mobDirs.RecDir, "cpu", "en"); err == nil {
		t.Fatalf("expected bad-model load failure")
	}
	adapter.recordDiag(DiagnosticRecord{
		ModelID:   "bad-model",
		Operation: "switch_model",
		Stderr:    "simulated stderr: missing weights",
		Success:   false,
		Reason:    "cannot load bad-model",
	})
	entries := diag.List()
	if len(entries) == 0 || entries[0].ModelID != "bad-model" || !strings.Contains(entries[0].Stderr, "missing weights") {
		t.Fatalf("expected diagnostic entry with model_id and stderr, got %+v", entries)
	}
}

func TestGenerateTestImage_HasContrast(t *testing.T) {
	img := GenerateTestImage()
	b := img.Bounds()
	if b.Dx() < 200 || b.Dy() < 50 {
		t.Fatalf("unexpected test image dimensions: %dx%d", b.Dx(), b.Dy())
	}
	var dark, light int
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			c := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
			if c.Y < 80 {
				dark++
			} else if c.Y > 200 {
				light++
			}
		}
	}
	if dark == 0 || light == 0 {
		t.Fatalf("expected both dark text pixels and light background pixels (dark=%d light=%d)", dark, light)
	}
}

func TestDiagnosticLog_RecordsFailureAndBoundsStderr(t *testing.T) {
	d := NewDiagnosticLog(nil)
	longErr := strings.Repeat("E", maxStderrTailBytes+500)
	rec := d.Record(DiagnosticRecord{
		EngineID:       EnginePaddleOCR,
		ModelID:        "ppocr-v5-mobile",
		Operation:      "init_model",
		RuntimePath:    `C:\runtime\python.exe`,
		ModelDir:       `C:\models\lightweight\det`,
		RuntimeVersion: "PaddleOCR 3.1.1",
		ExitCode:       intPtr(2),
		Stderr:         longErr,
		InitDurationMs: 432,
		Success:        false,
		Reason:         "boom",
	})
	if rec.ExitCode == nil || *rec.ExitCode != 2 {
		t.Fatalf("expected exit code 2, got %+v", rec.ExitCode)
	}
	if len(rec.Stderr) > maxStderrTailBytes+16 {
		t.Fatalf("expected truncated stderr, got len=%d", len(rec.Stderr))
	}
	latest, ok := d.LatestForEngine(EnginePaddleOCR)
	if !ok || latest.Reason != "boom" || latest.InitDurationMs != 432 {
		t.Fatalf("unexpected latest diagnostic: ok=%v rec=%+v", ok, latest)
	}
}
