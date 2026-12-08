// 自分の棋譜のカード（入力タブ。2026-12-08）。
//
// **新規対局と、自分で起こした検討で中継を追い始めたときに Go が立てるカード**（`KifuService.OwnCards`）。
// 中継のカード・貼り付けたカード（`fetchcards.ts`）と同じタイルと詳細のダイアログで描くが、
// **中身は棋譜の本文ではなく検討の控え**（制約は `_docs/app-shelf.md` の「自分の棋譜のカード」）。
//
// ⚠️ **カードの写しを持たない** —— 一覧は毎回 Go から取り直す（立てる・外すのは Go。新規対局・
// 中継を追い始めた・終局してから保存した）。持つのは押したあとの返事（notice / error）と、
// 通信中のカードの鍵だけ。
// ⚠️ **本文（KIF）を画面で作らない・持たない**（保存は Go が控えから作る）。
// ⚠️ **「棋譜に保存」は終局していなくても押せる**（保存し直しても棋譜タブは 1 件のまま）。
// **保存してもカードは残す**（続きを起こして保存し直すため。終局していれば Go が外す）。
import { Events } from "@wailsio/runtime";
import { KifuService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import { openPopup } from "./popup";
import type { GameSummary, KifuLoad, OwnCard } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";

// titleOf はカードの見出し（対局者は別の行に出すので、ここは何から始めた棋譜か）。
const titleOf = (c: OwnCard): string => {
  if (c.fromPosition) return "撮った局面から";
  return c.handicap ? `新規対局（${c.handicap}）` : "新規対局";
};

// movesText は棋譜の手数（根までの手数を足す。⚠️ **`moves` は根からの手数**）。
const movesText = (c: OwnCard): string => {
  const n = c.first + c.moves;
  return c.ended ? `${n}手（終局）` : `${n}手`;
};

// savedText は控えた時刻。⚠️ **今開いている検討は出さない**（Go は今の時刻を入れて返す）。
const savedText = (c: OwnCard): string => {
  if (c.current || !c.savedAt) return "";
  const d = new Date(c.savedAt * 1000);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleString("ja-JP", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" });
};

export interface OwnCardsHandle {
  // refresh は一覧を Go から取り直して描き直す（入力タブを開いたとき・押したあと）。
  refresh(): Promise<void>;
}

export function mountOwnCards(
  root: ParentNode,
  opts: {
    // onAnalyze は「解析する」で開けたとき（解析タブへ移って描くのは呼び出し側）。
    onAnalyze: (load: KifuLoad) => void;
    // confirmAnalyze は**根を入れ替える前に聞く**（中継を追っているなら止めてよいか。偽ならやめる）。
    // ⚠️ **今開いているカードでは聞かない**（入れ替えないので追従を壊さない）。
    confirmAnalyze: () => Promise<boolean>;
    // onSaved は棋譜タブに入れたとき（棋譜タブの一覧を取り直す）。
    onSaved: () => void;
    // setStatus は入力タブのカードの状態の行（`fetchcards.ts` の持ち物を借りる）。
    // **カードが消えたあとの返事**（終局してから保存した）だけをここへ出す。
    setStatus: (msg: string, kind?: "" | "error" | "warn") => void;
  },
): OwnCardsHandle {
  const host = root.querySelector<HTMLElement>("#own-cards")!;

  let cards: OwnCard[] = [];
  // notes は押したあとの返事（鍵ごと）。⚠️ **カードが消えたら一緒に捨てる**（`refresh`）。
  const notes = new Map<string, { notice: string; error: string }>();
  // busyKeys は今 Go に頼んでいるカード（1 枚ずつ塞ぐ）。
  const busyKeys = new Set<string>();

  const noteOf = (key: string) => notes.get(key) ?? { notice: "", error: "" };
  const setNote = (key: string, notice: string, error = "") => {
    notes.set(key, { notice, error });
    render();
  };

  // 取り直しの世代（遅れて返った古い答えで新しい一覧を上書きしない）。
  let gen = 0;
  const refresh = async () => {
    const mine = ++gen;
    let list: OwnCard[] | null;
    try {
      list = await KifuService.OwnCards();
    } catch (err) {
      // ⚠️ **赤字にしない** —— カードが出ないだけで何かを壊したわけではない。
      if (mine === gen) opts.setStatus(`自分の棋譜のカードを読めませんでした: ${String(err)}`, "warn");
      return;
    }
    if (mine !== gen) return;
    cards = list ?? [];
    const alive = new Set(cards.map((c) => c.key));
    for (const key of notes.keys()) {
      if (!alive.has(key)) notes.delete(key);
    }
    render();
  };

  const analyze = async (card: OwnCard) => {
    if (!card.current && !(await opts.confirmAnalyze())) return;
    busyKeys.add(card.key);
    render();
    try {
      const load = await KifuService.OpenOwn(card.key);
      // ⚠️ **詳細を閉じてから解析タブへ移る**（開いたままだと移った先のタブの上に残る）。
      closeDetail();
      opts.onAnalyze(load);
    } catch (err) {
      setNote(card.key, "", `解析タブで開けませんでした: ${String(err)}`);
    } finally {
      busyKeys.delete(card.key);
      await refresh();
    }
  };

  // save は棋譜タブへ入れる・入れ直す。**終局していれば Go がカードを外す**（返事は状態の行へ）。
  const save = async (card: OwnCard) => {
    busyKeys.add(card.key);
    render();
    let rec: GameSummary;
    try {
      rec = await KifuService.SaveOwn(card.key);
    } catch (err) {
      busyKeys.delete(card.key);
      setNote(card.key, "", `棋譜に保存できませんでした: ${String(err)}`);
      return;
    }
    busyKeys.delete(card.key);
    opts.onSaved();
    const again = card.gameId !== "";
    const msg = again
      ? `棋譜タブの棋譜を保存し直しました（${rec.moves}手）`
      : `棋譜タブに保存しました（${rec.moves}手）`;
    notes.set(card.key, { notice: msg, error: "" });
    await refresh();
    if (!cards.some((c) => c.key === card.key)) {
      opts.setStatus(`${msg}: ${titleOf(card)}`);
    }
  };

  // remove はカードを外す（**控えも棋譜タブの棋譜も消えない**）。
  const remove = async (card: OwnCard) => {
    busyKeys.add(card.key);
    render();
    try {
      await KifuService.CloseOwn(card.key);
    } catch (err) {
      setNote(card.key, "", `削除できませんでした: ${String(err)}`);
    } finally {
      busyKeys.delete(card.key);
      await refresh();
    }
  };

  // 削除の確認（`fetchcards.ts` と同じ。⚠️ **初期フォーカスは「やめる」**）。
  const askRemove = (e: MouseEvent, card: OwnCard) => {
    openPopup(e.clientX, e.clientY, {
      label: "このカードを削除",
      focus: 1,
      // ⚠️ **詳細のダイアログの中に出す**（body に置くとモーダルの下に隠れる）。
      container: detail,
      items: [
        { label: "削除する", kind: "danger", onPick: () => void remove(card) },
        { label: "やめる", onPick: () => {} },
      ],
    });
  };

  // ---- タイルと詳細のダイアログ（形は `fetchcards.ts` と同じ。クラスも共用）----

  // tagsOf はカードの札（自作・解析中・保存済み）。タイルと詳細で同じものを出す。
  const tagsOf = (card: OwnCard): HTMLElement[] => {
    const tag = (text: string, title = "") => {
      const s = document.createElement("span");
      s.className = "fetch-card-source";
      s.textContent = text;
      if (title) s.title = title;
      return s;
    };
    const out = [tag("自作")];
    if (card.current) out.push(tag("解析中", "解析タブで開いています"));
    if (card.gameId) out.push(tag("保存済み", "棋譜タブに入っています"));
    return out;
  };

  const sideLine = (mark: string, name: string): HTMLElement => {
    const p = document.createElement("span");
    p.className = "fetch-card-side";
    p.textContent = `${mark} ${name || "-"}`;
    return p;
  };

  const renderTile = (card: OwnCard): HTMLElement => {
    const busy = busyKeys.has(card.key);
    const { error } = noteOf(card.key);

    const tile = document.createElement("button");
    tile.type = "button";
    tile.className = "fetch-card";
    tile.classList.toggle("is-busy", busy);
    tile.classList.toggle("is-error", error !== "");

    const head = document.createElement("span");
    head.className = "fetch-card-head";
    head.append(...tagsOf(card));

    const title = document.createElement("span");
    title.className = "fetch-card-title";
    title.textContent = titleOf(card);
    title.title = title.textContent;

    const sides = document.createElement("span");
    sides.className = "fetch-card-sides";
    sides.append(sideLine("☗", card.black), sideLine("☖", card.white));

    const foot = document.createElement("span");
    foot.className = "fetch-card-foot";
    const moves = document.createElement("span");
    moves.textContent = movesText(card);
    foot.append(moves);
    if (busy) {
      const s = document.createElement("span");
      s.className = "fetch-card-state";
      s.textContent = "処理中…";
      foot.append(s);
    } else if (error) {
      const s = document.createElement("span");
      s.className = "fetch-card-state is-error";
      s.textContent = "失敗";
      s.title = error;
      foot.append(s);
    } else {
      const at = savedText(card);
      if (at) {
        const s = document.createElement("span");
        s.className = "fetch-card-state";
        s.textContent = at;
        s.title = "最後に控えた時刻";
        foot.append(s);
      }
    }

    tile.append(head, title, sides, foot);
    tile.addEventListener("click", () => openDetail(card.key));
    return tile;
  };

  // 詳細のダイアログ。**1 つだけ作って使い回す**（開いているカードの鍵だけを持ち、描くたびに引き直す）。
  const detail = document.createElement("dialog");
  detail.className = "library-modal fetch-card-detail";
  (host.parentElement ?? document.body).appendChild(detail);
  let detailKey: string | null = null;
  detail.addEventListener("close", () => {
    detailKey = null;
  });

  const openDetail = (key: string) => {
    detailKey = key;
    renderDetail();
    if (!detail.open) detail.showModal();
  };

  const closeDetail = () => {
    if (detail.open) detail.close();
    detailKey = null;
  };

  const addMeta = (dl: HTMLElement, label: string, value: string) => {
    const dt = document.createElement("dt");
    dt.textContent = label;
    const dd = document.createElement("dd");
    dd.textContent = value || "-";
    dl.append(dt, dd);
  };

  // renderDetail は開いているカードの詳細を描き直す（⚠️ **カードが消えていたら閉じる**）。
  const renderDetail = () => {
    if (detailKey === null) return;
    const card = cards.find((c) => c.key === detailKey);
    if (!card) {
      closeDetail();
      return;
    }
    const busy = busyKeys.has(card.key);
    const { notice, error } = noteOf(card.key);

    const head = document.createElement("div");
    head.className = "library-head fetch-card-detail-head";
    const title = document.createElement("span");
    title.className = "field-label library-modal-title";
    title.textContent = titleOf(card);
    head.append(title, ...tagsOf(card));

    const meta = document.createElement("dl");
    meta.className = "library-meta";
    addMeta(meta, "先手", card.black);
    addMeta(meta, "後手", card.white);
    addMeta(meta, "手合割", card.fromPosition ? "" : card.handicap || "平手");
    addMeta(meta, "手数", movesText(card));
    addMeta(meta, "棋譜タブ", card.gameId ? "保存済み" : "未保存");
    addMeta(meta, "控えた時刻", card.current ? "解析中" : savedText(card));

    const lines: HTMLElement[] = [];
    if (error) {
      const p = document.createElement("p");
      p.className = "status is-error";
      p.textContent = error;
      lines.push(p);
    } else if (notice) {
      const p = document.createElement("p");
      p.className = "status";
      p.textContent = notice;
      lines.push(p);
    }

    const actions = document.createElement("div");
    actions.className = "fetch-card-actions";

    const analyzeBtn = document.createElement("button");
    analyzeBtn.type = "button";
    analyzeBtn.className = "ghost-btn is-primary";
    analyzeBtn.textContent = "解析する";
    analyzeBtn.title = card.current ? "解析タブへ移ります" : "前の続きを解析タブで開きます";
    analyzeBtn.disabled = busy;
    analyzeBtn.addEventListener("click", () => void analyze(card));

    const saveBtn = document.createElement("button");
    saveBtn.type = "button";
    saveBtn.className = "ghost-btn";
    saveBtn.textContent = "棋譜に保存";
    saveBtn.title = card.gameId
      ? "棋譜タブの同じ棋譜を今の手順で保存し直します（増えません）"
      : "今の手順を棋譜タブに保存します（終局していなくても保存でき、あとで保存し直せます）";
    saveBtn.disabled = busy;
    saveBtn.addEventListener("click", () => void save(card));
    actions.append(analyzeBtn, saveBtn);

    // 足。⚠️ **「削除」は左端に離して置く**（`fetchcards.ts` と同じ）。
    const foot = document.createElement("div");
    foot.className = "library-modal-foot fetch-card-detail-foot";
    const deleteBtn = document.createElement("button");
    deleteBtn.type = "button";
    deleteBtn.className = "danger-btn";
    deleteBtn.textContent = "削除";
    deleteBtn.title = "カードだけを外します（控えと棋譜タブの棋譜は残ります）";
    deleteBtn.disabled = busy;
    deleteBtn.addEventListener("click", (e) => askRemove(e, card));
    const closeBtn = document.createElement("button");
    closeBtn.type = "button";
    closeBtn.className = "ghost-btn";
    closeBtn.textContent = "閉じる";
    closeBtn.addEventListener("click", closeDetail);
    foot.append(deleteBtn, closeBtn);

    // ⚠️ **フォーカスを保つ**（描き直すと押したボタンが入れ替わる。`fetchcards.ts` と同じ）。
    const focused = detail.contains(document.activeElement)
      ? Array.from(detail.querySelectorAll("button")).indexOf(document.activeElement as HTMLButtonElement)
      : -1;
    detail.replaceChildren(head, meta, ...lines, actions, foot);
    if (focused >= 0) {
      (detail.querySelectorAll<HTMLElement>("button")[focused] ?? closeBtn).focus();
    }
  };

  const render = () => {
    host.replaceChildren(...cards.map(renderTile));
    renderDetail();
  };

  // 入力タブが見えているあいだに検討が変わったら取り直す（枠のボタンで中継を追い始めた、など）。
  // ⚠️ **見えていないときは取り直さない**（開いたときに `refresh` する。`inputtab.ts` の `shown`）。
  // ⚠️ **間引く** —— `study:changed` は手を辿るたびに来る。
  let pending = 0;
  Events.On("study:changed", () => {
    if (host.closest<HTMLElement>("[hidden]")) return;
    window.clearTimeout(pending);
    pending = window.setTimeout(() => void refresh(), 300);
  });

  void refresh();
  return { refresh };
}
