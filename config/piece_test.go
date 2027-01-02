package config

// piece.go のテスト。2026-12-06 に config_test.go から分けた。

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// 駒フォントの登録が往復すること。
//
// **端末のフォントから焼く駒の字**（`piecefont`）の設定。焼いた TTF は
// 持たないので、残るのは「元フォントのどれを使うか」だけ。
func TestConfigPieceFontRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := Config{
		PieceFonts: []PieceFontEntry{
			{ID: "font-1", Path: `C:\Windows\Fonts\msmincho.ttc`, Index: 1, Source: "ＭＳ Ｐ明朝"},
			{ID: "font-2", Name: "楷書", Path: `C:\Users\me\fonts\kaisho.ttf`},
		},
		PieceFont: "font-2",
	}
	if err := SaveConfig(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.PieceFonts, want.PieceFonts) {
		t.Errorf("PieceFonts = %+v, want %+v", got.PieceFonts, want.PieceFonts)
	}
	// ⚠️ **TTC の書体番号が落ちると、別の書体で焼く**（msmincho.ttc の
	// MS 明朝と MS P明朝が入れ替わる）。しかも画面では気づきにくい。
	if got.PieceFonts[0].Index != 1 {
		t.Errorf("書体番号が落ちた: %d", got.PieceFonts[0].Index)
	}
	if got.PieceFont != "font-2" {
		t.Errorf("選択が残っていない: %q", got.PieceFont)
	}
}

// 選択の解決。**空なら同梱**で、消えた登録を指していても同梱に落ちるだけ。
func TestCurrentPieceFont(t *testing.T) {
	c := Config{PieceFonts: []PieceFontEntry{{ID: "font-1", Path: "a.ttf"}}}

	if _, ok := c.CurrentPieceFont(); ok {
		t.Error("空なら同梱のはず")
	}
	c.PieceFont = "font-1"
	got, ok := c.CurrentPieceFont()
	if !ok || got.Path != "a.ttf" {
		t.Errorf("選択を引けない: %+v ok=%v", got, ok)
	}
	// ⚠️ **無い ID を指していてもエラーにしない**（設定ファイルは手で編集する
	// 前提でもある。指し先が無いだけで盤が描けなくなるのは行き過ぎ）。
	c.PieceFont = "font-9"
	if _, ok := c.CurrentPieceFont(); ok {
		t.Error("無い登録を指しているのに引けてしまった")
	}
}

// 表示名は「空なら元フォントの名前」。**この解決は 1 か所だけ。**
func TestPieceFontDisplayName(t *testing.T) {
	for _, tc := range []struct {
		name  string
		entry PieceFontEntry
		want  string
	}{
		{"付けた名前が優先", PieceFontEntry{Name: "楷書", Source: "玉ねぎ楷書"}, "楷書"},
		{"空なら元フォントの名前", PieceFontEntry{Source: "玉ねぎ楷書"}, "玉ねぎ楷書"},
		{"それも無ければファイル名", PieceFontEntry{Path: filepath.Join("fonts", "kaisho.ttf")}, "kaisho.ttf"},
		{"空白だけの名前は付けていない扱い", PieceFontEntry{Name: "  ", Source: "游明朝"}, "游明朝"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.entry.DisplayName(); got != tc.want {
				t.Errorf("DisplayName = %q, want %q", got, tc.want)
			}
		})
	}
}

// family 名は登録ごとに違い、**同梱の ShogiSFEN とも必ず違う**こと。
//
// ⚠️ **同名で上書き登録すると同梱に戻せなくなる**（どれが当たるかは
// ブラウザ任せになる）。
func TestPieceFontFamily(t *testing.T) {
	a, b := PieceFontFamily("font-1"), PieceFontFamily("font-2")
	if a == b {
		t.Errorf("登録が違うのに family が同じ: %q", a)
	}
	for _, f := range []string{a, b} {
		if f == "ShogiSFEN" || !strings.Contains(f, "font-") {
			t.Errorf("family が不適切: %q", f)
		}
	}
}

// ⚠️ **エンジンと違って、空のときに既定を差し込まないこと。**
// 登録が無くても同梱で描けるので、「登録が 1 つある」ように見せる理由が無い。
func TestPieceFontListStaysEmpty(t *testing.T) {
	if got := (Config{}).PieceFontList(); len(got) != 0 {
		t.Errorf("空の設定で %d 件返った", len(got))
	}
}

func TestNextPieceFontID(t *testing.T) {
	if got := NextPieceFontID(nil); got != "font-1" {
		t.Errorf("NextPieceFontID(nil) = %q", got)
	}
	fonts := []PieceFontEntry{{ID: "font-1"}, {ID: "font-3"}}
	if got := NextPieceFontID(fonts); got != "font-2" {
		t.Errorf("空いている番号を使っていない: %q", got)
	}
}

