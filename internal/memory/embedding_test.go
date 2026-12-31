package memory

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestHybridSearch(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI storage")
	}
	dir := t.TempDir()
	s := New(dir)
	if err := s.Enable(true); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	docs := []string{
		"401 Unauthorized: invalid JWT token. Refresh expired credentials.",
		"npm install react-dom --save",
		"Invoice total: $41.99 paid by credit card",
		strings.Repeat("Meeting times and dates. ", 200) + "A delicious spaghetti recipe with tomato sauce and garlic",
		"The physician prescribed medicine to the patient",
		"Your flight departs at 6pm from terminal 3",
	}
	for i, d := range docs {
		if err := s.Save(now.AddDate(0, 0, -i), d, img); err != nil {
			t.Fatal(err)
		}
	}
	check := func(q string, ask bool, want string) string {
		t.Helper()
		hits, _, _, err := s.Search(q, "", ask, 0)
		if err != nil || len(hits) == 0 || !strings.Contains(hits[0].Snippet, want) {
			t.Fatalf("search %q failed: %v (%d results)", q, err, len(hits))
		}
		return hits[0].ID
	}
	check("authentication issue", false, "JWT")
	check("How did I fix that authentication issue?", true, "JWT")
	check("install", false, "npm")
	check("yesterday", false, "npm")
	check("plane ticket", false, "flight")
	check("doctor treatment", false, "physician")
	check("pasta dinner", false, "spaghetti")
	data, err := os.ReadFile(s.vectorPath())
	if err != nil || bytes.Contains(data, []byte("JWT")) {
		t.Fatal("missing or exposed database", err)
	}
	s = New(dir)
	id := check("cost of purchase", false, "Invoice")
	if err := s.Delete(id); err != nil {
		t.Fatal(err)
	}
	s = New(dir)
	if hits, _, _, _ := s.Search("cost of purchase", "", false, 0); len(hits) > 0 {
		t.Fatal("deleted result")
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.vectorPath()); !os.IsNotExist(err) {
		t.Fatal("cache retained")
	}
}

func BenchmarkWarmSearch(b *testing.B) {
	s := New(b.TempDir())
	s.index = map[string]Entry{}
	s.vectors = map[string][]passage{}
	s.persisted = map[string]bool{}
	for i := 0; i < 10000; i++ {
		id := fmt.Sprint(i)
		text := "Workshop schedule and meeting notes " + id
		s.index[id] = Entry{id, time.Now(), text}
		s.vectors[id] = passages(text)
		s.persisted[id] = true
	}
	s.Search("project planning", "", false, 0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Search("project planning", "", false, 0)
	}
}
