package ocr

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

type fakeManagedEngine struct {
	id       EngineID
	name     string
	version  string
	healthy  bool
	healthMs string
	closed   atomic.Int32
	confRep  bool
	conf     float64
	text     string
	execProv string
}

func (f *fakeManagedEngine) ID() EngineID    { return f.id }
func (f *fakeManagedEngine) Name() string    { return f.name }
func (f *fakeManagedEngine) Version() string { return f.version }
func (f *fakeManagedEngine) Descriptor() EngineDescriptor {
	return EngineDescriptor{ID: f.id, Name: f.name, Version: f.version, InstallState: InstallInstalled}
}
func (f *fakeManagedEngine) Health(context.Context) EngineHealth {
	return EngineHealth{Healthy: f.healthy, Installed: f.healthy, Message: f.healthMs}
}
func (f *fakeManagedEngine) Close() error {
	f.closed.Add(1)
	return nil
}
func (f *fakeManagedEngine) Recognize(ctx context.Context, img image.Image, opts document.OCROptions) (*models.OCRResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &models.OCRResult{
		Engine:             f.name,
		EngineVersion:      f.version,
		ExecutionProvider:  f.execProv,
		ImageWidth:         img.Bounds().Dx(),
		ImageHeight:        img.Bounds().Dy(),
		FullText:           f.text,
		Confidence:         f.conf,
		ConfidenceReported: f.confRep,
		Lines: []models.OCRLine{
			{
				Text:       f.text,
				Confidence: f.conf,
				BBox:       models.BoundingBox{X: 10, Y: 10, Width: 100, Height: 20},
				Words: []models.OCRWord{
					{Text: "Hello", BBox: models.BoundingBox{X: 10, Y: 10, Width: 45, Height: 20}, Confidence: f.conf},
					{Text: "OCR", BBox: models.BoundingBox{X: 60, Y: 10, Width: 50, Height: 20}, Confidence: f.conf},
				},
			},
		},
	}, nil
}

