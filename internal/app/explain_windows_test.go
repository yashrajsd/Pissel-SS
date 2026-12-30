package app

import (
	"context"
	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/handoff"
	"github.com/yashrajsd/pissel/internal/notebook"
	"os"
	"testing"
	"time"

	"github.com/yashrajsd/pissel/pkg/models"
)

func TestCardOnSecondaryMonitor(t *testing.T) {
	work := winRect{-1920, 0, 0, 1040}
	for _, b := range []models.BoundingBox{
		{X: -1800, Y: 10, Width: 230, Height: 140},
		{X: -200, Y: 820, Width: 200, Height: 220},
		{X: -1920, Y: 0, Width: 1920, Height: 1080},
	} {
		x, y := cardPosition(b, work, 418, 264, 12)
		if x < -1920 || x+418 > 0 || y < 0 || y+264 > 1040 {
			t.Fatal(x, y)
		}
	}
}

func TestExplainWindowCancel(t *testing.T) {
	if os.Getenv("PIXEL_TEST_POPUP") != "1" {
		t.Skip("interactive desktop required")
	}
	parent, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cancelled := make(chan struct{})
	ok := showExplanation(parent, models.BoundingBox{X: 100, Y: 100, Width: 230, Height: 80}, 1, "Test model", false, false, nil, nil, func(ctx context.Context) (string, error) {
		time.Sleep(250 * time.Millisecond)
		explainWindows.Range(func(_, v any) bool {
			procPostMessageW.Call(v.(*explainCard).panel, 0x100, 27, 0)
			return false
		})
		<-ctx.Done()
		close(cancelled)
		return "", ctx.Err()
	})
	if !ok || parent.Err() != nil {
		t.Fatal("popup creation or Escape failed")
	}
	select {
	case <-cancelled:
	case <-parent.Done():
		t.Fatal("pending request still active")
	}
}

func TestExplainWindowAnswer(t *testing.T) {
	if os.Getenv("PIXEL_TEST_POPUP") != "1" {
		t.Skip("interactive desktop required")
	}
	parent, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	copied := ""
	ok := showExplanation(parent, models.BoundingBox{X: 100, Y: 100, Width: 230, Height: 80}, 1, "Test model", true, false, nil, func(s string) error { copied = s; return nil }, func(ctx context.Context) (string, error) {
		explainWindows.Range(func(_, v any) bool {
			c := v.(*explainCard)
			go func() {
				select {
				case <-ctx.Done():
					return
				case <-time.After(500 * time.Millisecond):
					procPostMessageW.Call(c.panel, wmLButtonUp, 0, uintptr((c.h-22)<<16|(c.w-35)))
					procPostMessageW.Call(c.panel, wmClose, 0, 0)
				}
			}()
			return false
		})
		return "Synthetic answer", nil
	})
	if !ok || parent.Err() != nil || copied != "Synthetic answer" {
		t.Fatal("popup response or copy failed")
	}
}

