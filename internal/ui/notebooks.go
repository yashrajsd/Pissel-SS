package ui

import (
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"strconv"

	"github.com/yashrajsd/pissel/internal/notebook"
)

func (s *Server) notebooks(w http.ResponseWriter, r *http.Request, action string) {
	w.Header().Set("Cache-Control", "no-store")
	svc := s.svc
	books := svc.Books
	fail := func(err error) { writeJSON(w, 400, map[string]string{"error": err.Error()}) }
	query := r.URL.Query()
	if r.Method == http.MethodGet {
		switch action {
		case "list":
			items, err := books.Books()
			if err != nil {
				fail(err)
				return
			}
			writeJSON(w, 200, map[string]any{"books": items, "session": svc.StudyStatus()})
		case "page":
			offset, _ := strconv.Atoi(query.Get("offset"))
			b, notes, total, err := books.Read(query.Get("id"), query.Get("q"), max(0, offset), 12)
			if err != nil {
				fail(err)
				return
			}
			writeJSON(w, 200, map[string]any{"book": b, "notes": notes, "total": total})
		case "preview":
			img := svc.StudyPreview(query.Get("capture"))
			if img == nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			png.Encode(w, img)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if action == "document" {
		var edit notebook.DocumentEdit
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&edit); err != nil {
			fail(errors.New("invalid or oversized notebook edit"))
			return
		}
		rev, err := books.SaveDocument(edit)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, 200, rev)
		return
	}
	var in struct {
		Book                 notebook.Book
		Note                 notebook.Note
		Capture, Input, Mode string
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in) != nil {
		fail(errors.New("invalid notebook request"))
		return
	}
	var err error
	var result any = map[string]bool{"ok": true}
	switch action {
	case "mode":
		err = svc.SetNoteMode(in.Mode)
	case "book":
		result, err = books.SaveBook(in.Book.ID, in.Book.Title, in.Book.Goal)
	case "write":
		if in.Note.ID != "" {
			fail(errors.New("new notes cannot replace an existing entry"))
			return
		}
		in.Note.Summary = in.Note.Markdown
		result, err = books.Put(in.Book, in.Note)
	case "edit":
		if in.Note.ID == "" {
			fail(errors.New("select a note"))
			return
		}
		result, err = books.Put(in.Book, in.Note)
	case "delete-note":
		if in.Note.ID == "" {
			fail(errors.New("select a note"))
			return
		}
		err = books.Delete(in.Book, in.Note.ID)
	case "delete-book":
		if svc.StudyStatus().Active == in.Book.ID {
			if err = svc.PinBook(""); err != nil {
				fail(err)
				return
			}
		}
		err = books.Delete(in.Book, "")
	case "pin":
		err = svc.PinBook(in.Book.ID)
	case "discard":
		err = svc.DiscardStudy(in.Capture)
	case "capture":
		err = svc.CaptureStudy(r.Context(), false)
		if status := svc.StudyStatus(); err == nil && status.Pending == "" {
			result = map[string]string{"saved": status.Active}
		}
	case "history":
		err = svc.StudyFromHistory(in.Capture)
	case "generate":
		err = svc.GenerateStudy(r.Context(), in.Book.ID, in.Capture, in.Input)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(err)
		return
	}
	writeJSON(w, 200, result)
}
