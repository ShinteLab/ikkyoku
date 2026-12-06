package log

// アプリ（_cmd/ikkyoku）の起動でログを用意する口（`InitApp`）と、設定「ログの細かさ」を当てる口（`ApplyLevelSetting`）。
// 2026-12-06 に _cmd/ikkyoku/main.go から移した。

import (
	"io"
	"os"
	"path/filepath"
)

// ログは一時ディレクトリの ikkyoku（ikkyoku_<日付>.log。2026-10-11 に実行ファイルの隣から移した。
// 2 日前より前は gzip にし、90 日で消す。2026-11-08）。
// wails3 dev のときはコンソールにも出す（追従のログは出さない）
// （consoleLog。_cmd/ikkyoku の devbuild.go / prodbuild.go が console として渡す）。⚠️ **書けなくても起動は止めない。**
// 画面まわりの診断（心拍・表示状態・Wails と WebView2 のログ）は dev のときだけ
// ikkyoku-diag_<日付>.log に残す（devBuild。黒い画面の再現待ち。_docs/blackscreen.md）。
// 中継の追従（ikkyoku-follow_<日付>.log）は設定「中継の録画とログを残す（デバッグ）」のときだけ（下で設定を読んでから入れる）。
// レベルの設定（ikkyoku-log.json）は今までどおり実行ファイルの隣に置く。
// 全体の既定のレベルは dev で INFO、配る exe で NOTICE（2026-10-11。INFO は開発中に参考になるもの、
// NOTICE は常に残しておきたいもの）。画面の設定「ログの細かさ」は設定を読んでから当てる（ApplyLevelSetting）。
//
// InitApp はログを用意する（main の最初。⚠️ **書けなくても起動は止めない**）。
// dev はビルドタグで決まる開発ビルドか（`devBuild`）、console はコンソールにも出すか（`consoleLog`）。
func InitApp(dev, console bool) (io.Closer, error) {
	logOpts := Options{Console: console, Diag: dev, Root: LevelNotice}
	if dev {
		logOpts.Root = LevelInfo
	}
	if exe, err := os.Executable(); err == nil {
		logOpts.LevelsDir = filepath.Dir(exe)
	}
	logCloser, logErr := Init(logOpts)
	if logErr != nil {
		Warn("ログの準備で問題がありました", "error", logErr)
	}
	return logCloser, logErr
}

// ApplyLevelSetting は設定「ログの細かさ」を当てる（起動時と切り替えたとき。`SettingsService.OnLogLevel`）。
// 空・読めない値は画面では決めない（ikkyoku-log.json の root、無ければビルドの既定）。
func ApplyLevelSetting(v string) {
	if l, err := ParseLevel(v); v != "" && err == nil {
		SetRootLevel(&l)
	} else {
		SetRootLevel(nil)
	}
	shown := v
	if shown == "" {
		shown = "既定"
	}
	Notice("ログの細かさを設定しました", "設定", shown, "全体", RootLevel().String())
}
