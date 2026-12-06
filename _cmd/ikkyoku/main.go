// ikkyoku コマンドは ikkyoku の Wails3 GUI。
//
// ウィンドウは 2 枚。
//
//   - メイン画面   … アプリ本体。**起動するとこれが出る**(入力タブ)。
//     **閉じるとアプリが終了する。**
//   - 枠ウィンドウ … 画面に重ねる Frameless の透過ウィンドウ。「どこを撮るか」の定義そのもの。
//     上部のツールバーから撮れる。**起動時は出さない**——タイトルバーの「枠を表示」を
//     押すまで隠れている。閉じても破棄せず隠すだけ(領域の定義は生かしたまま)。
//
// ⚠️ **起動時に出るのは枠ではなくメイン画面**(2026-08-10 に入れ替えた)。以前は
// 「枠だけが出て、最初のキャプチャでメイン画面が現れる」だったが、**入力の口が
// 画面キャプチャだけではなくなる**(SFEN / KIF / 画像ファイル)ので、
// 撮ることを前提にした導線をやめた。枠は「撮るときだけ使う道具」の位置づけになる。
//
// 「メイン」は枠ではなくメイン画面。枠は位置合わせが済めば用済みになりうる道具で、
// アプリの寿命を握る画面ではない。ただし**キャプチャ領域の基準は枠のまま**で、これは
// 移せない(領域は枠のクライアント矩形そのもの。captureservice.go 参照)。
//
// 実処理は親パッケージ github.com/ShinteLab/ikkyoku をそのまま呼ぶ。Wails 依存のコードは
// このディレクトリ(_cmd/ikkyoku)にのみ置く(wails3 skill の architecture 方針)。
package main

import (
	"embed"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	shinteweb "github.com/ShinteLab/core/web"
	"github.com/ShinteLab/ikkyoku"

	// ⚠️ **別名にしてあるのは、この関数の中の `app`（application.App）と
	// パッケージ名がぶつかるから。**
	ikkyokuapp "github.com/ShinteLab/ikkyoku/app"
	"github.com/ShinteLab/ikkyoku/config"
	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/guide"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/recognize"
)

//go:embed all:frontend/dist
var assets embed.FS

// version はアプリのバージョン。**唯一の正は同じディレクトリの `version` ファイル**で、
// 上げるときは手で書き換えず `go run _cmd/version.go`（リポジトリのルートで）を使う
// （config.yml と package.json へも伝播させるため）。改行が付いているので TrimSpace して使う。
//
//go:embed version
var version string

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

func main() {
	// ⚠️ **呼ぶ順番を変えないこと**（2026-11-13 に関数へ割った。中身の順番も割る前と同じ）。
	// フックの差し込み・起動時の設定の流し込みは、順番が変わると黙って効かなくなるものがある。
	logCloser, logErr := initLog()
	// ⚠️ **ここから下で panic したら、箱を出してから終わる**（fatal.go）。配る exe は
	// 標準エラーの行き先が無いので、無いと**何も言わずに消える**。
	defer recoverMain()
	// ⚠️ **起動した版は NOTICE**（常に残す。どれで動いたかが分からなくなる）。
	log.Notice("ikkyoku を起動します", "version", appVersion())

	issues := newIssues(logErr)

	// 焼き込んだ認識器（-tags embedmodel のときだけ。embedmodel_on.go）を recognize へ渡す。
	// ⚠️ **認識器を読む（ReloadRecognizer）より前に**（3 段の 3 段目）。
	recognize.SetEmbedded(embeddedModel())

	sv := newServices(issues)
	app := newApp(sv, issues)
	state := loadAppState()
	wins := newAppWindows(app, state)
	wireWails(app, wins, sv, issues)
	openKifuDBAtStartup(sv, issues)
	studyStore := openStudyStore(sv, issues)
	wireCapture(sv)
	quit := newQuit(wins, sv, studyStore)
	registerHooks(app, wins, state, sv, quit)
	startRecognizer(sv, issues)
	watchMainReveal(sv, issues)

	if err := app.Run(); err != nil {
		showFatal(err.Error())
		logCloser.Close()
		os.Exit(1)
	}
	logCloser.Close()
}

