package main

// ファイル選択ダイアログ（`pickFile`）と、その結果を揃える `dialogPath`。
// 2026-12-06 に _cmd/ikkyoku/main.go から分けた。

import (
	"fmt"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	ikkyokuapp "github.com/ShinteLab/ikkyoku/app"
)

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
		if dir := existingDir(startDir); dir != "" {
			dlg.SetDirectory(dir)
		}
		// filters は「表示名, ワイルドカード」の対で来る。
		// ⚠️ **端数は捨てる**（対になっていない指定でダイアログを壊さない）。
		for i := 0; i+1 < len(filters); i += 2 {
			dlg.AddFilter(filters[i], filters[i+1])
		}
		return dialogPath(dlg.PromptForSingleSelection())
	}
}

// existingDir は dir が実在するディレクトリならそのまま、無ければ空文字を返す。
//
// ⚠️ **ダイアログの `SetDirectory` へ渡すパスは必ずこれを通すこと。** Windows は無いフォルダを
// 渡すと**窓を開かずにエラーを返す**（"GetFileAttributesEx …: The system cannot find the file
// specified."）。撮った画像の置き場所は**一度撮るまで無い**ので、初めて使う人は
// 「画像ファイルを読み込む」を必ず開けなかった（2026-12-26 に v0.9.0 の試しで判明）。
// 空文字なら Windows が前回の場所か既定の場所から開く。
func existingDir(dir string) string {
	if dir == "" {
		return ""
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return ""
	}
	return dir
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
