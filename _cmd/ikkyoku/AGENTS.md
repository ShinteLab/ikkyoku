# _cmd/ikkyoku の AGENTS.md

**Wails3 GUI アプリ。ここに置くのは「Wails の口が要るもの」だけ。**
Service は `ikkyoku/app`、枠の幾何は `ikkyoku/guide`、画面は `frontend/src/AGENTS.md`。
⚠️ **残っているのは main・`CaptureService`・ウィンドウ／Win32 まわりだけ。**
中継を追うときの撮る側（ふるい・速い経路・録画）は `ikkyoku/followcam`（2026-11-13 に移した。ここから渡すのは枠の矩形・訂正した 1 枚・エンジンの優先度の口だけ。`NewCaptureService`）。

## ⚠️ 触る前に読む文書（**自動では読まれない**）

**このディレクトリの制約は、話題ごとに `_docs/cmd-*.md` へ分けてある**（2026-09-28。
1 枚で 656 行あった）。**触るものから文書を引き、開いてから直すこと。**

| 触るもの | 読む文書 |
|---|---|
| **`_cmd/ikkyoku/` のどのファイルでも**（まず該当する 1 行を引く。起動の手順の順番・焼き込み・版・テストの意図もここ） | `_docs/cmd-files.md` |
| ウィンドウの生成・起動時に出す窓・Frameless・窓の位置と大きさ（`windowsetup.go` / `windowhooks.go` / `window.go`）・**メイン画面が真っ黒になる**・**起動で黙って消えない**（`fatal.go` / `ikkyoku/app` の `startupissues.go`） | `_docs/cmd-windows.md` |
| 枠の透過・素通し・移動とリサイズ・**キャプチャ領域（物理ピクセル・HWND）**・**枠の下の帯**（`SetFrameFooter`）（`native_windows.go` / `capture_windows.go` / `captureservice.go` の `captureRegion`） | `_docs/cmd-frame.md`（寸法と幾何は `guide/AGENTS.md`） |
| 撮る・中継を追う（枠の札）・画像ファイル・撮った画像のパス・ホットキー（`captureservice.go`）。ふるい・速い経路・録画は `followcam/`（同じ文書） | `_docs/cmd-capture.md`（調整とデバッグはスキル `ikkyoku-follow`） |
| モジュールの構成・Wails の版・**`react-dom` を戻さない**（アイコンは `iconMarkup()` を通す） | `_docs/cmd-wails.md` |

## 置くものの線引き

- Wails 依存は `_cmd/ikkyoku/` にのみ置く（`ikkyoku` 側は触らない）。
  `Capture` / `SavePNG` / `DefaultOutDir` / `ParseHotkey` / `DefaultHotkey` を
  そのまま import して使っており、ロジックを再実装していない
- ⚠️ **ここに置くのは「Wails の口が要るもの」だけ**（2026-09-04）。
  **7,380 行 / 22 ファイル → 2,745 行 / 7 ファイル**まで減らしてある（2026-09-08 に
  切り離した窓のぶんで少し戻った）。Service は `ikkyoku/app`、
  枠の幾何は `ikkyoku/guide` にあり、**残っているのは main・`CaptureService`・
  ウィンドウ／Win32 まわりだけ**。
  - **Wails の口は関数で渡す。** `SettingsService.PickFile`（ダイアログ。実体は
    `dialog.go`）と `AnalyzeService.Emit`（イベント。`app.Event.Emit` の薄い包み）。
    ⚠️ **どちらも nil で動くこと**（設計原則3。ダイアログが無くてもパスは手で打てるし、
    イベントを捨てても解析は進む）
  - ⚠️ **ファイルダイアログの結果は必ず `dialogPath`（`dialog.go`）を通すこと**（2026-11-15）。
    Wails v3.0.0 は Windows だけ取り消しを「cancelled by user」のエラーで返すので、
    通さないと取り消しただけで画面にエラーが出る。`FilePicker` の約束は「取り消し = 空文字・nil」
  - ⚠️ **ファイルダイアログには必ず親のウィンドウを付けること**（`beginDialog` → `AttachToWindow`）。
    Go から出すダイアログには Wails が親を付けないので、付けないと前の位置に出て幾つも開ける。
    呼び出し元は ctx で届くので、ダイアログを開く Service のメソッドは先頭の引数を `context.Context` にする
  - ⚠️ **`CaptureService` だけが残っているのは、ウィンドウと HWND を触るから**
    （枠の表示/非表示・素通し・自分を隠して撮る・メイン画面の塗り潰し）。
    **他の 9 つとは関数フックでしか繋がっていない**ので、ここだけ独立している
  - ⚠️ **`main` から呼ぶ口は `//wails:ignore` を付けて公開する**
    （`SettingsService.Config` / `KifuService.Open` / `Close` /
    `AnalyzeService.Close`）。**付けないと bindings に出てフロント API になる**

## テスト（`go test .`）

意図は `_docs/cmd-files.md` の「テスト」。⚠️ **実行するとクリップボードの中身が置き換わる。**
