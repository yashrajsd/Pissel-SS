package notebook

import (
	"errors"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// Document edits replace only changed bodies. The index rename publishes
// them together. A concurrent capture may append, but never gets overwritten.
type DocumentEdit struct {
	Book  Book
	Title string
	Base  []string
	Parts []Note // ID alone reuses a body; Markdown replaces it.
}
type Revision struct {
	Book Book
	IDs  []string
}

func (s *Store) SaveDocument(edit DocumentEdit) (Revision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var r Revision
	b, err := s.load(edit.Book.ID)
	if err != nil {
		return r, err
	}
	conflict := errors.New("Notebook changed elsewhere. Copy your edits before reopening it.")
	if len(edit.Base) > len(b.Notes) || b.Title != edit.Book.Title || b.Goal != edit.Book.Goal {
		return r, conflict
	}
	title := strings.TrimSpace(edit.Title)
	if title == "" || utf8.RuneCountInString(title) > 100 {
		return r, errors.New("Enter a notebook name of up to 100 characters")
	}
	original := map[string]Note{}
	for i, id := range edit.Base {
		if b.Notes[i].ID != id {
			return r, conflict
		}
		original[id] = b.Notes[i]
	}
	var staged []string
	committed := false
	defer func() {
		if !committed {
			for _, path := range staged {
				os.Remove(path)
			}
		}
	}()
	next := make([]Note, 0, len(edit.Parts))
	r.IDs = []string{}
	used := map[string]bool{}
	for _, part := range edit.Parts {
		prev, found := original[part.ID]
		if part.ID != "" && (!found || used[part.ID]) {
			return r, conflict
		}
		used[part.ID] = true
		if found && part.Markdown == "" {
			next = append(next, prev)
			r.IDs = append(r.IDs, prev.ID)
			delete(original, prev.ID)
			continue
		}
		if part.Markdown == "" || len(part.Markdown) > 8<<20 {
			return r, errors.New("Cannot save an empty or oversized text block")
		}
		part.Created = time.Now().UTC()
		if found {
			part.Created = prev.Created
			part.LocalOnly = part.LocalOnly || prev.LocalOnly
		}
		part.ID = ID()
		part.First = false
		part.Formatted = true
		part.Inline = true
		part.Title = shortText(part.Title, 150)
		if part.Title == "" {
			part.Title = "Untitled"
		}
		part.Summary = shortText(part.Markdown, 360)
		path := s.body(b.ID, part.ID)
		staged = append(staged, path)
		if err = os.WriteFile(path, []byte(part.Markdown), 0600); err != nil {
			return r, err
		}
		part.Markdown = ""
		next = append(next, part)
		r.IDs = append(r.IDs, part.ID)
	}
	b.Notes = append(next, b.Notes[len(edit.Base):]...)
	if len(b.Notes) > 0 {
		b.Notes[0].Continuation = false
	}
	b.Title = title
	if err = s.save(&b); err != nil {
		return r, err
	}
	committed = true
	for id := range original {
		os.Remove(s.body(b.ID, id))
	}
	r.Book = b.Book
	return r, nil
}

func shortText(text string, limit int) string {
	flat := []rune(strings.Join(strings.Fields(text), " "))
	return string(flat[:min(limit, len(flat))])
}
