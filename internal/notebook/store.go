// Package notebook stores local study material. Only titles and compact
// summaries participate in retrieval. Markdown stays in separate files.
package notebook

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type Book struct {
	ID, Title, Goal string
	Updated         time.Time
	Count           int
}
type Note struct {
	Inline                       bool `json:",omitempty"` // Heading already lives inside the editable Markdown.
	Formatted                    bool `json:",omitempty"`
	LocalOnly                    bool `json:",omitempty"`
	Continuation                 bool
	First                        bool `json:",omitempty"`
	ID, Title, Summary, Markdown string
	Created                      time.Time
}
type index struct {
	Book
	Notes []Note
}
type Store struct {
	mu  sync.Mutex
	dir string
}

func New(dir string) *Store                  { return &Store{dir: dir} }
func ID() string                             { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func valid(id string) bool                   { _, err := hex.DecodeString(id); return len(id) == 32 && err == nil }
func (s *Store) path(id string) string       { return filepath.Join(s.dir, id+".json") }
func (s *Store) body(book, id string) string { return filepath.Join(s.dir, book+"-"+id+".md") }
func (s *Store) load(id string) (index, error) {
	var b index
	if !valid(id) {
		return b, errors.New("choose a notebook")
	}
	data, err := os.ReadFile(s.path(id))
	if err != nil || json.Unmarshal(data, &b) != nil || b.ID != id {
		return b, errors.New("could not open notebook")
	}
	for _, n := range b.Notes {
		if !valid(n.ID) {
			return b, errors.New("invalid note index")
		}
	}
	return b, nil
}
func (s *Store) save(b *index) error {
	b.Updated = time.Now().UTC()
	b.Count = len(b.Notes)
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "index-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), s.path(b.ID))
}
func (s *Store) Books() ([]Book, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Book{}
	files, err := os.ReadDir(s.dir)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		b, err := s.load(strings.TrimSuffix(f.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		out = append(out, b.Book)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}
func (s *Store) SaveBook(id, title, goal string) (Book, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b index
	title, goal = strings.TrimSpace(title), strings.TrimSpace(goal)
	if title == "" || goal == "" || utf8.RuneCountInString(title) > 100 || utf8.RuneCountInString(goal) > 600 {
		return Book{}, errors.New("enter a title and learning goal (up to 600 characters)")
	}
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return Book{}, err
	}
	if id == "" {
		b.ID = ID()
	} else {
		var err error
		b, err = s.load(id)
		if err != nil {
			return Book{}, err
		}
	}
	b.Title, b.Goal = title, goal
	err := s.save(&b)
	return b.Book, err
}
func (s *Store) Read(id, q string, offset, limit int) (Book, []Note, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.load(id)
	if err != nil {
		return Book{}, nil, 0, err
	}
	out := []Note{}
	count := 0
	q = strings.ToLower(strings.TrimSpace(q))
	for i, n := range b.Notes {
		n.First = i == 0
		if q != "" && !strings.Contains(strings.ToLower(n.Title+" "+n.Summary), q) {
			continue
		}
		count++
		if count <= offset || len(out) >= limit {
			continue
		}
		data, err := os.ReadFile(s.body(id, n.ID))
		if err != nil {
			return Book{}, nil, 0, err
		}
		n.Markdown = string(data)
		out = append(out, n)
	}
	return b.Book, out, count, nil
}

// A changed notebook invalidates in-flight AI output. Never silently append
// under a different learning goal or overwrite another user's edit.
func (s *Store) Put(book Book, n Note) (Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.load(book.ID)
	if err != nil {
		return Note{}, err
	}
	if !b.Updated.Equal(book.Updated) {
		return Note{}, errors.New("notebook changed, refresh and try again")
	}
	n.Title = strings.TrimSpace(n.Title)
	n.Markdown = strings.TrimSpace(n.Markdown)
	if n.Title == "" || n.Markdown == "" || utf8.RuneCountInString(n.Title) > 150 || len(n.Markdown) > 64000 {
		return Note{}, errors.New("check note title and text length")
	}
	at := len(b.Notes)
	old := n.ID
	if old != "" {
		for i, item := range b.Notes {
			if item.ID == old {
				at = i
				n.Created = item.Created
				n.LocalOnly = item.LocalOnly
				break
			}
		}
		if at == len(b.Notes) {
			return Note{}, errors.New("note no longer exists")
		}
		n.Summary = strings.Join(strings.Fields(n.Markdown), " ")
	} else {
		n.Created = time.Now().UTC()
	}
	if at == 0 {
		n.Continuation = false
	}
	if r := []rune(n.Summary); len(r) > 360 {
		n.Summary = string(r[:360])
	}
	n.ID = ID()
	path := s.body(book.ID, n.ID)
	if err = os.WriteFile(path, []byte(n.Markdown), 0600); err != nil {
		return Note{}, err
	}
	meta := n
	meta.First = false
	meta.Markdown = ""
	if old == "" {
		b.Notes = append(b.Notes, meta)
	} else {
		b.Notes[at] = meta
	}
	if err = s.save(&b); err != nil {
		os.Remove(path)
		return Note{}, err
	}
	if old != "" {
		os.Remove(s.body(book.ID, old))
	}
	return n, nil
}
func (s *Store) Delete(book Book, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.load(book.ID)
	if err != nil {
		return err
	}
	if !b.Updated.Equal(book.Updated) {
		return errors.New("notebook changed, refresh first")
	}
	if id == "" {
		if err = os.Remove(s.path(book.ID)); err != nil {
			return err
		}
		for _, n := range b.Notes {
			if e := os.Remove(s.body(book.ID, n.ID)); e != nil {
				err = e
			}
		}
		return err
	}
	for i, n := range b.Notes {
		if n.ID == id {
			b.Notes = append(b.Notes[:i], b.Notes[i+1:]...)
			if !n.Continuation && i < len(b.Notes) {
				b.Notes[i].Continuation = false
			}
			if err = s.save(&b); err != nil {
				return err
			}
			return os.Remove(s.body(book.ID, id))
		}
	}
	return errors.New("note no longer exists")
}

func terms(s string) map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) >= 3 && !strings.Contains(" the and are for that this with from into have your not can ", " "+w+" ") {
			words[w] = true
		}
	}
	return words
}

