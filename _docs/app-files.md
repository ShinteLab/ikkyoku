# app: ファイルごとの役割と制約

**`app/` の `.go` を触るとき（そのファイルの行だけ引けばよい）に読む。** `app/AGENTS.md` から分けた**制約**（「⚠️ …しないこと」）で、
⚠️ **自動では読まれないので、触る前に必ずここを開くこと**（索引は `app/AGENTS.md`。2026-12-25 に分けた）。

## ファイル

| `app/` のファイル | 役割 |
|---|---|
| `settings.go`（型・読み書き・`save`）と `settingsengines.go` / `settingsengineoptions.go`（エンジン）/ `settingsvalues.go`（値 1 つの設定）/ `settingspaths.go`（置き場所）。2026-12-06 に分けた | 設定(`config.json`)の読み書きを担う Service。起動時に読んで配る役でもある。**エンジンの登録一覧**（追加・削除・名前・「解析に使う」・参照ダイアログ）もここ。⚠️ **ダイアログそのものは持たない** —— `PickFile`（`app.FilePicker`）を`_cmd/ikkyoku/dialog.go` が差し込む。⚠️ **エンジンの option の値**（`SetEngineOption` / `ResetEngineOptions`）もここだが、**宣言を控えるのは `AnalyzeService.CheckEngine`**（繋がないと分からないため）。**棋譜データベースの場所**（`SetKifuDBPath` / `BrowseKifuDB`）もここだが、⚠️ **開くのは `KifuService`**（フック 1 本で繋いである。SettingsService は棚を持たない） |
| `positionservice.go` | **訂正タブ**の局面を持つ Service。自由編集（未決・不正でよい）。操作のたびに `EditState` を丸ごと返す。⚠️ **撮った盤の目線**（`SetViewpoint`）もここ —— 盤は 1 マスも動かさず、**解析へ渡すときに回す**（`adoptPosition`）。⚠️ **手番は「対局としての先後」で出し入れし、中では「見た目の手番」で持つ**（翻訳はこのファイルの中だけ。`SeenTurn` は駒台の ▲/△ 用） |
| `studyservice.go`（状態・`Adopt`・`state` / `publish`）と `studykifu.go`（棋譜を入れる・新規対局）/ `studyreload.go`（取り直し）/ `studymoves.go`（手の操作）/ `studyeval.go`（評価値・`analyzeTarget`）。2026-12-06 に 5 枚へ分けた | **解析タブ**の局面を持つ Service。訂正タブから**写しを採る**（`Adopt`）か、**棋譜を読み込む**（`LoadKifu` / `LoadKifuURL`）か、**新しく対局を始める**（`NewGame`）。**URL から読んだものは取り直せる**（`ReloadKifu`。⚠️ **食い違ったところから先だけを差し替え、それより前の評価値は残す**。判断は `mergeReloadLocked` の 1 か所）。⚠️ **後ろの 2 つは訂正タブを経由しない入口**（どちらも局面が既に確定しているため）。⚠️ **PositionService とは別の局面**で、繋がるのは `Adopt` の 1 か所だけ。**手順は `position.Study`**（`Play`/`AddLine`/`GoTo`/`DropFrom`。**木**）。解析には**根 + 手順**を渡す（`analyzeTarget`）。⚠️ **変えたら `study:changed` を出す**（2026-09-08。別ウィンドウとの連動の土台。**失敗したときは出さない**・**ロックの外で出す**・**`StudyState.Rev` で古いイベントを弾く**） |
| `evalgraph.go` | **評価値グラフの記録**（`EvalPoint`/`EvalSeries`/`EvalGraph` と `evalStore`）。⚠️ **鍵は手順ツリーの節点 id**（手数ではない。枝があると同じ手数が何本もある）。⚠️ **エンジンごとに別の折れ線**（合成しない）。**持ち主は `StudyService`** —— 記録は局面ではなく**手順**に紐づくので、捨てる判断は手順を持っている側にしか書けない |
| `kifuservice.go` | **棋譜データベース（棚）**の Service（`Status` / `List` / `Search` / `Count` / `Get` / `Delete` / `FetchAll`（1 ページに複数局を並べる中継は全部。取れなかった局は `Skipped`）/ `Refresh` / `Save` / `ImportKIF` / `ImportURL` / `SendToStudy` / `SendToStudyGame` / **`Annotate`**（棋戦名を直す・備考。⚠️ **取得した値は書き換えない**）/ **`GameFlags` / `FlagGame` / `Children`**（棋譜の印。2026-11-19。⚠️ **kicho の値をそのまま運ぶ**））＋**仮の一覧**（`Watches` / `Watch` / `Unwatch` / `UnwatchAll`。⚠️ **棋譜本文は持たない** —— 覚えるのは「どのサイトのどの棋譜か」だけ。⚠️ **`WatchEntry` を別に持つこと**（`GameDetail` で返すと「取れている」ように見える）。⚠️ **既に無いものを外すのは失敗にしない**）。**中身は `kicho.Library` を呼ぶだけ**で、取得も保存も検索もあちらの実装。⚠️ **棚が開けていなくてもアプリは動く**（`library()` が理由を返すだけ。設計原則3）。⚠️ **ServerService は移していない**（ikkyoku は HTTP サーバを持たない）。⚠️ **取り直せる URL かの判断は `RefetchableURL`（kicho 側）**（読売は .kif を置いていないので渡さない）。⚠️ **エラーは sentinel で見分けて ikkyoku 側の直し方を足す**（`describeKifuError` / `describeOpenError`。**kicho の文言を書き写さない**） |
| `trainingservice.go` | 訂正した局面を suteme へ登録する Service（`Status` / `Send`）。**状態を持たない**（送るものはフロントが渡す） |
| `fontservice.go` | **駒の字**の Service（`State` / `Scan` / `Preview` / `Add` / `Use` / `Remove` / `Rename` / **`SetGyoku` / `SetHidariUma`**）。返すのは **family 名と data URL、それに当てる `font-feature-settings` まで**で、画面に当てるのはフロント（`--shogi-font` と `--piece-features-*`）。⚠️ **焼いた TTF はディスクに残さない**（元フォントを入れ替えたのに古い字で描く事故が起きる）。⚠️ **玉の先後の判定を呼び出し側に書かせない**（`pieceStyle`。盤と自前の駒で別々に書くと「盤は玉なのに掴むと王」になる） |
| `analyzeservice.go` | 確定した局面を解析する Service（`Start` / `Stop` / `State` / `CheckEngine`）。**順位 1 の評価値を `StudyService.recordEval` に渡す**（評価値グラフ。⚠️ **記録先の判断はしない** —— 手順を持っていないので、捨てた枝かどうかを確かめようがない）。**局面は持たない**（`StudyService` から読む。⚠️ **`PositionService` を見ないこと**）。⚠️ **登録した「解析に使う」エンジンを同時に走らせる**（1 エンジン 1 プロセス）。途中経過はイベント（**`engineId` つき**）。⚠️ **発火の口は持たない** ——`Emit`（`app.EventEmitter`）を `_cmd/ikkyoku` の `wire.go` が差し込む |
| `diagservice.go` | **フロントが生きているかの計測**（心拍・例外の中継）。局面にもキャプチャにも関与しない。「メイン画面が真っ黒になる」現象を切り分けるためのもの（`_docs/cmd-windows.md`）。ログは `log.Diag`（dev だけ `ikkyoku-diag_<日付>.log` に残る。`log/AGENTS.md`） |
| `issueservice.go` | **起動はできたが足りないもの・できないことの一覧**（2026-10-04。`Report` だけがフロントの API。`Set` / `Clear` / `SetLogDir` は `//wails:ignore` で `main` から呼ぶ）。メイン画面のツールバーの ⚠ が写す。⚠️ **鍵ごとに 1 つ・直ったら `Clear`**（積みっぱなしにしない）・⚠️ **同じ鍵は並びを動かさずに差し替える**・⚠️ **起動を止めるものはここに来ない**（`_cmd/ikkyoku/fatal.go`）。何を載せるかは `startupissues.go`、線引きは `_docs/cmd-windows.md` の「起動で黙って消えない」 |
| `startupissues.go` | **起動はできたが足りないもの**を `IssueService` へ載せる（2026-12-06 に `_cmd/ikkyoku/issues.go` と main から移した。`NewStartupIssues`（ログ・異常終了）・`SyncRecognizerIssue`・`SyncKifuDBIssue`・`ReportMainWindowStuck`。設定・控えは `startup.go` が載せる）。⚠️ **直ったら消すこと**・⚠️ **ホットキーの登録失敗は載せない**（2026-08-10 の決定）・⚠️ **文言に「棚」と書かない**・⚠️ **`IssueService` のメソッドにしない**（公開メソッドは bindings に出てフロント API になる。パッケージの関数にする） |
| `startup.go` | **起動と終了の手順のうち Wails の要らないもの**（2026-12-06 に `_cmd/ikkyoku/main.go` から移した）。`Services`（8 つの Service と `IssueService`・起動時の設定・検討の控え）・`NewServices`・`OpenKifuDB`・`OpenStudyStore`・`Close`・`EnginePaths`・`DockPane`。⚠️ **`Services` は Wails の Service にしない**（`application.NewService` に渡すとメソッドがフロント API になる）。⚠️ **`Close` の順番は解析 → 控え → 棚**（解析を止めてから控えないと、止める直前の評価値が落ちる）。⚠️ **棚も控えも開けなくても起動を止めない**（設計原則3） |
| `kifufile.go` | **棋譜ファイルを開く**（`KifuService.OpenKifuFile`。2026-11-15）。中身を貼り付けと同じカードにするだけで、開いた本文のまま登録したら元の文字コードを残す（**最近開いた 16 個まで覚える**。カードが並ぶため）。⚠️ **棚が開けていなくても開ける** |
| `kifufetch.go` | **URL から棋譜を取ってくる**（`fetchKIF`）。文字コードの判別・HTML から .kif を辿る・上限つきの読み取りは全部 `kicho/scrape`。⚠️ **`kicho.Library` を経由しない** —— URL から棋譜を読むのは棚に依らない操作（設計原則3） |

