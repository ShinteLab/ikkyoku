---
name: ikkyoku-build
description: ikkyoku（一局）をビルドする・動かす・配る。go build / go test の打ち場所、Wails3 の bindings 生成（クローン直後と worktree で必ず要る）、frontend の npm、認識器を焼き込んだ配布ビルド、バージョンの上げ方と常用場所への配置（_cmd/build.go の versionup / install / deploy）、兄弟のモジュール（core / suteme / engine / kicho）のタグの上げ方。「ビルドが通らない」「Cannot find module '../bindings/...'」「TS2307 が延々と出る」「配布用の exe を作る」「兄弟の修正が入らない」「unknown revision」「バージョンを上げる」「install / deploy」ときに使う。
---

# ikkyoku をビルドする

⚠️ **`go` コマンドはこの `ikkyoku/` ディレクトリで打つ。** ワークスペース
（`ShinteLab/shinte`）のルートに go.mod は無い。

⚠️ **モジュールは 2 つある。** ルート（`github.com/ShinteLab/ikkyoku`）と
`_cmd/ikkyoku`（Wails3 アプリ。**独立したネストモジュール**）。
`go build ./...` は**アンダースコア始まりのディレクトリを見ない**ので、
`_cmd/ikkyoku` は別に打つ。

## ふだんの確認

```powershell
cd ikkyoku
go build ./...      # app / config / followcam / guide / log / position / analyze / recognize / legal / piecefont / training / usi
go vet ./...
go test ./...
```

**普段直すのはこちら側**（Service は `app/`、枠の幾何は `guide/`）。
`_cmd/ikkyoku` は 28 ファイル・約 3,800 行（テスト込み）しか無い。

```powershell
cd _cmd\ikkyoku
go test .           # clipboard の往復（⚠️ クリップボードの中身が置き換わる）と認識器の 3 段
go test -skip Clipboard .   # クリップボードを書き換えたくないとき
```

## Wails3 アプリ

```powershell
cd ikkyoku\_cmd\ikkyoku
npm --prefix frontend install         # 初回のみ
wails3 generate bindings -ts -i       # ⚠️ クローン直後にも要る（下記）／Service・Model を変えたら必ず
wails3 dev                            # 開発モード
wails3 build                          # frontend ビルド〜bindings 生成〜go build まで一括
go build -o bin\ikkyoku.exe .         # Go だけを素早く確認したいとき（frontend/dist が要る）
```

フロントだけを確かめるなら:

```powershell
cd _cmd\ikkyoku\frontend
npx tsc            # 型
node check-css.mjs # CSS のコメントの対応（閉じ忘れると .board-stage のルールが丸ごと消える）
npm run build      # 上の 2 つ + vite build
```

### ⚠️ `frontend/bindings/` は生成物で、git に入っていない

**クローン直後・worktree を作った直後は存在しない**（`.gitignore` 済み）。
⚠️ **`bindings/ikkyoku/` と `bindings/github.com/ShinteLab/ikkyoku/` は別物** —— 前者は
`_cmd/ikkyoku`（package main。今は `CaptureService` だけ）、後者はルートモジュールの
各パッケージ（`app` / `guide` / `position` / …）。
**`npm run build` や `tsc` を打つ前に一度生成すること。**

忘れると `Cannot find module '../bindings/...'`（TS2307）が延々と出る。
⚠️ **パスの間違いと区別が付きにくい** —— 2026-09-04 に Service を `ikkyoku/app` へ
移して import 先が `bindings/ikkyoku-app` から
`bindings/github.com/ShinteLab/ikkyoku/app` などに変わったので、
**同じエラーが「生成していない」でも「パスが古い」でも出る**。
**まず生成してから疑うこと。**

