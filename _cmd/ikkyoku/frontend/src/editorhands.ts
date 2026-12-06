// 訂正タブの「足りない駒」と駒台の中身を描く（`renderMissing` / `renderHands`）。
// 2026-12-06 に editor.ts から分けた。枠そのもの（`.missing-zone` / `.hand-zone`）を作るのは editor.ts のまま。
import type { Stock } from "../bindings/github.com/ShinteLab/ikkyoku/position/models";

export interface EditorHandsOptions {
  // missingChips は「足りない駒」の枠の中のチップの入れ物。
  missingChips: HTMLElement;
  // handZones は駒台 2 つ（`dataset.black` で先後を見分ける）。
  handZones: HTMLElement[];
  // flipped は表示視点（`editorgrid.ts`）。奥の側の駒台を逆順に並べるのに使う。
  flipped(): boolean;
}

export interface EditorHandsHandle {
  // renderMissing は「足りない駒」（手合割なら「使わない駒」）のチップを作り直す。
  renderMissing(inv: Stock[], handsFixed: boolean, mateProblem: boolean): void;
  // renderHands は先手・後手の駒台のチップを作り直す。
  renderHands(inv: Stock[]): void;
}

export function mountEditorHands(opts: EditorHandsOptions): EditorHandsHandle {
  const { missingChips, handZones, flipped } = opts;

  // ---- 足りない駒と駒台 ---------------------------------------------------
  //
  // 「足りない駒」＝ **存在するはずなのに盤にも駒台にも無い駒**（先後未決）。
  // 駒数保存則からどちらかの駒台にあるはずだが、**どちらかは盤面からは決まらない**
  // ので、決まるまでここに置く（設計原則5）。決めるのは駒台へのドラッグ。
  //
  // **駒種は常に全部（表のみ）並べる。** 足りている駒は非活性の見た目にするだけで、
  // **掴めなくはしない**（在庫が尽きていても置ける。設計原則3・4）。並びが毎回同じに
  // なるので、どこを掴めばよいかが変わらないのも利点。枚数はバッジで出す。
  //
  // ⚠️ **逆算をやめているときは `unused`（この対局で使わない駒）を出す**
  // （2026-09-12）。**数の出どころが替わるだけで、掴めることは変わらない** ——
  // 「使わない駒」から盤へ置けないと、駒落ちの局面を直せなくなる。
  // ⚠️ **数は Go 側が出したものをそのまま出すこと**（`unassigned` と `unused` は
  // 逆算するかしないかの裏表で、**同時には立たない**）。ここで足し引きしない。
  function renderMissing(inv: Stock[], handsFixed: boolean, mateProblem: boolean) {
    missingChips.replaceChildren();
    for (const s of inv) {
      // 出す数（平手 = 先後が未決の枚数 / 手合割 = この対局で使わない枚数）。
      const n = handsFixed ? s.unused : s.unassigned;
      // 縦 1 列。**並びは Inventory の順（歩香桂銀金角飛王）のまま**で、
      // 足りていても消さない（位置が動くと、どこを掴むかが毎回変わる）。
      const row = document.createElement("div");
      row.className = "missing-row";

      const chip = document.createElement("div");
      chip.className = "stock-chip is-missing";
      // **足りていても掴める。** 上限で止めると「余計な駒を外す前に正しい駒を
      // 置けない」という詰みが起きる（設計原則3・4）。見た目だけ非活性にする。
      chip.dataset.piece = String(s.piece);
      chip.textContent = s.letter;
      // ⚠️ **0 枚は必ず薄くする**（2026-09-12 に詰将棋だけ濃くして戻した）。
      // **薄い＝この枠には載っていない**、という読み方が枠全体の約束で、
      // 詰将棋だけ濃くすると**余りが玉方の駒台へ移ったのに、まだここに
      // 残っているように見える**（実機で「玉以外も載っている」と読めた）。
      // **掴めることは薄さと関係が無い**（説明は行の title に出す）。
      chip.classList.toggle("is-spare", n <= 0);

      const count = document.createElement("span");
      count.className = "missing-count";
      count.textContent = n > 0 ? String(n) : "";

      row.title =
        n > 0
          ? handsFixed
            ? `${s.name} ${n}枚はこの対局で使いません（駒落ちで落とした駒・詰将棋で使わない駒）。` +
              `持ち駒にするなら駒台へドラッグしてください。盤へも置けます`
            : `${s.name} ${n}枚（どちらの駒台か未決）。` +
              `クリックすると掴んだままになり、盤を押すたびに置けます（Esc で離す）。` +
              `駒台へドラッグすると持ち主が決まり、盤へドラッグすると先手の駒として置きます`
          : mateProblem
            ? `${s.name}をここから盤に置けます（置いたぶんは玉方の持駒から回ります）。` +
              `クリックすると掴んだままになり、盤を押すたびに置けます（Esc で離す）`
            : `${s.name}は足りています。それでも盤にも駒台にも置けます` +
              `（置くと多すぎる警告が出ます）`;
      row.append(chip, count);
      missingChips.appendChild(row);
    }
  }

  // 駒台。**盤に無い駒のうち、持ち主が決まったもの**を並べる。
  // ここからは盤へ打てるし、反対側の駒台へ移せる。
  //
  // **枚数は数字ではなく駒そのものの数で見せる**（歩 5 枚なら駒を 5 枚並べる）。
  // 「歩5」と書くより、実際の駒台と同じで一目で分かるため。
  function renderHands(inv: Stock[]) {
    for (const zone of handZones) {
      const black = zone.dataset.black === "true";
      const chips = zone.querySelector<HTMLDivElement>(".hand-chips")!;
      chips.replaceChildren();
      let total = 0;
      // 並びは駒台に置く順（歩香桂銀金角飛王。Go 側の Inventory がその順で返す）。
      // **駒が 180 度回っている側は逆順に並べる。** そちら側から読んだときに
      // 同じ並びに見えるのがこの向きだから。
      //
      // ⚠️ **回っているのは「後手」ではなく「奥の側」。** 視点を反転すると
      // 手前が後手になるので、**逆順にする相手も入れ替わる**（`black === flipped`）。
      // 片方だけ直すと、反転したときに駒台の並びだけ上下逆に読むことになる。
      for (const s of black === flipped() ? [...inv].reverse() : inv) {
        const n = black ? s.handBlack : s.handWhite;
        for (let i = 0; i < n; i++) {
          total++;
          const chip = document.createElement("div");
          chip.className = black ? "stock-chip" : "stock-chip is-white";
          chip.dataset.piece = String(s.piece);
          chip.dataset.hand = "true";
          chip.textContent = black ? s.letter : s.letter.toLowerCase();
          chip.title = `${black ? "先手" : "後手"}の${s.name}（${n}枚）`;
          chips.appendChild(chip);
        }
      }
      zone.classList.toggle("is-empty", total === 0);
    }
  }

  return { renderMissing, renderHands };
}
