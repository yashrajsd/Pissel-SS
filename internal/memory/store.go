package memory

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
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

type Entry struct {
	ID   string
	At   time.Time
	Text string
}
type Store struct {
	mu        sync.Mutex
	dir       string
	index     map[string]Entry
	vectors   map[string][]passage
	lexical   map[string]string
	persisted map[string]bool
	wake      chan struct{}
	pins      map[string]bool
}

func New(dir string) *Store { return &Store{dir: dir, wake: make(chan struct{}, 1)} }
func (s *Store) enabled() bool {
	if s.dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(s.dir, "enabled"))
	return err == nil
}
func (s *Store) Enabled() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.enabled() }
func (s *Store) Enable(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return errors.New("local storage unavailable")
	}
	marker := filepath.Join(s.dir, "enabled")
	if on {
		if err := os.MkdirAll(s.dir, 0700); err != nil {
			return err
		}
		if err := os.WriteFile(marker, nil, 0600); err != nil {
			return err
		}
		select {
		case s.wake <- struct{}{}:
		default:
		}
		return nil
	}
	if !s.enabled() {
		return nil
	}
	return os.Remove(marker)
}
func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".psm") }
func (s *Store) Save(at time.Time, text string, img image.Image) error {
	if !s.Enabled() || img == nil {
		return nil
	}
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&b, img); err != nil {
		return err
	}
	picture, err := transform(b.Bytes(), true)
	if err != nil {
		return err
	}
	id := sha256.Sum256([]byte(at.UTC().Format(time.RFC3339Nano)))
	e := Entry{hex.EncodeToString(id[:16]), at, text}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	meta, err := transform(raw, true)
	if err != nil {
		return err
	}
	if len(meta) > 16<<20 {
		return errors.New("text too large")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled() {
		return nil
	}
	f, err := os.CreateTemp(s.dir, "*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = binary.Write(f, binary.LittleEndian, uint32(len(meta)))
	if err == nil {
		_, err = f.Write(meta)
	}
	if err == nil {
		_, err = f.Write(picture)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), s.path(e.ID)); err != nil {
		return err
	}
	if s.index != nil {
		s.index[e.ID] = e
		delete(s.vectors, e.ID)
		delete(s.persisted, e.ID)
		delete(s.lexical, e.ID)
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}
func readMeta(f *os.File) (Entry, error) {
	var e Entry
	var n uint32
	if binary.Read(f, binary.LittleEndian, &n) != nil || n == 0 || n > 16<<20 {
		return e, errors.New("bad metadata")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(f, data); err != nil {
		return e, err
	}
	raw, err := transform(data, false)
	if err != nil {
		return e, err
	}
	err = json.Unmarshal(raw, &e)
	return e, err
}
func valid(id string) bool { _, err := hex.DecodeString(id); return len(id) == 32 && err == nil }
func (s *Store) Image(id string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" || !valid(id) {
		return nil, os.ErrNotExist
	}
	f, err := os.Open(s.path(id))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	e, err := readMeta(f)
	if err != nil || e.ID != id {
		return nil, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, 129<<20))
	if err != nil {
		return nil, err
	}
	return transform(data, false)
}
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" || !valid(id) {
		return os.ErrInvalid
	}
	if err := s.dropVectors(id); err != nil {
		return err
	}
	if err := os.Remove(s.path(id)); err != nil {
		return err
	}
	// A stale pin is harmless and can be cleaned up on the next clear.
	_ = s.forgetPin(id)
	delete(s.index, id)
	delete(s.lexical, id)
	return nil
}
func (s *Store) load() error {
	if s.index != nil {
		return nil
	}
	if s.dir == "" {
		return os.ErrInvalid
	}
	files, err := os.ReadDir(s.dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	s.index = map[string]Entry{}
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".psm")
		if !ok || !valid(id) || !file.Type().IsRegular() {
			continue
		}
		f, err := os.Open(s.path(id))
		if err != nil {
			continue
		}
		e, err := readMeta(f)
		f.Close()
		if err == nil && e.ID == id {
			s.index[id] = e
		}
	}
	return nil
}

