package ocr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yashrajsd/pissel/pkg/models"
)

// DefaultModelsDir returns the application-managed OCR engines directory.
func DefaultModelsDir() string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "PixelToStructure", "ocr-engines")
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		return filepath.Join(cfg, "PixelToStructure", "ocr-engines")
	}
	return filepath.Join(os.TempDir(), "PixelToStructure", "ocr-engines")
}

// EngineDir returns the managed subdirectory for a specific engine ID.
func EngineDir(modelsDir string, id EngineID) string {
	if modelsDir == "" {
		modelsDir = DefaultModelsDir()
	}
	return filepath.Join(modelsDir, string(id))
}

// TesseractLanguageArtifacts lists downloadable official tessdata_fast language packs.
var TesseractLanguageArtifacts = map[string]ModelArtifact{
	"eng": {
		Name:        "English (eng)",
		URL:         "https://github.com/tesseract-ocr/tessdata_fast/raw/main/eng.traineddata",
		RelPath:     filepath.Join("tessdata", "eng.traineddata"),
		SizeBytes:   4_113_088,
		Description: "Fast English traineddata pack",
	},
	"deu": {
		Name:        "German (deu)",
		URL:         "https://github.com/tesseract-ocr/tessdata_fast/raw/main/deu.traineddata",
		RelPath:     filepath.Join("tessdata", "deu.traineddata"),
		SizeBytes:   1_525_000,
		Description: "Fast German traineddata pack",
	},
	"fra": {
		Name:        "French (fra)",
		URL:         "https://github.com/tesseract-ocr/tessdata_fast/raw/main/fra.traineddata",
		RelPath:     filepath.Join("tessdata", "fra.traineddata"),
		SizeBytes:   1_140_000,
		Description: "Fast French traineddata pack",
	},
	"spa": {
		Name:        "Spanish (spa)",
		URL:         "https://github.com/tesseract-ocr/tessdata_fast/raw/main/spa.traineddata",
		RelPath:     filepath.Join("tessdata", "spa.traineddata"),
		SizeBytes:   2_200_000,
		Description: "Fast Spanish traineddata pack",
	},
	"rus": {
		Name:        "Russian (rus)",
		URL:         "https://github.com/tesseract-ocr/tessdata_fast/raw/main/rus.traineddata",
		RelPath:     filepath.Join("tessdata", "rus.traineddata"),
		SizeBytes:   3_800_000,
		Description: "Fast Russian traineddata pack",
	},
	"chi_sim": {
		Name:        "Chinese Simplified (chi_sim)",
		URL:         "https://github.com/tesseract-ocr/tessdata_fast/raw/main/chi_sim.traineddata",
		RelPath:     filepath.Join("tessdata", "chi_sim.traineddata"),
		SizeBytes:   2_400_000,
		Description: "Fast Simplified Chinese traineddata pack",
	},
	"jpn": {
		Name:        "Japanese (jpn)",
		URL:         "https://github.com/tesseract-ocr/tessdata_fast/raw/main/jpn.traineddata",
		RelPath:     filepath.Join("tessdata", "jpn.traineddata"),
		SizeBytes:   2_400_000,
		Description: "Fast Japanese traineddata pack",
	},
}

// ProgressFunc receives live installation and verification updates.
type ProgressFunc func(InstallProgress)

// Installer manages on-demand, resumable, checksum-verified downloads in an isolated directory.
type Installer struct {
	modelPct, runtimePct float64
	paddleSetup          string // model ID reserved across download, runtime setup and inference
	mu                   sync.RWMutex
	baseDir              string
	client               *http.Client
	inFlight             map[string]bool
	cancels              map[EngineID]context.CancelFunc
	progress             map[EngineID]InstallProgress
	manifest             installManifest
	catalog              []ModelProfileInfo
	onProg               ProgressFunc
}

