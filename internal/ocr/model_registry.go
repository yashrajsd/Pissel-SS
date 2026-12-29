package ocr

import (
	"path/filepath"
	"strings"
)

// ModelLifecycleState defines the exact backend-driven lifecycle state for each model card.
type ModelLifecycleState string

const (
	ModelStateNotDownloaded ModelLifecycleState = "not_downloaded"
	ModelStateDownloading   ModelLifecycleState = "downloading"
	ModelStateDownloaded    ModelLifecycleState = "downloaded"
	ModelStateInstalling    ModelLifecycleState = "installing"
	ModelStateReady         ModelLifecycleState = "ready"
	ModelStateActive        ModelLifecycleState = "active"
	ModelStateFailed        ModelLifecycleState = "failed"
)

// ModelRecord is the single backend source of truth for every OCR model card in the UI.
type ModelRecord struct {
	ModelID          string              `json:"model_id"`
	Name             string              `json:"name"`
	EngineID         EngineID            `json:"engine_id"`
	ModelType        string              `json:"model_type"` // "model", "language_pack"
	Profile          EngineProfile       `json:"profile,omitempty"`
	Version          string              `json:"version"`
	InstalledVersion string              `json:"installed_version,omitempty"`
	UpdateAvailable  bool                `json:"update_available,omitempty"`
	Description      string              `json:"description"`
	DownloadURLs     []string            `json:"download_urls,omitempty"`
	Checksums        []string            `json:"checksums,omitempty"`
	InstallDir       string              `json:"install_dir"`
	DetModelDir      string              `json:"det_model_dir,omitempty"`
	RecModelDir      string              `json:"rec_model_dir,omitempty"`
	RequiredRuntime  string              `json:"required_runtime_version,omitempty"`
	SupportedLangs   []string            `json:"supported_languages,omitempty"`
	HardwareCompat   string              `json:"hardware_compatibility"`
	SizeBytes        int64               `json:"size_bytes"`
	ActualSizeBytes  int64               `json:"actual_size_bytes,omitempty"`
	DetDownloaded    bool                `json:"det_downloaded"`
	RecDownloaded    bool                `json:"rec_downloaded"`
	ConfigValid      bool                `json:"config_valid"`
	RuntimeReady     bool                `json:"runtime_ready"`
	Status           ModelLifecycleState `json:"status"`
	Active           bool                `json:"active"`
	LastError        string              `json:"last_error,omitempty"`
	StatusMessage    string              `json:"status_message,omitempty"`
}

