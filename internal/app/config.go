package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/jelly"
)

// Version is the application version (overridable at link time via -ldflags).
var Version = "0.2.15"

// ExportFormat identifies the default clipboard/export format.
type ExportFormat string

const (
	FormatMarkdown ExportFormat = "markdown"
	FormatJSON     ExportFormat = "json"
)

// AIConfig configures optional AI enhancement providers.
type AIConfig struct {
	Enabled         bool   `json:"enabled"`
	Provider        string `json:"provider"` // "none", "local", "openai_compat"
	Endpoint        string `json:"endpoint,omitempty"`
	Model           string `json:"model,omitempty"`
	APIKeyEnv       string `json:"api_key_env,omitempty"`
	AllowExternal   bool   `json:"allow_external"`
	TimeoutSeconds  int    `json:"timeout_seconds"`
	FixOCRErrors    bool   `json:"fix_ocr_errors"`
	ImproveTables   bool   `json:"improve_tables"`
	DetectLanguages bool   `json:"detect_languages"`
}

// MCPConfig configures the embedded localhost MCP server.
type MCPConfig struct {
	Enabled   bool `json:"enabled"`
	Port      int  `json:"port"`
	AutoStart bool `json:"auto_start"`
}

// OCRConfig configures the pluggable OCR engine selection and runtime profile.
type OCRConfig struct {
	Engine       string `json:"engine"`                  // "windows_ocr", "paddle_ocr", "tesseract", "easy_ocr", "doctr"
	ModelID      string `json:"model_id,omitempty"`      // e.g. "ppocr-v5-mobile", "ppocr-v5-server"
	ModelDir     string `json:"model_dir,omitempty"`     // persisted extracted model directory
	ModelVersion string `json:"model_version,omitempty"` // persisted model version string
	RuntimePath  string `json:"runtime_path,omitempty"`  // persisted isolated runtime executable path
	PythonPath   string `json:"python_path,omitempty"`   // existing Python selected for optional OCR dependencies
	Profile      string `json:"profile"`                 // "lightweight", "balanced", "accuracy"
	Execution    string `json:"execution"`               // "auto", "cpu", "gpu"
	Language     string `json:"language"`                // empty = engine default
	ModelsDir    string `json:"models_dir,omitempty"`
}

// Config holds user-configurable settings for Pissel.
type Config struct {
	Character         jelly.Style                `json:"character"`
	NoteMode          string                     `json:"note_mode"`
	Hotkey            string                     `json:"hotkey"`
	ExplainHotkey     string                     `json:"explain_hotkey"`
	DebugHotkey       string                     `json:"debug_hotkey"`
	GuideHotkey       string                     `json:"guide_hotkey"`
	TranslateHotkey   string                     `json:"translate_hotkey"`
	TranslateLanguage string                     `json:"translate_language"`
	StudyHotkey       string                     `json:"study_hotkey"`
	DefaultFormat     ExportFormat               `json:"default_format"`
	AutoCopy          bool                       `json:"auto_copy"`
	ShowResultWindow  bool                       `json:"show_result_window"`
	DeveloperMode     bool                       `json:"developer_mode"`
	OCRLanguage       string                     `json:"ocr_language"` // legacy alias kept in sync
	OCR               OCRConfig                  `json:"ocr"`
	Preprocess        document.PreprocessOptions `json:"preprocess"`
	CaptureInput      string                     `json:"capture_input"`
	ExplainIntroSeen  bool                       `json:"explain_intro_seen"`
	Explain           ai.ExplainConfig           `json:"explain"`
	AI                AIConfig                   `json:"ai"`
	MCP               MCPConfig                  `json:"mcp"`
	SpeechGPU         bool                       `json:"speech_gpu"`
	SpeechVoice       string                     `json:"speech_voice"`
	Theme             string                     `json:"theme"` // "dark" default
	AutoStartWindows  bool                       `json:"auto_start_windows"`
	ReducedMotion     bool                       `json:"reduced_motion"`
	LogLevel          string                     `json:"log_level"`
	NotifyOnCopy      bool                       `json:"notify_on_copy"`
	SaveScreenshots   bool                       `json:"save_screenshots"` // always false by default
}

