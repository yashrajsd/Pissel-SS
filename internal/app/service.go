package app

import (
	"context"
	"fmt"
	"github.com/yashrajsd/pissel/internal/speech"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/internal/classifier"
	"github.com/yashrajsd/pissel/internal/clipboard"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/export"
	"github.com/yashrajsd/pissel/internal/handoff"
	"github.com/yashrajsd/pissel/internal/integration"
	"github.com/yashrajsd/pissel/internal/layout"
	"github.com/yashrajsd/pissel/internal/mcp"
	"github.com/yashrajsd/pissel/internal/memory"
	"github.com/yashrajsd/pissel/internal/notebook"
	"github.com/yashrajsd/pissel/internal/ocr"
	"github.com/yashrajsd/pissel/internal/settings"
	"github.com/yashrajsd/pissel/pkg/models"
)

const maxCaptureHistory = 20
const maxActivityEntries = 50

// CaptureRecord holds an in-memory capture result for preview, history, and re-export.
// Screenshots are never written to disk by default.
type CaptureRecord struct {
	ID         string           `json:"id"`
	Image      image.Image      `json:"-"`
	Document   *models.Document `json:"document"`
	Markdown   string           `json:"markdown"`
	JSON       string           `json:"json"`
	PlainText  string           `json:"plain_text"`
	CapturedAt time.Time        `json:"captured_at"`
}

// ActivityEntry records a real user, OCR, MCP, or integration event.
type ActivityEntry struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // "capture", "ocr", "mcp", "integration", "settings", "error"
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
}

// ServiceEvent is broadcast to UI subscribers (e.g. SSE stream).
type ServiceEvent struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// Notifier displays lightweight desktop notifications.
type Notifier interface {
	Notify(title, message string)
}

// Service coordinates capture, OCR pipeline, export, clipboard, MCP server,
// IDE integrations, history, notifications, and config.
type Service struct {
	Speech           speech.Player
	speechWarmCancel context.CancelFunc
	settingsMu       sync.Mutex
	Memory           *memory.Store
	Books            *notebook.Store
	study            studySession
	Chat             handoff.Router
	mu               sync.RWMutex
	cfg              Config
	cfgPath          string
	logger           *slog.Logger
	capturer         document.CaptureProvider
	ocrMgr           *ocr.Manager
	pipeline         *document.Pipeline
	mdExporter       *export.MarkdownExporter
	jsExporter       *export.JSONExporter
	clipboard        document.ClipboardService
	notifier         Notifier
	mcpMgr           *mcp.Manager
	integrations     *integration.Manager
	switchMu         sync.Mutex
	captureMu        sync.Mutex
	capturing        atomic.Bool
	ocrStatus        string
	seq              atomic.Int64
	last             *CaptureRecord
	history          []*CaptureRecord
	activity         []ActivityEntry
	subMu            sync.Mutex
	subs             map[chan ServiceEvent]struct{}
}