// NewInstaller constructs a model/artifact installer targeting baseDir and loads persisted manifest state.
func NewInstaller(baseDir string) *Installer {
	if baseDir == "" {
		baseDir = DefaultModelsDir()
	}
	// Keep each range on its own connection on hosts with per-connection limits.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	transport.MaxIdleConnsPerHost = 8
	transport.ResponseHeaderTimeout = 30 * time.Second
	ins := &Installer{
		baseDir:  baseDir,
		client:   &http.Client{Transport: transport}, // controlled via request context
		inFlight: make(map[string]bool),
		cancels:  make(map[EngineID]context.CancelFunc),
		progress: make(map[EngineID]InstallProgress),
	}
	ins.mu.Lock()
	ins.loadManifestLocked()
	ins.mu.Unlock()
	return ins
}

// Cancel aborts an in-flight download for engineID (keeping partial .part files for resume).
func (ins *Installer) Cancel(engineID EngineID) bool {
	ins.mu.Lock()
	cancel, ok := ins.cancels[engineID]
	ins.mu.Unlock()
	if ok && cancel != nil {
		cancel()
		return true
	}
	return false
}

// IsDownloading reports whether an engine currently has an active download.
func (ins *Installer) IsDownloading(engineID EngineID) bool {
	ins.mu.RLock()
	defer ins.mu.RUnlock()
	_, ok := ins.cancels[engineID]
	return ok
}

// DownloadProfile downloads all artifacts for a catalog model profile or language pack
// with live speed/ETA reporting, SHA-256 verification, duplicate prevention, and manifest persistence.
func (ins *Installer) DownloadProfile(ctx context.Context, engineID EngineID, modelID string) (*ModelProfileInfo, error) {
	prof, ok := ins.FindCatalogProfile(engineID, modelID)
	if !ok {
		return nil, fmt.Errorf("unknown model profile %q for %s", modelID, engineID)
	}
	if len(prof.Artifacts) == 0 {
		return nil, fmt.Errorf("model profile %q has no downloadable artifacts", modelID)
	}

	ins.mu.Lock()
	if _, active := ins.cancels[engineID]; active {
		ins.mu.Unlock()
		return nil, fmt.Errorf("a download for %s is already in progress", engineID)
	}
	dlCtx, cancel := context.WithCancel(ctx)
	ins.cancels[engineID] = cancel
	ins.mu.Unlock()

	defer func() {
		cancel()
		ins.mu.Lock()
		delete(ins.cancels, engineID)
		ins.mu.Unlock()
	}()

	return ins.downloadProfile(dlCtx, engineID, prof)
}

func (ins *Installer) downloadProfile(dlCtx context.Context, engineID EngineID, prof ModelProfileInfo) (*ModelProfileInfo, error) {
	var totalExpected int64
	for _, a := range prof.Artifacts {
		totalExpected += a.SizeBytes
	}

	completedBytes, relPaths, err := ins.downloadFiles(dlCtx, engineID, prof, totalExpected)
	if err != nil {
		return nil, err
	}

	// Emit installing phase while persisting metadata / letting caller run health initialization.
	ins.emit(InstallProgress{
		EngineID:   engineID,
		Target:     prof.Name,
		Phase:      "installing",
		State:      InstallInstalling,
		Percent:    99,
		BytesDone:  completedBytes,
		BytesTotal: max(completedBytes, totalExpected),
		Message:    fmt.Sprintf("Saving %s metadata…", prof.Name),
	})

	ins.recordInstalled(engineID, prof.ID, prof.Name, prof.Kind, prof.Profile, prof.Version, completedBytes, relPaths)

	// For PaddleOCR, model download alone does NOT mean the engine is Ready — runtime +
	// extraction + inference health check must succeed before emitting InstallReady.
	finalPhase := "complete"
	finalState := InstallInstalled
	finalMsg := fmt.Sprintf("Installed %s", prof.Name)
	if engineID == EnginePaddleOCR {
		finalPhase = "downloaded"
		finalState = InstallDownloaded
		finalMsg = fmt.Sprintf("Downloaded %s — verifying runtime and model…", prof.Name)
	}
	ins.emit(InstallProgress{
		EngineID:   engineID,
		Target:     prof.Name,
		Phase:      finalPhase,
		State:      finalState,
		Percent:    100,
		BytesDone:  completedBytes,
		BytesTotal: max(completedBytes, totalExpected),
		Message:    finalMsg,
	})

	prof.Installed = true
	prof.InstalledVer = prof.Version
	prof.ActualSizeBytes = completedBytes
	prof.UpdateAvailable = false
	return &prof, nil
}

