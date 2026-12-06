package ikkyoku

import (
	"testing"

	"golang.design/x/hotkey"
)

func TestParseHotkey(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		wantMods []hotkey.Modifier
		wantKey  hotkey.Key
		wantErr  bool
	}{
		{"default", DefaultHotkey, []hotkey.Modifier{hotkey.ModAlt}, hotkey.KeyS, false},
		{"ctrl+shift", "ctrl+shift+A", []hotkey.Modifier{hotkey.ModCtrl, hotkey.ModShift}, hotkey.KeyA, false},
		{"case insensitive mod", "ALT+s", []hotkey.Modifier{hotkey.ModAlt}, hotkey.KeyS, false},
		{"digit key", "alt+1", []hotkey.Modifier{hotkey.ModAlt}, hotkey.Key('1'), false},
		{"no modifier", "s", nil, 0, true},
		{"unknown modifier", "foo+s", nil, 0, true},
		{"multi-char key", "alt+ss", nil, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mods, key, err := ParseHotkey(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseHotkey(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if key != tt.wantKey {
				t.Errorf("key = %v, want %v", key, tt.wantKey)
			}
			if len(mods) != len(tt.wantMods) {
				t.Fatalf("mods = %v, want %v", mods, tt.wantMods)
			}
			for i := range mods {
				if mods[i] != tt.wantMods[i] {
					t.Errorf("mods[%d] = %v, want %v", i, mods[i], tt.wantMods[i])
				}
			}
		})
	}
}

// TestHotkeyAccelerator は Wails のアクセラレータ表記への変換（control → ctrl・win → super）と、
// ParseHotkey が断る文字列はそのまま断ることの歯止め。
func TestHotkeyAccelerator(t *testing.T) {
	tests := []struct {
		in, want string
		wantErr  bool
	}{
		{DefaultHotkey, "alt+s", false},
		{"control+shift+a", "ctrl+shift+a", false},
		{"Win+1", "super+1", false},
		{"ALT+s", "ALT+s", false},
		{"cmd+s", "cmd+s", false},
		{"s", "", true},
		{"foo+s", "", true},
	}
	for _, tt := range tests {
		got, err := HotkeyAccelerator(tt.in)
		if (err != nil) != tt.wantErr {
			t.Fatalf("HotkeyAccelerator(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
		}
		if got != tt.want {
			t.Errorf("HotkeyAccelerator(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
