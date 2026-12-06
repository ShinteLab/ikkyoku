// 訂正タブのドラッグ（pointer events）・掴んだまま連続で置く（`armed`）・落とし先の振り分け。
// 2026-12-06 に editor.ts から分けた。局面は持たない（`getState` で読み、操作は `apply` へ渡す）。
import { PositionService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { EditState } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";

// 掴んでいるものの中身。**JS の変数に持つだけ**（dataTransfer は使わない。下記）。
type Drag =
  // 盤のマスから
  | { from: "cell"; rank: number; file: number }
  // 駒箱の見本から（在庫を見ずに置く）
  | { from: "stock"; piece: number; black: boolean }
  // 駒台から（その側が持っている駒）
  | { from: "hand"; piece: number; black: boolean };

export interface EditorDragOptions {
  // grid / cells は盤に重ねたグリッドとそのマス（`editorgrid.ts`）。
  grid: HTMLElement;
  cells: HTMLElement[];
  // missing は「足りない駒」の枠（ドラッグ元であり、先後を決めずに外す落とし先）。
  missing: HTMLElement;
  // missingChips はその中のチップの入れ物（掴んでいる印を付ける）。
  missingChips: HTMLElement;
  // handZones は駒台 2 つ（`dataset.black` で先後を見分ける）。
  handZones: HTMLElement[];
  // isEditable は局面を読み込んでいるか（editor.ts の `editable`）。
  isEditable(): boolean;
  // getState は今の EditState（editor.ts の `state`）。**写しを持たないこと。**
  getState(): EditState | null;
  // apply は操作を送って結果を描く（editor.ts の `apply`）。
  apply(op: () => Promise<EditState>): Promise<void>;
}

export interface EditorDragHandle {
  // isArmed は「足りない駒」のクリックで掴んでいるか。
  isArmed(): boolean;
  // setArmed は掴んでいるものを決める（null で離す）。
  setArmed(next: { piece: number; letter: string } | null): void;
  // paintArmed はチップの強調を付け直す（描き直しのたびに呼ぶ）。
  paintArmed(): void;
  // release は掴んでいるもの（掴んだままの駒・引きかけのドラッグ）を離す。
  release(): void;
}

export function mountEditorDrag(opts: EditorDragOptions): EditorDragHandle {
  const { grid, cells, missing, missingChips, handZones, isEditable, getState, apply } = opts;

  // ---- ドラッグ（**pointer events で自前に持つ**） -------------------------
  //
  // ⚠️ **HTML5 のネイティブ DnD（`draggable` + `dragstart`/`drop`）を使わないこと。**
  // 2026-08-08 と 2026-08-13 の「メイン画面が真っ黒になって触れなくなる」は、
  // **どちらもこの訂正タブでドラッグしている最中に始まっている**
  // （掴めない/ドロップできない → 禁止カーソル → そのまま黒くなる）。
  //
  // Windows の Chromium はネイティブ DnD を OLE の `DoDragDrop` で動かしており、
  // **ブラウザプロセスの UI スレッドでモーダルなループが回る**。そこが抜けられなく
  // なると、**同じ WebView2 環境にぶら下がっている 2 枚とも**巻き添えで固まる
  // （実際に main と frame の心拍が同じ秒に止まり、Go 側の `Eval`/`Focus` も
  // そのスレッドへ行くので以後ずっと失敗した）。**こちらから直せる場所が無い。**
  // 経緯は `_docs/cmd-windows.md` の「メイン画面が真っ黒になって触れなくなる」。
  //
  // pointer events は**レンダラの中で完結する**ので、そのループに入らない。
  // 引き換えに、掴んだ駒の追従描画と落とし先の判定は自前になる（下記）。
  //
  // ⚠️ **落とし先は `elementFromPoint` で引く。** ネイティブ DnD と違って
  // `dragover` が飛んでこないので、**ゴーストは必ず `pointer-events: none`**
  // にしておくこと（自分自身を掴んでしまい、どこにも落とせなくなる）。

  // 掴んだ駒の絵。透明なマスをそのまま掴むと何も見えないので、駒文字を描いた
  // 要素を作ってカーソルに追従させる。**位置は `left`/`top` に直接入れる。**
  let ghost: HTMLElement | null = null;
  const GHOST_GRAB = 20; // ゴーストの中で掴んでいる点（40px の中心）

  const makeGhost = (mark: string, black: boolean) => {
    const g = document.createElement("div");
    g.className = black ? "drag-ghost" : "drag-ghost is-white";
    g.textContent = mark;
    document.body.appendChild(g);
    ghost = g;
  };
  const dropGhost = () => {
    ghost?.remove();
    ghost = null;
  };
  const moveGhost = (x: number, y: number) => {
    if (ghost) {
      ghost.style.left = `${x - GHOST_GRAB}px`;
      ghost.style.top = `${y - GHOST_GRAB}px`;
    }
  };

  // 落とし先（盤のマス以外）。`makeDropZone` が積む。
  type Zone = { el: HTMLElement; handler: (data: Drag) => Promise<EditState> | null };
  const zones: Zone[] = [];

  // 掴んでいるもの。null なら掴んでいない。
  //
  // ⚠️ **`pointerId` を必ず見ること。** 途中で別のポインタ（2 本目の指・
  // ペンとマウス）が上がっても、掴んでいるものを取り違えないため。
  //
  // ⚠️ **`moved` が「ドラッグかクリックか」を分ける**（2026-08-18）。押した場所から
  // `DRAG_SLOP` 動くまではクリックのつもりとして扱う（＝掴んだまま連続で置く操作の
  // 入口）。**離した時点でしか決まらない**ので、ゴーストも `is-dragging` も
  // 動き始めてから出す（クリックのたびに駒の絵がちらつかないように）。
  let drag: {
    data: Drag;
    src: HTMLElement;
    pointerId: number;
    x0: number;
    y0: number;
    mark: string;
    black: boolean;
    moved: boolean;
  } | null = null;

  // クリックとドラッグを分ける距離。**手数で分けないこと** —— 押したまま
  // 数 px 揺れるのは普通なので、そこで拾うと連続配置が始められない。
  const DRAG_SLOP = 4;

  // ---- 掴んだまま連続で置く（2026-08-18）------------------------------------
  //
  // **「足りない駒」をクリックすると掴んだ状態になり、盤のマスを押すたびに置く。**
  // 歩が 5 枚足りないときにドラッグを 5 回やるのが一番だるかった。掴みっぱなしなら
  // **「掴みに戻る」手間が消える**（行き先は毎回違うマスなので、一括では置けない）。
  //
  // ⚠️ **ドラッグは今までどおり残すこと。** 1 枚だけ動かすならドラッグのほうが速い。
  // ⚠️ **掴んでいることが画面に出ていること**（チップの強調 + カーソルに付いてくる
  // 駒の絵）—— モードは見えていないと「なぜ駒が増えるのか」が分からなくなる。
  let armed: { piece: number; letter: string } | null = null;
  // 最後に見たポインタの位置（掴んだ瞬間にゴーストを出す場所）。
  let lastX = 0;
  let lastY = 0;

  const clearOver = () => {
    for (const c of cells) {
      c.classList.remove("is-over");
    }
    for (const z of zones) {
      z.el.classList.remove("is-over");
    }
  };

  // targetAt はその画面座標にある落とし先を返す。**盤のマスが優先。**
  function targetAt(x: number, y: number): { cell?: HTMLElement; zone?: Zone } {
    const el = document.elementFromPoint(x, y) as HTMLElement | null;
    if (!el) {
      return {};
    }
    const cell = el.closest<HTMLElement>(".edit-cell");
    if (cell) {
      return { cell };
    }
    for (const z of zones) {
      if (z.el.contains(el)) {
        return { zone: z };
      }
    }
    return {};
  }

  // beginDrag は掴む。**左ボタンだけ**（右クリックはマスを回す操作なので、
  // ここで拾うと `contextmenu` が来なくなる）。
  function beginDrag(e: PointerEvent, src: HTMLElement, data: Drag, mark: string, black: boolean) {
    if (!isEditable() || e.button !== 0 || drag) {
      return;
    }
    // 既定のテキスト選択・画像ドラッグを止める（**ネイティブ DnD の入口を塞ぐ**）。
    e.preventDefault();
    // ⚠️ **ここではまだ「掴んだ」ことにしない**（クリックかもしれない）。
    // ゴーストと `is-dragging` は `DRAG_SLOP` 動いてから出す。
    drag = {
      data, src, pointerId: e.pointerId,
      x0: e.clientX, y0: e.clientY, mark, black, moved: false,
    };
    // ⚠️ **捕まえておくこと。** 盤の外・ウィンドウの外まで引くのが普通の操作なので、
    // 取らないと途中で追従が切れる（**離した瞬間を取りこぼすと掴んだまま残る**）。
    try {
      src.setPointerCapture(e.pointerId);
    } catch {
      // 捕まえられなくても window で拾えるので続ける。
    }
  }

  // endDrag は掴んでいる状態を畳む。**落としたときも、やめたときも通る。**
  function endDrag() {
    drag?.src.classList.remove("is-dragging");
    const keepGhost = !!armed && !drag?.moved;
    drag = null;
    // ⚠️ **掴んだままのときはゴーストを消さないこと**（クリックのたびに
    // 駒の絵が消えて出ると、掴んでいるのかどうかが読めない）。
    if (!keepGhost) {
      dropGhost();
    }
    clearOver();
  }

  // setArmed は掴んでいるものを決める（null で離す）。
  //
  // ⚠️ **見た目もここで 1 か所にまとめる**（チップの強調とカーソルの駒の絵）。
  // 散らすと、離したのに絵だけ残るような食い違いが起きる。
  function setArmed(next: { piece: number; letter: string } | null) {
    armed = next;
    dropGhost();
    paintArmed();
    if (!armed) {
      clearOver();
    }
    if (armed) {
      // 掴んだ駒は**先手の駒として**置く（「足りない駒」からのドラッグと同じ規約）。
      makeGhost(armed.letter, true);
      moveGhost(lastX, lastY);
    }
  }

  // paintArmed はチップの強調を付け直す。
  // ⚠️ **描き直しのたびに呼ぶこと**（`renderMissing` がチップを作り直すので、
  // 呼ばないと掴んでいるのに強調だけ消える）。
  function paintArmed() {
    for (const chip of missingChips.querySelectorAll<HTMLElement>(".stock-chip")) {
      chip.classList.toggle("is-armed", !!armed && Number(chip.dataset.piece) === armed.piece);
    }
  }

  // toggleArmed は「足りない駒」のクリック。**同じ駒をもう一度押したら離す。**
  //
  // ⚠️ **残り枚数で掴めるかを決めないこと。** 足りている駒でも掴める
  // （そうしないと、余計な駒を外す前に正しい駒を置けずに詰む）。
  function toggleArmed(piece: number) {
    if (!isEditable()) {
      return;
    }
    if (armed?.piece === piece) {
      setArmed(null);
      return;
    }
    const s = getState()?.inventory?.find((x) => x.piece === piece);
    if (!s) {
      return;
    }
    setArmed({ piece, letter: s.letter });
  }

  // dropArmedAt は掴んでいるものを、その座標の落とし先へ置く。
  //
  // ⚠️ **落とし先はドラッグと同じ経路を通すこと**（`dropOnCell` / zone の handler）。
  // クリック用に別の分岐を書くと、ドラッグと結果が食い違う。
  function dropArmedAt(x: number, y: number) {
    if (!armed || !isEditable()) {
      return;
    }
    const data: Drag = { from: "stock", piece: armed.piece, black: true };
    const t = targetAt(x, y);
    if (t.cell) {
      dropOnCell(t.cell, data);
      return;
    }
    if (t.zone) {
      const p = t.zone.handler(data);
      if (p) {
        void apply(() => p);
        return;
      }
    }
    // 盤でも駒台でもないところを押した = 置くのをやめる（掴んだものを戻す）。
    setArmed(null);
  }

  // 捕まえた（`setPointerCapture`）あとも window までは上がってくるので、
  // 移動と離しは 1 か所で受ける。**掴む側の要素ごとに書かないこと。**
  window.addEventListener("pointermove", (e) => {
    // 掴んでいるものの絵はカーソルに付いてくる。**掴んでいない間も位置は覚える**
    // （チップを押した瞬間に、その場所へゴーストを出すため）。
    lastX = e.clientX;
    lastY = e.clientY;
    if (armed && !drag) {
      moveGhost(e.clientX, e.clientY);
      // 押したらどこへ入るかを光らせる（ドラッグ中と同じ見え方に揃える）。
      const t = targetAt(e.clientX, e.clientY);
      clearOver();
      (t.cell ?? t.zone?.el)?.classList.add("is-over");
      return;
    }
    if (!drag || e.pointerId !== drag.pointerId) {
      return;
    }
    if (!drag.moved) {
      if (Math.hypot(e.clientX - drag.x0, e.clientY - drag.y0) < DRAG_SLOP) {
        return; // まだクリックかもしれない
      }
      drag.moved = true;
      // ⚠️ **引き始めたら掴んでいたものは離す。** 2 つ同時に持っていることに
      // なると、落とした駒がどちらなのか分からなくなる。
      setArmed(null);
      drag.src.classList.add("is-dragging");
      makeGhost(drag.mark, drag.black);
    }
    moveGhost(e.clientX, e.clientY);
    const t = targetAt(e.clientX, e.clientY);
    clearOver();
    // ⚠️ **落とし先が無いときは「足りない駒」を光らせる。** 盤外へ捨てると
    // そこへ入る（`discard`）ので、**行き先が見えていないと消えたように見える**。
    (t.cell ?? t.zone?.el ?? (discardable(drag.data) ? missing : null))?.classList.add("is-over");
  });

  window.addEventListener("pointerup", (e) => {
    lastX = e.clientX;
    lastY = e.clientY;
    if (!drag || e.pointerId !== drag.pointerId) {
      // ⚠️ **左ボタンだけが「置く」**（2026-08-29）。**Windows では
      // `contextmenu` が pointerup の後に来る**ので、ボタンを見ないと
      // **右クリックで離す前にそこへ 1 枚置いてしまう**（離したのに駒が増える）。
      // ⚠️ **`beginDrag` の `e.button !== 0` と対にすること** —— あちらだけだと
      // 右ボタンの pointerup が `drag` の無い経路（＝ここ）へ落ちてくる。
      if (e.button !== 0) {
        return;
      }
      // 掴んだものを置く経路。**空マスを押したときはここに来る**
      // （空マスではドラッグが始まらないので `drag` が無い）。
      dropArmedAt(e.clientX, e.clientY);
      return;
    }
    const data = drag.data;
    const moved = drag.moved;
    // ⚠️ **先に畳んでから落とす。** 落とし先の判定に `elementFromPoint` を使うので、
    // ゴーストが残っていると自分を拾う。
    endDrag();
    if (!moved) {
      // ここまで来たら**クリック**。「足りない駒」なら掴む/離す、
      // それ以外なら（掴んでいれば）そこへ置く。
      if (data.from === "stock") {
        toggleArmed(data.piece);
      } else {
        dropArmedAt(e.clientX, e.clientY);
      }
      return;
    }
    const t = targetAt(e.clientX, e.clientY);
    if (t.cell) {
      dropOnCell(t.cell, data);
      return;
    }
    // ⚠️ **落とし先が無ければ「盤外に捨てる」**（2026-08-18）。以前は何も
    // 起きなかったので、駒を消すのに**「足りない駒」の枠までドラッグする**
    // 必要があった —— 消すのは訂正で一番よく使う操作（認識は余計な駒を作る）
    // なので、放り出す動作でできるほうが速い。**行き先は「足りない駒」と同じ**
    // （先後を決めずに外すだけ）なので、間違えても掴み直せば戻る。
    const p = t.zone ? t.zone.handler(data) : discard(data);
    if (p) {
      void apply(() => p);
    }
  });

  // 掴んだまま取り消せること。**盤外で離すのは「捨てる」**なので、
  // 取り消したいときは Esc（とポインタの中断）。同じ入口へ寄せてある。
  window.addEventListener("pointercancel", (e) => {
    if (drag && e.pointerId === drag.pointerId) {
      endDrag();
    }
  });
  window.addEventListener("keydown", (e) => {
    if (e.key !== "Escape") {
      return;
    }
    if (drag) {
      endDrag();
    }
    // 掴んだままの状態も Esc で離す（**やめる手段を 1 つに揃える**）。
    setArmed(null);
  });

  // 掴んだままの右クリックは**どこで押しても離す**（2026-08-29）。
  //
  // ⚠️ **盤の上だけにしないこと。** 離す手段を複数用意してあるのに、右クリック
  // だけは盤の中でしか効かず、「足りない駒」や駒台の上で押しても離れなかった
  // （掴んだ駒を置くのをやめたいのは、まさに駒箱の側を見ているとき）。
  //
  // 盤の上は `grid` 側が先に処理して `armed` を落とすので、ここへ来た時点では
  // もう掴んでいない（＝マスを回す操作と二重に走らない）。
  window.addEventListener("contextmenu", (e) => {
    if (!armed) {
      return;
    }
    e.preventDefault();
    setArmed(null);
  });

  // dropOnCell は盤のマスへ落としたときの振り分け。
  function dropOnCell(el: HTMLElement, data: Drag) {
    if (!isEditable()) {
      return;
    }
    const rank = Number(el.dataset.rank);
    const file = Number(el.dataset.file);
    if (data.from === "cell") {
      // 同じマスへ戻しただけなら何もしない（掴み直しの取り消し）。
      if (data.rank === rank && data.file === file) {
        return;
      }
      void apply(() => PositionService.Move(data.rank, data.file, rank, file));
    } else if (data.from === "hand") {
      // 駒台から打つ。**その側の駒台に無ければ Go 側で弾かれる。**
      void apply(() => PositionService.FromHand(rank, file, data.piece, data.black));
    } else {
      // 足りない駒からは常に不成で置く（成/不成はクリックで切り替える）。
      void apply(() => PositionService.Place(rank, file, data.piece, data.black, false));
    }
  }

  grid.addEventListener("pointerdown", (e) => {
    const el = (e.target as HTMLElement)?.closest<HTMLElement>(".edit-cell");
    if (!el || el.classList.contains("is-empty")) {
      return;
    }
    const mark = el.dataset.mark ?? "";
    beginDrag(
      e,
      el,
      { from: "cell", rank: Number(el.dataset.rank), file: Number(el.dataset.file) },
      mark,
      mark === mark.toUpperCase(),
    );
  });

  // 右クリックで 1 マスを回す（先手不成 → 先手成 → 後手不成 → 後手成 → …）。
  //
  // **先後と成/不成を左右のクリックに分けない。** マスに対してやりたいことは
  // この 4 通りしかないので、1 つの操作で回したほうが「どっちがどっちだったか」を
  // 覚えずに済む。認識は**駒の向きも "+" も外す**ので、どちらも同じ頻度で要る。
  grid.addEventListener("contextmenu", (e) => {
    // ⚠️ **掴んでいるあいだは「離す」だけ**（マスは回さない）。掴んだまま
    // 右クリックしたときにマスまで回ると、何が起きたのか読めない。
    if (armed) {
      e.preventDefault();
      setArmed(null);
      return;
    }
    const el = (e.target as HTMLElement)?.closest<HTMLElement>(".edit-cell");
    if (!isEditable() || !el || el.classList.contains("is-empty")) {
      return;
    }
    e.preventDefault();
    void apply(() =>
      PositionService.CycleCell(Number(el.dataset.rank), Number(el.dataset.file)),
    );
  });

  // 足りない駒。**先後未決の駒のドラッグ元**であり、
  // **盤から先後を決めずに外すドロップ先**でもある。
  missing.addEventListener("pointerdown", (e) => {
    const chip = (e.target as HTMLElement)?.closest<HTMLElement>(".stock-chip");
    if (!chip) {
      return;
    }
    // 持ち主が決まっていないので、置き先の駒台が先後を決める。
    // 盤に落とされたときは先手の駒として置く（右クリックで後手に直せる）。
    // ⚠️ **視点で既定を変えないこと**（表示だけの反転が局面の中身に効いてしまう）。
    beginDrag(e, chip, { from: "stock", piece: Number(chip.dataset.piece), black: true },
      chip.textContent ?? "", true);
  });

  // discard は「足りない駒」へ戻す操作。**枠に落としても、盤外へ放り出しても同じ。**
  //
  // ⚠️ **2 か所で別々に書かないこと** —— 枠と盤外で結果が違うと、消したつもりの
  // 駒がどこへ行ったのか分からなくなる。
  function discard(data: Drag) {
    // 盤から: 先後を決めずに外す。駒台から: 持ち主を未決に戻す。
    if (data.from === "cell") {
      return PositionService.Remove(data.rank, data.file);
    }
    if (data.from === "hand") {
      return setHandDelta(data.piece, data.black, -1);
    }
    return null;
  }

  // discardable は「盤外へ放ると変化があるか」。**足りない駒から掴んだものは
  // 既にそこに居る**ので、放っても何も起きない（光らせもしない）。
  function discardable(data: Drag) {
    return data.from !== "stock";
  }

  makeDropZone(missing, discard);

  // 駒台（先手・後手）。**外すのと先後を決めるのが 1 操作**になるドロップ先。
  for (const zone of handZones) {
    const black = zone.dataset.black === "true";

    zone.addEventListener("pointerdown", (e) => {
      const chip = (e.target as HTMLElement)?.closest<HTMLElement>(".stock-chip");
      if (!chip) {
        return;
      }
      beginDrag(e, chip, { from: "hand", piece: Number(chip.dataset.piece), black },
        chip.textContent ?? "", black);
    });

    makeDropZone(zone, (data) => {
      if (data.from === "cell") {
        return PositionService.ToHand(data.rank, data.file, black);
      }
      if (data.from === "hand") {
        // 反対側の駒台から。**同じ側なら何もしない。**
        if (data.black === black) {
          return null;
        }
        return moveBetweenHands(data.piece, data.black, black);
      }
      // 足りない駒から: この側の駒台に 1 枚足す（＝持ち主が決まる）。
      return setHandDelta(data.piece, black, +1);
    });
  }

  // makeDropZone は盤のマス以外の落とし先を登録する。
  // handler が null を返したら何もしない。
  //
  // ⚠️ **登録するだけ**（listener は付けない）。落とし先の判定は
  // `pointerup` の `targetAt` が 1 か所でやる —— ネイティブ DnD と違って
  // `dragover`/`drop` が飛んでこないので、**受け取る側では決められない**。
  function makeDropZone(el: HTMLElement, handler: (data: Drag) => Promise<EditState> | null) {
    zones.push({ el, handler });
  }

  // 駒台の枚数を 1 増減する。**枚数は状態から読み直す**（フロントで数えない）。
  function setHandDelta(piece: number, black: boolean, delta: number): Promise<EditState> | null {
    const s = getState()?.inventory?.find((x) => x.piece === piece);
    if (!s) {
      return null;
    }
    const now = black ? s.handBlack : s.handWhite;
    const next = now + delta;
    if (next < 0) {
      return null;
    }
    return PositionService.SetHand(piece, black, next);
  }

  // 片方の駒台からもう片方へ 1 枚移す。**先に減らしてから増やす**
  // （増やす側が「相手側に割り振り済み」で弾かれないように）。
  async function moveBetweenHands(piece: number, from: boolean, to: boolean): Promise<EditState> {
    const s = getState()?.inventory?.find((x) => x.piece === piece);
    const fromNow = s ? (from ? s.handBlack : s.handWhite) : 0;
    const toNow = s ? (to ? s.handBlack : s.handWhite) : 0;
    await PositionService.SetHand(piece, from, Math.max(fromNow - 1, 0));
    return PositionService.SetHand(piece, to, toNow + 1);
  }

  return {
    isArmed: () => !!armed,
    setArmed,
    paintArmed,
    release() {
      if (drag) {
        endDrag();
      }
      setArmed(null);
    },
  };
}
