package ocr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// manifestFileName persists installed OCR engines, model versions, and sizes across restarts.
const manifestFileName = "manifest.json"

type installedEntry struct {
	EngineID    EngineID      `json:"engine_id"`
	ModelID     string        `json:"model_id"`
	Name        string        `json:"name"`
	Kind        string        `json:"kind"` // "runtime", "model", "language_pack"
	Profile     EngineProfile `json:"profile,omitempty"`
	Version     string        `json:"version"`
	SizeBytes   int64         `json:"size_bytes"`
	RelPaths    []string      `json:"rel_paths"`
	InstalledAt string        `json:"installed_at"`
}

type installManifest struct {
	SchemaVersion int                       `json:"schema_version"`
	Entries       map[string]installedEntry `json:"entries"` // key: "<engineID>:<modelID>"
}

func manifestKey(engineID EngineID, modelID string) string {
	return string(engineID) + ":" + modelID
}

func (ins *Installer) manifestPath() string {
	return filepath.Join(ins.baseDir, manifestFileName)
}

func (ins *Installer) loadManifestLocked() {
	data, err := os.ReadFile(ins.manifestPath())
	if err != nil {
		ins.manifest = installManifest{SchemaVersion: 1, Entries: make(map[string]installedEntry)}
		return
	}
	var m installManifest
	if err := json.Unmarshal(data, &m); err != nil || m.Entries == nil {
		ins.manifest = installManifest{SchemaVersion: 1, Entries: make(map[string]installedEntry)}
		return
	}
	ins.manifest = m
}