func terms(q string) []string {
	return strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

type Hit struct {
	Entry
	Score   int
	Snippet string
	Pinned  bool
}

func (s *Store) Search(q, id string, ask bool, offset int, pinnedOnly ...bool) ([]Hit, int, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, 0, 0, err
	}
	pinErr := s.loadPins()
	if pinErr != nil && len(pinnedOnly) > 0 && pinnedOnly[0] {
		return nil, 0, 0, pinErr
	}
	q = strings.ToLower(strings.TrimSpace(q))
	words := terms(q)
	if ask {
		for i, word := range words {
			switch word {
			case "installation", "installed", "installing":
				words[i] = "install"
			case "errors":
				words[i] = "error"
			case "commands":
				words[i] = "command"
			}
		}
	}
	now := time.Now()
	day := ""
	if id == "" {
		switch {
		case strings.Contains(" "+strings.Join(words, " ")+" ", " yesterday "):
			day = now.AddDate(0, 0, -1).Format(time.DateOnly)
		case strings.Contains(" "+strings.Join(words, " ")+" ", " today "):
			day = now.Format(time.DateOnly)
		default:
			for n := 1; n <= 7; n++ {
				d := now.AddDate(0, 0, -n)
				if strings.Contains(q, "last "+strings.ToLower(d.Weekday().String())) {
					day = d.Format(time.DateOnly)
					break
				}
			}
		}
	}
	ignore := " the what where when was did do i my me how is are can show find in of on to a an for that this and it screenshot screenshots capture captures last from about tell please "
	keys := make([]string, 0, len(words))
	semantic := make([]string, 0, len(words))
	for _, word := range words {
		if strings.Contains(ignore, " "+word+" ") {
			if !ask && day == "" {
				keys = append(keys, word)
			}
			continue
		}
		keys = append(keys, word)
		if word != "today" && word != "yesterday" && !(day != "" && strings.Contains(q, "last "+word)) {
			semantic = append(semantic, word)
		}
	}
	var query vector
	if len(strings.Join(semantic, " ")) >= 3 {
		query = embed(strings.Join(semantic, " "))
		if query != (vector{}) && id == "" {
			s.syncVectors(0)
		}
	}
	hits := []Hit{}
	if s.lexical == nil {
		s.lexical = make(map[string]string)
	}
	hasVector := query != (vector{})
	for _, e := range s.index {
		if len(pinnedOnly) > 0 && pinnedOnly[0] && !s.pins[e.ID] {
			continue
		}
		if id != "" && e.ID != id {
			continue
		}
		if day != "" && e.At.Local().Format(time.DateOnly) != day {
			continue
		}
		hay := s.lexical[e.ID]
		if q != "" && hay == "" {
			hay = strings.ToLower(e.Text + " " + e.At.Local().Format("Monday 02 January 2006 2006-01-02"))
			s.lexical[e.ID] = hay
		}
		matched, pos := 0, -1
		for _, word := range keys {
			if day != "" && (word == "today" || word == "yesterday") {
				matched++
				continue
			}
			if at := strings.Index(hay, word); at >= 0 {
				matched++
				if pos < 0 || pos >= len(e.Text) {
					pos = at
				}
			}
		}
		exact := q != "" && strings.Contains(hay, q)
		if exact {
			pos = strings.Index(hay, q)
		}
		var similarity float32
		best := 0
		if hasVector {
			rows := s.vectors[e.ID]
			if id != "" {
				rows = passages(e.Text)
			}
			for i := range rows {
				if x := dot(&query, &rows[i].Vec); x > similarity {
					similarity = x
					best = int(rows[i].Start)
				}
			}
		}
		// Keep precise matches ahead of paraphrases. Short queries and codes
		// without a usable vector still work through the lexical path.
		full := matched > 0 && matched == len(keys)
		if id == "" && q != "" && !exact && !full && similarity < 0.34 && !(ask && (matched > 0 || len(keys) == 0)) {
			continue
		}
		// Reward coverage and nearby terms while capping repeated OCR words.
		proximity := 0
		if matched > 1 {
			for _, word := range keys {
				if strings.Contains(hay, word) && best < len(e.Text) && strings.Contains(strings.ToLower(e.Text[best:min(len(e.Text), best+240)]), word) {
					proximity += 30
				}
			}
		}
		score := int(similarity*1000) + matched*300/max(1, len(keys)) + proximity
		if exact {
			score += 1400
		} else if full {
			score += 650
		}
		if !exact && similarity >= 0.34 && (!full || pos < 0 || pos >= len(e.Text)) {
			pos = best
		}
		start := max(0, min(len(e.Text), pos)-120)
		for start > 0 && start < len(e.Text) && !utf8.RuneStart(e.Text[start]) {
			start--
		}
		end := min(len(e.Text), start+3600)
		for end < len(e.Text) && !utf8.RuneStart(e.Text[end]) {
			end--
		}
		snippet := e.Text[start:end]
		hits = append(hits, Hit{Entry: e, Score: score, Snippet: snippet, Pinned: s.pins[e.ID]})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].At.After(hits[j].At)
	})
	limit := 30
	if ask {
		limit = 5
	}
	offset = min(len(hits), max(0, offset))
	return hits[offset:min(len(hits), offset+limit)], len(hits), len(s.index), nil
}

func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return os.ErrInvalid
	}
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	if err := s.dropVectors(""); err != nil {
		return err
	}
	s.vectors = nil
	s.persisted = nil
	s.lexical = nil
	s.index = nil
	if err := os.Remove(s.pinsPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	s.pins = nil
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".psm")
		if ok && valid(id) && f.Type().IsRegular() {
			if err = os.Remove(s.path(id)); err != nil {
				return err
			}
		}
	}
	return nil
}
