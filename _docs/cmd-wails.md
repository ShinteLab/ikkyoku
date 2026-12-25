# _cmd/ikkyoku: 構成・Wails の版・React を使わないこと

**Wails の CLI を上げる・モジュールの構成を変える・アイコンや npm の依存を足すときに読む。** `_cmd/ikkyoku/AGENTS.md` から分けた**制約**（「⚠️ …しないこと」）で、
⚠️ **自動では読まれないので、触る前に必ずここを開くこと**（索引は `_cmd/ikkyoku/AGENTS.md`。2026-12-25 に分けた）。

`_cmd/ikkyoku/` に置いてある。数値で座標を指定する方式（盤面に枠を合わせる操作では
実用的ではない）の代わりに、画面に重ねる透過ウィンドウで領域を視覚的に合わせられるようにしたもの。
**現状 `ikkyoku` は「ルートパッケージ（ライブラリ）＋この GUI アプリ」の 2 つだけの構成で、
CLI は無い。**

- **独立したネストモジュール**（`kicho/_cmd/kicho`・`prokishi/_cmd/prokishi-server` と同じ構成）。
  `module ikkyoku`、`replace github.com/ShinteLab/ikkyoku => ../../` でルートパッケージを参照する
- **Wails のバージョンは手元の CLI に追従している。** このディレクトリを作った時点の CLI は
  `v3.0.0-beta.3` だった（`wails3 skill` が前提にしている `alpha2.117` より新しい）。
  ⚠️ **2026-12-26 時点では CLI も `go.mod` も `v3.2.0`**（2026-09-08 時点は beta.16、
  2026-10-04 時点は beta.26、2026-11-13 時点は v3.0.0）。**下に出てくる beta.3 の話はそのとき確かめたもの**で、
  beta.16 でも beta.26 でも v3.0.0 でも v3.2.0 でも再確認はしていない。
  `wails3 init` の `-t vanilla` フラグは **beta.3 では無視され、常に React テンプレートが
  生成される**（実機で確認したバグ）。そのため `wails3 init -t vanilla` の出力を
  React 抜きの vanilla TypeScript に手作業で作り直してある。将来 CLI を上げたときは
  この制約が直っているか確認すること
- **UI は素の DOM 操作で書く（React でアプリを組まない）。** ただしアイコンに
  `react-icons` を使っており、それが要素を組むためだけに `react` が入っている。
  react-icons が配るのは React コンポーネントで、SVG 文字列を取り出す公開 API が無いため、
  `frontend/src/icon.ts` がアイコンの返す要素の木を**マウント時に一度だけ**自前で
  SVG 文字列に直して `innerHTML` に埋める。**React の使用箇所はここだけ**。
  ⚠️ **`react-dom` を戻さない**（2026-12-08 に外した。`renderToStaticMarkup` のためだけに
  出力の 4 割近い約 180KB を抱え、vite の 500KB 超えの警告の元だった）。
  アイコンを増やすときも `iconMarkup()` を通すこと
