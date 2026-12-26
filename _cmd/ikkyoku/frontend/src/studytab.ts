// 解析タブ（2026-11-13 に `mainscreen.ts` から切り出した）。
//
// **確定した局面の面。** 盤・SFEN・視点・**連続解析の幕**と、側の列（`sidepane.ts`）・評価値グラフ（`evalgraphpane.ts`）・
// 中継を追う（`followcontrol.ts`）・寸法と切り離し（`studylayout.ts`）を組むところ。
// 2026-12-06 に次の 5 つへ分けた（どれもここから組む）:
// 中身の HTML（`studytabmarkup.ts`）・駒台と手番のマークと**投了**（`studyhands.ts`）・
// **勝率バー**と**対局者名**と黒地の右クリック（`studytoprow.ts`）・十字キー（`studykeys.ts`）・
// **エンジンと対局**（`studyplay.ts`）。⚠️ **局面を描く `showStudy` と、描き方の控え（`studyRev` / `studyLoaded` など）はここに残す。**
// **先に `_docs/ui/layout.md`（盤の大きさの式）と `_docs/ui/layout-toprow.md`（投了のボタン・隠せる）を読むこと**。
//
// ⚠️ **受け渡しは `StudyTabOptions` / `StudyTabHandle` だけ**（`sidepane.ts` と同じ型）。
// ⚠️ **訂正タブとは別の局面**（Go 側も PositionService / StudyService に分かれている）。
// 繋ぐのは「この局面を解析する」の 1 回だけで、その口（`adoptToStudy`）は**両方のタブに触るので
// `mainscreen.ts` に残してある** —— こちらは `showStudy` と `setViewpoint` を貸すだけ。
// ⚠️ **局面の写しを持たない**（frontend/src/AGENTS.md の 5）。`studyRev` などは描き方の控えで、局面ではない。
// ⚠️ **局面があるかを他の要素の `hidden` から読まないこと**（`studyLoaded` の 1 つで持つ。切り離すと別の理由で `hidden` になる）。
import { Events } from "@wailsio/runtime";
import { FiExternalLink } from "react-icons/fi";
import {
  AnalyzeService,
  SettingsService,
  StudyService,
} from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type {
  AppSettings,
  EditState,
  StudyState,
} from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import { CaptureService } from "../bindings/ikkyoku";
import { iconMarkup } from "./icon";
import { mountEvalPane } from "./evalgraphpane";
import { enableVeilDrag } from "./veildrag";
import type { EvalMode } from "./evalgraph";
import { mountSidePane, type EngineScore } from "./sidepane";
import { mountStudyBoard } from "./study";
import { mountStudyLayout } from "./studylayout";
import { mountFollowControl } from "./followcontrol";
import { isFollowing } from "./followguard";
import { writeStudyTabMarkup } from "./studytabmarkup";
import { mountStudyHands } from "./studyhands";
import { mountStudyTopRow } from "./studytoprow";
import { mountStudyKeys } from "./studykeys";
import { mountStudyPlay } from "./studyplay";

export interface StudyTabOptions {
  // screen はメイン画面（黒地の右クリックを聞く相手と、寸法の部品を引く範囲。`studylayout.ts` は `#panel-study` を引く）。
  screen: HTMLElement;
  // isShown は解析タブを見ているか（十字キーは解析タブに居るときだけ。訂正タブにも盤がある）。
  isShown(): boolean;
  // frameVisible は枠が出ているか（中継を追う知らせの出し先。持ち主は `mainscreen.ts` の `frame:visible`）。
  frameVisible(): boolean;
  // onSettings は側の列で設定を書き換えたとき（設定タブを描き直す）。
  onSettings(settings: AppSettings): void;
  // onFlipped は「目線を変えて追い直す」で訂正タブの目線が変わったとき（訂正タブを描き直す）。
  onFlipped(state: EditState): void;
  // openInput は入力タブへ移る（局面が無いときの「入力へ」。2026-12-06）。
  openInput(): void;
}

export interface StudyTabHandle {
  // board は解析タブの盤（駒の字の王/玉・左馬を当てる相手。訂正タブの盤と両方に当てる）。
  board: HTMLElement;
  // showStudy は解析タブの表示一式を描く。⚠️ **タブを開いてから呼ぶこと**（呼び出し側。scrollIntoView もグリッドも隠れていると効かない）。
  showStudy(state: StudyState): void;
  // setStatus は解析の行に一言出す（空で消す。`sidePane.setStatus`）。
  setStatus(text: string): void;
  // setViewpoint は**解析タブの**視点（「自分がどちら側か」。新規対局の手番・採ったときの撮った盤の目線）。
  setViewpoint(black: boolean): void;
  // startFollow / publishFollow は中継を追う（`followcontrol.ts` の start / publish）。
  startFollow(): void;
  publishFollow(): void;
  // applySettings は設定のうち解析タブに効くもの（起動直後の形もここで決まる）。
  applySettings(settings: AppSettings): void;
  // leave は解析タブを離れるとき（連続解析を止め、エンジンを手放す）。
  leave(): void;
  // setTabShown は解析タブが開いているか（棋譜の自動更新を刻むか。切り離していても呼ぶ）。
  setTabShown(on: boolean): void;
  // shown は解析タブを開いた瞬間（隠れているあいだ測れなかったものを測り直す）。
  shown(): void;
}

