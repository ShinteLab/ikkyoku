// 訂正タブの盤の左に出す「撮った画像」（`#capture-ref`）と、認識の重ね表示を SVG へ描く `paintRecognition`。
// 2026-12-06 に edittab.ts から分けた（`paintRecognition` は「認識詳細情報」の `edittabdetails.ts` も使う）。
import type { Debug } from "../bindings/github.com/ShinteLab/suteme";

// マスの確信度がこれを下回ったら重ね表示で目立たせる。
//
// **盤面検出の信頼度(LOW_CONFIDENCE)とは別物。** k-NN の確信度は「上位k件の投票で
// 勝ったクラスの重み比率」なので、迷いが無ければ 1.0 に張り付く。下がっているマスは
// 「似た候補が競っている」＝訂正の候補、という読み方になる。
const LOW_CELL_CONFIDENCE = 0.8;

const SVG_NS = "http://www.w3.org/2000/svg";

// 段(row)・筋(col)から人が読めるマス名を作る。row 0 = 一段、col 0 = 9筋。
const RANK_KANJI = ["一", "二", "三", "四", "五", "六", "七", "八", "九"];
const cellName = (row: number, col: number) => `${9 - col}${RANK_KANJI[row] ?? "?"}`;

// 認識の重ね表示（盤だと判定した矩形とマス割り）を SVG へ描く。
//
// **描き先は 2 つある** ——「認識詳細情報」の記録（`#overlay`）と、訂正中に盤の左へ
// 出す参照画像（`#capture-ref`）。⚠️ **2 つに分けて書かないこと。** 同じ debug から
// 違う絵が出ると、どちらが本当なのか分からなくなる。見た目の違いは CSS 側
// （`.overlay` / `.capture-ref-marks`）が持つ。
//
// ⚠️ **viewBox は呼び出し側が決める。** ここは画像の座標系にそのまま置くだけで、
// 全体を出すのか矩形を拡大するのかを知らない（知ると 2 か所で同じ判断をすることになる）。
export const paintRecognition = (target: SVGElement, debug: Debug) => {
  const rect = (
    r: { Min: { X: number; Y: number }; Max: { X: number; Y: number } },
    cls: string,
    tip?: string,
  ) => {
    const el = document.createElementNS(SVG_NS, "rect");
    el.setAttribute("x", String(r.Min.X));
    el.setAttribute("y", String(r.Min.Y));
    el.setAttribute("width", String(r.Max.X - r.Min.X));
    el.setAttribute("height", String(r.Max.Y - r.Min.Y));
    el.setAttribute("class", cls);
    // 線の太さは画像の拡縮に引きずられると見えなくなるので、画面上の px で固定する。
    el.setAttribute("vector-effect", "non-scaling-stroke");
    if (tip) {
      const title = document.createElementNS(SVG_NS, "title");
      title.textContent = tip;
      el.appendChild(title);
    }
    target.appendChild(el);
  };

  for (const c of debug.cells ?? []) {
    // category 0 = 空。空マスは枠だけにして、駒のあるマスの確信度を目立たせる。
    const empty = c.piece === "";
    const cls =
      empty ? "cell is-empty"
      : c.confidence < LOW_CELL_CONFIDENCE ? "cell is-low"
      : "cell";
    rect(
      c.rect,
      cls,
      `${cellName(c.row, c.col)} ${c.piece || "空"} ${Math.round(c.confidence * 100)}%`,
    );
  }
  // 外枠は最後に描いて、マスの線の上に来るようにする。
  rect(debug.region, "region");
};

export type RefShot = {
  thumbnail: string;
  path: string;
  width: number;
  height: number;
  debug?: Debug | null;
};

export interface CaptureRefOptions {
  // root は訂正タブ（`writeEditTabMarkup` で中身を入れたもの）。
  root: HTMLElement;
}

export interface CaptureRefHandle {
  // setCaptureRef は参照画像を入れ替える唯一の口（null で畳む）。
  setCaptureRef(next: RefShot | null): void;
  // refShot は今出している 1 枚（無ければ null）。
  refShot(): RefShot | null;
}

