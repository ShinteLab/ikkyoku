package guide

// ウィンドウの位置・サイズの**永続化**（app-window.json の読み書き・既定値・画面内へのクランプの計算）。
// 2026-12-06 に _cmd/ikkyoku/window.go から移した（追跡と、画面を引く clampToScreen はあちらに残っている）。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// UnsetPosition はウィンドウ位置が未保存であることを表すセンチネル値。
// マルチモニタでは左/上にモニタがあると座標が負になりうるため、0 や負値では
// 「未設定」を判定できない(wails3 skill window-state.md)。
const UnsetPosition = -32000

const (
	// 枠ウィンドウ。盤に重ねる道具なので小さめ。
	DefaultFrameWidth  = 480
	DefaultFrameHeight = 420
	MinFrameWidth      = 240
	MinFrameHeight     = 200

	// メイン画面。撮った画像・認識結果・設定を並べるアプリ本体の画面なので広く取る。
	DefaultMainWidth  = 720
	DefaultMainHeight = 520
	MinMainWidth      = 360
	MinMainHeight     = 280

	// 評価値グラフの窓（切り離したとき。2026-09-08）。**横に長いほうが読める**
	// ——150 手を横軸に並べる面なので、正方形に近い形にすると点が潰れる。
	DefaultGraphWidth  = 720
	DefaultGraphHeight = 260
	MinGraphWidth      = 320
	MinGraphHeight     = 140
	// これより小さい評価値グラフの窓は「小さすぎる」として、出す代わりにドックへ戻す
	// （2026-12-08。`GraphTooSmall`）。既定の 2/3 ほど —— 下限（上の Min）は OS が
	// リサイズで守るので、縮んだ窓はたいてい下限に張り付いて出てくる。下限ちょうどで
	// 判定すると、その窓を拾えない。
	SmallGraphWidth  = 480
	SmallGraphHeight = 180

	// 候補手の窓（切り離したとき。2026-09-08）。**縦に長いほうが読める**
	// ——エンジンのカードが縦に積まれる面なので、横に広げても余るだけ。
	DefaultSideWidth  = 420
	DefaultSideHeight = 720
	MinSideWidth      = 300
	MinSideHeight     = 240

	// 手順の窓（切り離したとき。2026-09-12）。**候補手の窓と同じ既定にしてある**
	// ——どちらも縦に積まれる面で、片方だけ別の形で出てくる理由が無い。
	// ⚠️ **下限は候補手より低くてよい**（連続解析のボタン 1 行と手順のリストだけ）。
	DefaultMovesWidth  = 420
	DefaultMovesHeight = 720
	MinMovesWidth      = 260
	MinMovesHeight     = 200

	maxReasonableSize = 4000
)

// WindowState は永続化するウィンドウ状態の全体。
//
// `ikkyoku/config` の Config(config.json)とはあえて分けてある。
// ウィンドウ状態は GUI アプリ固有の関心事なので、アプリ全体の設定とは別のファイルに閉じる
// （2026-12-06 に `_cmd/ikkyoku/window.go` からここへ移した。Wails は使っていない）。
//
// 以前は枠ウィンドウ 1 枚ぶんをフラットな JSON で持っていた。互換は取っていない。
// 枠に高さ toolbarHeightPx のツールバーが増えたことで、同じウィンドウサイズでも
// 撮れる領域が変わっており、**旧い座標をそのまま復元しても位置合わせはやり直しになる**ため。
type WindowState struct {
	Frame Window `json:"frame"`
	Main  Window `json:"main"`
	// Side は切り離した**候補手の面**の窓（2026-09-08）。⚠️ **Graph とは別** ——
	// 片方だけ切り離す使い方が普通なので、位置も別に覚える。
	Side Window `json:"side"`
	// Moves は切り離した**手順の面**の窓（2026-09-12）。⚠️ **Side とも別** ——
	// 同上（候補手だけ／手順だけを外に出す使い方のどちらもある）。
	Moves Window `json:"moves"`
	// Graph は切り離した評価値グラフの窓（2026-09-08）。
	//
	// ⚠️ **「切り離しているか」はここには無い**（`config.json` の
	// `evalGraphDetached`）。ここが持つのは**位置と大きさだけ** —— 窓の座標は
	// GUI 固有の関心事だが、画面の組み方は設定なので、置き場所を分けてある。
	Graph Window `json:"graph"`
}

func DefaultWindowState() WindowState {
	return WindowState{
		Frame: Window{X: UnsetPosition, Y: UnsetPosition, Width: DefaultFrameWidth, Height: DefaultFrameHeight},
		Main:  Window{X: UnsetPosition, Y: UnsetPosition, Width: DefaultMainWidth, Height: DefaultMainHeight},
		Graph: Window{X: UnsetPosition, Y: UnsetPosition, Width: DefaultGraphWidth, Height: DefaultGraphHeight},
		Side:  Window{X: UnsetPosition, Y: UnsetPosition, Width: DefaultSideWidth, Height: DefaultSideHeight},
		Moves: Window{X: UnsetPosition, Y: UnsetPosition, Width: DefaultMovesWidth, Height: DefaultMovesHeight},
	}
}

// windowStatePath は os.UserConfigDir()/ikkyoku/app-window.json を返す。
func windowStatePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("ikkyoku: 設定ディレクトリの取得に失敗しました: %w", err)
	}
	return filepath.Join(dir, "ikkyoku", "app-window.json"), nil
}

