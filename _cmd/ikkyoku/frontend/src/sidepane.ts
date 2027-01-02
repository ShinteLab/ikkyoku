// 盤の右の列（解析の面）。**候補手・手順・解析の操作が全部ここに入る。**
//
// ⚠️ **別ウィンドウへ切り離せるようにするため、`mainscreen.ts` から切り出した**
// （2026-09-08）。**ドックしたときも切り離したときも同じものが動く** ——
// 片方だけ直せる形にすると、置き場所を変えただけで挙動が変わる。
//
// ⚠️ **盤は持たない。** 盤に効くもの（候補手の矢印・勝率バー・連続解析の幕）は
// **呼び出し側へ渡す**（`onHint` / `onScores` / `onBusy`）。切り離すと盤は
// 別の窓にあるので、**ここから直に触れない**のが前提。
//
// ⚠️ **局面も持たない。** 描くのは渡された `StudyState` そのもので、
// 操作は Service を呼ぶだけ。どちらの窓から押しても、変わるのは Go 側の 1 つの手順。
//
// ⚠️ **中身は関心ごとにファイルを分けてある**（2026-12-06。1 枚で 2,873 行あった）。ここが持つのは
// 組み立て・解析そのもの（世代・走っているか・起こす・自動解析・`analyze:*` の受け口）・外向きの口だけ。
//   `sidepanemarkup.ts`      中身の HTML
//   `sidepanecomment.ts`     手順の下のコメント欄と境目のバー
//   `sidepaneengines.ts`     エンジンごとの枠・候補手の選択・折れ線の色・解析結果と手順の境目のバー
//   `sidepanerun.ts`         連続解析・途中の手の解析・自動で指し継ぐ（骨格が同じなので 1 つ）
//   `sidepaneplay.ts`        エンジンと対局
//   `sidepanekifufollow.ts`  棋譜の再読み込みと自動更新
//   `sidepanemate.ts`        詰み探索
// ⚠️ **組む順番に注意**（下で組むものは関数で包んで渡している。組んでいる最中に呼ばないこと）。
import { Events } from "@wailsio/runtime";

import {
  AnalyzeService,
  SettingsService,
  StudyService,
} from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type {
  AppSettings,
  EngineSettings,
  StudyState,
} from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import type { EngineColorOption } from "../bindings/github.com/ShinteLab/ikkyoku/config/models";
import { mountMoveList } from "./movelist";
import type {
  AnalyzeDone,
  AnalyzeFailure,
  AnalyzeProgress,
} from "./analyzeevents";
import { mountSidePaneComment } from "./sidepanecomment";
import { mountSidePaneEngines, type EngineCard } from "./sidepaneengines";
import { mountSidePaneKifuFollow } from "./sidepanekifufollow";
import { sidePaneMarkup } from "./sidepanemarkup";
import { mountSidePaneMate } from "./sidepanemate";
import { mountSidePanePlay } from "./sidepaneplay";
import { mountSidePaneRun } from "./sidepanerun";

// 勝率バーに出す材料（**エンジンごとの最善手**）。
//
// ⚠️ **盤の上のバーは呼び出し側が描く**ので、ここは値を渡すだけ。
// 切り離すとバーは別の窓にあるので、**ここから直に触れない**。
export interface EngineScore {
  id: string;
  label: string;
  // winRate は先手の勝率（0〜1）。**Go 側の値**で、cp から計算し直さないこと。
  winRate: number | null;
  scoreLabel: string;
}

export interface SidePaneHandle {
  // render は局面が変わったときに呼ぶ（null なら空にする）。
  render(state: StudyState | null): void;
  // setEngines は設定（色・名前・候補手の本数）を入れ直す。
  // batchSeconds は連続解析の 1 手の秒数（2026-10-08。考える秒数とは別に持つ）。
  setEngines(
    engines: EngineSettings[], colors: EngineColorOption[], seconds: number, batchSeconds: number,
  ): void;
  // setStatus は手順の下の 1 行（**空なら消す**）。
  setStatus(message: string): void;
  // reveal は面に来たとき（連続モードならそのまま解析を始める）。
  reveal(): void;
  // 解析タブが開いているか（**切り離していても呼ぶ**。棋譜の自動更新を刻むかに効く）。
  setTabShown(on: boolean): void;
  // 棋譜の自動更新の間隔（分。**設定から**。画面に欄は無い）。
  setKifuFollowMinutes(minutes: number): void;
  // release は解析を止める（面を離れる / 窓を閉じるとき）。
  release(): void;
  // cancelBatch は連続解析をやめる（**幕の中の出口から呼ばれる**）。
  cancelBatch(): void;
  // stepping は連続解析が走っているか（**キー操作を横取りしないため**）。
  stepping(): boolean;
  // dropCurrent は Delete キーで**今見ている手から下を消す**（2026-09-26。
  // 中身は `MoveListHandle.dropCurrent`）。
  //
  // ⚠️ **この窓が手順を出していなければ何もしない**（`setParts`）。手順を
  // 切り離しているとドック側のリストは隠れたまま生きているので、そちらで
  // 確認を出すと**見えない行の位置にダイアログが出る**。Delete を受けるのは
  // **手順が見えている窓**だけ。⚠️ **連続解析中も何もしない**（局面を取り合う）。
  dropCurrent(): void;
  // setActive は「この面が今使われているか」（2026-09-08）。
  //
  // ⚠️ **切り離すと、ドック側のペインは隠れたまま生き続ける。** そのままだと
  // **両方が連続モードで解析を起こし合う**（互いの解析を打ち切り続ける）ので、
  // 使われていない側は**自動解析をしない**。
  setActive(on: boolean): void;
  // setParts は**この窓が出す面**（2026-09-12）。候補手と手順は別々に切り離せるので、
  // **同じ 1 つの面が、窓によって違う半分だけを出す。**
  //
  // ⚠️ **出さない面も中身は生きている**（`setActive` と同じ考え方）——
  // 隠すのは見た目だけで、局面も設定もそのまま届く。
  setParts(parts: { analyze: boolean; moves: boolean }): void;
  // setWinRateEngine は**勝率バーに出しているエンジン**のカードに薄い枠を付ける
  // （2026-10-02。空なら外す）。⚠️ **選ぶのは盤の側**で、ここは印を付けるだけ。
  setWinRateEngine(id: string): void;
  // setShowComment は**手順の下のコメント欄**を出すか（2026-10-04。設定から）。
  // ⚠️ **入切は設定が持つ**（`AppSettings.showMoveComment`）。押したときも
  // 保存した結果を `onSettings` で受け取り直す。
  setShowComment(on: boolean): void;
  // secondsChoices は**秒数を選ばせるときの一覧**（連続解析のダイアログと同じ。無制限は入らない）。
  // エンジンとの対局のモーダルが使う（2026-12-03。刻みを 2 つ持たない）。
  secondsChoices(): number[];
}

