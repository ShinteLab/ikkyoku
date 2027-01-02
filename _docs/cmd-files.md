# _cmd/ikkyoku: ファイルごとの役割と制約

**`_cmd/ikkyoku/` の `.go` を触るとき（そのファイルの行だけ引けばよい）に読む。** `_cmd/ikkyoku/AGENTS.md` から分けた**制約**（「⚠️ …しないこと」）で、
⚠️ **自動では読まれないので、触る前に必ずここを開くこと**（索引は `_cmd/ikkyoku/AGENTS.md`。2026-12-25 に分けた）。

| `_cmd/ikkyoku/` のファイル | 役割 |
|---|---|
| `main.go` | **起動の手順（`main()`）と Service の登録（`newApp`）だけ**（2026-12-06。ほかは下の `wire.go` などへ、Wails の要らないものは `ikkyoku/app`（`startup.go` / `startupissues.go`）・`ikkyoku/log`（`appinit.go`）・ルートの `hotkey.go` へ移した）。⚠️ **ロジックをここへ戻さない** —— ここに置くのは実行と Wails の実装だけ。⚠️ **`main()` は手順を関数で並べただけ**（2026-11-13 に割った。`log.InitApp` → `app.NewStartupIssues` → `newServices` → `newApp` → `newAppWindows` → `wireWails` → `OpenKifuDB` → `OpenStudyStore` → `wireCapture` → `newQuit` → `registerHooks` → `startRecognizer` → `watchMainReveal` → `app.Run`）。⚠️ **呼ぶ順番を変えない**（フックの差し込みと起動時の設定の流し込みは、順番が変わると黙って効かなくなる）。⚠️ **Service の実体は `ikkyoku/app`**（`application.NewService()` は任意のパッケージの値を取れる）。⚠️ **import は別名にしてある** —— パッケージ名 `app` が `application.App` の変数 `app` とぶつかる |
| `wire.go` | **Service と Wails の口・`CaptureService` を繋ぐ**（`newServices` / `wireWails` / `wireCapture` / `newQuit` / `startRecognizer` / `watchMainReveal`）。Service の組み立て・棚と控えを開く・終了の後始末の中身は `ikkyoku/app` の `Services`（`startup.go`）。⚠️ **繋ぐ順番を変えない**（起動時の設定を入れてから `applyClickThrough` を呼ぶ、など）。⚠️ **終了は窓の位置を保存してから `Services.Close`** |
| `windowsetup.go` / `windowhooks.go` | ウィンドウ 5 枚の生成（`newAppWindows` / `new*Window`）と、フック（`register*Hooks`・位置の保存 `saveWindowState`・ホットキー `registerHotkey`。表記の変換は `ikkyoku.HotkeyAccelerator`）。制約は `_docs/cmd-windows.md` |
| `filedrop.go` | **メイン画面に落とされたファイル**を落ちた群で振り分ける（棋譜 / 画像。`registerFileDrop`）。`_docs/cmd-capture.md` |
| `dialog.go` | ファイル選択ダイアログ（`pickFile`。`app` へ `FilePicker` として差し込む）と、⚠️ **取り消しを空文字に揃える `dialogPath`**、⚠️ **親のウィンドウを決めて連打を止める `beginDialog`** |
| `assets.go` | 埋め込んだフロントのバンドルと、`/shinte-web/`（core/web の共有資産をコピーせずに配る）の配信 |
| `captureservice.go` | Wails にバインドする Service。**ウィンドウと HWND を触るのでここに残っている**。⚠️ **型は 1 つのまま、メソッドを役割ごとのファイルに分けてある**（2026-11-13。⚠️ **複数の Service に割らない**（フロントの API になっている）・⚠️ **`mu` は 1 つ**）。このファイルは型・`NewCaptureService`・撮る（`Capture`）・**画像ファイルの読み込み `OpenImage`**・撮る範囲（`captureRegion`）。⚠️ **撮る（`Capture`）と読み込む（`loadImage`）は `deliver` で合流する** —— そこから先（サムネイル・`capture:shot` / `capture:done`・認識）は 1 本だけ。⚠️ **寸法と幾何は `ikkyoku/guide`**（`captureRegion` はそれを使って HWND の矩形から領域を出すだけ） |
| `capture_recognizer.go` | `CaptureService` のうち**認識器の設定と読み直しの口**（`ReloadRecognizer` / `Recognizer` / `apply*`）。⚠️ **3 段のどれを使うかを決めて読むのは `recognize.LoadSources`**（2026-11-13 に移した）。ここは設定の 3 つと直近の結果を持って渡すだけ。`RecognizerStatus` は `recognize` の型エイリアス |
| `capture_window.go` | `CaptureService` のうち**ウィンドウ**（枠とメイン画面を出す・隠す・終了(`Quit`)・メイン画面の塗り潰し・素通しの見張り `watchCursor`・**枠の下の帯** `SetFrameFooter`）。⚠️ **名前を `_windows` で終わらせない**（Go が Windows 専用と読む。2027-01-02 に改名）。制約は `_docs/cmd-windows.md` / `_docs/cmd-frame.md` |
| `capture_fit.go` | `CaptureService` のうち**ガイド枠の自動フィット**（`FitFrame`・自分を隠して撮る `captureWithoutSelf`）。⚠️ **探す段取り（枠の内側 → 小さすぎたら捨てる → 画面全体）は `guide.FindBoard`**（2026-12-06 に移した。ここは撮る口と盤を探す口を渡すだけ） |
| `capture_panes.go` | `CaptureService` のうち**切り離した窓**（評価値グラフ・候補手・手順）の出し入れ（`SetStudyTabActive` / `syncPaneWindows` / `maskWindows`）。制約は `_docs/ui/detach.md` |
| `enginepriority.go` | **追っているあいだ盤の読みを優先する**（設定 `followFirst`。2026-10-07）の判断。外部エンジンの優先度を下げる・戻す（Win32 は `native_windows.go` の `setEnginePriority`）。制約は `_docs/cmd-capture.md` |
| `window.go` | ウィンドウの位置・サイズ。**永続化**（`app-window.json`・既定値・画面内へのクランプ。2026-12-06 に中身を `guide/windowstate.go` へ移した。ここに残るのは画面の作業領域を Wails から取る `clampToScreen` だけ）と**追跡**（動くたびに記録。⚠️ **終了時には `Position()` を読めない**）の 2 つ。⚠️ **5 枚ぶん**（枠・メイン画面・**評価値グラフ**・**候補手**・**手順**）。⚠️ **古いファイルには `graph` / `side` / `moves` が無い**ので既定に倒すこと（倒さないと大きさ 0 の窓が出る） |
| `native_windows.go` | **Win32 の直呼び**（`golang.org/x/sys/windows` の LazyProc。**cgo を使わないための層**）。①ウィンドウの矩形 ②枠の素通し（`WS_EX_TRANSPARENT`）とカーソル ③画像を CF_DIB でクリップボードへ ④**メッセージボックス**（`fatal.go` が使う。WebView2 にも Wails にも頼らない）。⑤**重なりの順**（`placeBehind`。切り離した窓をメイン画面のすぐ後ろへ回す。`registerPaneRaise`）。⚠️ **ここに判断を書かないこと** —— 付け外しの判断は `captureservice.go` の `watchCursor`、寸法は `ikkyoku/guide` |
| `fatal.go` | **続けられなくなったときの最後の口**（2026-10-04）。Wails の致命的なエラー（`Options.ErrorHandler`）と main の panic を**OS のメッセージボックス**で出してから終わる。⚠️ **箱にするのは `*application.FatalError` だけ**（致命的でないエラーも同じ口に来る）。⚠️ **起動はできるが足りないものはここに来ない**（`ikkyoku/app` の `startupissues.go` → ⚠）。`_docs/cmd-windows.md` の「起動で黙って消えない」 |
| `native_other.go` | 上のスタブ（Windows 以外）。**呼ばれたらエラーを返すだけ。** ⚠️ **関数を足したら両方に足すこと** |
| `embedmodel_on.go` / `embedmodel_off.go` / `model/` | **認識器の焼き込み**（2026-10-04 に `recognize` から移した）。`-tags embedmodel` のときだけ `model/`（手元のモデル）を `go:embed` し、`main` が `recognize.SetEmbedded` で渡す。`model/` の中身は suteme の配布用の書き出し（`go run ./_cmd/suteme-training -export -gzip -out <ここの model>`）。⚠️ **`model/` はフォルダごと git に入れない**（`.gitignore`）・⚠️ **ビルドで suteme を見ない**（入れ替えは suteme で書き出すか `build:embed MODEL_DIR=`。写すのは `_cmd/build.go` の `model`）。理由は `_docs/design-capture.md` の「決定: 認識器は 3 段」 |
| `version` | **アプリのバージョン（唯一の正）**。`main.go` が `//go:embed` で焼き込む。⚠️ **手で書き換えない** —— ルートで `go run ./_cmd/build.go versionup` を使う（`config.yml`・`package.json`・各 OS のファイルへも伝播させる。手順はスキル `ikkyoku-build`） |
| `appversion.go` | **画面とログに出す版**（`displayVersion`）。`wails3 dev` は `次の版+DEV`、`build.go install` は `次の版+Local`、配るビルドは `version` のまま。⚠️ **印はビルドのときに埋め込む**（`build/<OS>/Taskfile.yml` の `BUILD_INFO` → `_cmd/build.go ldflags`）。⚠️ **Wails を上げて Taskfile を作り直したら `BUILD_INFO` と `LDFLAGS` を足し直す** |
| `devbuild.go` / `prodbuild.go` | **ログをターミナルにも出すか**（`consoleLog`）と、**開発ビルドか**（`devBuild`。ログの既定のレベルなど）。ビルドタグ `production` が無い（＝ `wails3 dev`）ときだけ出す。⚠️ **判定はビルドタグで**（配る exe は `-H windowsgui` で標準エラーの行き先が無い）。ログ本体は `log/AGENTS.md` |
| `frontend/src/*.ts` | **画面。⚠️ 一覧と制約は `_cmd/ikkyoku/frontend/src/AGENTS.md`**（そこから `_docs/ui/*.md` と、ファイルごとの制約の `_docs/ui/files-*.md` を引く） |