// NewService wires up the default Windows-first Pissel application service.
func NewService(cfg Config, cfgPath string, logger *slog.Logger) *Service {
	if logger == nil {
		logger = NewLogger(cfg.LogLevel, os.Stderr)
	}
	cfg.Normalize()
	aiProv := BuildAIProvider(cfg.AI)
	installer := ocr.NewInstaller(cfg.OCR.ModelsDir)
	ocrMgr := ocr.NewManager(ocr.DefaultRegistry(), installer, ocr.NormalizeEngineID(cfg.OCR.Engine), ocr.EngineConfig{
		ModelsDir:  installer.BaseDir(),
		PythonPath: cfg.OCR.PythonPath,
		ModelID:    cfg.OCR.ModelID,
		Profile:    ocr.NormalizeProfile(cfg.OCR.Profile),
		Execution:  ocr.NormalizeExecution(cfg.OCR.Execution),
		Language:   cfg.OCR.Language,
	})
	ocrMgr.SetLogger(logger)
	if warn := ocrMgr.VerifyPersistedState(); warn != "" {
		logger.Warn("ocr startup restoration warning", "detail", warn)
	}
	dir, err := os.UserCacheDir()
	if err == nil && dir != "" {
		dir = filepath.Join(dir, "Pissel", "ScreenMemory")
	}
	s := &Service{Memory: memory.New(dir),
		Books:    notebook.New(filepath.Join(filepath.Dir(cfgPath), "notebooks")),
		cfg:      cfg,
		cfgPath:  cfgPath,
		logger:   logger,
		capturer: capture.NewWin32Capture(),
		ocrMgr:   ocrMgr,
		pipeline: &document.Pipeline{
			OCR:        ocrMgr,
			Layout:     layout.NewGeometricAnalyzer(),
			Classifier: classifier.NewRuleClassifier(),
			AI:         aiProv,
		},
		mdExporter: export.NewMarkdownExporter(),
		jsExporter: export.NewJSONExporter(),
		clipboard:  clipboard.NewWindowsClipboard(),
		ocrStatus:  "ready",
		subs:       make(map[chan ServiceEvent]struct{}),
	}
	installer.SetProgressHandler(func(p ocr.InstallProgress) {
		s.Broadcast(ServiceEvent{Type: "ocr_install_progress", Payload: p})
		if p.Phase == "complete" || p.Phase == "error" || p.Phase == "uninstalled" {
			s.RecordActivity("ocr", fmt.Sprintf("OCR %s: %s", p.EngineID, p.Message))
		}
	})

	s.mcpMgr = mcp.NewManager(mcp.Config{
		Port:          cfg.MCP.Port,
		ServerVersion: Version,
	}, &serviceMCPAdapter{svc: s}, logger)
	s.mcpMgr.SetEventListener(func(st mcp.Status, event string, detail string) {
		s.RecordActivity("mcp", fmt.Sprintf("MCP %s: %s", event, detail))
		s.Broadcast(ServiceEvent{Type: "mcp_status", Payload: st})
	})

	s.integrations = integration.NewManager(s.mcpMgr)
	return s
}

type serviceMCPAdapter struct {
	svc *Service
}

func (a *serviceMCPAdapter) LastSnapshot() *mcp.CaptureSnapshot {
	rec := a.svc.LastResult()
	if rec == nil || rec.Document == nil {
		return nil
	}
	var region *models.BoundingBox
	if rec.Document.Source != nil && rec.Document.Source.ScreenRegion != nil {
		r := *rec.Document.Source.ScreenRegion
		region = &r
	}
	return &mcp.CaptureSnapshot{
		ID:           rec.ID,
		Document:     rec.Document,
		Markdown:     rec.Markdown,
		JSON:         rec.JSON,
		PlainText:    rec.PlainText,
		ScreenRegion: region,
		CapturedAt:   rec.CapturedAt,
	}
}

func (a *serviceMCPAdapter) TriggerCapture(ctx context.Context) (*mcp.CaptureSnapshot, error) {
	rec, err := a.svc.TriggerCapture(ctx)
	if err != nil {
		return nil, err
	}
	return a.LastSnapshotFrom(rec), nil
}

func (a *serviceMCPAdapter) LastSnapshotFrom(rec *CaptureRecord) *mcp.CaptureSnapshot {
	if rec == nil || rec.Document == nil {
		return nil
	}
	var region *models.BoundingBox
	if rec.Document.Source != nil && rec.Document.Source.ScreenRegion != nil {
		r := *rec.Document.Source.ScreenRegion
		region = &r
	}
	return &mcp.CaptureSnapshot{
		ID:           rec.ID,
		Document:     rec.Document,
		Markdown:     rec.Markdown,
		JSON:         rec.JSON,
		PlainText:    rec.PlainText,
		ScreenRegion: region,
		CapturedAt:   rec.CapturedAt,
	}
}

// OCRManager returns the pluggable OCR engine lifecycle manager.
func (s *Service) OCRManager() *ocr.Manager { return s.ocrMgr }

// Close gracefully disposes loaded OCR engine resources (e.g., sidecar processes).
func (s *Service) Close() error {
	s.settingsMu.Lock()
	if s.speechWarmCancel != nil {
		s.speechWarmCancel()
	}
	s.settingsMu.Unlock()
	s.Speech.Stop(s.Speech.Status().ID)
	speech.ReleaseGPU()
	if s.ocrMgr != nil {
		return s.ocrMgr.Close()
	}
	return nil
}

