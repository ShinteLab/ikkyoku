// 解析タブの駒台（読み取り専用）・手番のマーク・投了（2026-12-06 に `studytab.ts` から切り出した）。
//
// **盤の脇の駒台と、その角に付くもの**（手番のマーク・投了のボタン）を組んで描く。
// 置き場所の理由は `_docs/ui/layout-toprow.md` の「投了のボタン」。
//
// ⚠️ **受け渡しは `StudyHandsOptions` / `StudyHandsHandle` だけ**（`followcontrol.ts` と同じ型）。
// ⚠️ **局面の写しを持たない**（frontend/src/AGENTS.md の 5）。持つのは描き方の控え
// （最後に描いた駒台の中身・投了のボタンの出し入れに要る値）だけで、入れるのは `studytab.ts` の `showStudy`。
// ⚠️ **視点は持たない**（持ち主は `studytab.ts` の `studyFlipped`。`flipped` で読むだけ）。
import { StudyService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { StudyState } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import type { Stock } from "../bindings/github.com/ShinteLab/ikkyoku/position/models";
import { openPopup } from "./popup";
import { isFollowing, onFollowingChange } from "./followguard";

export interface StudyHandsOptions {
  // flipped は解析タブの表示視点（手前が後手か。`studytab.ts` の `studyFlipped`）。駒台の並びの向きに使う。
  flipped(): boolean;
  // playing はエンジンと対局しているか（`studyplay.ts`）。対局中は URL から読んだ棋譜でも投了を出す。
  // ⚠️ **関数で渡す** —— 対局の口はこれより後で組む（呼ばれるのはいつも組み終わったあと）。
  playing(): boolean;
  // showStudy は投了したあとの状態を描く（`studytab.ts` の `showStudy`）。
  showStudy(st: StudyState): void;
  // setStatus は投了に失敗したときの一言（`sidePane.setStatus`。側の列はこれより後で組む）。
  setStatus(text: string): void;
}

export interface StudyHandsHandle {
  // slots は盤の脇の駒台の置き場所（`mountStudyBoard` に渡す。出し入れは `showStudy`）。
  slots: { black: HTMLElement; white: HTMLElement };
  // showHand は駒台を描く（局面が無いときは空で呼ぶ）。
  showHand(inv: Stock[]): void;
  // redraw は最後に描いた中身で駒台を並べ直す（視点を切り替えたとき）。
  redraw(): void;
  // showTurn は駒台の角の手番のマーク（1=先手番 / 2=後手番 / 0=局面なし）。
  showTurn(turn: number): void;
  // noteState は投了のボタンの出し入れに要る値を入れる（描くのは `syncResign`）。
  noteState(st: StudyState): void;
  // syncResign は投了のボタンを描き直す。
  syncResign(): void;
  // sideName は側の呼び名（「▲先手」「△上手」など。駒落ちなら下手／上手。対局のモーダルも使う）。
  sideName(black: boolean): string;
}

export function mountStudyHands(root: HTMLElement, opts: StudyHandsOptions): StudyHandsHandle {
  // 盤の脇の駒台（読み取り専用）。**訂正タブの駒台とは別物**で、
  // ドラッグの入口も「足りない駒」も持たない。
  const studyHandSlots = {
    black: root.querySelector<HTMLElement>("#study-hand-black-slot")!,
    white: root.querySelector<HTMLElement>("#study-hand-white-slot")!,
  };
  // 中身は訂正タブと同じ .hand-zone だが、**見出しは出さない**（`is-readonly`）。
  // 盤との位置関係そのものが「どちらの駒台か」の説明になっているので、
  // 掴む相手でもない箱に文字を足すと、そのぶん駒台が縦に伸びるだけになる。
  // 読み上げ用に aria-label だけ持たせる。
  const studyHandZones = [true, false].map((black) => {
    const zone = document.createElement("div");
    zone.className = "hand-zone is-readonly";
    zone.dataset.black = String(black);
    zone.setAttribute("aria-label", `${black ? "先手" : "後手"}の駒台`);
    // 手番のマーク（2026-08-13）。**駒台の外側の角に絶対配置**なので高さを食わない
    // （盤の大きさは `--board-size` の式で決まるので、行を積むと盤が小さくなる）。
    // ⚠️ **常に両側に置いて手番側だけ光らせる**（出たり消えたりさせない）。
    // ⚠️ **解析タブでは手番がここにしか出ていない** —— SFEN 行の値は
    // ツールチップなので、ホバーしないと読めない。
    zone.innerHTML = `<span class="turn-mark">${black ? "▲" : "△"}</span>` +
      `<div class="hand-chips"></div>`;
    (black ? studyHandSlots.black : studyHandSlots.white).appendChild(zone);
    return zone;
  });
  // 投了（2026-10-09）。**駒台の外側の縁、手番のマークの横の角**（奥の駒台なら上、
  // 手前の駒台なら下。置き場所は css/board.css の `.resign-btn` と `_docs/ui/layout-toprow.md` の「投了のボタン」）。
  //
  // **投了すると終局になり、投了の行の右クリックから棋譜タブに登録できる。** 対局の
  // 途中で誤って登録する事故を防ぐため、登録の口は投了の行にしか無い（`movelist.ts`）。
  // ⚠️ **駒台の中・盤の真ん中寄りに戻さないこと**（2026-10-09 に 2 度置いて外した）。
  // 駒台の中は駒を取ろうとして押し、盤の真ん中寄りは視点のボタンと間違えて押す。
  // **外側の縁は誰も押さない**（手番のマークしか無い）。
  // ⚠️ **駒台の中の要素として置き、絶対配置で外側へ出す**（手番のマークと同じ）——
  // 視点を反転すると駒台ごと動き、高さも食わない（盤が小さくならない）。
  // ⚠️ **押せるのは手番の側だけ**（KIF の「91 投了」も手番の側の投了と読まれる）。
  // **両側に常に置いて押せない側は `disabled`**（手番のマークと同じく出たり消えたりさせない）。
  // ⚠️ **投了できるかは Go 側**（`StudyState.canResign`。本譜の先端で、終局していないとき）。
  // ⚠️ **中継を追っているあいだは押させない**（盤の駒と同じ。追従の状態は Go 側に無い）。
  // ⚠️ **押したら確認を出す**（初めは「やめる」。Enter の連打で投了しない）。
  const studyResignBtns = studyHandZones.map((zone) => {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "resign-btn";
    b.textContent = "投了";
    b.hidden = true;
    b.dataset.black = zone.dataset.black;
    // ⚠️ **駒台のクリック（打つ駒を選ぶ）に流さない**（study.ts は `.stock-chip` しか見ないが念のため）。
    b.addEventListener("click", (e) => {
      e.stopPropagation();
      askResign(b, e);
    });
    zone.appendChild(b);
    return b;
  });
  // 投了のボタンの出し入れに要る値（**局面の写しではない**。showStudy が入れる）。
  let studyCanResign = false;
  let studyTurnNow = 0;
  let studyFromURL = false;
  let studyLoadedForResign = false;
  let studyDropped = false;
  const resignSide = (b: HTMLButtonElement): boolean => b.dataset.black === "true";
  const sideName = (black: boolean) =>
    black ? (studyDropped ? "▲下手" : "▲先手") : (studyDropped ? "△上手" : "△後手");
  const syncResign = () => {
    for (const b of studyResignBtns) {
      const black = resignSide(b);
      const side = sideName(black);
      const mine = studyTurnNow === (black ? 1 : 2);
      // URL から読んだ棋譜は終局を取得元が決めるので、ボタンごと出さない。
      // ⚠️ **エンジンと対局しているあいだは出す**（対局の投了は終局印を立てない。対局を終えるだけ）。
      const playing = opts.playing();
      b.hidden = !studyLoadedForResign || (studyFromURL && !playing);
      b.disabled = !(studyCanResign && mine && !isFollowing());
      b.title = isFollowing()
        ? "中継を追っているあいだは投了できません"
        : !mine
          ? `${side}の手番ではありません`
          : playing
            ? studyCanResign
              ? `${side}が投了して、対局を終えます`
              : "エンジンの手番です"
            : studyCanResign
              ? `${side}が投了します`
              : "本譜の最後の手で、終局していないときだけ投了できます";
    }
  };
  onFollowingChange(() => syncResign());
  const askResign = (b: HTMLButtonElement, e: MouseEvent) => {
    if (b.disabled || isFollowing()) {
      return;
    }
    openPopup(e.clientX, e.clientY, {
      label: "投了",
      // ⚠️ **初期フォーカスは「やめる」**（手順を消す確認と同じ）。
      focus: 1,
      items: [
        { label: `${sideName(resignSide(b))}が投了する`, onPick: () => void resignStudy() },
        { label: "やめる", onPick: () => {} },
      ],
    });
  };
  const resignStudy = async () => {
    if (isFollowing()) {
      return;
    }
    try {
      opts.showStudy(await StudyService.Resign());
      opts.setStatus("");
    } catch (err) {
      opts.setStatus(String(err instanceof Error ? err.message : err));
    }
  };

  // 解析タブの駒台に最後に描いた中身。**視点を切り替えたときに並べ直すため**に持つ
  // （局面の写しではない —— 駒台の並び順だけがここに依存している）。
  let studyHands: Stock[] = [];

  // 解析タブの駒台の角のマークを手番に合わせる（1=先手番 / 2=後手番 / 0=局面なし）。
  //
  // ⚠️ **`showStudyHand` と分けてあるのは、視点の切り替えで駒台だけを並べ直す
  // 経路があるから**（あちらは手番を知らない）。手番はここ 1 本で更新する。
  const showStudyTurn = (turn: number) => {
    for (const zone of studyHandZones) {
      const black = zone.dataset.black === "true";
      const mark = zone.querySelector<HTMLElement>(".turn-mark")!;
      const mine = turn === (black ? 1 : 2);
      const name = black ? "先手" : "後手";
      mark.classList.toggle("is-active", mine);
      mark.title = mine ? `${name}番です` : `${name}の駒台`;
    }
  };

  // 解析タブの駒台。**未決は残っていない**（確定した局面なので）。
  //
  // ⚠️ **駒種 1 つにつき駒 1 枚を出し、枚数は数字で添える**（2026-08-12 に変えた）。
  // 以前は訂正タブと同じく**枚数ぶん並べていた**が、歩が溜まると駒台から溢れ、
  // **スクロールバーが出て幅を食い、1 行に入る駒が 3 枚から 2 枚に減って更に溢れる**
  // という悪循環になっていた。駒種は最大 8 つなので、この形なら**溢れが原理的に
  // 起きない**（多くの将棋ソフトと同じ見せ方でもある）。
  // ⚠️ **訂正タブの駒台は今までどおり枚数ぶん並べる** —— あちらは 1 枚ずつ掴んで
  // 動かす面なので、駒の数と操作の対象が一致しているほうがよい。
  const showStudyHand = (inv: Stock[]) => {
    // ⚠️ **視点を切り替えたときに並べ直すため、最後に描いた中身を覚えておく。**
    // 覚えないと、反転しても駒台だけが前の向きの並びのまま残る。
    studyHands = inv;
    for (const zone of studyHandZones) {
      const black = zone.dataset.black === "true";
      const chips = zone.querySelector<HTMLDivElement>(".hand-chips")!;
      chips.replaceChildren();
      let total = 0;
      // 並びは Go 側の Inventory の順（歩香桂銀金角飛王）。
      // **駒が 180 度回っている側は逆順**（そちら側から読んで同じ並びになる）。
      // ⚠️ **回っているのは「後手」ではなく「奥の側」**なので、視点を反転すると
      // 逆順にする相手も入れ替わる（`black === flipped`）。
      for (const s of black === opts.flipped() ? [...inv].reverse() : inv) {
        const n = black ? s.handBlack : s.handWhite;
        if (n <= 0) {
          continue;
        }
        total += n;
        const chip = document.createElement("div");
        chip.className = black ? "stock-chip" : "stock-chip is-white";
        // ⚠️ **piece を持たせること。** 駒台の駒はマスを持たないので、
        // 「打てる位置」を合法手（`legal.Move.drop`）と突き合わせる鍵がこれしかない。
        chip.dataset.piece = String(s.piece);
        chip.append(black ? s.letter : s.letter.toLowerCase());
        // ⚠️ **見出しは dataset にも持たせる。** `study.ts` が「押せない理由」を
        // 足した title を組み立てるので、素の見出しが要る（title へ直に足すと、
        // 描き直すたびに理由が積み重なる）。
        chip.dataset.label = `${black ? "先手" : "後手"}の${s.name}（${n}枚）`;
        chip.title = chip.dataset.label;
        // 1 枚のときは数字を出さない（実際の駒台と同じで、見れば分かる）。
        if (n > 1) {
          const count = document.createElement("span");
          count.className = "stock-count";
          count.textContent = String(n);
          chip.appendChild(count);
        }
        chips.appendChild(chip);
      }
      zone.classList.toggle("is-empty", total === 0);
    }
    // ⚠️ **文字の要約（「先手 歩2 / 後手 角1」）は出さない**（2026-08-12 に外した）。
    // 盤の脇に駒そのものが並んでいるので同じことを 2 度言っており、
    // **盤の下に行を積むぶんだけ盤が小さくなっていた。**
  };

  // noteState は `showStudy` が局面を描くたびに呼ぶ（⚠️ **`syncResign` と、対局の口の `sync` より先に**。
  // `sideName` が駒落ちかどうかを読む）。
  const noteState = (st: StudyState) => {
    const loaded = !!st.loaded;
    studyCanResign = loaded && !!st.canResign;
    studyTurnNow = loaded ? st.turn : 0;
    studyFromURL = loaded && (st.sourceUrl ?? "") !== "";
    studyLoadedForResign = loaded;
    studyDropped = loaded && (st.handicap ?? "") !== "";
  };

  return {
    slots: studyHandSlots,
    showHand: showStudyHand,
    redraw: () => showStudyHand(studyHands),
    showTurn: showStudyTurn,
    noteState,
    syncResign,
    sideName,
  };
}
