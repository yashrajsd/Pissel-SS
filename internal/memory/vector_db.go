package memory

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"os"
	"path/filepath"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Version covers model, quantization, tokenizer and passage layout.
var bucket = []byte("potion-8m-int8-v1")

func (s *Store) vectorPath() string { return filepath.Join(s.dir, "vectors.db") }

// No process-wide handles. Bulk updates use one transaction. OCR text is
// authoritative, so a missing or unreadable cache never blocks search.
func (s *Store) vectorTx(fn func(*bolt.Bucket) error) error {
	db, err := bolt.Open(s.vectorPath(), 0600, &bolt.Options{Timeout: 150 * time.Millisecond})
	if err != nil {
		return err
	}
	defer db.Close()
	return db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(bucket)
		if err != nil {
			return err
		}
		return fn(b)
	})
}

func readVectors(raw []byte, hash [32]byte, text string) ([]passage, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	data, err := transform(raw, false)
	const size = 4 + 4*dims
	if err != nil || len(data) < 32 || !bytes.Equal(data[:32], hash[:]) || (len(data)-32)%size != 0 {
		return nil, false
	}
	rows := make([]passage, (len(data)-32)/size)
	if _, err = binary.Decode(data[32:], binary.LittleEndian, rows); err != nil {
		return nil, false
	}
	for _, r := range rows {
		if int(r.Start) >= len(text) {
			return nil, false
		}
	}
	return rows, true
}

// Hydrate once, and only for a real text query. The in-memory flat index
// performs exact cosine search over normalized vectors without external RPC.
func (s *Store) syncVectors(limit int) (more bool) {
	if s.vectors == nil {
		s.vectors = make(map[string][]passage)
	}
	if s.persisted == nil {
		s.persisted = make(map[string]bool)
	}
	if len(s.persisted) == len(s.index) {
		return false
	}
	pending := make(map[string][]passage)
	count := 0
	err := s.vectorTx(func(b *bolt.Bucket) error {
		for id, e := range s.index {
			if s.persisted[id] {
				continue
			}
			if limit > 0 && count >= limit {
				break
			}
			count++
			hash := sha256.Sum256([]byte(e.Text))
			key := []byte(id)
			if rows, ok := readVectors(b.Get(key), hash, e.Text); ok {
				pending[id] = rows
				continue
			}
			rows := passages(e.Text)
			pending[id] = rows
			buf, err := binary.Append(hash[:], binary.LittleEndian, rows)
			if err != nil {
				return err
			}
			encrypted, err := transform(buf, true)
			if err != nil {
				return err
			}
			if err = b.Put(key, encrypted); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		// A failed transaction rolls back every write. Keep computed vectors
		// usable for this session, and retry persistence on the next sync.
		for id, rows := range pending {
			s.vectors[id] = rows
		}
		if limit == 0 {
			for id, e := range s.index {
				if _, ok := s.vectors[id]; !ok {
					s.vectors[id] = passages(e.Text)
				}
			}
		}
		return false
	}
	for id, rows := range pending {
		s.vectors[id] = rows
		s.persisted[id] = true
	}
	return len(s.persisted) < len(s.index)
}
func (s *Store) dropVectors(id string) error {
	delete(s.vectors, id)
	delete(s.persisted, id)
	if _, err := os.Stat(s.vectorPath()); os.IsNotExist(err) {
		return nil
	}
	if id != "" {
		if err := s.vectorTx(func(b *bolt.Bucket) error { return b.Delete([]byte(id)) }); err == nil {
			return nil
		}
	}
	return os.Remove(s.vectorPath())
}