- **`wails3 build` / `wails3 dev` は自動で生成する**（`build/Taskfile.yml` の
  `build:frontend` が `generate:bindings` に依存している）。手で打つ必要があるのは
  **`npm run build` / `npx tsc` を単独で走らせるとき**だけ
  - ⚠️ **`generate:bindings` に `sources:` / `generates:` を戻さないこと**（毎回作り直す。2027-01-02）。
    `sources:` は `_cmd/ikkyoku` の中しか見ないので、ルートの `app` / `config` などの型だけを変えると
    生成が飛ばされ、古い bindings のまま `build.go install` が型エラーで落ちる
- **生成は決定論的。** bindings を丸ごと消して `wails3 generate bindings -ts -i` を
  打つと**バイト単位で同じものが戻る**ことを確認済み（2026-09-04）。
  消えていても慌てて git から戻さないこと
- `wails3 generate bindings` は Taskfile（`build/Taskfile.yml` の `generate:bindings`）と
  同じ `-ts -i` を付けること（wails3 skill pitfalls.md 12 の「フラグの食い違いで
  `wails3 dev` の 1 回目だけ失敗する」問題を避けるため）
- ⚠️ **Taskfile 側は `-clean=true` も付けている**（生成前に消す）。手で打つときは
  付かないので、**パッケージを移動・改名したときは古いディレクトリが残る**
  （実際 `bindings/ikkyoku-app/` が残った）。**移動したら手で消すこと**

### ⚠️ `//wails:ignore` を落とさない

`main` から呼ぶだけの口（`SettingsService.Config` / `KifuService.Open` / `Close` /
`AnalyzeService.Close`）には付けてある。**付けないと bindings に出てフロント API になる。**

## 配る exe（認識器を焼き込む）

**焼き込むのは手元のモデル `_cmd/ikkyoku/model/`。手元を作るのは suteme**（2026-10-04）:

```powershell
cd ../suteme                     # ikkyoku の隣の suteme（本体のチェックアウト。学習データがある）
go run ./_cmd/suteme-training -export -gzip -out ../ikkyoku/_cmd/ikkyoku/model   # 手元を作り直す
cd ../ikkyoku/_cmd/ikkyoku
wails3 task build:embed                             # 手元をそのまま焼き込む（EXTRA_TAGS=embedmodel）
wails3 task build:embed MODEL_DIR=D:/models/x       # 置いてある配布モデルを手元に写してから焼き込む
```

- ⚠️ **ビルドは手元をそのまま焼き込む。suteme は見ない。** 以前はビルドのたびに `suteme/dist` を
  持ってきていたので、**何が焼き込まれるかがビルドした瞬間の suteme の状態で決まっていた**。
  **手元を入れ替えるのは suteme で書き出したときと `MODEL_DIR` だけ。** ビルドの頭で
  `model to embed: exported 2026-10-04 16:14, 9233 samples` のように出すので（`build.go model`。単独でも打てる）、
  `build.go install` の出力で何を入れたか分かる。作り直すコマンドも一緒に出る
- ⚠️ **手元はフォルダごと git に入れない**（`_cmd/ikkyoku/.gitignore` の `model/`）。
  手元が空なら `build:embed` が suteme の書き出し方を出して止まる
- 手元の形は **suteme の配布用の書き出しそのもの**（`training_data_v11.bin.gz` / `strip_data_v1.bin.gz` /
  `export.json`）。ikkyoku 側で形を変える手順は無い
- **`MODEL_DIR` は同じ形のフォルダ**（suteme の書き出し。圧縮しない `dist/` でもよい）。`go:embed` は
  パッケージの外を指せないので、**手元を空にしてから写して**焼き込む（＝以後の `build:embed` も
  それを焼き込む。前のモデルの判定器などが混ざらない）
- ⚠️ **`MODEL_DIR` は `KEY=VALUE` で渡す**（`wails3 task` は `--` の後ろを渡さない）。
  `_cmd/build.go` の `install` では `-model D:/models/x`（`MODEL_DIR` にして渡す）
