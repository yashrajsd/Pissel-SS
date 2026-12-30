package app

import (
	"context"
	"path/filepath"
	"testing"
)

func TestShortcutConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.ValidateShortcuts() != nil {
		t.Fatal("invalid defaults")
	}
	cfg.ExplainHotkey = "shift+CONTROL+x"
	if cfg.ValidateShortcuts() == nil {
		t.Fatal("accepted equivalent shortcuts")
	}
	cfg.ExplainHotkey = "Ctrl+Fn"
	if cfg.ValidateShortcuts() == nil {
		t.Fatal("accepted invalid key")
	}
	cfg.Hotkey = "Alt+F9"
	cfg.ExplainHotkey = "Ctrl+Alt+E"
	cfg.DebugHotkey = "Ctrl+Shift+F8"
	cfg.StudyHotkey = "Alt+N"
	cfg.TranslateHotkey = "Ctrl+Alt+F6"
	cfg.TranslateLanguage = "Japanese"
	path := filepath.Join(t.TempDir(), "prefs.json")
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil || got.shortcuts() != cfg.shortcuts() || got.TranslateLanguage != cfg.TranslateLanguage {
		t.Fatal(err, got.shortcuts())
	}
	legacy := Config{Hotkey: "Ctrl+F6"}
	legacy.Normalize()
	if legacy.StudyHotkey != "Ctrl+Shift+A" || legacy.DebugHotkey != "Ctrl+Alt+Shift+D" || legacy.ExplainHotkey != "Ctrl+Shift+Q" || legacy.Hotkey != "Ctrl+F6" {
		t.Fatal(legacy.shortcuts())
	}
	svc := &Service{cfg: cfg}
	next := cfg
	next.DebugHotkey = cfg.Hotkey
	if svc.SaveSettings(context.Background(), next, func() error { t.Fatal("invalid settings wrote key"); return nil }) == nil || svc.Config().shortcuts() != cfg.shortcuts() {
		t.Fatal("invalid shortcuts saved")
	}
}
