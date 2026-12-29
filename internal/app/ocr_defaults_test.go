package app

import (
	"github.com/yashrajsd/pissel/internal/ocr"
	"os"
	"path/filepath"
	"testing"
)

func TestOCRPreference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct{ data, engine, model string }{
		{`{}`, "paddle_ocr", "ppocr-v5-server"},
		{`{"ocr":{"engine":"windows_ocr"}}`, "windows_ocr", ""},
		{`{"ocr":{"engine":"paddle_ocr","profile":"lightweight"}}`, "paddle_ocr", "ppocr-v5-mobile"},
	} {
		if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil || cfg.OCR.Engine != tc.engine || cfg.OCR.ModelID != tc.model {
			t.Fatalf("unexpected preference %+v %v", cfg.OCR, err)
		}
	}
}

func TestDefaultPaddlePendingSetup(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.OCR.Engine != "paddle_ocr" || cfg.OCR.ModelID != "ppocr-v5-server" || cfg.OCR.Profile != "accuracy" {
		t.Fatal(cfg.OCR)
	}
	m := ocr.NewManager(nil, ocr.NewInstaller(t.TempDir()), "", ocr.EngineConfig{})
	if m.ActiveID() != ocr.EnginePaddleOCR || m.ActiveConfig().ModelID != cfg.OCR.ModelID {
		t.Fatal(m.ActiveConfig())
	}
	if m.VerifyPersistedState() == "" || m.ActiveID() != ocr.EngineWindowsOCR || m.ActiveConfig().ModelID != "" {
		t.Fatal("missing runtime must leave Windows OCR usable")
	}
}
