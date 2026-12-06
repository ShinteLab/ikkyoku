// 訂正タブの盤に重ねる透明な 9x9 のグリッドと、視点の読み替え（`applyFlip`）・位置合わせ（`layoutGrid`）。
// 2026-12-06 に editor.ts から分けた。掴む・回すの listener は `editordrag.ts` が付ける。

export interface EditorGridHandle {
  // grid は盤に重ねたグリッド（`.edit-grid`）。
  grid: HTMLDivElement;
  // cells は 81 マス。**並びは見た目の順**で、局面の座標は `dataset` に入っている。
  cells: HTMLDivElement[];
  // flipped は表示視点（手前が後手か）。訂正タブでは動かない（下の「視点」）。
  flipped(): boolean;
  // layoutGrid はグリッドを盤のマス目に合わせる。
  layoutGrid(): void;
}

export function mountEditorGrid(stage: HTMLElement): EditorGridHandle {
  // ---- 盤に重ねるグリッド -------------------------------------------------
  //
  // ⚠️ **SVG の実寸を測って置く。** 以前は「箱に対する割合(inset: 5%)」で重ねていたが、
  // それは**箱と SVG が必ず同じ大きさである**ことに依存していて、ウィンドウの高さを
  // 変えると崩れた（SVG は `max-width` と固有サイズ 560 で決まるので、箱のほうだけが
  // 先に変わる瞬間がある）。**駒の見た目とクリック領域がずれるという最悪の壊れ方**を
  // するので、箱の大きさを当てにしないこと。
  //
  // 測るのは SVG の描画領域そのもので、そこから外周（MARGIN/全体 = 28/560）を除いた
  // 内側が 9x9 のマス。この比率だけは core/web の定数（CELL=56 / MARGIN=28）に
  // 由来するので、**向こうが変わったらここも直す**。
  const grid = document.createElement("div");
  grid.className = "edit-grid";
  const cells: HTMLDivElement[] = [];
  for (let rank = 0; rank < 9; rank++) {
    for (let file = 0; file < 9; file++) {
      const cell = document.createElement("div");
      cell.className = "edit-cell";
      cell.dataset.rank = String(rank);
      cell.dataset.file = String(file);
      grid.appendChild(cell);
      cells.push(cell);
    }
  }
  stage.appendChild(grid);

  // ---- 視点（**訂正タブでは反転しない**。2026-08-18） ---------------------
  //
  // ⚠️ **訂正タブに視点の切り替えは無い。** 訂正は**撮った画像と見比べて直す**作業
  // なので、盤は**撮ったとおり**（上向きに写っている側が手前）で固定する。裏から
  // 眺める選択肢があると、**すぐ下の「目線」と混同する**（あちらは局面そのものの
  // 向きの話）。反転が要るのは解析タブのほうで、そちらには残してある。
  //
  // 読み替えの仕掛け（`applyFlip` / `nearSide`）は**そのまま残す** —— 駒台の見出しや
  // 駒の向きがこれを見ており、`flipped` が動かないだけで意味は変わらない。
  //
  // ⚠️ **局面には一切効かない。** 反転するのは `<shogi-board>` の絵（`flip` 属性）と
  // 駒台の置き場所だけで、`PositionService` が持つ盤・先後・手番・SFEN は動かない。
  // **取り込みで反転しないという約束**（撮った画像と盤面が一致していること。
  // 学習データのラベルは画素と一致していなければならない）と両立するのはこのため。
  //
  // ⚠️ **そのぶん「見た目の位置」と「局面のマス」が反対になる。** グリッドの DOM は
  // **見た目の順**（左上から右下）に並んでいるので、`dataset` に入れる rank/file の
  // ほうを局面の座標に読み替える。こうしておくと、掴む・置く・回すの処理は
  // 視点を一切知らずに済む（読み替えが 1 か所に閉じる）。
  //
  // ⚠️ **反転すると座標の表示も変わる**（筋が左から 1・2・…、段が下から一・二・…
  // なので **左下が 1一**）。ツールチップ（`cellLabel`）は dataset の局面座標から
  // 作っているので、読み替えさえ正しければ自動で付いてくる。
  const flipped = false;
  const applyFlip = () => {
    for (let i = 0; i < cells.length; i++) {
      const vr = Math.floor(i / 9);
      const vf = i % 9;
      cells[i].dataset.rank = String(flipped ? 8 - vr : vr);
      cells[i].dataset.file = String(flipped ? 8 - vf : vf);
    }
  };
  // ⚠️ **一度は通すこと。** 今は `flipped` が動かないので結果は「見た目の順のまま」に
  // なるが、**読み替えの入口をここ 1 か所に保っておく**（グリッドの DOM の順と
  // 局面のマスを結ぶのはこの関数だけ、という前提を崩さない）。
  applyFlip();

  // グリッドの位置の基準は「箱」であることを、CSS 任せにせずここでも保証する。
  // **CSS が効いていないと基準がページ全体になり、グリッドが丸ごとずれる**
  // （コメントの閉じ忘れで .board-stage のルールが丸ごと捨てられていて、実際に踏んだ）。
  if (getComputedStyle(stage).position === "static") {
    stage.style.position = "relative";
  }

  // 盤の SVG 座標（core/web の shogi-board.js）。マス目は (MARGIN, MARGIN) から
  // CELL*9 の正方形。**向こうが変わったらここも直す。**
  const SVG_MARGIN = 28;
  const SVG_CELL = 56;

  // グリッドを盤のマス目に合わせる。**サイズが変わりうる場面すべてで呼ぶこと**
  // （ウィンドウのリサイズ・盤の描き直し・訂正モードの切り替え）。
  //
  // ⚠️ **SVG の要素の矩形ではなく、SVG 座標を画面座標へ変換して使う**
  // （`getScreenCTM`）。`<shogi-board>` の SVG は `preserveAspectRatio` が既定
  // （`xMidYMid meet`）なので、**要素の箱が正方形でないと絵は箱の中で中央寄せになり、
  // 左右に余白ができる**。箱の左端から測ると、その余白のぶんだけ横にずれる
  // （実際にそうなっていた）。CTM なら余白も拡大率もまとめて解決される。
  const layoutGrid = () => {
    const svg = stage.querySelector("shogi-board")?.shadowRoot?.querySelector("svg");
    const ctm = svg?.getScreenCTM();
    if (!svg || !ctm) {
      // まだ <shogi-board> が読み込まれていない。描き直しのときに再度呼ばれる。
      grid.style.display = "none";
      return;
    }
    const at = (x: number, y: number) => {
      const p = svg.createSVGPoint();
      p.x = x;
      p.y = y;
      return p.matrixTransform(ctm);
    };
    const topLeft = at(SVG_MARGIN, SVG_MARGIN);
    const bottomRight = at(SVG_MARGIN + SVG_CELL * 9, SVG_MARGIN + SVG_CELL * 9);
    // 基準は**実際に効いている位置の基準**（offsetParent）。stage を決め打ちにすると、
    // 何かの拍子に stage が基準でなくなったときに丸ごとずれる。
    const base = (grid.offsetParent ?? stage).getBoundingClientRect();
    const w = bottomRight.x - topLeft.x;
    const h = bottomRight.y - topLeft.y;
    if (w <= 0 || h <= 0) {
      grid.style.display = "none";
      return;
    }
    grid.style.display = "";
    grid.style.left = `${topLeft.x - base.left}px`;
    grid.style.top = `${topLeft.y - base.top}px`;
    grid.style.width = `${w}px`;
    grid.style.height = `${h}px`;
  };

  // 盤の大きさは「ウィンドウの高さ」でも変わる（CSS の min(...) に 100vh が入る）ので、
  // 箱の観測だけでは足りない。ResizeObserver は箱、resize はウィンドウを見る。
  const observer = new ResizeObserver(() => layoutGrid());
  observer.observe(stage);
  window.addEventListener("resize", layoutGrid);

  return { grid, cells, flipped: () => flipped, layoutGrid };
}
