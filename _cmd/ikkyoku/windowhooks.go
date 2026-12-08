package main

// ウィンドウのフック・起動時の自動フィット・窓の重なりと表示状態のログ・位置の保存・ホットキー。
// 2026-12-06 に _cmd/ikkyoku/main.go から分けた。

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/ShinteLab/ikkyoku"

	ikkyokuapp "github.com/ShinteLab/ikkyoku/app"
	"github.com/ShinteLab/ikkyoku/guide"
	"github.com/ShinteLab/ikkyoku/log"
)

// registerHooks はウィンドウのフック・ホットキー・計測を登録する。
func registerHooks(app *application.App, wins *appWindows, state guide.WindowState, sv services, quit func()) {
	cfg, settingsSvc, captureSvc, diagSvc := sv.Cfg, sv.Settings, sv.capture, sv.Diag
	registerFrameHooks(app, wins, state.Frame, captureSvc, cfg.FitOnStartup)
	registerMainHooks(app, wins, state.Main, quit)
	registerGraphHooks(wins, state.Graph, settingsSvc)
	registerSideHooks(wins, state.Side, settingsSvc)
	registerMovesHooks(wins, state.Moves, settingsSvc)
	registerHotkey(app, captureSvc)
	registerPaneRaise(wins)
	registerVisibilityLog(wins)
	diagSvc.Watch()
}

// registerMovesHooks は手順の窓の位置の復元と、**閉じたらドックに戻す**を仕込む
// （`registerSideHooks` と同じ形。**揃えておくこと**）。
func registerMovesHooks(wins *appWindows, st guide.Window, settings *ikkyokuapp.SettingsService) {
	moves := wins.moves
	moves.RegisterHook(events.Common.WindowRuntimeReady, func(e *application.WindowEvent) {
		if st.X != guide.UnsetPosition || st.Y != guide.UnsetPosition {
			x, y, w, h := clampToScreen(st, guide.DefaultMovesWidth, guide.DefaultMovesHeight)
			moves.SetSize(w, h)
			moves.SetPosition(x, y)
		}
		// ⚠️ **ここでは出さない**（2026-09-12）。切り離した 3 つは**解析タブの
		// 中身**なので、**解析タブを開いたときに `CaptureService.syncPaneWindows`
		// が出す**（起動直後に出るのは入力タブ）。
	})
	moves.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		// ⚠️ **窓を直に隠さないこと**（設定も一緒に戻さないと、次の起動で
		// 中身の見えない窓が出る）。
		if _, err := settings.SetMovePaneDetached(false); err != nil {
			moves.Hide()
		}
	})
}

// registerSideHooks は右の列の窓の位置の復元と、**閉じたらドックに戻す**を仕込む
// （`registerGraphHooks` と同じ形。**揃えておくこと**）。
func registerSideHooks(wins *appWindows, st guide.Window, settings *ikkyokuapp.SettingsService) {
	side := wins.side
	side.RegisterHook(events.Common.WindowRuntimeReady, func(e *application.WindowEvent) {
		if st.X != guide.UnsetPosition || st.Y != guide.UnsetPosition {
			x, y, w, h := clampToScreen(st, guide.DefaultSideWidth, guide.DefaultSideHeight)
			side.SetSize(w, h)
			side.SetPosition(x, y)
		}
		// ⚠️ **ここでは出さない**（2026-09-12。`registerMovesHooks` と同じ）。
	})
	side.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		// ⚠️ **窓を直に隠さないこと**（設定も一緒に戻さないと、次の起動で
		// 中身の見えない窓が出る）。
		if _, err := settings.SetStudyPaneDetached(false); err != nil {
			side.Hide()
		}
	})
}