// SwitchOCREngine activates engineID (and optional modelID/profile) after validating files
// and verifying health. On failure, the previously active working engine & config remain
// intact and an error is returned.
func (s *Service) SwitchOCREngine(ctx context.Context, engineID ocr.EngineID, modelID string, profile ocr.EngineProfile, execProvider ocr.ExecutionProvider, lang string) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return s.switchOCRLocked(ctx, engineID, modelID, profile, execProvider, lang)
}

// Activate only the preferred model, respecting any selection made during setup.
func (s *Service) ActivatePreferredPaddle(ctx context.Context, modelID string) (bool, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	pref := s.Config().OCR
	if pref.Engine != "paddle_ocr" || pref.ModelID != modelID || s.ocrMgr.RestoreWarning() == "" {
		return false, nil
	}
	err := s.switchOCRLocked(ctx, ocr.EnginePaddleOCR, modelID, ocr.EngineProfile(pref.Profile), ocr.ExecutionProvider(pref.Execution), pref.Language)
	return err == nil, err
}

func (s *Service) switchOCRLocked(ctx context.Context, engineID ocr.EngineID, modelID string, profile ocr.EngineProfile, execProvider ocr.ExecutionProvider, lang string) error {
	cfg := ocr.EngineConfig{
		ModelsDir:  s.ocrMgr.Installer().BaseDir(),
		ModelID:    strings.TrimSpace(modelID),
		Profile:    ocr.NormalizeProfile(string(profile)),
		Execution:  ocr.NormalizeExecution(string(execProvider)),
		Language:   strings.TrimSpace(lang),
		PythonPath: s.Config().OCR.PythonPath,
	}
	if err := s.ocrMgr.Switch(ctx, engineID, cfg); err != nil {
		s.RecordActivity("error", err.Error())
		return err
	}

	activeCfg := s.ocrMgr.ActiveConfig()
	activeEngine := s.ocrMgr.ActiveID()
	var modelDir, modelVer, rtPath string
	if activeEngine == ocr.EnginePaddleOCR {
		rt := s.ocrMgr.PaddleRuntimeStatus()
		rtPath = rt.Executable
		if dirs, err := ocr.EnsurePaddleModelExtracted(activeCfg.ModelsDir, activeCfg.ModelID); err == nil {
			modelDir = dirs.RootDir
		}
		if prof, ok := s.ocrMgr.Installer().FindCatalogProfile(activeEngine, activeCfg.ModelID); ok {
			modelVer = prof.Version
		}
	}
	s.updateConfig(func(c *Config) {
		c.OCR.Engine = string(activeEngine)
		c.OCR.ModelID = activeCfg.ModelID
		c.OCR.ModelDir = modelDir
		c.OCR.ModelVersion = modelVer
		c.OCR.RuntimePath = rtPath
		c.OCR.Profile = string(activeCfg.Profile)
		c.OCR.Execution = string(activeCfg.Execution)
		c.OCR.Language = activeCfg.Language
		c.OCRLanguage = activeCfg.Language
	})
	label := string(activeEngine)
	if activeCfg.ModelID != "" {
		label = fmt.Sprintf("%s / %s", activeEngine, activeCfg.ModelID)
	}
	s.RecordActivity("ocr", fmt.Sprintf("Switched OCR engine to %s (%s)", label, activeCfg.Execution))
	s.Broadcast(ServiceEvent{Type: "ocr_engine_changed", Payload: map[string]any{
		"active_engine": activeEngine,
		"active_config": activeCfg,
		"engines":       s.ocrMgr.ListEngines(),
		"models":        s.ocrMgr.ListModels(),
		"runtime":       s.ocrMgr.PaddleRuntimeStatus(),
		"diagnostics":   s.ocrMgr.Diagnostics().List(),
	}})
	return nil
}

// SetOCRPythonPath validates and persists the existing interpreter selected for optional Python OCR engines.
func (s *Service) SetOCRPythonPath(ctx context.Context, path string) (ocr.PythonInstallation, error) {
	info, err := ocr.ProbePythonExecutable(ctx, path, "selected")
	if err != nil {
		return ocr.PythonInstallation{}, err
	}
	s.updateConfig(func(c *Config) {
		c.OCR.PythonPath = info.Path
	})
	s.ocrMgr.SetPythonPath(info.Path)
	return info, nil
}

