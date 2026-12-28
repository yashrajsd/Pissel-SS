package capture

import (
	"fmt"
	"strings"
	"unicode"
)

// Win32 modifier flag constants (matching RegisterHotKey).
const (
	ModAlt      uint32 = 0x0001
	ModControl  uint32 = 0x0002
	ModShift    uint32 = 0x0004
	ModWin      uint32 = 0x0008
	ModNoRepeat uint32 = 0x4000
)

// Hotkey represents a parsed global shortcut combination.
type Hotkey struct {
	Raw       string
	Modifiers uint32
	VK        uint32
}

// ParseHotkey parses a shortcut string like "Ctrl+Shift+X" or "Alt+F9".
func ParseHotkey(spec string) (Hotkey, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return Hotkey{}, fmt.Errorf("hotkey specification is empty")
	}
	parts := strings.Split(trimmed, "+")
	var mods uint32
	var vk uint32
	hasKey := false

	for _, rawPart := range parts {
		p := strings.ToUpper(strings.TrimSpace(rawPart))
		if p == "" {
			return Hotkey{}, fmt.Errorf("invalid empty token in hotkey %q", spec)
		}
		switch p {
		case "CTRL", "CONTROL":
			mods |= ModControl
		case "SHIFT":
			mods |= ModShift
		case "ALT", "MENU":
			mods |= ModAlt
		case "WIN", "SUPER", "META":
			mods |= ModWin
		default:
			if hasKey {
				return Hotkey{}, fmt.Errorf("multiple non-modifier keys in hotkey %q", spec)
			}
			code, ok := parseVirtualKey(p)
			if !ok {
				return Hotkey{}, fmt.Errorf("unknown key %q in hotkey %q", rawPart, spec)
			}
			vk = code
			hasKey = true
		}
	}

	if !hasKey {
		return Hotkey{}, fmt.Errorf("hotkey %q has no primary key", spec)
	}
	return Hotkey{
		Raw:       trimmed,
		Modifiers: mods | ModNoRepeat,
		VK:        vk,
	}, nil
}

func parseVirtualKey(token string) (uint32, bool) {
	if len(token) == 1 {
		r := rune(token[0])
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return uint32(unicode.ToUpper(r)), true
		}
	}
	if strings.HasPrefix(token, "F") && len(token) >= 2 && len(token) <= 3 {
		var n int
		for _, c := range token[1:] {
			if c < '0' || c > '9' {
				n = -1
				break
			}
			n = n*10 + int(c-'0')
		}
		if n >= 1 && n <= 24 {
			return uint32(0x70 + (n - 1)), true // VK_F1..VK_F24
		}
	}
	switch token {
	case "SPACE":
		return 0x20, true
	case "PRINTSCREEN", "PRTSC", "SNAPSHOT":
		return 0x2C, true
	case "INSERT", "INS":
		return 0x2D, true
	case "DELETE", "DEL":
		return 0x2E, true
	case "ENTER", "RETURN":
		return 0x0D, true
	case "TAB":
		return 0x09, true
	}
	return 0, false
}
