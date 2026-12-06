package main

// ウィンドウ 5 枚の生成（`appWindows`・`newAppWindows`・`new*Window`・`applyPosition`）。
// 2026-12-06 に _cmd/ikkyoku/main.go から分けた。

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ShinteLab/ikkyoku/guide"
)

// appWindows はウィンドウ 5 枚と、その位置・サイズの追跡をまとめたもの
// （枠 / メイン画面 / 評価値グラフ / 候補手 / 手順。2026-09-12 に手順を分けた）。
type appWindows struct {
	// frame は枠ウィンドウ。**キャプチャ領域はこのウィンドウのクライアント矩形そのもの。**
	frame *application.WebviewWindow
	// main はメイン画面。閉じるとアプリが終了する。
	main *application.WebviewWindow
	// graph は切り離した評価値グラフの窓（2026-09-08）。**閉じてもアプリは
	// 終わらない**（ドックに戻るだけ）。⚠️ **枠と違って破棄せず隠す**のも同じ。
	graph *application.WebviewWindow
	// side は切り離した**候補手の面**の窓（2026-09-08）。扱いは graph と同じ。
	side *application.WebviewWindow
	// moves は切り離した**手順の面**の窓（2026-09-12）。扱いは side と同じ。
	// ⚠️ **side と 1 つにまとめないこと** —— 片方だけ外に出す使い方が普通。
	moves *application.WebviewWindow

	frameGeom *geometryTracker
	mainGeom  *geometryTracker
	graphGeom *geometryTracker
	sideGeom  *geometryTracker
	movesGeom *geometryTracker

	// frameFooterMu は枠の下の帯の高さ（`frameFooterPx`）と、**それに合わせたウィンドウの伸び縮み**を守る。
	//
	// ⚠️ **撮る範囲の算出（`captureRegion`）も同じロックで読むこと。** 伸ばしたのに帯の高さが
	// 古いまま読まれると、**帯の文字とガイド枠の線が撮った画像に写り込む**（追従は裏で回り続けている）。
	frameFooterMu sync.Mutex
	// frameFooterPx は枠の下の帯の高さ(CSS px。0 なら帯は無い)。ウィンドウはそのぶん下へ伸びている。
	// ⚠️ **保存する枠の高さからは引くこと**（`saveWindowState`）。引かないと、帯を出したまま終了したとき
	// 次の起動で撮る範囲が帯のぶん広がる。
	frameFooterPx int

	// mainHasSavedPos は前回終了時の位置を復元したか。復元しているなら初回表示で
	// 枠の外へ動かさない(ユーザーが決めた位置を上書きしないため)。
	mainHasSavedPos bool
}

// newAppWindows はウィンドウ 5 枚を作り、位置と大きさの追跡を付ける。
func newAppWindows(app *application.App, state guide.WindowState) *appWindows {
	frame := newFrameWindow(app, state.Frame)
	main, mainHasSavedPos := newMainWindow(app, state.Main)
	graph := newGraphWindow(app, state.Graph)
	side := newSideWindow(app, state.Side)
	moves := newMovesWindow(app, state.Moves)

	wins := &appWindows{
		frame:           frame,
		main:            main,
		graph:           graph,
		side:            side,
		moves:           moves,
		frameGeom:       newGeometryTracker("frame", state.Frame),
		mainGeom:        newGeometryTracker("main", state.Main),
		graphGeom:       newGeometryTracker("graph", state.Graph),
		sideGeom:        newGeometryTracker("side", state.Side),
		movesGeom:       newGeometryTracker("moves", state.Moves),
		mainHasSavedPos: mainHasSavedPos,
	}
	wins.frameGeom.attach(frame)
	wins.mainGeom.attach(main)
	wins.graphGeom.attach(graph)
	wins.sideGeom.attach(side)
	wins.movesGeom.attach(moves)
	return wins
}

