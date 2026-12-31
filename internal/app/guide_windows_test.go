package app

import (
	"context"
	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/jelly"
	"github.com/yashrajsd/pissel/pkg/models"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestGuideGeometry(t *testing.T) {
	area := models.BoundingBox{X: -1600, Y: 50, Width: 1600, Height: 900}
	got := guideBox(area, []int{250, 500, 500, 600}, 6)
	if got != (models.BoundingBox{X: -1206, Y: 494, Width: 412, Height: 102}) {
		t.Fatal(got)
	}
}
func TestGuideShortcutMigration(t *testing.T) {
	cfg := Config{Hotkey: "ctrl+shift+space"}
	cfg.Normalize()
	if err := cfg.ValidateShortcuts(); err != nil || cfg.Hotkey != "ctrl+shift+space" || cfg.GuideHotkey == "" {
		t.Fatal(cfg.shortcuts(), err)
	}
	cfg.GuideHotkey = cfg.DebugHotkey
	if cfg.ValidateShortcuts() == nil {
		t.Fatal("duplicate Guide accepted")
	}
}

func TestGuideNativePanel(t *testing.T) {
	if os.Getenv("PISSEL_GUIDE_SMOKE") != "1" {
		t.Skip("interactive desktop only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 650*time.Millisecond)
	defer cancel()
	g := &guideSession{index: -1, pending: make(chan guideResult, 1), config: ai.ExplainConfig{Provider: "mock"}}
	g.pending <- guideResult{step: ai.GuideStep{Instruction: "Example step", Box: []int{100, 100, 250, 200}}}
	if !runCard(ctx, models.BoundingBox{X: 100, Y: 80, Width: 640, Height: 420}, 1, "mock", false, false, nil, nil, nil, nil, nil, cardOptions{guide: g, style: &jelly.Style{}}) || g.index != 0 {
		t.Fatal("Guide did not open or render a step")
	}
}

func TestJellyWindow(t *testing.T) {
	if os.Getenv("PISSEL_GUIDE_SMOKE") != "1" {
		t.Skip("interactive desktop only")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := syscall.UTF16PtrFromString("STATIC")
	hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), 0, 0x80000000, 140, 240, 420, 210, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal("panel unavailable")
	}
	defer procDestroyWindow.Call(hwnd)
	p := newCompanion(&explainCard{panel: hwnd, scale: 1}, jelly.Style{}, winRect{0, 0, 1200, 800}, true, "general", "curious")
	if p == nil {
		t.Fatal("no companion")
	}
	defer procDestroyWindow.Call(p.hwnd)
	if p.dirty || p.frames[0] == nil {
		t.Fatal("layered window did not paint")
	}
	p.react("study", "focused")
	p.tick(hwnd)
	if p.dirty || !p.draw(p.last, true) {
		t.Fatal("expression update failed")
	}
}
func TestCharacterPreferences(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Character = jelly.Style{Color: "6789ff", Eyes: "pair", Feature: "sprout", Hidden: true}
	path := t.TempDir() + "/settings.json"
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil || got.Character != cfg.Character {
		t.Fatal(err, got.Character)
	}
}