// services は main が作る Service の一式と、起動時に読んだ設定（2026-11-13 に main() を関数へ割ったときにまとめた）。
// ⚠️ **cfg は起動時の写し**（設定タブで変えた値は SettingsService が持つ）。
type services struct {
	cfg      config.Config
	settings *ikkyokuapp.SettingsService
	capture  *CaptureService
	position *ikkyokuapp.PositionService
	training *ikkyokuapp.TrainingService
	font     *ikkyokuapp.FontService
	study    *ikkyokuapp.StudyService
	analyze  *ikkyokuapp.AnalyzeService
	kifu     *ikkyokuapp.KifuService
	diag     *ikkyokuapp.DiagService
}

// ログは一時ディレクトリの ikkyoku（ikkyoku_<日付>.log。2026-10-11 に実行ファイルの隣から移した。
// 2 日前より前は gzip にし、90 日で消す。2026-11-08）。
// wails3 dev のときはコンソールにも出す（追従のログは出さない）
// （consoleLog。devbuild.go / prodbuild.go）。⚠️ **書けなくても起動は止めない。**
// 画面まわりの診断（心拍・表示状態・Wails と WebView2 のログ）は dev のときだけ
// ikkyoku-diag_<日付>.log に残す（devBuild。黒い画面の再現待ち。_docs/blackscreen.md）。
// 中継の追従（ikkyoku-follow_<日付>.log）は設定「中継の録画とログを残す（デバッグ）」のときだけ（下で設定を読んでから入れる）。
// レベルの設定（ikkyoku-log.json）は今までどおり実行ファイルの隣に置く。
// 全体の既定のレベルは dev で INFO、配る exe で NOTICE（2026-10-11。INFO は開発中に参考になるもの、
// NOTICE は常に残しておきたいもの）。画面の設定「ログの細かさ」は設定を読んでから当てる（applyLogLevel）。
//
// initLog はログを用意する（main の最初。⚠️ **書けなくても起動は止めない**）。
func initLog() (io.Closer, error) {
	logOpts := log.Options{Console: consoleLog, Diag: devBuild, Root: log.LevelNotice}
	if devBuild {
		logOpts.Root = log.LevelInfo
	}
	if exe, err := os.Executable(); err == nil {
		logOpts.LevelsDir = filepath.Dir(exe)
	}
	logCloser, logErr := log.Init(logOpts)
	if logErr != nil {
		log.Warn("ログの準備で問題がありました", "error", logErr)
	}
	return logCloser, logErr
}

// newIssues は ⚠ の一覧を作り、ログの準備と前回の異常終了の問題を載せる。
// 起動はできたが足りないもの・できないこと（2026-10-04）。メイン画面のツールバーの ⚠ が
// 一覧にする。**どれも起動は止めない**（設計原則3）。載せ方は issues.go。
func newIssues(logErr error) *ikkyokuapp.IssueService {
	issues := ikkyokuapp.NewIssueService()
	issues.SetLogDir(log.Dir())
	if logErr != nil {
		effect := ""
		if log.Dir() == "" {
			effect = "問題が起きても記録が残りません"
		}
		issues.Set(ikkyokuapp.Issue{
			Key: issueLog, Level: ikkyokuapp.IssueWarn,
			Title: "ログの準備で問題がありました", Effect: effect, Detail: logErr.Error(),
		})
	}
	// 異常終了の記録（log/crash.go）。前回のものが残っていれば ⚠ に出す。
	if prev, err := log.CatchCrash(); err != nil {
		log.Warn("異常終了の記録を用意できませんでした", "error", err)
	} else if prev != "" {
		log.Warn("前回は異常終了していました", "record", prev)
		issues.Set(ikkyokuapp.Issue{
			Key: issueCrash, Level: ikkyokuapp.IssueWarn,
			Title: "前回は異常終了しました", Detail: prev,
		})
	}
	return issues
}

