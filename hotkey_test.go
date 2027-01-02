package ikkyoku

import "testing"

func TestParseHotkey(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		wantMods []string
		wantKey  string
		wantErr  bool
	}{
		{"default", DefaultHotkey, []string{"alt"}, "S", false},
		{"ctrl+shift", "ctrl+shift+A", []string{"ctrl", "shift"}, "A", false},
		{"case insensitive mod", "ALT+s", []string{"alt"}, "S", false},
		{"digit key", "alt+1", []string{"alt"}, "1", false},
		{"aliases", "control+win+a", []string{"ctrl", "super"}, "A", false},
		{"no modifier", "s", nil, "", true},
		{"unknown modifier", "foo+s", nil, "", true},
		{"symbol key", "alt+!", nil, "", true},
		{"multi-char key", "alt+ss", nil, "", true},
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
