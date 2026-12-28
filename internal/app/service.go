package app

import (
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/internal/classifier"
	"github.com/yashrajsd/pissel/internal/clipboard"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/export"
	"github.com/yashrajsd/pissel/internal/layout"
	"github.com/yashrajsd/pissel/internal/ocr"
	"github.com/yashrajsd/pissel/pkg/models"
)

// CaptureRecord holds the latest in-memory capture result for preview and re-export.
// Screenshots are never written to disk by default.
type CaptureRecord struct {
	Image    image.Image
	Document *models.Document
	Markdown string
	JSON     string
}

// Notifier displays lightweight desktop notifications.
type Notifier interface {
	Notify(title, message string)
}

// Service coordinates capture, OCR pipeline, export, clipboard, notifications, and config.
type Service struct {
	mu         sync.RWMutex
	cfg        Config
	cfgPath    string
	logger     *slog.Logger
	capturer   document.CaptureProvider
	pipeline   *document.Pipeline
	mdExporter *export.MarkdownExporter
	jsExporter *export.JSONExporter
	clipboard  document.ClipboardService
	notifier   Notifier
	captureMu  sync.Mutex
	last       *CaptureRecord
}

// NewService wires up the default Windows-first Pixel to Structure application service.
func NewService(cfg Config, cfgPath string, logger *slog.Logger) *Service {
	if logger == nil {
		logger = NewLogger(cfg.LogLevel, os.Stderr)
	}
	cfg.Normalize()
	aiProv := BuildAIProvider(cfg.AI)
	return &Service{
		cfg:      cfg,
		cfgPath:  cfgPath,
		logger:   logger,
		capturer: capture.NewWin32Capture(),
		pipeline: &document.Pipeline{
			OCR:        ocr.NewWindowsOCREngine(),
			Layout:     layout.NewGeometricAnalyzer(),
			Classifier: classifier.NewRuleClassifier(),
			AI:         aiProv,
		},
		mdExporter: export.NewMarkdownExporter(),
		jsExporter: export.NewJSONExporter(),
		clipboard:  clipboard.NewWindowsClipboard(),
	}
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
	defer s.captureMu.Unlock()

	res, err := s.capturer.CaptureInteractive(ctx)
	if err != nil {
		if err == capture.ErrCaptureCancelled || err == capture.ErrEmptySelection {
			s.logger.Debug("capture cancelled or empty", "reason", err)
			return nil, err
		}
		s.notify("Pixel to Structure", "Capture failed: "+err.Error())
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

	rec, err := s.ProcessImage(ctx, res.Image, src)
	if err != nil {
		s.notify("Pixel to Structure", "Processing failed: "+err.Error())
		return nil, err
	}

	cfg := s.Config()
	if cfg.AutoCopy {
		if err := s.CopyDefaultFormat(rec); err != nil {
			s.logger.Warn("clipboard copy failed", "err", err)
			s.notify("Pixel to Structure", "Extracted text, but clipboard copy failed: "+err.Error())
		} else if cfg.NotifyOnCopy {
			fmtLabel := "Markdown"
			if cfg.DefaultFormat == FormatJSON {
				fmtLabel = "JSON"
			}
			s.notify(
				"Pixel to Structure",
				fmt.Sprintf("Copied %s (%d elements, %d ms)", fmtLabel, len(rec.Document.Elements), rec.Document.Metadata.TotalDurationMs),
			)
		}
	}
	return rec, nil
}

// ProcessImage runs the full structured extraction pipeline on an in-memory image.
func (s *Service) ProcessImage(ctx context.Context, img image.Image, src *models.SourceInfo) (*CaptureRecord, error) {
	cfg := s.Config()
	opts := document.PipelineOptions{
		OCR: document.OCROptions{
			Language:   cfg.OCRLanguage,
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

	rec := &CaptureRecord{
		Image:    img,
		Document: doc,
		Markdown: string(mdBytes),
		JSON:     string(jsBytes),
	}
	s.mu.Lock()
	s.last = rec
	s.mu.Unlock()

	s.logger.Info("extraction complete",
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
