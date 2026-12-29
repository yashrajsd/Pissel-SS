// Package handoff routes a reviewed debug prompt to a visible chat in an
// explicitly selected desktop window. No selection or prompt is saved to disk.
package handoff

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

type Destination struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Assistant string `json:"assistant,omitempty"`
	handle    uintptr
	pid       uint32
}

func assistantFor(name string) string {
	switch strings.ToLower(name) {
	case "cursor.exe":
		return "Cursor"
	case "codex.exe":
		return "Codex"
	case "code.exe", "code - insiders.exe":
		return "Copilot"
	case "antigravity.exe", "antigravity - insiders.exe":
		return "Antigravity"
	}
	return ""
}

type Router struct {
	mu       sync.Mutex
	selected Destination
	sending  bool
}

func (r *Router) Selected() Destination {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.selected
}

var errChanged = errors.New("Window changed. Select the chat again.")
var errBusy = errors.New("A prompt is already being sent.")

func resolve(want Destination, all []Destination) (Destination, error) {
	for _, d := range all {
		if d.Assistant != "" && d.ID == want.ID && d.Title == want.Title && d.Assistant == want.Assistant {
			return d, nil
		}
	}
	return Destination{}, errChanged
}

func (r *Router) Select(want Destination) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sending {
		return errBusy
	}
	if want.ID == "" {
		r.selected = Destination{}
		return nil
	}
	d, err := resolve(want, List())
	if err == nil {
		r.selected = d
	}
	return err
}

func (r *Router) Send(ctx context.Context, want Destination, text string) error {
	return r.send(ctx, want, text, List, submit)
}

func (r *Router) send(ctx context.Context, want Destination, text string, list func() []Destination, deliver func(context.Context, Destination, string) error) error {
	if strings.TrimSpace(text) == "" || len(text) > 64000 || strings.ContainsRune(text, 0) {
		return errors.New("Check the prompt length or contents.")
	}
	r.mu.Lock()
	if r.sending {
		r.mu.Unlock()
		return errBusy
	}
	target, err := resolve(want, []Destination{r.selected})
	if err != nil {
		r.mu.Unlock()
		return err
	}
	r.sending = true
	r.mu.Unlock()
	defer func() { r.mu.Lock(); r.sending = false; r.mu.Unlock() }()
	if _, err := resolve(target, list()); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return deliver(ctx, target, text)
}