export interface SidePaneOptions {
  // host は中身を組む器（`#study-side`）。
  host: HTMLElement;
  // onState は操作で局面が変わったときに呼ぶ。**盤も一緒に描き直すのは呼び出し側。**
  onState(state: StudyState): void;
  // onHint は候補手を選んだとき（盤に矢印を出す。null で消す）。
  onHint(usi: string | null): void;
  // onScores は勝率バーの材料（**エンジンごとの最善手**）。
  onScores(scores: EngineScore[]): void;
  // onBusy は連続解析の幕（触れなくする）。
  onBusy(on: boolean, note: string): void;
  // onSettings は設定を書き換えたとき（設定タブを描き直すのは呼び出し側）。
  onSettings(settings: AppSettings): void;
  // analyzeAction は**解析の行の右端**に置くもの（2026-09-09）。
  //
  // ドックしているときは「切り離す」、切り離した窓では「ドックに戻す」。
  // ⚠️ **どちらの状態でも同じ場所**にすること（探す場所が変わらないのが要点）。
  //
  // ⚠️ **見出しの行を別に作らないこと。** 窓の一番上に 1 行足すと、そのぶん
  // **候補手と手順の取り分が減る**（切り離すのは大きく見たいからで、逆行する）。
  analyzeAction?: HTMLElement;
  // movesAction は**手順の見出しの行の右端**に置くもの（2026-09-12）。
  //
  // ⚠️ **候補手の側（`analyzeAction`）と作法を揃えること** —— 出す/戻すが
  // その面の中の同じ場所にある、という約束は面が 2 つになっても変わらない。
  movesAction?: HTMLElement;
}

