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
//
// main.go に置くのは起動の手順（main）と Service の登録（newApp）だけ（2026-12-06 にほかを wire.go /
// windowsetup.go / windowhooks.go / filedrop.go / dialog.go / assets.go と ikkyoku/app・ikkyoku/log へ分けた）。
package main

import (
	"embed"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	// ⚠️ **別名にしてあるのは、この関数の中の `app`（application.App）と
	// パッケージ名がぶつかるから。**
	ikkyokuapp "github.com/ShinteLab/ikkyoku/app"
	"github.com/ShinteLab/ikkyoku/guide"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/recognize"
)

//go:embed all:frontend/dist
var assets embed.FS

// version はアプリのバージョン。**唯一の正は同じディレクトリの `version` ファイル**で、
// 上げるときは手で書き換えず `go run ./_cmd/build.go versionup` か `deploy` を使う
// （config.yml と package.json などへも伝播させるため）。画面とログに出すのは `displayVersion()`。
//
//go:embed version
var version string

func main() {
	// ⚠️ **呼ぶ順番を変えないこと**（2026-11-13 に関数へ割った。中身の順番も割る前と同じ）。
	// フックの差し込み・起動時の設定の流し込みは、順番が変わると黙って効かなくなるものがある。
	logCloser, logErr := log.InitApp(devBuild, consoleLog)
	// ⚠️ **ここから下で panic したら、箱を出してから終わる**（fatal.go）。配る exe は
	// 標準エラーの行き先が無いので、無いと**何も言わずに消える**。
	defer recoverMain()
	// ⚠️ **起動した版は NOTICE**（常に残す。どれで動いたかが分からなくなる）。
	log.Notice("ikkyoku を起動します", "version", displayVersion(), "commit", buildCommit)

	issues := ikkyokuapp.NewStartupIssues(logErr)

	// 焼き込んだ認識器（-tags embedmodel のときだけ。embedmodel_on.go）を recognize へ渡す。
	// ⚠️ **認識器を読む（ReloadRecognizer）より前に**（3 段の 3 段目）。
	recognize.SetEmbedded(embeddedModel())

	sv := newServices(issues)
	app := newApp(sv, issues)
	state := guide.LoadWindowState()
	wins := newAppWindows(app, state)
	wireWails(app, wins, sv, issues)
	sv.OpenKifuDB()
	sv.OpenStudyStore()
	wireCapture(sv)
	quit := newQuit(wins, sv)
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

// newApp は Wails のアプリを作り、Service を登録する。
func newApp(sv services, issues *ikkyokuapp.IssueService) *application.App {
	settingsSvc, captureSvc, positionSvc, trainingSvc, fontSvc, studySvc, analyzeSvc, kifuSvc, diagSvc := sv.Settings, sv.capture, sv.Position, sv.Training, sv.Font, sv.Study, sv.Analyze, sv.Kifu, sv.Diag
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
