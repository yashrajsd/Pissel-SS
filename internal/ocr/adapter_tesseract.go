package ocr

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// TesseractAdapter invokes Tesseract OCR via stdin PNG -> stdout TSV (zero temp files),
// preserving word-level bounding boxes, confidence scores, and original coordinate space.
type TesseractAdapter struct {
	cfg     EngineConfig
	exePath string
	version string
}

func findTesseractBinary(modelsDir string) string {
	managed := filepath.Join(EngineDir(modelsDir, EngineTesseract), "bin", "tesseract.exe")
	if fileExists(managed) {
		return managed
	}
	if p, err := exec.LookPath("tesseract"); err == nil {
		return p
	}
	candidates := []string{
		`C:\Program Files\Tesseract-OCR\tesseract.exe`,
		`C:\Program Files (x86)\Tesseract-OCR\tesseract.exe`,
	}
	for _, c := range candidates {
		if fileExists(c) {
			return c
		}
	}
	return ""
}

func listInstalledTesseractLangs(modelsDir string) []string {
	dirs := []string{
		filepath.Join(EngineDir(modelsDir, EngineTesseract), "tessdata"),
		`C:\Program Files\Tesseract-OCR\tessdata`,
	}
	seen := make(map[string]struct{})
	var out []string
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasSuffix(strings.ToLower(name), ".traineddata") {
				code := strings.TrimSuffix(name, filepath.Ext(name))
				if _, ok := seen[code]; !ok {
					seen[code] = struct{}{}
					out = append(out, code)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func newTesseractAdapter(cfg EngineConfig, hw HardwareInfo) (ManagedEngine, error) {
	if cfg.ModelsDir == "" {
		cfg.ModelsDir = DefaultModelsDir()
	}
	exe := findTesseractBinary(cfg.ModelsDir)
	ver := "unknown"
	if exe != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "--version")
		hideWindowIfSupported(cmd)
		if out, err := cmd.Output(); err == nil {
			first := strings.TrimSpace(strings.Split(string(out), "\n")[0])
			if first != "" {
				ver = first
			}
		}
	}
	return &TesseractAdapter{cfg: cfg, exePath: exe, version: ver}, nil
}

func describeTesseract(cfg EngineConfig, hw HardwareInfo) EngineDescriptor {
	exe := findTesseractBinary(cfg.ModelsDir)
	langs := listInstalledTesseractLangs(cfg.ModelsDir)
	state := InstallRuntimeMissing
	runtimeState := InstallRuntimeMissing
	modelsDownloaded := len(langs) > 0
	runtimeReady := exe != ""
	canTest := false
	testDisReason := "Tesseract binary is not installed"
	msg := "Tesseract executable not detected. Install Tesseract OCR, then download language packs separately."
	if exe != "" {
		runtimeState = InstallReady
		if len(langs) == 0 {
			state = InstallNotDownloaded
			msg = "Tesseract binary found, but no .traineddata language packs are installed."
			testDisReason = msg
		} else {
			state = InstallReady
			canTest = true
			testDisReason = ""
			msg = fmt.Sprintf("Ready (%d language pack(s): %s)", len(langs), strings.Join(langs, ", "))
		}
	} else if !modelsDownloaded {
		state = InstallNotDownloaded
	}
	supported := make([]string, 0, len(TesseractLanguageArtifacts))
	for k := range TesseractLanguageArtifacts {
		supported = append(supported, k)
	}
	sort.Strings(supported)

	return EngineDescriptor{
		ID:                  EngineTesseract,
		Name:                "Tesseract OCR",
		Version:             "5.x (CPU)",
		Description:         "Mature open-source CPU OCR engine with word-level bounding boxes, confidence scores, and separately downloadable language packs.",
		Positioning:         "Lightweight Open-Source CPU Engine",
		Optional:            true,
		SupportsCPU:         true,
		SupportsGPU:         false,
		GPUAvailable:        false,
		ConfidenceReported:  true,
		DependencyKind:      "standalone",
		DependencyBadge:     "Standalone – Independent runtime",
		DependencyNote:      "No Python required. Install Tesseract OCR independently, then download tessdata language packs here.",
		DiskStorageMB:       "~30–60 MB binary + ~1–4 MB per language pack",
		RuntimeRAMMB:        "~80–250 MB",
		Profiles:            []EngineProfile{ProfileLightweight, ProfileBalanced},
		SupportedLanguages:  supported,
		InstalledLanguages:  langs,
		InstallState:        state,
		RuntimeState:        runtimeState,
		ModelsDownloaded:    modelsDownloaded,
		RuntimeReady:        runtimeReady,
		RuntimePath:         exe,
		ModelStatus:         msg,
		InstallDir:          EngineDir(cfg.ModelsDir, EngineTesseract),
		StatusMessage:       msg,
		CanInstall:          true, // Downloads tessdata language packs on demand!
		CanUninstall:        dirExists(EngineDir(cfg.ModelsDir, EngineTesseract)),
		CanTest:             canTest,
		TestDisabledReason:  testDisReason,
		DownloadSizeSummary: "~1–4 MB per fast language pack",
	}
}

func (a *TesseractAdapter) ID() EngineID    { return EngineTesseract }
func (a *TesseractAdapter) Name() string    { return "tesseract" }
func (a *TesseractAdapter) Version() string { return a.version }
func (a *TesseractAdapter) Descriptor() EngineDescriptor {
	return describeTesseract(a.cfg, HardwareInfo{})
}
func (a *TesseractAdapter) Close() error { return nil }

func (a *TesseractAdapter) Health(ctx context.Context) EngineHealth {
	exe := findTesseractBinary(a.cfg.ModelsDir)
	if exe == "" {
		return EngineHealth{
			Healthy:           false,
			Installed:         false,
			InstallState:      string(InstallNotInstalled),
			ExecutionBackend:  "cpu",
			Message:           "Tesseract binary is not installed",
			FallbackAvailable: true,
		}
	}
	langs := listInstalledTesseractLangs(a.cfg.ModelsDir)
	if len(langs) == 0 {
		return EngineHealth{
			Healthy:           false,
			Installed:         false,
			InstallState:      string(InstallCorrupted),
			ExecutionBackend:  "cpu",
			Message:           "No Tesseract .traineddata language packs found",
			FallbackAvailable: true,
		}
	}
	return EngineHealth{
		Healthy:          true,
		Installed:        true,
		InstallState:     string(InstallInstalled),
		ExecutionBackend: "cpu",
		Message:          fmt.Sprintf("Tesseract ready (%s)", a.version),
	}
}

func (a *TesseractAdapter) Recognize(ctx context.Context, img image.Image, opts document.OCROptions) (*models.OCRResult, error) {
	if img == nil {
		return nil, errors.New("ocr input image is nil")
	}
	if a.exePath == "" {
		return nil, errors.New("Tesseract OCR binary is not installed")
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
			ExecutionProvider:  "cpu",
			ImageWidth:         origW,
			ImageHeight:        origH,
			ConfidenceReported: true,
			DurationMs:         time.Since(start).Milliseconds(),
		}, nil
	}

	pre := Preprocess(img, opts.Preprocess)
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, pre.Image); err != nil {
		return nil, fmt.Errorf("encode PNG for Tesseract: %w", err)
	}

	lang := strings.TrimSpace(opts.Language)
	if lang == "" {
		lang = strings.TrimSpace(a.cfg.Language)
	}
	if lang == "" {
		lang = "eng"
	}

	args := []string{"stdin", "stdout", "-l", lang}
	managedTessdata := filepath.Join(EngineDir(a.cfg.ModelsDir, EngineTesseract), "tessdata")
	if dirExists(managedTessdata) {
		args = append(args, "--tessdata-dir", managedTessdata)
	}
	args = append(args, "--oem", "1", "--psm", "3", "tsv")

	cmd := exec.CommandContext(ctx, a.exePath, args...)
	hideWindowIfSupported(cmd)
	cmd.Stdin = bytes.NewReader(pngBuf.Bytes())
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("tesseract failed: %w (%s)", err, strings.TrimSpace(stderrBuf.String()))
	}

	res := ParseTesseractTSV(string(out), a.Name(), a.version, lang)
	RescaleOCRResult(res, origW, origH, pre.ScaleX, pre.ScaleY)
	ensureResultBBox(res)
	res.DurationMs = time.Since(start).Milliseconds()
	return NormalizeResult(res), nil
}

