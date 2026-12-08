# frontend/src の AGENTS.md

**ここは画面（フロント）だけ。** アプリの構想・Go 側の責務・設計原則は
リポジトリ直下の `AGENTS.md` を読むこと。

**UI は素の DOM 操作で書く（React でアプリを組まない）。** ⚠️ **アイコンのためだけに
`react` が入っている**（react-icons が要素を組むのに使うだけ。`icon.ts` がその要素の木を
自前で SVG 文字列に直す）。⚠️ **`react-dom` を戻さない**（理由は `_cmd/ikkyoku/AGENTS.md`）。
アイコンを増やすときも `iconMarkup()` を通すこと。

## どのファイルを触るなら、どれを読むか

⚠️ **この表が本体。** 制約は下の `_docs/ui/*.md` にあり、**そちらを読まずに寸法や
ドラッグを触ると必ず壊れる**（どれも「実際に踏んだ」ものが書いてある）。

| 触るファイル | 先に読む |
|---|---|
| `mainscreen.ts`（タブの切り替え・各タブを繋ぐところ） | `_docs/ui/screens.md` |
| `edittab.ts` と `edittab*.ts`（訂正タブ・撮った結果の表示） | `_docs/ui/editor.md` + `_docs/ui/screens.md`（撮ることと認識することを分ける） |
| `studytab.ts` と `studytabmarkup.ts` / `studyhands.ts` / `studytoprow.ts` / `studykeys.ts` / `studyplay.ts`（解析タブの盤・盤の周り） | **`_docs/ui/layout.md`** + `_docs/ui/layout-toprow.md`（勝率バー・隠せる・投了）+ `_docs/ui/flip.md`（表示視点）+ `_docs/ui/screens.md` |
| `studylayout.ts`（寸法・スプリットバー・折り畳み・切り離し） | **`_docs/ui/layout.md`** + `_docs/ui/layout-splitbar.md` + `_docs/ui/layout-collapse.md` + `_docs/ui/detach.md` |
| `public/css/*.css`（2026-12-06 に `style.css` を画面ごとに分けた。**読み込む順番＝重ね順は `index.html`**。トークンは `base.css`） | **`_docs/ui/layout.md`**（`--board-size` の式は `main.css`。行を増やしたら引き算も直す） |
| `editor.ts` と `editor*.ts` | **`_docs/ui/editor.md`** + `_docs/ui/layout.md`（グリッドの測り方） |
| `study.ts` / `movelist.ts` | **`_docs/ui/moves.md`** |
| `sidepane.ts` と `sidepane*.ts` | **`_docs/ui/study-pane.md`** + `_docs/ui/layout.md` |
| `evalgraph.ts` / `evalgraphpane.ts` | **`_docs/ui/evalgraph.md`** |
| `graphscreen.ts` / `studyscreen.ts` | **`_docs/ui/detach.md`** |
| `veildrag.ts` | **`_docs/ui/study-pane.md`**（連続解析の幕の節） |
| `frame.ts` / `main.ts` | `_docs/ui/screens.md` + 親 `AGENTS.md` の「透過と Frameless」（**枠の下の帯**は `_docs/cmd-frame.md`） |
| `inputtab.ts`（入力タブ） | `_docs/ui/screens.md`（タブの分け方の節。入力タブの並び） |
| `trainsend.ts`（訂正データの送信） | `_docs/ui/editor.md` |
| `followcontrol.ts`（中継を追う） | `_docs/cmd-frame.md`（枠の下の帯）+ `_docs/app-follow.md`（中継セッション） |
| `settingstab.ts` と `settings*.ts`（設定タブ） | `_docs/ui/screens.md`（設定タブの節） |
| `hint.ts`（設定の説明の吹き出し） | `_docs/ui/screens.md`（設定タブの節） |
| `fetchcards.ts` / `owncards.ts` / `library.ts` / `kifumarks.ts` | `_docs/app-shelf.md`（理由は `_docs/design-capture.md` の「棋譜データベース（棚）」） |

（パスはリポジトリ直下から。`_docs/ui/` はここから見ると `../../../../_docs/ui/`）

