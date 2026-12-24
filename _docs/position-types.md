# position: 型と関数の一覧

**`board.go` / `position.go` / `edit.go` / `changed.go` / `original.go` / `kifu.go` を触るときに読む。** `position/AGENTS.md` から分けた**制約**（「⚠️ …しないこと」）で、
⚠️ **自動では読まれないので、触る前に必ずここを開くこと**（索引は `position/AGENTS.md`。2026-12-25 に分けた）。

## 入っているもの（`board.go` / `position.go`）

継ぎ目は **`recognize.Board.SFEN` → `position.FromBoardSFEN`**。ここから先は画像を見ない。

| 型 / 関数 | 役割 |
|---|---|
| `Cell` | 1 マス。`NewCell(piece, black, promoted)` で作る。**ゼロ値が空マス** |
| `Board` | 9x9。`At` / `Set`（訂正の入口）/ `SFEN()` / `Inspect(checks)` / `Clone()` |
| `Position` | 盤面 + `Turn` + `MoveNumber` + 駒台の割り振り。`SFEN()` / `Warnings()` / `Violations()` |
| `Stock` / `Inventory()` | **「存在するはずの駒」の在庫**（`edit.go`）。残り = 上限 − 盤上で、**負なら過剰**。訂正 UI の駒箱はこれを並べる |
| `Place` / `Remove` / `Move` / `TogglePromoted` / `FlipSide` | 訂正の操作（`edit.go`）。**合法性は問わない** |
| `MateProblem` / `NormalizeMateHands` | **詰将棋か**（2026-09-12）。⚠️ **`Warnings()` が「攻方の玉がありません」を言わなくなる**（詰将棋では正しい姿。**玉方の玉が無いときは言う**）。余りは**全部が玉方（後手）の持駒**で、保つ約束は **玉方 = 逆算した合計 − 攻方**。⚠️ **駒台に実体として載せる**（計算で見せるだけだと `FromHand` が掴めない）・⚠️ **1 操作ごとに `NormalizeMateHands` を呼ぶ**（それが「属性」の実装）・⚠️ **`HandsFixed` とは排他**・⚠️ **`Clone()` で写すこと** |
| `Game` | 対局の素性。**`core/kifu.Document` のエイリアス**（対局者を定義し直さない） |
| `Connect` / `ConnectSFEN` | **盤面の差分を合法手の経路で手順に復元する**（`connect.go`。Phase 6）。確定局面と**盤面だけ**を受け、そこに至る手順を探す。⚠️ **一意でなければ `Moves` は空**（`_docs/position-connect.md`） |
| `ChangedMoves` / `MatchCost` | **変わったマスの組から手順を割り出す**（`changed.go`。2026-10-07。追従の速い経路）と、**盤 1 つが撮った盤面とどれだけ食い違うか**（`rank.go`）。⚠️ **駒の種類は見ない** —— 成・不成、打った駒の種類は見分けられないので複数返す（決めるのは呼び出し側）。⚠️ **中身が変わったのに見た目が変わっていないマスがある手順は採らない**。⚠️ **短い答えが色付けのマス（extra）を見た目だけで済ませたら、そのマスの中身を変える長い手順も返す**（2026-10-08。色付けのマスに打たれた歩を落とした）。**`SideChangedMoves` / `SideFits`**（2026-10-09）は推測の手の差し替え用で、**先後と駒の有無だけで比べ、どちらの盤でも空きのマスは変わっていてよい**（推測の手が種類を外していると行き先の見た目が変わらない・光ったマス）。⚠️ **駒のあるマスが光っただけでは合わない** |
| `ReadOriginal` / `Original.Build` / `KifuFix` | **原本と直しの表**（`original.go`。2026-11-19）。原本は**盤に当てられない手より先も持つ**（直したあと続きを読み直すため）。`Build` は表（置き換え・足す・飛ばす。⚠️ **手数は原本の手数**）を当ててから 1 手ずつ指し、止まった手（`Stop`。反則手かどうか・残りの原本の表記）と本譜の手の出どころ（`Plies`）を返す。⚠️ **当てる前に原本の表記を比べ、違えば `Dropped` で返す**（黙って当てない）。⚠️ **KI2 は直した手を表記で読ませて変換器を進める**（「同」が直した手の移動先を指すように。読めなければ局面から作り直す）。仕組みは `_docs/app-kifu-fix.md` |
| `FromKifu` / `FromKIF` / `FromCSA` / `FromKI2` / `FromFullSFEN` | **棋譜・完全形 SFEN の取り込み**（`kifu.go`）。⚠️ `FromBoardSFEN`（認識の入口。未決だらけ）とは別物で、こちらは**手番も持ち駒も決まった局面**を返す。**入口は `FromKifu`**（形式の見分けは `kifu.IsCSA` / `kifu.IsKI2`。2026-11-15・KI2 は 2026-11-18）。⚠️ **組み立ては `Original.Build` の 1 本**（KIF・CSA・KI2 はどれも原本に寄せてから通す。形式ごとに分けない）。⚠️ **KI2 の「何か読めたか」は盤に当てる前の原本で見る**（当てた後だと 1 手目の誤記で断る）・**`Total` は原本の手数** |