// newFrameWindow は盤に重ねる Frameless の透過ウィンドウを作る。
//
// ⚠️ **常に隠した状態で作る**(2026-08-10)。枠は「撮るときだけ使う道具」なので、
// タイトルバーの「枠を表示」を押すまで出さない。出すのは 2 経路だけ:
//
//   - `CaptureService.ShowFrame`（タイトルバーのトグル・枠のメニュー経由）
//   - `startupFit`（設定「起動時に盤面を探す」。**合わせ終えてから**出す）
//
// **隠していても HWND は生きている**ので、出し直せば前と同じ領域に戻る。ただし
// ⚠️ **隠しているあいだは撮れない**(`CaptureService.Capture` の `requireFrame`)。
// 「今どこを撮るのか」が画面に出ていないまま撮れるのは事故のもとなので、
// **枠が見えていることを撮れる条件にしてある。**
func newFrameWindow(app *application.App, st guide.Window) *application.WebviewWindow {
	w, h := guide.SafeFallback(st, guide.DefaultFrameWidth, guide.DefaultFrameHeight)

	opts := application.WebviewWindowOptions{
		Hidden:    true,
		Title:     "ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  guide.MinFrameWidth,
		MinHeight: guide.MinFrameHeight,
		// Frameless。OS のタイトルバーの代わりに、フロント側(frame.ts)が上部に
		// 自前のツールバーを描く。撮る操作をここに置くことで、メイン画面を見なくても
		// 枠だけで撮り続けられる。ツールバーはキャプチャ領域の外(上)にあるので
		// 写り込まない(領域の算出は captureservice.go の captureRegion)。
		//
		// Frameless にするとウィンドウの移動・リサイズが OS 任せでなくなる。移動は
		// ツールバーの `--wails-draggable: drag`、リサイズは Wails ランタイムによる
		// ウィンドウ端の検出で行う。どちらも frontend/src/main.ts の
		// `import "@wailsio/runtime"` が前提。
		Frameless:        true,
		BackgroundType:   application.BackgroundTypeTransparent,
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
		URL:              "/?window=frame",
		// 中継の再生ウィンドウの「上」に重ねて盤面に合わせる道具なので、最前面は必須。
		// これが無いと枠が中継ウィンドウの後ろに回り、位置合わせができなくなる(実測)。
		AlwaysOnTop: true,
		Windows: application.WindowsWindow{
			// Frameless の既定では DWM のフレームをクライアント領域に延ばして
			// 影・角丸を残す(Wails の framelessWithDecorations)。この枠は中継映像の
			// 上に重ねる透過ウィンドウなので、影が盤の周囲に落ちるのも角が丸まるのも
			// 邪魔になるうえ、透過領域に DWM が何か描く余地を残したくない。
			DisableFramelessWindowDecorations: true,
		},
	}
	applyPosition(&opts, st)
	return app.Window.NewWithOptions(opts)
}

// newMainWindow はアプリ本体の画面を作る。
//
// ⚠️ **`Hidden: true` で作るが、起動時にすぐ出す**(`registerFrameHooks` の
// `WindowRuntimeReady` → `revealMain`)。**最初から `Hidden: false` にしないこと** ——
// 位置決め(`placeMainBesideFrame`)も座標の記録も `revealMain` が面倒を見ており、
// そこを通らないと初回のキャプチャで**ウィンドウが突然動く**。
//
// ⚠️ **メイン画面も Frameless**(2026-08-12)。OS のタイトルバーを外し、**その場所に
// タブの行を上げてある**(mainscreen.ts の `.main-toolbar`)。狙いは**縦の領域**で、
// 「タイトルバー + タブの行」で 2 段使っていたところが 1 段になる。解析タブの盤は
// `100vh` から引いて決まる(css/main.css の `--board-size`)ので、**そのぶん盤が大きくなる**。
//
// 引き換えに OS が面倒を見ていたものを自前で持つ:
//
//   - 移動   … `.main-toolbar` の `--wails-draggable: drag`(タブとボタンは `no-drag`)
//   - リサイズ … Wails ランタイムのウィンドウ端の検出。**`DisableResize` を付けないこと**
//   - 最小化 / 最大化 / 閉じる … ツールバー右端の自前のボタン
//
// ⚠️ **自前の✕は `WindowClosing` を通らない**(wails3 skill pitfalls.md)。そのため
// フロントは `CaptureService.Quit` を呼ぶ(位置・サイズの保存を含む終了の入口)。
// `registerMainHooks` の `WindowClosing` フックは Alt+F4・OS シャットダウン用に残す。
//
// ⚠️ **枠と違って `DisableFramelessWindowDecorations` は付けない。** あちらは中継映像に
// 重ねる透過ウィンドウなので影も角丸も邪魔だったが、こちらは普通のアプリの窓で、
// 影と角丸が無いと**どこまでがウィンドウか分からなくなる**。
//
// 2 つ目の戻り値は「保存された位置を持っているか」で、初回だけ枠の外へ逃がす判断に使う。
func newMainWindow(app *application.App, st guide.Window) (*application.WebviewWindow, bool) {
	w, h := guide.SafeFallback(st, guide.DefaultMainWidth, guide.DefaultMainHeight)

	opts := application.WebviewWindowOptions{
		Title:     "ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  guide.MinMainWidth,
		MinHeight: guide.MinMainHeight,
		URL:       "/?window=main",
		// 上の ⚠️ を読むこと。タイトルバーのぶんを画面に返すための Frameless。
		Frameless: true,
		// 出すのは revealMain。上の ⚠️ を読むこと。
		Hidden: true,
		// 棋譜ファイルと画像ファイルのドラッグ＆ドロップ（2026-11-15。`registerFileDrop`）。
		// ⚠️ **受けるのは `data-file-drop-target` を付けた要素だけ**（入力タブの「画像ファイルを読み込む」と「棋譜を読み込む」）。
		// ほかの場所では「置けない」カーソルになり、落としても何も起きない。
		EnableFileDrop: true,
		// AlwaysOnTop は付けない。中継を観ながら使う画面なので、最前面に居座ると
		// 中継そのものを覆ってしまう。最前面が要るのは位置合わせをする枠だけ。
	}
	hasSavedPos := applyPosition(&opts, st)
	return app.Window.NewWithOptions(opts), hasSavedPos
}