func TestRegistryAndManager_SwitchAndNoSilentFallback(t *testing.T) {
	reg := NewRegistry()
	engA := &fakeManagedEngine{id: EngineWindowsOCR, name: "win", version: "1.0", healthy: true, text: "Hello OCR", confRep: false, execProv: "native"}
	engB := &fakeManagedEngine{id: EnginePaddleOCR, name: "paddle", version: "v5", healthy: true, text: "Hello OCR", confRep: true, conf: 0.96, execProv: "cpu"}
	engBad := &fakeManagedEngine{id: EngineTesseract, name: "tess", version: "5.4", healthy: false, healthMs: "missing eng.traineddata"}

	reg.Register(EngineWindowsOCR, func(EngineConfig, HardwareInfo) (ManagedEngine, error) { return engA, nil }, func(EngineConfig, HardwareInfo) EngineDescriptor {
		return engA.Descriptor()
	})
	reg.Register(EnginePaddleOCR, func(EngineConfig, HardwareInfo) (ManagedEngine, error) { return engB, nil }, func(EngineConfig, HardwareInfo) EngineDescriptor {
		return engB.Descriptor()
	})
	reg.Register(EngineTesseract, func(EngineConfig, HardwareInfo) (ManagedEngine, error) { return engBad, nil }, func(EngineConfig, HardwareInfo) EngineDescriptor {
		return engBad.Descriptor()
	})

	mgr := NewManager(reg, NewInstaller(t.TempDir()), EngineWindowsOCR, EngineConfig{})
	defer mgr.Close()

	// Discovery lists all 3 engines without loading models.
	if got := len(mgr.ListEngines()); got != 3 {
		t.Fatalf("expected 3 registered engines, got %d", got)
	}

	// Switch to healthy PaddleOCR -> closes previous engine cleanly.
	img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	if _, err := mgr.Recognize(context.Background(), img, document.OCROptions{}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Switch(context.Background(), EnginePaddleOCR, EngineConfig{}); err != nil {
		t.Fatalf("Switch to PaddleOCR failed: %v", err)
	}
	if engA.closed.Load() != 1 {
		t.Fatalf("expected previous engine A to be closed on switch")
	}
	if mgr.ActiveID() != EnginePaddleOCR {
		t.Fatalf("expected active engine paddle_ocr, got %s", mgr.ActiveID())
	}

	// Attempting to switch to unhealthy Tesseract must FAIL and keep PaddleOCR active (no silent fallback).
	if err := mgr.Switch(context.Background(), EngineTesseract, EngineConfig{}); err == nil {
		t.Fatalf("expected Switch to unhealthy engine to fail")
	}
	if mgr.ActiveID() != EnginePaddleOCR {
		t.Fatalf("expected previous healthy engine paddle_ocr preserved after failed switch, got %s", mgr.ActiveID())
	}

	// Benchmark compares engines cleanly and reports confidence honesty flag.
	comp := mgr.Benchmark(context.Background(), img, []EngineID{EngineWindowsOCR, EnginePaddleOCR}, document.OCROptions{})
	if len(comp.Entries) != 2 {
		t.Fatalf("expected 2 benchmark entries, got %d", len(comp.Entries))
	}
	if comp.Entries[0].ConfidenceReported || !comp.Entries[1].ConfidenceReported {
		t.Fatalf("expected ConfidenceReported=[false, true], got [%v, %v]",
			comp.Entries[0].ConfidenceReported, comp.Entries[1].ConfidenceReported)
	}
	if comp.Entries[1].WordCount != 2 || comp.Entries[1].LineCount != 1 {
		t.Fatalf("unexpected benchmark counts: %+v", comp.Entries[1])
	}

	// Context cancellation propagates cleanly.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := mgr.Recognize(cctx, img, document.OCROptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestDefaultRegistry_StartupWithoutOptionalEngines(t *testing.T) {
	mgr := NewManager(DefaultRegistry(), NewInstaller(t.TempDir()), EngineWindowsOCR, EngineConfig{
		ModelsDir: t.TempDir(),
	})
	defer mgr.Close()

	list := mgr.ListEngines()
	if len(list) != 5 {
		t.Fatalf("expected 5 engines (windows, paddle, tesseract, easyocr, doctr), got %d", len(list))
	}
	var foundPaddle, foundTess, foundEasy, foundDocTR bool
	for _, d := range list {
		switch d.ID {
		case EnginePaddleOCR:
			foundPaddle = d.InstallState == InstallNotDownloaded && !d.RuntimeReady && !d.CanTest && d.DiskStorageMB != "" && d.RuntimeRAMMB != ""
		case EngineTesseract:
			foundTess = d.CanInstall && d.DiskStorageMB != ""
		case EngineEasyOCR:
			foundEasy = d.FutureExtension && d.InstallState == InstallUnavailable
		case EngineDocTR:
			foundDocTR = d.FutureExtension && d.InstallState == InstallUnavailable
		}
	}
	if !foundPaddle || !foundTess || !foundEasy || !foundDocTR {
		t.Fatalf("unexpected default registry states: %+v", list)
	}
}

func TestInstaller_VerifyChecksumCorruptAndUninstall(t *testing.T) {
	payload := []byte("fake-traineddata-payload-bytes")
	sum := sha256.Sum256(payload)
	validHash := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	ins := NewInstaller(t.TempDir())

	// Failed HTTP download reports error.
	if _, err := ins.DownloadArtifact(context.Background(), EngineTesseract, ModelArtifact{
		Name:    "broken",
		URL:     srv.URL + "/fail",
		RelPath: "tessdata/broken.traineddata",
	}); err == nil {
		t.Fatalf("expected download failure for HTTP 500")
	}

	// Checksum mismatch removes corrupted file and returns error.
	if _, err := ins.DownloadArtifact(context.Background(), EngineTesseract, ModelArtifact{
		Name:    "corrupt",
		URL:     srv.URL + "/ok",
		RelPath: "tessdata/corrupt.traineddata",
		SHA256:  strings.Repeat("0", 64),
	}); err == nil {
		t.Fatalf("expected checksum mismatch error")
	}
	if fileExists(filepath.Join(EngineDir(ins.BaseDir(), EngineTesseract), "tessdata", "corrupt.traineddata")) {
		t.Fatalf("corrupted artifact must not be finalized")
	}

	// Valid checksum installs cleanly.
	dest, err := ins.DownloadArtifact(context.Background(), EngineTesseract, ModelArtifact{
		Name:      "eng",
		URL:       srv.URL + "/ok",
		RelPath:   "tessdata/eng.traineddata",
		SizeBytes: int64(len(payload)),
		SHA256:    validHash,
	})
	if err != nil {
		t.Fatalf("valid download failed: %v", err)
	}
	if !fileExists(dest) {
		t.Fatalf("expected downloaded file at %s", dest)
	}

	// Uninstall refuses built-in Windows OCR, succeeds for optional Tesseract.
	if err := ins.Uninstall(EngineWindowsOCR); err == nil {
		t.Fatalf("expected uninstall of Windows OCR to be refused")
	}
	if err := ins.Uninstall(EngineTesseract); err != nil {
		t.Fatalf("uninstall Tesseract failed: %v", err)
	}
	if dirExists(EngineDir(ins.BaseDir(), EngineTesseract)) {
		t.Fatalf("expected Tesseract directory removed after uninstall")
	}
}

func TestParseTesseractTSV_CoordsAndConfidence(t *testing.T) {
	tsv := strings.Join([]string{
		"level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext",
		"1\t1\t0\t0\t0\t0\t0\t0\t800\t200\t-1\t",
		"5\t1\t1\t1\t1\t1\t20\t30\t60\t18\t95.5\tPixel",
		"5\t1\t1\t1\t1\t2\t88\t30\t82\t18\t90.5\tStructure",
		"5\t1\t1\t1\t2\t1\t20\t60\t40\t16\t80.0\tOCR",
	}, "\n")

	res := ParseTesseractTSV(tsv, "tesseract", "5.4", "eng")
	if !res.ConfidenceReported || len(res.Lines) != 2 {
		t.Fatalf("unexpected TSV result: %+v", res)
	}
	if res.Lines[0].Text != "Pixel Structure" {
		t.Fatalf("expected grouped line 'Pixel Structure', got %q", res.Lines[0].Text)
	}
	if res.Lines[0].BBox != (models.BoundingBox{X: 20, Y: 30, Width: 150, Height: 18}) {
		t.Fatalf("unexpected union line bbox: %+v", res.Lines[0].BBox)
	}
	if res.Lines[0].Confidence < 0.92 || res.Lines[0].Confidence > 0.94 {
		t.Fatalf("expected normalized avg confidence ~0.93, got %.4f", res.Lines[0].Confidence)
	}
}

// TestPaddleSidecarProtocol exercises PaddleAdapter end-to-end against a mock sidecar
// subprocess (using the Go test binary itself — zero Python dependency required).
func TestPaddleSidecarProtocol(t *testing.T) {
	if os.Getenv("PIXEL_TEST_SIDECAR") == "1" {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var req map[string]any
			_ = json.Unmarshal(sc.Bytes(), &req)
			switch req["op"] {
			case "ping":
				fmt.Println(`{"ok":true,"version":"PP-OCRv5-mobile","device":"cpu"}`)
			case "recognize":
				fmt.Println(`{"ok":true,"device":"cpu","lines":[{"text":"Hello Paddle","confidence":97.2,"bbox":{"x":20,"y":40,"width":160,"height":30},"words":[{"text":"Hello","confidence":0.98,"bbox":{"x":20,"y":40,"width":70,"height":30}},{"text":"Paddle","confidence":0.96,"bbox":{"x":100,"y":40,"width":80,"height":30}}]}]}`)
			case "shutdown":
				fmt.Println(`{"ok":true}`)
				return
			}
		}
		return
	}

	t.Setenv("PIXEL_TEST_SIDECAR", "1")
	adapter := &PaddleAdapter{
		cfg: EngineConfig{Profile: ProfileLightweight, Execution: ExecGPU, Language: "en"},
		hw:  HardwareInfo{GPUCompatible: false}, // simulate GPU unavailable -> graceful CPU fallback
		spec: PaddleSidecarSpec{
			Command: os.Args[0],
			Args:    []string{"-test.run=TestPaddleSidecarProtocol"},
			Backend: "cpu",
		},
		version: "PP-OCRv5",
		backend: "cpu",
	}
	defer adapter.Close()

	// Use a small 100x50 image so Preprocess auto-upscales 2x, verifying coordinate rescaling!
	img := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	res, err := adapter.Recognize(context.Background(), img, document.OCROptions{
		Preprocess: document.DefaultPreprocessOptions(),
	})
	if err != nil {
		t.Fatalf("PaddleAdapter.Recognize failed: %v", err)
	}
	if res.ExecutionProvider != "cpu" {
		t.Fatalf("expected graceful CPU fallback, got %q", res.ExecutionProvider)
	}
	if !res.ConfidenceReported || res.Confidence < 0.96 || res.Confidence > 0.98 {
		t.Fatalf("expected confidence normalized to ~0.972, got %.4f (reported=%v)", res.Confidence, res.ConfidenceReported)
	}
	// Preprocessor auto-upscaled 2x; original coords must be halved back to [10, 20, 80, 15].
	if res.Lines[0].BBox != (models.BoundingBox{X: 10, Y: 20, Width: 80, Height: 15}) {
		t.Fatalf("expected bbox rescaled to original screenshot coordinates (10,20 80x15), got %+v", res.Lines[0].BBox)
	}
	if res.ImageWidth != 100 || res.ImageHeight != 50 {
		t.Fatalf("expected original screenshot dimensions 100x50, got %dx%d", res.ImageWidth, res.ImageHeight)
	}
}

