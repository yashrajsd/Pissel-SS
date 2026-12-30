package app

import (
	"github.com/yashrajsd/pissel/internal/ocr"
	"os"
	"path/filepath"
	"testing"
)

func TestSpeechGPUDefault(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.SpeechGPU {
		t.Fatal("unexpected GPU default")
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	cfg.SpeechGPU = true
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path)
	if err != nil || !loaded.SpeechGPU {
		t.Fatal("lost speech GPU setting", err)
	}
	svc := &Service{cfg: loaded, cfgPath: path}
	if svc.SpeechOptions("").GPU {
		t.Fatal("unavailable adapter selected")
	}
	if err := svc.SetSpeechGPU(false); err != nil {
		t.Fatal(err)
	}
	loaded, err = LoadConfig(path)
	if err != nil || loaded.SpeechGPU {
		t.Fatal("could not disable GPU speech", err)
	}
	if os.Getenv("PIXEL_GPU_TEST") != "" {
		t.Logf("Selected adapter: %+v", ocr.DetectHardware())
	}
}