func TestDebugWindowPrompt(t *testing.T) {
	if os.Getenv("PIXEL_TEST_POPUP") != "1" {
		t.Skip("interactive desktop required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var copied []string
	report := "Evidence\nTypeError in cart.js:12"
	ok := showExplanation(ctx, models.BoundingBox{X: 100, Y: 100, Width: 240, Height: 100}, 1, "Test", true, true, nil, func(s string) error { copied = append(copied, s); return nil }, func(ctx context.Context) (string, error) {
		explainWindows.Range(func(_, value any) bool {
			c := value.(*explainCard)
			go func() {
				select {
				case <-ctx.Done():
					return
				case <-time.After(650 * time.Millisecond):
				}
				point := uintptr((c.h-22)<<16 | (c.w - 45))
				procPostMessageW.Call(c.panel, wmLButtonUp, 0, point)
				procPostMessageW.Call(c.panel, 0x100, 9, 0)
				procPostMessageW.Call(c.panel, wmLButtonUp, 0, point)
				procPostMessageW.Call(c.panel, wmClose, 0, 0)
			}()
			return false
		})
		return report, nil
	})
	if !ok || ctx.Err() != nil || len(copied) != 2 || copied[0] != report || copied[1] != ai.DebugPrompt(report) {
		t.Fatal("incorrect report or prompt")
	}
}

func TestDebugActions(t *testing.T) {
	if os.Getenv("PIXEL_TEST_POPUP") != "1" {
		t.Skip("interactive desktop required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	var copied string
	const report = "Evidence\nTypeError in cart.js:12\n\nLikely root cause\nThe cart is still loading when the component reads items.\n\nSuggested fix\nRender a loading state until the request completes.\n\nVerification\nOpen the cart on a slow connection and verify that the loading state resolves."
	ok := showExplanation(ctx, models.BoundingBox{X: 100, Y: 100, Width: 240, Height: 100}, 1, "Test", true, true, &handoff.Router{}, func(s string) error { copied = s; return nil }, func(ctx context.Context) (string, error) {
		explainWindows.Range(func(_, v any) bool {
			c := v.(*explainCard)
			go func() {
				time.Sleep(550 * time.Millisecond)
				procPostMessageW.Call(c.panel, wmLButtonUp, 0, uintptr((c.h-35)<<16|205))
				procPostMessageW.Call(c.panel, wmClose, 0, 0)
			}()
			return false
		})
		return report, nil
	})
	if !ok || ctx.Err() != nil || copied != ai.DebugPrompt(report) {
		t.Fatal("direct copy prompt failed")
	}
}

func TestInputChooser(t *testing.T) {
	res := &document.CaptureResult{ScreenRegion: models.BoundingBox{X: 120, Y: 120, Width: 240, Height: 140}, DPIScale: 1}
	for _, mode := range []string{inputOCR, inputImage} {
		if got, err := chooseInput(context.Background(), res, Config{CaptureInput: mode}, "Study note"); got != mode || err != nil {
			t.Fatal(got, err)
		}
	}
	if os.Getenv("PIXEL_TEST_POPUP") != "1" {
		return
	}
	for _, tc := range []struct {
		x    int
		want string
	}{{92, inputOCR}, {290, inputImage}, {0, ""}} {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		go func() {
			for ctx.Err() == nil {
				found := false
				explainWindows.Range(func(_, v any) bool {
					c := v.(*explainCard)
					if c.choice == nil {
						return true
					}
					if tc.x == 0 {
						procPostMessageW.Call(c.panel, 0x100, 27, 0)
					} else {
						procPostMessageW.Call(c.panel, wmLButtonUp, 0, uintptr(74<<16|tc.x))
					}
					found = true
					return false
				})
				if found {
					return
				}
				time.Sleep(30 * time.Millisecond)
			}
		}()
		got, err := chooseInput(ctx, res, DefaultConfig(), "Screen Explain")
		timedOut := ctx.Err() != nil
		cancel()
		if timedOut || got != tc.want || (err != nil) != (tc.want == "") {
			t.Fatal("choice", tc, got, err)
		}
	}
}

func TestReviewText(t *testing.T) {
	if os.Getenv("PIXEL_TEST_POPUP") != "1" {
		t.Skip("interactive desktop required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var approved string
	ok := runCard(ctx, models.BoundingBox{X: 45, Y: 80, Width: 180, Height: 90}, 1, "test", true, false, nil, nil, func(ctx context.Context) (string, error) {
		explainWindows.Range(func(_, v any) bool {
			c := v.(*explainCard)
			go func() {
				time.Sleep(400 * time.Millisecond)
				procSendMessageW.Call(c.edit, 0xb1, 0, ^uintptr(0))
				for _, ch := range "edited trace" {
					procSendMessageW.Call(c.edit, 0x102, uintptr(ch), 0)
				}
				procPostMessageW.Call(c.panel, wmLButtonUp, 0, uintptr((c.h-35)<<16|(c.w-70)))
			}()
			return false
		})
		return "original", nil
	}, nil, &approved)
	if !ok || approved != "edited trace" {
		t.Fatal("review failed", approved)
	}
}

func TestNotebookChoices(t *testing.T) {
	if os.Getenv("PIXEL_TEST_POPUP") != "1" {
		t.Skip("interactive desktop required")
	}
	books := []notebook.Book{{ID: "one", Title: "Algebra"}, {ID: "two", Title: "Physics"}}
	res := &document.CaptureResult{ScreenRegion: models.BoundingBox{X: 80, Y: 70, Width: 260, Height: 100}, DPIScale: 1}
	for _, tc := range []struct {
		active, expected, mode string
		clicks                 [][2]int
	}{
		{"", "one", inputOCR, [][2]int{{80, 74}, {80, 78}}},
		{"one", "two", inputImage, [][2]int{{80, 215}, {80, 112}, {310, 76}}},
		{"two", "two", inputOCR, [][2]int{{80, 78}}},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		go func() {
			for ctx.Err() == nil {
				time.Sleep(150 * time.Millisecond)
				found := false
				explainWindows.Range(func(_, v any) bool {
					c := v.(*explainCard)
					if c.book == nil {
						return true
					}
					for _, pos := range tc.clicks {
						time.Sleep(100 * time.Millisecond)
						procPostMessageW.Call(c.panel, wmLButtonUp, 0, uintptr(pos[1]<<16|pos[0]))
					}
					found = true
					return false
				})
				if found {
					return
				}
			}
		}()
		mode, id, err := chooseNotebook(ctx, res, DefaultConfig(), books, tc.active, true)
		cancel()
		if err != nil || id != tc.expected || mode != tc.mode {
			t.Fatal(tc, id, mode, err)
		}
	}
}
