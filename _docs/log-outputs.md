# log: どこに出るか・レベルの設定ファイル

**`Init` / `setup.go`（出口・ファイル名・残す日数・追従 / 診断 / USI の振り分け）・`ikkyoku-log.json` を触るときに読む。** `log/AGENTS.md` から分けた**制約**（「⚠️ …しないこと」）で、
⚠️ **自動では読まれないので、触る前に必ずここを開くこと**（索引は `log/AGENTS.md`。2026-12-25 に分けた）。

## どこに出るか（`Init`）

- **ファイル**: **一時ディレクトリの `ikkyoku`**（`DefaultDir`。`%TEMP%\ikkyoku`）の `ikkyoku_<日付>.log`
  （日ごと。**2 日（`CompressAfterDays`）前より前は `.log.gz` にし、90 日（`KeepDays`）より古いものは消す**。2026-11-08 に
  7 日から延ばした —— 圧縮で diag の 3MB が 0.28MB ほどになり、90 日でも 30MB ほど）。dev でも配る exe でも同じ場所（2026-10-11）。
  片付けは wenteasy/log v0.4.0 の `RollingFileWriter`（`tidy`。そのファイルを開いたときに別の goroutine で）。⚠️ **起動時の
  `removeOld` を消さないこと** —— 開かない名前（配る exe の diag・追従を切ってある日の follow）は wenteasy/log の片付けが走らない。
  ⚠️ **中継の録画と撮った画像の日数（7 日）は `KeepDays` と別**（`followcam` の `followRecordKeepDays`・`ikkyoku.CaptureKeepDays`。PNG は圧縮が効かない）
  それまでは実行ファイルの隣で 14 日残していたが、配る exe の置き場所に記録が溜まるうえ、何日も前の記録を掘って
  デバッグすることは無い。⚠️ **ログの書き出し先を実行ファイルの隣に戻さない**
- **追従のファイル**（2026-10-10）: `log.Follow.Info(...)` で出したものは
  `ikkyoku-follow_<日付>.log` **だけ**に出す（**コンソールにも本体のファイルにも出さない**。
  中継を追っているあいだ 1 周ごとに何行も出て、ターミナルが埋まったため）。
  ⚠️ **Warn 以上は本体（ファイルとコンソール）にも出す**（追従のファイルはふだん見ないので、警告を見落とさないため）。
  ⚠️ **追跡を始めた・止めたは本体にも 1 行ずつ出す**（2026-10-10。「中継の追跡を始めました／止めました」。`followcam` の
  `AnchorBoard` / `EndFollow` が `log.Info` でも出す）—— 本体だけ読んでいて、いつ追っていたかが分からなかった。
  ファイルは書いたときに作る（追わなかった日は無い）。古いものを消すのは本体と同じ。行には `logger=follow` が付く。
  ⚠️ **残すのは設定「中継の録画とログを残す（デバッグ）」（`followDebug`）が入っているときだけ**（2026-10-11。
  `Options.Follow` / `SetFollow`。切り替えたその場で効く。dev でも配る exe でもこの設定だけで決まる）。切ってあるときは
  ファイルを作らず、Warn 以上と始めた・止めたの 1 行だけが本体に出る（始めた・止めたは INFO なので、配る exe の既定では出ない）。⚠️ **切り替えは `switchHandler` で**
  （`log.Follow` は Init より前に作られた Logger で、書くたびに派生する。派生も同じスイッチを見る）
  **中継の追従（Phase 6）のログは `log.Follow` で出すこと**（`app/follow*.go`・`followcam` の追従の周）。
  `log.Follow` は `*slog.Logger` なので `Infof` や `Trace` は無い（`Info` / `Debug` / `Warn` / `Error`、それ以外の段階は `Log`）。
  振り分けは `setup.go` の `namedRouter`（Named が `WithAttrs` で付ける印で名前のファイルへ）。
  分ける名前を増やすなら `setup.go` の `separated` に足す