// DefaultConfig returns safe, offline-first defaults.
func DefaultConfig() Config {
	return Config{
		Character:       jelly.Style{Color: "ff6386", Eyes: "mono", Feature: "nub"},
		NoteMode:        "summarizer",
		CaptureInput:    inputAsk,
		Hotkey:          "Ctrl+Shift+X",
		ExplainHotkey:   "Ctrl+Shift+Q",
		DebugHotkey:     "Ctrl+Alt+Shift+D",
		GuideHotkey:     "Ctrl+Shift+Space",
		StudyHotkey:     "Ctrl+Shift+A",
		TranslateHotkey: "Ctrl+Alt+T", TranslateLanguage: "English",
		DefaultFormat:    FormatMarkdown,
		AutoCopy:         true,
		ShowResultWindow: false,
		DeveloperMode:    false,
		OCRLanguage:      "",
		OCR: OCRConfig{
			Engine:    "paddle_ocr",
			ModelID:   "ppocr-v5-server",
			Profile:   "accuracy",
			Execution: "auto",
			Language:  "",
		},
		Preprocess: document.DefaultPreprocessOptions(),
		AI: AIConfig{
			Enabled:         false,
			Provider:        "none",
			TimeoutSeconds:  30,
			FixOCRErrors:    true,
			ImproveTables:   true,
			DetectLanguages: true,
		},
		MCP: MCPConfig{
			Enabled:   false,
			Port:      43817,
			AutoStart: false,
		},
		Theme:           "dark",
		LogLevel:        "info",
		NotifyOnCopy:    true,
		SaveScreenshots: false,
	}
}

// DefaultConfigPath returns %APPDATA%\PixelToStructure\config.json (or OS config dir).
func DefaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(dir, "PixelToStructure", "config.json"), nil
}

// Older builds always wrote "light", even when no appearance choice was offered.
type diskConfig struct {
	Config
	ThemeSelectable bool `json:"theme_selectable"`
}

// LoadConfig reads Config from path, returning defaults if the file does not exist.
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read config %q: %w", path, err)
	}
	// A saved engine must not inherit the default Paddle model.
	cfg.OCR = OCRConfig{}
	cfg.GuideHotkey = ""
	cfg.TranslateHotkey = "" // Preserve existing shortcuts when upgrading.
	saved := diskConfig{Config: cfg}
	if err := json.Unmarshal(data, &saved); err != nil {
		return cfg, fmt.Errorf("parse config %q: %w", path, err)
	}
	cfg = saved.Config
	if !saved.ThemeSelectable {
		cfg.Theme = "dark"
	}
	cfg.Normalize()
	return cfg, nil
}

// SaveConfig writes cfg atomically to path.
func SaveConfig(path string, cfg Config) error {
	if path == "" {
		return fmt.Errorf("config path is empty")
	}
	cfg.Normalize()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	data, err := json.MarshalIndent(diskConfig{Config: cfg, ThemeSelectable: true}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace config file: %w", err)
	}
	return nil
}