// BaseDir returns the managed root directory.
func (ins *Installer) BaseDir() string { return ins.baseDir }

// SetProgressHandler attaches a callback for live UI progress reporting.
func (ins *Installer) SetProgressHandler(fn ProgressFunc) {
	ins.mu.Lock()
	defer ins.mu.Unlock()
	ins.onProg = fn
}

// Progress returns the latest recorded install state for id.
func (ins *Installer) Progress(id EngineID) (InstallProgress, bool) {
	ins.mu.RLock()
	defer ins.mu.RUnlock()
	p, ok := ins.progress[id]
	return p, ok
}

func (ins *Installer) emit(p InstallProgress) {
	ins.mu.Lock()
	if p.EngineID == EnginePaddleOCR && ins.paddleSetup != "" {
		// Combine the two concurrent tasks without letting either finish the job early.
		if p.Phase == "error" || p.Phase == "cancelled" {
			ins.mu.Unlock()
			return
		}
		if p.Phase == "complete" && p.Target != ins.paddleSetup {
			p.State = InstallInstallingRuntime
			p.Phase = "installing_runtime"
		}
		p.Target = ins.paddleSetup
		switch p.State {
		case InstallDownloading, InstallVerifying, InstallInstalling, InstallDownloaded:
			ins.modelPct = max(ins.modelPct, p.Percent)
			if p.State == InstallDownloaded {
				p.State = InstallInstalling
			}
			if ins.runtimePct < 100 && ins.modelPct == 100 {
				p.Message = "Model saved. Finishing OCR package setup..."
			}
		case InstallInstallingRuntime:
			ins.runtimePct = max(ins.runtimePct, p.Percent)
			if ins.modelPct < 100 && ins.runtimePct == 100 {
				p.Message = "OCR packages ready. Finishing model download..."
			}
		}
		if p.State == InstallInitializingModel {
			p.Percent = 95
		} else if p.State != InstallReady {
			p.Percent = ins.modelPct*0.45 + ins.runtimePct*0.49
			p.CanCancel = true
		}
	}
	ins.progress[p.EngineID] = p
	fn := ins.onProg
	ins.mu.Unlock()
	if fn != nil {
		fn(p)
	}
}

// DownloadArtifact downloads artifact into <baseDir>/<engineID>/<relPath> with
// duplicate-download prevention, .part resume/retry, SHA-256 verification, speed/ETA, and cancellation.
func (ins *Installer) DownloadArtifact(ctx context.Context, engineID EngineID, art ModelArtifact) (string, error) {
	ins.mu.Lock()
	if _, active := ins.cancels[engineID]; active {
		ins.mu.Unlock()
		return "", fmt.Errorf("download for %s (%s) is already in progress", engineID, art.Name)
	}
	dlCtx, cancel := context.WithCancel(ctx)
	ins.cancels[engineID] = cancel
	ins.mu.Unlock()

	defer func() {
		cancel()
		ins.mu.Lock()
		delete(ins.cancels, engineID)
		ins.mu.Unlock()
	}()

	return ins.downloadArtifactWithTotals(dlCtx, engineID, art.Name, art, 0, art.SizeBytes, false, ins.emit)
}