export function mountCaptureRef(opts: CaptureRefOptions): CaptureRefHandle {
  const { root } = opts;
  // 訂正中に盤の左へ出す「撮った画像」。**「認識詳細情報」のサムネイルと同じ値**を描くだけで、
  // 別の経路で取り直さない(片方だけ更新されると、どちらが今の 1 枚か分からなくなる)。
  //
  // 出す条件は「画像がある」だけ(訂正タブそのものが訂正モードなので、以前あった
  // 「訂正中かどうか」の条件は消えた)。入れ替えは setCaptureRef のみ。
  const captureRef = root.querySelector<HTMLDivElement>("#capture-ref")!;
  const captureRefSvg = root.querySelector<SVGSVGElement>("#capture-ref-svg")!;
  const captureRefImage = root.querySelector<SVGImageElement>("#capture-ref-image")!;
  const captureRefMarks = root.querySelector<SVGGElement>("#capture-ref-marks")!;
  const captureRefScope = root.querySelector<HTMLButtonElement>("#capture-ref-scope")!;

  // 参照画像は **SVG 1 枚**に「撮った画像・盤だと判定した矩形・マス割り」をまとめて描く
  // （2026-09-13 に `<img>` + canvas の切り取りから作り直した）。
  //
  // ⚠️ **画像と格子を別々に更新しないこと。** 描く材料は `refShot` ただ 1 つで、
  // `renderCaptureRef` がそこから**画像も矩形もマス割りも一度に**描き直す。
  // **「新しい画像に前の認識の格子が乗る」という状態が作れない**のがこの形の要点。
  // 以前は canvas で切り取っており `img.onload` を挟む非同期だったため、
  // 撮り直しの前後で一瞬ぶれる余地があった（**実際に「前の格子が出ている」と
  // 疑う元になった**。2026-09-12 に撮った 1 枚）。
  //
  // ⚠️ **切り取りは viewBox でやる（画素を作り直さない）。** `<image>` は常に
  // 撮った画像の座標系そのままに置き、viewBox だけを狭める。だから**矩形も
  // マス割りも画像と同じ座標系**にあり、拡大・縮小でずれようがない。
  // 学習へ送る矩形（`lastRegion`）と同じ値をそのまま描いている。
  //
  // ⚠️ **認識できていないときは全体に倒す**（設計原則3）。矩形が無いだけで、
  // 撮った 1 枚は必ず見える。
  const REF_MARGIN_CELLS = 0.6; // 切り取るときに矩形の外へ残す余白（1 マスの何倍か）
  let refShot: RefShot | null = null;
  // 画像の全体を出すか。**押されたら覚える**（撮り直しても保つ。矩形を疑って
  // 全体にした人は、次の 1 枚も全体で見たいはず）。
  let refWhole = false;

  const renderCaptureRef = () => {
    captureRefMarks.replaceChildren();
    const cur = refShot;
    if (!cur || !cur.thumbnail) {
      captureRefImage.removeAttribute("href");
      captureRefSvg.removeAttribute("viewBox");
      captureRefScope.hidden = true;
      return;
    }
    const dbg = cur.debug;
    // 撮った画像の座標系。**debug があればそちらが正**（原点が 0,0 とは限らない）。
    const b = dbg?.image_bounds;
    const ix = b ? b.Min.X : 0;
    const iy = b ? b.Min.Y : 0;
    const iw = b ? b.Max.X - b.Min.X : cur.width;
    const ih = b ? b.Max.Y - b.Min.Y : cur.height;

    captureRefImage.setAttribute("href", cur.thumbnail);
    captureRefImage.setAttribute("x", String(ix));
    captureRefImage.setAttribute("y", String(iy));
    captureRefImage.setAttribute("width", String(iw));
    captureRefImage.setAttribute("height", String(ih));
    captureRefSvg.setAttribute("aria-label", `訂正のもとになった画像: ${cur.path}`);

    // 矩形が無ければ切り取れない。**ボタンごと畳む**（押しても何も変わらない
    // ボタンを出さない）。
    const region = dbg?.region;
    captureRefScope.hidden = !region;
    const whole = refWhole || !region;
    captureRefScope.textContent = whole ? "盤だけ" : "画像全体";
    captureRefScope.title = whole
      ? "盤だと判定した範囲だけを拡大します"
      : "撮った画像の全体を出します（判定した範囲がどこかを確かめられます）";

    if (whole || !region) {
      captureRefSvg.setAttribute("viewBox", `${ix} ${iy} ${iw} ${ih}`);
    } else {
      // 余白は 1 マスぶんから決める。矩形の線が画像の縁と重なると見えないため。
      const cell = Math.min(
        (region.Max.X - region.Min.X) / 9,
        (region.Max.Y - region.Min.Y) / 9,
      );
      const m = Math.max(1, cell * REF_MARGIN_CELLS);
      const x = Math.max(ix, region.Min.X - m);
      const y = Math.max(iy, region.Min.Y - m);
      const w = Math.min(ix + iw, region.Max.X + m) - x;
      const h = Math.min(iy + ih, region.Max.Y + m) - y;
      captureRefSvg.setAttribute("viewBox", `${x} ${y} ${w} ${h}`);
    }
    if (dbg) {
      paintRecognition(captureRefMarks, dbg);
    }
  };

  captureRefScope.addEventListener("click", () => {
    refWhole = !refWhole;
    renderCaptureRef();
  });

  // showShot / showResult / clearShotContext から呼ぶ**唯一の口**。
  //
  // ⚠️ **`refShot` を直に書き換えないこと。** 描き直しを忘れると画像だけ入れ替わり、
  // **格子が前の 1 枚のまま残る** —— この形にしたのはまさにそれを起こせなくするため。
  //
  // **訂正タブに居るあいだは画像があれば常に出す**（タブそのものが訂正モードなので、
  // 以前の「訂正中だけ」という条件は画像の有無だけになった）。
  const setCaptureRef = (next: RefShot | null) => {
    refShot = next && next.thumbnail ? next : null;
    captureRef.hidden = !refShot;
    renderCaptureRef();
  };

  return { setCaptureRef, refShot: () => refShot };
}