## テスト

⚠️ **ここに書いてあるのは「何の歯止めか」。消すときはその歯止めが要らなくなったのかを先に確かめること。**

- `issueservice_test.go` — **⚠ の一覧**（2026-10-04）。**直ったら消えること**・**同じ鍵は
  並びを変えずに差し替えること**（開いている吹き出しの中身が跳ねない）・中身が同じなら流さないこと
- `settings_broken_test.go` — **壊れた設定ファイルの写し**（2026-10-04）。⚠️ **元のファイルを
  動かさず、中身をそのまま写すこと**（写しが無いと、次に設定を変えた瞬間に元の設定が消える）
- `fontservice_test.go` — **駒の字**（2026-08-16）。⚠️ **一番の要点は
  「同梱に戻れること」** —— 登録を消しても、選んでいたフォントが消えても、
  **同梱の字で盤が描けること**（設計原則3）。ほかは:
  登録すると**そのまま使う状態になる**こと（登録は「この字で見たい」なので
  もう一度選ばせない）、同じ書体を 2 回足しても増えないこと、
  ⚠️ **family が同梱（`ShogiSFEN`）と必ず違うこと**（同名で上書きすると
  **同梱に戻せなくなる**）、⚠️ **見本の family が毎回変わること**
  （使い回すと**前のフォントのまま**に見える）、
  ⚠️ **一覧に無い ID を指しているときだけ同梱として返し、
  登録が一覧にあるなら焼けなくても選択は残すこと**（同梱を選んでいるように
  見せると、どれを選んだのか分からなくなる）、
  一覧が**字の足りないフォントも返すこと**（消すと、探しているのか対象外なのかが
  画面から分からない）、字が足りないものは**足りない字を出して断ること**。
  ⚠️ **`SettingsService` は `path` を一時ディレクトリに向けて手で組むこと**
  （`NewSettingsService` は `os.UserConfigDir` を見るので**本物の設定ファイルを
  書き換える**）。端末のフォントを要る部分は skip する（`piecefont` と同じ理由）。
  **王/玉と馬/左馬**（`pieceStyle`）もここ: ⚠️ **一番の要点は
  「盤に渡す属性と、自前で描く駒に渡す値が食い違わないこと」** ——
  「後手だけ玉」で**先手側が `normal` のままであること**（`K` と `k` は
  フォント上で同じグリフなので、まとめて当てると先後を分けられない）。
  ほかは**両方のときは属性の値が空**であること（＝値なし。両方を指す決まった
  書き方）、⚠️ **玉と左馬が 1 つの値にまとまること**
  （`font-feature-settings` は個別の値が積み上がらない）、
  **当てるものが無くても `"normal"`**（空文字は CSS の値として不正）、
  玉を戻しても左馬が残ること（別の設定なので巻き添えにしない）。
  **駒の字の色**（`SetPieceInk`）もここ: 既定が解決済みで返ること・
  ⚠️ **既定と同じ値を書き残さないこと**（既定を変えたときに古い値で固まる）・
  ⚠️ **読めない色と範囲外を断らずに丸め、丸めた結果をそのまま返すこと**
  （画面に何が起きたかが出る）・**色を変えても玉/左馬が巻き添えにならないこと**