// Context includes the latest two notes and up to six older matches.
// The model never receives the full note bodies or an unbounded transcript.
func (s *Store) Context(book Book, evidence string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.load(book.ID)
	if err != nil {
		return nil, err
	}
	if !book.Updated.Equal(b.Updated) {
		return nil, errors.New("notebook changed during analysis")
	}
	query := terms(evidence)
	type hit struct {
		score int
		text  string
	}
	var hits []hit
	recent := 0
	for i := len(b.Notes) - 1; i >= 0; i-- {
		n := b.Notes[i]
		if n.LocalOnly {
			continue
		}
		recent++
		line := n.Title + " — " + n.Summary
		score := 0
		if recent <= 2 {
			score = len(query) + 1
		} else {
			for w := range terms(line) {
				if query[w] {
					score++
				}
			}
		}
		if score == 0 {
			continue
		}
		at := sort.Search(len(hits), func(j int) bool { return hits[j].score < score })
		if at >= 8 {
			continue
		}
		hits = append(hits, hit{})
		copy(hits[at+1:], hits[at:])
		hits[at] = hit{score, line}
		hits = hits[:min(8, len(hits))]
	}
	out := []string{}
	for _, h := range hits {
		out = append(out, h.text)
	}
	// The most recent summary is ranked first. Include its section even
	// when the section began outside the bounded retrieval window.
	if len(out) > 0 {
		for i := len(b.Notes) - 1; i >= 0; i-- {
			if !b.Notes[i].LocalOnly && !b.Notes[i].Continuation {
				out[0] = "Current section: " + b.Notes[i].Title + " | Latest entry: " + out[0]
				break
			}
		}
	}
	return out, nil
}

// Narration snapshots the index, then reads a single body on demand. A
// concurrent edit replaces its body ID, so stop instead of mixing versions.
func (s *Store) Narration(id string) (func() (string, error), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.load(id)
	if err != nil {
		return nil, err
	}
	next := 0
	return func() (string, error) {
		if next >= len(b.Notes) {
			return "", io.EOF
		}
		n := b.Notes[next]
		next++
		data, err := os.ReadFile(s.body(id, n.ID))
		if err != nil {
			return "", errors.New("notebook changed or unavailable. Start reading again")
		}
		body := string(data)
		if !n.Continuation && !n.Inline {
			if line, _, _ := strings.Cut(body, "\n"); strings.TrimSpace(strings.TrimLeft(line, "#")) != n.Title {
				body = n.Title + ".\n" + body
			}
		}
		return body, nil
	}, nil
}