func (ins *Installer) downloadArtifactWithTotals(ctx context.Context, engineID EngineID, target string, art ModelArtifact, baseDone, grandTotal int64, isRuntime bool, emit ProgressFunc) (string, error) {
	dest := filepath.Join(EngineDir(ins.baseDir, engineID), art.RelPath)
	key := string(engineID) + ":" + art.RelPath

	ins.mu.Lock()
	if ins.inFlight[key] {
		ins.mu.Unlock()
		return "", fmt.Errorf("download for %s (%s) is already in progress", engineID, art.Name)
	}
	ins.inFlight[key] = true
	ins.mu.Unlock()

	defer func() {
		ins.mu.Lock()
		delete(ins.inFlight, key)
		ins.mu.Unlock()
	}()

	dlState := InstallDownloading
	dlPhase := "downloading"
	if isRuntime {
		dlState = InstallInstallingRuntime
		dlPhase = "installing_runtime"
	}

	// Avoid duplicate downloads if already present and valid.
	if info, err := os.Stat(dest); err == nil && info.Size() > 0 {
		if art.SHA256 == "" || VerifySHA256(dest, art.SHA256) == nil {
			if !isRuntime {
				emit(InstallProgress{
					EngineID:   engineID,
					Target:     target,
					Phase:      "downloaded",
					State:      InstallDownloaded,
					Percent:    100,
					BytesDone:  baseDone + info.Size(),
					BytesTotal: max(grandTotal, baseDone+info.Size()),
					Message:    fmt.Sprintf("%s is already downloaded", art.Name),
				})
			}
			return dest, nil
		}
		// Existing file failed checksum -> remove before re-downloading.
		_ = os.Remove(dest)
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", fmt.Errorf("create model dir: %w", err)
	}

	partPath := dest + ".part"
	var offset int64
	if st, err := os.Stat(partPath); err == nil && st.Size() > 0 {
		offset = st.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, art.URL, nil)
	if err != nil {
		return "", fmt.Errorf("build download request: %w", err)
	}

	displayTotal := grandTotal
	if displayTotal < art.SizeBytes {
		displayTotal = art.SizeBytes
	}

	emit(InstallProgress{
		EngineID:   engineID,
		Target:     target,
		Phase:      dlPhase,
		State:      dlState,
		Percent:    0,
		BytesDone:  baseDone + offset,
		BytesTotal: displayTotal,
		CanCancel:  true,
		Message:    fmt.Sprintf("Downloading %s…", art.Name),
	})

	done := offset
	segmented := false
	if engineID == EnginePaddleOCR && art.SizeBytes >= 8<<20 {
		segmented, done, err = ins.parallelRanges(ctx, art, partPath, offset, func(n, total, speed int64) {
			emit(InstallProgress{EngineID: engineID, Target: target, Phase: dlPhase, State: dlState, BytesDone: n, BytesTotal: total, SpeedBytesPerSec: speed, Percent: float64(n) * 98 / float64(total), CanCancel: true, Message: "Downloading " + art.Name})
		})
	}
	if !segmented && err == nil {
		var validator string
		err = retryTransfer(ctx, func() int64 { return done }, func() error {
			offset = done
			req.Header.Set("Accept-Encoding", "identity")
			if offset > 0 {
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
				if validator != "" {
					req.Header.Set("If-Range", validator)
				}
			}
			resp, err := ins.client.Do(req)
			if err != nil {
				return fmt.Errorf("download %s: %w", art.Name, err)
			}
			defer resp.Body.Close()
			if temporaryStatus(resp.StatusCode) {
				return temporaryHTTPError(resp.StatusCode)
			}
			expected := resp.ContentLength
			var f *os.File
			switch resp.StatusCode {
			case http.StatusPartialContent:
				var first, last, total int64
				if _, parseErr := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &first, &last, &total); parseErr != nil || first != offset || last != total-1 || last < first || resp.ContentLength >= 0 && resp.ContentLength != total-first {
					return fmt.Errorf("invalid resume range for %s", art.Name)
				}
				if validator != "" && resp.Header.Get("ETag") != "" && validator != resp.Header.Get("ETag") {
					return fmt.Errorf("file changed while resuming %s", art.Name)
				}
				expected = total - offset
				f, err = os.OpenFile(partPath, os.O_WRONLY|os.O_APPEND, 0o644)
			case http.StatusOK:
				offset = 0
				f, err = os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			default:
				return fmt.Errorf("server returned HTTP %d for %s", resp.StatusCode, art.Name)
			}
			if tag := resp.Header.Get("ETag"); strings.HasPrefix(tag, `"`) {
				validator = tag
			}
			if err != nil {
				return fmt.Errorf("open temp download file: %w", err)
			}

			fileTotal := art.SizeBytes
			if resp.ContentLength > 0 {
				fileTotal = offset + resp.ContentLength
			}
			if baseDone+fileTotal > displayTotal {
				displayTotal = baseDone + fileTotal
			}

			buf := make([]byte, 256*1024)
			done = offset
			startTime := time.Now()
			startBytes := offset
			lastEmit := time.Now()
			for {
				if err := ctx.Err(); err != nil {
					_ = f.Close()
					return err
				}
				n, readErr := resp.Body.Read(buf)
				if n > 0 {
					if _, wErr := f.Write(buf[:n]); wErr != nil {
						_ = f.Close()
						return fmt.Errorf("write download file: %w", wErr)
					}
					done += int64(n)
					if time.Since(lastEmit) > 150*time.Millisecond {
						aggDone := baseDone + done
						pct := 0.0
						if displayTotal > 0 {
							pct = float64(aggDone) / float64(displayTotal) * 100.0
							if pct > 98.0 {
								pct = 98.0
							}
						}
						var speed, eta int64
						if elapsed := time.Since(startTime).Seconds(); elapsed > 0.1 {
							speed = int64(float64(done-startBytes) / elapsed)
							if speed > 0 && displayTotal > aggDone {
								eta = (displayTotal - aggDone) / speed
							}
						}
						emit(InstallProgress{
							EngineID:         engineID,
							Target:           target,
							Phase:            dlPhase,
							State:            dlState,
							Percent:          pct,
							BytesDone:        aggDone,
							BytesTotal:       displayTotal,
							SpeedBytesPerSec: speed,
							ETASeconds:       eta,
							CanCancel:        true,
							Message:          fmt.Sprintf("Downloading %s (%.0f%%)…", art.Name, pct),
						})
						lastEmit = time.Now()
					}
				}
				if readErr == io.EOF {
					if expected >= 0 && done-offset != expected {
						_ = f.Close()
						return io.ErrUnexpectedEOF
					}
					break
				}
				if readErr != nil {
					_ = f.Close()
					return fmt.Errorf("read %s: %w", art.Name, readErr)
				}
			}
			return f.Close()
		}, func() {
			emit(InstallProgress{EngineID: engineID, Target: target, Phase: dlPhase, State: dlState, BytesDone: baseDone + done, BytesTotal: displayTotal, CanCancel: true, Message: "Reconnecting to resume " + art.Name})
		})
	}
	if err != nil {
		p := InstallProgress{EngineID: engineID, Target: target, Phase: "error", State: InstallError, BytesDone: baseDone + done, BytesTotal: displayTotal, Error: err.Error(), Message: "Download interrupted"}
		if ctx.Err() != nil {
			p.Phase = "cancelled"
			p.State = InstallNotInstalled
			p.Message = "Cancelled. Progress saved."
			p.Error = ""
		}
		emit(p)
		return "", err
	}
	if art.SHA256 != "" {
		emit(InstallProgress{
			EngineID:   engineID,
			Target:     target,
			Phase:      "verifying",
			State:      InstallVerifying,
			Percent:    98,
			BytesDone:  baseDone + done,
			BytesTotal: displayTotal,
			Message:    fmt.Sprintf("Verifying checksum for %s…", art.Name),
		})
		if err := VerifySHA256(partPath, art.SHA256); err != nil {
			_ = os.Remove(partPath)
			emit(InstallProgress{
				EngineID: engineID,
				Target:   target,
				Phase:    "error",
				State:    InstallCorrupted,
				Message:  "Checksum verification failed (file removed)",
				Error:    err.Error(),
			})
			return "", err
		}
	}

	if err := os.Rename(partPath, dest); err != nil {
		return "", fmt.Errorf("finalize downloaded file: %w", err)
	}
	clearRanges(partPath)
	return dest, nil
}

