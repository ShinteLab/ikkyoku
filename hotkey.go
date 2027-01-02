package ikkyoku

import (
	"fmt"
	"strings"
)

// DefaultHotkey は常駐モードの既定のグローバルホットキー。
const DefaultHotkey = "alt+s"

// ParseHotkey は "alt+s" のような "修飾キー+キー" 形式の文字列を確かめ、
// 修飾キーの名前（alt / ctrl / shift / super に揃える）とキー（大文字 1 文字）に分ける。
// 修飾キーは alt / ctrl / shift / win（大文字小文字を区別しない）、
// キーは A-Z・0-9 の 1 文字のみサポートする（必要になったら拡張する）。
//
// ⚠️ **OS のキーコードに変換しないこと**（2027-01-02）。以前は golang.design/x/hotkey の型で
// 返していたが、修飾キーの定数が OS ごとに違い（macOS に ModAlt が無い、など）、
// Windows 以外で組めなかった。登録は Wails が文字列のまま受け取るので、キーコードは要らない。
func ParseHotkey(s string) (mods []string, key string, err error) {
	parts := strings.Split(s, "+")
	if len(parts) < 2 {
		return nil, "", fmt.Errorf("ikkyoku: ホットキーの指定が不正です（例: alt+s）: %q", s)
	}

	for _, p := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "alt":
			mods = append(mods, "alt")
		case "ctrl", "control":
			mods = append(mods, "ctrl")
		case "shift":
			mods = append(mods, "shift")
		case "win", "super", "cmd":
			mods = append(mods, "super")
		default:
			return nil, "", fmt.Errorf("ikkyoku: 未知の修飾キーです: %q", p)
		}
	}

	key, err = parseKey(parts[len(parts)-1])
	if err != nil {
		return nil, "", err
	}
	return mods, key, nil
}

func parseKey(s string) (string, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != 1 {
		return "", fmt.Errorf("ikkyoku: キーは英数字 1 文字のみサポートしています: %q", s)
	}
	if c := s[0]; (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
		return s, nil
	}
	return "", fmt.Errorf("ikkyoku: 未知のキーです: %q", s)
}

// HotkeyAccelerator は "alt+s" 形式の文字列を、Wails の GlobalShortcut.Register が
// 期待するアクセラレータ表記に変換する（2026-12-06 に _cmd/ikkyoku/main.go から移した。
// 文字列の変換だけで、Wails には依存しない）。
//
// 実際のホットキー登録は Wails 標準の GlobalShortcut を使う。
// 理由: GlobalShortcut はウィンドウが非フォーカスでも確実に発火する経路として wails3 skill
// (tray-hotkey.md)で保証されており、二重にホットキー実装を持ち込むと同じキーの奪い合いや
// メッセージループの競合を招くリスクがある。「alt+s」のような文字列の妥当性検証・
// 既定値は ikkyoku.ParseHotkey / ikkyoku.DefaultHotkey だけが持つ。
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
