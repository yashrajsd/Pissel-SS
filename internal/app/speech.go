package app

import (
	"context"
	"errors"
	"github.com/yashrajsd/pissel/internal/speech"
	"strings"
)

func (s *Service) SpeechGPUAvailable() bool {
	return s.ocrMgr != nil && s.ocrMgr.Hardware().GPUCompatible && speech.GPUInstalled()
}
func (s *Service) SpeechOptions(language string) speech.Options {
	cfg := s.Config()
	o := speech.Options{Voice: cfg.SpeechVoice, Language: language}
	if cfg.SpeechGPU && s.SpeechGPUAvailable() {
		o.GPU = true
		o.Adapter = s.ocrMgr.Hardware().GPUIndex
		o.Fallback = func() {
			msg := "GPU speech unavailable. Continuing on CPU."
			s.notify("Read aloud", msg)
			s.Broadcast(ServiceEvent{Type: "speech_fallback", Payload: msg})
		}
	}
	return o
}
func (s *Service) SetSpeechGPU(enabled bool) error {
	if enabled && !s.SpeechGPUAvailable() {
		return errors.New("GPU voice pack or DirectX 12 adapter unavailable")
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	s.mu.Lock()
	next := s.cfg
	next.SpeechGPU = enabled
	if s.cfgPath != "" {
		if err := SaveConfig(s.cfgPath, next); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	s.cfg = next
	s.mu.Unlock()
	s.refreshSpeechGPU()
	s.Broadcast(ServiceEvent{Type: "speech_gpu", Payload: enabled})
	return nil
}

func (s *Service) WarmSpeech() {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	s.refreshSpeechGPU()
}

// Caller holds settingsMu. Never load the neural runtime on CPU-only startup.
func (s *Service) refreshSpeechGPU() {
	if s.speechWarmCancel != nil {
		s.speechWarmCancel()
		s.speechWarmCancel = nil
	}
	opt := s.SpeechOptions("")
	if !opt.GPU || opt.Voice != "" && !strings.HasPrefix(opt.Voice, "Kokoro ") {
		if !s.Speech.Status().Active {
			go speech.ReleaseGPU()
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.speechWarmCancel = cancel
	go func() {
		if err := speech.WarmGPU(ctx, opt.Adapter); err != nil && ctx.Err() == nil {
			s.Broadcast(ServiceEvent{Type: "speech_fallback", Payload: "GPU warm-up failed. Read aloud will retry and use CPU if needed."})
		}
	}()
}