func (ins *Installer) saveManifestLocked() error {
	if err := os.MkdirAll(ins.baseDir, 0o755); err != nil {
		return err
	}
	if ins.manifest.SchemaVersion == 0 {
		ins.manifest.SchemaVersion = 1
	}
	data, err := json.MarshalIndent(ins.manifest, "", "  ")
	if err != nil {
		return err
	}
	tmp := ins.manifestPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, ins.manifestPath()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (ins *Installer) recordInstalled(engineID EngineID, modelID, name, kind string, profile EngineProfile, version string, sizeBytes int64, relPaths []string) {
	ins.mu.Lock()
	defer ins.mu.Unlock()
	if ins.manifest.Entries == nil {
		ins.manifest.Entries = make(map[string]installedEntry)
	}
	ins.manifest.Entries[manifestKey(engineID, modelID)] = installedEntry{
		EngineID:    engineID,
		ModelID:     modelID,
		Name:        name,
		Kind:        kind,
		Profile:     profile,
		Version:     version,
		SizeBytes:   sizeBytes,
		RelPaths:    relPaths,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
	}
	_ = ins.saveManifestLocked()
}

func (ins *Installer) removeManifestEngine(engineID EngineID) {
	ins.mu.Lock()
	defer ins.mu.Unlock()
	for k, e := range ins.manifest.Entries {
		if e.EngineID == engineID {
			delete(ins.manifest.Entries, k)
		}
	}
	_ = ins.saveManifestLocked()
}

func (ins *Installer) removeManifestModel(engineID EngineID, modelID string) {
	ins.mu.Lock()
	defer ins.mu.Unlock()
	delete(ins.manifest.Entries, manifestKey(engineID, modelID))
	_ = ins.saveManifestLocked()
}

// GetInstalledEntry returns the persisted manifest entry for engineID/modelID if present.
func (ins *Installer) GetInstalledEntry(engineID EngineID, modelID string) (installedEntry, bool) {
	ins.mu.RLock()
	defer ins.mu.RUnlock()
	e, ok := ins.manifest.Entries[manifestKey(engineID, modelID)]
	return e, ok
}

// DefaultModelCatalog returns the selectable/downloadable model profiles and language packs.
// Note: Model files are strictly separated from runtime binaries, and nothing downloads automatically.
func DefaultModelCatalog() []ModelProfileInfo {
	var list []ModelProfileInfo

	// Tesseract tessdata_fast language packs (official upstream GitHub releases).
	codes := make([]string, 0, len(TesseractLanguageArtifacts))
	for c := range TesseractLanguageArtifacts {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, code := range codes {
		art := TesseractLanguageArtifacts[code]
		list = append(list, ModelProfileInfo{
			ID:              "lang-" + code,
			EngineID:        EngineTesseract,
			Kind:            "language_pack",
			Name:            art.Name,
			Profile:         ProfileBalanced,
			Description:     art.Description,
			Version:         "4.1.0-fast",
			SizeBytes:       art.SizeBytes,
			RuntimeRequired: true,
			Artifacts:       []ModelArtifact{art},
		})
	}

	// PaddleOCR PP-OCRv5 model profiles (clearly separated from the sidecar runtime binary).
	list = append(list,
		ModelProfileInfo{
			ID:              "ppocr-v5-mobile",
			EngineID:        EnginePaddleOCR,
			Kind:            "model",
			Name:            "PP-OCRv5 Mobile (Lightweight / Balanced)",
			Profile:         ProfileLightweight,
			Description:     "Fast, compact detection + recognition models ideal for interactive desktop captures on CPU.",
			Version:         "PP-OCRv5-mobile-1.0",
			SizeBytes:       34_000_000,
			RuntimeRequired: true,
			Artifacts: []ModelArtifact{
				{
					Name:        "PP-OCRv5 Mobile Det",
					URL:         "https://paddle-model-ecology.bj.bcebos.com/paddlex/official_inference_model/paddle3.0.0/PP-OCRv5_mobile_det_infer.tar",
					RelPath:     filepath.Join("models", "lightweight", "PP-OCRv5_mobile_det_infer.tar"),
					SizeBytes:   4_700_000,
					Description: "PP-OCRv5 Mobile text detection inference archive",
				},
				{
					Name:        "PP-OCRv5 Mobile Rec (EN)",
					URL:         "https://paddle-model-ecology.bj.bcebos.com/paddlex/official_inference_model/paddle3.0.0/en_PP-OCRv5_mobile_rec_infer.tar",
					RelPath:     filepath.Join("models", "lightweight", "en_PP-OCRv5_mobile_rec_infer.tar"),
					SizeBytes:   16_500_000,
					Description: "PP-OCRv5 Mobile English text recognition archive",
				},
			},
		},
		ModelProfileInfo{
			ID:              "ppocr-v5-server",
			EngineID:        EnginePaddleOCR,
			Kind:            "model",
			Name:            "PP-OCRv5 Server (Accuracy)",
			Profile:         ProfileAccuracy,
			Description:     "Larger high-accuracy detection + recognition models for dense tables, small UI text, and complex layouts.",
			Version:         "PP-OCRv5-server-1.0",
			SizeBytes:       175_000_000,
			RuntimeRequired: true,
			Artifacts: []ModelArtifact{
				{
					Name:        "PP-OCRv5 Server Det",
					URL:         "https://paddle-model-ecology.bj.bcebos.com/paddlex/official_inference_model/paddle3.0.0/PP-OCRv5_server_det_infer.tar",
					RelPath:     filepath.Join("models", "accuracy", "PP-OCRv5_server_det_infer.tar"),
					SizeBytes:   88_000_000,
					Description: "PP-OCRv5 Server text detection inference archive",
				},
				{
					Name:        "PP-OCRv5 Server Rec",
					URL:         "https://paddle-model-ecology.bj.bcebos.com/paddlex/official_inference_model/paddle3.0.0/PP-OCRv5_server_rec_infer.tar",
					RelPath:     filepath.Join("models", "accuracy", "PP-OCRv5_server_rec_infer.tar"),
					SizeBytes:   87_000_000,
					Description: "PP-OCRv5 Server text recognition inference archive",
				},
			},
		},
	)

	return list
}

// FindCatalogProfile looks up a model profile by engine ID and model ID (or profile alias).
func (ins *Installer) FindCatalogProfile(engineID EngineID, modelID string) (ModelProfileInfo, bool) {
	ins.mu.RLock()
	catalog := ins.catalog
	ins.mu.RUnlock()
	if len(catalog) == 0 {
		catalog = DefaultModelCatalog()
	}
	for _, p := range catalog {
		if p.EngineID == engineID && (p.ID == modelID || string(p.Profile) == modelID) {
			return p, true
		}
	}
	return ModelProfileInfo{}, false
}

// SetCatalog overrides the model catalog (useful for testing or custom mirrors).
func (ins *Installer) SetCatalog(catalog []ModelProfileInfo) {
	ins.mu.Lock()
	defer ins.mu.Unlock()
	ins.catalog = append([]ModelProfileInfo(nil), catalog...)
}

// ProfilesForEngine returns catalog profiles enriched with real persisted install/update state.
func (ins *Installer) ProfilesForEngine(engineID EngineID) []ModelProfileInfo {
	ins.mu.RLock()
	catalog := ins.catalog
	if len(catalog) == 0 {
		catalog = DefaultModelCatalog()
	}
	manifest := ins.manifest.Entries
	ins.mu.RUnlock()

	var out []ModelProfileInfo
	for _, p := range catalog {
		if p.EngineID != engineID {
			continue
		}
		cp := p
		if entry, ok := manifest[manifestKey(engineID, p.ID)]; ok {
			// Verify files actually exist on disk before trusting manifest.
			allExist := len(entry.RelPaths) > 0
			var actualBytes int64
			for _, rel := range entry.RelPaths {
				full := filepath.Join(EngineDir(ins.baseDir, engineID), rel)
				st, err := os.Stat(full)
				if err != nil || st.Size() == 0 {
					allExist = false
					break
				}
				actualBytes += st.Size()
			}
			if allExist {
				cp.Installed = true
				cp.InstalledVer = entry.Version
				cp.ActualSizeBytes = actualBytes
				if entry.Version != "" && p.Version != "" && entry.Version != p.Version {
					cp.UpdateAvailable = true
				}
			}
		} else if len(p.Artifacts) > 0 {
			// Fallback: detect pre-existing files dropped directly into the managed dir.
			allExist := true
			var actualBytes int64
			for _, a := range p.Artifacts {
				full := filepath.Join(EngineDir(ins.baseDir, engineID), a.RelPath)
				st, err := os.Stat(full)
				if err != nil || st.Size() == 0 {
					allExist = false
					break
				}
				actualBytes += st.Size()
			}
			if allExist {
				cp.Installed = true
				cp.InstalledVer = p.Version
				cp.ActualSizeBytes = actualBytes
			}
		}
		out = append(out, cp)
	}
	return out
}

// StorageSummary computes real disk consumption and lists all installed models/packs.
func (ins *Installer) StorageSummary() ModelStorageSummary {
	summary := ModelStorageSummary{
		ModelsDir: ins.baseDir,
		Items:     []InstalledModelInfo{},
	}

	// Calculate total real disk usage under baseDir.
	_ = filepath.WalkDir(ins.baseDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			summary.TotalBytes += info.Size()
		}
		return nil
	})

	// List all installed models/language packs tracked in manifest or detected on disk.
	engines := []EngineID{EnginePaddleOCR, EngineTesseract, EngineEasyOCR, EngineDocTR}
	for _, id := range engines {
		for _, p := range ins.ProfilesForEngine(id) {
			if !p.Installed {
				continue
			}
			rel := ""
			if len(p.Artifacts) > 0 {
				rel = p.Artifacts[0].RelPath
			}
			entry, _ := ins.GetInstalledEntry(id, p.ID)
			summary.Items = append(summary.Items, InstalledModelInfo{
				EngineID:        id,
				ModelID:         p.ID,
				Name:            p.Name,
				Kind:            p.Kind,
				Profile:         p.Profile,
				Version:         p.InstalledVer,
				LatestVersion:   p.Version,
				UpdateAvailable: p.UpdateAvailable,
				SizeBytes:       p.ActualSizeBytes,
				RelPath:         rel,
				InstalledAt:     entry.InstalledAt,
			})
		}
	}

	sort.Slice(summary.Items, func(i, j int) bool {
		if summary.Items[i].EngineID != summary.Items[j].EngineID {
			return summary.Items[i].EngineID < summary.Items[j].EngineID
		}
		return summary.Items[i].Name < summary.Items[j].Name
	})
	return summary
}

