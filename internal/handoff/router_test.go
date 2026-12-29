package handoff

import (
	"context"
	"testing"
)

func TestSendOnlyToCurrentSelection(t *testing.T) {
	target := Destination{ID: "1-2", Title: "Project", Assistant: "Cursor"}
	other := target
	other.ID = "1-3"
	changed := target
	changed.Title = "Another project"
	r := Router{selected: target}
	ctx := context.Background()
	open := func() []Destination { return []Destination{target, other} }
	unexpected := func(context.Context, Destination, string) error {
		t.Fatal("unexpected submission")
		return nil
	}
	if err := r.send(ctx, other, "fix", open, unexpected); err != errChanged {
		t.Fatalf("unselected window: %v", err)
	}
	if err := r.send(ctx, target, "fix", func() []Destination { return []Destination{changed} }, unexpected); err != errChanged {
		t.Fatalf("changed title: %v", err)
	}
	calls := 0
	err := r.send(ctx, target, "fix", open, func(ctx context.Context, d Destination, text string) error {
		calls++
		if d != target || text != "fix" {
			t.Fatal("wrong destination or prompt")
		}
		if err := r.send(ctx, target, text, open, unexpected); err != errBusy {
			t.Errorf("concurrent send: %v", err)
		}
		return nil
	})
	if err != nil || calls != 1 || r.sending {
		t.Fatalf("calls=%d busy=%v err=%v", calls, r.sending, err)
	}
}