func TestInstaller_ProfileManifestUpdateAndRemove(t *testing.T) {
	partA := []byte(strings.Repeat("A", 1024))
	partB := []byte(strings.Repeat("B", 2048))
	sumA := sha256.Sum256(partA)
	sumB := sha256.Sum256(partB)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			_, _ = w.Write(partA)
		case "/b":
			_, _ = w.Write(partB)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	baseDir := t.TempDir()
	ins := NewInstaller(baseDir)
	ins.SetCatalog([]ModelProfileInfo{
		{
			ID:        "ppocr-v5-mobile",
			EngineID:  EnginePaddleOCR,
			Kind:      "model",
			Name:      "PP-OCRv5 Mobile",
			Profile:   ProfileLightweight,
			Version:   "1.0.0",
			SizeBytes: int64(len(partA) + len(partB)),
			Artifacts: []ModelArtifact{
				{Name: "Det", URL: srv.URL + "/a", RelPath: "models/lightweight/det.bin", SizeBytes: int64(len(partA)), SHA256: hex.EncodeToString(sumA[:])},
				{Name: "Rec", URL: srv.URL + "/b", RelPath: "models/lightweight/rec.bin", SizeBytes: int64(len(partB)), SHA256: hex.EncodeToString(sumB[:])},
			},
		},
		{
			ID:        "ppocr-v5-server",
			EngineID:  EnginePaddleOCR,
			Kind:      "model",
			Name:      "PP-OCRv5 Server",
			Profile:   ProfileAccuracy,
			Version:   "1.0.0",
			SizeBytes: int64(len(partA)),
			Artifacts: []ModelArtifact{
				{Name: "Srv", URL: srv.URL + "/a", RelPath: "models/accuracy/srv.bin", SizeBytes: int64(len(partA)), SHA256: hex.EncodeToString(sumA[:])},
			},
		},
	})

	var phases []string
	ins.SetProgressHandler(func(p InstallProgress) {
		phases = append(phases, p.Phase)
	})

	prof, err := ins.DownloadProfile(context.Background(), EnginePaddleOCR, "ppocr-v5-mobile")
	if err != nil {
		t.Fatalf("DownloadProfile failed: %v", err)
	}
	if !prof.Installed || prof.ActualSizeBytes != int64(len(partA)+len(partB)) {
		t.Fatalf("unexpected profile after install: %+v", prof)
	}
	sawInstalling := false
	for _, ph := range phases {
		if ph == "installing" {
			sawInstalling = true
		}
	}
	if !sawInstalling {
		t.Fatalf("expected 'installing' phase during profile finalization, got %v", phases)
	}

	// Simulate application restart: new Installer loads persisted manifest.json.
	ins2 := NewInstaller(baseDir)
	ins2.SetCatalog([]ModelProfileInfo{
		{
			ID:       "ppocr-v5-mobile",
			EngineID: EnginePaddleOCR,
			Kind:     "model",
			Name:     "PP-OCRv5 Mobile",
			Profile:  ProfileLightweight,
			Version:  "1.1.0", // bumped version -> should flag UpdateAvailable!
			Artifacts: []ModelArtifact{
				{Name: "Det", URL: srv.URL + "/a", RelPath: "models/lightweight/det.bin"},
				{Name: "Rec", URL: srv.URL + "/b", RelPath: "models/lightweight/rec.bin"},
			},
		},
	})

	summary := ins2.StorageSummary()
	if len(summary.Items) != 1 || !summary.Items[0].UpdateAvailable || summary.Items[0].LatestVersion != "1.1.0" {
		t.Fatalf("expected persisted model with UpdateAvailable=true, got %+v", summary)
	}
	if summary.TotalBytes < int64(len(partA)+len(partB)) {
		t.Fatalf("expected real disk bytes >= %d, got %d", len(partA)+len(partB), summary.TotalBytes)
	}

	// Remove individual model cleanly.
	if err := ins2.RemoveModel(EnginePaddleOCR, "ppocr-v5-mobile"); err != nil {
		t.Fatalf("RemoveModel failed: %v", err)
	}
	if len(ins2.StorageSummary().Items) != 0 {
		t.Fatalf("expected 0 installed items after RemoveModel")
	}
}

