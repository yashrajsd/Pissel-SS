package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestThemeMigrationAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(path)
	if err != nil || cfg.Theme != "dark" {
		t.Fatal("fresh install", cfg.Theme, err)
	}
	if err := os.WriteFile(path, []byte("{\"theme\":\"light\",\"auto_copy\":true}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(path)
	if err != nil || cfg.Theme != "dark" || !cfg.AutoCopy {
		t.Fatal("migration", cfg.Theme, err)
	}
	for _, theme := range []string{"light", "dark"} {
		cfg.Theme = theme
		if err := SaveConfig(path, cfg); err != nil {
			t.Fatal(err)
		}
		cfg, err = LoadConfig(path)
		if err != nil || cfg.Theme != theme {
			t.Fatal("round trip", theme, cfg.Theme, err)
		}
	}
}