// MCP returns the managed localhost MCP server controller.
func (s *Service) MCP() *mcp.Manager { return s.mcpMgr }

// Integrations returns the IDE integration manager.
func (s *Service) Integrations() *integration.Manager { return s.integrations }

// Subscribe registers a channel receiving real-time ServiceEvents until unsubscribe is called.
func (s *Service) Subscribe() (<-chan ServiceEvent, func()) {
	ch := make(chan ServiceEvent, 32)
	s.subMu.Lock()
	s.subs[ch] = struct{}{}
	s.subMu.Unlock()
	return ch, func() {
		s.subMu.Lock()
		if _, ok := s.subs[ch]; ok {
			delete(s.subs, ch)
			close(ch)
		}
		s.subMu.Unlock()
	}
}

// Broadcast sends an event non-blockingly to all active UI subscribers.
func (s *Service) Broadcast(evt ServiceEvent) (delivered bool) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- evt:
			delivered = true
		default:
		}
	}
	return delivered
}

// RecordActivity appends a real timestamped event to the in-memory activity ring buffer.
func (s *Service) RecordActivity(kind, message string) {
	entry := ActivityEntry{
		ID:        fmt.Sprintf("act-%d", s.seq.Add(1)),
		Kind:      kind,
		Message:   message,
		Timestamp: time.Now().UTC(),
	}
	s.mu.Lock()
	s.activity = append([]ActivityEntry{entry}, s.activity...)
	if len(s.activity) > maxActivityEntries {
		s.activity = s.activity[:maxActivityEntries]
	}
	s.mu.Unlock()
	s.Broadcast(ServiceEvent{Type: "activity", Payload: entry})
}

// Activity returns recent real application events (newest first).
func (s *Service) Activity() []ActivityEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ActivityEntry, len(s.activity))
	copy(out, s.activity)
	return out
}

// History returns recent in-memory captures (newest first).
func (s *Service) History() []*CaptureRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*CaptureRecord, len(s.history))
	copy(out, s.history)
	return out
}

// FindCapture returns an in-memory capture record by ID, or nil.
func (s *Service) FindCapture(id string) *CaptureRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.history {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// OCRStatus returns the current OCR engine status ("ready", "capturing", "processing", "error").
func (s *Service) OCRStatus() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ocrStatus
}

func (s *Service) setOCRStatus(st string, detail string) {
	s.mu.Lock()
	s.ocrStatus = st
	s.mu.Unlock()
	s.Broadcast(ServiceEvent{Type: "capture_progress", Payload: map[string]string{
		"status": st,
		"detail": detail,
	}})
}

// SetNotifier attaches a notification sink (such as the system tray icon).
func (s *Service) SetNotifier(n Notifier) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notifier = n
}

// Config returns a copy of the active configuration.
func (s *Service) Config() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// LastResult returns the most recent in-memory capture record, or nil.
func (s *Service) LastResult() *CaptureRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.last
}

// BuildAIProvider creates the configured AI provider (defaults to offline NoOpProvider).
func BuildAIProvider(cfg AIConfig) document.AIProvider {
	switch strings.ToLower(strings.TrimSpace(cfg.Provider)) {
	case "local", "openai_compat", "openai":
		if strings.TrimSpace(cfg.Endpoint) == "" || strings.TrimSpace(cfg.Model) == "" {
			return ai.NewNoOpProvider()
		}
		return ai.NewOpenAICompatProvider(ai.OpenAICompatConfig{
			Name:      cfg.Provider,
			Endpoint:  cfg.Endpoint,
			Model:     cfg.Model,
			APIKeyEnv: cfg.APIKeyEnv,
			Timeout:   time.Duration(cfg.TimeoutSeconds) * time.Second,
		})
	default:
		return ai.NewNoOpProvider()
	}
}