func TestInstaller_CancelAndDuplicatePrevention(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 4096))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
	}))
	defer srv.Close()
	defer close(release)

	ins := NewInstaller(t.TempDir())
	art := ModelArtifact{
		Name:      "Slow",
		URL:       srv.URL + "/slow",
		RelPath:   "models/slow.bin",
		SizeBytes: 1_000_000,
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := ins.DownloadArtifact(context.Background(), EnginePaddleOCR, art)
		errCh <- err
	}()

	<-started

	// Duplicate concurrent download for same engine must fail cleanly.
	if _, err := ins.DownloadArtifact(context.Background(), EnginePaddleOCR, art); err == nil {
		t.Fatalf("expected duplicate download error")
	}

	// Cancel stops active download cleanly.
	if !ins.Cancel(EnginePaddleOCR) {
		t.Fatalf("expected Cancel to return true for active download")
	}

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled after Cancel, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for cancelled download to abort")
	}
}

func TestPreparePaddleSingleDownloadAndVerification(t *testing.T) {
	base := t.TempDir()
	ins := NewInstaller(base)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("fake weights"))
	}))
	defer server.Close()
	prof, _ := ins.FindCatalogProfile(EnginePaddleOCR, "ppocr-v5-mobile")
	for i := range prof.Artifacts {
		prof.Artifacts[i].URL = server.URL
		prof.Artifacts[i].SHA256 = ""
		prof.Artifacts[i].SizeBytes = 12
	}
	ins.SetCatalog([]ModelProfileInfo{prof})
	dir := EngineDir(base, EnginePaddleOCR)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "paddleocr-sidecar.exe"), []byte("mock"), 0600); err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry()
	registry.Register(EnginePaddleOCR, func(cfg EngineConfig, hw HardwareInfo) (ManagedEngine, error) {
		if cfg.ModelID != prof.ID {
			t.Fatalf("wrong model %s", cfg.ModelID)
		}
		return &fakeManagedEngine{id: EnginePaddleOCR, healthy: true, text: "verified"}, nil
	}, nil)
	mgr := NewManager(registry, ins, EngineWindowsOCR, EngineConfig{ModelsDir: base})
	defer mgr.Close()
	for i := 0; i < 2; i++ {
		if err := mgr.PreparePaddle(context.Background(), prof.ID); err != nil {
			t.Fatal(err)
		}
		if p, _ := ins.Progress(EnginePaddleOCR); p.State != InstallReady || p.Target != prof.ID {
			t.Fatalf("unexpected final progress %+v", p)
		}
	}
	if requests.Load() != 2 || mgr.ActiveID() != EngineWindowsOCR {
		t.Fatalf("requests %d, active %s", requests.Load(), mgr.ActiveID())
	}
	if err := mgr.Switch(context.Background(), EnginePaddleOCR, EngineConfig{ModelID: "invalid"}); err == nil {
		t.Fatal("unknown model accepted")
	}
}

