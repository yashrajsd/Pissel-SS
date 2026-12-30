package memory

import (
	"bytes"
	"image"
	"os"
	"testing"
	"time"
)

func TestPrivateArchive(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	at := time.Now()
	save := func() {
		t.Helper()
		if err := s.Save(at, "secret npm install sample", img); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if files, _ := os.ReadDir(dir); len(files) > 0 {
		t.Fatal("not opt in")
	}
	if err := s.Enable(true); err != nil {
		t.Fatal(err)
	}
	save()
	save()
	s = New(dir)
	hits, n, _, err := s.Search("install npm", "", false, 0)
	if err != nil || n != 1 || !s.Enabled() {
		t.Fatal(n, err)
	}
	if _, n, _, err := s.Search("What was my installation command?", "", true, 0); err != nil || n != 1 {
		t.Fatal("question retrieval failed")
	}
	id := hits[0].ID
	raw, _ := os.ReadFile(s.path(id))
	if bytes.Contains(raw, []byte("secret")) || bytes.Contains(raw, []byte("PNG\r\n")) {
		t.Fatal("plaintext")
	}
	if data, err := s.Image(id); err != nil || !bytes.HasPrefix(data, []byte("\x89PNG")) {
		t.Fatal(err)
	}
	if err := s.Enable(false); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Second)
	save()
	if err := s.Delete(id); err != nil {
		t.Fatal(err)
	}
	if _, _, n, _ := New(dir).Search("", "", false, 0); n != 0 {
		t.Fatal("pause or deletion failed")
	}
	if s.Delete("../enabled") == nil {
		t.Fatal("invalid id")
	}
}