// newGraphWindow は切り離した評価値グラフの窓を作る（2026-09-08）。
//
// **ペインのままだと盤の大きさに効く**（`--board-size` がグラフの高さを引いている）
// ので、盤を好きな大きさにしたい人のために窓へ出せるようにした。
//
// ⚠️ **Frameless にしない。** 枠とメイン画面は理由があって自前のツールバーを
// 描いているが（枠は中継に重ねる透過ウィンドウ、メイン画面はタイトルバーのぶんを
// 盤に返すため）、**ここは普通のユーティリティ窓**。OS のタイトルバーがあれば
// 移動・リサイズ・閉じるが全部ただで手に入る。
//
// ⚠️ **AlwaysOnTop も付けない。** 中継を観ながら使うので、最前面に居座ると
// 中継そのものを覆う（メイン画面と同じ判断）。
//
// ⚠️ **常に隠した状態で作る。** 出すのは `CaptureService.applyEvalGraphDetached`
// だけで、**設定が「切り離している」ときに限る**。
func newGraphWindow(app *application.App, st guide.Window) *application.WebviewWindow {
	w, h := guide.SafeFallback(st, guide.DefaultGraphWidth, guide.DefaultGraphHeight)

	opts := application.WebviewWindowOptions{
		Hidden:    true,
		Title:     "評価値グラフ - ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  guide.MinGraphWidth,
		MinHeight: guide.MinGraphHeight,
		URL:       "/?window=evalgraph",
	}
	applyPosition(&opts, st)
	return app.Window.NewWithOptions(opts)
}

// newSideWindow は切り離した**候補手の面**の窓を作る（2026-09-08。2026-09-12 に
// 手順を `newMovesWindow` へ分けたので、右の列まるごとではない）。
//
// **盤の大きさに依存しない大きさで見たい**というのが切り離しの目的
// （`--board-size` は右の列の幅を引いている）。
//
// ⚠️ **作りはグラフの窓と同じ**（Frameless にしない・AlwaysOnTop も付けない・
// 常に隠して作る）。**揃えておくこと** —— 2 つの窓で作法が違うと、
// どちらがどうだったかを覚えることになる。
func newSideWindow(app *application.App, st guide.Window) *application.WebviewWindow {
	w, h := guide.SafeFallback(st, guide.DefaultSideWidth, guide.DefaultSideHeight)

	opts := application.WebviewWindowOptions{
		Hidden:    true,
		Title:     "候補手 - ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  guide.MinSideWidth,
		MinHeight: guide.MinSideHeight,
		URL:       "/?window=study",
	}
	applyPosition(&opts, st)
	return app.Window.NewWithOptions(opts)
}

// newMovesWindow は切り離した**手順の面**の窓を作る（2026-09-12）。
//
// **候補手と手順は別々に外へ出せる**（どちらを大きく見たいかはそのときの読み方で
// 変わる）。⚠️ **作りは候補手の窓と同じ**（Frameless にしない・AlwaysOnTop も
// 付けない・常に隠して作る）。**揃えておくこと。**
func newMovesWindow(app *application.App, st guide.Window) *application.WebviewWindow {
	w, h := guide.SafeFallback(st, guide.DefaultMovesWidth, guide.DefaultMovesHeight)

	opts := application.WebviewWindowOptions{
		Hidden:    true,
		Title:     "手順 - ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  guide.MinMovesWidth,
		MinHeight: guide.MinMovesHeight,
		URL:       "/?window=moves",
	}
	applyPosition(&opts, st)
	return app.Window.NewWithOptions(opts)
}

// applyPosition は保存位置があればそれを、無ければ中央表示を設定する。
// 戻り値は保存位置を適用したかどうか。
func applyPosition(opts *application.WebviewWindowOptions, st guide.Window) bool {
	if st.X == guide.UnsetPosition && st.Y == guide.UnsetPosition {
		// 初回起動(保存された位置が無い)は中央表示にフォールバックする。
		// センチネル値をそのまま X/Y に渡すと画面外に出てしまうため。
		opts.InitialPosition = application.WindowCentered
		return false
	}
	opts.X, opts.Y = st.X, st.Y
	opts.InitialPosition = application.WindowXY
	return true
}
