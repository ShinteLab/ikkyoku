package main

// メイン画面に落とされたファイル（棋譜・画像）を読む（`registerFileDrop`）。
// 2026-12-06 に _cmd/ikkyoku/main.go から分けた。

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	ikkyokuapp "github.com/ShinteLab/ikkyoku/app"
	"github.com/ShinteLab/ikkyoku/log"
)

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
