package memory

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func (s *Store) pinsPath() string { return filepath.Join(s.dir, "pins.dat") }

// loadPins is called under the store lock. A damaged preferences file must
// never prevent access to the underlying screenshot archive.
func (s *Store) loadPins() error {
	if s.pins != nil {
		return nil
	}
	pins := map[string]bool{}
	raw, err := os.ReadFile(s.pinsPath())
	if os.IsNotExist(err) {
		s.pins = pins
		return nil
	}
	if err != nil {
		return err
	}
	plain, err := transform(raw, false)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(plain, &pins); err != nil || pins == nil {
		return errors.New("cannot read pinned memories")
	}
	s.pins = pins
	return nil
}

func (s *Store) writePins(pins map[string]bool) error {
	raw, err := json.Marshal(pins)
	if err != nil {
		return err
	}
	sealed, err := transform(raw, true)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, "pins-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(sealed)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), s.pinsPath()); err != nil {
		return err
	}
	s.pins = pins
	return nil
}

// Pin changes only the encrypted preference index. The archive stays intact.
func (s *Store) Pin(id string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" || !valid(id) {
		return os.ErrInvalid
	}
	if err := s.load(); err != nil {
		return err
	}
	if _, ok := s.index[id]; !ok {
		return os.ErrNotExist
	}
	if err := s.loadPins(); err != nil {
		return err
	}
	next := make(map[string]bool, len(s.pins)+1)
	for key, value := range s.pins {
		next[key] = value
	}
	if on {
		next[id] = true
	} else {
		delete(next, id)
	}
	return s.writePins(next)
}

// Remove stale pins after a successful archive deletion.
func (s *Store) forgetPin(id string) error {
	if err := s.loadPins(); err != nil {
		return err
	}
	if !s.pins[id] {
		return nil
	}
	next := make(map[string]bool, len(s.pins))
	for key, value := range s.pins {
		if key != id {
			next[key] = value
		}
	}
	return s.writePins(next)
}