// newServices は Service を作る（設定を読み、読めなければ ⚠ に載せる）。
func newServices(issues *ikkyokuapp.IssueService) services {
	settingsSvc := ikkyokuapp.NewSettingsService()
	settingsSvc.AppVersion = appVersion()
	cfg := settingsSvc.Config()
	if backup, err := settingsSvc.LoadProblem(); err != nil {
		effect := "既定の設定で動いています。設定を変えると、読めなかったファイルは上書きされます"
		detail := err.Error()
		if backup != "" {
			effect = "既定の設定で動いています（読めなかったファイルは写しを残しました）"
			detail += "\n写し: " + backup
		}
		issues.Set(ikkyokuapp.Issue{
			Key: issueConfig, Level: ikkyokuapp.IssueError,
			Title: "設定ファイルを読めません", Effect: effect, Detail: detail,
		})
	}
	captureSvc := NewCaptureService(cfg.SutemeDataDir, cfg.SutemeModelDir, cfg.SutemeSourceOr())
	positionSvc := ikkyokuapp.NewPositionService()
	trainingSvc := ikkyokuapp.NewTrainingService(settingsSvc)
	// 「駒の字」（設定タブ）。端末に入っているフォントから駒の字を焼く。
	// **盤に当てるのはフロント**で、ここが返すのは family 名と data URL まで。
	fontSvc := ikkyokuapp.NewFontService(settingsSvc)
	// 局面を持つ Service は 2 つあり、**別のものを持っている**（混同しないこと）。
	//
	//   positionSvc … 訂正タブ。認識の誤りを直す面。未決・不正でよい
	//   studySvc    … 解析タブ。確定した局面。**訂正タブから写しを採る**
	//
	// 受け渡しは studySvc.Adopt の 1 か所だけ（訂正タブの「この局面を解析する」）。
	studySvc := ikkyokuapp.NewStudyService(positionSvc)
	// 解析は**確定した局面**にだけかかる。局面を持っているのは studySvc なので、
	// フロントから SFEN を渡してもらうのではなく、あちらから読む。
	analyzeSvc := ikkyokuapp.NewAnalyzeService(studySvc, settingsSvc)
	// 棋譜データベース（棚）。**実装は kicho のままで、ikkyoku は利用する側**。
	// ⚠️ **開けなくてもアプリは動く**（設計原則3）——「解析する」の行き先を持つので
	// studySvc のあとに作り、開くのは下（失敗しても起動を止めない）。
	kifuSvc := ikkyokuapp.NewKifuService(studySvc)
	// フロントが生きているかの計測だけを持つ Service(diagservice.go)。
	// 局面にもキャプチャにも関与しない。
	diagSvc := ikkyokuapp.NewDiagService()
	return services{
		cfg: cfg, settings: settingsSvc, capture: captureSvc, position: positionSvc,
		training: trainingSvc, font: fontSvc, study: studySvc, analyze: analyzeSvc,
		kifu: kifuSvc, diag: diagSvc,
	}
}

