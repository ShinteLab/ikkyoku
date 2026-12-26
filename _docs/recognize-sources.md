# recognize: 認識器は 3 段（学習データ / 配布モデル / 焼き込み）と焼き込みのビルド手順

**`sources.go`（`LoadSources`）・`embedded.go`・`_cmd/ikkyoku/model/`を触るときに読む。** `recognize/AGENTS.md` から分けた**制約**（「⚠️ …しないこと」）で、
⚠️ **自動では読まれないので、触る前に必ずここを開くこと**（索引は `recognize/AGENTS.md`。2026-12-06 に分けた）。

## 認識器は 3 段（**学習データ / 配布モデル / 焼き込み**。2026-10-04）

**決定の理由は `_docs/design-capture.md` の「決定: 認識器は 3 段」。** ここは触るときの制約。

| 段 | 読む口 | 設定 |
|---|---|---|
| 1. 学習データ（生の .bin） | `LoadDir` | `sutemeDataDir` |
| 2. 配布モデル（suteme の配布用の書き出し: `training_data_v11.bin(.gz)` / `strip_data_v1.bin(.gz)` / `export.json`） | `LoadPack`（置かれていなければ `ErrNoPack`） | `sutemeModelDir`（空なら `%LOCALAPPDATA%\ikkyoku\model`） |
| 3. 焼き込み（2 と同じ形。`_cmd/ikkyoku/model/` を埋め込んで `SetEmbedded` で渡す） | `LoadEmbedded` | — |

どれも**読んで 1 組（`Set`）を返すだけ**で、差し替えるのは `Set.Use`。どの段を使うかは
`sources.go` の `LoadSources` / `recognizerOrder`（2026-11-13 に `_cmd/ikkyoku` の `CaptureService` から移した）。
⚠️ **設定は持たない** —— 3 つの設定（`Sources`）は呼び出し側（`CaptureService`）が持ち、読むたびに渡す。
⚠️ **結果の型 `RecognizerStatus` の定義はここ 1 か所**（`_cmd/ikkyoku` は型エイリアスで使う。bindings もエイリアスのまま出る）。

- ⚠️ **置かれていない（`ErrNoPack`）と読めないを分けること。** 既定の置き場所が空なのは
  普通の状態で、⚠ に出すことではない
- ⚠️ **配布モデルと焼き込みの読み方は共用**（`LoadPackFS`。置いたものは `os.DirFS`、焼き込みは
  埋め込んだ `fs.FS`）。片方だけ直すと、置いたモデルと焼き込みで振る舞いが変わる
- ⚠️ **配布セットの形は suteme の書き出しそのもの**（ikkyoku 独自の名前を持たない）。
  **読めるファイル名は exe に入っている suteme の版で決まる**（`suteme.DefaultDataFile`）ので、
  版が違う書き出しは「版が合わない」と言って断る（`ErrNoPack` ではない。⚠ に出して下へ落ちる）。
  `.gz` を先に見て、無ければ圧縮しない版を読む
- ⚠️ **日時は書き出しの記録 `export.json` の `date` で読む**（suteme の `training.ExportInfo`）。
  無ければゼロで、**古いと見なさない**（`Set.OlderThan`）
- ⚠️ **`FromImage` は認識器を差し替えていなければ suteme を呼ばない**（`ErrNoRecognizer`）。
  呼ぶと suteme 既定の探索に落ちる

切り替えは**設定タブ「認識器の読み込み元」**。変えたその場で読み直す
（`SettingsService.SetSutemeSource` → `CaptureService.applyRecognizerSource`）。

- ⚠️ **`auto` を「焼き込み優先」にしないこと。** 焼き込みは配布用に固定したデータ、
  学習データは育て続けるデータ。開発中（＝学習データを指している状態）に
  焼き込みへ倒れると、**学習データを更新しても反映されない**という
  最も気づきにくい事故になる。指定してあるほうがユーザーの意思表示なのでそちらを採る
- ⚠️ **見始めた段から下を見たあと、上の段へも回る**（`recognizerOrder`）。「焼き込みから」を
  選んでいても、焼き込みの無いビルドでは学習データ・配布モデルで動く。
  設定ファイル（`config.json`）は配布ビルドと開発ビルドで共用されるので、
  「焼き込みで動かす設定のまま `wails3 dev` を動かす」は普通に起きる
- **どれも読めなくてもアプリは動く**（設計原則 3「段階的に劣化する」）。
  認識結果が空になるだけで、PNG の保存は成功したまま
- 実際にどこから読んだかは `RecognizerStatus.Mode`。**画面にはこちらを出すこと**
  （設定の値そのものではない）。⚠️ 焼き込みのとき `Source` は出所のラベルであって
  パスではないので、「実際に使われた推論器」との突き合わせ（`showPredictor` の
  「※設定と別の場所」）は `mode === "dir"` のときだけにしてある
- 解決は `recognizerOrder` / `LoadSources`（`sources.go`）の 1 か所。
  回帰テストは `sources_internal_test.go`（見る順）・`sources_test.go`（落ち方）と
  `recognize/predictor_test.go`（1 組の読み方・`ErrNoPack`・版違い・日時・焼き込み・`FromImage` の門番）

