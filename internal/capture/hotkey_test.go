package capture

import "testing"

func TestParseHotkey(t *testing.T) {
	cases := []struct {
		spec    string
		wantVK  uint32
		wantMod uint32
		wantErr bool
	}{
		{"Ctrl+Shift+X", 'X', ModControl | ModShift | ModNoRepeat, false},
		{"Alt+F9", 0x78, ModAlt | ModNoRepeat, false},
		{"Win+PrintScreen", 0x2C, ModWin | ModNoRepeat, false},
		{"", 0, 0, true},
		{"Ctrl+Shift", 0, 0, true},
		{"Ctrl+UnknownKey", 0, 0, true},
		{"Ctrl+A+B", 0, 0, true},
	}

	for _, tc := range cases {
		got, err := ParseHotkey(tc.spec)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseHotkey(%q) expected error, got %+v", tc.spec, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseHotkey(%q) unexpected error: %v", tc.spec, err)
			continue
		}
		if got.VK != tc.wantVK || got.Modifiers != tc.wantMod {
			t.Errorf("ParseHotkey(%q) = (vk=%#x, mod=%#x), want (vk=%#x, mod=%#x)",
				tc.spec, got.VK, got.Modifiers, tc.wantVK, tc.wantMod)
		}
	}
}
