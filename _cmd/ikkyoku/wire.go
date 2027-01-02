package main

// 起動時の配線（Service を作る・Wails の口と CaptureService を差し込む・認識器・メイン画面の保険・終了の後始末）。
// 2026-12-06 に _cmd/ikkyoku/main.go から分けた（Wails に触れない部分は ikkyoku/app の Services へ移した）。

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ShinteLab/ikkyoku"

	ikkyokuapp "github.com/ShinteLab/ikkyoku/app"
	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/log"
)

// services は main が作る Service の一式と、起動時に読んだ設定（2026-11-13 に main() を関数へ割ったときにまとめた）。
// Wails に触れない 8 つと起動時の設定（Cfg）・⚠ の一覧・控えは `ikkyokuapp.Services`（2026-12-06 に移した）で、
// ここに残るのはウィンドウを触る `CaptureService` だけ。
type services struct {
	*ikkyokuapp.Services
	capture *CaptureService
}

// newServices は Service を作る（設定を読み、読めなければ ⚠ に載せる。中身は `ikkyokuapp.NewServices`）。
func newServices(issues *ikkyokuapp.IssueService) services {
	sv := ikkyokuapp.NewServices(displayVersion(), issues)
	cfg := sv.Cfg
	captureSvc := NewCaptureService(cfg.SutemeDataDir, cfg.SutemeModelDir, cfg.SutemeSourceOr())
	return services{Services: sv, capture: captureSvc}
}

// wireWails は Wails の口（ウィンドウ・ダイアログ・イベント）を Service へ差し込む。
func wireWails(app *application.App, wins *appWindows, sv services, issues *ikkyokuapp.IssueService) {
	settingsSvc, captureSvc, studySvc, analyzeSvc := sv.Settings, sv.capture, sv.Study, sv.Analyze
	captureSvc.bind(app, wins)
	// ⚠️ **Wails の口はここで差し込む。** Service 本体は ikkyoku/app にあり
	// wails3 を import していないので、ダイアログとイベントだけを関数で渡す。
	settingsSvc.PickFile = pickFile(app, wins.main)
	sv.Kifu.PickFile = pickFile(app, wins.main)
	analyzeSvc.Emit = func(name string, data any) { app.Event.Emit(name, data) }
	// ⚠️ **解析タブの局面が変わったことも流すこと**（2026-09-08。`study:changed`）。
	// **別ウィンドウとの連動の土台**で、これが無いと「変えた窓」しか気づけない
	// （`app.Event.Emit` はアプリ全体に届く）。
	studySvc.Emit = func(name string, data any) { app.Event.Emit(name, data) }
	issues.Emit = func(name string, data any) { app.Event.Emit(name, data) }
	registerFileDrop(app, wins.main, sv.Kifu, captureSvc)
}