// 王/玉の解決。⚠️ **先後を分けられるのは玉だけ**（左馬は盤全体）。
func TestGyokuFor(t *testing.T) {
	for _, tc := range []struct {
		gyoku                string
		wantBlack, wantWhite bool
	}{
		{GyokuNone, false, false},
		{GyokuBlack, true, false},
		{GyokuWhite, false, true},
		{GyokuBoth, true, true},
		// ⚠️ **知らない値は「王のまま」。** `<shogi-board>` の属性は
		// 「知らない値なら両方」だが、あちらは属性が付いている時点で
		// 「玉を使う」と言っている。こちらは**使うかどうかも含めて表す欄**なので、
		// 打ち間違いで盤の字が勝手に変わってはいけない。
		{"gyoku", false, false},
		{"BLACK", false, false},
	} {
		t.Run(tc.gyoku, func(t *testing.T) {
			if got := GyokuFor(tc.gyoku, true); got != tc.wantBlack {
				t.Errorf("先手 = %v, want %v", got, tc.wantBlack)
			}
			if got := GyokuFor(tc.gyoku, false); got != tc.wantWhite {
				t.Errorf("後手 = %v, want %v", got, tc.wantWhite)
			}
		})
	}
}

// 選択肢の値は `<shogi-board>` の `gyoku` 属性の語彙そのままであること。
//
// ⚠️ **別の語彙にすると変換表を挟むことになり、片方だけ直したときに黙って食い違う。**
func TestGyokuOptions(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range GyokuOptions {
		if o.Label == "" {
			t.Errorf("%q に文言が無い", o.Value)
		}
		if seen[o.Value] {
			t.Errorf("値が重複している: %q", o.Value)
		}
		seen[o.Value] = true
		if got := NormalizeGyoku(o.Value); got != o.Value {
			t.Errorf("選択肢 %q が正規化で %q に変わる", o.Value, got)
		}
	}
	for _, v := range []string{GyokuNone, GyokuBlack, GyokuWhite, GyokuBoth} {
		if !seen[v] {
			t.Errorf("%q が選択肢に無い", v)
		}
	}
}

// 王/玉・左馬の設定が往復すること。
func TestConfigGyokuRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := SaveConfig(path, Config{Gyoku: GyokuWhite, HidariUma: true}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Gyoku != GyokuWhite || !got.HidariUma {
		t.Errorf("往復していない: gyoku=%q hidariUma=%v", got.Gyoku, got.HidariUma)
	}
}

// 駒の字の色。⚠️ **色と濃さは 1 つの値にまとめて返すこと** ——
// 別々に配ると、HTML で駒を描く側は element の opacity を使うことになり
// **駒の背景（木地）ごと透ける**。
func TestPieceInk(t *testing.T) {
	for _, tc := range []struct {
		name    string
		color   string
		opacity float64
		want    string
	}{
		// そのままの濃さなら 16 進のまま（設定ファイルにも画面にも読みやすい）。
		{"既定", "", 0, "#1a1a1a"},
		{"色だけ", "#3b2a1a", 0, "#3b2a1a"},
		{"薄くする", "#1a1a1a", 0.75, "rgba(26, 26, 26, 0.75)"},
		{"色と濃さ", "#804000", 0.5, "rgba(128, 64, 0, 0.5)"},
		{"大文字も読む", "#ABCDEF", 0, "#abcdef"},
		{"#rgb も読む", "#abc", 0, "#aabbcc"},
		// ⚠️ **読めない色は既定に戻す**（弾いて空を返さない。駒が消える）。
		{"読めない色", "まっくろ", 0, "#1a1a1a"},
		{"# が無い", "1a1a1a", 0, "#1a1a1a"},
		// ⚠️ **範囲外は丸める。** 0 まで許すと駒が消えて盤が壊れたようにしか
		// 見えず、戻し方も分からなくなる。
		{"薄すぎ", "#1a1a1a", 0.01, "rgba(26, 26, 26, 0.2)"},
		{"濃すぎ", "#1a1a1a", 5, "#1a1a1a"},
		{"負", "#1a1a1a", -1, "#1a1a1a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := PieceInk(tc.color, tc.opacity); got != tc.want {
				t.Errorf("PieceInk(%q, %v) = %q, want %q", tc.color, tc.opacity, got, tc.want)
			}
		})
	}
}

// 既定は core/web の `--shogi-piece-color` の既定と同じであること。
//
// ⚠️ **食い違うと、設定を触っていないのに駒の色が変わる**（ikkyoku が
// 変数を当てた瞬間に別の色になる）。**向こうを変えたらここも直す。**
func TestDefaultPieceColorMatchesWeb(t *testing.T) {
	if DefaultPieceColor != "#1a1a1a" {
		t.Errorf("core/web の既定と違う: %q", DefaultPieceColor)
	}
	if got := PieceInk("", 0); got != DefaultPieceColor {
		t.Errorf("既定の解決が %q になっている", got)
	}
}

// 駒の字の色と濃さが往復すること。
func TestConfigPieceInkRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := SaveConfig(path, Config{PieceColor: "#3b2a1a", PieceOpacity: 0.7}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.PieceColor != "#3b2a1a" || got.PieceOpacity != 0.7 {
		t.Errorf("往復していない: color=%q opacity=%v", got.PieceColor, got.PieceOpacity)
	}
}