export function mountStudyTab(root: HTMLElement, opts: StudyTabOptions): StudyTabHandle {
  writeStudyTabMarkup(root);

  const { screen } = opts;

  // ---- エンジン解析（Phase 4）。**解析タブの中身。** --------------------------
  //
  // **確定した局面にだけかかる。** 確定していない局面はそもそも解析タブに来ない
  // （Go 側の StudyService.Adopt が断る）ので、以前あった「訂正中は押せない」という
  // 判定はフロントから消えた —— **タブを分けたことで構造上そこに手が届かない。**
  //
  // 反復深化なので**深さが 1 つ終わるたびに答えが更新される**。終わるまで黙って
  // いると数秒固まって見えるので、途中経過をそのまま出して育つ様子を見せる。
  //
  // ⚠️ **局面を採り直したら結果を消す。** 評価値は「その局面の」値で、盤が変わった
  // あとも残っていると別の局面の値を今の盤の評価として読ませることになる。
  // ---- 解析タブの盤 --------------------------------------------------------
  //
  // **訂正タブとは別の <shogi-board>。** 同じ盤を出し入れして使い回さないこと
  // （タブごとに別の局面が出ているのが正しい状態で、片方を動かしたらもう片方も
  // 動く、という作りにすると「今どちらの局面を見ているか」が分からなくなる）。
  //
  // ⚠️ **重ねるグリッドは訂正タブのものを流用しない**（別のタブの別の盤）。
  // ここのグリッド（`study.ts`）は**合法手だけ**を扱い、クリック 2 回で指す。
  const studyStage = root.querySelector<HTMLElement>("#study-stage")!;
  const studyBoard = root.querySelector<HTMLElement>("#study-board")!;
  const studySfenOut = root.querySelector<HTMLElement>("#study-sfen")!;
  const studySfenRow = root.querySelector<HTMLElement>("#study-sfen-row")!;
  const studyFollowBtn = root.querySelector<HTMLButtonElement>("#study-follow")!;
  // 局面が無いときの 1 行（「局面がありません。入力へ」。2026-12-06）。出し入れは showStudy。
  const studyBlankNote = root.querySelector<HTMLElement>(".blank-note")!;
  // ⚠️ **起動直後は出しておくこと** —— 起動では showStudy が走らない（局面を読み込んで初めて呼ばれる）ので、
  // 出し入れを showStudy だけに任せると、最初の「局面が無い」ときに何も出ない（2026-12-06 に踏んだ）。
  studyBlankNote.hidden = false;
  studyBlankNote
    .querySelector<HTMLButtonElement>(".blank-note-go")!
    .addEventListener("click", () => opts.openInput());
  // ---- 駒台・手番のマーク・投了（studyhands.ts）------------------------------
  //
  // 盤の脇の駒台（読み取り専用）と、その角に付く手番のマーク・投了のボタン。
  // ⚠️ **ここ（盤より先）で組むこと** —— 駒台の置き場所は盤（`mountStudyBoard`）に渡す。
  const hands = mountStudyHands(root, {
    flipped: () => studyFlipped,
    playing: () => play.playing(),
    showStudy: (st) => showStudy(st),
    setStatus: (text) => sidePane.setStatus(text),
  });
  const studyHandSlots = hands.slots;
  // 盤の右の列（解析の行・エンジンの結果・手順）。SFEN と評価値グラフは盤の下。
  // ⚠️ **中身は局面があるときだけ出す**（無いときは盤の代わりに案内を出す）。
  const studySide = root.querySelector<HTMLDivElement>("#study-side")!;
  // 視点のボタン（解析タブ）。**盤のグリッドの右の列**に置いてある
  // （先手の対局者名の下・先手の駒台の上）。
  const studyFlip = root.querySelector<HTMLButtonElement>("#study-flip")!;
  // 中継の札（2026-10-08。視点のボタンの上）。画面を撮って追っている / 棋譜の自動更新。
  // ⚠️ **映すだけ**（入り切りの持ち主は `setFollowing` と `StudyState.kifuFollow`）。
  const studyLiveFollow = root.querySelector<HTMLElement>("#study-live-follow")!;
  const studyLiveKifu = root.querySelector<HTMLElement>("#study-live-kifu")!;
  // 棋譜の自動更新が入っているか（`StudyState.kifuFollow` の写し。**書き換えるのは `showStudy` だけ**）。
  let kifuFollowOn = false;

  // 視点（手前が先手 / 手前が後手）。**表示だけの反転で、局面には効かない。**
  // 切り替えの中身は下の「視点」の節にまとめてある（ここは値の置き場所だけ）。
  //
  // ⚠️ **持っているのは解析タブのぶんだけ**（2026-08-18）。訂正タブは
  // **撮ったとおりを描く面**なので反転しない（ボタンごと外した）。解析タブは
  // 撮った画像が後手目線なら**180 度回した局面**を持つので、撮った見え方に
  // 揃えるにはこちらを反転する（採るときに `adoptToStudy` が合わせる）。
  // ⚠️ **訂正タブにも反転を戻さないこと** —— 戻すと、後手目線で採った瞬間に
  // どちらを裏返すのかが 2 通りになり、撮った画像と見比べられなくなる。
  let studyFlipped = false;
  // 最後に描いた状態の版（`StudyState.rev`。2026-09-08）。
  //
  // ⚠️ **局面の写しではない。** `study:changed` は**メソッドの戻り値とは別の経路**で
  // 届くので順番が入れ替わりうる（十字キーで手を続けて辿ると、古い局面のイベントが
  // 後から届く）。**既に描いた版より新しいときだけ描く**ための番号。
  let studyRev = 0;
  // 最初に解析タブを開いたときに Go の今の状態を取ったか（`shown` の末尾）。
  let syncedOnShown = false;
  // 解析タブに局面があるか。
  //
  // ⚠️ **他の要素の `hidden` から読まないこと**（2026-09-09 に踏んだ）。
  // 切り離すと `.study-side` も `#eval-graph-row` も**別の理由で hidden になる**ので、
  // 片方から読むと**もう片方を戻したときに「局面が無い」と誤読する**
  // （実際、解析の列を切り離しているとグラフがドックへ戻らなかった）。
  let studyLoaded = false;
  // 解析タブを開いているか（`setTabShown`）。切り離した窓を出すかの片方。
  let tabShown = false;
  // 最後に Go へ伝えた「切り離した窓を出すか」（同じ値を何度も送らない）。
  let panesSent: boolean | null = null;
  // syncPaneWindows は切り離した窓（評価値グラフ・候補手・手順）を出すかを Go に伝える。
  //
  // ⚠️ **局面が無いあいだは出さないこと**（2026-12-06 に踏んだ）。窓の中身は Go から
  // 自分で引くので、**こちらが「局面がありません」でも前回の評価値を描いてしまう**。
  // 出すのは「解析タブを開いている」と「局面がある」が揃ったときだけ。
  const syncPaneWindows = () => {
    const want = tabShown && studyLoaded;
    if (want === panesSent) {
      return;
    }
    panesSent = want;
    void CaptureService.SetStudyTabActive(want);
  };

  // followWaitFrom は本譜の先端から「次に来るはずの手数」を割り出す。
  //
  // ⚠️ **`moveNumber` を使わないこと** —— あちらは**今見ている局面**の手数で、
  // 枝を読んでいると本譜の先端とずれる（追っているのは本譜の先端のほう）。
  // ⚠️ **`first` を足すこと** —— `Node.Number` は**根からの**手数で、棋譜の手数ではない。
  const followWaitFrom = (st: StudyState) => {
    if (!st.loaded) {
      return 0;
    }
    const tip = (st.nodes ?? []).find((n) => n.id === st.mainTip);
    return (st.first ?? 0) + (tip?.number ?? 0) + 1;
  };

  // ---- 盤の周り（勝率バー・対局者・連続解析の幕）----------------------------
  //
  // ⚠️ **ここは盤の側**（2026-09-08 に側の列と分けた）。**候補手も手順も持たない** ——
  // 切り離すと側の列は別の窓にあるので、**そちらの要素をここから触らないこと。**
  const evalGraphRow = root.querySelector<HTMLDivElement>("#eval-graph-row")!;
  // 連続解析のあいだ被せる幕（2026-08-14）。**触れなくするのが目的。**
  // ⚠️ **出口（止める口）を中に置くこと。** 幕は下を全部塞ぐので、
  // 側の列の「停止」も押せなくなる。
  const batchVeil = root.querySelector<HTMLElement>("#batch-veil")!;
  const batchVeilNote = root.querySelector<HTMLElement>("#batch-veil-note")!;
  const batchVeilCancel = root.querySelector<HTMLButtonElement>("#batch-veil-cancel")!;
  // ⚠️ **箱は真ん中に出して、邪魔ならドラッグで避けてもらう**（2026-09-14。
  // 以前は左の真ん中へ決め打ちで寄せていた）。**どこが邪魔かは窓の形と
  // 「今何を見ているか」で変わる**ので、寄せ先を決め打ちにしない。
  enableVeilDrag(batchVeil, root.querySelector<HTMLElement>("#batch-veil .veil-box")!);

  // 評価値グラフの折れ線の色（**エンジンごと**）。⚠️ **側の列とは別に持つ** ——
  // 切り離すとあちらは別の窓に居るので、引きに行けない。出所は同じ設定なので、
  // **どちらも `showSettings` から入れ直す**。
  const graphColors = new Map<string, string>();

  // closeStudy は解析タブを空に戻す（「解析を閉じる」。2026-12-06。ユーザーの指定）。
  //
  // ⚠️ **控えは消さない**（Go の `StudyService.Clear`）。同じ棋譜を開き直せば続きが出る。
  // 空のまま終えたら次の起動で前の検討を開かない（`StudyStore.markClosedEmpty`）。
  // ⚠️ **先に解析と対局を止めてエンジンを手放す**（タブを離れるときの `leave` と同じ後始末。
  // 局面が無くなった盤でエンジンが読み続けない・指し続けない）。
  const closeStudy = async () => {
    if (isFollowing()) {
      return;
    }
    if (sidePane.stepping()) {
      sidePane.cancelBatch();
    }
    await play.stop();
    sidePane.release();
    void AnalyzeService.Release();
    try {
      showStudy(await StudyService.Clear());
      sidePane.setStatus("");
    } catch (err) {
      sidePane.setStatus(String(err instanceof Error ? err.message : err));
    }
  };

  // 盤の上の 1 行（勝率バー・対局者名）と黒地の右クリックのメニュー（studytoprow.ts）。
  // ⚠️ **ここ（幕の後）で組むこと** —— 帯のクリックと黒地の右クリックを聞き始める順番を変えない。
  const topRow = mountStudyTopRow(root, {
    screen,
    studyLoaded: () => studyLoaded,
    // 盤の大きさが変わったので、重ねたグリッドと横の遊びを取り直す
    // （評価値グラフの切り離しと同じ後始末）。
    relayout: () => {
      studyBoardUI.relayout();
      evalGraphUI.relayout();
      layout.settle();
    },
    closeStudy: () => closeStudy(),
  });

  // syncStudyChrome は**盤の周りの出し入れ**（局面があるかどうかだけで決まる）。
  //
  // ⚠️ **まだ結果が無くても枠は出す。** 出たり消えたりすると盤が上下に動くうえ、
  // 勝率バーは盤の**上**なので、動くと盤ごと押し下げる。
  const syncStudyChrome = (loaded: boolean) => {
    // ⚠️ **盤の上の 1 行（帯・対局者名）は `applyStudyTopRow`（`studytoprow.ts` の `apply`）に任せること。**
    // 「隠してあるなら局面があっても出さない」の判断を 2 か所に書くと、
    // **隠したまま別の局面を読み込んだ瞬間に戻る**（`studyLoaded` は
    // 呼び出し元が先に入れてある）。
    topRow.apply();
    // 視点のボタンも盤と一緒（盤が出ていないのに向きだけ変えても意味が無い）。
    studyFlip.hidden = !loaded;
    // 側の列・縦のバー・評価値グラフの行（⚠️ **切り離しているあいだは出さない**。式は studylayout.ts の 1 か所）。
    layout.showPanes(loaded);
  };

  // showStudy は解析タブの表示一式を描く。
  //
  // ⚠️ **盤の側だけ**（2026-09-08）。**候補手・手順・解析の操作は `sidepane.ts`** で、
  // ここは `render` を呼ぶだけ —— **別ウィンドウへ切り離しても同じものが動く**
  // ようにするため、側の列の中身をここから触らないこと。
  //
  // ⚠️ **盤の操作から呼ばれたとき（`fromBoard`）だけは盤を描き直さない**
  // （あちらが既に描いている。同じ状態を 2 か所から描くと、どちらが今か分からなくなる）。
  const showStudy = (st: StudyState, o?: { fromBoard?: boolean }) => {
    // ⚠️ **描いた版を控えること。** これが遅れて届いた `study:changed` を弾く鍵。
    studyRev = Math.max(studyRev, st.rev ?? 0);
    const loaded = !!st.loaded;
    studyLoaded = loaded;
    studyBlankNote.hidden = loaded;
    syncPaneWindows();
    studyStage.hidden = !loaded;
    studyBoard.hidden = !loaded;
    // 駒台は局面の一部なので、局面があるあいだは**空でも出す**
    // （持ち駒が 0 枚であることも局面の情報）。
    studyHandSlots.black.hidden = !loaded;
    studyHandSlots.white.hidden = !loaded;
    // SFEN も盤と一緒（盤の下の行なので、局面が無いのに枠だけ残さない）。
    studySfenRow.hidden = !loaded;
    if (loaded) {
      studyBoard.setAttribute("sfen", st.boardSfen);
      // 手番と手数は SFEN に入っているが、読むのに要るのは文字のほう。
      const n = st.moveNumber > 0 ? ` / ${st.moveNumber}手目` : "";
      studySfenOut.textContent = `${st.sfen}`;
      // ⚠️ **SFEN そのものも title に入れること**（2026-08-14）。盤の下は 1 行
      // しか無いので、長い局面は**画面では末尾が切れる**。
      studySfenOut.title = `${st.sfen}
${st.turnLabel}${n}`;
      hands.showHand(st.hands ?? []);
    } else {
      studySfenOut.textContent = "-";
      hands.showHand([]);
    }
    // ⚠️ **手番のマークは局面と一緒に更新する。** 1 手ごとに入れ替わるので、
    // 落とすと**前の手番のまま光り続ける**（連続モードでは毎手ずれる）。
    hands.showTurn(loaded ? st.turn : 0);
    // 投了のボタンも手番と一緒（押せるのは手番の側だけ）。
    hands.noteState(st);
    // エンジンとの対局（2026-12-03）。⚠️ **投了のボタンより先に入れる**（対局中は出し方が変わる）。
    play.sync(st);
    hands.syncResign();
    // ⚠️ **局面と一緒に更新する。** 根を入れ替えると対局者も変わる。
    topRow.showPlayers(st.black ?? "", st.white ?? "", st.handicap ?? "");
    if (!o?.fromBoard) {
      studyBoardUI.render(loaded ? st : null);
    }
    // ⚠️ **側の列は必ずここで描くこと。** `fromBoard` は「盤が自分で描いた」の
    // 意味で、**手順も候補手も描かれていない。**
    sidePane.render(loaded ? st : null);
    // 盤の周りの出し入れ（勝率バー・対局者・視点・評価値グラフ・側の列）。
    syncStudyChrome(loaded);
    // 中継を追うボタンも局面があるときだけ（繋ぐ先が無いと足せない）。
    studyFollowBtn.hidden = !loaded;
    // 棋譜の自動更新の札。⚠️ **条件は自動更新のアイコンと同じ**（URL から読んだときだけ。sidepane.ts）。
    kifuFollowOn = loaded && (st.sourceUrl ?? "") !== "" && !!st.kifuFollow;
    studyLiveKifu.hidden = !kifuFollowOn;
    // ⚠️ **待っている手数はここで取ること。** 追跡のループの中だけで数えると、
    // **人が手順を消したり分岐にしたりしたときに古いまま**になる
    // （`study:changed` もここへ来る）。
    followUI.setWaiting(followWaitFrom(st));
    // 局面が変わったら点を取り直す（**戻った位置の縦線も動く**）。
    refreshEvalGraph();
  };

  // ⚠️ **別ウィンドウとの連動の土台**（2026-09-08）。`StudyService` は局面を
  // 変えるたびに `study:changed` を流す（`app.Event.Emit` は**アプリ全体**に届く）ので、
  // **自分が呼んでいない変更**にも気づける。
  //
  // ⚠️ **戻り値で描く経路は残してある。** 呼んだ窓はその場で描けるほうが速いし、
  // **描くのは同じ `showStudy` に同じ `StudyState` を渡すだけ**なので、
  // 2 つの描き方が生まれるわけではない（下の版の判定で二度描きにならない）。
  //
  // ⚠️ **版が古いイベントは捨てること。** イベントと戻り値は別の経路なので
  // **順番が入れ替わりうる** —— 捨てないと、十字キーで手を続けて辿ったときに
  // **古い局面が後から届いて盤が戻る**。
  Events.On("study:changed", (event: { data: StudyState }) => {
    const st = event.data;
    if (!st || (st.rev ?? 0) <= studyRev) {
      return;
    }
    showStudy(st);
  });

  // ---- 中継を追う（followcontrol.ts）------------------------------------------
  //
  // ⚠️ **押して描くだけ**（1 周の段取りと状態は Go の中継セッション。`follow:update` を受けて札と帯へ流す）。
  const followUI = mountFollowControl({
    studyFollowBtn,
    studyLiveFollow,
    setSideStatus: (text) => sidePane.setStatus(text),
    frameVisible: opts.frameVisible,
    kifuFollowOn: () => kifuFollowOn,
    // ⚠️ **見え方を中継の画面に合わせる**（局面は変わらない。訂正タブから採ったときと同じ。`adoptToStudy`）。
    onFlipped: (st) => {
      setStudyViewpoint(!st.nearWhite);
      opts.onFlipped(st);
    },
  });

  // 解析タブの盤の操作（手を進める UI）。**合法手だけ。**
  //
  // ⚠️ **訂正タブの mountEditor とは別物。** あちらはドラッグで自由に置く面で、
  // こちらはクリック 2 回で合法手だけを辿る面。**同じグリッドを流用しないこと。**
  const studyBoardUI = mountStudyBoard({
    stage: studyStage,
    handSlots: studyHandSlots,
    // 指したあとの局面は showStudy がそのまま描く（盤・駒台・SFEN・警告・手順）。
    onState: (st) => showStudy(st, { fromBoard: true }),
    // 空文字は「理由を消す」（駒を掴み直したときなど）。**出しっぱなしにしないこと** ——
    // 前の操作の理由が残っていると、今の操作が失敗したように見える。
    onError: (message) => sidePane.setStatus(message),
  });

  // 十字キーの上下で手順を辿る・Delete で今の手から下を消す（studykeys.ts）。
  mountStudyKeys({
    isShown: opts.isShown,
    stepping: () => sidePane.stepping(),
    dropCurrent: () => sidePane.dropCurrent(),
    step: (delta) => studyBoardUI.step(delta),
  });

  // 再読み込み（2026-08-13）。**URL の側を正**にして手順を最新にする。
  //

  // ⚠️ **置き場所は解析の行の右端**（2026-09-09 にバーの上から移した）——
  // **切り離した窓の「ドックに戻す」と同じ場所**。出す/戻すが同じ位置にあると、
  // どちらの状態でも探す場所が変わらない。
  // ⚠️ **アイコンだけなので、意味は `aria-label` と `title` が持つ。**
  const studySplitDetach = document.createElement("button");
  studySplitDetach.id = "study-side-detach";
  studySplitDetach.className = "icon-btn";
  studySplitDetach.type = "button";
  studySplitDetach.innerHTML = iconMarkup(FiExternalLink);
  studySplitDetach.setAttribute("aria-label", "候補手を切り離す");
  studySplitDetach.title =
    "切り離す: 候補手を別ウィンドウに出します（盤の大きさに効かなくなります）";

  // 手順の側の「切り離す」（2026-09-12）。⚠️ **置き場所は手順の見出しの行の右端**
  // —— 切り離した窓の「ドックに戻す」と同じ場所。**候補手の側と作法を揃えること。**
  // ⚠️ **候補手のボタンと 1 つにまとめないこと** —— どちらを外に出すかは
  // そのときの読み方で変わるので、**別々に押せることが要る。**
  const studyMovesDetach = document.createElement("button");
  studyMovesDetach.id = "study-moves-detach";
  studyMovesDetach.className = "icon-btn";
  studyMovesDetach.type = "button";
  studyMovesDetach.innerHTML = iconMarkup(FiExternalLink);
  studyMovesDetach.setAttribute("aria-label", "手順を切り離す");
  studyMovesDetach.title =
    "切り離す: 手順を別ウィンドウに出します（盤の大きさに効かなくなります）";

  // 盤の右の列（2026-09-08 に `sidepane.ts` へ切り出した）。
  //
  // ⚠️ **中身をここから触らないこと。** 別ウィンドウへ切り離せるようにするための
  // 切り出しなので、**ここが知っているのは「渡す 5 つ」だけ**にする。
  const sidePane = mountSidePane({
    host: studySide,
    // 手順の操作で局面が変わったとき（**盤も一緒に描き直す**）。
    onState: (st) => showStudy(st),
    // 候補手を選んだら盤に矢印を出す。⚠️ **切り離すと盤は別の窓**なので、
    // 側の列から直に触らせない（ここが唯一の受け口）。
    onHint: (usi) => studyBoardUI.showHint(usi),
    // 勝率バーの材料（**エンジンごとの最善手**）。
    onScores: (scores) => topRow.setScores(scores),
    // 連続解析の幕。⚠️ **盤も塞ぐこと**（1 手ずつ動かしている最中に触られると、
    // 自分の操作と連続解析が同じ局面を取り合う）。
    // ⚠️ **評価値グラフの窓にも知らせること**（2026-09-09 に踏んだ）。あちらは
    // **点を押すと `GoTo` が飛ぶ**ので、塞がないと連続解析と局面を取り合う。
    // ⚠️ **配るのは「この列が使われているとき」だけ**（切り離していれば向こうが
    // 配る）。両方が配ると、**1 手ごとに幕が瞬く。**
    onBusy: (on, note) => {
      batchVeil.hidden = !on;
      batchVeilNote.textContent = note;
      if (!layout.sideDetached()) {
        void Events.Emit("study:busy", { on, note });
      }
    },
    // 設定を書き換えたら設定タブも描き直す（色・候補手の本数）。
    onSettings: (st) => opts.onSettings(st),
    // ⚠️ **その面の中の同じ場所に置くもの。** ドックしているときは「切り離す」、
    // 切り離した窓では「ドックに戻す」——**同じ場所**にすること。
    analyzeAction: studySplitDetach,
    movesAction: studyMovesDetach,
  });
  // 勝率バーのエンジンの印（`syncWinRateMark`）。側の列ができたのでここで繋ぐ。
  topRow.connectCard((id) => sidePane.setWinRateEngine(id));
  // ⚠️ **幕の出口はここ**（幕は下を全部塞ぐので、側の列の「停止」も押せない）。
  batchVeilCancel.addEventListener("click", () => sidePane.cancelBatch());
  // メイン画面は入力タブで始まる（解析タブを開くまで棋譜の自動更新を刻まない）。
  sidePane.setTabShown(false);

  // ⚠️ **別の窓の幕からも止められること**（`study:cancel`）。評価値グラフの窓には
  // 「停止」も手順も無いので、**出口がここに繋がっていないと窓を閉じるしかない。**
  // ⚠️ **持ち主だけが応じること** —— 切り離しているあいだ連続解析を持っているのは
  // 向こうの窓で、こちらが応じても止める相手が居ない。
  Events.On("study:cancel", () => {
    if (layout.sideDetached()) {
      return;
    }
    sidePane.cancelBatch();
  });

  // 評価値グラフ（2026-08-12）。**手順の 1 手ごとの最善手の評価値**を折れ線にする。
  //
  // ⚠️ **点はここに溜めない。** 持っているのは Go 側（`StudyService.Evals`）で、
  // **手順を切ったときにどこまで捨てるかを知っているのはあちらだけ**。
  // フロントにも溜めると、戻って別の手を指したときに片方だけ古い値が残る。
  const evalGraphUI = mountEvalPane({
    host: root.querySelector<HTMLElement>("#eval-graph")!,
    all: root.querySelector<HTMLInputElement>("#eval-graph-all")!,
    from: root.querySelector<HTMLInputElement>("#eval-graph-from")!,
    to: root.querySelector<HTMLInputElement>("#eval-graph-to")!,
    mode: root.querySelector<HTMLElement>("#eval-graph-mode")!,
    legend: root.querySelector<HTMLElement>("#eval-graph-legend")!,
    readout: root.querySelector<HTMLElement>("#eval-graph-readout")!,
    // 折れ線の色は**エンジンごと**（登場順ではない）。⚠️ **設定を直に読ませない** ——
    // 既定色の解決は Go 側で済んでおり、ここは受け取った写しを引くだけ。
    colorOf: (id) => graphColors.get(id) ?? "#b8c0d0",
    // **押したらその局面へ戻る**（手順のチップと同じ「戻って見る」操作。手順は消さない）。
    // ⚠️ **渡ってくるのは節点の id**（手数ではない。枝があると同じ手数が何個もある）。
    onSeek: (id) => {
      void (async () => {
        try {
          showStudy(await StudyService.GoTo(id));
        } catch (err) {
          sidePane.setStatus(String(err instanceof Error ? err.message : err));
        }
      })();
    },
    // 縦軸を切り替えたら**保存する**（次の起動も、切り離した窓も同じ軸で始まる）。
    // ⚠️ **保存できなくても画面はそのまま**（設計原則3）。次の起動で戻るだけで、
    // 今見えている折れ線は正しい。
    onMode: (m) => {
      void SettingsService.SetEvalGraphAxis(m).catch(() => {});
    },
    // ← / → で手を動かしてよいか（2026-09-26）。**止める条件は ↑ / ↓ と同じ**
    // （連続解析の最中・小さなダイアログが出ているあいだ。`studyStep`）。
    canStep: () => !sidePane.stepping() && !document.querySelector(".popup-menu"),
  });

  // ⚠️ **取り直しの実装は `evalgraphpane.ts` に移した**（2026-09-08）。
  // **切り離した窓と同じものを使う**ので、片方だけ直して挙動が食い違うことがない。
  const refreshEvalGraph = () => evalGraphUI.refresh();

  // ⚠️ **解析のイベントはここでも拾うこと**（2026-09-08）。折れ線は解析が
  // 進むたびに伸びるが、**側の列は別ウィンドウに居ることがある**ので、
  // あちら経由にすると切り離した瞬間にグラフが止まる。
  // ⚠️ **途中経過は間引く**（深さが 1 つ進むたびに、しかもエンジンの数だけ届く）。
  Events.On("analyze:info", () => evalGraphUI.refreshSoon());
  Events.On("analyze:done", () => evalGraphUI.refresh());
  Events.On("analyze:failed", () => evalGraphUI.refresh());

  // ---- 解析タブの寸法と切り離し（studylayout.ts）----------------------------
  //
  // 評価値グラフの高さ・盤と解析の列の幅・列の折り畳み・別ウィンドウへの切り離し。
  // ⚠️ **ここ（盤・側の列・グラフを組んだ直後）で組むこと** —— 組んだ時点で
  // アイコンと `aria-*` を入れ、測り直しも呼ぶ。
  const layout = mountStudyLayout({
    root: screen,
    studyStage,
    studySide,
    evalGraphRow,
    studyLoaded: () => studyLoaded,
    studyBoardUI,
    evalGraphUI,
    sidePane,
    studySplitDetach,
    studyMovesDetach,
  });

  // ---- 切り離した窓からの知らせ（**盤に効くもの**）--------------------------
  //
  // ⚠️ **フロントの `Events.Emit` は Go を経由して全部の窓へ配られる**
  // （`EmitEvent` → `dispatchEventToWindows`）。ドックしているあいだは
  // **コールバックで直に渡している**ので、こちらは飛んでこない。
  //
  // ⚠️ **ドックしているあいだは聞かないこと**（2026-09-09 に踏んだ）。切り離しの窓は
  // **切り離していなくても作られていて中身が動いている**ので、こちらが自分の
  // コールバックで描いているものを**向こうの描き直しが上書きする** ——
  // 実際、連続解析の最中に**幕が 1 手ごとに消えてはまた出た**（チカチカする）。
  // **同じ値を 2 経路で描かない**、が元からの約束（向こうも出さないようにしてある）。
  const fromSideWindow = () => layout.sideDetached();
  Events.On("study:hint", (event: { data: string | null }) => {
    if (!fromSideWindow()) {
      return;
    }
    studyBoardUI.showHint(event.data ?? null);
  });
  Events.On("study:scores", (event: { data: EngineScore[] }) => {
    if (!fromSideWindow()) {
      return;
    }
    topRow.setScores(event.data ?? []);
  });
  // ⚠️ **幕は盤にも被せること** —— 連続解析は 1 手ずつ局面を動かすので、
  // その最中に盤を触ると自分の操作と取り合う。
  Events.On("study:busy", (event: { data: { on: boolean; note: string } }) => {
    if (!fromSideWindow()) {
      return;
    }
    batchVeil.hidden = !event.data?.on;
    batchVeilNote.textContent = event.data?.note ?? "";
  });

  // ⚠️ **「訂正に戻る」ボタンは無くした**（2026-08-12）。**上のタブで戻れる**うえ、
  // タブを離れたときの後始末（走っている解析を止めてエンジンを手放す）は
  // `selectTab` が既にやっているので、ボタンは同じことを 2 つ目の入口でしていた。
  // **盤の上の段ごと外して、そのぶん盤を大きくしてある。**

  // ---- 視点（手前が先手 / 手前が後手）--------------------------------------
  //
  // **表示だけの反転で、局面には一切効かない。** 反転するのは
  // `<shogi-board>` の絵（`flip` 属性）・駒台の置き場所と向き・盤に重ねる
  // グリッドの読み替えだけで、**Go 側は視点を知らない**。
  //
  // ⚠️ **モデルは反転しない。** SFEN も先後も手番も指す手（USI）もそのままで、
  // エンジンに渡すものも変わらない。`_docs/design-position.md` の「視点」（＝撮った画像と盤面が一致していること。学習データのラベルは
  // 画素と一致していなければならない）は**そのまま生きている**。
  //
  // ⚠️ **そのぶん見え方とモデルが反対になる。** 読み替えは
  // `editor.ts` / `study.ts` の `applyFlip`（見た目の位置 → 局面のマス）と、
  // ここの CSS クラス（駒台の置き場所と駒の向き）の 2 か所だけに閉じてある。
  // **他の場所で「反転しているなら…」と分岐を足さないこと。**
  //
  // ⚠️ **反転すると座標の表示も変わる**（筋が左から 1・2・…、段が下から
  // 一・二・… になるので **左下が 1一**）。盤の絵の座標は core/web が、
  // マスのツールチップは局面座標から作る側が、それぞれ勝手に付いてくる。
  //
  // **その場かぎりの値**（config.json には持たない）。起動のたびに
  // 「手前が先手」で始まる —— 中継の原則がそちらで、切り替えは
  // 連続モードのチェックと同じくその場の操作だから。
  //
  // ⚠️ **訂正タブと解析タブで 1 つの値。** 片方だけ反転していると、
  // 採った局面が上下逆に出てきて何が起きたのか分からなくなる
  // （値そのもの（`studyFlipped`）は上で宣言してある。駒台を描く `studyhands.ts` は `flipped` で読む）。
  const studyBoardWithHands = root.querySelector<HTMLElement>("#study-board-with-hands")!;

  // paintFlipButton はボタン 1 つぶんの見た目（文字・ツールチップ・押下状態）。
  const paintFlipButton = (b: HTMLButtonElement, flip: boolean) => {
    b.textContent = flip ? "手前: 後手" : "手前: 先手";
    b.title = flip
      ? "手前が後手（先手が奥）。押すと手前が先手に戻ります。盤の向きが変わるだけで、局面は変わりません"
      : "手前が先手（後手が奥）。押すと手前が後手になります。盤の向きが変わるだけで、局面は変わりません";
    b.setAttribute("aria-pressed", String(flip));
  };

  // ⚠️ **訂正タブは反転しない**（2026-08-18 にボタンごと外した）。ここに
  // `board.toggleAttribute("flip", ...)` を戻さないこと —— 盤は撮ったとおりで固定する。
  const applyViewpoint = () => {
    studyBoard.toggleAttribute("flip", studyFlipped);
    studyBoardWithHands.classList.toggle("is-flipped", studyFlipped);
    studyBoardUI.setFlip(studyFlipped);
    // 駒台は「逆順に並べる側」が入れ替わるので並べ直す。
    hands.redraw();
    paintFlipButton(studyFlip, studyFlipped);
  };

  // setStudyViewpoint は**解析タブの**視点を決める。**「自分がどちら側か」を渡す**
  // （新規対局の「あなたの手番」と、採ったときの「撮った盤の目線」がここに入る）。
  const setStudyViewpoint = (black: boolean) => {
    if (studyFlipped === !black) {
      return;
    }
    studyFlipped = !black;
    applyViewpoint();
  };

  // 反転中なら「手前が先手」に戻し、そうでなければ「手前が後手」にする。
  studyFlip.addEventListener("click", () => setStudyViewpoint(studyFlipped));
  // ⚠️ **一度は通すこと。** ボタンの文字（「手前: 先手」）はここで入れているので、
  // 通さないとラベルが空のボタンが出る。
  applyViewpoint();

  // ---- エンジンと対局する（studyplay.ts）------------------------------------
  //
  // **入口・札・中止は盤の脇のセル**（視点のボタンと中継の札と同じ）。状態は Go（`StudyState.play`）。
  // ⚠️ **始める前の向きを覚えて、対局が終わったら（中止・終局・根の入れ替え）戻す**（向こうが `setViewpoint` で回す）。
  const play = mountStudyPlay(root, {
    isShown: opts.isShown,
    flipped: () => studyFlipped,
    setViewpoint: setStudyViewpoint,
    sideName: (black) => hands.sideName(black),
    secondsChoices: () => sidePane.secondsChoices(),
    setStatus: (text) => sidePane.setStatus(text),
    showStudy: (st) => showStudy(st),
    onSettings: (st) => opts.onSettings(st),
  });

  // applySettings は設定のうち**解析タブに効くもの**を入れる（`mainscreen.ts` の applySettings から）。
  const applySettings = (s: AppSettings) => {
    // エンジンの色（評価値グラフ・見出しの色見本）。**設定が唯一の出所**で、
    // 既定色の解決も Go 側が済ませてある（`EngineSettings.Color` は常に入っている）。
    // ⚠️ **評価値グラフの置き場所も設定から受け取る**（2026-09-08）。
    // Go 側は起動時にも `graph:detached` を出すが、**その時点でフロントはまだ
    // 購読していない**ので、起動直後の形はここで決まる。
    layout.applyGraphDetached(!!s.evalGraphDetached);
    layout.applySideDetached(!!s.studyPaneDetached);
    layout.applyMovesDetached(!!s.movePaneDetached);
    // ⚠️ **評価値グラフの縦軸も設定から受け取る**（2026-09-13）。切り替えるのは
    // グラフの見出しだが、**起動直後にどちらで始まるかはここで決まる**
    // （切り離した窓で切り替えたときも `settings:changed` でここを通る）。
    evalGraphUI.setMode(s.evalGraphAxis as EvalMode);
    // ⚠️ **盤の上の 1 行の出し入れと帯の左右も設定から受け取る**（`studytoprow.ts`）。
    topRow.applySettings(s);
    // ⚠️ **評価値グラフの折れ線の色はここが持つ**（側の列とは別）。
    // 切り離すと側の列は別の窓に居るので、**あちらから引けない**。
    graphColors.clear();
    for (const e of s.engines ?? []) {
      graphColors.set(e.id, e.color);
    }
    // ⚠️ **側の列へは押し込むこと**（色・名前・候補手の本数・考える秒数）。
    // **設定が唯一の出所**で、既定色の解決も Go 側が済ませてある。
    sidePane.setEngines(s.engines ?? [], s.engineColors ?? [], s.analyzeSeconds, s.batchSeconds);
    // 棋譜の自動更新の間隔（設定ファイルだけで決まる。既定の解決は Go 側）。
    sidePane.setKifuFollowMinutes(s.kifuFollowMinutes);
    // 手順の下のコメント欄（2026-10-04）。**起動直後にどちらで始まるかはここで決まる。**
    sidePane.setShowComment(!!s.showMoveComment);
    // エンジンとの対局のモーダル（エンジンの一覧・前に選んだ秒数）。
    play.applySettings(s);
  };

  return {
    board: studyBoard,
    showStudy: (st) => showStudy(st),
    setStatus: (text) => sidePane.setStatus(text),
    setViewpoint: setStudyViewpoint,
    startFollow: () => followUI.start(),
    publishFollow: () => followUI.publish(),
    applySettings,
    leave: () => {
      // ⚠️ **連続解析は持ち主に止めさせること**（2026-09-12）。切り離していると
      // 回しているのは**別の窓**なので、こちらで `Stop()` しても
      // **今の 1 手が止まるだけで次の手が始まる**（`cancelBatch` が持ち主でなければ
      // `study:cancel` を飛ばす）。
      // ⚠️ **走っているときだけ頼むこと** —— 走っていないのに頼むと、
      // 向こうの面に「連続解析を止めました」とだけ出る。
      if (sidePane.stepping()) {
        sidePane.cancelBatch();
      }
      // ⚠️ **エンジンとの対局はタブを離れたら止める**（見ていない盤でエンジンが指し続けない）。
      if (play.playing()) {
        void play.stop();
      }
      sidePane.release();
      void AnalyzeService.Release();
    },
    setTabShown: (on) => {
      tabShown = on;
      sidePane.setTabShown(on);
      syncPaneWindows();
    },
    shown: () => {
      studyBoardUI.relayout();
      // ⚠️ **グラフも測り直す。** 大きさは `clientWidth` で測っており、
      // **`display: none` の中では 0 になる**（測らないと出ないか、前回の
      // 大きさのまま残る）。盤のグリッドと同じ落とし穴。
      evalGraphUI.relayout();
      // ⚠️ **縦のスプリットバーの遊びもここで消す。** 幅の判定は**実際の盤を
      // 測って**行うので、**隠れているあいだは決められない**（測ると 0）。
      // これが無いと、開いた直後の 1 回目のドラッグが空振りする。
      layout.settle();
      // **解析タブに来たら（連続モードなら）そのまま解析を始める。**
      // まだ解析していない局面のときだけ動く（止めた解析を勝手に起こし直さない）。
      // ⚠️ **切り離しているあいだは向こうが持っている**（こちらは眠っている）。
      if (!layout.sideDetached()) {
        sidePane.reveal();
      }
      // ⚠️ **最初に開いたときに Go の今の状態を取って描くこと**（2026-12-06 に踏んだ）。
      // 前回の検討は起動時に Go 側で戻す（`StudyStore.Restore`）が、そのときの `study:changed` は
      // 画面ができる前に出るので届かない。取りに行かないと、**盤は「局面がありません」のまま、
      // 評価値グラフ（Go から点を引く）だけが前回の値を出す**。切り離した窓は自分で取っている（`studyscreen.ts`）。
      // ⚠️ **タブを開いてから描く**（`display: none` の中では盤のグリッドも scrollIntoView も効かない）ので、
      // 起動時ではなくここで取る。⚠️ **新しい版だけ描く**（棋譜を開いて来たときは呼び出し側が先に描いている）。
      if (!syncedOnShown) {
        syncedOnShown = true;
        void (async () => {
          try {
            const st = await StudyService.State();
            if ((st.rev ?? 0) > studyRev || (!!st.loaded && !studyLoaded)) {
              showStudy(st);
            }
          } catch {
            // 取れなければ「局面がありません」のまま（何かを載せれば描かれる）。
          }
        })();
      }
    },
  };
}