// ParseTesseractTSV converts Tesseract TSV output (level 5 word rows) into a normalized
// OCRResult with grouped lines, union bounding boxes, and [0, 1] confidence scores.
func ParseTesseractTSV(tsv, engineName, version, lang string) *models.OCRResult {
	type lineKey struct {
		block, par, line int
	}
	lineOrder := make([]lineKey, 0)
	lineWords := make(map[lineKey][]models.OCRWord)

	sc := bufio.NewScanner(strings.NewReader(tsv))
	headerSkipped := false
	for sc.Scan() {
		row := sc.Text()
		if !headerSkipped {
			headerSkipped = true
			continue
		}
		cols := strings.Split(row, "\t")
		if len(cols) < 12 {
			continue
		}
		level, err := strconv.Atoi(cols[0])
		if err != nil || level != 5 { // word level only
			continue
		}
		text := strings.TrimSpace(cols[11])
		if text == "" {
			continue
		}
		block, _ := strconv.Atoi(cols[2])
		par, _ := strconv.Atoi(cols[3])
		lineNum, _ := strconv.Atoi(cols[4])
		left, _ := strconv.Atoi(cols[6])
		top, _ := strconv.Atoi(cols[7])
		width, _ := strconv.Atoi(cols[8])
		height, _ := strconv.Atoi(cols[9])
		confRaw, _ := strconv.ParseFloat(cols[10], 64)
		conf := 0.0
		if confRaw >= 0 {
			conf = clampConfidence(confRaw)
		}

		k := lineKey{block: block, par: par, line: lineNum}
		if _, exists := lineWords[k]; !exists {
			lineOrder = append(lineOrder, k)
		}
		lineWords[k] = append(lineWords[k], models.OCRWord{
			Text:       text,
			BBox:       models.BoundingBox{X: left, Y: top, Width: width, Height: height},
			Confidence: conf,
		})
	}

	res := &models.OCRResult{
		Engine:             engineName,
		EngineVersion:      version,
		Language:           lang,
		ExecutionProvider:  "cpu",
		ConfidenceReported: true,
		Lines:              make([]models.OCRLine, 0, len(lineOrder)),
	}

	var totalConf float64
	var totalN int
	for _, k := range lineOrder {
		words := lineWords[k]
		if len(words) == 0 {
			continue
		}
		parts := make([]string, len(words))
		boxes := make([]models.BoundingBox, 0, len(words))
		var cSum float64
		var cN int
		for i, w := range words {
			parts[i] = w.Text
			if !w.BBox.IsEmpty() {
				boxes = append(boxes, w.BBox)
			}
			if w.Confidence > 0 {
				cSum += w.Confidence
				cN++
			}
		}
		lConf := 0.0
		if cN > 0 {
			lConf = cSum / float64(cN)
			totalConf += lConf
			totalN++
		}
		res.Lines = append(res.Lines, models.OCRLine{
			Text:       strings.Join(parts, " "),
			BBox:       models.UnionBoxes(boxes),
			Confidence: lConf,
			Words:      words,
		})
	}
	if totalN > 0 {
		res.Confidence = totalConf / float64(totalN)
	}
	return res
}
