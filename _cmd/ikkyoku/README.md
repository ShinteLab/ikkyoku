# ikkyoku（Wails3 アプリ）

`ikkyoku` のデスクトップアプリ本体。**独立したネストモジュール**（`module ikkyoku`）で、
ルートの `github.com/ShinteLab/ikkyoku` を `replace` で相対参照している。

⚠️ **ここに置くのは「Wails の口が要るもの」だけ。** フロントに公開する Service は
ルート側の `app/`、ガイド枠の幾何は `guide/` にある。ここに残っているのは
main・`CaptureService`（ウィンドウと HWND を触る）・ウィンドウ／Win32 まわり。

## ビルド

```powershell
npm --prefix frontend install     # 初回のみ
wails3 generate bindings -ts -i   # ⚠️ クローン直後・worktree では先に必要
wails3 build                      # frontend ビルド〜bindings 生成〜go build まで一括
wails3 dev                        # 開発モード

# 手元のモデル(_cmd/ikkyoku/model)は suteme で作る: go run ./_cmd/suteme-training -export -gzip -out <ここの model>
task build:embed                  # 配布用: 認識器を焼き込んだ exe
```

版上げ・常用の場所への配置は、リポジトリのルートで `_cmd/build.go`（手順は `_docs/skills/ikkyoku-build/SKILL.md`）:

```powershell
go run ./_cmd/build.go install    # 試しに入れる（版は上げない。表示は 次の版+Local）
go run ./_cmd/build.go versionup  # 版を上げてコミットする（タグと公開する zip は GitHub Actions が作る）
```

⚠️ **`frontend/bindings/` は生成物で git に入っていない。** クローン直後や
git worktree では存在しないので、`npm run build` や `tsc` を単独で打つ前に
一度生成すること（`wails3 build` / `wails3 dev` は自動で生成する）。

## ウィンドウ（5 枚）

同じフロントを URL クエリで出し分けている（`frontend/src/main.ts`）。

| ウィンドウ | URL | 役割 |
|---|---|---|
| 枠 | `/?window=frame` | 盤に重ねる透過ウィンドウ。**「どこを撮るか」の定義そのもの** |
| メイン画面 | `/?window=main` | アプリ本体（5 タブ）。**閉じるとアプリが終了する** |
| 評価値グラフ | `/?window=evalgraph` | 解析タブから切り離したグラフ。**閉じるとドックに戻る** |
| 候補手 | `/?window=study` | 解析タブから切り離した候補手。同上 |
| 手順 | `/?window=moves` | 解析タブから切り離した手順。同上 |

## 設計判断はどこに書いてあるか

**このディレクトリの詳細は `AGENTS.md`（このディレクトリ）。**
透過・Frameless・キャプチャ領域の決め方・ウィンドウ状態の永続化・ペインの切り離し・
踏んだ罠（`app.Run()` の前の `Show()` は効かない、など）は全部そちらにまとめてある。