## 絶対に崩さないこと（**理由は参照側にある**）

1. ⚠️ **盤の大きさは式で決まる。DOM から自動では決まらない。** 行を増やしたら
   `--board-size` の引き算からも引く —— さもないと**盤が縦にはみ出す**
2. ⚠️ **盤に重ねるグリッドは `svg.getScreenCTM()` で測る**（要素の矩形から測らない）。
   **タブを開いた瞬間に測り直す** —— `display: none` の中では CTM が取れず、
   前回の大きさのまま**1 マスずれたところを編集する**
3. ⚠️ **訂正タブと解析タブのグリッドは別物。** 流用しないこと
4. ⚠️ **訂正タブのドラッグは pointer events。** ネイティブ DnD に戻さないこと
   （「メイン画面が真っ黒になる」の引き金。`_docs/blackscreen.md`）
5. ⚠️ **局面の写しをフロントに持たない。** 状態は Go 側（`PositionService` /
   `StudyService`）が持ち、操作のたびに丸ごと返る
6. ⚠️ **将棋のルールをフロントに書かない。** 合法手も表記も SFEN も Go から来る
7. ⚠️ **既定値の解決をフロントに書かない**（`DisplayName` / 折れ線の色 / 考える秒数 /
   `MinSearchLength` はどれも Go 側の 1 か所が決める）
8. ⚠️ **イベントのペイロードの型は bindings に出ない。** `capture:shot` /
   `capture:done` / `analyze:*` / `study:*` は手書きなので、**Go 側を変えたら直す**
9. ⚠️ **同じ値を 2 か所に描くときは更新経路を 1 本にする**（駒台・警告・手番のマーク）
10. ⚠️ **`window.confirm` を使わない。** 押した場所に出す `popup.ts` を通す
11. ⚠️ **`display: flex` は `hidden` に勝つ。** 打ち消しを落とすと、出てはいけない
    ボタンが出る（`.icon-btn[hidden]` / `shogi-board[hidden]`）
12. ⚠️ **`--wails-draggable: drag` の中の押せるものは `no-drag` に戻す。**
    戻し忘れるとクリックが効かなくなる
13. ⚠️ **画面に「棚」と出さない**（2026-09-12）。**UI の語彙は「棋譜」で通す** ——
    タブの名前が「棋譜」なので、同じものを指す語が 2 つあると別の場所に思える
    （実際に「棚に登録する」を押すと「棋譜」タブに入る、という食い違いになっていた）。
    **置き場所を言うときは「棋譜タブ」**。⚠️ **コメントと `_docs` の「棚」はそのまま**
    （こちらは**棋譜 1 つ**と**溜める場所**を書き分けるための内部の呼び名）
14. ⚠️ **設定タブの「説明」と「状態」を混ぜない。** 説明はホバーへ畳んでよい
    （`hint.ts`）が、**今どうなっているか**（棚が開けているか・認識器をどこから
    読んだか・保存に失敗した）は**その場に出したまま**にする —— 隠すと
    直し方が分からなくなる
15. ⚠️ **色を直書きしない**（2026-10-02）。`css/base.css` のトークン（`:root` が
    ダーク、`:root[data-theme="light"]` がライト）を通し、**新しい色は両方に足す** ——
    片方だけだと、もう片方のテーマで色が消える。**盤・駒・勝率バー・盤に重ねる矢印・
    撮る枠の赤線はテーマで変えない**（直書きのまま）。⚠️ **盤面・線・駒台・駒の字の色は
    設定の「見た目」で個別に選ぶ**（`--shogi-board-color` / `--shogi-line-color` /
    `--stand-color` / `--shogi-piece-color`。入れるのは `applyPieceStyle` だけ）

## ファイル

⚠️ **各ファイルの制約は、見出しが指す `_docs/ui/files-*.md` のその行**（2026-12-06 にここから移した）。
**触る前に開くこと**（上の「先に読む」とは別。あちらは画面の作り、こちらはそのファイルの約束）。

| ファイル | 役割 |
|---|---|
| `main.ts` | エントリ。**素の `import "@wailsio/runtime"`** と `?window=` による画面分岐 |
| `icon.ts` | `react-icons` のアイコン → SVG 文字列（唯一の React 使用箇所） |

