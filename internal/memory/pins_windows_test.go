package memory

import (
	"bytes"
	"image"
	"os"
	"testing"
	"time"
)

func TestPinnedMemory(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if err := s.Enable(true); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i, text := range []string{"JWT authentication error", "Invoice payment receipt"} {
		if err := s.Save(time.Now().Add(time.Duration(i)*time.Second), text, img); err != nil {
			t.Fatal(err)
		}
	}
	hits, _, _, err := s.Search("JWT", "", false, 0)
	if err != nil || len(hits) == 0 {
		t.Fatal(err)
	}
	id := hits[0].ID
	if err = s.Pin(id, true); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.pinsPath())
	if err != nil || bytes.Contains(raw, []byte(id)) {
		t.Fatal("pins not encrypted", err)
	}
	reopened := New(dir)
	hits, n, _, err := reopened.Search("", "", false, 0, true)
	if err != nil || n != 1 || len(hits) != 1 || !hits[0].Pinned || hits[0].ID != id {
		t.Fatal("pin did not persist", err)
	}
	if err = reopened.Pin(id, false); err != nil {
		t.Fatal(err)
	}
	hits, n, _, err = reopened.Search("", "", true, 0, true)
	if err != nil || n != 0 || len(hits) != 0 {
		t.Fatal("unpin failed", err)
	}
	if err = reopened.Pin(id, true); err != nil {
		t.Fatal(err)
	}
	if err = reopened.Delete(id); err != nil {
		t.Fatal(err)
	}
	hits, n, _, err = New(dir).Search("", "", false, 0, true)
	if err != nil || n != 0 {
		t.Fatal("deleted pin retained", err)
	}
	if err = reopened.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(reopened.pinsPath()); !os.IsNotExist(err) {
		t.Fatal("pin file retained")
	}
}