// ListModels constructs the authoritative ModelRegistry snapshot for all downloadable models,
// reflecting exact on-disk asset checks, runtime verification, active model, and live progress.
func (m *Manager) ListModels() []ModelRecord {
	m.mu.Lock()
	activeID := m.activeID
	activeCfg := m.activeCfg
	m.mu.Unlock()

	baseDir := m.installer.BaseDir()
	rtStatus := inspectPaddleRuntimeFast(baseDir)
	activeModelID := ""
	if activeID == EnginePaddleOCR {
		activeModelID = ResolvePaddleModelID(activeCfg)
	}

	var records []ModelRecord
	for _, id := range []EngineID{EnginePaddleOCR, EngineTesseract} {
		profiles := m.installer.ProfilesForEngine(id)
		prog, hasProg := m.installer.Progress(id)
		latestDiag, hasDiag := m.diag.LatestForEngine(id)

		for _, p := range profiles {
			rec := ModelRecord{
				ModelID:          p.ID,
				Name:             p.Name,
				EngineID:         id,
				ModelType:        p.Kind,
				Profile:          p.Profile,
				Version:          p.Version,
				InstalledVersion: p.InstalledVer,
				UpdateAvailable:  p.UpdateAvailable,
				Description:      p.Description,
				SizeBytes:        p.SizeBytes,
				ActualSizeBytes:  p.ActualSizeBytes,
				InstallDir:       EngineDir(baseDir, id),
				HardwareCompat:   "CPU",
				Status:           ModelStateNotDownloaded,
			}
			for _, a := range p.Artifacts {
				if a.URL != "" {
					rec.DownloadURLs = append(rec.DownloadURLs, a.URL)
				}
				if a.SHA256 != "" {
					rec.Checksums = append(rec.Checksums, a.SHA256)
				}
			}

			if id == EnginePaddleOCR {
				rec.RequiredRuntime = "Python 3.10–3.12 (64-bit) · PaddlePaddle 3.0.0 · PaddleOCR 3.1.1 · PaddleX 3.1.0"
				rec.SupportedLangs = []string{"en", "ch", "fr", "german", "japan", "korean", "ru"}
				rec.HardwareCompat = "CPU (Optional GPU)"
				sub, _ := paddleModelSubdir(p.ID)
				rec.InstallDir = filepath.Join(EngineDir(baseDir, id), "models", sub)
				rec.RuntimeReady = rtStatus.Valid

				detTar, recTar, _ := hasDownloadedPaddleModelArchives(baseDir, p.ID)
				dirs := inspectPaddleModelDirs(baseDir, p.ID)
				rec.DetModelDir = dirs.DetDir
				rec.RecModelDir = dirs.RecDir
				rec.DetDownloaded = dirs.DetExists || detTar != ""
				rec.RecDownloaded = dirs.RecExists || recTar != ""
				rec.ConfigValid = dirs.ConfigValid
				if rec.ActualSizeBytes == 0 && (rec.DetDownloaded || rec.RecDownloaded) {
					rec.ActualSizeBytes = DirSizeBytes(rec.InstallDir)
				}

				switch {
				case fileExists(filepath.Join(rec.InstallDir, "corrupted.flag")):
					rec.Status = ModelStateFailed
					rec.LastError = "Corrupted model files detected — click Retry to re-download"
					rec.StatusMessage = rec.LastError
				case activeID == EnginePaddleOCR && activeModelID == p.ID && rtStatus.Valid && dirs.Valid:
					rec.Status = ModelStateActive
					rec.Active = true
					rec.StatusMessage = "Active and initialized"
				case rtStatus.Valid && dirs.Valid:
					rec.Status = ModelStateReady
					rec.StatusMessage = "Ready — click Apply to activate"
				case rec.DetDownloaded && rec.RecDownloaded && !rtStatus.Valid:
					rec.Status = ModelStateDownloaded
					rec.LastError = rtStatus.ErrorMessage
					rec.StatusMessage = "Model downloaded — " + rtStatus.ErrorMessage
				case rec.DetDownloaded && rec.RecDownloaded:
					rec.Status = ModelStateDownloaded
					rec.StatusMessage = "Model archives downloaded — click Install / Activate to extract & verify"
				case rec.DetDownloaded || rec.RecDownloaded:
					rec.Status = ModelStateFailed
					if !rec.DetDownloaded {
						rec.LastError = "Detection model missing"
					} else {
						rec.LastError = "Recognition model missing"
					}
					rec.StatusMessage = rec.LastError
				default:
					rec.Status = ModelStateNotDownloaded
					rec.StatusMessage = "Not downloaded"
				}
			} else {
				// Tesseract language pack
				rec.RequiredRuntime = "Tesseract OCR 5.x"
				rec.SupportedLangs = []string{strings.TrimPrefix(p.ID, "lang-")}
				rec.RuntimeReady = findTesseractBinary(baseDir) != ""
				if p.Installed {
					rec.DetDownloaded = true
					rec.RecDownloaded = true
					rec.ConfigValid = true
					if rec.RuntimeReady {
						if activeID == EngineTesseract && strings.EqualFold(activeCfg.Language, strings.TrimPrefix(p.ID, "lang-")) {
							rec.Status = ModelStateActive
							rec.Active = true
							rec.StatusMessage = "Active language pack"
						} else {
							rec.Status = ModelStateReady
							rec.StatusMessage = "Ready — click Apply to activate"
						}
					} else {
						rec.Status = ModelStateDownloaded
						rec.StatusMessage = "Language pack downloaded — Tesseract binary required"
					}
				}
			}

			// Overlay live in-flight progress targeting this model.
			if hasProg && (prog.Target == "" || strings.Contains(strings.ToLower(prog.Target), strings.ToLower(p.ID)) || prog.Target == p.Name || prog.Target == "PaddleOCR Runtime") {
				switch prog.State {
				case InstallDownloading:
					if prog.Target == p.Name || prog.Target == p.ID {
						rec.Status = ModelStateDownloading
						rec.StatusMessage = prog.Message
					}
				case InstallInstalling, InstallVerifying, InstallInstallingRuntime, InstallInitializingModel:
					if prog.Target == p.Name || prog.Target == p.ID || (id == EnginePaddleOCR && rec.DetDownloaded && rec.RecDownloaded) {
						rec.Status = ModelStateInstalling
						rec.StatusMessage = prog.Message
					}
				case InstallFailed, InstallError, InstallCorrupted:
					if prog.Target == p.Name || prog.Target == p.ID {
						rec.Status = ModelStateFailed
						rec.LastError = prog.Error
						rec.StatusMessage = prog.Message
					}
				}
			}
			// Attach latest diagnostic error if this model specifically failed last.
			if hasDiag && !latestDiag.Success && latestDiag.ModelID == p.ID && rec.Status != ModelStateActive && rec.Status != ModelStateReady {
				if rec.LastError == "" {
					rec.LastError = latestDiag.Reason
				}
			}

			records = append(records, rec)
		}
	}

	return records
}