- **診断のファイル**（2026-10-10）: `log.Diag`（`Named("diag")`）は画面まわりの診断（心拍・ウィンドウの表示状態。
  「メイン画面が真っ黒になる」の再現待ち。`_docs/blackscreen.md`）。**Wails のログ（`Options.Logger`）と
  標準の `log` の出力（WebView2 の `[WebView2] Eval failed` などはここから出る）も `Init` がここへ向ける。**
  ⚠️ **dev のときだけ残す**（`Options.Diag`。`_cmd/ikkyoku` は `devBuild` を渡す）—— `ikkyoku-diag_<日付>.log` に
  **既定で Debug まで**（黒くなるのは長時間動かしたときだけなので、レベルを上げてから待つのでは間に合わない）。
  配るビルドでは**残さない**（ファイルも作らない）。どちらでも ⚠️ **Warn 以上は本体に出す**。コンソールには出さない。
  `loggers` に `diag` を書けばそのレベルが勝つ（書かなければ dev の既定の Debug）
- **USI のファイル**（2026-10-10）: `log.USI`（`Named("usi")`）はエンジンとの USI のやり取り
  （`analyze/usitap.go` が出す）。`ikkyoku-usi_<日付>.log` へ。コンソールには出さない。送った行・受けた行は INFO なので
  **配る exe の既定（NOTICE）では残らない**（2026-10-11。2026-10-10 は配るビルドでも残すとしたが、INFO は開発中の参考という
  線引きに揃えた。頻繁に起きるなら開発中に直す。要るときは画面で INFO に下げる）。
  ⚠️ **Warn 以上は本体にも出す**（エンジンを落とした、など）。`info` は Debug なので既定では出ない
  （困ったときは analyze が直前の行をまとめて出す。`loggers` に `usi` を DEBUG で書けば全部出る）
- **コンソール**: `Options.Console` のときだけ標準エラーにも。`_cmd/ikkyoku` が
  **ビルドタグ `production` が無いとき**（＝ `wails3 dev` / `go run`）に立てる（`devbuild.go` / `prodbuild.go`）
- **レベル**: 呼び出し元の**パッケージごと**。実行ファイルの隣に `ikkyoku-log.json` があれば読む
  （`Options.LevelsDir`。ログの書き出し先とは別。⚠️ **設定を一時ディレクトリに置かない** —— OS の掃除で消える）。
  無ければ既定（全体は `Options.Root`。`log/AGENTS.md` の「レベルの線引き」）。⚠️ **既定でライブラリを個別に絞らないこと** —— うるさいなら
  そのライブラリ側でレベルを下げる（engine の USI の送受信は engine 側で Debug にしてある）

```json
{
  "root": "INFO",
  "packages": [
    {"name": "github.com/ShinteLab/ikkyoku/app", "level": "DEBUG"},
    {"name": "main.(*CaptureService).noteQuiet", "level": "DEBUG"},
    {"name": "github.com/ShinteLab/engine", "level": "DEBUG"}
  ],
  "loggers": [
    {"name": "follow", "level": "DEBUG"}
  ]
}
```

`name` はパッケージのパスか関数まで含めた名前（`_cmd/ikkyoku` は `main`）。一番深く当たったものが効く。
**`loggers` は名前付きの Logger**（`log.Follow` は `follow`）。あれば呼び出し元のパッケージに関係なくそのレベルで、
無ければパッケージで決まる（追従のログは、残すあいだは INFO まで。`log/AGENTS.md` の「レベルの線引き」。追従だけ細かく見たいときは
`loggers` の `follow` を DEBUG にする）。
レベルは TRACE / DEBUG / INFO / NOTICE / WARN / ERROR（`INFO+2` のような slog の書き方も可）。
⚠️ 読めない設定は**使わずに既定で続ける**（起動の 1 行の `levels` にどれを使ったかが出る）。
起動の 1 行（「ログを開始しました」）はレベルに関係なく必ず残る。