// RemoveModel deletes a single installed model profile or language pack without removing the engine.
func (ins *Installer) RemoveModel(engineID EngineID, modelID string) error {
	if engineID == EngineWindowsOCR {
		return errors.New("cannot remove the built-in Windows OCR engine")
	}
	dir := EngineDir(ins.baseDir, engineID)

	// Extracted weights live beside the archives and also determine readiness.
	if engineID == EnginePaddleOCR && (modelID == "ppocr-v5-mobile" || modelID == "ppocr-v5-server") {
		sub, _ := paddleModelSubdir(modelID)
		root := filepath.Join(dir, "models", sub)
		for _, part := range []string{"det", "rec", "corrupted.flag"} {
			if err := os.RemoveAll(filepath.Join(root, part)); err != nil {
				return err
			}
		}
	}

	if entry, ok := ins.GetInstalledEntry(engineID, modelID); ok {
		for _, rel := range entry.RelPaths {
			full := filepath.Join(dir, rel)
			_ = os.Remove(full)
			_ = os.Remove(full + ".part")
			clearRanges(full + ".part")
		}
		ins.removeManifestModel(engineID, modelID)
		ins.emit(InstallProgress{
			EngineID: engineID,
			Target:   modelID,
			Phase:    "uninstalled",
			State:    InstallNotInstalled,
			Percent:  0,
			Message:  "Removed " + entry.Name,
		})
		return nil
	}

	if p, ok := ins.FindCatalogProfile(engineID, modelID); ok {
		for _, a := range p.Artifacts {
			full := filepath.Join(dir, a.RelPath)
			_ = os.Remove(full)
			_ = os.Remove(full + ".part")
			clearRanges(full + ".part")
		}
		ins.removeManifestModel(engineID, p.ID)
		return nil
	}

	return errors.New("model not found")
}

// DirSizeBytes returns the total size of regular files under dir.
func DirSizeBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
