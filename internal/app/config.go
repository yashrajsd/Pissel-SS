package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yashrajsd/pissel/internal/document"
)

// Version is the application version (overridable at link time via -ldflags).
var Version = "0.1.0"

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

// Config holds user-configurable settings for Pixel to Structure.
type Config struct {
	Hotkey           string                     `json:"hotkey"`
	DefaultFormat    ExportFormat               `json:"default_format"`
	AutoCopy         bool                       `json:"auto_copy"`
	ShowResultWindow bool                       `json:"show_result_window"`
	DeveloperMode    bool                       `json:"developer_mode"`
	OCRLanguage      string                     `json:"ocr_language"` // empty = system default
	Preprocess       document.PreprocessOptions `json:"preprocess"`
	AI               AIConfig                   `json:"ai"`
	LogLevel         string                     `json:"log_level"`
	NotifyOnCopy     bool                       `json:"notify_on_copy"`
	SaveScreenshots  bool                       `json:"save_screenshots"` // always false by default
}

// DefaultConfig returns safe, offline-first defaults.
func DefaultConfig() Config {
	return Config{
		Hotkey:           "Ctrl+Shift+X",
		DefaultFormat:    FormatMarkdown,
		AutoCopy:         true,
		ShowResultWindow: false,
		DeveloperMode:    false,
		OCRLanguage:      "",
		Preprocess:       document.DefaultPreprocessOptions(),
		AI: AIConfig{
			Enabled:         false,
			Provider:        "none",
			TimeoutSeconds:  30,
			FixOCRErrors:    true,
			ImproveTables:   true,
			DetectLanguages: true,
		},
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
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %q: %w", path, err)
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
	data, err := json.MarshalIndent(cfg, "", "  ")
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
	if strings.TrimSpace(c.Hotkey) == "" {
		c.Hotkey = "Ctrl+Shift+X"
	}
	switch ExportFormat(strings.ToLower(string(c.DefaultFormat))) {
	case FormatJSON:
		c.DefaultFormat = FormatJSON
	default:
		c.DefaultFormat = FormatMarkdown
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
	if strings.TrimSpace(c.LogLevel) == "" {
		c.LogLevel = "info"
	}
}
