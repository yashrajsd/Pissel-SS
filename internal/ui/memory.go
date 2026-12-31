package ui

import (
	"encoding/json"
	"github.com/yashrajsd/pissel/internal/ai"
	"net/http"
	"strings"
)

func (s *Server) screenMemory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		Action, ID, Query, Model, Provider string
		Sources                            []string
		Offset                             int
		Import                             bool
		PinnedOnly, Pinned                 bool
	}
	fail := func(msg string) { writeJSON(w, 400, map[string]string{"error": msg}) }
	m := s.svc.Memory
	if m == nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in) != nil || len(in.Query) > 2048 {
		fail("Invalid memory request.")
		return
	}
	switch in.Action {
	case "status":
		indexed, total := m.IndexStatus()
		writeJSON(w, 200, map[string]any{"indexed": indexed, "queued": total})
		return
	case "answer":
		cfg := s.svc.Config().Explain
		if !cfg.Enabled || cfg.Provider != in.Provider || cfg.Model != in.Model {
			fail("AI settings changed. Review the current provider before sending.")
			return
		}
		key, err := ai.VisionKey(cfg.Provider)
		if err != nil {
			fail(err.Error())
			return
		}
		answer, err := cfg.AskMemory(r.Context(), key, in.Query, in.Sources)
		if err != nil {
			fail(err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{"answer": answer})
		return
	case "image":
		data, err := m.Image(in.ID)
		if err != nil {
			fail("Cannot open this screenshot.")
			return
		}
		writeJSON(w, 200, map[string]any{"image": data})
		return
	case "pin":
		if err := m.Pin(in.ID, in.Pinned); err != nil {
			fail("Could not save this pin.")
			return
		}
		in.ID = ""
	case "clear":
		if in.ID != "confirm-clear" || m.Clear() != nil {
			fail("Unable to clear memory.")
			return
		}
		in.ID = ""
	case "delete":
		if err := m.Delete(in.ID); err != nil {
			fail("Could not delete this screenshot.")
			return
		}
		in.ID = ""
	case "enable", "pause":
		enabled := in.Action == "enable"
		first := !m.Enabled()
		if err := m.Enable(enabled); err != nil {
			fail("Cannot change local storage settings.")
			return
		}
		if enabled && first && in.Import {
			for _, c := range s.svc.History() {
				if m.Save(c.CapturedAt, c.PlainText, c.Image) != nil {
					fail("Memory enabled, but some captures could not be imported.")
					return
				}
			}
		}
	case "search", "ask":
	default:
		fail("Unknown memory action.")
		return
	}
	ask := in.Action == "ask"
	if ask && strings.TrimSpace(in.Query) == "" {
		fail("Enter a question.")
		return
	}
	hits, total, count, err := m.Search(in.Query, in.ID, ask, in.Offset, in.PinnedOnly)
	if err != nil {
		fail("Cannot read local memory.")
		return
	}
	for i := range hits {
		if in.ID == "" {
			hits[i].Text = ""
		}
	}
	indexed, queued := m.IndexStatus()
	writeJSON(w, 200, map[string]any{"items": hits, "total": total, "count": count, "enabled": m.Enabled(), "indexed": indexed, "queued": queued})
}
