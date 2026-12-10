// 棋譜タブ（棚）。**保存済みの棋譜を探して解析へ送る面。**
//
// 実装は `kicho`（棋譜データベース）にあり、ここが呼ぶのは Go 側の
// `KifuService` だけ。**検索の条件も手数の数え方もここには書かない。**
//
// ⚠️ **入力タブの「棋譜を読み込む」（カード）とは系統が違う。** あちらは
// 「保存せず解析する」で、こちらは「棚に溜めたものから選ぶ」。
// **二系統を残してある** —— 棚は解析の前提条件ではない（設計原則3）。
//
// ⚠️ **「棋譜 URL をコピー」は置かない**（kicho の UI にはある）。あれは
// ShogiHome 等の外部ツールへ渡すためのもので、ikkyoku では渡す先が自分自身。
// **代わりに置くのが「解析」で、その口は棋戦名のリンク**（2026-09-14）。
import { Clipboard, Events } from "@wailsio/runtime";
import { FiEdit2 } from "react-icons/fi";
import { KifuService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import { askText } from "./asktext";
import { iconMarkup } from "./icon";
import { fixedMark, flagByLabel, shelfMarks } from "./kifumarks";
import { openPopup } from "./popup";
import type {
  FlagEntry,
  GameAnnotation,
  GameDetail,
  GameSummary,
  KifuLoad,
  SearchResult,
} from "../bindings/github.com/ShinteLab/ikkyoku/app/models";

export type LibraryHandle = {
  // reveal はタブを開いたときに呼ぶ（棚を読み直す）。
  //
  // ⚠️ **開くたびに読み直すこと。** 同じ DB を kicho アプリからも触れるので、
  // 初回だけ読む作りにすると**向こうで足した棋譜が見えない**（共用にした意味が消える）。
  reveal: () => void;
  // refresh は棚そのものが入れ替わったときに呼ぶ（設定で DB を開き直したとき）。
  refresh: () => void;
};

// MIN_SEARCH_LENGTH は索引（FTS5 trigram）が効く最小文字数。
//
// ⚠️ **Go 側の `MinSearchLength`（= `store.MinTrigramLen`）と同じ値。**
// 案内を出すためだけに持っており、**判定そのものは Go 側**（3 文字未満は
// LIKE へ落ちる）。**ここを検索の条件に使わないこと。**
const MIN_SEARCH_LENGTH = 3;

// SOURCE_LABELS は取得元の表示名。
const SOURCE_LABELS: Record<string, string> = {
  yomiuri: "読売（竜王戦）",
  shogilive: "将棋連盟 中継",
  shogidb2: "将棋DB2",
  fuwalete: "ふわりと将棋",
  asahi: "朝日新聞 中継",
  url: "URL から取り込み",
  paste: "貼り付け",
  own: "自作",
};

const formatDate = (rfc3339: string): string => {
  if (!rfc3339) return "-";
  const d = new Date(rfc3339);
  if (Number.isNaN(d.getTime())) return "-";
  return d.toLocaleDateString("ja-JP");
};

// movesText は手数の表示。
//
// **0 手かつ未終局は「（対局前）」。** 中継は対局開始前から棋譜を置いており、
// ヘッダだけで指し手がまだ 1 手も無い .kif が返る。**取得の失敗ではない。**
const movesText = (g: GameSummary): string => {
  if (g.finished) return `${g.moves}手（終局）`;
  if (g.moves === 0) return "（対局前）";
  return `${g.moves}手`;
};

// 人が直した棋戦名（2026-10-02。`KifuService.Annotate`）。
//
// **表示に使うのは「直した名前 → 取得した名前」の順**（kicho の
// `Record.DisplayEvent` と同じ規則）。⚠️ **Go 側は `event` を取得した値のまま
// 返す**ので、ここで 2 つを見て選ぶ —— 1 つにまとめて受け取ると
// 「直してあるか」も「取得元では何だったか」も画面から分からなくなる。
const isEdited = (g: GameSummary): boolean => g.eventEdited !== "";
const displayEvent = (g: GameSummary): string => g.eventEdited || g.event;
const NO_EVENT = "(棋戦名なし)";
// 取得元の棋戦名。**空も「空だった」と分かるように出す**（中継で欠けていたのを
// 埋めた、が一番ありうる使い方なので、空を省くと何を直したのかが読めない）。
const sourceEvent = (g: GameSummary): string => g.event || "（空）";

// 先手・後手・日付・場所も同じ規則（2026-12-08）。**表示は「直した値 → 取得した値」**で、
// ⚠️ **選ぶのはここ**（Go 側は `black` などを取得した値のまま返す。棋戦名と同じ理由）。
const displayBlack = (g: GameSummary): string => g.blackEdited || g.black;
const displayWhite = (g: GameSummary): string => g.whiteEdited || g.white;
const displayPlace = (g: GameSummary): string => g.placeEdited || g.place;
const displayStartedAt = (g: GameSummary): string => g.startedAtEdited || g.startedAt;

// headerEdits は直してある項目（棋戦名を含む 5 つ）と、取得元の値（空は「（空）」）。
// 一覧の印・詳細の「取得元」・「元に戻す」が同じものを見るように 1 か所にしてある。
const headerEdits = (g: GameSummary): { label: string; source: string }[] => {
  const out: { label: string; source: string }[] = [];
  if (g.eventEdited) out.push({ label: "棋戦名", source: sourceEvent(g) });
  if (g.blackEdited) out.push({ label: "先手", source: g.black || "（空）" });
  if (g.whiteEdited) out.push({ label: "後手", source: g.white || "（空）" });
  if (g.startedAtEdited) out.push({ label: "日付", source: g.startedAt ? formatDateTime(g.startedAt) : "（空）" });
  if (g.placeEdited) out.push({ label: "場所", source: g.place || "（空）" });
  return out;
};
const anyEdited = (g: GameSummary): boolean => headerEdits(g).length > 0;
const editsTitle = (g: GameSummary): string =>
  headerEdits(g)
    .map((e) => `${e.label}（取得元: ${e.source}）`)
    .join(" ／ ");

// formatDateTime は詳細に出す日時（時刻が 0:00 なら日付だけ。日付だけで直したものがそう見えるように）。
function formatDateTime(rfc3339: string): string {
  const [date, time] = jstParts(rfc3339);
  if (!date) return "-";
  const day = date.replace(/-/g, "/");
  return time ? `${day} ${time}` : day;
}

// jstParts は RFC3339 を日本時間の日付（YYYY-MM-DD）と時刻（HH:MM。0:00 なら空）に分ける。
// 詳細の日付・時刻の欄に入れる形で、⚠️ **送るときもこの形**（Go が日本時間として読む）。
function jstParts(rfc3339: string): [string, string] {
  if (!rfc3339) return ["", ""];
  const d = new Date(rfc3339);
  if (Number.isNaN(d.getTime())) return ["", ""];
  const iso = new Date(d.getTime() + 9 * 60 * 60 * 1000).toISOString();
  const time = iso.slice(11, 16);
  return [iso.slice(0, 10), time === "00:00" ? "" : time];
}

// 直した印。⚠️ **行ごとに `iconMarkup` を回さない**（一覧は数百行になる）。
const EDITED_MARK = iconMarkup(FiEdit2);

export function mountLibrary(
  root: ParentNode,
  opts: {
    // onAnalyze は「解析」を押したとき（解析タブへ移って描くのは呼び出し側）。
    onAnalyze: (load: KifuLoad) => void;
    // confirmAnalyze は**送る前に聞く**（中継を追っているなら止めてよいか。偽ならやめる）。
    confirmAnalyze?: () => Promise<boolean>;
  },
): LibraryHandle {
  const count = root.querySelector<HTMLElement>("#library-count")!;
  const reload = root.querySelector<HTMLButtonElement>("#library-reload")!;
  const text = root.querySelector<HTMLInputElement>("#library-text")!;
  const from = root.querySelector<HTMLInputElement>("#library-from")!;
  const to = root.querySelector<HTMLInputElement>("#library-to")!;
  const finishedOnly = root.querySelector<HTMLInputElement>("#library-finished")!;
  const attention = root.querySelector<HTMLInputElement>("#library-attention")!;
  const search = root.querySelector<HTMLButtonElement>("#library-search")!;
  const clear = root.querySelector<HTMLButtonElement>("#library-clear")!;
  const hint = root.querySelector<HTMLElement>("#library-hint")!;
  const status = root.querySelector<HTMLParagraphElement>("#library-status")!;
  const rows = root.querySelector<HTMLTableSectionElement>("#library-rows")!;
  // 詳細はモーダル（2026-09-12）。**開く口は「表示」ボタンだけ**（棋戦名のリンクは解析の口）。
  const modal = root.querySelector<HTMLDialogElement>("#library-modal")!;
  const modalTitle = root.querySelector<HTMLElement>("#library-modal-title")!;
  const modalClose = root.querySelector<HTMLButtonElement>("#library-modal-close")!;
  const modalMeta = root.querySelector<HTMLElement>("#library-modal-meta")!;
  const modalCopy = root.querySelector<HTMLButtonElement>("#library-modal-copy")!;
  // 人が書く欄（2026-10-02）。
  const modalEvent = root.querySelector<HTMLInputElement>("#library-modal-event")!;
  // 先手・後手・日付（日付と時刻の 2 つ）・場所（2026-12-08）。
  const modalBlack = root.querySelector<HTMLInputElement>("#library-modal-black")!;
  const modalWhite = root.querySelector<HTMLInputElement>("#library-modal-white")!;
  const modalDate = root.querySelector<HTMLInputElement>("#library-modal-date")!;
  const modalTime = root.querySelector<HTMLInputElement>("#library-modal-time")!;
  const modalPlace = root.querySelector<HTMLInputElement>("#library-modal-place")!;
  const modalNote = root.querySelector<HTMLTextAreaElement>("#library-modal-note")!;
  const modalStatus = root.querySelector<HTMLParagraphElement>("#library-modal-status")!;
  const modalSave = root.querySelector<HTMLButtonElement>("#library-modal-save")!;
  const modalRevert = root.querySelector<HTMLButtonElement>("#library-modal-revert")!;
  // 棋譜の印・指摘・訂正版（2026-11-19）。
  const modalMarks = root.querySelector<HTMLElement>("#library-modal-marks")!;
  const modalFlag = root.querySelector<HTMLButtonElement>("#library-modal-flag")!;
  const modalFlags = root.querySelector<HTMLUListElement>("#library-modal-flags")!;
  const modalChildrenBox = root.querySelector<HTMLElement>("#library-modal-children-box")!;
  const modalChildren = root.querySelector<HTMLUListElement>("#library-modal-children")!;

  // 今開いている詳細の KIF（原本）。**「KIF をコピー」が渡すのはこれ。**
  // ⚠️ **画面には出さない**（本文を出すのをやめたのが 2026-09-12 の変更）。
  let openKif = "";
  // 今開いている詳細（人が書く欄の「変えたか」と、書いた先の id を見るため）。
  // ⚠️ **閉じたら null に戻すこと** —— 保存の返事が閉じたあとに届いたとき、
  // これで見分けてモーダルを開き直さない。
  let openDetail: GameDetail | null = null;
  // 保存しているあいだは押せなくする（続けて押すと同じ書き込みが 2 回走る）。
  let saving = false;
  // 読み込み中は多重に走らせない（検索ボタン連打・タブの出入り）。
  let busy = false;

  const setStatus = (msg: string, kind: "" | "error" | "warn" = "") => {
    status.textContent = msg;
    status.hidden = msg === "";
    status.classList.toggle("is-error", kind === "error");
    status.classList.toggle("is-warn", kind === "warn");
  };

  const hasConditions = (): boolean =>
    text.value !== "" || from.value !== "" || to.value !== "" || finishedOnly.checked ||
    attention.checked;

  // 3 文字未満の案内。**索引が効かないので全件走査になる**ことを知らせる
  // （件数が増えたときに「急に遅くなった」と見えないように）。
  //
  // ⚠️ **打っている途中には出さない**（2026-09-12）。1 文字ごとに出入りすると
  // **案内そのものがちらつく**うえ、以前は検索欄の下に置いていたので
  // **下の表まで動いていた。** 出すのは**検索を走らせたとき**だけで、
  // 場所は**見出しの行**（高さが再読み込みボタンで決まっているのでずれない）。
  const showHint = () => {
    const n = [...text.value].length;
    const short = n > 0 && n < MIN_SEARCH_LENGTH;
    hint.hidden = !short;
    if (short) {
      hint.textContent = `${MIN_SEARCH_LENGTH} 文字未満のため索引を使わず全件を走査しました（件数が増えると遅くなります）`;
    }
  };

  // モーダルの中の状態行。**一覧の `setStatus` と同じ作法**で、出す場所だけが違う
  // （モーダルを開いているあいだ、一覧の状態行は幕の向こうで読めない）。
  const setModalStatus = (msg: string, kind: "" | "error" = "") => {
    modalStatus.textContent = msg;
    modalStatus.hidden = msg === "";
    modalStatus.classList.toggle("is-error", kind === "error");
  };

  const closePreview = () => {
    openKif = "";
    openDetail = null;
    modalCopy.classList.remove("is-copied");
    if (modal.open) modal.close();
  };

  const addMeta = (label: string, value: string) => {
    if (!value) return;
    const dt = document.createElement("dt");
    dt.textContent = label;
    const dd = document.createElement("dd");
    dd.textContent = value;
    modalMeta.append(dt, dd);
  };

  // 人が書く欄を変えたか。**変えていなければ「保存」は押せない**
  // （押しても何も起きない口を光らせておかない）。
  // 比べるのは前後の空白を落とした値 —— 落とすのは kicho（`Library.Annotate`）で、
  // 空白だけ足したのを「変えた」と見ると、押しても同じものが返ってくる。
  // 日付の欄の値（送る形。"YYYY-MM-DD" か "YYYY-MM-DDTHH:MM"。日付が空なら時刻があっても空）。
  const dateValue = (): string => {
    if (!modalDate.value) return "";
    return modalTime.value ? `${modalDate.value}T${modalTime.value}` : modalDate.value;
  };
  // 直してある日付を同じ形にしたもの（変えたかを比べるため）。
  const editedDateValue = (d: GameSummary): string => {
    const [date, time] = jstParts(d.startedAtEdited);
    if (!date) return "";
    return time ? `${date}T${time}` : date;
  };

  // annotationOf は今の欄の値（**5 項目と備考を全部**。`Annotate` は全部の欄をまとめて書く口）。
  const annotationOf = (): GameAnnotation => ({
    eventEdited: modalEvent.value,
    blackEdited: modalBlack.value,
    whiteEdited: modalWhite.value,
    placeEdited: modalPlace.value,
    startedAtEdited: dateValue(),
    note: modalNote.value,
  });

  const annotationDirty = (): boolean =>
    openDetail !== null &&
    (modalEvent.value.trim() !== openDetail.eventEdited ||
      modalBlack.value.trim() !== openDetail.blackEdited ||
      modalWhite.value.trim() !== openDetail.whiteEdited ||
      modalPlace.value.trim() !== openDetail.placeEdited ||
      dateValue() !== editedDateValue(openDetail) ||
      modalNote.value.trim() !== openDetail.note);

  const syncAnnotateButtons = () => {
    modalSave.disabled = saving || !annotationDirty();
    modalRevert.disabled = saving;
  };

  // annotate は人が書く欄を棚へ書き、返ってきた詳細でモーダルを描き直す。
  //
  // ⚠️ **一覧も読み直すこと**（`load()`）—— 一覧の棋戦名・印・備考は
  // 書いたものから出ているので、読み直さないと**直したのに一覧が古いまま**になる。
  // ⚠️ **整える（空白を落とす・取得した値と同じ名前を「直していない」にする）のは
  // Go 側**。ここで同じ規則を書かないこと（2 か所にすると割れる）。
  // ⚠️ **全部の欄をまとめて書く口**（2026-12-08。空の欄は「直していない」に戻る）なので、
  // 必ず 5 項目と備考を全部渡す（落とすと対局者や日付の直しが消える）。
  const annotate = async (a: GameAnnotation, keepNoteDraft: boolean) => {
    const cur = openDetail;
    if (!cur || saving) return;
    saving = true;
    syncAnnotateButtons();
    setModalStatus("");
    // 「元に戻す」は直した項目だけを戻す操作なので、**書きかけの備考は消さない**
    // （描き直すと欄が保存済みの値に戻るので、控えてから書き戻す）。
    const draft = modalNote.value;
    try {
      const d = await KifuService.Annotate(cur.id, a);
      // 閉じたあと・別の棋譜を開いたあとに返事が届いたら、モーダルは触らない。
      if (openDetail?.id === cur.id) {
        showPreview(d);
        if (keepNoteDraft) modalNote.value = draft;
        modalSave.classList.add("is-saved");
        window.setTimeout(() => modalSave.classList.remove("is-saved"), 900);
      }
      void load();
    } catch (err) {
      setModalStatus(`保存できませんでした: ${String(err)}`, "error");
    } finally {
      saving = false;
      syncAnnotateButtons();
    }
  };

  const showPreview = (d: GameDetail) => {
    openKif = d.kif;
    openDetail = d;
    modalTitle.textContent = displayEvent(d) || NO_EVENT;
    modalMeta.replaceChildren();
    // 直してあるときだけ、取得元では何だったかを出す（見出しは直した名前になっている）。
    if (isEdited(d)) addMeta("取得元の棋戦名", sourceEvent(d));
    // 先手・後手・開始・場所は直した値で出し、直してあれば取得元の値を添える（2026-12-08）。
    const withSource = (shown: string, edited: string, source: string): string =>
      edited ? `${shown}（取得元: ${source || "空"}）` : shown;
    addMeta("先手", withSource(displayBlack(d), d.blackEdited, d.black));
    addMeta("後手", withSource(displayWhite(d), d.whiteEdited, d.white));
    addMeta("手合割", d.handicap);
    const started = displayStartedAt(d);
    addMeta(
      "開始",
      started
        ? withSource(formatDateTime(started), d.startedAtEdited, d.startedAt ? formatDateTime(d.startedAt) : "")
        : "-",
    );
    addMeta("場所", withSource(displayPlace(d), d.placeEdited, d.place));
    addMeta("手数", movesText(d));
    addMeta("取得元", SOURCE_LABELS[d.source] ?? d.source);
    addMeta("取得元 URL", d.sourceUrl);
    // ⚠️ **KIF の本文は画面に出さない**（2026-09-12）。持ち出す口は
    // 「KIF をコピー」だけで、渡すのは**原本のまま**（整形し直さない）——
    // 保存されているのも原本なので、渡すものと棚の中身を食い違わせない。
    modalCopy.classList.remove("is-copied");
    modalCopy.disabled = openKif === "";

    // 人が書く欄。⚠️ **入力欄に入れるのは直した名前だけ**（直していなければ空）で、
    // 取得した名前は placeholder に出す —— 取得した名前を値として入れると、
    // 中継が後から棋戦名を埋めても**こちらの古い値で隠し続ける**ことになる。
    modalEvent.value = d.eventEdited;
    modalEvent.placeholder = d.event || NO_EVENT;
    // 先手・後手・場所も同じ（直した値だけを入れ、取得した値は placeholder）。
    // ⚠️ **日付の欄は placeholder を出せない**（type=date）ので、取得した日付は上の「開始」に出ている。
    modalBlack.value = d.blackEdited;
    modalBlack.placeholder = d.black;
    modalWhite.value = d.whiteEdited;
    modalWhite.placeholder = d.white;
    modalPlace.value = d.placeEdited;
    modalPlace.placeholder = d.place;
    [modalDate.value, modalTime.value] = jstParts(d.startedAtEdited);
    modalDate.title = d.startedAt ? `取得元: ${formatDateTime(d.startedAt)}` : "取得元: 空";
    modalNote.value = d.note;
    modalRevert.hidden = !anyEdited(d);
    modalRevert.title = `取得元の値に戻します（${editsTitle(d)}）`;
    modalSave.classList.remove("is-saved");
    setModalStatus("");
    syncAnnotateButtons();
    renderMarks(d);
    modalFlags.replaceChildren();
    modalFlags.hidden = true;
    modalChildren.replaceChildren();
    modalChildrenBox.hidden = true;
    void loadFlags(d.id);
    void loadChildren(d);
    if (!modal.open) modal.showModal();
  };

  // renderMarks は詳細の見出しの下に行と同じ印を出す（「✎ 修正済」は聞いてから足す）。
  const renderMarks = (g: GameSummary) => {
    const marks = shelfMarks(g);
    modalMarks.replaceChildren(...marks);
    modalMarks.hidden = marks.length === 0;
    if (g.errorMove > 0) void markFixed([g.id]);
  };

  // placeFixed は印の並びの「⚠ N手目」のすぐ後ろに「✎ 修正済」を置く（note が空なら外す）。
  const placeFixed = (box: Element, note: string) => {
    box.querySelector(".kifu-mark.is-fixed")?.remove();
    const err = box.querySelector(".kifu-mark.is-error");
    if (err) err.after(...fixedMark(note));
  };

  // markFixed は「⚠ N手目」を解析タブで直してある棋譜を Go に聞いて、行と詳細に「✎ 修正済」を出す（2026-11-25）。
  // ⚠️ **判定は Go**（`KifuService.FixedNotes`）。⚠️ **`GameSummary` に載せない**（あちらは kicho の値のまま）。
  // ⚠️ **聞けなくても何もしない**（札が出ないだけ）。
  const markFixed = async (ids: string[]) => {
    if (ids.length === 0) return;
    let notes: Record<string, string | undefined>;
    try {
      notes = (await KifuService.FixedNotes(ids)) ?? {};
    } catch {
      return;
    }
    for (const id of ids) {
      const note = notes[id] ?? "";
      const line = rows.querySelector(`tr[data-id="${CSS.escape(id)}"] .library-event`);
      if (line) placeFixed(line, note);
      if (openDetail?.id === id) placeFixed(modalMarks, note);
    }
  };

  // loadFlags は指摘の一覧を読み直す。⚠️ **閉じたあと・別の棋譜を開いたあとに届いた返事は捨てる。**
  const loadFlags = async (id: string) => {
    let flags: FlagEntry[];
    try {
      flags = (await KifuService.GameFlags(id)) ?? [];
    } catch (err) {
      if (openDetail?.id === id) setModalStatus(`指摘を読めませんでした: ${String(err)}`, "error");
      return;
    }
    if (openDetail?.id !== id) return;
    modalFlags.replaceChildren(...flags.map((f) => flagRow(id, f)));
    modalFlags.hidden = flags.length === 0;
  };

  const flagRow = (gameID: string, f: FlagEntry): HTMLLIElement => {
    const li = document.createElement("li");
    li.className = "library-list-row" + (f.stale ? " is-stale" : "");
    const move = document.createElement("span");
    move.className = "library-list-move";
    move.textContent = f.move > 0 ? `${f.move}手目` : "棋譜全体";
    const reason = document.createElement("span");
    reason.className = "library-list-main";
    reason.textContent = f.reason;
    reason.title = f.stale ? `${f.reason}（指摘のあとに本文が変わっています）` : f.reason;
    const by = document.createElement("span");
    by.className = "library-list-sub";
    by.textContent = flagByLabel(f.by);
    if (f.createdAt) by.title = formatDate(f.createdAt);
    li.append(move, reason, by);
    if (f.stale) {
      const stale = document.createElement("span");
      stale.className = "library-list-sub";
      stale.textContent = "古い";
      stale.title = "指摘のあとに本文が変わっています";
      li.append(stale);
    }
    const off = document.createElement("button");
    off.type = "button";
    off.className = "ghost-btn";
    off.textContent = "外す";
    off.addEventListener("click", () => void unflag(gameID, f.id, off));
    li.append(off);
    return li;
  };

  // marksChanged は指摘を変えたあとに印と一覧を読み直す（⚠️ **人が書く欄は描き直さない** —— 書きかけが消える）。
  const marksChanged = async (id: string) => {
    void loadFlags(id);
    void load();
    try {
      const d = await KifuService.Get(id);
      if (openDetail?.id !== id) return;
      renderMarks(d);
    } catch {
      // 印が古いだけ（一覧は読み直している）。
    }
  };

  const unflag = async (gameID: string, flagID: string, btn: HTMLButtonElement) => {
    btn.disabled = true;
    setModalStatus("");
    try {
      // ⚠️ **手順リストの「指摘を外す」と同じ口**（開いている検討の「外した」の記録もあちらが持つ）。
      await KifuService.Unflag(flagID);
    } catch (err) {
      btn.disabled = false;
      setModalStatus(`指摘を外せませんでした: ${String(err)}`, "error");
      return;
    }
    await marksChanged(gameID);
  };

  // loadChildren は訂正版（この棋譜を親に持つ棋譜）の一覧を出す。
  const loadChildren = async (d: GameDetail) => {
    if (d.children <= 0) return;
    let kids: GameSummary[];
    try {
      kids = (await KifuService.Children(d.id)) ?? [];
    } catch (err) {
      if (openDetail?.id === d.id) setModalStatus(`訂正版を読めませんでした: ${String(err)}`, "error");
      return;
    }
    if (openDetail?.id !== d.id) return;
    modalChildren.replaceChildren(...kids.map(childRow));
    modalChildrenBox.hidden = kids.length === 0;
  };

  const childRow = (c: GameSummary): HTMLLIElement => {
    const li = document.createElement("li");
    li.className = "library-list-row";
    const date = document.createElement("span");
    date.className = "library-list-sub";
    date.textContent = formatDate(displayStartedAt(c));
    const name = document.createElement("span");
    name.className = "library-list-main";
    name.textContent = displayEvent(c) || NO_EVENT;
    name.title = name.textContent;
    const moves = document.createElement("span");
    moves.className = "library-list-sub";
    moves.textContent = movesText(c);
    li.append(date, name, moves, ...shelfMarks(c));
    const go = document.createElement("button");
    go.type = "button";
    go.className = "ghost-btn";
    go.textContent = "解析する";
    // 送れたらモーダルを閉じる（解析タブへ移るので）。
    go.addEventListener("click", () => {
      void analyze(c.id, go).then((ok) => {
        if (ok) closePreview();
      });
    });
    li.append(go);
    return li;
  };

  const show = async (id: string) => {
    setStatus("");
    try {
      showPreview(await KifuService.Get(id));
    } catch (err) {
      setStatus(`棋譜を読めませんでした: ${String(err)}`, "error");
    }
  };

  const remove = async (id: string) => {
    setStatus("");
    try {
      await KifuService.Delete(id);
      closePreview();
      await load();
    } catch (err) {
      setStatus(`削除できませんでした: ${String(err)}`, "error");
    }
  };

  // 削除の確認。**取り返しがつかない**（取得元が無いもの＝貼り付け登録は
  // 戻せない）ので一度聞く。
  //
  // ⚠️ **`window.confirm` を使わないこと**（popup.ts の先頭の理由。
  // 画面の真ん中に出るうえに「OK / キャンセル」という
  // この選択とは無関係な語でしか聞けない）。
  // ⚠️ **初期フォーカスは「やめる」**（消す操作なので、Enter の連打で
  // 消えてしまわないように。手順を消すときと同じ）。
  const askRemove = (e: MouseEvent, id: string, label: string) => {
    openPopup(e.clientX, e.clientY, {
      label: `${label} を棋譜タブから削除`,
      focus: 1,
      items: [
        { label: `「${label}」を削除`, kind: "danger", onPick: () => void remove(id) },
        { label: "やめる", onPick: () => {} },
      ],
    });
  };

  // analyze は棚の 1 局を解析タブへ送る（**棋戦名のリンク**から呼ばれる）。
  //
  // btn は押した相手（リンクもボタン）。⚠️ **送っているあいだ押せなくすること。**
  // 送れたら true（詳細の訂正版の「解析する」は、送れたらモーダルを閉じる）。
  const analyze = async (id: string, btn: HTMLButtonElement): Promise<boolean> => {
    if (opts.confirmAnalyze && !(await opts.confirmAnalyze())) {
      return false;
    }
    setStatus("");
    btn.disabled = true;
    try {
      // ⚠️ **取得元の URL も一緒に渡るのは Go 側の仕事**（`SendToStudy`）。
      // これがあると解析タブの「再読み込み」で中継の最新手を追える。
      opts.onAnalyze(await KifuService.SendToStudy(id));
      return true;
    } catch (err) {
      const msg = `解析タブへ送れませんでした: ${String(err)}`;
      setStatus(msg, "error");
      if (modal.open) setModalStatus(msg, "error");
      return false;
    } finally {
      btn.disabled = false;
    }
  };

  const cell = (tr: HTMLTableRowElement, value: string, cls = ""): HTMLTableCellElement => {
    const td = document.createElement("td");
    td.textContent = value;
    if (cls) td.className = cls;
    tr.append(td);
    return td;
  };

  // shownErrors は一覧に並べた「⚠ N手目」の棋譜（`kifu:fixed` で聞き直す相手）。
  let shownErrors: string[] = [];

  const render = (res: SearchResult) => {
    const games = res.games ?? [];
    rows.replaceChildren();
    for (const g of games) {
      const tr = document.createElement("tr");
      tr.dataset.id = g.id;

      // 日付・先手・後手は**直した値 → 取得した値**（2026-12-08）。並びは Go が直した日付で返す（ここで並べ直さない）。
      const date = cell(tr, formatDate(displayStartedAt(g)));
      if (g.startedAtEdited) date.title = `直してあります（取得元: ${g.startedAt ? formatDateTime(g.startedAt) : "空"}）`;

      // 棋戦名のリンクが**解析の口**（2026-09-14。それまでは詳細を開いていた）。
      //
      // ⚠️ **一覧から拾って解析へ送るのがこの面の主目的**なので、**その棋譜
      // そのものである棋戦名**を押すのが解析に当たる。詳細は補助なので、
      // **押し間違えても何も起きない「表示」ボタン**の側へ回してある。
      // ⚠️ **行そのものを押して解析する作りにしないこと** —— 選ぶつもりの操作で
      // 毎回解析タブへ飛ぶ。**押せる場所は棋戦名と「表示」の 2 つだけ。**
      const event = cell(tr, "");
      const line = document.createElement("div");
      line.className = "library-event";
      const link = document.createElement("button");
      link.type = "button";
      link.className = "library-link";
      // 名前は**直した名前 → 取得した名前**（2026-10-02）。
      link.textContent = displayEvent(g) || NO_EVENT;
      link.title = isEdited(g)
        ? `${SOURCE_LABELS[g.source] ?? g.source} ／ 取得元の棋戦名: ${sourceEvent(g)} ／ クリックで解析タブへ`
        : `${SOURCE_LABELS[g.source] ?? g.source} ／ クリックで解析タブへ`;
      // ⚠️ **押しているあいだは押せなくすること**（`analyze` が自分で外す）。
      // 続けて押すと**同じ棋譜を 2 回送って根が入れ替わる。**
      link.addEventListener("click", () => void analyze(g.id, link));
      line.append(link);
      // 直してある印。⚠️ **押せるものにしないこと** —— 棋戦名のセルで押せるのは
      // 解析の口（リンク）だけ。直すのは「表示」のモーダルから。
      // ⚠️ **リンクの外に置くこと** —— 中に入れると、長い名前で省略（…）と一緒に切れる。
      // 印は**どの項目を直しても 1 つ**（2026-12-08。先手・後手・日付・場所も）。何を直したかは title。
      if (anyEdited(g)) {
        const mark = document.createElement("span");
        mark.className = "library-edited";
        mark.innerHTML = EDITED_MARK;
        mark.title = `直してあります: ${editsTitle(g)}`;
        line.append(mark);
      }
      // 棋譜の印（2026-11-19。kicho の値のまま）。⚠️ **押せるものにしない**（押せるのは棋戦名のリンクだけ）。
      line.append(...shelfMarks(g));
      event.append(line);
      // 備考は棋戦名の下に薄く 1 行（2026-10-02）。全文は title。
      // ⚠️ **改行は詰めて 1 行にする**（textarea で書けるので入りうる。
      // 折り返すと行の高さが備考の長さで変わる）。
      if (g.note) {
        event.classList.add("has-note");
        const note = document.createElement("div");
        note.className = "library-note";
        note.textContent = g.note.replace(/\s*\n\s*/g, " ");
        note.title = g.note;
        event.append(note);
      }

      // ⚠️ **「検討あり」の印を足さないこと**（2026-09-16 に入れて外した）。
      // **ほとんどの棋譜は一度は開く**ので、印を付けると**全部に付いて
      // 情報量がゼロ**になる。**前の検討があれば黙って続きから開く**だけでよい
      // （押した結果で分かる）。

      // 「表示」は**先手より前**（2026-09-14）。⚠️ **行の左端に戻さないこと** ——
      // 左端は一覧を目で追う起点（開始日）で、**そこに押すものがあると、
      // 拾い読みのたびにボタンを避けることになる**。棋戦名のすぐ後ろなら、
      // **「この棋譜の詳細」だと位置で読める。**
      // ⚠️ **「削除」は右端のまま**（間違って押される場所に置かない）。
      const view = document.createElement("td");
      view.className = "is-actions is-view";
      const viewBtn = document.createElement("button");
      viewBtn.type = "button";
      viewBtn.className = "ghost-btn";
      viewBtn.textContent = "表示";
      viewBtn.title = "この棋譜の詳細を出します（解析タブは触りません）";
      viewBtn.addEventListener("click", () => void show(g.id));
      view.append(viewBtn);
      tr.append(view);

      const black = cell(tr, displayBlack(g) || "-");
      if (g.blackEdited) black.title = `直してあります（取得元: ${g.black || "空"}）`;
      const white = cell(tr, displayWhite(g) || "-");
      if (g.whiteEdited) white.title = `直してあります（取得元: ${g.white || "空"}）`;
      // 一覧の手数は**数値だけ**（2026-10-02）。棚の棋譜は**ほとんど終局している**ので
      // 「（終局）」を全部の行に付けても情報にならない —— 逆に**終局していないものに
      // 「未」だけ**を付ける。⚠️ **印は数値の左に置くこと**（右寄せの数値の桁が揃わなくなる）。
      // 詳細（モーダル）は `movesText` のまま（1 件だけなので言葉で書いてよい）。
      const moves = cell(tr, String(g.moves), "is-num");
      if (g.finished) {
        if (g.endMark) moves.title = g.endMark;
      } else {
        const mark = document.createElement("span");
        mark.className = "library-unfinished";
        mark.textContent = "未";
        moves.prepend(mark);
        moves.title = g.moves === 0 ? "対局前" : "終局していません";
      }

      const actions = document.createElement("td");
      actions.className = "is-actions";

      const delBtn = document.createElement("button");
      delBtn.type = "button";
      delBtn.className = "danger-btn";
      delBtn.textContent = "削除";
      delBtn.title = "棋譜タブから削除します";
      delBtn.addEventListener("click", (e) => {
        // 一覧に出ている名前で聞く（直してあれば直した名前）。
        askRemove(e, g.id, displayEvent(g) || displayBlack(g) || g.id);
      });

      actions.append(delBtn);
      tr.append(actions);
      rows.append(tr);
    }

    shownErrors = games.filter((g) => g.errorMove > 0).map((g) => g.id);
    void markFixed(shownErrors);

    // 件数。条件を付けているときだけ「N / 全体」にする。
    // ⚠️ **並べた行数ではなく該当件数（matched）を出す。** 上限で切られていると
    // 行数は上限そのものになり、「何件あるのか」が分からなくなる。
    count.textContent =
      hasConditions() && res.total > 0
        ? `棋譜一覧（${res.matched} / ${res.total}）`
        : `棋譜一覧（${res.total}）`;

    if (games.length === 0) {
      setStatus(
        hasConditions()
          ? "条件に合う棋譜がありません。"
          : "まだ棋譜がありません。入力タブのカードの「棋譜に保存」で追加してください。",
        "warn",
      );
    } else if (res.truncated) {
      // ⚠️ **上限は Go 側（kicho）が決めている**ので、数値を書かず res.shown を写す。
      // ⚠️ **`shown` は「実際に並んだ件数」**（上限の定数ではない）——
      // limit を指定して呼べばそちらが効くので、定数を出すと画面が嘘をつく。
      setStatus(
        `該当 ${res.matched} 件のうち新しい ${res.shown} 件だけを表示しています。条件で絞り込んでください。`,
        "warn",
      );
    }
  };

  const load = async () => {
    if (busy) return;
    busy = true;
    reload.disabled = true;
    search.disabled = true;
    setStatus("読み込み中…");
    try {
      // ⚠️ **`limit: 0` は「上限は Go 側に任せる」。** 無制限ではない ——
      // 棚は溜め込んでいく前提なので、kicho が MaxSearchRows で切って
      // 切ったことを truncated で返す。**ここに件数を書かないこと。**
      //
      // ⚠️ **件数は Search が一緒に返す。Count を別に呼ばないこと** ——
      // 条件付きの該当件数は検索と同じ条件で数える必要がある。
      const res = await KifuService.Search({
        text: text.value,
        from: from.value,
        to: to.value,
        finishedOnly: finishedOnly.checked,
        needsAttention: attention.checked,
        limit: 0,
        offset: 0,
      });
      setStatus("");
      render(res);
    } catch (err) {
      // ⚠️ **棚が開けていないのが一番ありうる**（設定タブで場所を直す）。
      // Go 側がその旨のエラーを返すので、そのまま出せば行き先が分かる。
      rows.replaceChildren();
      count.textContent = "棋譜一覧";
      setStatus(String(err), "error");
    } finally {
      busy = false;
      reload.disabled = false;
      search.disabled = false;
    }
  };

  const runSearch = () => {
    showHint();
    closePreview();
    void load();
  };

  search.addEventListener("click", runSearch);
  reload.addEventListener("click", runSearch);
  // ⚠️ **打つたびには検索しない**（Enter か「検索」で実行）。
  // 3 文字未満は全件走査になるので、1 文字ごとに走らせない。
  text.addEventListener("keydown", (e) => {
    if (e.key === "Enter") runSearch();
  });
  for (const el of [from, to, finishedOnly, attention]) {
    el.addEventListener("change", runSearch);
  }
  clear.addEventListener("click", () => {
    text.value = "";
    from.value = "";
    to.value = "";
    finishedOnly.checked = false;
    attention.checked = false;
    runSearch();
  });
  modalClose.addEventListener("click", closePreview);
  // 棋譜全体への指摘（手数 0）。手に付けるのは解析タブの手順から。
  modalFlag.addEventListener("click", (e) => {
    const cur = openDetail;
    if (!cur) return;
    // キーボードで押したとき（`detail` が 0）はボタンの下に出す。
    const r = modalFlag.getBoundingClientRect();
    const [x, y] = e.detail === 0 ? [r.left, r.bottom] : [e.clientX, e.clientY];
    void (async () => {
      const reason = await askText(x, y, { label: "指摘する", placeholder: "理由" });
      if (reason === null || openDetail?.id !== cur.id) return;
      setModalStatus("");
      try {
        await KifuService.FlagGame(cur.id, reason);
      } catch (err) {
        setModalStatus(`指摘できませんでした: ${String(err)}`, "error");
        return;
      }
      await marksChanged(cur.id);
    })();
  });
  // Esc で閉じたときも状態を揃える（`<dialog>` は自前で閉じる）。
  modal.addEventListener("close", () => {
    openKif = "";
    openDetail = null;
    modalCopy.classList.remove("is-copied");
  });
  for (const el of [modalEvent, modalBlack, modalWhite, modalDate, modalTime, modalPlace, modalNote]) {
    el.addEventListener("input", syncAnnotateButtons);
  }
  modalSave.addEventListener("click", () => {
    void annotate(annotationOf(), false);
  });
  // 1 行の欄は Enter でも保存する（改行の用途が無い）。
  // ⚠️ **変換中の Enter は確定であって保存ではない**（`isComposing`）。
  for (const el of [modalEvent, modalBlack, modalWhite, modalPlace]) {
    el.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !e.isComposing && !modalSave.disabled) {
        e.preventDefault();
        modalSave.click();
      }
    });
  }
  // 「元に戻す」は直した項目（棋戦名・先手・後手・日付・場所）を全部取り消す（備考は保存済みの値のまま送り、
  // 書きかけは欄に残す）。
  modalRevert.addEventListener("click", () => {
    if (!openDetail) return;
    void annotate(
      { eventEdited: "", blackEdited: "", whiteEdited: "", placeEdited: "", startedAtEdited: "", note: openDetail.note },
      true,
    );
  });
  // ⚠️ **クリップボードは Wails ランタイム**（`navigator.clipboard` は secure context
  // 前提で、カスタムスキーム配信のこの webview では当てにできない）。
  modalCopy.addEventListener("click", () => {
    if (!openKif) return;
    void Clipboard.SetText(openKif).then(() => {
      modalCopy.classList.add("is-copied");
      window.setTimeout(() => modalCopy.classList.remove("is-copied"), 900);
    });
  });

  // 解析タブで直しの表が変わった（2026-11-25。Go の `kifu:fixed`）。並べている ⚠ の行と詳細を聞き直す。
  Events.On("kifu:fixed", () => {
    const ids = [...shownErrors];
    if (openDetail && openDetail.errorMove > 0 && !ids.includes(openDetail.id)) ids.push(openDetail.id);
    void markFixed(ids);
  });

  return {
    reveal: () => void load(),
    refresh: () => {
      closePreview();
      void load();
    },
  };
}
