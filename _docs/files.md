# ファイル構成の詳しい表と依存

**ルートの `AGENTS.md` から分けた**（2026-12-25）。**ルートパッケージ（`ikkyoku`）・`_cmd` のコマンド・外のモジュールへの依存を触るときに読む。**
設定（`config/`）は `config/AGENTS.md`、ログ（`log/`）は `log/AGENTS.md`。

## ファイル

| 場所 | 役割 |
|---|---|
| `capture.go` / `region.go` / `save.go` / `hotkey.go` | キャプチャの中核・`ParseRegion`・PNG 保存・`ParseHotkey` |
| `diff.go` | **撮った 2 枚がどれくらい違うか**（`FrameDiff`。追従のふるい）と、**マスごとにどれくらい違うか**（`CellDiff`。追従の速い経路。露出の揺れを打ち消す）。**測るだけ**で、しきい値は呼ぶ側（`_cmd/ikkyoku` の `gate`）。⚠️ **盤の矩形を渡すこと**（画面全体だと秒読みで毎周「変化あり」になる） |
| `piecesim.go` | **2 つのマスに写った駒の見た目の近さ**（`PieceSimilarity`。明るさの正規化相互相関。成・不成の証拠。2026-10-07）。**測るだけ**で、しきい値と将棋の知識は `app`。⚠️ **測れないとき（一様なマス・はみ出し）は false**（「似ていない」にしない） |
| `recognize/` | 画像 → 盤面（`suteme` を呼ぶだけ）・盤の矩形を探す `DetectRegion`・マスごとの読みの確かさ `CellConfidence`・**認識器の 3 段から 1 組を選んで読む `LoadSources`** |
| `position/` | **「とある局面」**（訂正の操作・手番・駒台・SFEN・`Rotate180`・手の木 `Study`・棋譜の取り込み・新規対局・`Connect`）。画像を知らない |
| `legal/` | 合法手生成のラッパ（`engine` を呼ぶのはここだけ） |
| `analyze/` | 確定した局面 → 評価値（同梱 / 外部エンジン・先手視点・勝率の式）。**正式な SFEN を要求するのはここだけ** |
| `usi/` | **同梱エンジンの口**（同一プロセスの `engine` を `io.Pipe` で USI として繋ぐ。エンジンのパスが空のときに通る。今は残す・いつか消す） |
| `app/` | **フロントに公開する Service 9 つ**（設定・訂正・解析・棋譜・駒の字・学習送信・計測・**問題の一覧**）。`app/AGENTS.md` は索引で、制約は `_docs/app-*.md` |
| `guide/` | ガイド枠の寸法と幾何（自動フィット。ウィンドウにも Wails にも依存しない） |
| `followcam/` | **中継を追うときの撮る側**（2026-11-13 に `_cmd/ikkyoku` から移した。ふるい・速い経路の変わったマス・81 マスの読み・録画・追う 1 回の持ち物）。局面を知らない・Wails に依存しない。`app` の中継セッションが `FollowCamera` として使う |
| `piecefont/` / `training/` | 端末のフォントから駒の字を焼く / 訂正した局面を `suteme` へ登録するクライアント |
| `_cmd/ikkyoku/` | **Wails3 アプリ**（独立したネストモジュール。**Wails の口が要るものだけ**。CLI は無い）。ウィンドウ 5 枚（枠 / メイン画面 / 評価値グラフ / 候補手 / 手順）・キャプチャ領域は枠のクライアント矩形そのもの。`_cmd/ikkyoku/AGENTS.md`、画面は `_cmd/ikkyoku/frontend/src/AGENTS.md` |
| `_cmd/build.go` | **版上げ・ビルド情報の反映・常用場所への配置・タグ**（wails3 スキルの標準。`go run ./_cmd/build.go`。使い方はスキル `ikkyoku-build`）。標準ライブラリだけで書く |
| `.github/workflows/release.yml` / `INSTALL.md` / `_cmd/starter-model.txt` | 公開する zip を作る Actions / 使う人向けの入れ方と初回起動の警告 / **公開する exe に焼き込む入門用モデルの番号** |
| `_cmd/licenses.go` / `_cmd/licenses/` | **公開する zip に入れるライセンス表記を作る**（`build.go dist` が呼ぶ。何が入っているかは、できた exe から読む）/ 文がどこにも付いてこないものの写し。スキル `ikkyoku-build` の「ライセンス表記」 |
| `_cmd/ikkyoku-trim/` | **録画した動画を、盤が変わった前後だけに詰める開発用のコマンド**（2026-10-11。ルートモジュールの中・Wails を使わない・ffmpeg を外から呼ぶ）。ikkyoku アプリとは関わらない。`_cmd/ikkyoku-trim/README.md` |

## 依存

| 依存 | 何に使うか |
|---|---|
| `github.com/kbinani/screenshot` | 画面キャプチャ（Windows は GDI 直呼び） |
| `golang.design/x/hotkey` | グローバルホットキー（Windows は `RegisterHotKey` 直呼び。cgo が要るのは macOS だけ） |
| `github.com/ShinteLab/suteme` | 盤面認識（`recognize` が使う） |
| `github.com/ShinteLab/engine`（`/search`） | ①**同梱エンジン**（`usi/local.go`。今は残す・いつか消す。条件は `usi/AGENTS.md`）②**合法手生成**（`legal/`。消えない）。⚠️ **解析を engine の直呼びに戻さないこと** |
| `github.com/ShinteLab/core` | `<shogi-board>` の配信・`core/sfen` / `core/usi` / `core/kifu` / `core/shogifont` |
| `github.com/ShinteLab/kicho` | **棋譜データベース**（棚・取得・KIF の文字コード判別）。`goja` / `modernc.org/sqlite` などを持ち込む（全部 PureGo。そのぶん exe が膨らむ） |
| `github.com/wenteasy/log` | **ログの土台**（`log/` が使う。ハンドラ・日ごとのファイル・パッケージごとのレベル）。タグで引く（replace ではない） |