// wireCapture は設定タブ・解析タブと CaptureService を繋ぐ（素通し・中継を追う・切り離した窓・認識器）。
// ⚠️ **繋ぐ順番を変えないこと**（起動時の設定を入れてから `applyClickThrough` を呼ぶ、など）。
func wireCapture(sv services) {
	cfg, settingsSvc, captureSvc, studySvc := sv.Cfg, sv.Settings, sv.capture, sv.Study
	// 枠の素通し（設定「枠の内側で後ろの画面を操作する」）。
	// **枠の HWND を触るのは CaptureService** なので、設定タブからの切り替えは
	// ここで繋いだこのフックを通る（SettingsService はウィンドウを持っていない）。
	settingsSvc.OnClickThrough = captureSvc.applyClickThrough
	// 中継を追う盤（マスタ）を訂正した 1 枚にするとき、それが今の根を採った 1 枚かを確かめる（2026-10-09）。
	captureSvc.studySession = studySvc.Session
	// 中継を追う 1 周の段取りは解析タブ側（`app` の中継セッション。2026-10-11）。撮る側は `ikkyoku/followcam`
	// （2026-11-13 に `CaptureService` から移した。枠の矩形などウィンドウが要るものは `NewCaptureService` が差し込む）。
	studySvc.Camera = captureSvc.follow
	captureSvc.onHideRefused = studySvc.FollowHideRefused
	// 「中継を追うあいだは盤の読みを優先する」（2026-10-07。`enginepriority.go`）。
	captureSvc.followFirst = cfg.FollowFirst
	// 「中継の録画とログを残す（デバッグ）」（2026-10-11）。切ってあっても古い録画は消す（1 週間。`followRecordKeepDays`）。
	captureSvc.applyFollowDebug(cfg.FollowDebug)
	if root := followcam.RecordRoot(); root != "" {
		go followcam.RemoveOldRecordings(root, time.Now())
	}
	// 撮った画像も 1 週間で消す（2026-10-11。suteme へ送れば役目を終える。置き場所は ikkyoku.DefaultOutDir）。
	if dir, err := ikkyoku.DefaultOutDir(); err == nil {
		go ikkyoku.RemoveOldCaptures(dir, time.Now(), ikkyoku.CaptureKeepDays)
	}
	captureSvc.engineNames = sv.EnginePaths
	settingsSvc.OnFollowFirst = captureSvc.applyFollowFirst
	settingsSvc.OnFollowDebug = captureSvc.applyFollowDebug
	// 「ログの細かさ」（2026-10-11）。
	log.ApplyLevelSetting(cfg.LogLevel)
	settingsSvc.OnLogLevel = log.ApplyLevelSetting
	// 評価値グラフの切り離し（解析タブのスプリットバーのトグル / グラフ窓を閉じる）。
	// **窓を出し入れするのは CaptureService**（SettingsService はウィンドウを持たない）。
	settingsSvc.OnEvalGraphDetached = captureSvc.applyEvalGraphDetached
	settingsSvc.OnStudyPaneDetached = captureSvc.applyStudyPaneDetached
	settingsSvc.OnMovePaneDetached = captureSvc.applyMovePaneDetached
	// 切り離した窓を出せなかったときにドックへ戻す口（設計原則3）。
	// ⚠️ **`CaptureService` から `SettingsService` を直に触らせないための関数**
	// （ダイアログやイベントと同じ扱い。窓を持っているのはあちら、設定はこちら）。
	captureSvc.onPaneShowFailed = sv.DockPane
	// ⚠️ **起動時の設定を `CaptureService` にも入れておくこと**（2026-09-12）。
	// 窓を出すかどうかは「切り離しているか × 解析タブを見ているか」で決まるので、
	// **前者を知らないと、解析タブを開いても出てこない**（設定タブで触るまで
	// `applyXxxDetached` が呼ばれないため）。
	// ⚠️ **ここで `Show()` はしない**（`app.Run()` の前は何も起きない。
	// 2026-09-08 に踏んだ罠）。出すのはフロントが解析タブを開いたとき。
	captureSvc.initPaneDetached(cfg.EvalGraphDetached, cfg.StudyPaneDetached, cfg.MovePaneDetached)
	settingsSvc.OnSutemeSource = captureSvc.applyRecognizerSource
	settingsSvc.OnSutemeDataDir = captureSvc.applyRecognizerDir
	settingsSvc.OnSutemeModelDir = captureSvc.applyRecognizerModelDir
	captureSvc.applyClickThrough(cfg.ClickThrough)
	// ⚠️ **評価値グラフの窓をここで出さないこと**（2026-09-08 に踏んだ）。
	// **`app.Run()` の前の `Show()` は何もしない**（Wails の `WebviewWindow.Show` は
	// `globalApplication.impl == nil` で即 return する）ので、**設定は「切り離し」の
	// ままなのに窓が出ず、グラフがどこにも無い**という状態になる。
	// 出すのは窓自身の `WindowRuntimeReady`（`registerGraphHooks`）。
}

// newQuit は終了の後始末を作り、枠のメニューの「終了」にも繋ぐ。
func newQuit(wins *appWindows, sv services) func() {
	captureSvc := sv.capture
	// 終了の入口は 2 つ（メイン画面を閉じる / 枠のメニューの「終了」）。
	// **後始末はこの 1 本に寄せる**（保存の経路を 1 本にしてあるのと同じ理由）。
	quit := func() {
		saveWindowState(wins)
		// 解析 → 控え → 棚の順で閉じる（⚠️ **解析を止めてから控えること**。`ikkyokuapp.Services.Close`）。
		sv.Close()
	}
	captureSvc.beforeQuit = quit
	return quit
}

func startRecognizer(sv services, issues *ikkyokuapp.IssueService) {
	captureSvc := sv.capture
	// 駒種推論器(suteme)を先に用意しておく。3.5MB の学習データを読むので、
	// 最初のキャプチャのときに読み始めると撮った瞬間に待たされる。
	// ⚠️ **読み直すたびに ⚠ を合わせる**（設定タブで指し直したときも。app/startupissues.go）。
	captureSvc.onRecognizer = func(st RecognizerStatus) { ikkyokuapp.SyncRecognizerIssue(issues, st) }
	captureSvc.ReloadRecognizer()
}

func watchMainReveal(sv services, issues *ikkyokuapp.IssueService) {
	captureSvc := sv.capture
	// メイン画面が出ないまま動き続けるのを防ぐ（2026-10-04。revealIfStuck）。
	// ⚠️ **app.Run() の前の Show() は何もしない**ので、時間が来るのは Run の中になる
	// ように、待ち時間は起動にかかる時間より十分長くとる。
	time.AfterFunc(mainRevealTimeout, func() {
		if !captureSvc.revealIfStuck() {
			return
		}
		log.Warn("枠ウィンドウの準備が来ないので、メイン画面だけを出しました", "after", mainRevealTimeout)
		ikkyokuapp.ReportMainWindowStuck(issues, mainRevealTimeout)
	})
}

// mainRevealTimeout は、枠の準備が来ないときにメイン画面だけを出すまでの待ち時間（revealIfStuck）。
// 遅い端末の最初の WebView2 の起動（数秒）より十分長くとる —— 短いと、間に合っているのに
// 枠の横へ置く前にメイン画面が中央に出てしまう。
const mainRevealTimeout = 15 * time.Second