export function mountSidePane(opts: SidePaneOptions): SidePaneHandle {
  const { host, onState, onHint, onScores, onBusy, onSettings } = opts;
  host.innerHTML = sidePaneMarkup();
  const q = <T extends Element>(sel: string) => host.querySelector<T>(sel)!;

  // この面が今使われているか（**切り離すと、ドック側は隠れたまま生き続ける**）。
  // ⚠️ **false のあいだは自動解析をしないこと** —— 両方が起こし合う。
  //
  // ⚠️ **`active` は「連続解析と自動解析の持ち主か」**（2026-09-12）。持ち主は
  // **候補手の面を出している窓**ただ 1 つ。手順だけの窓（と、候補手を切り離した
  // あとのメイン画面）は持ち主ではないので、**連続解析は持ち主へ頼む。**
  let active = true;

  // この窓が出す面（2026-09-12。`setParts`）。⚠️ **出さない面も中身は動いている。**
  let showAnalyze = true;
  let showMoves = true;

  // applyParts は**出す面**を器のクラスで切り替える（2026-09-12）。
  //
  // ⚠️ **要素ごとに `hidden` を立てないこと。** `hidden` は「局面があるか」を
  // 表しているので（`render`）、**切り離しという別の理由で同じ属性を使うと、
  // 戻したときにどちらの理由で消えているのか読めなくなる**（評価値グラフで
  // 踏んだのと同じ話）。ここは**器のクラスと CSS**で消す。
  const applyParts = () => {
    host.classList.toggle("is-no-analyze", !showAnalyze);
    host.classList.toggle("is-no-moves", !showMoves);
  };

  // ⚠️ **右端へ寄せるのは `margin-left: auto`**（`.analyze-row-action`）。
  // 解析の行は `flex-wrap` するので、**幅が足りなければ次の行へ回る**。
  if (opts.analyzeAction) {
    opts.analyzeAction.classList.add("analyze-row-action");
    q<HTMLElement>("#analyze-row").appendChild(opts.analyzeAction);
  }
  // 手順の側は**連続解析のボタンの右**（あちらが `margin-left: auto` で寄っているので、
  // そのあとに足せば行の右端に付く）。⚠️ **見出しの「手順」の隣に置かないこと** ——
  // あそこは「再読み込み」の場所で、**取り直す相手を位置で示している。**
  if (opts.movesAction) {
    q<HTMLElement>(".study-move-head").appendChild(opts.movesAction);
  }

  const studyWarnings = q<HTMLUListElement>("#study-warnings");
  const studyMoves = q<HTMLDivElement>("#study-moves");
  const studyReload = q<HTMLButtonElement>("#study-reload");
  const kifuFollowBtn = q<HTMLButtonElement>("#study-kifu-follow");
  const studyMoveStatus = q<HTMLParagraphElement>("#study-move-status");
  const commentToggle = q<HTMLButtonElement>("#study-comment-toggle");
  const studyComment = q<HTMLDivElement>("#study-comment");
  const commentSplit = q<HTMLDivElement>("#comment-split");
  const studyMovesBox = q<HTMLDivElement>(".study-moves-box");

  // コメント欄と、手順との境目のバー（2026-10-04。中身は `sidepanecomment.ts`）。
  const comment = mountSidePaneComment({
    commentToggle,
    studyComment,
    commentSplit,
    studyMovesBox,
    onSettings,
    // ⚠️ **関数で包む** —— `setStatus` はこの下で組む（呼ばれるのは押したときだけ）。
    setStatus: (message, error) => setStatus(message, error),
  });

  // fillWarnings は警告のリストを書き換える（`edittab.ts` にも同じものがある）。
  // ⚠️ **件数で高さを変えないこと**（出たり消えたりするたびに下が動く）。
  const fillWarnings = (ul: HTMLUListElement, list: string[]) => {
    ul.replaceChildren();
    for (const w of list) {
      const li = document.createElement("li");
      li.textContent = w;
      ul.appendChild(li);
    }
    ul.hidden = list.length === 0;
  };

  // setStatus は手順の下の 1 行（**空なら消す**）。
  // ⚠️ **出しっぱなしにしないこと** —— 前の操作の理由が残っていると、
  // 今の操作が失敗したように見える。
  const setStatus = (message: string, error = false) => {
    studyMoveStatus.textContent = message;
    studyMoveStatus.hidden = message === "";
    studyMoveStatus.classList.toggle("is-error", error && message !== "");
  };

  const analyzeRow = q<HTMLDivElement>("#analyze-row")!;
  const analyzeRun = q<HTMLButtonElement>("#analyze-run")!;
  const mateRun = q<HTMLButtonElement>("#mate-run")!;
  const analyzeSeconds = q<HTMLSelectElement>("#analyze-seconds")!;
  const analyzeContinuous = q<HTMLInputElement>("#analyze-continuous")!;
  const analyzeEnginesBox = q<HTMLDivElement>("#analyze-engines")!;
  const analyzeMeta = q<HTMLElement>("#analyze-meta")!;
  const analyzeHint = q<HTMLElement>("#analyze-hint")!;
  const analyzeStatus = q<HTMLParagraphElement>("#analyze-status")!;
  const batchRun = q<HTMLButtonElement>("#analyze-batch-run")!;
  // 解析結果と手順の境目のバー（中身と ⚠️ は `sidepaneengines.ts`）。
  const analyzeSplit = q<HTMLDivElement>("#analyze-split")!;

  // 今の解析の世代。**打ち切った解析の途中経過は後から届く**ので、これで捨てる。
  let analyzeSeq = -1;
  let analyzeRunning = false;
  // 何を解析した値なのか。今の局面と食い違ったら表示を消す。
  let analyzedSfen = "";
  // 解析できる局面か。
  let analyzeReady = false;
  // 今**解析タブが持っている**局面（StudyState 由来）。⚠️ **訂正タブの局面
  // （EditState）ではない。** 混ぜると、直している最中の盤の評価値を出すことになる。
  let studySfen = "";
  let studyLoaded = false;

  // エンジンごとの結果の枠・候補手の選択・折れ線の色・解析結果と手順の境目のバー（`sidepaneengines.ts`）。
  // ⚠️ **この下で組むものは関数で包んで渡す**（`startAnalyze` などはまだ無い。呼ばれるのは押したときだけ）。
  const engines = mountSidePaneEngines({
    host,
    analyzeEnginesBox,
    analyzeSplit,
    analyzeStatus,
    onHint,
    onScores,
    onSettings,
    analyzeRunning: () => analyzeRunning,
    startAnalyze: () => startAnalyze(),
    playing: () => playing(),
    startSelfPlay: (engineId, move) => startSelfPlay(engineId, move),
    addLineToStudy: (engineId, moves) => addLineToStudy(engineId, moves),
  });
  const {
    engineCards, pushScores, reserveLines, buildEngineCards, showEngineName, showAnalyzeProgress,
    engineOf,
  } = engines;

  // 解析できない理由。**空なら解析できる。**
  //
  // ⚠️ **理由をツールチップだけにしないこと。** 押せないボタンの `title` は
  // ホバーしないと読めず、「なぜ押せないのか」が分からない（実際に詰まった）。
  const analyzeBlockedReason = (): string => {
    // 局面が無いときは解析の行ごと出ないので、理由を書く相手が居ない。
    if (!studyLoaded) {
      return "";
    }
    // Adopt を通っている以上 SFEN は必ず埋まっているが、念のため。
    if (!studySfen) {
      return "手番と駒台の先後を決めると解析できます";
    }
    return "";
  };

  const syncAnalyzeButton = () => {
    const blocked = analyzeBlockedReason();
    analyzeReady = studyLoaded && blocked === "";
    analyzeRun.textContent = analyzeRunning ? "停止" : "解析";
    analyzeRun.classList.toggle("is-active", analyzeRunning);
    analyzeRun.disabled = !analyzeRunning && !analyzeReady;
    analyzeRun.title = analyzeRunning
      ? "ここまでの結果で打ち切ります"
      : analyzeReady
        ? "この局面をエンジンに解析させます"
        : blocked;
    // 押せない理由は**文字でも出す**（上の ⚠️）。解析中と、押せるときは何も出さない。
    analyzeHint.textContent = analyzeRunning ? "" : blocked;
    analyzeHint.hidden = analyzeHint.textContent === "";
  };

  // ⚠️ **枠は畳まない**（2026-08-11）。連続モードでは 1 手指すたびに
  // 「消す → 起こす → 結果が届く」を繰り返すので、そのたびに枠が伸び縮みすると
  // **盤ごと画面が上下に跳ねる**（駒を掴んでいる最中に動くのが一番困る）。
  // 高さは CSS(.analyze-engines の min-height / .analyze-lines の height)で
  // 確保してあるので、ここでは中身を空にするだけにする。
  const clearAnalyzeResult = () => {
    analyzedSfen = "";
    // 枠・選択・盤の矢印・勝率バーを空に戻す（中身と ⚠️ は `sidepaneengines.ts` の `clearResult`）。
    engines.clearResult();
    analyzeMeta.textContent = "";
    analyzeStatus.hidden = true;
    analyzeStatus.textContent = "";
  };

  // 考える秒数は**設定に持つ**（2026-08-15）。待ち時間を決める値なので、
  // **起動のたびに選び直させない**。⚠️ **連続解析の秒数は別**（`batchSecondsSaved`。2026-10-08）。
  // ⚠️ **連続モードのチェックとは扱いが違う**（あちらはその場かぎりの操作）。
  //
  // ⚠️ **設定ファイルには選択肢に無い値も入りうる**（手で書けば 15 でも通る）。
  // **今の値が一覧に無ければ足すこと** —— 足さないと `select.value` が空になり、
  // **選び直すまで画面が嘘をつく**（MultiPV と同じ話）。
  const showAnalyzeSeconds = (sec: number) => {
    const v = String(Math.max(0, sec));
    if (![...analyzeSeconds.options].some((o) => o.value === v)) {
      const opt = document.createElement("option");
      opt.value = v;
      opt.textContent = `${v}秒`;
      // 「無制限」（0）の手前に置く（**無制限は一番下**のままにする）。
      analyzeSeconds.insertBefore(opt, analyzeSeconds.options[analyzeSeconds.options.length - 1]);
    }
    analyzeSeconds.value = v;
  };

  analyzeSeconds.addEventListener("change", () => {
    void (async () => {
      try {
        onSettings(await SettingsService.SetAnalyzeSeconds(Number(analyzeSeconds.value) || 0));
      } catch (err) {
        analyzeStatus.textContent = String(err instanceof Error ? err.message : err);
        analyzeStatus.hidden = false;
      }
    })();
  });

  // 連続解析・途中の手の解析・自動で指し継ぐ（中身と ⚠️ は `sidepanerun.ts`）。
  const run = mountSidePaneRun({
    batchRun,
    analyzeMeta,
    analyzeSeconds,
    analyzeContinuous,
    engineCards,
    onState,
    onSettings,
    onBusy,
    setStatus,
    active: () => active,
    analyzeReady: () => analyzeReady,
    analyzeRunning: () => analyzeRunning,
    analyzeSeq: () => analyzeSeq,
    playing: () => playing(),
    startAnalyze: (seconds) => startAnalyze(seconds),
    revealSettled: () => moveListUI.revealSettled(),
    afterBackToTip: () => kifuFollow.runDeferred(),
  });
  const {
    runActive, batchBusy, syncBatchButton, finishRun, stopRun, stopMessage, cancelBatch,
    batchSecondsChoices, startSelfPlay,
  } = run;

  // エンジンと対局（2026-12-03。中身と ⚠️ は `sidepaneplay.ts`）。
  const play = mountSidePanePlay({
    analyzeStatus,
    analyzeMeta,
    engineCards,
    engineNames: engines.engineNames,
    onState,
    setStatus,
    active: () => active,
    studyLoaded: () => studyLoaded,
    studySfen: () => studySfen,
    analyzeRunning: () => analyzeRunning,
    analyzeSeq: () => analyzeSeq,
    runActive,
    startAnalyze: (seconds) => startAnalyze(seconds),
  });
  const { playing, playEngineTurn, playTick, playEngineMove } = play;

  // 走っているエンジンが残っているか。**1 つ終わっただけでは解析は終わらない。**
  const syncAnalyzeRunning = () => {
    analyzeRunning = [...engineCards.values()].some((c) => c.pending);
    if (!analyzeRunning) {
      analyzeMeta.textContent = "";
    }
    syncAnalyzeButton();
    // ⚠️ **全部終わってから次の手へ**（`sidepanerun.ts` の「連続解析」の ⚠️）。
    // ⚠️ **自分が起こした世代でなければ進まないこと**（2026-09-09）。別の窓が
    // 起こした解析の done で進むと、**まだ考えていない局面を置き去りにして
    // 手数ぶんが数秒で流れる。**
    // ⚠️ **どちらが走っているかで進め方が違う**（辿るのか、足して進むのか）。
    if (!analyzeRunning && runActive() && analyzeSeq === run.waitingSeq()) {
      run.step();
    }
    // ⚠️ **エンジンと対局しているなら、全部のエンジンが終わってから指す**（連続解析と同じ理由。
    // 1 つ終わっただけで指すと、残りのエンジンの結果が次の局面の裏で届く）。
    // ⚠️ **自分が対局のために起こした世代・その局面のときだけ**（待ったで局面が変わったら指さない）。
    if (
      !analyzeRunning && active && playEngineTurn() &&
      play.playSeq >= 0 && analyzeSeq === play.playSeq && studySfen === play.playSfen
    ) {
      void playEngineMove();
    }
  };

  // seconds を渡すと設定の「考える秒数」の代わりにそれを使う（**途中の手の解析だけ**）。
  const startAnalyze = async (seconds?: number) => {
    analyzeStatus.hidden = true;
    analyzeStatus.textContent = "";
    engineCards.clear();
    analyzeEnginesBox.replaceChildren();
    pushScores();
    analyzeMeta.textContent = "エンジンを起動しています…";
    reserveLines();
    try {
      // ⚠️ **候補手の本数は渡さない**（エンジンごとの設定を Go 側が読む）。
      const st = await AnalyzeService.Start(seconds ?? (Number(analyzeSeconds.value) || 0));
      analyzeSeq = st.seq;
      analyzedSfen = st.sfen;
      // 参加するエンジンは Go 側が決める（設定で「解析に使う」を付けたものと、対局の相手）。
      // **フロントで設定を読み直さないこと** —— 走っているのと違う顔ぶれが並ぶ。
      buildEngineCards(st.engines ?? []);
      analyzeRunning = engineCards.size > 0;
      analyzeMeta.textContent =
        engineCards.size > 1 ? `${engineCards.size} つのエンジンで解析しています` : "";
    } catch (err) {
      clearAnalyzeResult();
      analyzeStatus.textContent = `解析できません: ${String(err instanceof Error ? err.message : err)}`;
      analyzeStatus.hidden = false;
    } finally {
      syncAnalyzeButton();
    }
  };

  // 詰み探索（2026-09-12。中身と ⚠️ は `sidepanemate.ts`）。
  mountSidePaneMate({ mateRun, analyzeStatus, analyzeSeconds, engines });

  analyzeRun.addEventListener("click", () => {
    // ⚠️ **エンジンと対局していて、エンジンの手番なら**（2026-12-03）: 「停止」はそこまでの読みで指させる
    // （打ち切っても done は `bestmove` を持って来る）。止まっているなら考えさせ直す ——
    // 考える秒数で解析を起こすと、対局の世代ではないので**誰も指さなくなる**。
    if (active && playEngineTurn()) {
      if (analyzeRunning) {
        void AnalyzeService.Stop();
      } else {
        play.playSfen = "";
        playTick();
      }
      return;
    }
    // ⚠️ **「停止」は連続解析も止めること。** 止めたのに次の手が始まったら、
    // 止める手段が無い（連続モードで止めたら止まったままにするのと同じ話）。
    if (runActive()) {
      // ⚠️ **追いつきなら最新手へ戻る（解析はしない）**（`finishRun`）。
      // 戻るので、**今の途中の手で解析を起こし直さないこと**（すぐ打ち切ることになる）。
      const back = run.catchUp;
      finishRun(stopMessage(), false);
      if (back) {
        if (analyzeRunning) {
          void AnalyzeService.Stop();
        }
        return;
      }
    }
    if (analyzeRunning) {
      // **打ち切っても、そこまでの評価値は残る**（設計原則3）。捨てる操作ではない。
      //
      // ⚠️ **連続モードでもここで止まったままにすること。** 止めた局面は
      // 「解析済み」として記録されるので、勝手に起こし直さない
      // （止めた直後にまた起動したら、止める手段が無くなる）。
      void AnalyzeService.Stop();
      return;
    }
    void startAnalyze();
  });

  // 連続モードで自動解析を仕掛けた局面。
  //
  // ⚠️ **失敗しても覚えること。** 覚えないと、解析できない状態（エンジンが 1 つも
  // 選ばれていない等）で**局面が変わるたびに起動を試み続ける**。
  let autoAnalyzed = "";

  // autoAnalyze は連続モードのときに解析を仕掛ける。
  //
  // **手を進めるたびに評価値を出し直すのがこのタブの目的**なので、既定で入。
  // ⚠️ **エンジンの寿命は変わらない**（前の解析を止めてから起こし直すだけで、
  // 常駐にはしない。`AnalyzeService.Start` が前の解析を打ち切る）。
  const autoAnalyze = () => {
    // ⚠️ **使われていない面は手を出さない**（2026-09-08）。切り離すと
    // ドック側のペインは隠れたまま生きているので、**両方が起こし合う**。
    if (!active) {
      return;
    }
    // ⚠️ **連続解析の最中は手を出さない。** あちらが局面と解析の順番を握って
    // いるので、連続モードが横から起こすと**同じ局面を 2 回起こして片方が
    // 打ち切られる**（打ち切られたほうの done で次の手へ進んでしまう）。
    if (runActive()) {
      return;
    }
    // ⚠️ **エンジンと対局していて、エンジンの手番なら手を出さない**（対局の秒数で起こすのは `playTick`）。
    if (playEngineTurn()) {
      return;
    }
    if (!analyzeContinuous.checked || !analyzeReady || analyzeRunning) {
      return;
    }
    // 既に解析した局面と、仕掛けたばかりの局面は放っておく。
    if (!studySfen || studySfen === analyzedSfen || studySfen === autoAnalyzed) {
      return;
    }
    autoAnalyzed = studySfen;
    // ⚠️ **途中の手の解析を人が止めて最新手へ戻ったところ**（`backToTip`）。
    // 仕掛けたことにして見送る —— 止めた直後に起こし直すと止める手段が無くなる。
    if (run.holdAuto) {
      run.holdAuto = false;
      return;
    }
    void startAnalyze();
  };

  // 対局の相手として**だけ**解析に加わっているエンジン（「解析に使う」を外した登録。居なければ空）。
  let playGuest = "";

  // syncPlayGuest は**対局が始まった・終わったときに、解析の顔ぶれを合わせる**（2027-01-02）。
  // 顔ぶれは解析を起こすときに Go が決めるので、局面が同じままだと、始めても相手が出ず、
  // 終わっても相手が残る（考える秒数が無制限なら走り続ける）。
  // ⚠️ **局面が変わって結果を捨てたあと・`playTick` より前に呼ぶこと**（エンジンの手番は `playTick` が起こす）。
  // ⚠️ **持ち主だけ**。持ち主でないあいだの変化は `setActive` で拾う（だから記録も進めない）。
  const syncPlayGuest = () => {
    if (!active) {
      return;
    }
    const id = play.playEngineId();
    const guest = id !== "" && !engines.isRegular(id) ? id : "";
    if (guest === playGuest) {
      return;
    }
    const left = playGuest;
    playGuest = guest;
    if (playEngineTurn() || runActive()) {
      return;
    }
    // 結果が無い（局面が変わった・起こせなかった）なら、次に起こす解析から正しい顔ぶれになる。
    // ⚠️ **仕掛けた記録は捨てる** —— 「解析に使う」が 1 つも無くて起こせなかった局面でも、相手が加われば起こせる。
    if (!analyzedSfen) {
      autoAnalyzed = "";
      return;
    }
    const forPlay = play.playSeq >= 0 && analyzeSeq === play.playSeq;
    if (analyzeReady && (analyzeContinuous.checked || (analyzeRunning && !forPlay))) {
      // ⚠️ **`Stop` は呼ばない**（前の解析は `Start` が止める。後から届いた `Stop` は新しいほうを止める）。
      // 世代も捨てておく —— 残すと、対局の終わりを見た `playTick` が `Stop` を送る。
      analyzeSeq = -1;
      analyzeRunning = false;
      autoAnalyzed = studySfen;
      void startAnalyze();
      return;
    }
    // 起こし直さない（連続モードではない）。**対局の相手だった枠だけ外し、ほかの結果は残す。**
    if (left) {
      if (analyzeRunning) {
        void AnalyzeService.Stop();
      }
      engines.dropCard(left);
      syncAnalyzeRunning();
    }
  };

  analyzeContinuous.addEventListener("change", () => {
    // 入れた瞬間から効かせる。**仕掛け済みの記録は捨てる** ——
    // 前に失敗した局面でも、入れ直したなら試すのが期待どおり。
    autoAnalyzed = "";
    run.holdAuto = false;
    autoAnalyze();
  });

  // 届いたイベントの行き先は **seq（解析の世代）と engineId（どのエンジンか）の両方**で
  // 決まる。⚠️ **engineId を落とすと、複数エンジンの結果が 1 か所で上書きし合う。**
  const cardFor = (d: { seq: number; engineId: string }): EngineCard | undefined => {
    if (d.seq !== analyzeSeq) {
      return undefined; // 打ち切った解析の遅れてきた途中経過
    }
    return engineCards.get(d.engineId);
  };

  Events.On("analyze:info", (event: { data: AnalyzeProgress }) => {
    const card = cardFor(event.data);
    if (!card) {
      return;
    }
    showEngineName(card, event.data.engineName ?? "");
    showAnalyzeProgress(card, event.data.progress);
    // 評価値グラフは**間引いて**取り直す（点そのものは Go 側が既に持っている）。
  });
  Events.On("analyze:done", (event: { data: AnalyzeDone }) => {
    const card = cardFor(event.data);
    if (!card) {
      return;
    }
    card.pending = false;
    card.startupMs = event.data.startupMs ?? 0;
    card.reused = !!event.data.reused;
    card.bestmove = event.data.bestmove ?? "";
    showEngineName(card, event.data.engineName ?? "");
    showAnalyzeProgress(card, event.data.progress);
    // ⚠️ **考える時間を使い切る前に止められていたら、連続解析は進まずに止まる**
    // （2026-09-09）。打ち切られた解析も done を出す（設計原則3: そこまでの
    // 評価値は残る）ので、**これを見ないと「1 手ぶん終わった」と読んで次へ進み、
    // 手数ぶんが数秒で流れる。**
    // ⚠️ **黙って止めないこと** —— 何が起きたのか分からないと直しようがない。
    if (event.data.interrupted && runActive() && event.data.seq === run.waitingSeq()) {
      // ⚠️ **追いつきなら最新手へ戻る**（`finishRun`。途中の手に置いたままだと
      // 次の自動更新から付いていかなくなる）。
      finishRun(
        stopMessage() +
          ": 解析が考える時間を使い切る前に打ち切られました" +
          "（別の窓やタブで解析を起こしていないか確認してください）",
        false,
      );
    }
    // ⚠️ **1 つ終わっただけでは解析は終わらない**（他のエンジンはまだ読んでいる）。
    syncAnalyzeRunning();
    // **その手の点はこれで確定する**（打ち切ったときも done は来る。設計原則3）。
  });
  Events.On("analyze:failed", (event: { data: AnalyzeFailure }) => {
    const card = cardFor(event.data);
    if (!card) {
      return;
    }
    // ⚠️ **そのエンジンの失敗であって、解析全体の失敗ではない**（設計原則3）。
    // 他のエンジンの評価値は出るので、**表示を消さずにその行にだけ理由を出す。**
    card.pending = false;
    card.meta.textContent = "";
    card.error.textContent = `解析できません: ${event.data.error}`;
    card.error.hidden = false;
    syncAnalyzeRunning();
  });


  // 手順（棋譜）のツリービュー（2026-09-08 に `study.ts` から切り出した）。
  //
  // ⚠️ **盤とは別のモジュール。** 切り出したのは、**解析の列を別ウィンドウへ
  // 出せるようにするには、盤の無い窓でも手順が出せる必要がある**から。
  // ⚠️ **描き直しは `showStudy` の 1 か所から**（盤と手順が食い違わないように）。
  const moveListUI = mountMoveList({
    panel: studyMoves,
    // ⚠️ **盤も一緒に描き直すこと。** 手順を押すと局面が変わるので、
    // **手順だけ描き直すと盤が前の局面のまま残る。**
    onState,
    onError: (message) => setStatus(message),
    // 手順に出す「誰が言った手か」の色と名前。**折れ線と同じ色を引く**。
    engineOf,
  });

  // 棋譜の再読み込みと自動更新（2026-09-26。中身と ⚠️ は `sidepanekifufollow.ts`）。
  const kifuFollow = mountSidePaneKifuFollow({
    studyReload,
    kifuFollowBtn,
    studyMoveStatus,
    onState,
    setStatus,
    active: () => active,
    studyLoaded: () => studyLoaded,
    runActive,
    catchUp: () => run.catchUp,
    catchUpSeconds: run.catchUpSeconds,
    startCatchUp: run.startCatchUp,
    syncBatchButton,
    batchStep: run.batchStep,
  });

  // addLineToStudy は候補手の読み筋を**枝として**手順に足す（候補手の右クリック）。
  //
  // ⚠️ **足しても今見ている局面は動かない**（指すのではない）。走っている解析も
  // そのままなので、**候補を続けて足せる**。
  // engineId は**その読み筋を出したエンジン**（手順リストで色の丸になる）。
  const addLineToStudy = async (engineId: string, moves: string[]) => {
    try {
      const got = await StudyService.AddLine(engineId, moves);
      onState(got.state);
      // ⚠️ **足した読み筋はその場で畳む**（2026-08-18。以前は「分かれ道に
      // なったときだけ」だった）。読み筋は 15 手ぶら下がることがあるので、
      // **開いたまま積むと手順が読めない** —— 足した手 1 行 +「＋」にして、
      // **候補どうしを隣り合わせて比べられる形**にする。
      // ⚠️ **他の候補は畳み直さないこと**（開いて読んでいる最中に閉じる）。
      moveListUI.foldAdded(got.firstId);
      // ⚠️ **1 手も増えないことがある**（候補が本譜と同じ手順のとき）。
      // **それは失敗ではない**ので、そう分かる文言にする。
      studyMoveStatus.textContent = got.added > 0
        ? `${got.added}手を枝として足しました${got.note ? `（${got.note}）` : ""}`
        : "その読み筋は既に手順にあります";
      studyMoveStatus.classList.remove("is-error");
      studyMoveStatus.hidden = false;
    } catch (err) {
      studyMoveStatus.textContent =
        `手順に足せませんでした: ${String(err instanceof Error ? err.message : err)}`;
      studyMoveStatus.classList.add("is-error");
      studyMoveStatus.hidden = false;
    }
  };

  // ---- 外向き -------------------------------------------------------------
  return {
    secondsChoices: () => batchSecondsChoices(),
    render(next: StudyState | null) {
      const loaded = !!next?.loaded;
      studyLoaded = loaded;
      studySfen = next?.sfen ?? "";
      // 連続解析が進む範囲（手数と経路。中身と ⚠️ は `sidepanerun.ts` の `setPosition`）。
      run.setPosition(next);
      // 器ごと出し入れする（局面が無いときは分ける相手も居ない）。
      analyzeRow.hidden = !loaded;
      // ⚠️ **局面があるあいだは枠を出しっぱなしにする**（中身が空でも）。
      // 解析のたびに畳むと、連続モードでは**1 手ごとに盤が上下に跳ねる**。
      analyzeEnginesBox.hidden = !loaded;
      // ⚠️ **境目のバーも枠と一緒に出し入れすること**（分ける相手が居ないのに
      // 線だけ浮く）。
      analyzeSplit.hidden = !loaded;
      // ⚠️ **取り直せるかは Go 側が持っている**（URL から読んだときだけ埋まる）。
      // 入力タブの URL 欄を見ないこと —— あちらは打ち換えられる。
      const src = next?.sourceUrl ?? "";
      studyReload.hidden = !loaded || src === "";
      // 自動更新も同じ条件（取り直す先が無ければ追いようがない）。
      kifuFollowBtn.hidden = !loaded || src === "";
      kifuFollow.setOn(loaded && src !== "" && !!next?.kifuFollow);
      // ⚠️ **アイコンだけのボタンなので、title を空にしないこと**
      // （文字が無いぶん、何のボタンかはこれでしか読めない）。
      studyReload.title = src
        ? `棋譜を再読み込み: ${src} から取り直します（食い違ったところから先だけ` +
          `差し替え、それより前の解析結果はそのまま残ります）`
        : "棋譜を再読み込み";
      // ⚠️ **合法手が出せなくても局面は生きている**（設計原則3）。**理由は出すこと** ——
      // 何も出さないと「駒を押しても光らない」の理由が分からない。
      setStatus(next?.legalError ?? "");
      // エンジンとの対局（2026-12-03。中身は `sidepaneplay.ts` の `update`）。
      play.update(next, loaded);
      // 確定した局面でも警告は出うる（詰将棋のように「論理的におかしくても正しい」
      // 局面があるため）。変な評価値が出たときの手掛かりになる。
      fillWarnings(studyWarnings, next?.warnings ?? []);
      moveListUI.render(loaded ? next : null);
      comment.render(next);
      // ⚠️ **局面が変わったら解析の可否と結果を追随させる。**
      if (!loaded) {
        // 空に戻った。**仕掛けた記録も捨てる** —— 同じ局面をもう一度採ったときに、
        // 連続モードなのに解析が始まらない、ということが起きる。
        autoAnalyzed = "";
      }
      if (analyzedSfen && studySfen !== analyzedSfen) {
        // 採り直した・手を進めたので、前の評価値は今の盤の値ではなくなった。
        // ⚠️ **走っているなら止めること** —— 表示を消すだけだと、**もう誰も
        // 読まない局面のためにエンジンのプロセスが生き続ける。**
        //
        // ⚠️ **使われていない面からは止めないこと**（2026-09-09）。`Stop` は
        // **今走っているものを止める**（世代を選べない）ので、切り離して隠れた側が
        // 持っている「走っている」を鵜呑みにすると、**切り離した先の解析を
        // 打ち切る**。打ち切られた解析も `analyze:done` を出すため、
        // **向こうの連続解析はそれを 1 手ぶんと読んで次へ進む。**
        if (analyzeRunning && active) {
          void AnalyzeService.Stop();
        }
        clearAnalyzeResult();
        analyzeSeq = -1;
        analyzeRunning = false;
      }
      syncAnalyzeButton();
      // ⚠️ **`analyzeReady` を見るので、押せるかどうかを決めたあとに呼ぶこと。**
      syncBatchButton();
      // 対局が始まった・終わったなら、解析の顔ぶれを合わせる（⚠️ `playTick` より先に）。
      syncPlayGuest();
      // ⚠️ **`autoAnalyze` より先に**（エンジンの手番なら対局の秒数で起こす。あちらは手を出さない）。
      playTick();
      autoAnalyze();
      // 自動更新の入切・局面の有無が変わったかもしれない。
      kifuFollow.sync();
    },
    setEngines(
      engineList: EngineSettings[], colors: EngineColorOption[], seconds: number, batchSeconds: number,
    ) {
      engines.setEngines(engineList, colors);
      // 考える秒数。⚠️ **既定の解決は Go 側**（`Config.ThinkSeconds`）。
      showAnalyzeSeconds(seconds);
      // 連続解析の秒数（2026-10-08。中身は `sidepanerun.ts` の `setBatchSeconds`）。
      run.setBatchSeconds(batchSeconds);
      engines.paintEngineColors();
    },
    setStatus(message: string) {
      setStatus(message);
    },
    reveal() {
      // **解析タブに来たら（連続モードなら）そのまま解析を始める。**
      // まだ解析していない局面のときだけ動く（止めた解析を勝手に起こし直さない）。
      autoAnalyze();
    },
    setKifuFollowMinutes(minutes: number) {
      kifuFollow.setMinutes(minutes);
    },
    setTabShown(on: boolean) {
      // 中身と ⚠️ は `sidepanekifufollow.ts` の `setShown`（`reveal` に混ぜないこと）。
      kifuFollow.setShown(on);
    },
    release() {
      // ⚠️ **連続解析も止めること**（走ったままタブを離れると、見えないところで
      // 局面が動き続ける）。
      // ⚠️ **追いつきの途中なら最新手へ戻しておく**（解析はしない）。途中の手に
      // 置いたままだと、タブに戻ったときの自動更新が付いていかなくなる。
      void AnalyzeService.Stop();
      finishRun("", false);
    },
    cancelBatch() {
      // ⚠️ **持ち主でなければ頼むだけ**（`study:batch` と同じ理由）。幕の出口は
      // どの窓にもあるが、**止められるのは持っている窓だけ。**
      if (!active) {
        void Events.Emit("study:cancel", null);
        return;
      }
      cancelBatch();
    },
    stepping() {
      // ⚠️ **別の窓が回していても「走っている」**（十字キーを横取りさせない）。
      return batchBusy();
    },
    dropCurrent() {
      if (!showMoves || batchBusy()) {
        return;
      }
      moveListUI.dropCurrent();
    },
    setActive(on: boolean) {
      if (active === on) {
        return;
      }
      active = on;
      if (!on) {
        // ⚠️ **走っているものは止めること。** 使われなくなった面が
        // エンジンを掴んだままだと、切り離した先の解析と取り合う。
        stopRun("");
      }
      // ⚠️ **自動更新も持ち主だけが刻む**（両方が刻むと同じ URL を 2 倍叩く）。
      kifuFollow.sync();
      // 引き継いだ「走っているか」を捨てて描き直す（`sidepanerun.ts` の `resetRemoteBusy`）。
      run.resetRemoteBusy();
      // 持ち主でないあいだに対局が始まった・終わったぶんの顔ぶれを合わせる。
      syncPlayGuest();
      // ⚠️ **対局も持ち主が回す**（持ち主になった瞬間がエンジンの手番なら考えさせる）。
      playTick();
    },
    setParts(parts: { analyze: boolean; moves: boolean }) {
      showAnalyze = parts.analyze;
      showMoves = parts.moves;
      applyParts();
    },
    setWinRateEngine(id: string) {
      engines.setWinRateEngine(id);
    },
    setShowComment(on: boolean) {
      comment.setShown(on);
    },
  };
}