## テスト（`go test ./...`）

⚠️ **ここに書いてあるのは「何の歯止めか」。消すときはその歯止めが要らなくなったのかを先に確かめること。**

- `clipboard_roundtrip_windows_test.go` — クリップボードに載せた CF_DIB を読み返し、
  ヘッダ・ボトムアップの行順・BGR の並びを検証する。手で組み立てたバイト列なので、
  貼り付け先で初めて気づくより往復で確かめるほうが速い。
  **実行するとクリップボードの中身が置き換わる**（`cd _cmd\ikkyoku; go test .`）
- `capture_panes_test.go` — 切り離した窓の出し入れの判断（`paneStep`。macOS は `IsVisible()` の意味が違う）と、ドックへ戻す口が設定のロックで止まらないこと。
- `anchor_test.go` — **追う盤（マスタ）に使う 1 枚の控え方**（2026-10-09。`SetFollowShot` / `noteShot`。決め方 `PickAnchor` と、ふるい・速い経路・録画のテストは `followcam/AGENTS.md`）。
  ⚠️ 歯止めは —— **訂正してから追うなら押した瞬間の 1 枚ではなく訂正した 1 枚にすること**（盤が映っていなくても始める）・
  **今の根を採った 1 枚のときだけ使うこと**・**撮ったあとに枠が動いていたら使わないこと**・
  **盤の取れなかった 1 枚を採ったら前の 1 枚の盤を使わないこと**
