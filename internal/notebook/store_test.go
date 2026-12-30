package notebook

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestBooks(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if _, err := s.SaveBook("", "x", "  "); err == nil {
		t.Fatal("missing goal accepted")
	}
	b, err := s.SaveBook("", "LLMs", "How attention works")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.SaveBook("", "Algebra", "Study groups")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Put(other, Note{Title: "Unrelated", Summary: "algebra", Markdown: "group theory"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		n := Note{Title: "Tokens", Summary: "model", Markdown: "secret body"}
		if i == 0 {
			n.Summary = "attention model"
		}
		saved, err := s.Put(b, n)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err = os.WriteFile(s.body(b.ID, saved.ID), []byte(strings.Repeat("secret body\n", 1000000)), 0600); err != nil {
				t.Fatal(err)
			}
		}
		b, _, _, err = s.Read(b.ID, "", 0, 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	s = New(dir)
	history, err := s.Context(b, "attention model algebra")
	line := strings.Join(history, " ")
	if err != nil || len(history) != 8 || strings.Contains(line, "secret") || strings.Contains(line, "algebra") || !strings.Contains(line, "attention") {
		t.Fatal(err, line)
	}
	_, items, total, err := s.Read(b.ID, "token", 0, 12)
	if err != nil || total != 15 || len(items) != 12 {
		t.Fatal(err, total, len(items))
	}
	item := items[0]
	item.Markdown = "revised"
	saved, err := s.Put(b, item)
	if err != nil || saved.Summary != "revised" {
		t.Fatal(err)
	}
	if _, err = s.Put(b, item); err == nil {
		t.Fatal("stale edit")
	}
	b, _, _, _ = s.Read(b.ID, "", 0, 0)
	if err = s.Delete(b, saved.ID); err != nil {
		t.Fatal(err)
	}
	b, _, total, _ = s.Read(b.ID, "", 0, 0)
	if total != 14 || s.Delete(b, "") != nil {
		t.Fatal("delete book")
	}
	if books, err := s.Books(); err != nil || len(books) != 1 || books[0].ID != other.ID {
		t.Fatal(err)
	}
	if _, _, _, err = s.Read("../config", "", 0, 1); err == nil {
		t.Fatal("bad id")
	}
}

func TestReadingOrderAndSections(t *testing.T) {
	s := New(t.TempDir())
	b, err := s.SaveBook("", "Transformers", "Learn attention")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		title := string(rune('A' + i))
		_, err = s.Put(b, Note{Title: title, Summary: title, Markdown: title, Continuation: i != 1})
		if err != nil {
			t.Fatal(err)
		}
		b, _, _, _ = s.Read(b.ID, "", 0, 0)
	}
	_, first, _, _ := s.Read(b.ID, "", 0, 12)
	_, last, _, _ := s.Read(b.ID, "", 12, 12)
	if first[0].Continuation || first[0].Title != "A" || last[0].Title != "M" || !last[0].Continuation || last[2].Title != "O" {
		t.Fatal(first, last)
	}
	history, err := s.Context(b, "example")
	if err != nil || !strings.HasPrefix(history[0], "Current section: B | Latest entry: O") {
		t.Fatal(history, err)
	}
	if err = s.Delete(b, first[1].ID); err != nil {
		t.Fatal(err)
	}
	_, items, _, _ := s.Read(b.ID, "", 0, 3)
	if items[1].Continuation || !items[2].Continuation {
		t.Fatal(items)
	}
}

func TestNarration(t *testing.T) {
	store := New(t.TempDir())
	b, _ := store.SaveBook("", "Test", "Learn")
	for i := 0; i < 15; i++ {
		_, err := store.Put(b, Note{Title: "Topic", Markdown: string(rune('A' + i)), Continuation: true})
		if err != nil {
			t.Fatal(err)
		}
		b, _, _, _ = store.Read(b.ID, "", 0, 0)
	}
	next, err := store.Narration(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		want := string(rune('A' + i))
		if i == 0 {
			want = "Topic.\n" + want
		}
		if text, err := next(); err != nil || text != want {
			t.Fatal(text, err)
		}
	}
	if _, err = next(); err != io.EOF {
		t.Fatal(err)
	}
}
