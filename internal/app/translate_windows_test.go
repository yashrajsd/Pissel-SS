package app

import (
	"context"
	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/pkg/models"
	"os"
	"testing"
	"time"
)

func TestTranslateShortcutMigration(t *testing.T) {
	cfg := Config{Hotkey: "Ctrl+Alt+T"}
	cfg.Normalize()
	if cfg.Hotkey != "Ctrl+Alt+T" || cfg.TranslateLanguage != "English" || cfg.ValidateShortcuts() != nil {
		t.Fatal(cfg.shortcuts())
	}
}
func TestTranslationCoordinates(t *testing.T) {
	labels := translationLabels([]ai.Translation{{Text: "A", Box: [4]int{50, 100, 400, 300}}, {Text: "B", Box: [4]int{550, 100, 900, 300}}, {Text: "no coordinates"}}, 600, 200)
	if len(labels) != 2 || labels[0].rect != (winRect{30, 20, 240, 60}) || labels[1].rect != (winRect{330, 20, 540, 60}) {
		t.Fatal(labels)
	}
}
func TestTranslationCard(t *testing.T) {
	if os.Getenv("PIXEL_TEST_POPUP") != "1" {
		t.Skip("requires desktop")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	job := &translationJob{language: "English", blocks: []ai.Translation{{Text: "File", Box: [4]int{50, 100, 400, 300}}, {Text: "Settings", Box: [4]int{550, 100, 900, 300}}}}
	seen := make(chan bool, 1)
	var copied string
	ok := runCard(ctx, models.BoundingBox{X: 80, Y: 100, Width: 600, Height: 200}, 1, "mock", true, false, nil, func(s string) error { copied = s; return nil }, func(context.Context) (string, error) {
		explainWindows.Range(func(_, v any) bool {
			c := v.(*explainCard)
			go func() {
				time.Sleep(550 * time.Millisecond)
				visible := func() bool { val, _, _ := user32.NewProc("IsWindowVisible").Call(c.frame); return val != 0 }
				tab := func() { procPostMessageW.Call(c.panel, 0x100, 9, 0); time.Sleep(120 * time.Millisecond) }
				tab()
				hidden := !visible()
				tab()
				seen <- hidden && visible()
				procPostMessageW.Call(c.panel, wmLButtonUp, 0, uintptr((c.h-30)<<16|(c.w-60)))
				procPostMessageW.Call(c.panel, 0x100, 27, 0)
			}()
			return false
		})
		return "File\nSettings", nil
	}, nil, nil, cardOptions{translation: job})
	if !ok || ctx.Err() != nil || copied != "File\nSettings" || !<-seen {
		t.Fatal("overlay toggle or copy failed", copied, ctx.Err())
	}
}