- ⚠️ **パスはスラッシュで書く**（Git Bash では `\` が消え、`..ikkyoku_cmdikkyokumodel` という
  フォルダが suteme の中にできる。2026-10-04 に実際に踏んだ）。スラッシュなら PowerShell でも cmd でも通る
- ⚠️ **suteme の `-export` を worktree で走らせない**（学習データ `*.bin` は gitignore なので無い）。
  本体のチェックアウトで走らせる（`-out` は起動した場所からの相対でよい）

- ⚠️ **`wails3 build` は焼き込まない**（タグが付かない）。配るのは `task build:embed`
- ⚠️ **`BUILD_FLAGS` と `LDFLAGS` を上書きしないこと。** あちらには `-tags production` も
  `-H windowsgui`（コンソールを出さない）も埋め込む版も入っている。タグを足す口は `EXTRA_TAGS`
- ⚠️ **`wails3 dev` と `wails3 package` に `-tags` は無い。** 開発モードで焼き込みを
  試すなら `task build:embed` した exe を直接起動する
- ⚠️ **ビルドが通ることでは足りない。** 中身が壊れていても `go:embed` は通るので、
  配布ビルドの前に `go test -tags embedmodel -skip Clipboard .`（`_cmd/ikkyoku` で。
  `embedmodel_test.go`）で**実際に認識器として組み立てられること**を確かめる

詳しくは `_docs/recognize-sources.md`（「認識器は 3 段」「焼き込みの中身とビルド手順」）。

### 公開する zip を作る（`build.go dist`。2026-12-26）

**公開してよいのは、描いた盤だけから作ったモデルを焼き込んだ exe だけ。** 手元のモデルは中継やゲームの画面から
作ったもので、学習データを配ることは元の盤の画像を配ることとほぼ同じ（suteme の `_docs/starter-model.md`）。

**公開する zip は GitHub Actions が作る**（`.github/workflows/release.yml`。Windows 版だけ。流れは prokishi と同じ）:

1. 手元の `features` で `go run ./_cmd/build.go versionup`（版上げとビルド情報のコミットだけ）をして push する
2. main 向けの PR に **`release` のラベル**を付けてマージする。Actions がマージのコミットにタグを打ち、
   入門用モデルを取ってきて zip を作り、リリースの下書きを作る（ラベルが無ければタグだけ。版が上がっていなければ何もしない）
3. 下書きを見て公開する

- **タグは Actions が打つ。手元では打たない**（2026-12-26 から。`build.go` の `ciTags`）。手元で打って push すると
  「もうあるタグ」になり、リリースが作られない。`deploy` は使えなくした
- **焼き込む入門用モデルは `_cmd/starter-model.txt` で決める**（suteme の公開ページの番号と、中のファイルの SHA-256）。
  番号は suteme の版ともここの版とも別。⚠️ **suteme でそのモデルを先に公開しておくこと** —— 下書きのままだと取ってこられず、
  タグを打つ前に止まる
- モデルを上げるのは、suteme が新しい番号を公開したとき。⚠️ go.mod の suteme が、そのモデルのファイル形式
  （`training_data_v11` の番号）を読める版であること。合わなければ `dist` が `TestEmbeddedModel` で止まる

手元で同じものを作るとき（試すだけ。本体のチェックアウトで）:

```powershell
go run ./_cmd/build.go fetchmodel D:/models/starter-1    # 公開された入門用モデルを空のフォルダに置く（-zip で手元の zip から）
go run ./_cmd/build.go checkmodel D:/models/starter-1    # 公開してよいモデルかだけを見る（引数なしなら手元の model/）
go run ./_cmd/build.go dist -model D:/models/starter-1   # 確かめる → 焼き込みビルド → 確かめ直す → dist/ に zip
```

次のどれかに当てはまれば、zip を作らずに止まる:

- 記録（`export.json`）の `source` が `synth`（描いた盤だけ）でない・記録が無い
- 記録に無いファイルが `model/` にある（⚠️ **`go:embed` はフォルダごと埋め込む**ので、残っていた前のモデルも exe に入る）
- できた exe に、確かめたモデルがそのまま入っていない
- 認識器として読めない・記録の件数と中身の件数が違う（`TestEmbeddedModel`。別のモデルに記録だけ付け替えたとき）

- ⚠️ **`install` / `build:embed` は確かめない**（自分のマシンに入れるもので、手元のモデルを焼き込むのが正しい）。
  そちらの exe を公開しないこと
- ⚠️ **`-model` は手元の `model/` を入れ替える。** 公開用を作ったあとで `install` するなら、
  先に手元のモデルを戻す（suteme の `-export` で書き出し直すか、`-model` で指す）
- ⚠️ **モデルだけを公開するときも同じ。** 次の節の zip を人に渡す前に `checkmodel` を通す
- 見ているのは suteme が書いた記録なので、記録を手で書き換えれば通ってしまう。`export.json` を編集しないこと
- macOS の `dist`（`wails3 package`）はモデルを焼き込まないので確かめない。焼き込むようにするなら同じ確認を通す

#### ライセンス表記（2026-12-26）

`dist` は zip に、exe と並べて `LICENSE.txt`（ikkyoku の MIT）と `THIRD_PARTY_LICENSES.txt` を入れる。
後者は `_cmd/licenses.go` がビルドのたびに作る（**コミットしない**。一覧を手で持つと、依存を上げたときにずれる）。

```powershell
go run ./_cmd/licenses.go -out licenses.txt    # 手元の _cmd/ikkyoku/bin/ の exe の分だけを見る
```

- **何が入っているかは、できた exe のビルド情報から読む**（モジュールの版・ビルドのタグ・OS）。ソースと食い違えば止まる
- 集めるのは、Go のモジュールと npm のパッケージ（lock で dev でないもの）のライセンスのファイルと、
  ソースの注釈に許諾の文ごと書かれているもの（ほかから取り込んだコード）。駒の字の OFL は `core/web/OFL.txt` から入る
- **文がどこにも付いてこないものは `_cmd/licenses/*.txt` に写しを置き、`licenses.go` の `extras` に並べる**
  （Feather のアイコン・Wails が取り込んだ w32 / winc / clipboard / go-webview2・Go の `math` の元の fdlibm）
- **止まったら**: 元のリポジトリからライセンスの文を写して `extras` に足す。止まるのは、ルートにライセンスのファイルが無い
  依存が増えたときと、まだ表記の無い react-icons のアイコン集（`react-icons/fi` 以外）を使ったとき
- ⚠️ **気づけないもの**: 取り込んだ側が権利者の名前だけを書いて許諾の文を付けていないコード（上の w32 など）。
  Wails を上げたら、`pkg/w32` と `internal/` に新しい `Copyright` が増えていないかを見る。
  Windows 版だけを見て作ってある —— macOS・Linux でしか入らないコードの分は確かめていない
- `modernc.org/libc` と `modernc.org/sqlite` の注釈には GCC のヘッダ（GPLv3）の文が残っているが、
  GCC Runtime Library Exception 3.1 が付いた、定数だけのヘッダなので、ここでは載せていない
- 入門用モデルの盤を描いたフォントの表記は要らない（OFL は、フォントで作ったもの〔画像〕には及ばない。フォント自体は入っていない）

### 配布モデルを置く（2026-10-04。今は手で置く）

認識器は **学習データ → 配布モデル → 焼き込み** の 3 段（`_docs/design-capture.md` の
「決定: 認識器は 3 段」）。**配布モデルは焼き込みと同じ形（suteme の配布用の書き出し）**なので、
手元をそのまま zip にすれば配れる:

```powershell
cd _cmd\ikkyoku
Compress-Archive model\* -DestinationPath ikkyoku-model.zip
```

受け取った側は、zip を**既定の置き場所**に展開するだけで次の起動から使われる
（設定タブで場所を変えた・読み直したときはその場で）:

```powershell
Expand-Archive ikkyoku-model.zip -DestinationPath "$env:LOCALAPPDATA\ikkyoku\model"
```

- 別の場所に置くなら設定タブ「盤面認識（suteme）」の「配布モデル」に指す（空なら既定の場所。
  欄が空のときは実際に探している場所が薄く出る）
- ⚠️ **焼き込みより古い配布モデルは「自動」では使われない**（書き出しの記録 `export.json` の日時で比べる）。
  使われていない理由は設定タブの読み込み元の下と、ツールバーの ⚠ に出る
- ⚠️ **exe に入っている suteme と版が合わない書き出しは読めずに下の段（焼き込み）で動く**（⚠ に
  「版が合っていません」と出る）
- **今どこから読んでいるか**は設定タブの読み込み元の下（`RecognizerStatus` を写している）

- `Taskfile.yml` の `includes` から `ios` / `android` を外してある（デスクトップ専用なので。`build/ios`・`build/android`・`build/docker` も削除済み）

## 版を上げる・常用場所へ入れる（`_cmd/build.go`）

版上げ・ビルド情報の反映・コピー・タグは `_cmd/build.go` 1 本でやる（wails3 スキルの標準。どこから呼んでも
リポジトリのルートに移って動く）。**タグは打たない** —— main への PR のマージで GitHub Actions が打つ
（上の「公開する zip を作る」）:

```powershell
go run ./_cmd/build.go version -all    # 今の版・タグの有無・上がる先
go run ./_cmd/build.go install         # 試しに入れる: 焼き込みビルド → 起動中のものを止める → コピー（版もタグもそのまま）
go run ./_cmd/build.go versionup       # 版上げ → ビルド情報だけコミット（minor・major・1.2.3 も）
go run ./_cmd/build.go sync            # 版を上げずにビルド情報を作り直す（コミットしない）
go run ./_cmd/build.go check           # ビルド情報が version にそろっているか
go run ./_cmd/build.go dist -model <フォルダ>   # 公開する zip（描いた盤だけのモデルでなければ止まる）
go run ./_cmd/build.go audit           # npm audit fix → package.json と lock だけコミット（-check は見るだけ）
```

コピー先は **git に入れない `_cmd/local.env`** に書く（人ごとに違う。`-dest D:/tmp/ikkyoku` でその場だけ変えられる）:

```
DEPLOY_DEST=D:/Program Files/ikkyoku
```

- **唯一の正は `_cmd/ikkyoku/version`**（1 行）。⚠️ **`version` も `config.yml` の `info.version` も
  `package.json` も `build/windows/info.json` なども手で書き換えない。** ずれると exe に焼き込まれる値と、
  ファイルのプロパティに出る値が食い違う
- **上がり方**: `v`+今の版のタグがあれば patch +1、無ければ今の版のまま（まだ出していない版を飛ばさない）。
  決める前に GitHub のタグを取ってくる
- **画面とログの版**（`_cmd/ikkyoku/appversion.go`）: `wails3 dev` は `次の版+DEV`、`install` は `次の版+Local`、
  `dist` は `version` のまま。**表示だけで `version` ファイルは変わらない。** ビルドのときに
  `build/<OS>/Taskfile.yml` の `BUILD_INFO` が `build.go ldflags` を呼んで埋め込む
  （⚠️ Wails を上げて Taskfile を作り直したら足し直す）。
  ⚠️ ブランチが最後の版上げのコミットを取り込んでいないと、配った版と同じ番号に印が付く
- ⚠️ **`versionup` / `audit` は `package-lock.json` などに記録していない変更が残っていると止まる。**意図した変更ならコミット、
  ビルドで書き換わっただけなら `git checkout -- <パス>`
- ⚠️ **`install` / `dist` / `audit` は worktree では動かない**（`build.go` の `worktreeBuild`）。本体のチェックアウトで打つ
- **macOS・Linux でも `install` を使う**（2027-01-02。それまでは `powershell` を呼んでいて止まった。Linux は WSL で確かめた。macOS は未確認）。公開している入門用モデルを
  取ってきて入れる。Linux は GTK と WebKit の開発パッケージ（`libgtk-4-dev` / `libwebkitgtk-6.0-dev`）が要る。
  macOS で入るのは `.app` ではなく実行ファイル。⚠️ **`-model` の相対パスはリポジトリのルートから**:

  ```bash
  go run ./_cmd/build.go fetchmodel ../ikkyoku-model
  go run ./_cmd/build.go install -model ../ikkyoku-model -dest ~/ikkyoku
  ```

- ⚠️ **ビルドは `wails3 build` ではなく `build:embed`**（`build.go` の `BuildTask`）。`wails3 build` の exe は
  認識器が焼き込まれないので、学習データも配布モデルも無い所では盤面を読めない
- ⚠️ **コピーするのは exe だけ**（`build.go` の `ExeOnly`。`bin/` を丸ごとにしない）。exe の隣に置くログのレベルの設定
  `ikkyoku-log.json` を巻き込まない。設定と棚は `os.UserConfigDir()/ikkyoku` にあるので、exe を置き換えても消えない
- **以前の `Taskfile.local.yml`（`local:deploy` / `local:install`）と `_cmd/version.go` は 2026-12-22 にやめた。**
  手元に `_cmd/ikkyoku/Taskfile.local.yml` が残っていたら、`DEPLOY_DEST` を `_cmd/local.env` に移して消す
- タスクマネージャに古い名前が残るのは Windows のキャッシュ（スキル `wails3` の pitfalls.md 14）

## worktree と兄弟のモジュール

兄弟の 4 つはタグで引く（2026-10-05 から）ので、**worktree でも Go のビルドに隣のチェックアウトは要らない。**
以前の `../suteme` などを成立させるジャンクション（`.claude/worktrees/core` など）は要らなくなった。
⚠️ **ワークスペースに `go.work` を置いているときは、worktree では `GOWORK=off` を付ける**
（worktree は `use` に入っていないので、上の `go.work` を拾って `directory prefix . does not contain modules listed in go.work` で止まる）。
⚠️ 残っているものを消すときは `Remove-Item -Recurse` を使わないこと（参照先の中身まで消しうる）。
`[System.IO.Directory]::Delete($path, $false)` で reparse point だけを消す。

⚠️ **worktree には `frontend/node_modules` も `frontend/bindings` も無い。**
フロントを触る前に 2 つとも用意する（上記）。

## ⚠️ モジュールが 2 つあることの落とし穴

ルート（`github.com/ShinteLab/ikkyoku`）と `_cmd/ikkyoku`（Wails アプリ）は別の go.mod。
**兄弟の 4 つ（core / suteme / engine / kicho）はどちらもタグで引く**（core は 2026-10-04、残りは 2026-10-05 から）。
replace は `_cmd/ikkyoku` → ルートの 1 本だけ:

```
_cmd/ikkyoku/go.mod       replace github.com/ShinteLab/ikkyoku => ../../
```

- ⚠️ **手元の兄弟を直しても ikkyoku には入らない。** 向こうでタグを打って push し、
  **2 つの go.mod の両方で**バージョンを上げる:

  ```bash
  go mod edit -require=github.com/ShinteLab/suteme@vX.Y.Z
  go mod edit -modfile=_cmd/ikkyoku/go.mod -require=github.com/ShinteLab/suteme@vX.Y.Z
  go mod tidy
  ```

  `_cmd/ikkyoku` の `go mod tidy` も流す（`cd _cmd/ikkyoku` で）。兄弟どうしの依存（suteme → core など）は
  MVS で大きいほうが選ばれるので、**ikkyoku の go.mod の版が向こうの要求より古いと `go mod tidy` で上がる**
  （core を上げずに suteme だけ上げても、suteme が新しい core を要求していれば core も動く。差分を見ること）
- ⚠️ **タグは向こうの go.mod の replace を外したコミットに打つこと。** 外す前のコミットのタグを引くと、
  `replace ../core` と仮の版（`v0.0.0-00010101…`）を持ったモジュールが入ってくる
  （2026-10-05 に suteme v0.2.0 がそうだったので v0.2.1 を打ち直した）
- ⚠️ **push する前に取りに行かないこと。** proxy.golang.org と sum.golang.org は「無い」という答えを
  しばらく覚えるので、push のあとでも 30 分ほど 404 が続く（2026-10-04 に core v0.2.0 で踏んだ）。
  先に `git ls-remote --tags origin` で上がっているのを確かめる
- ⚠️ **タグを付け直さないこと。直したいなら次の版を打つ**（2026-10-06 に suteme v0.2.2 で踏んだ）。
  proxy.golang.org と sum.golang.org は**最初に取られたときの中身を覚え続ける**（sum.golang.org は
  書き換えられない）ので、付け直しても go の側には古い中身が来る。v0.2.2 は features を main に
  入れる前のコミット（`548740d`）に打たれ、それが一度取られたあとで `7342691` へ付け直したが、
  proxy は前のコミットを返し続けたので v0.2.3 を打ち直した。**待っても直らない**（404 の件とは別）。
  （番号は 2026-12-26 に suteme の履歴を書き換えた後のもの。v0.2.2 のタグはそのとき消した）
  ⚠️ **取りに行く前に、タグが目当てのコミットに付いているか確かめること**
  （`git ls-remote --tags origin` のハッシュと、`git merge-base --is-ancestor <要るコミット> <タグ>`）。
  proxy が何を返しているかは `curl https://proxy.golang.org/github.com/!shinte!lab/<名前>/@v/<版>.info` の `Hash` で見られる
- **`_cmd/ikkyoku` にもルートと同じ require が要る。** path 置換されたモジュール自身の replace は
  無視される（`ikkyoku` を `../../` で参照している以上、`ikkyoku/go.mod` の replace は効かない）
- ⚠️ **kicho の公開 API を変えたら、タグを打つ前に kicho 側で `.\check-consumers.ps1` を流すこと** ——
  kicho で `go build ./...` を通しても ikkyoku はコンパイルされない
  （2026-09-07 に向こうが `Store()` を閉じて公開 API を `Library` に集めた）
- ⚠️ **`kicho` はルートモジュールが使う**（`app/kifuservice.go`）ので、**go.mod は 2 つとも require する**
- ⚠️ **`go mod tidy` の後は require 行が消えていないか確認すること。** `_cmd` 配下は
  `go build ./...` の走査対象外なので、そこだけが必要とする依存は消される。
  今は該当が無い（ルートパッケージ自体が `screenshot` と `hotkey` を使っている）。
  **`_cmd` 専用の依存を足すときに効く**
- ⚠️ **`golang.org/x/image` の `// indirect` を外さないこと**（`core/shogifont` 経由で、
  `piecefont` が直に import しているわけではない）
- **exe の大きさ**: `go build` だけの素の exe が **36.9MB**（kicho 以前は 19.2MB。
  sqlite と goja が効いている）

## PureGo を維持する

新しい依存を足すときは、Windows で `CGO_ENABLED=0` のままビルドが通るか
**実際に確認してから**採用すること（`engine` が PureGo、`kicho` が
`modernc.org/sqlite` を使っているのも同じ理由）。

## 関連

| | |
|---|---|
| スキル `wails3` | Wails3 全般。⚠️ **alpha2.117 前提なので v3.2.0（2026-12-26 時点の CLI と `go.mod`）と食い違う** |
| `_cmd/ikkyoku/AGENTS.md`（索引）→ `_docs/cmd-windows.md` / `_docs/cmd-frame.md` | ウィンドウ・Frameless・Win32 まわりの制約 |
