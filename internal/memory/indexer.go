package memory

import (
	"context"
	"time"
)

// StartIndex warms the encrypted vector cache in small batches. OCR archives
// remain the source of truth, and search can still rebuild missing vectors.
// Call once for the lifetime of the desktop process.
func (s *Store) StartIndex(ctx context.Context) {
	go func() {
		retry := time.NewTicker(time.Minute)
		defer retry.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			s.mu.Lock()
			more := false
			if s.enabled() || s.index != nil {
				if err := s.load(); err == nil {
					more = s.syncVectors(32)
				}
			}
			s.mu.Unlock()
			if more {
				select {
				case <-ctx.Done():
					return
				case <-time.After(15 * time.Millisecond):
				}
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
			case <-retry.C:
			}
		}
	}()
}

// IndexStatus reports cache progress without opening the database.
func (s *Store) IndexStatus() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.persisted), len(s.index)
}
