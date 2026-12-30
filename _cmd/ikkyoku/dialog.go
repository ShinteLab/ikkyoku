package main

// ファイル選択ダイアログ（`pickFile`）と、その結果を揃える `dialogPath`。
// 2026-12-06 に _cmd/ikkyoku/main.go から分けた。

import (
	"context"
	"fmt"
	"os"
	"sync"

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
//
// main は呼び出し元のウィンドウが ctx から分からないときの親（`beginDialog`）。
func pickFile(a *application.App, main application.Window) ikkyokuapp.FilePicker {
	return func(ctx context.Context, title, startDir string, filters ...string) (string, error) {
		if a == nil {
			return "", fmt.Errorf("ダイアログを開けません")
		}
		owner, end, ok := beginDialog(ctx, main)
		if !ok {
			return "", nil // もう開いている。取り消しと同じ扱い
		}
		defer end()
		dlg := a.Dialog.OpenFile().AttachToWindow(owner)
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

// dialogGuard は、同じウィンドウから幾つもダイアログを開かないようにする。ゼロ値のまま使える。
//
// 親を付けたダイアログは、出ている間は親のウィンドウを操作できなくする。
// ただし、ボタンを押してからダイアログが出るまでは少し間があり、その間の連打で 2 つ目が開く。
type dialogGuard struct {
	opened sync.Map // key: ウィンドウの ID
}

// begin は windowID のウィンドウでダイアログを開き始める。もう開いていれば false。
// true のときは、ダイアログが閉じたら end を呼ぶ。
func (g *dialogGuard) begin(windowID uint) (end func(), ok bool) {
	if _, loaded := g.opened.LoadOrStore(windowID, struct{}{}); loaded {
		return nil, false
	}
	return func() { g.opened.Delete(windowID) }, true
}

// openDialogs はダイアログを開いているウィンドウ（`beginDialog`）。
var openDialogs dialogGuard

// beginDialog はダイアログの親にするウィンドウ（呼び出し元。分からなければ main）を返す。
//
// ⚠️ **ダイアログには必ず `AttachToWindow` でこれを付けること。** Wails は Go から出すダイアログに
// 親を付けない。付けないと OS が覚えている前の位置に出て、元の画面を操作できるまま幾つも開ける。
// 呼び出し元は Wails が ctx に入れる（先頭の引数が `context.Context` のメソッドに渡る。bindings の引数には出ない）。
//
// ok が false なら、そのウィンドウではもう開いている（ダイアログが出る前の連打）。取り消しと同じ扱いにする。
// true のときは、ダイアログが閉じたら end を呼ぶ。
func beginDialog(ctx context.Context, main application.Window) (owner application.Window, end func(), ok bool) {
	owner, ok = ctx.Value(application.WindowKey).(application.Window)
	if !ok {
		owner = main
	}
	end, ok = openDialogs.begin(owner.ID())
	return owner, end, ok
}