func TestPreparePaddleCancelReleasesReservation(t *testing.T) {
	ins := NewInstaller(t.TempDir())
	mgr := NewManager(nil, ins, EngineWindowsOCR, EngineConfig{})
	ins.SetProgressHandler(func(p InstallProgress) {
		if p.Phase == "installing" {
			if err := mgr.PreparePaddle(context.Background(), "ppocr-v5-server"); err == nil {
				t.Fatal("second installation accepted")
			}
			ins.Cancel(EnginePaddleOCR)
		}
	})
	err := mgr.PreparePaddle(context.Background(), "ppocr-v5-mobile")
	if !errors.Is(err, context.Canceled) || ins.IsDownloading(EnginePaddleOCR) {
		t.Fatalf("cancel failed: %v", err)
	}
	if p, _ := ins.Progress(EnginePaddleOCR); p.Phase != "cancelled" {
		t.Fatalf("unexpected final progress %+v", p)
	}
}

func TestParallelProfileResume(t *testing.T) {
	ins := NewInstaller(t.TempDir())
	prof, _ := ins.FindCatalogProfile(EnginePaddleOCR, "ppocr-v5-mobile")
	var count atomic.Int32
	both := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(3 * time.Second):
			t.Error("model downloads did not overlap")
		}
		if r.Header.Get("Range") != "bytes=3-" {
			t.Errorf("resume header %s", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", "bytes 3-5/6")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("def"))
	}))
	defer server.Close()
	for i, a := range prof.Artifacts {
		prof.Artifacts[i].URL = server.URL
		prof.Artifacts[i].SizeBytes = 6
		prof.Artifacts[i].SHA256 = ""
		path := filepath.Join(EngineDir(ins.BaseDir(), prof.EngineID), a.RelPath)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".part", []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ins.SetCatalog([]ModelProfileInfo{prof})
	if _, err := ins.DownloadProfile(context.Background(), prof.EngineID, prof.ID); err != nil {
		t.Fatal(err)
	}
	for _, a := range prof.Artifacts {
		data, err := os.ReadFile(filepath.Join(EngineDir(ins.BaseDir(), prof.EngineID), a.RelPath))
		if err != nil || string(data) != "abcdef" {
			t.Fatalf("resume: %q %v", data, err)
		}
	}
}

