package ikkyoku

import (
	"fmt"
	"strings"

	"golang.design/x/hotkey"
)

// DefaultHotkey は常駐モードの既定のグローバルホットキー。
const DefaultHotkey = "alt+s"

// ParseHotkey は "alt+s" のような "修飾キー+キー" 形式の文字列を
// golang.design/x/hotkey の修飾子・キーコードに変換する。
// 修飾キーは alt / ctrl / shift / win（大文字小文字を区別しない）、
// キーは A-Z・0-9 の 1 文字のみサポートする（必要になったら拡張する）。
func ParseHotkey(s string) ([]hotkey.Modifier, hotkey.Key, error) {
	parts := strings.Split(s, "+")
	if len(parts) < 2 {
		return nil, 0, fmt.Errorf("ikkyoku: ホットキーの指定が不正です（例: alt+s）: %q", s)
	}

	var mods []hotkey.Modifier
	for _, p := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "alt":
			mods = append(mods, hotkey.ModAlt)
		case "ctrl", "control":
			mods = append(mods, hotkey.ModCtrl)
		case "shift":
			mods = append(mods, hotkey.ModShift)
		case "win", "super", "cmd":
			mods = append(mods, hotkey.ModWin)
		default:
			return nil, 0, fmt.Errorf("ikkyoku: 未知の修飾キーです: %q", p)
		}
	}

	key, err := parseKey(parts[len(parts)-1])
	if err != nil {
		return nil, 0, err
	}
	return mods, key, nil
}

func parseKey(s string) (hotkey.Key, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != 1 {
		return 0, fmt.Errorf("ikkyoku: キーは英数字 1 文字のみサポートしています: %q", s)
	}
	c := s[0]
	switch {
	case c >= 'A' && c <= 'Z':
		// golang.design/x/hotkey の Key 定数は仮想キーコード基準で
		// 'A'-'Z' と ASCII 値が一致する（hotkey.KeyA == 0x41 == 'A'）。
		return hotkey.Key(c), nil
	case c >= '0' && c <= '9':
		return hotkey.Key(c), nil
	default:
		return 0, fmt.Errorf("ikkyoku: 未知のキーです: %q", s)
	}
}

// HotkeyAccelerator は "alt+s" 形式の文字列を、Wails の GlobalShortcut.Register が
// 期待するアクセラレータ表記に変換する（2026-12-06 に _cmd/ikkyoku/main.go から移した。
// 文字列の変換だけで、Wails には依存しない）。
//
// 実際のホットキー登録は golang.design/x/hotkey ではなく Wails 標準の GlobalShortcut を使う。
// 理由: GlobalShortcut はウィンドウが非フォーカスでも確実に発火する経路として wails3 skill
// (tray-hotkey.md)で保証されており、二重にホットキー実装を持ち込むと同じキーの奪い合いや
// メッセージループの競合を招くリスクがある。一方で「alt+s」のような文字列の妥当性検証・
// 既定値の一元化は ikkyoku.ParseHotkey / ikkyoku.DefaultHotkey を単一のソースとして再利用し、
// CLI 版と GUI 版で「有効なホットキー文字列」の定義がずれないようにする。
//
// ikkyoku.ParseHotkey が受け付ける修飾キーのエイリアス(control/win/cmd 等)のうち、
// Wails の accelerator パーサ(pkg/application/keys.go の modifierMap)が直接は
// 受け付けない表記だけを変換する。大文字小文字は Wails 側が lower 化して吸収するので
// ここでは揃えない。
func HotkeyAccelerator(s string) (string, error) {
	if _, _, err := ParseHotkey(s); err != nil {
		return "", err
	}

	parts := strings.Split(s, "+")
	for i, p := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "control":
			parts[i] = "ctrl"
		case "win":
			parts[i] = "super"
		}
	}
	return strings.Join(parts, "+"), nil
}
