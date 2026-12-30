package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDialogPath は「取り消しはエラーではない」の歯止め（2026-11-15）。
// Wails v3.0.0 は Windows だけ取り消しを "cancelled by user" のエラーで返す。
// ⚠️ 取り消しは空文字・nil に揃えること・**ほかのエラーは握りつぶさないこと**。
func TestDialogPath(t *testing.T) {
	if p, err := dialogPath("", errors.New(dialogCancelledMsg)); p != "" || err != nil {
		t.Fatalf("取り消し: got (%q, %v), want (\"\", nil)", p, err)
	}
	if p, err := dialogPath(`C:\a.png`, nil); p != `C:\a.png` || err != nil {
		t.Fatalf("選んだ: got (%q, %v)", p, err)
	}
	other := errors.New("unable to open dialog")
	if _, err := dialogPath("", other); !errors.Is(err, other) {
		t.Fatalf("ほかのエラーは通すこと: got %v", err)
	}
}

// TestExistingDir は「無いフォルダからは開かない」の歯止め（2026-12-26）。
// Windows のファイルダイアログは無いフォルダを渡すと開かずにエラーを返す。
func TestExistingDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.png")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, in, want string }{
		{"ある", dir, dir},
		{"無い", filepath.Join(dir, "capture"), ""},
		{"ファイル", file, ""},
		{"空", "", ""},
	} {
		if got := existingDir(c.in); got != c.want {
			t.Errorf("%s: existingDir(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// TestSetDirectoryChecked は、ダイアログの開始フォルダが必ず `existingDir` を通ることを
// ソースで確かめる（ダイアログそのものはテストで開けないため）。
func TestSetDirectoryChecked(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(b), "\n")
		for i, l := range lines {
			if !strings.Contains(l, ".SetDirectory(") {
				continue
			}
			found++
			if i == 0 || !strings.Contains(lines[i-1], "existingDir(") {
				t.Errorf("%s:%d: SetDirectory の直前で existingDir を通していない", f, i+1)
			}
		}
	}
	if found == 0 {
		t.Error("SetDirectory が 1 つも見つからない（このテストが見る場所を直すこと）")
	}
}

// 開いている間は同じウィンドウの 2 つ目を止め、ほかのウィンドウと閉じたあとは止めない
func TestDialogGuard(t *testing.T) {
	var g dialogGuard

	end, ok := g.begin(1)
	if !ok {
		t.Fatal("begin(1) = false, want true")
	}
	if _, ok := g.begin(1); ok {
		t.Error("開いている間の begin(1) = true, want false")
	}
	end2, ok := g.begin(2)
	if !ok {
		t.Fatal("begin(2) = false, want true")
	}
	defer end2()

	end()
	if _, ok := g.begin(1); !ok {
		t.Error("閉じたあとの begin(1) = false, want true")
	}
}
