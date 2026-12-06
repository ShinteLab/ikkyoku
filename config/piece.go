package config

// 駒の字（`PieceFontEntry`）・駒と盤の色・玉と王の書き分け。
// 2026-12-06 に config.go から分けた。

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// PieceFontEntry は登録した駒フォント 1 つ。
//
// **持っているのは「元フォントのどれを使うか」だけ。** 焼いた TTF は
// 持たない（起動のたびに焼き直す。`piecefont` のパッケージコメント）。
type PieceFontEntry struct {
	// ID は一覧の中でこの登録を指す識別子。
	//
	// ⚠️ **パスを鍵にしないこと。** TTC は 1 ファイルに複数の書体が入っており
	// （`msmincho.ttc` の MS 明朝と MS P明朝）、パスだけでは指せない。
	// **CSS の family 名もこの ID から作る**（`PieceFontFamily`）。
	ID string `json:"id"`

	// Name は表示名。**空なら元フォントの名前**（`Source`）。
	//
	// ⚠️ **既定の名前を value に入れないこと**（エンジンの `Name` と同じ）。
	// 入れると、登録し直しても名前が追従しなくなる。
	Name string `json:"name,omitempty"`

	// Path / Index は元フォントの場所と、その中の書体番号。
	Path  string `json:"path"`
	Index int    `json:"index,omitempty"`

	// Source は登録したときの書体名。
	//
	// **フォントが消えた・入れ替わったときに「何だったか」が残る**ようにしてある。
	// ⚠️ **これを表示の正としないこと** —— 今そこにある書体の名前は読み直せば分かる。
	Source string `json:"source,omitempty"`
}

// DisplayName は画面に出す名前を返す。
//
// ⚠️ **「空なら元フォントの名前」の解決はここ 1 か所。**
// フロントにも呼び出し側にも書かないこと（`EngineEntry.DisplayName` と同じ）。
func (e PieceFontEntry) DisplayName() string {
	if n := strings.TrimSpace(e.Name); n != "" {
		return n
	}
	if s := strings.TrimSpace(e.Source); s != "" {
		return s
	}
	return filepath.Base(e.Path)
}

// BuiltinPieceFontName は同梱の駒フォントの表示名（`PieceFont` が空のとき）。
const BuiltinPieceFontName = "同梱（Noto Serif JP）"

// 王を玉で書くかの選択肢。
//
// ⚠️ **値は `<shogi-board>` の `gyoku` 属性に合わせてある**（SFEN の手番トークン）。
// **勝手に別の語彙にしないこと** —— そのまま属性に渡せるのが要点で、
// 変換表を挟むと片方だけ直したときに黙って食い違う。
const (
	// GyokuNone は王のまま（属性を付けない）。**既定。**
	GyokuNone = ""
	// GyokuBlack は先手だけ玉。
	GyokuBlack = "black"
	// GyokuWhite は後手だけ玉。
	GyokuWhite = "white"
	// GyokuBoth は先後とも玉。
	GyokuBoth = "both"
)

// 駒の字の色と濃さの既定。
//
// **`core/web` の `--shogi-piece-color` の既定と同じ値**（`shogi-board.js`）。
// ⚠️ **向こうが変わったらここも直すこと**（`CELL` / `MARGIN` と同じ約束）。
const (
	DefaultPieceColor   = "#1a1a1a"
	DefaultPieceOpacity = 1.0
	// MinPieceOpacity は薄くできる下限。**0 まで許さない**のは、
	// **駒が消えて盤が壊れたようにしか見えない**から（戻し方も分からなくなる）。
	MinPieceOpacity = 0.2
)

// 盤・線・駒台の色の既定（2026-10-02）。
//
// **盤と線は `core/web` の `--shogi-board-color` / `--shogi-line-color` の既定と
// 同じ値**（`shogi-board.js`）。⚠️ **向こうが変わったらここも直すこと。**
// 駒台は ikkyoku が自分で描くもの（`css/editor.css` の `.hand-zone.is-readonly`）。
const (
	DefaultBoardColor = "#f3c877"
	DefaultLineColor  = "#5a3b1a"
	DefaultStandColor = "#7a5530"
)

// ColorOr は設定の色を正規化して返す（**読めない値・空は既定**）。
func ColorOr(v, def string) string {
	if c := NormalizePieceColor(v); c != "" {
		return c
	}
	return def
}

// PieceInk は駒の字の色を、**画面にそのまま当てられる 1 つの値**にして返す。
//
// ⚠️ **色と濃さを別々に渡さないこと。** `<shogi-board>` の中は SVG なので
// `fill-opacity` でも足りるが、**ikkyoku は HTML でも駒を描く**（駒台のチップ・
// 掴んだ駒の絵）。そちらで濃さを別に当てると element の `opacity` になり、
// **駒の背景（木地）ごと透ける。** alpha 込みの色なら両方で同じものが使える。
//
// ⚠️ **既定値の解決もここ 1 か所**（呼び出し側にもフロントにも書かない）。
func PieceInk(color string, opacity float64) string {
	r, g, b, ok := parseHexColor(color)
	if !ok {
		r, g, b, _ = parseHexColor(DefaultPieceColor)
	}
	a := NormalizePieceOpacity(opacity)
	if a >= 1 {
		// そのままの濃さなら 16 進で返す（設定ファイルにも画面にも読みやすい）。
		return fmt.Sprintf("#%02x%02x%02x", r, g, b)
	}
	return fmt.Sprintf("rgba(%d, %d, %d, %s)", r, g, b,
		strconv.FormatFloat(a, 'f', -1, 64))
}

