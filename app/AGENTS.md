# app の AGENTS.md

**フロントに公開する Service**（設定・訂正・解析・棋譜・駒の字・学習送信・計測・問題の一覧）。
⚠️ **wails3 を import しない** —— Wails の口（ダイアログ・イベント）は `FilePicker` /
`EventEmitter` として `_cmd` から差し込む。⚠️ **9 つの Service は非公開メソッドで互いに
繋がっているのでパッケージを割らない**（公開すると bindings に出てフロント API になる）。⚠️ **`PositionService`（訂正タブ）と
`StudyService`（解析タブ）は別の局面**で、繋がるのは `Adopt` の 1 か所だけ。

⚠️ **「受け渡しは `Adopt` の 1 か所だけ」は訂正タブとの受け渡しの話。**
入力の口が増えること自体は想定どおりで、棋譜は訂正タブを経由せず
`StudyService.LoadKifu` が直接根を入れ替える（**棋譜の局面は初期局面と手順で
一意に決まる**ので、直すものが無い）。

## ⚠️ 触る前に読む文書（**自動では読まれない**）

**このディレクトリの制約は、話題ごとに `_docs/app-*.md` へ分けてある**（2026-09-28。
1 枚で 1,600 行あった。2026-12-25 にファイルごとの役割・継ぎ目・`study:changed` も出した）。
**この表で触るファイルを引き、その文書を開いてから直すこと。**
下に残してあるのは**どの Service を触っても効く**ものだけ。

| 触るもの | 読む文書 |
|---|---|
| **`app/` のどのファイルでも**（まず該当する 1 行を引く。設定・訂正・解析・計測・⚠ の一覧・起動と終了の Service は制約もここ） | `_docs/app-files.md` |
| `StudyService.Adopt`（確定・`foulOf`）・訂正タブ ⇄ 解析タブ・**「⚠️ 撮っても解析タブは消さない」** | `_docs/app-adopt.md` |
| `StudyService` の**局面を変えるメソッド**を足す・直す（`publish` / `changed()` / `StudyState.Rev`） | `_docs/app-study-changed.md` |
| `StudyService.LoadKifu` / `LoadKifuURL` / `ReloadKifu` / `FollowKifu`（`studykifu.go` / `studyreload.go`）・`kifufetch.go`・`kifufile.go` | `_docs/app-kifu-load.md`（棋譜を読む・ファイル・URL・再読み込み・自動更新） |
| `StudyService.NewGame`・`PositionService.LoadHandicap` / `LoadEmpty` / `SetHandsFixed` / `SetMateProblem` | `_docs/app-handicap-mate.md`（新規対局・手合割・詰将棋。全体像はスキル `ikkyoku-handicap-mate`） |
| `kifuservice.go`（棚・カード・仮の一覧） | `_docs/app-shelf.md` |
| `PositionService.SetViewpoint` / `adoptPosition`（目線） | `_docs/app-viewpoint.md` |
| `settingsengines.go`（エンジンの登録）・`settingsengineoptions.go`（option）・`analyzeservice.go` | `_docs/app-engines.md` |
| `follower.go`（追従の型 `follower` と手の木への口 `followHost`・公開メソッドの取り次ぎ）・`followstudy.go`（`followApply` / `FollowAuto`）・`followprobe.go`（`followProbe`）・`followcells.go`（速い経路 `FollowCells`）・`followpending.go`（2 枚続けての控え・`followFrom`）・`followpromo.go`（成・不成と打った駒の見た目。4 つは 2026-12-06 に `followstudy.go` から分けた）・`followsession.go`（中継セッション）・`followrestart.go`（見失ったら今の盤から読み直す。2026-12-09）・`followbase.go`・`followjudge.go` | `_docs/app-follow.md`（調整とデバッグはスキル `ikkyoku-follow`）。⚠️ **「崩さないこと」の細目は `_docs/design-follow.md` の冒頭** |
| `StudyService.PlayLine`・`studyplay.go`（エンジンと対局）・`evalgraph.go` | `_docs/app-study.md` |
| `studystore.go` / `studyrecord.go` / `studykey.go` / `studyexport.go` / `ownkifu.go`（自分の棋譜のカードと保存し直せる保存） | `_docs/app-studystore.md`（検討の控え・棚と結ぶ・出どころの鍵・自分の棋譜） |
| `kifufix.go` / `kifufixshelf.go` / `kifufixcard.go`（棋譜の誤記を直す・指摘する・訂正版の登録・⚠ の修正済）と、それを通る `loadKifuFrom` / `reloadKifu` / `graftKifu` | `_docs/app-kifu-fix.md` |
| `fontservice.go` | `_docs/app-files.md` と `piecefont/AGENTS.md` |
| `trainingservice.go` | `training/AGENTS.md` |
| 画面の振る舞い | `_cmd/ikkyoku/frontend/src/AGENTS.md` → `_docs/ui/*.md` |

⚠️ **書き足すときも同じ置き場所に。** ここ（`app/AGENTS.md`）に積むと、また 1 枚で
読めない長さに戻る。**ここに足してよいのは「どの Service を触っても効く」制約だけ。**

## 局面が変わったら知らせる（`study:changed`）

⚠️ **`StudyService` の局面を変えるメソッドは、変えたら必ずイベントを出す**（忘れると、そのメソッドのときだけ
別の窓が更新されない）。出し方（失敗したら出さない・ロックの外で・版で弾く）は `_docs/app-study-changed.md`。

## ⚠️ Service への差し込みは公開フィールド（メソッドにしない）

**`KifuService.Store`**（2026-09-16 に `SetStudyStore` から直した）。
**Service の公開メソッドはそのままフロントの API になる**ので、メソッドで差すと
**`StudyStore` まで bindings のモデルに出てくる。**
`SettingsService.PickFile` / `AnalyzeService.Emit` / `StudyService.Emit` と同じ形にする。

⚠️ **bindings を生成したら Methods と Models の数を見ること** —— 意図せず増えて
いたら、公開したくないものが漏れている。

## テスト（`go test ./...`）

⚠️ **ここに書いてあるのは「何の歯止めか」。消すときはその歯止めが要らなくなったのかを先に確かめること。**
**テストの意図は、そのテストが守っている文書の「テスト」節にある。**

| テスト | 文書 |
|---|---|
| `kifufetch_test.go` / `kifufollow_test.go` / `kifufile_test.go` | `_docs/app-kifu-load.md` |
| `kifuservice_test.go` | `_docs/app-shelf.md` |
| `viewpoint_test.go` | `_docs/app-viewpoint.md` |
| `settingsengines_test.go` / `settingsengineoptions_test.go` / `analyzeservice_test.go` | `_docs/app-engines.md` |
| `handsfixed_test.go` / `mateengine_test.go` | `_docs/app-handicap-mate.md` |
| `followstudy_test.go` / `followprobe_test.go` / `followcells_test.go` / `followpromo_test.go` / `followflip_test.go` | `_docs/app-follow.md` |
| `studymoves_test.go`（`PlayLine`）・`studyplay_test.go`・`evalgraph_test.go` / `evalgraph_end_test.go`・`players_test.go` | `_docs/app-study.md` |
| `studystore_test.go` / `studyexport_test.go` / `studykey_test.go` / `resign_test.go` / `ownkifu_test.go` | `_docs/app-studystore.md` |
| `kifunote_test.go`（棋譜の消費時間とコメント） | `_docs/position-study.md` |
| `adoptfoul_test.go` | `_docs/app-adopt.md` |
| `issueservice_test.go` / `settings_broken_test.go` / `fontservice_test.go` | `_docs/app-files.md` |
