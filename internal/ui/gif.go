package ui

import (
	"encoding/json"
	"errors"
	"github.com/yashrajsd/pissel/internal/capture"
	"github.com/yashrajsd/pissel/pkg/models"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type gifSession struct {
	mu   sync.Mutex
	data []byte
}

func (s *Server) gifRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(msg string) { writeJSON(w, 400, map[string]string{"error": msg}) }
	var in struct {
		Action         string
		Seconds, Limit int
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil {
		fail("Invalid recording options.")
		return
	}
	session := &s.gif
	if !session.mu.TryLock() {
		fail("GIF maker is busy.")
		return
	}
	defer session.mu.Unlock()
	switch in.Action {
	case "record":
		s.desktop.mu.Lock()
		window := s.desktop.window
		s.desktop.mu.Unlock()
		window.minimize()
		data, err := s.svc.RecordGIF(r.Context(), in.Seconds, in.Limit, func(box models.BoundingBox) (func(int) bool, func()) { return gifIndicator(box, in.Seconds) })
		window.focus()
		if errors.Is(err, capture.ErrCaptureCancelled) || errors.Is(err, capture.ErrEmptySelection) {
			writeJSON(w, 200, map[string]bool{"cancelled": true})
			return
		}
		if err != nil {
			fail(err.Error())
			return
		}
		session.data = data
	case "preview":
		if len(session.data) == 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "image/gif")
		w.Write(session.data)
		return
	case "discard":
		session.data = nil
	case "save":
		if len(session.data) == 0 {
			fail("Record a clip first.")
			return
		}
		path := showSaveDialog("Animated GIF\x00*.gif\x00\x00", "gif", "Pissel-"+time.Now().Format("20060102-150405")+".gif")
		if path == "" {
			writeJSON(w, 200, map[string]bool{"cancelled": true})
			return
		}
		if !strings.EqualFold(filepath.Ext(path), ".gif") {
			fail("Choose a file ending in .gif.")
			return
		}
		if err := os.WriteFile(path, session.data, 0600); err != nil {
			fail("Could not save this GIF. Choose another location.")
			return
		}
	default:
		fail("Unknown GIF action.")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
