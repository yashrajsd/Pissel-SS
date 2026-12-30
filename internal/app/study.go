package app

import (
	"context"
	"errors"
	"image"
	"sync"
	"time"

	"github.com/yashrajsd/pissel/internal/ai"
	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/internal/notebook"
)

type StudyStatus struct {
	Active, Pending, Input string
	Busy, NewBook          bool
}
type studySession struct {
	sync.Mutex
	StudyStatus
	selection document.CaptureResult
	provider  ai.ExplainConfig
}

func (s *Service) StudyStatus() StudyStatus {
	s.study.Lock()
	defer s.study.Unlock()
	status := s.study.StudyStatus
	if s.Config().Explain != s.study.provider {
		status.Active = ""
	}
	return status
}

func (s *Service) PinBook(id string) error {
	s.study.Lock()
	defer s.study.Unlock()
	if s.study.Busy {
		return errors.New("finish the current note first")
	}
	if id != "" {
		if _, _, _, err := s.Books.Read(id, "", 0, 0); err != nil {
			return err
		}
	}
	s.study.provider = s.Config().Explain
	s.study.Active = id
	return nil
}

func (s *Service) DiscardStudy(token string) error {
	s.study.Lock()
	defer s.study.Unlock()
	if token == "" || s.study.Pending != token || s.study.Busy {
		return errors.New("capture expired or in progress")
	}
	s.study.Input = ""
	s.study.Pending = ""
	s.study.NewBook = false
	s.study.selection = document.CaptureResult{}
	return nil
}

func (s *Service) StudyPreview(token string) image.Image {
	s.study.Lock()
	defer s.study.Unlock()
	if token == "" || s.study.Pending != token {
		return nil
	}
	return s.study.selection.Image
}

func (s *Service) CaptureStudy(ctx context.Context, shortcut bool) error {
	if !s.captureMu.TryLock() {
		return errors.New("another capture is in progress")
	}
	status := s.StudyStatus()
	if status.Pending != "" || status.Busy {
		s.captureMu.Unlock()
		return errors.New("finish or discard the waiting screenshot in Notebooks")
	}
	res, err := s.capturer.CaptureInteractive(ctx)
	if err != nil {
		s.captureMu.Unlock()
		return err
	}
	cfg := s.Config()
	books, err := s.Books.Books()
	if err != nil {
		s.captureMu.Unlock()
		return err
	}
	mode, bookID, err := chooseNotebook(ctx, res, cfg, books, status.Active, shortcut)
	if err != nil {
		s.captureMu.Unlock()
		return err
	}
	if cfg.Explain != s.Config().Explain {
		s.captureMu.Unlock()
		return errors.New("AI settings changed. Capture again")
	}
	if bookID != "" && bookID != status.Active {
		if err := s.PinBook(bookID); err != nil {
			s.captureMu.Unlock()
			return err
		}
	}
	token := s.queueStudy(*res, mode, bookID == "")
	s.captureMu.Unlock()
	if bookID != "" {
		return s.GenerateStudy(ctx, bookID, token, "")
	}
	return nil
}

func (s *Service) GenerateStudy(ctx context.Context, id, token, requested string) error {
	s.study.Lock()
	if token == "" || s.study.Pending != token || s.study.Busy {
		s.study.Unlock()
		return errors.New("capture expired or already processing")
	}
	if s.study.Input == inputAsk {
		if requested != inputOCR && requested != inputImage {
			s.study.Unlock()
			return errors.New("choose text or image")
		}
		s.study.Input = requested
	}
	s.study.Busy = true
	selection := s.study.selection
	img := selection.Image
	mode := s.study.Input
	s.study.Unlock()
	defer func() {
		s.study.Lock()
		s.study.Busy = false
		s.study.Input = ""
		s.study.Pending = ""
		s.study.NewBook = false
		s.study.selection = document.CaptureResult{}
		s.study.Unlock()
	}()
	b, _, _, err := s.Books.Read(id, "", 0, 0)
	if err != nil {
		return err
	}
	settings := s.Config()
	cfg := settings.Explain
	if !cfg.Enabled {
		return errors.New("enable Screen Explain in Settings first")
	}
	key, err := ai.VisionKey(cfg.Provider)
	if err != nil {
		return err
	}
	var n notebook.Note
	switch mode {
	case inputOCR:
		text, readErr := s.reviewOCR(ctx, &selection, s.Config())
		if readErr != nil {
			return readErr
		}
		if cfg != s.Config().Explain {
			return errors.New("AI settings changed, capture again")
		}
		n, err = cfg.StudyText(ctx, text, key, b, s.Books, settings.NoteMode)
	case inputImage:
		if s.Config().CaptureInput == inputOCR {
			return errors.New("input preference changed. Capture again to send text only")
		}
		n, err = cfg.Study(ctx, img, key, b, s.Books, settings.NoteMode)
	default:
		return errors.New("choose how to send your selection")
	}
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if cfg != s.Config().Explain {
		return errors.New("AI settings changed, capture again")
	}
	_, err = s.Books.Put(b, n)
	return err
}

func (s *Service) StudyFromHistory(id string) error {
	rec := s.FindCapture(id)
	if rec == nil || rec.Image == nil {
		return errors.New("capture no longer available")
	}
	if !s.captureMu.TryLock() {
		return errors.New("another capture is in progress")
	}
	defer s.captureMu.Unlock()
	if s.StudyStatus().Pending != "" {
		return errors.New("finish or discard the waiting screenshot in Notebooks")
	}
	mode := s.Config().CaptureInput
	if mode != inputOCR && mode != inputImage {
		mode = inputAsk
	}
	s.queueStudy(document.CaptureResult{Image: rec.Image, DPIScale: 1}, mode, false)
	return nil
}

func (s *Service) queueStudy(selection document.CaptureResult, mode string, newBook bool) string {
	token := notebook.ID()
	s.study.Lock()
	s.study.NewBook = newBook
	s.study.Pending = token
	s.study.Input = mode
	s.study.selection = selection
	s.study.Unlock()

	time.AfterFunc(10*time.Minute, func() {
		if s.DiscardStudy(token) == nil {
			s.Broadcast(ServiceEvent{Type: "study_expired"})
		}
	})
	return token
}

// SetNoteMode changes only future notebook generations, even when auto-add is pinned.
func (s *Service) SetNoteMode(mode string) error {
	switch mode {
	case "learning", "developer", "summarizer":
	default:
		return errors.New("unknown note mode")
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	s.mu.Lock()
	next := s.cfg
	next.NoteMode = mode
	if s.cfgPath != "" {
		if err := SaveConfig(s.cfgPath, next); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	s.cfg = next
	s.mu.Unlock()
	s.Broadcast(ServiceEvent{Type: "note_mode", Payload: mode})
	return nil
}