// TriggerCapture launches interactive region selection, runs OCR + layout + classification
// in memory, copies the configured default format to the clipboard, and notifies the user.
func (s *Service) TriggerCapture(ctx context.Context) (*CaptureRecord, error) {
	if !s.captureMu.TryLock() {
		return nil, fmt.Errorf("a capture is already in progress")
	}
	s.capturing.Store(true)
	defer func() {
		s.capturing.Store(false)
		s.captureMu.Unlock()
	}()

	s.setOCRStatus("capturing", "Select a region on your screen (Esc to cancel)...")
	res, err := s.capturer.CaptureInteractive(ctx)
	if err != nil {
		if err == capture.ErrCaptureCancelled || err == capture.ErrEmptySelection {
			s.setOCRStatus("ready", "Capture cancelled")
			s.logger.Debug("capture cancelled or empty", "reason", err)
			return nil, err
		}
		s.setOCRStatus("error", err.Error())
		s.RecordActivity("error", "Capture failed: "+err.Error())
		s.notify("Pissel", "Capture failed: "+err.Error())
		return nil, err
	}

	region := res.ScreenRegion
	src := &models.SourceInfo{
		Kind:          "screen_capture",
		ScreenRegion:  &region,
		DPIScale:      res.DPIScale,
		CapturedAt:    time.Now().UTC(),
		PersistedFile: false,
	}

	s.setOCRStatus("processing", fmt.Sprintf("Running %s OCR and layout analysis...", s.ocrMgr.ActiveID()))
	rec, err := s.ProcessImage(ctx, res.Image, src)
	if err != nil {
		s.setOCRStatus("error", err.Error())
		s.RecordActivity("error", "OCR processing failed: "+err.Error())
		s.notify("Pissel", "Processing failed: "+err.Error())
		return nil, err
	}

	cfg := s.Config()
	if cfg.AutoCopy {
		if err := s.CopyDefaultFormat(rec); err != nil {
			s.logger.Warn("clipboard copy failed", "err", err)
			s.notify("Pissel", "Extracted text, but clipboard copy failed: "+err.Error())
		} else if cfg.NotifyOnCopy {
			fmtLabel := "Markdown"
			if cfg.DefaultFormat == FormatJSON {
				fmtLabel = "JSON"
			}
			s.notify(
				"Pissel",
				fmt.Sprintf("Copied %s (%d elements, %d ms)", fmtLabel, len(rec.Document.Elements), rec.Document.Metadata.TotalDurationMs),
			)
		}
	}
	s.setOCRStatus("ready", fmt.Sprintf("Extracted %d elements in %d ms", len(rec.Document.Elements), rec.Document.Metadata.TotalDurationMs))
	return rec, nil
}

// ProcessImage runs the full structured extraction pipeline on an in-memory image.
func (s *Service) ProcessImage(ctx context.Context, img image.Image, src *models.SourceInfo) (*CaptureRecord, error) {
	cfg := s.Config()
	opts := document.PipelineOptions{
		OCR: document.OCROptions{
			Language:   cfg.OCR.Language,
			Preprocess: cfg.Preprocess,
		},
		Classify: document.ClassifyOptions{
			DeveloperMode: cfg.DeveloperMode,
		},
		EnableAI: cfg.AI.Enabled,
		AI: document.AIRequest{
			DeveloperMode:   cfg.DeveloperMode,
			AllowExternal:   cfg.AI.AllowExternal,
			FixOCRErrors:    cfg.AI.FixOCRErrors,
			ImproveTables:   cfg.AI.ImproveTables,
			DetectLanguages: cfg.AI.DetectLanguages,
			IncludeMarkdown: true,
		},
		Source: src,
	}

	doc, err := s.pipeline.Run(ctx, img, opts)
	if err != nil {
		return nil, err
	}

	mdBytes, err := s.mdExporter.Export(doc)
	if err != nil {
		return nil, fmt.Errorf("markdown export: %w", err)
	}
	jsBytes, err := s.jsExporter.Export(doc)
	if err != nil {
		return nil, fmt.Errorf("json export: %w", err)
	}

	plain := extractPlainText(doc)
	now := time.Now().UTC()
	rec := &CaptureRecord{
		ID:         fmt.Sprintf("cap-%d", s.seq.Add(1)),
		Image:      img,
		Document:   doc,
		Markdown:   string(mdBytes),
		JSON:       string(jsBytes),
		PlainText:  plain,
		CapturedAt: now,
	}
	s.mu.Lock()
	s.last = rec
	s.history = append([]*CaptureRecord{rec}, s.history...)
	if len(s.history) > maxCaptureHistory {
		s.history = s.history[:maxCaptureHistory]
	}
	s.mu.Unlock()

	if s.Memory != nil && s.Memory.Save(now, plain, img) != nil {
		s.Broadcast(ServiceEvent{Type: "memory_error"})
	}
	s.RecordActivity("capture", fmt.Sprintf("Captured %dx%d px → %d elements (%d ms)", doc.Width, doc.Height, len(doc.Elements), doc.Metadata.TotalDurationMs))
	s.Broadcast(ServiceEvent{Type: "capture_complete", Payload: rec})

	s.logger.Info("extraction complete",
		"id", rec.ID,
		"width", doc.Width,
		"height", doc.Height,
		"elements", len(doc.Elements),
		"ocr_ms", doc.Metadata.OCRDurationMs,
		"layout_ms", doc.Metadata.LayoutDurationMs,
		"total_ms", doc.Metadata.TotalDurationMs,
		"dev_mode", doc.Metadata.DeveloperMode,
	)
	return rec, nil
}