// registerGraphHooks はグラフ窓の位置の復元と、**閉じたらドックに戻す**を仕込む。
//
// ⚠️ **閉じてもアプリを終わらせない。** 終わるのはメイン画面を閉じたときだけ。
//
// ⚠️ **破棄させないこと**（`e.Cancel()`）。破棄すると次に切り離すときに窓を
// 作り直すことになり、**位置も大きさも失う**（枠を ✕ で隠すだけにしてあるのと同じ話）。
//
// ⚠️ **設定の側も戻すこと。** 窓だけ隠して設定が「切り離している」のままだと、
// **次の起動で中身の見えない窓が出る**。だから `SetEvalGraphDetached(false)` を
// 通す（そこから `applyEvalGraphDetached` が呼ばれて、メイン画面へも知らせが行く）。
func registerGraphHooks(wins *appWindows, st guide.Window, settings *ikkyokuapp.SettingsService) {
	graph := wins.graph
	graph.RegisterHook(events.Common.WindowRuntimeReady, func(e *application.WindowEvent) {
		if st.X != guide.UnsetPosition || st.Y != guide.UnsetPosition {
			x, y, w, h := clampToScreen(st, guide.DefaultGraphWidth, guide.DefaultGraphHeight)
			graph.SetSize(w, h)
			graph.SetPosition(x, y)
		}
		// ⚠️ **ここでは出さない**（2026-09-12。`registerMovesHooks` と同じ）。
		// 切り離した 3 つは**解析タブの中身**なので、出すのは
		// `CaptureService.syncPaneWindows`（解析タブを開いたとき）。
		// **出せなかったときにドックへ戻す歯止めもあちらへ移した**（`onPaneShowFailed`）。
	})
	graph.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		// ⚠️ **窓を直に隠さないこと。** ここを通せば設定も一緒に戻り、
		// メイン画面にも `graph:detached` で伝わる。
		if _, err := settings.SetEvalGraphDetached(false); err != nil {
			// 保存できなくても窓は閉じる（設計原則3）。次の起動で戻るだけ。
			graph.Hide()
		}
	})
}

// startupFitDelay は起動時の自動フィットを始めるまでの待ち時間。
//
// 直前に `SetSize`/`SetPosition` で枠を復元位置へ動かしているので、その結果が
// HWND に反映されるのを待つ(**枠の内側を探す一手目がその矩形を基準にする**)。
// 枠は隠したままなので「描かれ切るのを待つ」必要は無く、短くてよい。
// **ここを伸ばすと、起動してから枠が出るまでの無言の時間がそのまま伸びる。**
const startupFitDelay = 200 * time.Millisecond

func registerFrameHooks(app *application.App, wins *appWindows, st guide.Window, svc *CaptureService, fitOnStartup bool) {
	frame := wins.frame
	// WindowRuntimeReady はウィンドウ単位で発火し、この時点なら ScreenNearestDipPoint も
	// SetSize/SetPosition も確実に効く(ApplicationStarted では不確実)。
	frame.RegisterHook(events.Common.WindowRuntimeReady, func(e *application.WindowEvent) {
		// ⚠️ **頭で記録すること**（revealIfStuck が「合図が来たか」を見る）。
		svc.markFrameReady()
		if st.X != guide.UnsetPosition || st.Y != guide.UnsetPosition {
			x, y, w, h := clampToScreen(st, guide.DefaultFrameWidth, guide.DefaultFrameHeight)
			frame.SetSize(w, h)
			frame.SetPosition(x, y)
		}
		// 初回起動(中央表示)でも実際の座標を記録しておく。動かさずに終了しても
		// 次回同じ場所に出るようにするため。
		wins.frameGeom.record(frame)

		// ⚠️ **起動時にメイン画面を出すのはここ。**「枠の座標が確定したあと」でないと
		// `placeMainBesideFrame` が保存前のセンチネル値(-32000)を基準に置いてしまう
		// (初回起動でメイン画面が画面外へ飛ぶ)。**枠のフックに置いてあるのはこの順序を
		// 保証するためで、メイン画面側のフックへ移さないこと**(2 つのウィンドウの
		// WindowRuntimeReady はどちらが先か決まっていない)。
		if fitOnStartup {
			// 探しているあいだは枠もメイン画面も画面に無い状態にしておく
			// (自分のウィンドウが 1 枚も写らないので、塗り潰しも要らない)。
			// 出すのは合わせ終えてから。
			startupFit(app, wins, svc)
			return
		}
		// **枠は出さない。** タイトルバーの「枠を表示」を押すまで隠れたまま。
		svc.revealMain()
	})

	// 枠は閉じずに隠す。Alt+F4・タスクバーから閉じる・OS シャットダウンはこの経路を通る
	// (ツールバーの自前✕は通らないので、そちらは JS から HideFrame を直接呼んでいる。
	// wails3 skill pitfalls.md「Frameless ウィンドウの×ボタンは通常 WindowClosing を通らない」)。
	//
	// **OnWindowEvent(listener)ではなく RegisterHook(hook)を使うこと。**
	// デフォルトの破棄用 listener は並列 goroutine で走るため、listener 側で Cancel() しても
	// 破棄とレースして止まらないことがある。hook は listener より前に同期実行される
	// (wails3 skill tray-hotkey.md 2)。
	frame.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		svc.HideFrame()
	})
}