// NormalizePieceOpacity は濃さを正規化する（**0 は「未設定」＝既定**）。
//
// ⚠️ **範囲外を弾かずに丸めること。** 設定ファイルは手で編集する前提でもあり、
// **打ち間違いで駒が消えるより、読める濃さに丸めるほうがまし**（設計原則3）。
func NormalizePieceOpacity(v float64) float64 {
	if v <= 0 {
		return DefaultPieceOpacity
	}
	if v < MinPieceOpacity {
		return MinPieceOpacity
	}
	if v > 1 {
		return 1
	}
	return v
}

// NormalizePieceColor は色を正規化する（**読めない値は空＝既定**）。
func NormalizePieceColor(v string) string {
	r, g, b, ok := parseHexColor(v)
	if !ok {
		return ""
	}
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

// parseHexColor は `#rrggbb` を読む（`#rgb` も受ける）。
func parseHexColor(s string) (r, g, b int, ok bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return 0, 0, 0, false
	}
	h := s[1:]
	if len(h) == 3 {
		// #rgb → #rrggbb（<input type="color"> は出さないが、手で書けてしまう）
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(v>>16) & 0xff, int(v>>8) & 0xff, int(v) & 0xff, true
}

// GyokuOption は「王/玉」の選択肢 1 つ（画面に出す）。
type GyokuOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// GyokuOptions は選べる書き方の一覧。
//
// ⚠️ **フロントにこの表を書かないこと**（`EngineColors` と同じ）。
// 値と文言を 2 か所に持つと、増やしたときに片方だけ古くなる。
var GyokuOptions = []GyokuOption{
	{Value: GyokuNone, Label: "どちらも王"},
	{Value: GyokuWhite, Label: "後手だけ玉"},
	{Value: GyokuBlack, Label: "先手だけ玉"},
	{Value: GyokuBoth, Label: "どちらも玉"},
}

// NormalizeGyoku は設定の値を正規化する（**知らない値は「王のまま」**）。
//
// ⚠️ **`<shogi-board>` の属性とは既定が違う**（あちらは知らない値なら両方）。
// 属性は付いている時点で「玉を使う」と言っているが、こちらは**使うかどうかも
// 含めて表す欄**なので、読めない値を「玉を使う」に倒すと、
// **設定ファイルの打ち間違いで盤の字が勝手に変わる。**
func NormalizeGyoku(v string) string {
	switch v {
	case GyokuBlack, GyokuWhite, GyokuBoth:
		return v
	default:
		return GyokuNone
	}
}

// GyokuFor は片側について、その駒を玉で書くかを返す。
//
// ⚠️ **この判定を呼び出し側に書かないこと。** 盤（`<shogi-board>` の属性）と
// ikkyoku が自分で描く駒（駒台・掴んだ駒の絵）で**別々に書くと食い違う**
// —— しかも「盤は玉なのに掴むと王」という、見ないと分からない壊れ方をする。
func GyokuFor(v string, black bool) bool {
	switch NormalizeGyoku(v) {
	case GyokuBoth:
		return true
	case GyokuBlack:
		return black
	case GyokuWhite:
		return !black
	default:
		return false
	}
}

// PieceFontFamily は登録 1 つ分の CSS の family 名を返す。
//
// ⚠️ **登録ごとに違う名前であること。** 同じ名前で複数登録すると、どれが当たるかが
// ブラウザ任せになって切り替えが効かなくなる（`core/web/README.md`）。
// ⚠️ **同梱の `ShogiSFEN` とも必ず違うこと** —— 同名で上書き登録すると、
// **同梱に戻せなくなる。**
func PieceFontFamily(id string) string { return "ShogiUser-" + id }

// PieceFontList は登録済みの駒フォント一覧を返す。
//
// ⚠️ **エンジンと違って、空のときに既定を差し込まない。**
// あちらは「登録が無いと解析できない」ので同梱を 1 つ返すが、駒の字は
// **登録が無くても同梱で描ける**（`PieceFont` が空 ＝ 同梱）。
func (c Config) PieceFontList() []PieceFontEntry {
	out := make([]PieceFontEntry, len(c.PieceFonts))
	copy(out, c.PieceFonts)
	return out
}

// CurrentPieceFont は今使っている登録を返す（同梱なら ok=false）。
//
// ⚠️ **消えた登録を指したままでも同梱に落ちるだけにすること**（エラーにしない）。
// 設定ファイルは手で編集する前提でもあるので、**指し先が無いだけで盤が
// 描けなくなるのは行き過ぎ。**
func (c Config) CurrentPieceFont() (PieceFontEntry, bool) {
	if c.PieceFont == "" {
		return PieceFontEntry{}, false
	}
	for _, e := range c.PieceFonts {
		if e.ID == c.PieceFont {
			return e, true
		}
	}
	return PieceFontEntry{}, false
}

// NextPieceFontID は既存の一覧とぶつからない ID を作る。
func NextPieceFontID(fonts []PieceFontEntry) string {
	used := make(map[string]bool, len(fonts))
	for _, f := range fonts {
		used[f.ID] = true
	}
	for i := 1; ; i++ {
		id := fmt.Sprintf("font-%d", i)
		if !used[id] {
			return id
		}
	}
}
