package memory

import (
	"context"
	bolt "go.etcd.io/bbolt"
	"image"
	"testing"
	"time"
)

func TestIndexRecoversAfterDatabaseLock(t *testing.T) {
	s := New(t.TempDir())
	if err := s.Enable(true); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(time.Now(), "401 invalid authentication token", image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	db, err := bolt.Open(s.vectorPath(), 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	err = s.load()
	if err == nil {
		s.syncVectors(0)
	}
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := s.IndexStatus(); n != 0 {
		t.Fatal("failed transaction marked persisted")
	}
	hits, _, _, err := s.Search("authentication issue", "", true, 0)
	if err != nil || len(hits) == 0 {
		t.Fatal("search unavailable while locked", err)
	}
	db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.StartIndex(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if n, total := s.IndexStatus(); n == 1 && total == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("index did not recover")
}

func TestIndexPersistsAndDeletes(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if err := s.Enable(true); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(time.Now(), "A physician prescribed medicine", image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.StartIndex(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if n, total := s.IndexStatus(); n == 1 && total == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background index timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
	reopened := New(dir)
	hits, _, _, err := reopened.Search("doctor treatment", "", true, 0)
	if err != nil || len(hits) != 1 {
		t.Fatal("reopen", err)
	}
	if err = reopened.Delete(hits[0].ID); err != nil {
		t.Fatal(err)
	}
	if hits, _, _, err = reopened.Search("doctor treatment", "", true, 0); err != nil || len(hits) != 0 {
		t.Fatal("deleted result", err)
	}
}