// Uninstall removes an optional engine's managed directory cleanly.
func (ins *Installer) Uninstall(id EngineID) error {
	if id == EngineWindowsOCR {
		return errors.New("cannot uninstall the built-in Windows OCR engine")
	}
	dir := EngineDir(ins.baseDir, id)
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove %s: %w", dir, err)
	}
	ins.removeManifestEngine(id)
	ins.emit(InstallProgress{
		EngineID: id,
		Phase:    "uninstalled",
		State:    InstallNotInstalled,
		Percent:  0,
		Message:  fmt.Sprintf("Removed %s files", id),
	})
	return nil
}

// VerifySHA256 validates that path matches expectedHex (case-insensitive).
func VerifySHA256(path, expectedHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, strings.TrimSpace(expectedHex)) {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", filepath.Base(path), actual, expectedHex)
	}
	return nil
}

// ensureResultBBox populates res.BBox from the union of all line/word bounding boxes.
func ensureResultBBox(res *models.OCRResult) {
	if res == nil || !res.BBox.IsEmpty() {
		return
	}
	var boxes []models.BoundingBox
	for _, l := range res.Lines {
		if !l.BBox.IsEmpty() {
			boxes = append(boxes, l.BBox)
		} else {
			for _, w := range l.Words {
				if !w.BBox.IsEmpty() {
					boxes = append(boxes, w.BBox)
				}
			}
		}
	}
	if len(boxes) > 0 {
		res.BBox = models.UnionBoxes(boxes)
	}
}

