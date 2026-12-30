package ui

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/yashrajsd/pissel/internal/speech"
)

func (s *Server) speech(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p := &s.svc.Speech
	fail := func(msg string) { writeJSON(w, 400, map[string]string{"error": msg}) }
	if r.Method == http.MethodGet {
		if r.URL.Query().Has("voices") {
			voices, err := speech.Voices()
			if err != nil {
				fail(err.Error())
				return
			}
			writeJSON(w, 200, voices)
		} else {
			writeJSON(w, 200, p.Status())
		}
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var data struct {
		Stop       uint64
		Text, Book string
		Voice      *string
		GPU        *bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&data) != nil {
		fail("invalid or oversized read-aloud request")
		return
	}
	if data.Stop != 0 {
		p.Stop(data.Stop)
		writeJSON(w, 200, p.Status())
		return
	}
	opt := s.svc.SpeechOptions("")
	if data.GPU != nil {
		if err := s.svc.SetSpeechGPU(*data.GPU); err != nil {
			fail(err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"enabled": *data.GPU})
		return
	}
	if data.Voice != nil {
		opt.Voice = *data.Voice
	}
	var source speech.Source
	if data.Book != "" {
		next, err := s.svc.Books.Narration(data.Book)
		if err != nil {
			fail(err.Error())
			return
		}
		source = next
	} else {
		if strings.TrimSpace(data.Text) == "" {
			fail("no text to read")
			return
		}
		source = speech.Text(data.Text)
	}
	writeJSON(w, 200, map[string]uint64{"ID": p.Start(source, opt)})
}
