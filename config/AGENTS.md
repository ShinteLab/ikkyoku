# config の AGENTS.md

**設定の型と読み書き**（ルートの `AGENTS.md` から分けた。2026-12-25）。画面へ出す Service は `app/settings*.go`（`_docs/app-files.md`）。

| 場所 | 役割 |
|---|---|
| `config/` | **設定はすべてここ**（`config/config.go` が型と読み書き。エンジンは `engines.go`・駒の字と色は `piece.go`・選択肢と秒数は `values.go`・置き場所は `paths.go`。2026-12-06 に分けた。2026-11-13 にルートパッケージから移した。標準ライブラリとルートの `Region` のみ。⚠️ **ルートパッケージからは参照しない**・⚠️ **JSON のキーは変えない**）。⚠️ **各項目の約束はフィールドのコメント**。共通の型は 3 つ —— **bool はゼロ値が既定になる向きで持つ**（`Hide...`）・**既定の解決は関数 1 か所**（`ThinkSeconds` / `KifuDB` / `PonanzaConstantOr` など）・**知らない値は読める値に丸めて安全側に倒す**（`NormalizeEvalAxis` / `NormalizeGyoku` / `PieceInk`）。⚠️ **棚の既定は `ikkyoku/kicho.db`**（kicho アプリと同じ SQLite を 2 プロセスから開かない） |

## テスト

`config/*_test.go`（2026-12-06 に `config_test.go` を同じ分け方で分けた）。⚠️ **`config/` のテストが一番の歯止め** ——
設定の読み違いは**画面に何も出ないまま**振る舞いが変わる（外部エンジンが黙って同梱に戻る・
「無制限（0）」が次の起動で既定に戻る・エンジンの ID を使い回して評価値が別のエンジンの
ものとして読まれる・TTC の書体番号が落ちて別の書体で焼く）。何を見ているかは各テストのコメント。
