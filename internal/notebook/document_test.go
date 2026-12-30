package notebook

import "testing"

func TestDocumentAutosave(t *testing.T) {
	s := New(t.TempDir())
	b, err := s.SaveBook("", "Book", "Learn")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.SaveDocument(DocumentEdit{Book: b, Title: "Renamed", Parts: []Note{{Title: "Start", Markdown: "## Start", LocalOnly: true}, {Title: "Text", Markdown: "Body"}}})
	if err != nil {
		t.Fatal(err)
	}
	later, err := s.Put(r.Book, Note{Title: "Later", Markdown: "Later", Summary: "Later"})
	if err != nil {
		t.Fatal(err)
	}
	edit := DocumentEdit{Book: r.Book, Title: "Renamed", Base: r.IDs, Parts: []Note{{ID: r.IDs[0], Title: "New", Markdown: "## New"}, {ID: r.IDs[1]}}}
	rev, err := s.SaveDocument(edit)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveDocument(edit); err == nil {
		t.Fatal("stale edit accepted")
	}
	book, notes, _, err := s.Read(b.ID, "", 0, 10)
	if err != nil || len(notes) != 3 || book.Title != "Renamed" || !notes[0].LocalOnly || !notes[0].Inline || notes[0].Markdown != "## New" || notes[0].ID == r.IDs[0] || notes[1].ID != r.IDs[1] || notes[2].ID != later.ID {
		t.Fatalf("read after edit: %+v %v", notes, err)
	}
	cleared, err := s.SaveDocument(DocumentEdit{Book: book, Title: book.Title, Base: append(rev.IDs, later.ID)})
	if err != nil || cleared.Book.Count != 0 {
		t.Fatalf("clear: %+v %v", cleared, err)
	}
}
