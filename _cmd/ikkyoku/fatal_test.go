package main

import (
	"strings"
	"testing"
)

// fatalMessage（2026-10-04）の歯止め。
//
//   - **WebView2 が原因なら名指しすること** —— 画面が 1 枚も出ない原因として一番ありそうで、
//     利用者が自分で直せる唯一のもの
//   - **panic のスタックトレースを箱に全部載せないこと**（頭だけ。全部はログ）
//   - **ログの場所を載せること**（次に開く場所。書けていなければ載せない）
func TestFatalMessage(t *testing.T) {
	m := fatalMessage("unable to initialise WebView2 for window \"ikkyoku\"", false, `C:\app`)
	if !strings.HasPrefix(m, "ikkyoku を起動できませんでした。") {
		t.Fatalf("書き出し: %q", m)
	}
	if !strings.Contains(m, "WebView2 ランタイム") || !strings.Contains(m, "ログ: C:\\app") {
		t.Fatalf("WebView2 の案内かログの場所が無い: %q", m)
	}

	m = fatalMessage(strings.Repeat("x", fatalReasonMax*3), true, "")
	if !strings.HasPrefix(m, "ikkyoku は動作を続けられなくなったため終了します。") {
		t.Fatalf("起動後の書き出し: %q", m)
	}
	if strings.Contains(m, "ログ:") || strings.Contains(m, "WebView2") {
		t.Fatalf("要らないものが載っている: %q", m)
	}
	if n := len([]rune(m)); n > fatalReasonMax+100 {
		t.Fatalf("長すぎる: %d 文字", n)
	}
}
