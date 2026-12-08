package main

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/ShinteLab/ikkyoku/guide"
	"github.com/ShinteLab/ikkyoku/log"
)

// ウィンドウの位置・サイズ。**追跡と永続化**の 2 つが入っている。
//
//	① 永続化 … app-window.json の読み書き・既定値・画面内へのクランプ
//	② 追跡   … 動くたびに記録しておく（終了時には読めないため）
//
// ⚠️ **`ikkyoku/config` の Config(config.json) とはあえて分けてある。**
// ルートパッケージに Wails 依存(`application` パッケージ)を持ち込まないための分離で、
// ウィンドウ状態は GUI アプリ固有の関心事なのでこちらに閉じる。
//
// ⚠️ **位置・サイズの型（`guide.Window`）は `ikkyoku/guide`。** 幾何の計算
// （自動フィット）と同じ型を使うためで、**JSON タグごとあちらにある**
// （保存形式はこの移動で変わっていない）。

// ---- ① 永続化 -------------------------------------------------------------

// ⚠️ **app-window.json の読み書き・既定値・サイズの下限・クランプの計算は `ikkyoku/guide`**
// （`guide/windowstate.go`。2026-12-06 に移した）。ここに残っているのは画面を引くぶんだけ。

const (
	// 初回にメイン画面を枠の外へ逃がすときの間隔。重なったまま撮ると
	// メイン画面ごとキャプチャに写り込む(画面の合成結果を撮るため、
	// z 順を変えても避けられない)。
	windowGap = 8
)

// clampToScreen は WindowRuntimeReady 時点(Run() 後)で呼ぶ。
// 保存位置が存在しないモニタ・解像度変更後などでウィンドウが画面外に飛ぶのを防ぐ。
// 計算は guide.ClampToArea。ここは中心に最も近い画面を引くだけ。
func clampToScreen(state guide.Window, defW, defH int) (x, y, w, h int) {
	w, h = guide.SafeFallback(state, defW, defH)
	x, y = state.X, state.Y

	cx, cy := x+w/2, y+h/2
	screen := application.ScreenNearestDipPoint(application.Point{X: cx, Y: cy})
	if screen == nil {
		return x, y, w, h
	}

	area := screen.WorkArea
	return guide.ClampToArea(state, defW, defH,
		guide.Window{X: area.X, Y: area.Y, Width: area.Width, Height: area.Height})
}

// ---- ② 追跡 ---------------------------------------------------------------

// geometryTracker はウィンドウの位置・サイズを、動くたびに記録しておくもの。
//
// **終了時に Position()/Size() を読む方式は使えない。** WindowClosing の時点では
// ウィンドウの破棄が進行しており、不正な値が返ることがある(wails3 skill
// window-state.md「WindowClosing 時に Position()/Size() が不正な値を返すことがある。
// 特に Frameless ウィンドウで発生しやすい」)。実際、終了時に読んだ座標が実測位置と
// 食い違うことをこのアプリでも確認している。
//
// スキルが挙げている回避策(フロントの✕から Go の Quit() を呼び、破棄前に読む)は、
// 自前の✕しか無い Frameless ウィンドウ向けのもの。**メイン画面はネイティブの
// タイトルバーを持ち、Alt+F4 や OS シャットダウンからも閉じられる**ため、
// 「閉じる操作を全部自前の経路に通す」ことができない。そこで、動いたときに
// 記録しておき、終了時にはその記録を保存する方式にしている。
type geometryTracker struct {
	name string

	mu    sync.Mutex
	state guide.Window
}

// newGeometryTracker は初期値(前回終了時に復元した値)で追跡を始める。
// 一度も動かさずに終了した場合は、この初期値がそのまま保存される。
func newGeometryTracker(name string, initial guide.Window) *geometryTracker {
	return &geometryTracker{name: name, state: initial}
}

// attach は移動・リサイズのイベントを購読して記録を更新する。
// 記録するだけでクローズを妨げないので、hook ではなく listener でよい。
func (t *geometryTracker) attach(win *application.WebviewWindow) {
	update := func(e *application.WindowEvent) { t.record(win) }
	win.OnWindowEvent(events.Common.WindowDidMove, update)
	win.OnWindowEvent(events.Common.WindowDidResize, update)
}

// record は今のウィンドウの位置・サイズを読んで記録する。
// 非表示のウィンドウや破棄途中のウィンドウでは不正な値が返りうるので、
// サイズが正の値のときだけ採用する(不正な値で上書きしない)。
//
// ⚠️ **最小化しているあいだは記録しないこと**（2026-12-08）。Windows は最小化した窓に
// 「-32000 の位置に 160×28」という仮の矩形を返し、最小化でもリサイズのイベントが来る。
// 記録すると、最小化したまま終了したときに**次の起動でタイトルバーだけの窓**が出る
// （読み込みの側でも下限を割った値は既定に倒している。`guide.loadWindowStateFrom`）。
func (t *geometryTracker) record(win *application.WebviewWindow) {
	if win.IsMinimised() {
		log.Debug("最小化しているのでウィンドウ位置の記録を見送りました", "window", t.name)
		return
	}
	x, y := win.Position()
	w, h := win.Size()
	if w <= 0 || h <= 0 {
		log.Debug("ウィンドウ位置の記録を見送りました", "window", t.name, "width", w, "height", h)
		return
	}
	t.mu.Lock()
	t.state = guide.Window{X: x, Y: y, Width: w, Height: h}
	t.mu.Unlock()
}

// snapshot は保存に使う最後の正常値を返す。
func (t *geometryTracker) snapshot() guide.Window {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}