// startupFit は起動時に一度だけ盤を探し、**合わせ終えてから枠を出す**(設定 fitOnStartup)。
//
// 枠は隠した状態で作ってある(newFrameWindow)。**見えている枠を後から動かすのではなく、
// 最初から合った位置に出す**のが狙い。ボタンを押したときと違って、枠を隠して撮る
// 手順(captureWithoutSelf)も走らない — 最初から出ていないので隠す必要が無い。
// メイン画面もまだ出していない(下記)ので、塗り潰し(maskWindows)も要らない。
// **起動時は画面に自分のウィンドウが 1 枚も無い**状態で探せる。
//
// ⚠️ **この設定のときだけ枠が自動で出る。** 「枠を表示を押すまで出さない」の唯一の
// 例外だが、**この設定の目的がまさに「最初から盤に合った枠が出ていること」**なので、
// ここで隠したままにすると設定の意味が無くなる。既定はオフ。
//
// 枠そのものは先に作る必要がある。キャプチャ領域は枠のクライアント矩形そのもの
// (captureservice.go)で、座標の逆算もその矩形との差分で出しているため。
//
// 別 goroutine で走らせるのは、探すのに数秒かかるため。ここで待つと
// WindowRuntimeReady のフックが返らず、起動が止まる。
//
// **どの経路を通っても最後に必ず枠とメイン画面を出す。** 盤が見つからなくても、
// 探索が失敗しても、どちらも出ないままではアプリが操作できない。
// ⚠️ **メイン画面は枠のあと**(`revealMain` が枠の位置を基準に置くため。
// 合わせたあとの枠に対して逃がさないと、キャプチャ領域に重なりうる)。
func startupFit(app *application.App, wins *appWindows, svc *CaptureService) {
	go func() {
		defer func() {
			wins.frame.Show()
			// ⚠️ **出したことをメイン画面へ知らせる**(タイトルバーのトグル)。
			// この経路だけ `ShowFrame` を通らないので、落とすと
			// **枠が出ているのにトグルが「枠を表示」のまま**になる。
			svc.emitFrameVisible()
			svc.revealMain()
		}()

		time.Sleep(startupFitDelay)
		started := time.Now()

		result, err := svc.FitFrame()
		if err != nil {
			log.Warn("起動時の自動フィットに失敗しました", "error", err)
			app.Event.Emit("fit:done", FitResult{Message: "盤を探せませんでした: " + err.Error()})
			return
		}
		log.Info("起動時の自動フィット",
			"fitted", result.Fitted, "message", result.Message, "elapsed", time.Since(started))
		app.Event.Emit("fit:done", result)
	}()
}

func registerMainHooks(app *application.App, wins *appWindows, st guide.Window, quit func()) {
	main := wins.main
	if st.X != guide.UnsetPosition || st.Y != guide.UnsetPosition {
		main.RegisterHook(events.Common.WindowRuntimeReady, func(e *application.WindowEvent) {
			x, y, w, h := clampToScreen(st, guide.DefaultMainWidth, guide.DefaultMainHeight)
			main.SetSize(w, h)
			main.SetPosition(x, y)
		})
	}

	// メイン画面を閉じる = アプリ終了。枠は隠れているだけで生き続けるため、
	// ここで明示的に Quit しないとプロセスが残る。
	//
	// ここで Cancel() して確認ダイアログを出すことはしない。WindowClosing は OS の
	// シャットダウンでも発火し、通常のクローズと区別できないため、Cancel するとシャット
	// ダウンをブロックしてしまう(wails3 skill pitfalls.md 4)。保存だけを同期で済ませる。
	//
	// **保存する座標はここで Position() を読んで得たものではない。** この時点では
	// 破棄が進行中で不正な値が返るため、動いたときに記録しておいた値を使う(geometry.go)。
	main.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		quit()
		app.Quit()
	})
}