func TestPaddlePreloadAndIdenticalCapture(t *testing.T) {
	reg := NewRegistry()
	eng := &fakeManagedEngine{id: EnginePaddleOCR, healthy: true, text: "original"}
	loads := 0
	reg.Register(EnginePaddleOCR, func(EngineConfig, HardwareInfo) (ManagedEngine, error) { loads++; return eng, nil }, nil)
	mgr := NewManager(reg, NewInstaller(t.TempDir()), EnginePaddleOCR, EngineConfig{ModelID: "ppocr-v5-server"})
	defer mgr.Close()
	ctx := context.Background()
	if err := mgr.WarmPaddle(ctx); err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	opts := defaultTestOCROpts()
	run := func(want string) *models.OCRResult {
		r, err := mgr.Recognize(ctx, img, opts)
		if err != nil || r.FullText != want {
			t.Fatalf("wanted %q, got %+v (%v)", want, r, err)
		}
		return r
	}
	run("original").Lines[0].Text = "modified"
	eng.text = "new"
	if run("original").Lines[0].Text == "modified" {
		t.Fatal("shared cached lines")
	}
	img.Pix[0] = 1
	run("new")
	eng.text = "language"
	opts.Language = "fr"
	run("language")
	eng.text = "preprocessing"
	opts.Preprocess.Denoise = !opts.Preprocess.Denoise
	run("preprocessing")
	if _, _, err := mgr.TestEngine(ctx, EnginePaddleOCR, mgr.ActiveConfig(), img); err != nil {
		t.Fatal(err)
	}
	if loads != 1 || eng.closed.Load() != 0 {
		t.Fatalf("loaded %d times, closed %d", loads, eng.closed.Load())
	}
	eng.text = "switched"
	if err := mgr.Switch(ctx, EnginePaddleOCR, EngineConfig{ModelID: "ppocr-v5-mobile"}); err != nil {
		t.Fatal(err)
	}
	run("switched")
}