### 窓・メイン画面・共通の部品 — `_docs/ui/files-shell.md`

| ファイル | 役割 |
|---|---|
| `frame.ts` | 枠（ツールバー + ガイド枠 + **下の帯**） |
| `mainscreen.ts` | メイン画面（5 タブ）。タブの切り替えと各タブを繋ぐところ |
| `popup.ts` | 押した場所に出すメニュー |
| `asktext.ts` | 押した場所で 1 行の文字を聞く |
| `veildrag.ts` | 幕（`.veil`）の箱をドラッグで動かす |
| `issues.ts` | ツールバーの ⚠ と、押すと出る一覧 |
| `theme.ts` | 配色（ダーク / ライト） |

### 入力・訂正・棋譜・設定タブ — `_docs/ui/files-tabs.md`

| ファイル | 役割 |
|---|---|
| `inputtab.ts` | 入力タブ |
| `fetchcards.ts` | 中継から取得（入力タブのカード） |
| `owncards.ts` | 自分の棋譜のカード（入力タブ。新規対局・中継を追って起こした棋譜） |
| `library.ts` | 棋譜タブ（棚） |
| `kifumarks.ts` | 棋譜の印 |
| `edittab.ts` | 訂正タブ（撮った結果を描く） |
| `edittabmarkup.ts` / `edittabref.ts` / `edittabdetails.ts` | `edittab.ts` から分けたもの（markup・盤の左の撮った画像・認識の詳細情報） |
| `editor.ts` | 訂正タブの中身（盤に重ねるグリッド・駒箱・手番・手数） |
| `editorgrid.ts` / `editorhands.ts` / `editordrag.ts` | `editor.ts` から分けたもの（グリッドと視点・足りない駒と駒台・ドラッグと連続で置く） |
| `trainsend.ts` | 訂正データの送信 |
| `settingstab.ts` | 設定タブ |
| `settingsmarkup.ts` / `settingsfont.ts` / `settingsengines.ts` | `settingstab.ts` から分けたもの（markup・駒の字・解析エンジンの一覧） |
| `hint.ts` | 設定の説明をホバーで出す |

### 解析タブの盤の側（寸法・盤・手順・中継を追う） — `_docs/ui/files-study.md`

| ファイル | 役割 |
|---|---|
| `studylayout.ts` | 解析タブの寸法と切り離し |
| `studytab.ts` | 解析タブ（盤の側） |
| `studytabmarkup.ts` / `studyhands.ts` / `studytoprow.ts` / `studykeys.ts` / `studyplay.ts` | `studytab.ts` から分けたもの（markup・駒台・盤の上の 1 行と黒地の右クリック・十字キー・エンジンと対局） |
| `study.ts` | 解析タブの盤の操作（手を進める UI） |
| `movelist.ts` | 手順（棋譜）のツリービュー |
| `followcontrol.ts` | 中継を追う（メイン画面の側） |
| `followguard.ts` | 中継を追っているあいだ、追従を壊す操作を聞いてから通す |

### 解析の面（盤の右の列）・評価値グラフ・切り離した窓 — `_docs/ui/files-pane.md`

| ファイル | 役割 |
|---|---|
| `sidepane.ts` | 盤の右の列（解析の面） |
| `sidepanemarkup.ts` / `sidepanecomment.ts` / `sidepaneengines.ts` / `sidepanerun.ts` / `sidepaneplay.ts` / `sidepanekifufollow.ts` / `sidepanemate.ts` | `sidepane.ts` から分けたもの（markup・コメント欄・エンジンのカード・連続解析・対局の繰り返し・棋譜の自動更新・詰み探索） |
| `analyzeevents.ts` | 解析のイベントのペイロードの型 |
| `evalgraph.ts` | 評価値グラフを描く |
| `evalgraphpane.ts` | 評価値グラフのペイン一式 |
| `graphscreen.ts` | 切り離した評価値グラフの窓 |
| `studyscreen.ts` | 切り離した候補手／手順の窓 |