// LoadWindowState はウィンドウ状態を読み込む。ファイルが無い・壊れている場合は
// エラーを無視して既定値を返す(初回起動やファイル破損でアプリが起動できなくなるのを避ける)。
func LoadWindowState() WindowState {
	path, err := windowStatePath()
	if err != nil {
		return DefaultWindowState()
	}
	return loadWindowStateFrom(path)
}

// loadWindowStateFrom は LoadWindowState の読む場所を引数で受けるもの（テスト用に分けた）。
func loadWindowStateFrom(path string) WindowState {
	def := DefaultWindowState()
	b, err := os.ReadFile(path)
	if err != nil {
		return def
	}
	var st WindowState
	if err := json.Unmarshal(b, &st); err != nil {
		return def
	}
	// ⚠️ **下限（Min）より小さい保存値も既定に倒す**（2026-12-08。0 以下だけを見ていた）。
	// OS は人の操作では下限より小さくさせないので、下限を割った値は壊れた記録 ——
	// 最小化中の窓は Windows が「-32000 の位置に 160×28」という仮の矩形を返し、
	// それが記録されると**次の起動でタイトルバーだけの窓**が出る（`geometryTracker.record`）。
	// ⚠️ **古い app-window.json には graph / side / moves が無い**（0 で読まれる）ので、
	// これで既定に倒れる。倒さないと**大きさ 0 の窓**が出る。
	// ⚠️ **枠だけは 0 以下しか見ない。** 保存する高さは下の帯のぶんを引いてある
	// （`saveWindowState` の `frameFooterPx`）ので、下限ちょうどの枠は下限を割って保存される。
	// 既定に倒すと**中継に合わせた位置ごと失う**。
	st.Frame = orDefault(st.Frame, def.Frame, 1, 1)
	st.Main = orDefault(st.Main, def.Main, MinMainWidth, MinMainHeight)
	st.Graph = orDefault(st.Graph, def.Graph, MinGraphWidth, MinGraphHeight)
	st.Side = orDefault(st.Side, def.Side, MinSideWidth, MinSideHeight)
	st.Moves = orDefault(st.Moves, def.Moves, MinMovesWidth, MinMovesHeight)
	return st
}

func SaveWindowState(st WindowState) error {
	path, err := windowStatePath()
	if err != nil {
		return err
	}
	return saveWindowStateTo(path, st)
}

// saveWindowStateTo は SaveWindowState の書く場所を引数で受けるもの（テスト用に分けた）。
func saveWindowStateTo(path string, st WindowState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("ikkyoku: 設定ディレクトリの作成に失敗しました: %w", err)
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("ikkyoku: ウィンドウ状態のエンコードに失敗しました: %w", err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return fmt.Errorf("ikkyoku: ウィンドウ状態の書き込みに失敗しました: %w", err)
	}
	return nil
}

// orDefault は、保存値の幅か高さが下限を割っていれば既定を返す（位置も既定に戻す ——
// 壊れた記録の位置は最小化の仮の位置でありうる）。
func orDefault(w, def Window, minW, minH int) Window {
	if w.Width < minW || w.Height < minH {
		return def
	}
	return w
}

// GraphTooSmall は、切り離した評価値グラフの窓が**読めないほど小さい**かを返す（2026-12-08）。
// w, h は窓の大きさ（DIP。`WebviewWindow.Size()` の値）。どちらか一方でも下回れば小さい
// —— グラフは横に 150 手を並べ、縦に評価値の幅を取るので、片方が潰れても読めない。
//
// 起動のあと評価値グラフの窓が小さく出ることがあった（条件は分かっていない）。元の大きさを
// 取り戻すより、**小さければドックに戻して見せる**ことにした（ユーザーの判断）。
func GraphTooSmall(w, h int) bool {
	return w < SmallGraphWidth || h < SmallGraphHeight
}

// SafeFallback は Run() 前(スクリーン情報が使えない段階)での簡易な安全策。
// 保存値が異常でも極端なサイズで開かないようにするだけで、マルチモニタのクランプはしない
// (それは Run() 後の clampToScreen が担当する。wails3 skill window-state.md)。
func SafeFallback(state Window, defW, defH int) (w, h int) {
	w, h = state.Width, state.Height
	if w <= 0 || w > maxReasonableSize {
		w = defW
	}
	if h <= 0 || h > maxReasonableSize {
		h = defH
	}
	return w, h
}

// ClampToArea は clampToScreen（_cmd/ikkyoku/window.go）の計算だけを抜き出したもの。
// area はウィンドウの中心に最も近い画面の作業領域（`application.Screen.WorkArea` を Window に詰め替えたもの）。
// 保存位置が存在しないモニタ・解像度変更後などでウィンドウが画面外に飛ぶのを防ぐ。
func ClampToArea(state Window, defW, defH int, area Window) (x, y, w, h int) {
	w, h = SafeFallback(state, defW, defH)
	x, y = state.X, state.Y

	if w > area.Width {
		w = area.Width
	}
	if h > area.Height {
		h = area.Height
	}
	if x < area.X {
		x = area.X
	}
	if y < area.Y {
		y = area.Y
	}
	if x+w > area.X+area.Width {
		x = area.X + area.Width - w
	}
	if y+h > area.Y+area.Height {
		y = area.Y + area.Height - h
	}
	return x, y, w, h
}
