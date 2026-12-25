# recognize の AGENTS.md

**画像 → 盤面。`suteme` を呼ぶだけの層。** ⚠️ **認識器をここに書かない**（suteme の責務）。
⚠️ **Phase 3 の局面矯正層もここに入れない** —— あちらは**画像を一切持たない**層
（`position`）。境界は「`recognize` が返した盤面を受け取ったら、そこから先は画像を見ない」。

## 使う API（`github.com/ShinteLab/suteme`）

| 関数 | 用途 |
|---|---|
| `Recognize(img image.Image, opts ...Option) (*Result, error)` | **画像 → 盤面。これが本命の継ぎ目。** 盤面・信頼度・駒数・検証結果まで 1 回で返る |
| `LoadSFEN(img image.Image, opts ...Option) (string, error)` | 盤面文字列だけでよいとき。`Recognize` の薄い皮 |
| `LoadPredictor(dir string) (Predictor, error)` | dir から駒種推論器を読む（`_docs/recognize-training.md`） |
| `SetPredictor(p Predictor)` | 以後の認識が使う推論器を差し替える。`nil` で既定探索に戻る（⚠️ ikkyoku は既定探索を使わない。`FromImage` が手前で断る） |
| `LoadStripJudge(path string) (*StripJudge, error)` | 盤の縁の帯の判定器を読む（`_docs/recognize-training.md`）。無い・空・壊れているはエラー（`Set.StripErr`） |
| `SetStripJudge(j *StripJudge)` | 以後の検出が使う帯の判定器。⚠️ **`nil` は「使わない」**。既定探索に戻すのは `ResetStripJudge` |

**`ValidatePieces` / `PieceValidation` は無くなった。** 検証は `Recognize` に統合され、
`Result.Warnings()`（日本語メッセージ）/ `Result.Violations`（種類つき）/ `Result.HandTotal` で取る。

### オプション（`suteme.Option`）— ikkyoku は既定のまま呼ぶ

`suteme` の既定は「全部調べるが、エラーにはしない」。**これが ikkyoku の設計原則3
「段階的に劣化すること」とそのまま一致する**ので、`recognize.FromImage` はオプションを
何も渡さない。駒数が合わない盤面でも撮った 1 局面は解析させたく、「おかしい」は
`Warnings` として UI に出して訂正 UI（Phase 5）で直す、という流れになる。

| オプション | 使うか |
|---|---|
| `ReadCells(img, br, idx, WithPredictor(m))` | **指定したマスだけを読む**（`recognize.ReadCells`。2026-10-07。追従の速い経路で成・不成や打った駒を決める）。2026-12-06（suteme v0.4.0）から**マスの読み方は suteme の 1 か所**で、81 マスを読む `Recognize` の `Debug.Cells` と同じ答えになる。⚠️ **マスを自前で切り出して推論しないこと**（以前はそうしていて、空きの境目が `Recognize` と食い違っていた）。⚠️ **確信度が `ReadCellMinConf` 未満なら "?"**（決め打ちさせない。suteme は返さないのでここで判定する）。⚠️ **画像と盤の矩形に重ならないマスは "?"**（suteme は空きと同じ形で返す）。⚠️ **"?" でも向き（`CellRead.Side`）は返す**（2026-10-07。速い経路が行き先の先後を確かめる。成駒は種類が読めないのが普通） |
| `WithErrorOn(c sfen.Check)` / `WithStrict()` | **使わない。** 違反をエラーにすると「撮ったのに何も出ない」になる |
| `WithHandTo(side)` | **使わない。** 先後の割り振りは盤面から決まらない（設計原則5）。人間が決める |
| `WithTurn` / `WithMoveNumber` | 未使用。手番を持つのは Phase 3 の局面矯正層の仕事 |
| `WithPredictor(p)` | `ReadCells` でだけ使う（`Set.Use` で差し替えた推論器をそのまま渡す）。`Recognize` の学習データの指定は `SetPredictor` 側で一括して行っている（`_docs/recognize-training.md`） |
| `WithRegion` | **同じ 1 枚を `DetectRegion` に掛けて見つけた盤を渡すときだけ**（`recognize.InRegion`。2026-12-26。追従が盤を 2 回探さない）。⚠️ **別の 1 枚の盤・ガイド枠の座標を渡さない**（盤の位置がわずかにずれても読みが変わる） |
| `WithRect` | 未使用 |

`recognize.FromImage` は `...recognize.Option`（= `suteme.Option` の型エイリアス）を
受け取るので、必要になった呼び出し側がその場で指定できる。**ikkyoku 側でオプションを
包み直さないこと**（チェックの種類は `core/sfen` の語彙で、包むと二重定義になる）。

## ⚠️ 触る前に読む文書（**自動では読まれない**）

**このディレクトリの制約は、話題ごとに `_docs/recognize-*.md` へ分けてある**（2026-12-06。
1 枚で 30KB あった）。**この表で触るものを引き、その文書を開いてから直すこと。**
冒頭の 2 つの ⚠️ と「使う API」と「想定される躓き」は、どこを触っても効くのでここに残した。

| 触るもの | 読む文書 |
|---|---|
| `predictor.go`・学習データ / モデルの探し先（駒種推論器・盤の縁の帯の判定器） | `_docs/recognize-training.md` |
| `sources.go`（`LoadSources`）・`embedded.go`・焼き込み（`_cmd/ikkyoku/model/`） | `_docs/recognize-sources.md`（ビルドの手順はスキル `ikkyoku-build` からも引く） |
| `recognize.go` / `detect.go` / `cells.go`（認識の呼び方・結果の読み方） | `_docs/recognize-findings.md` |
| `signature.go`（`Signature`）・`confidence.go`（`CellConfidence`） | `_docs/recognize-signature.md` |

⚠️ **書き足すときも同じ置き場所に。** ここ（`recognize/AGENTS.md`）に積むと、また 1 枚で
読めない長さに戻る。

## 想定される躓き

- **`suteme` の認識精度はまだ十分ではない。**
  ABEMA の CG 盤は毎回同じ描画なので本来はテンプレートマッチでほぼ解けるはずだが、
  現行の `suteme` がその前提でチューニングされているとは限らない。
  **精度が出なくても Phase 2 の失敗ではない。「今どれくらいか」が分かれば成功**
- **撮り溜めた PNG がそのまま `suteme` の学習データになる。**
  訂正 UI（Phase 5）で人間が直した結果が正解ラベルになるので、
  訂正 UI は認識精度の改善サイクルの一部でもある
- 実盤のカメラ映像（対局室の俯瞰）と CG 盤は**難易度が桁違い**。
  同じパイプラインに押し込まず、まず CG 盤で成立させること
