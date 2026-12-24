# log の AGENTS.md

**ikkyoku のログ。** ikkyoku のコードは `log.Info(msg, "key", v)`（slog と同じ形）・
`log.Infof(format, ...)`（printf）などで出す。土台は `github.com/wenteasy/log`（v0.3.1〜。古いファイルの圧縮・削除は v0.4.0〜）。
作り方の決まりごとの正は wenteasy/log の README「使う側のやり方（自分の log パッケージを作る）」（ひな形・よくある間違い）。README のひな形はこの `log/` の基本の部分（出す関数・`Init`）を元にしている。名前付きの Logger の振り分けなど、README に無いものもある（`log/TODO.md`）。アプリだけなので `SetLogger` は無い。

| ファイル | 役割 |
|---|---|
| `log.go` | 出す関数（Trace / Debug / Info / Notice / Warn / Error と `…f`）と、**中継の追従のログ `log.Follow`・画面の診断のログ `log.Diag`**（wenteasy/log の名前付きの Logger `Named`。`*slog.Logger`）。出口は `slog.Default()` |
| `setup.go` | `Init`。出口を組んで `slog.Default()` を向ける（main の最初に 1 回）。`Dir` はログを書いている場所（**書けていなければ空**。画面の ⚠ に出す） |
| `crash.go` | `CatchCrash`（2026-10-04）。**異常終了（panic・ランタイムの致命的なエラー）の内容をログの隣の `ikkyoku_crash.log` にも書かせる**（`debug.SetCrashOutput`）。前回の記録が残っていれば `ikkyoku_crash_<日時>.log` に改名して返す（＝次の起動の ⚠「前回は異常終了しました」）。⚠️ **改名すること**（作り直すと前回の記録が消える）。⚠️ **書けなくても起動は止めない** |

## ⚠️ 触る前に読む文書（**自動では読まれない**）

| 触るもの | 読む文書 |
|---|---|
| 出口（`Init`・ファイル名と置き場所・残す日数・コンソール）・名前付きの Logger の振り分け（`log.Follow` / `log.Diag` / `log.USI`）・**`ikkyoku-log.json` の書き方** | `_docs/log-outputs.md` |

出すときに要るのはこれだけ: **中継の追従は `log.Follow`、画面まわりの診断は `log.Diag`、エンジンとの USI は `log.USI`、
ほかは `log.Info` など**（それぞれ別のファイルへ行き、Warn 以上は本体にも出る）。

## レベルの線引き（2026-10-11）

- **INFO は開発中に参考になるもの、NOTICE は常に残しておきたいもの。** 全体の既定は **dev で INFO、配る exe で NOTICE**
  （`Options.Root`。`_cmd/ikkyoku` が `devBuild` で選ぶ）。配る exe には NOTICE 以上と警告だけが残る
- **NOTICE にするのは「どれで動いたか」と起動・終了の区切りだけ**: 起動した版（「ikkyoku を起動します」）・終了・
  認識器・棋譜データベース・繋いだエンジン・デバッグの設定（中継の録画とログ）・ログの細かさ。⚠️ **「念のため常に出す」で
  NOTICE に上げないこと** —— それなら全部出せばよい、になる。何か起きたと分かるものは WARN で出す
- **全体のレベルは 画面の設定「ログの細かさ」（`SetRootLevel`。設定 `logLevel`）> `ikkyoku-log.json` の `root` >
  `Options.Root` の順**（`levelState`）。画面で変えるのは全体だけで、ファイルのパッケージごと・名前付きの Logger ごとの
  指定はそのまま効く。切り替えたその場で効く
- ⚠️ **追従のログを残すあいだ（`SetFollow`）は追従の行を INFO まで出す**（`min(INFO, 全体)`。追従の行は INFO なので、
  配る exe の NOTICE のままでは何も残らない）。`loggers` に `follow` があればそちらが勝つ。⚠️ **追従のレベルはパッケージごとの
  指定では変わらない**（細かくするなら `loggers` の `follow` か、画面で全体を DEBUG に）

## ⚠️ 崩さないこと

- ⚠️ **Logger を引数で配らないこと。** 呼び出し元のパッケージは記録の位置（PC）から分かり、
  レベルはパッケージごとに絞れる。Service に `*slog.Logger` のフィールドを足さない
- ⚠️ **出す関数の中で別の関数を挟まないこと**（`output` は公開関数から直接呼ぶ）。
  記録の位置を段数で数えているので、挟むと全部のログがこのパッケージから出たことになり、
  パッケージごとのレベルが効かなくなる。**wenteasy/log の `Info` などを包まない**のも同じ理由
- ⚠️ **ikkyoku を使う側に、このパッケージの型を求めないこと。** レベルは `slog.Level`、
  出口は `slog.Default()` のまま。**ライブラリ（kicho など）へ渡すのも標準の `*slog.Logger`**
  （`slog.Default()`）。ライブラリはレベルを持たず、パッケージごとのレベルで絞る
- ⚠️ **ログが書けなくてもアプリは動かす**（設計原則3）。`Init` はファイルを作れなくても
  出せる出口だけで組み、理由をエラーで返す（起動は止めない）
- ⚠️ **配る exe（`-H windowsgui`）には標準エラーの行き先が無い。** 見える場所はファイルだけ

## テスト（`go test ./log/`）

`crash_test.go` —— 前回の記録を改名して残すこと・空のファイルは異常終了と見なさないこと・
古いログの片付けが記録を消さないこと・`Dir` が書けているときだけ場所を返すこと。
`log_test.go` —— ファイルに出ること・**`log.USI` が USI のファイルにだけ出ること（Warn 以上は本体にも）**・**`log.Follow` が追従のファイルにだけ出ること（`With` で派生しても。Warn 以上は本体にも）・
`loggers` の `follow` で追従だけレベルを変えられること・追従のファイルは書くまで作らないこと・
**設定で切ってあれば追従のファイルを作らず（Warn 以上だけ本体）、切り替えたその場で効くこと**（`TestFollowSwitch`）・
**レベルの設定は `LevelsDir` から読むこと**（`TestLevelsDir`）・
**全体のレベルが 画面 > ファイルの root > Options.Root の順で決まり、画面の設定がその場で効くこと**（`TestRootLevelOrder`）・
**追従のログを残すあいだは、全体が WARN でも追従の行が INFO まで出ること**（`TestFollowLevelWhenOn`）・**90 日を過ぎたものだけ消し、`.log.gz` も、開かない名前のファイルも消すこと**（`TestRemoveOld`）・**今日と昨日はそのまま、それより前を `.log.gz` にすること**（`TestCompressOld`）・
**診断は dev では Debug まで診断のファイルに残り（標準の log も）、配るビルドでは残らず Warn 以上だけ本体に出ること・
`loggers` に `diag` が無ければ dev の既定が残ること**・**呼び出し元のパッケージでレベルが決まること**
（ここの関数を通しても位置がずれない歯止め）・読めない設定でも既定で続くこと・
ファイルを作れなくても止まらないこと・古いファイルだけ消すこと（日付はファイル名から読む）。