// registerPaneRaise は、**メイン画面がアクティブになったら切り離した窓も手前へ連れてくる**
// （2026-10-05）。切り離した窓がほかのアプリの窓の下に埋もれると探すのに手間取るため。
//
// ⚠️ **回す先は「メイン画面のすぐ後ろ」。** 最前面には出さない —— メイン画面に
// 重ねて置いていても盤を覆わず、**メイン画面を押したら盤が見える**のは今までどおり。
// ⚠️ **フォーカスは動かさない**（`placeBehind` の `SWP_NOACTIVATE`）。キー操作は
// メイン画面に残る。⚠️ **`Focus()` / `Show()` で代用しないこと**（どちらも奪う・出す）。
// ⚠️ **オーナー付きの窓にはしない** —— あれは常にメイン画面より手前に来るので、
// 重ねて置くと盤を覆う。
// ⚠️ **見るのは `Windows.WindowActive` / `WindowClickActive`**（WM_ACTIVATE）。
// `Common.WindowFocus` は WM_SETFOCUS でも来るので、アクティブのまま何度も回すことになる。
// ⚠️ **出ていない窓・畳んだ窓は触らない**（隠れているのは解析タブに居ないから。
// `syncPaneWindows`）。
func registerPaneRaise(wins *appWindows) {
	raise := func(*application.WindowEvent) {
		mainHwnd := wins.main.NativeWindow()
		if mainHwnd == nil {
			return
		}
		for _, w := range []*application.WebviewWindow{wins.graph, wins.side, wins.moves} {
			if w == nil || !w.IsVisible() || w.IsMinimised() {
				continue
			}
			hwnd := w.NativeWindow()
			if hwnd == nil {
				continue
			}
			if err := placeBehind(hwnd, mainHwnd); err != nil {
				log.Debug("切り離した窓を手前へ回せませんでした", "window", w.Name(), "error", err)
			}
		}
	}
	wins.main.OnWindowEvent(events.Windows.WindowActive, raise)
	wins.main.OnWindowEvent(events.Windows.WindowClickActive, raise)
}

// registerVisibilityLog は表示状態の変化(表示・非表示・最小化・復帰)をログに出す。
//
// ⚠️ **診断のログ（log.Diag）に debug で出す**(2026-08-11 に debug、2026-10-10 に診断へ)。
// 枠を動かしたりリサイズしたりするだけで大量に出て(「戻す」が連続する)、他のログが埋もれるため
// 本体には出さない。**dev のときは ikkyoku-diag_<日付>.log に既定で残る**(診断だけ Debug まで残す)。
// debug のままだと黒くなったその場の記録が無かったので、診断へ分けて常に残す形にした。
// 配るビルドでは残さない(log.Options.Diag)。**消さないこと** —— 下記のとおり現象の再現待ちで要る記録。
//
// **これだけは推測ではなく記録が要る。** メイン画面が真っ黒になって触れなくなる現象は、
// Wails が最小化のときに WebView2 を不可視にし、復帰の分岐でしか戻さない作りに
// 由来すると見ている(diagservice.go / CaptureService.revealMain)。だとすると
// **「最小化 → 復帰の並びのどこで戻し損ねたか」がログに出ていないと追えない。**
// 起きたときの手掛かりが `[WebView2] Focus failed` の 4 行しか無かったのが前回の反省。
//
// 位置・サイズの追跡(geometry.go)とは別物なので混ぜないこと。あちらは保存のため、
// こちらは現象の再現待ち。**listener で十分**(記録するだけで、破棄とレースしない)。
func registerVisibilityLog(wins *appWindows) {
	watch := func(name string, w *application.WebviewWindow) {
		for label, id := range map[string]events.WindowEventType{
			"表示":  events.Common.WindowShow,
			"非表示": events.Common.WindowHide,
			"最小化": events.Common.WindowMinimise,
			"復帰":  events.Common.WindowUnMinimise,
			"戻す":  events.Common.WindowRestore,
		} {
			w.OnWindowEvent(id, func(*application.WindowEvent) {
				log.Diag.Debug("ウィンドウの表示状態", "window", name, "event", label)
			})
		}
	}
	watch("frame", wins.frame)
	watch("main", wins.main)
	watch("graph", wins.graph)
	watch("side", wins.side)
	watch("moves", wins.moves)
}

