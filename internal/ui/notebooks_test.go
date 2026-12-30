package ui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yashrajsd/pissel/internal/app"
	"github.com/yashrajsd/pissel/internal/notebook"
)

func TestWriteNotebookSection(t *testing.T) {
	store := notebook.New(t.TempDir())
	server := &Server{svc: &app.Service{Books: store}}
	book, err := store.SaveBook("", "Writing", "Practice")
	if err != nil {
		t.Fatal(err)
	}
	post := func(action string, b notebook.Book, n notebook.Note) int {
		payload, err := json.Marshal(map[string]any{"book": b, "note": n})
		if err != nil {
			t.Fatal(err)
		}
		res := httptest.NewRecorder()
		server.notebooks(res, httptest.NewRequest(http.MethodPost, "/api/notebooks/"+action, bytes.NewReader(payload)), action)
		return res.Code
	}
	note := notebook.Note{Title: "Outline", Markdown: "**First**", Formatted: true}
	if post("write", book, note) != 200 {
		t.Fatal("write failed")
	}
	if post("write", book, note) != 400 {
		t.Fatal("stale revision accepted")
	}
	next, notes, _, err := store.Read(book.ID, "", 0, 10)
	if err != nil || len(notes) != 1 || !notes[0].Formatted || notes[0].Markdown != note.Markdown || !next.Updated.After(book.Updated) {
		t.Fatal(err, notes)
	}
	notes[0].Markdown = "## Heading"
	if post("edit", next, notes[0]) != 200 {
		t.Fatal("edit failed")
	}
	_, notes, _, err = store.Read(book.ID, "heading", 0, 10)
	if err != nil || len(notes) != 1 || !notes[0].Formatted || notes[0].Markdown != "## Heading" {
		t.Fatal(err, notes)
	}
}