// Normalize fills in empty or invalid values with safe defaults.
func (c *Config) Normalize() {
	c.Character.Normalize()
	if c.NoteMode != "developer" && c.NoteMode != "learning" {
		c.NoteMode = "summarizer"
	}
	if c.CaptureInput != inputOCR && c.CaptureInput != inputImage {
		c.CaptureInput = inputAsk
	}
	defaults := DefaultConfig()
	for field, fallback := range map[*string]string{
		&c.Hotkey: defaults.Hotkey, &c.ExplainHotkey: defaults.ExplainHotkey, &c.DebugHotkey: defaults.DebugHotkey, &c.StudyHotkey: defaults.StudyHotkey,
	} {
		*field = strings.TrimSpace(*field)
		if *field == "" {
			*field = fallback
		}
	}
	c.TranslateLanguage = strings.TrimSpace(c.TranslateLanguage)
	if c.TranslateLanguage == "" || len(c.TranslateLanguage) > 100 || strings.ContainsAny(c.TranslateLanguage, "\r\n\x00") {
		c.TranslateLanguage = defaults.TranslateLanguage
	}
	c.TranslateHotkey = strings.TrimSpace(c.TranslateHotkey)
	if c.TranslateHotkey == "" {
		used := map[uintptr]bool{}
		for _, key := range c.shortcuts() {
			_, id, _ := key.parse()
			used[id] = true
		}
		for _, combo := range []string{defaults.TranslateHotkey, "Ctrl+Alt+Shift+T", "Ctrl+Alt+Y", "Ctrl+Alt+U", "Ctrl+Alt+I"} {
			c.TranslateHotkey = combo
			_, id, _ := c.shortcuts()[4].parse()
			if !used[id] {
				break
			}
		}
	}
	c.GuideHotkey = strings.TrimSpace(c.GuideHotkey)
	if c.GuideHotkey == "" {
		used := map[uintptr]bool{}
		for _, k := range c.shortcuts() {
			_, id, _ := k.parse()
			used[id] = true
		}
		for _, combo := range []string{defaults.GuideHotkey, "Ctrl+Alt+Space", "Ctrl+Alt+G", "Ctrl+Shift+G", "Alt+Shift+G", "Ctrl+Alt+Shift+G"} {
			c.GuideHotkey = combo
			_, id, _ := commandKey{"Guide", combo}.parse()
			if !used[id] {
				break
			}
		}
	}
	switch ExportFormat(strings.ToLower(string(c.DefaultFormat))) {
	case FormatJSON:
		c.DefaultFormat = FormatJSON
	default:
		c.DefaultFormat = FormatMarkdown
	}
	if c.OCR.Engine == "" {
		c.OCR.Engine = "paddle_ocr"
	}
	if c.OCR.Engine == "paddle_ocr" {
		if c.OCR.ModelID == "" {
			if c.OCR.Profile == "lightweight" || c.OCR.Profile == "balanced" {
				c.OCR.ModelID = "ppocr-v5-mobile"
			} else {
				c.OCR.ModelID = "ppocr-v5-server"
			}
		}
		switch c.OCR.ModelID {
		case "ppocr-v5-server":
			c.OCR.Profile = "accuracy"
		case "ppocr-v5-mobile":
			c.OCR.Profile = "lightweight"
		}
	}
	if c.OCR.Profile == "" {
		c.OCR.Profile = "balanced"
	}
	if c.OCR.Execution == "" {
		c.OCR.Execution = "auto"
	}
	if c.OCR.Language == "" && c.OCRLanguage != "" {
		c.OCR.Language = c.OCRLanguage
	} else if c.OCRLanguage == "" && c.OCR.Language != "" {
		c.OCRLanguage = c.OCR.Language
	}
	if c.Preprocess.UpscaleFactor < 1.0 {
		c.Preprocess.UpscaleFactor = 1.0
	}
	if c.Preprocess.Contrast <= 0 {
		c.Preprocess.Contrast = 1.0
	}
	if c.AI.Provider == "" {
		c.AI.Provider = "none"
	}
	if c.AI.TimeoutSeconds <= 0 {
		c.AI.TimeoutSeconds = 30
	}
	if c.MCP.Port <= 0 || c.MCP.Port > 65535 {
		c.MCP.Port = 43817
	}
	if c.Theme != "light" {
		c.Theme = "dark"
	}
	if strings.TrimSpace(c.LogLevel) == "" {
		c.LogLevel = "info"
	}
}