- `fatal_test.go` — **続けられないときの箱の文面**（`fatalMessage`）と **⚠ の合わせ方**
  （2026-12-06 に ⚠ の合わせ方 `SyncRecognizerIssue` / `SyncKifuDBIssue` のテストは `app/startupissues_test.go` へ移した）。⚠️ 歯止めは —— **WebView2 が原因なら
  名指しすること**（利用者が自分で直せる唯一のもの）・**panic のスタックを箱に全部載せない
  こと**・**直ったら ⚠ から消えること**・**帯の判定データは駒種の推論器と別の問題として
  出すこと**（直す場所を間違えないように）
- `publicmodel_test.go` — **公開用のビルドが、描いた盤だけのモデルしか通さない**こと・取ってきた入門用モデルが決めたものと違えば止まること・**手元へ写すときに前のモデルを残さず、手元そのものを指しても消さない**こと（`../build.go` の `checkmodel`・`fetchmodel`・`model` を外から呼ぶ）
- `licenses_test.go` — **ライセンス表記（`../licenses.go`）が、表記の無いものを見つけたら止まる**こと（作り物のアプリで見る）
- `embedmodel_test.go`（`-tags embedmodel` のときだけ）— **焼き込んだ `model/` が実際に認識器として
  組み立てられること**。go:embed はファイルがあれば通るので、中身が壊れていても（gzip でない・
  版が違う）ビルドでは気づけない。**配布ビルドの前に `go test -tags embedmodel -skip Clipboard .`**
- 認識器の 3 段（見る順と落ち方）のテストは **`recognize/sources_test.go` / `sources_internal_test.go` へ移した**
  （2026-11-13。ルートの `go test ./...` に入る）。歯止めの中身は `_docs/recognize-sources.md`