// saveWindowState は枠とメイン画面の位置・サイズを保存する。
//
// 終了の入口が 2 つある(メイン画面を閉じる / 枠のメニューの「閉じる」)ので、
// **保存はこの 1 本に寄せる。** どちらから終了しても同じものが残る。
//
// **ここで Position()/Size() を読まない。** メイン画面を閉じる経路では既に破棄が
// 進行中で不正な値が返る(geometry.go)。動いたときに記録しておいた値を使う。
func saveWindowState(wins *appWindows) {
	frame := wins.frameGeom.snapshot()
	// ⚠️ **枠の下の帯のぶんは引く**（帯は文が出ているあいだだけの伸び。`frameFooterPx`）。
	wins.frameFooterMu.Lock()
	if footer := wins.frameFooterPx; footer > 0 && frame.Height > footer {
		frame.Height -= footer
	}
	wins.frameFooterMu.Unlock()
	st := guide.WindowState{
		Frame: frame,
		Main:  wins.mainGeom.snapshot(),
		Graph: wins.graphGeom.snapshot(),
		Side:  wins.sideGeom.snapshot(),
		Moves: wins.movesGeom.snapshot(),
	}
	if err := guide.SaveWindowState(st); err != nil {
		log.Error("ウィンドウ状態の保存に失敗しました", "error", err)
		return
	}
	// 切り離した窓の大きさも残す（2026-12-08。評価値グラフの窓が小さく出たとき、
	// 終了時に何が保存されたかがログから追えなかった）。
	log.Info("ウィンドウ状態を保存しました", "frame", st.Frame, "main", st.Main,
		"graph", st.Graph, "side", st.Side, "moves", st.Moves)
}

// ---- ホットキー -----------------------------------------------------------

// 設定ファイル(config.json)の読み書きは settings.go(SettingsService)が持っている。
// ウィンドウの位置・サイズはこれとは別ファイル(app-window.json)。
// あちらは Wails 依存を避けるための分離で、こちらはアプリ本来の設定。

// registerHotkey はグローバルホットキー(既定 alt+s)を登録する。
// ウィンドウが非アクティブでも効くことが重要(中継の再生画面にフォーカスがある状態で
// 撮るのが普通の使い方のため)。
func registerHotkey(app *application.App, svc *CaptureService) {
	// GUI 版の既定ホットキー。今のところ設定 UI は無く常に既定値(alt+s)を使う
	// （2026-12-06 までは resolveHotkey が返していた）。
	accel, err := ikkyoku.HotkeyAccelerator(ikkyoku.DefaultHotkey)
	if err != nil {
		log.Error("ホットキーの解決に失敗しました", "error", err)
		return
	}
	if err := app.GlobalShortcut.Register(accel, func() {
		if _, err := svc.Capture(); err != nil {
			log.Error("ホットキーからのキャプチャに失敗しました", "error", err)
			app.Event.Emit("capture:failed", err.Error())
		}
	}); err != nil {
		// 登録失敗は致命的にしない(他アプリと競合している環境がありうる)。
		// 「撮る」ボタンは引き続き使えるので、UI からエラーが分かるようにだけ通知する。
		log.Warn("グローバルホットキーの登録に失敗しました", "hotkey", accel, "error", err)
		app.Event.Emit("hotkey:register-failed", map[string]any{
			"hotkey": accel,
			"error":  err.Error(),
		})
	}
}