### 焼き込みの中身とビルド手順（2026-10-04 に `_cmd/ikkyoku/model/` へ移した）

**焼き込むのは `_cmd/ikkyoku/model/`（手元のモデル）で、`go:embed` を持つのは `_cmd/ikkyoku`**
（`embedmodel_on.go`）。`recognize` は `SetEmbedded(fs.FS)` で中身を受け取って読むだけ
（`embedded.go`）。⚠️ **`recognize` に `go:embed` を戻さないこと** —— 焼き込むモデルは
アプリ（exe）の持ち物で、置き場所もアプリの横（wails3 でビルドする場所）が自然。以前は
`recognize/model/` に置いていた（ルートの `.gitignore` に `/recognize/model/` だけ残してある）。

**手元のモデルを作るのは suteme**（ikkyoku のビルドは suteme を見ない）:

```powershell
cd ../suteme
go run ./_cmd/suteme-training -export -gzip -out ../ikkyoku/_cmd/ikkyoku/model   # 手元を作り直す
cd ../ikkyoku/_cmd/ikkyoku
wails3 task build:embed                        # 手元をそのまま焼き込む(EXTRA_TAGS=embedmodel)
wails3 task build:embed MODEL_DIR=<フォルダ>     # 置いてある配布モデルを手元に写してから焼き込む
```

⚠️ **パスはスラッシュで書くこと**（Git Bash では `\` が消えて `..ikkyoku_cmdikkyokumodel` という
フォルダが suteme の中にできる。2026-10-04 に実際に踏んだ）。スラッシュなら PowerShell でも cmd でも通る。

- ⚠️ **ビルドで suteme を見ないこと**（以前はビルドのたびに `suteme/dist` を持ってきていた）。
  何が焼き込まれるかがビルドした瞬間の suteme の状態で決まってしまう。**手元を入れ替えるのは
  suteme で書き出したときと `MODEL_DIR` だけ**（手順はスキル `ikkyoku-build`）
- ⚠️ **手元（`_cmd/ikkyoku/model/`）はフォルダごと git に入れない**（`_cmd/ikkyoku/.gitignore`）。
  名前で無視すると、ファイル名が変わったときに git に入る（以前の `*.gz` / `source.txt` がそうだった）
- **手元の形は配布モデルと同じ**（suteme の配布用の書き出しそのもの: `training_data_v11.bin.gz` /
  `strip_data_v1.bin.gz` / `export.json`）。zip にして配れば、受け取った人は既定の置き場所に
  展開するだけで使える
- **gzip で持つ**（suteme の `-gzip`）。実測 学習データ 21.0MB → 14.8MB（suteme v0.5.0・4000/class）。`suteme` 側の口が `io.Reader` を
  取る（`PredictorFrom` / `StripJudgeFrom`）ので、展開したファイルを置く必要は無い
- **手元が空ならビルドが止まる**（`build:embed` の頭で suteme の書き出し方を出す。
  `wails3 build -tags embedmodel` なら `go:embed` がファイルを見つけられずに止まる）。それが狙い
- **ビルドが通ることでは足りない。** 中身が壊れていても `go:embed` は通るので、
  配布ビルドの前に `cd _cmd\ikkyoku; go test -tags embedmodel -skip Clipboard .`
  （`embedmodel_test.go`）で**実際に認識器として組み立てられること**を確かめる
- ⚠️ **公開する zip（`build.go dist`）には、描いた盤だけのモデルしか焼き込めない**（`_cmd/build.go` の `checkPublicModel`。
  記録 `export.json` の `source` が `synth`・記録に無いファイルが無い・exe に入ったものが同じ・件数が合う）。
  手順と止まる条件はスキル `ikkyoku-build` の「公開する zip を作る」
- 通常のビルド（タグなし）には**データが入らない**（`embedmodel_off.go` が nil を返す）。
  開発中に 15MB をリンクすることはなく、`model/` が空でもビルドが通る

**タグを渡す口は 3 つある**（beta.3 で確認済み。どれも同じ
`go build -tags production,embedmodel ... -ldflags="-w -s -H windowsgui -X ..."` になる）:

| | 備考 |
|---|---|
| `task build:embed` | **これを使う。** 頭で手元のモデルを確かめ、何を焼き込むかを出す |
| `wails3 build -tags embedmodel` | CLI に `-tags`（カンマ区切り）がある。手元のモデルは確かめない |
| `task build EXTRA_TAGS=embedmodel` | Taskfile の変数を直接渡す形 |

- ⚠️ **`BUILD_FLAGS` と `LDFLAGS` を上書きしないこと。** あちらには `-tags production` も
  `-H windowsgui`（コンソールを出さない）も埋め込む版も入っている。タグを足す口は `EXTRA_TAGS`
- ⚠️ **`wails3 dev` と `wails3 package` に `-tags` は無い。** 開発モードで焼き込みを
  試すなら `task build:embed` した exe を直接起動する