// newApp は Wails のアプリを作り、Service を登録する。
func newApp(sv services, issues *ikkyokuapp.IssueService) *application.App {
	settingsSvc, captureSvc, positionSvc, trainingSvc, fontSvc, studySvc, analyzeSvc, kifuSvc, diagSvc := sv.settings, sv.capture, sv.position, sv.training, sv.font, sv.study, sv.analyze, sv.kifu, sv.diag
	return application.New(application.Options{
		Name:        "ikkyoku",
		Description: "Ikkyoku - Shogi broadcast analyzer",
		Logger:      log.Diag, // Wails のログは診断へ（dev だけ残す。Warn 以上は本体にも。log/setup.go）
		// ⚠️ **致命的なエラーを箱にする口**（fatal.go）。無いと Wails はログに出して
		// os.Exit(1) するだけで、配る exe では**何も言わずに消える**（WebView2 が無いときなど）。
		ErrorHandler: handleWailsError,
		Services: []application.Service{
			application.NewService(captureSvc),
			application.NewService(settingsSvc),
			application.NewService(positionSvc),
			application.NewService(studySvc),
			application.NewService(trainingSvc),
			application.NewService(fontSvc),
			application.NewService(analyzeSvc),
			application.NewService(kifuSvc),
			application.NewService(diagSvc),
			application.NewService(issues),
		},
		Assets: assetOptions(),
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
}

// newAppWindows はウィンドウ 5 枚を作り、位置と大きさの追跡を付ける。
func newAppWindows(app *application.App, state appState) *appWindows {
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

// wireWails は Wails の口（ウィンドウ・ダイアログ・イベント）を Service へ差し込む。
func wireWails(app *application.App, wins *appWindows, sv services, issues *ikkyokuapp.IssueService) {
	settingsSvc, captureSvc, studySvc, analyzeSvc := sv.settings, sv.capture, sv.study, sv.analyze
	captureSvc.bind(app, wins)
	// ⚠️ **Wails の口はここで差し込む。** Service 本体は ikkyoku/app にあり
	// wails3 を import していないので、ダイアログとイベントだけを関数で渡す。
	settingsSvc.PickFile = pickFile(app)
	sv.kifu.PickFile = pickFile(app)
	analyzeSvc.Emit = func(name string, data any) { app.Event.Emit(name, data) }
	// ⚠️ **解析タブの局面が変わったことも流すこと**（2026-09-08。`study:changed`）。
	// **別ウィンドウとの連動の土台**で、これが無いと「変えた窓」しか気づけない
	// （`app.Event.Emit` はアプリ全体に届く）。
	studySvc.Emit = func(name string, data any) { app.Event.Emit(name, data) }
	issues.Emit = func(name string, data any) { app.Event.Emit(name, data) }
	registerFileDrop(app, wins.main, sv.kifu, captureSvc)
}

// imageDropTarget は画像ファイルを落とせる場所（入力タブの「画像ファイルを読み込む」のタイル）の要素 ID（2026-11-15）。
// ⚠️ **画面の `#image-drop`（`inputtab.ts`）と揃えること。**
const imageDropTarget = "image-drop"

// registerFileDrop は**メイン画面に落とされたファイル**を、落ちた群に応じて読む（2026-11-15）。
//
//   - 「棋譜を読み込む」（`ikkyokuapp.KifuDropTarget`）→ 棋譜として読んでカードへ（`kifu:dropped`）
//   - 「画像ファイルを読み込む」（`imageDropTarget`）→ **タイルを押したときと同じ経路**（`loadImage`）で
//     認識して訂正タブへ（`capture:shot` / `capture:done`。読めなければ `image:drop-failed`）
//
// ⚠️ **落ちた群の id で振り分ける**（Wails は落ちた位置にいちばん近い `data-file-drop-target` の id を渡す）。
// どちらでもない id のドロップは読まない。⚠️ **読むのは最初の 1 つだけ**（どちらも 1 つずつしか受けない）。
// ⚠️ **FilesDropped は `RegisterHook` では受けられない**（Wails v3.0.0 は listener にだけ配る）。
func registerFileDrop(app *application.App, main *application.WebviewWindow, kifu *ikkyokuapp.KifuService, capture *CaptureService) {
	main.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		ctx := e.Context()
		target := ctx.DropTargetDetails()
		files := ctx.DroppedFiles()
		if target == nil || len(files) == 0 {
			return
		}
		switch target.ElementID {
		case ikkyokuapp.KifuDropTarget:
			app.Event.Emit(ikkyokuapp.KifuDroppedEvent, kifu.DropKifuFiles(files))
		case imageDropTarget:
			if len(files) > 1 {
				log.Info("画像は最初の 1 つだけ読みます", "読む", files[0], "読まない", len(files)-1)
			}
			// ⚠️ **認識は数秒かかるので、ドロップの listener の外で走らせる**（返事はイベントで届く）。
			go func(path string) {
				if _, err := capture.loadImage(path); err != nil {
					log.Warn("落とされた画像を読み込めませんでした", "path", path, "error", err)
					// ⚠️ **`capture:failed` にしない** —— あちらは「キャプチャに失敗しました」と出す。
					// 出し方は「画像を選ぶ…」で読めなかったときと同じ（`inputtab.ts`）。
					app.Event.Emit("image:drop-failed", err.Error())
				}
			}(files[0])
		}
	})
}

// openKifuDBAtStartup は棚を開き、設定タブで場所を変えたときに開き直す口を繋ぐ。
func openKifuDBAtStartup(sv services, issues *ikkyokuapp.IssueService) {
	cfg, settingsSvc, kifuSvc := sv.cfg, sv.settings, sv.kifu
	// 棚を開く。⚠️ **失敗してもここで止めない** —— 理由は KifuService が抱えて
	// 設定タブに出す（撮った 1 局面と貼った棋譜の解析は棚に依らない。設計原則3）。
	// ⚠️ **開けたかどうかを ⚠ に合わせること**（開き直すたびに。直ったら消える）。
	openKifuDB := func(path string) {
		kifuSvc.Open(path)
		syncKifuDBIssue(issues, kifuSvc.Status())
	}
	if dbPath, err := cfg.KifuDB(); err != nil {
		log.Warn("棋譜データベースの場所を決められませんでした", "error", err)
		syncKifuDBIssue(issues, ikkyokuapp.KifuDBStatus{Error: err.Error()})
	} else {
		openKifuDB(dbPath)
	}
	// 設定タブで場所を変えたらその場で開き直す（認識器の読み込み元と同じ扱い）。
	settingsSvc.OnKifuDBPath = openKifuDB
}

// openStudyStore は検討の控えを開いて前回の続きを戻す（開けなければ nil。⚠ に載せる）。
func openStudyStore(sv services, issues *ikkyokuapp.IssueService) *ikkyokuapp.StudyStore {
	cfg, studySvc, kifuSvc := sv.cfg, sv.study, sv.kifu
	// 検討の控え（2026-09-16）。**再起動しても前回の続きから始められるように、
	// 木と評価値を丸ごと残す。**
	//
	// ⚠️ **棚（`kicho`）とは別の話。** 棚の主キーは `(source, source_id)` なので
	// **中継を撮っている最中は行が作れない**（まだ「棋譜」ではない）。
	// ⚠️ **開けなくても起動を止めないこと**（設計原則3）—— 控えはおまけ。
	// ⚠️ **`Restore` を `Start` より先に呼ぶこと** —— 逆にすると、復元する前の
	// 空の状態を控えに書いてしまう。
	var studyStore *ikkyokuapp.StudyStore
	if dir, err := cfg.StudyDir(); err != nil {
		log.Warn("検討の控えの場所を決められませんでした", "error", err)
		issues.Set(ikkyokuapp.Issue{
			Key: issueStudyStore, Level: ikkyokuapp.IssueWarn,
			Title:  "検討の控えの場所を決められません",
			Effect: "解析した内容が残らず、次の起動で前回の続きから始められません",
			Detail: err.Error(),
		})
	} else {
		studyStore = ikkyokuapp.NewStudyStore(dir, studySvc)
		// ⚠️ **設定「起動したら前回の検討を開く」を外していれば戻さない**（2026-12-06。`SkipStudyResume`）。
		// 止めるのは起動時に開くことだけで、控えを書くこと（`Start`）と、棋譜タブや同じ棋譜の
		// 読み込み直しで続きを開く口は今までどおり。
		if cfg.SkipStudyResume {
			log.Debug("設定により前回の検討を開きません", "dir", dir)
		} else if ok, err := studyStore.Restore(); err != nil {
			log.Warn("前回の検討を戻せませんでした", "dir", dir, "error", err)
			issues.Set(ikkyokuapp.Issue{
				Key: issueStudyStore, Level: ikkyokuapp.IssueWarn,
				Title:  "前回の検討を戻せませんでした",
				Effect: "前回の続きからは始められません",
				Detail: dir + "\n" + err.Error(),
			})
		} else if !ok {
			log.Debug("戻す検討はありませんでした", "dir", dir)
		}
		studyStore.Start()
		// ⚠️ **棋譜タブにも繋ぐこと**（2026-09-16。Step 2）。棚から「解析する」を
		// 押したときに**前の検討の続きを開く**のと、一覧の「解析あり」の印。
		// ⚠️ **繋がなくても棚も解析も動く**（印が出ず、毎回まっさらに始まるだけ）。
		kifuSvc.Store = studyStore
	}
	return studyStore
}

// wireCapture は設定タブ・解析タブと CaptureService を繋ぐ（素通し・中継を追う・切り離した窓・認識器）。
// ⚠️ **繋ぐ順番を変えないこと**（起動時の設定を入れてから `applyClickThrough` を呼ぶ、など）。
func wireCapture(sv services) {
	cfg, settingsSvc, captureSvc, studySvc := sv.cfg, sv.settings, sv.capture, sv.study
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
	captureSvc.engineNames = func() []string {
		var out []string
		for _, e := range settingsSvc.Config().Engines {
			out = append(out, e.Path) // 空は同梱（同じプロセスなので下げられない）
		}
		return out
	}
	settingsSvc.OnFollowFirst = captureSvc.applyFollowFirst
	settingsSvc.OnFollowDebug = captureSvc.applyFollowDebug
	// 「ログの細かさ」（2026-10-11）。
	applyLogLevel(cfg.LogLevel)
	settingsSvc.OnLogLevel = applyLogLevel
	// 評価値グラフの切り離し（解析タブのスプリットバーのトグル / グラフ窓を閉じる）。
	// **窓を出し入れするのは CaptureService**（SettingsService はウィンドウを持たない）。
	settingsSvc.OnEvalGraphDetached = captureSvc.applyEvalGraphDetached
	settingsSvc.OnStudyPaneDetached = captureSvc.applyStudyPaneDetached
	settingsSvc.OnMovePaneDetached = captureSvc.applyMovePaneDetached
	// 切り離した窓を出せなかったときにドックへ戻す口（設計原則3）。
	// ⚠️ **`CaptureService` から `SettingsService` を直に触らせないための関数**
	// （ダイアログやイベントと同じ扱い。窓を持っているのはあちら、設定はこちら）。
	captureSvc.onPaneShowFailed = func(kind string) {
		var err error
		switch kind {
		case "graph":
			_, err = settingsSvc.SetEvalGraphDetached(false)
		case "side":
			_, err = settingsSvc.SetStudyPaneDetached(false)
		case "moves":
			_, err = settingsSvc.SetMovePaneDetached(false)
		}
		if err != nil {
			log.Error("ドックに戻せませんでした", "window", kind, "error", err)
		}
	}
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
func newQuit(wins *appWindows, sv services, studyStore *ikkyokuapp.StudyStore) func() {
	captureSvc, analyzeSvc, kifuSvc := sv.capture, sv.analyze, sv.kifu
	// 終了の入口は 2 つ（メイン画面を閉じる / 枠のメニューの「終了」）。
	// **後始末はこの 1 本に寄せる**（保存の経路を 1 本にしてあるのと同じ理由）。
	quit := func() {
		saveWindowState(wins)
		analyzeSvc.Close()
		// ⚠️ **解析を止めてから控えること。** 先に控えると、**止める直前まで
		// 届いていた評価値が落ちる**（間引きの幅だけ遅れて届くため）。
		if studyStore != nil {
			_ = studyStore.Close()
		}
		kifuSvc.Close()
	}
	captureSvc.beforeQuit = quit
	return quit
}

// registerHooks はウィンドウのフック・ホットキー・計測を登録する。
func registerHooks(app *application.App, wins *appWindows, state appState, sv services, quit func()) {
	cfg, settingsSvc, captureSvc, diagSvc := sv.cfg, sv.settings, sv.capture, sv.diag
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

func startRecognizer(sv services, issues *ikkyokuapp.IssueService) {
	captureSvc := sv.capture
	// 駒種推論器(suteme)を先に用意しておく。3.5MB の学習データを読むので、
	// 最初のキャプチャのときに読み始めると撮った瞬間に待たされる。
	// ⚠️ **読み直すたびに ⚠ を合わせる**（設定タブで指し直したときも。issues.go）。
	captureSvc.onRecognizer = func(st RecognizerStatus) { syncRecognizerIssue(issues, st) }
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
		issues.Set(ikkyokuapp.Issue{
			Key: issueMainWindow, Level: ikkyokuapp.IssueError,
			Title:  "ガイド枠の画面を用意できませんでした",
			Effect: "撮れないことがあります",
			Detail: fmt.Sprintf("起動から %v たっても枠の画面の準備が終わらなかったため、メイン画面だけを出しました", mainRevealTimeout),
		})
	})
}

// mainRevealTimeout は、枠の準備が来ないときにメイン画面だけを出すまでの待ち時間（revealIfStuck）。
// 遅い端末の最初の WebView2 の起動（数秒）より十分長くとる —— 短いと、間に合っているのに
// 枠の横へ置く前にメイン画面が中央に出てしまう。
const mainRevealTimeout = 15 * time.Second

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
	w, h := safeFallback(st, defaultFrameWidth, defaultFrameHeight)

	opts := application.WebviewWindowOptions{
		Hidden:    true,
		Title:     "ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  minFrameWidth,
		MinHeight: minFrameHeight,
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
	w, h := safeFallback(st, defaultMainWidth, defaultMainHeight)

	opts := application.WebviewWindowOptions{
		Title:     "ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  minMainWidth,
		MinHeight: minMainHeight,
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
	w, h := safeFallback(st, defaultGraphWidth, defaultGraphHeight)

	opts := application.WebviewWindowOptions{
		Hidden:    true,
		Title:     "評価値グラフ - ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  minGraphWidth,
		MinHeight: minGraphHeight,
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
	w, h := safeFallback(st, defaultSideWidth, defaultSideHeight)

	opts := application.WebviewWindowOptions{
		Hidden:    true,
		Title:     "候補手 - ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  minSideWidth,
		MinHeight: minSideHeight,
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
	w, h := safeFallback(st, defaultMovesWidth, defaultMovesHeight)

	opts := application.WebviewWindowOptions{
		Hidden:    true,
		Title:     "手順 - ikkyoku",
		Width:     w,
		Height:    h,
		MinWidth:  minMovesWidth,
		MinHeight: minMovesHeight,
		URL:       "/?window=moves",
	}
	applyPosition(&opts, st)
	return app.Window.NewWithOptions(opts)
}

// registerMovesHooks は手順の窓の位置の復元と、**閉じたらドックに戻す**を仕込む
// （`registerSideHooks` と同じ形。**揃えておくこと**）。
func registerMovesHooks(wins *appWindows, st guide.Window, settings *ikkyokuapp.SettingsService) {
	moves := wins.moves
	moves.RegisterHook(events.Common.WindowRuntimeReady, func(e *application.WindowEvent) {
		if st.X != unsetPosition || st.Y != unsetPosition {
			x, y, w, h := clampToScreen(st, defaultMovesWidth, defaultMovesHeight)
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
		if st.X != unsetPosition || st.Y != unsetPosition {
			x, y, w, h := clampToScreen(st, defaultSideWidth, defaultSideHeight)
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
		if st.X != unsetPosition || st.Y != unsetPosition {
			x, y, w, h := clampToScreen(st, defaultGraphWidth, defaultGraphHeight)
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

// applyPosition は保存位置があればそれを、無ければ中央表示を設定する。
// 戻り値は保存位置を適用したかどうか。
func applyPosition(opts *application.WebviewWindowOptions, st guide.Window) bool {
	if st.X == unsetPosition && st.Y == unsetPosition {
		// 初回起動(保存された位置が無い)は中央表示にフォールバックする。
		// センチネル値をそのまま X/Y に渡すと画面外に出てしまうため。
		opts.InitialPosition = application.WindowCentered
		return false
	}
	opts.X, opts.Y = st.X, st.Y
	opts.InitialPosition = application.WindowXY
	return true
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
		if st.X != unsetPosition || st.Y != unsetPosition {
			x, y, w, h := clampToScreen(st, defaultFrameWidth, defaultFrameHeight)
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
	if st.X != unsetPosition || st.Y != unsetPosition {
		main.RegisterHook(events.Common.WindowRuntimeReady, func(e *application.WindowEvent) {
			x, y, w, h := clampToScreen(st, defaultMainWidth, defaultMainHeight)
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
	st := appState{
		Frame: frame,
		Main:  wins.mainGeom.snapshot(),
		Graph: wins.graphGeom.snapshot(),
		Side:  wins.sideGeom.snapshot(),
		Moves: wins.movesGeom.snapshot(),
	}
	if err := saveAppState(st); err != nil {
		log.Error("ウィンドウ状態の保存に失敗しました", "error", err)
		return
	}
	log.Info("ウィンドウ状態を保存しました", "frame", st.Frame, "main", st.Main)
}

// registerHotkey はグローバルホットキー(既定 alt+s)を登録する。
// ウィンドウが非アクティブでも効くことが重要(中継の再生画面にフォーカスがある状態で
// 撮るのが普通の使い方のため)。
func registerHotkey(app *application.App, svc *CaptureService) {
	accel, err := hotkeyAccelerator(resolveHotkey())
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

// ---- 資産の配信 -----------------------------------------------------------

// shinteWebPrefix は core/web の共有フロントエンド資産を配信する URL の接頭辞。
// suteme の学習用サーバ(training/server.go)と同じパスに揃えてある。
const shinteWebPrefix = "/shinte-web/"

// shinteWebMiddleware は `<shogi-board>` などの共有 Web Component を、
// core の embed からそのまま配信する。
//
// **ファイルをフロントにコピーしない。** 将棋の仕様(SFEN の解釈・盤の描画)は core に
// 一本化する方針で、コピーするとそこが二重になる。core/web はまさにこの用途のために
// `web.Assets` を embed で公開している(core/web/assets.go のコメント参照)。
//
// npm 依存にしない理由: `@shinte/web` は private パッケージで、file: 参照にすると
// 相対パスが git worktree で壊れるうえ、node_modules の共有(wails3 skill worktree.md)も
// 絡んでくる。Go 側は既に core に依存しているので、embed を配信するほうが単純で確実。
func shinteWebMiddleware(next http.Handler) http.Handler {
	files := http.StripPrefix(shinteWebPrefix, http.FileServer(http.FS(shinteweb.Assets)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, shinteWebPrefix) {
			files.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// assetOptions は埋め込んだフロントバンドルと core/web の配信をまとめたもの。
func assetOptions() application.AssetOptions {
	return application.AssetOptions{
		Handler:    application.AssetFileServerFS(assets),
		Middleware: shinteWebMiddleware,
	}
}

// ---- ホットキー -----------------------------------------------------------

// 設定ファイル(config.json)の読み書きは settings.go(SettingsService)が持っている。
// ウィンドウの位置・サイズはこれとは別ファイル(app-window.json)。
// あちらは Wails 依存を避けるための分離で、こちらはアプリ本来の設定。

// resolveHotkey は GUI 版の既定ホットキーを返す。
// 今のところ設定 UI は無く常に既定値(alt+s)を使う。
func resolveHotkey() string {
	return ikkyoku.DefaultHotkey
}

// hotkeyAccelerator は "alt+s" 形式の文字列を、Wails の GlobalShortcut.Register が
// 期待するアクセラレータ表記に変換する。
//
// 実際のホットキー登録は golang.design/x/hotkey ではなく Wails 標準の GlobalShortcut を使う。
// 理由: GlobalShortcut はウィンドウが非フォーカスでも確実に発火する経路として wails3 skill
// (tray-hotkey.md)で保証されており、二重にホットキー実装を持ち込むと同じキーの奪い合いや
// メッセージループの競合を招くリスクがある。一方で「alt+s」のような文字列の妥当性検証・
// 既定値の一元化は ikkyoku.ParseHotkey / ikkyoku.DefaultHotkey を単一のソースとして再利用し、
// CLI 版と GUI 版で「有効なホットキー文字列」の定義がずれないようにする。
//
// ikkyoku.ParseHotkey が受け付ける修飾キーのエイリアス(control/win/cmd 等)のうち、
// Wails の accelerator パーサ(pkg/application/keys.go の modifierMap)が直接は
// 受け付けない表記だけを変換する。大文字小文字は Wails 側が lower 化して吸収するので
// ここでは揃えない。
func hotkeyAccelerator(s string) (string, error) {
	if _, _, err := ikkyoku.ParseHotkey(s); err != nil {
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

// ---- ダイアログ -----------------------------------------------------------

// pickFile はファイル選択ダイアログを `ikkyoku/app` へ差し込む形にして返す。
//
// ⚠️ **ダイアログは Wails の口なのでここに残す。** 設定のロジック
// （`SettingsService`）は Wails と関係が無いので `ikkyoku/app` にあり、
// **口だけを関数で受け取る**（`app.FilePicker`）。
//
// **パスを手で打たせないためのもの。** 将棋エンジンも棋譜データベースも
// 深いディレクトリに置かれることが多く、打ち間違いが一番起きやすい入口。
// ただし**テキスト欄も残してある**（貼り付けと確認のため）ので、
// ダイアログが開けなくても設定はできる（設計原則3）。
func pickFile(a *application.App) ikkyokuapp.FilePicker {
	return func(title, startDir string, filters ...string) (string, error) {
		if a == nil {
			return "", fmt.Errorf("ダイアログを開けません")
		}
		dlg := a.Dialog.OpenFile()
		dlg.SetTitle(title)
		dlg.CanChooseFiles(true)
		dlg.CanChooseDirectories(false)
		if startDir != "" {
			dlg.SetDirectory(startDir)
		}
		// filters は「表示名, ワイルドカード」の対で来る。
		// ⚠️ **端数は捨てる**（対になっていない指定でダイアログを壊さない）。
		for i := 0; i+1 < len(filters); i += 2 {
			dlg.AddFilter(filters[i], filters[i+1])
		}
		return dialogPath(dlg.PromptForSingleSelection())
	}
}

// dialogCancelledMsg は Wails が Windows でダイアログを取り消したときに返すエラーの文言
// （`internal/go-common-file-dialog/cfd.ErrorCancelled`。v3.0.0 で確認）。
// internal パッケージなので import できず、`errors.Is` で見分けられない。
const dialogCancelledMsg = "cancelled by user"

// dialogPath はファイルダイアログの結果を「**取り消し = 空文字・nil**」に揃える。
//
// ⚠️ **ファイルダイアログの結果は必ずこれを通すこと。** Wails v3.0.0 は **Windows だけ**
// 取り消しをエラーで返す（macOS・Linux は空文字と nil）。通さないと、取り消しただけで
// 画面に「cancelled by user」が出る（2026-11-15）。Wails が直してエラーを返さなく
// なっても、ここは何もしなくなるだけ。
func dialogPath(path string, err error) (string, error) {
	if err != nil && err.Error() == dialogCancelledMsg {
		return "", nil
	}
	return path, err
}

// applyLogLevel は設定「ログの細かさ」を当てる（起動時と切り替えたとき。`SettingsService.OnLogLevel`）。
// 空・読めない値は画面では決めない（ikkyoku-log.json の root、無ければビルドの既定）。
func applyLogLevel(v string) {
	if l, err := log.ParseLevel(v); v != "" && err == nil {
		log.SetRootLevel(&l)
	} else {
		log.SetRootLevel(nil)
	}
	shown := v
	if shown == "" {
		shown = "既定"
	}
	log.Notice("ログの細かさを設定しました", "設定", shown, "全体", log.RootLevel().String())
}
