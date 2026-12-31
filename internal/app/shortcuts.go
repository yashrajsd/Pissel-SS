package app

import (
	"fmt"
	"strings"

	"github.com/yashrajsd/pissel/internal/capture"
)

type commandKey struct {
	name  string
	combo string
}

func (c Config) shortcuts() [6]commandKey {
	return [6]commandKey{
		{"Capture region", c.Hotkey},
		{"Screen Explain", c.ExplainHotkey},
		{"Debug error", c.DebugHotkey},
		{"Add study note", c.StudyHotkey},
		{"Smart Screen Translator", c.TranslateHotkey},
		{"Pissel Guide", c.GuideHotkey},
	}
}

// The virtual key and modifier bits form an ID below the Win32 0xC000
// application limit. Aliases and different modifier orders share an ID.
func (k commandKey) parse() (capture.Hotkey, uintptr, error) {
	h, err := capture.ParseHotkey(k.combo)
	if err != nil {
		return h, 0, fmt.Errorf("%s shortcut: %w", k.name, err)
	}
	return h, uintptr(0x1000 | ((h.Modifiers & 15) << 8) | h.VK), nil
}
func (c Config) ValidateShortcuts() error {
	seen := make(map[uintptr]string)
	for _, k := range c.shortcuts() {
		if strings.TrimSpace(k.combo) == "" {
			return fmt.Errorf("enter a shortcut for %s", k.name)
		}
		_, id, err := k.parse()
		if err != nil {
			return err
		}
		if other, ok := seen[id]; ok {
			return fmt.Errorf("%s and %s both use %s. Choose different shortcuts.", other, k.name, k.combo)
		}
		seen[id] = k.name
	}
	return nil
}