func extractPlainText(doc *models.Document) string {
	if doc == nil {
		return ""
	}
	if doc.RawOCR != nil && strings.TrimSpace(doc.RawOCR.FullText) != "" {
		return strings.TrimSpace(doc.RawOCR.FullText)
	}
	var lines []string
	models.WalkElements(doc.Elements, func(el *models.Element, _ int) {
		if el.Type == models.ElementSection || el.Type == models.ElementList {
			return
		}
		if t := strings.TrimSpace(el.Text); t != "" {
			lines = append(lines, t)
		}
	})
	return strings.Join(lines, "\n")
}

// ProcessImageFile loads an image from disk and runs the full extraction pipeline.
func (s *Service) ProcessImageFile(ctx context.Context, path string) (*CaptureRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open image %q: %w", path, err)
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image %q: %w", path, err)
	}
	src := &models.SourceInfo{
		Kind:          "image_file",
		FilePath:      path,
		CapturedAt:    time.Now().UTC(),
		PersistedFile: true,
	}
	return s.ProcessImage(ctx, img, src)
}

func (s *Service) CopyText(text string) error {
	return s.clipboard.CopyText(text)
}

func (s *Service) CopyDefaultFormat(rec *CaptureRecord) error {
	if rec == nil {
		return fmt.Errorf("no capture result available")
	}
	if s.Config().DefaultFormat == FormatJSON {
		return s.clipboard.CopyText(rec.JSON)
	}
	return s.clipboard.CopyText(rec.Markdown)
}

func (s *Service) CopyMarkdown(rec *CaptureRecord) error {
	if rec == nil {
		return fmt.Errorf("no capture result available")
	}
	return s.clipboard.CopyText(rec.Markdown)
}

func (s *Service) CopyJSON(rec *CaptureRecord) error {
	if rec == nil {
		return fmt.Errorf("no capture result available")
	}
	return s.clipboard.CopyText(rec.JSON)
}

func (s *Service) CopyPlainText(rec *CaptureRecord) error {
	if rec == nil {
		return fmt.Errorf("no capture result available")
	}
	return s.clipboard.CopyText(rec.PlainText)
}

func (s *Service) SaveMarkdown(path string, rec *CaptureRecord) error {
	if rec == nil || rec.Document == nil {
		return fmt.Errorf("no capture result available")
	}
	return export.SaveToFile(path, s.mdExporter, rec.Document)
}

func (s *Service) SaveJSON(path string, rec *CaptureRecord) error {
	if rec == nil || rec.Document == nil {
		return fmt.Errorf("no capture result available")
	}
	return export.SaveToFile(path, s.jsExporter, rec.Document)
}

func (s *Service) SetDefaultFormat(format ExportFormat) {
	s.updateConfig(func(c *Config) { c.DefaultFormat = format })
}

func (s *Service) ToggleDeveloperMode() bool {
	var next bool
	s.updateConfig(func(c *Config) {
		c.DeveloperMode = !c.DeveloperMode
		next = c.DeveloperMode
	})
	return next
}