// Fetch detection and recognition weights together, with independent partial files.
func (ins *Installer) downloadFiles(ctx context.Context, id EngineID, prof ModelProfileInfo, total int64) (int64, []string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	paths := make([]string, len(prof.Artifacts))
	progress := make([]InstallProgress, len(paths))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	var completed int64
	slots := make(chan struct{}, 2)
	for i, art := range prof.Artifacts {
		paths[i] = art.RelPath
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			report := func(p InstallProgress) {
				mu.Lock()
				defer mu.Unlock()
				progress[i] = p
				if len(paths) > 1 && (p.State == InstallDownloading || p.State == InstallDownloaded || p.State == InstallVerifying) {
					p.State = InstallDownloading
					p.Phase = "downloading"
					if !strings.HasPrefix(p.Message, "Reconnecting") {
						p.Message = "Downloading " + prof.Name
					}
					p.BytesDone, p.SpeedBytesPerSec, p.ETASeconds = 0, 0, 0
					p.BytesTotal = total
					for j, item := range progress {
						p.BytesDone += item.BytesDone
						p.SpeedBytesPerSec += item.SpeedBytesPerSec
						p.BytesTotal += max(0, max(item.BytesTotal, item.BytesDone)-prof.Artifacts[j].SizeBytes)
					}
					if p.BytesTotal > 0 {
						p.Percent = min(98, 100*float64(p.BytesDone)/float64(p.BytesTotal))
					}
					if p.SpeedBytesPerSec > 0 {
						p.ETASeconds = (p.BytesTotal - p.BytesDone) / p.SpeedBytesPerSec
					}
					p.CanCancel = true
				}
				ins.emit(p)
			}
			path, err := ins.downloadArtifactWithTotals(ctx, id, prof.Name, art, 0, art.SizeBytes, false, report)
			var size int64
			if err == nil {
				var st os.FileInfo
				st, err = os.Stat(path)
				if err == nil {
					size = st.Size()
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				return
			}
			completed += size
			progress[i] = InstallProgress{BytesDone: size, BytesTotal: size}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return 0, nil, firstErr
	}
	return completed, paths, ctx.Err()
}