func (s *Service) ToggleAI() bool {
	var next bool
	s.updateConfig(func(c *Config) {
		c.AI.Enabled = !c.AI.Enabled
		next = c.AI.Enabled
	})
	s.mu.Lock()
	s.pipeline.AI = BuildAIProvider(s.cfg.AI)
	s.mu.Unlock()
	return next
}

// ClaimExplainIntro shows the introduction in only one desktop window, even
// when the tray opens multiple windows with different localhost origins.
func (s *Service) ClaimExplainIntro() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.ExplainIntroSeen {
		return false, nil
	}
	next := s.cfg
	next.ExplainIntroSeen = true
	if s.cfgPath != "" {
		if err := SaveConfig(s.cfgPath, next); err != nil {
			return false, err
		}
	}
	s.cfg = next
	return !next.Explain.Enabled, nil
}

// UpdateConfig replaces user configuration, rebinds live managers, applies Windows startup
// preference when requested, and persists config.json atomically.
func (s *Service) UpdateConfig(ctx context.Context, next Config) error {
	return s.SaveSettings(ctx, next, nil)
}

// SaveSettings checks Windows shortcuts before writing credentials or preferences.
func (s *Service) SaveSettings(ctx context.Context, next Config, saveKey func() error) error {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	next.Normalize()
	if err := next.ValidateShortcuts(); err != nil {
		return err
	}
	s.mu.RLock()
	prev := s.cfg
	binder, live := s.notifier.(interface{ applyShortcuts(Config) error })
	s.mu.RUnlock()
	changed := live && prev.shortcuts() != next.shortcuts()
	if changed {
		if err := binder.applyShortcuts(next); err != nil {
			return err
		}
	}
	rollback := func(err error) error {
		if changed {
			if restore := binder.applyShortcuts(prev); restore != nil {
				return fmt.Errorf("%w. Could not restore shortcuts: %v", err, restore)
			}
		}
		return err
	}
	if saveKey != nil {
		if err := saveKey(); err != nil {
			return rollback(err)
		}
	}
	s.mu.Lock()
	next.ExplainIntroSeen = s.cfg.ExplainIntroSeen || next.Explain.Enabled
	if s.cfgPath != "" {
		if err := SaveConfig(s.cfgPath, next); err != nil {
			s.mu.Unlock()
			return rollback(err)
		}
	}
	s.cfg = next
	s.pipeline.AI = BuildAIProvider(next.AI)
	s.mu.Unlock()

	if prev.SpeechGPU != next.SpeechGPU || prev.SpeechVoice != next.SpeechVoice {
		s.refreshSpeechGPU()
	}
	s.mcpMgr.SetPort(next.MCP.Port)
	if next.AutoStartWindows != prev.AutoStartWindows {
		if exe, err := os.Executable(); err == nil {
			if err := settings.SetAutoStart(next.AutoStartWindows, exe); err != nil {
				s.logger.Warn("failed to update Windows autostart", "err", err)
			}
		}
	}

	s.RecordActivity("settings", "Settings saved")
	s.Broadcast(ServiceEvent{Type: "config_updated", Payload: next})
	return nil
}

// SetMCPEnabled starts or stops the local MCP server and persists the preference.
func (s *Service) SetMCPEnabled(ctx context.Context, enabled bool) (mcp.Status, error) {
	s.updateConfig(func(c *Config) {
		c.MCP.Enabled = enabled
		c.MCP.AutoStart = enabled
	})
	var err error
	if enabled {
		err = s.mcpMgr.Start(ctx)
	} else {
		err = s.mcpMgr.Stop(ctx)
	}
	return s.mcpMgr.Status(), err
}

func (s *Service) updateConfig(fn func(*Config)) {
	s.mu.Lock()
	fn(&s.cfg)
	s.cfg.Normalize()
	cfgCopy := s.cfg
	path := s.cfgPath
	s.mu.Unlock()
	if path != "" {
		if err := SaveConfig(path, cfgCopy); err != nil {
			s.logger.Warn("failed to save config", "path", path, "err", err)
		}
	}
}

func (s *Service) notify(title, msg string) {
	s.mu.RLock()
	n := s.notifier
	s.mu.RUnlock()
	if n != nil {
		n.Notify(title, msg)
	}
}
