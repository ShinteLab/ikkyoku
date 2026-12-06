// 連続解析・途中の手の解析（棋譜の自動更新の追いつき）・自動で指し継ぐ
// （2026-12-06 に `sidepane.ts` から切り出した）。
//
// ⚠️ **3 つは同じ骨格を共有している**（1 局面ずつ順に・全部のエンジンが終わってから次へ・幕を被せる・
// 世代を見て進む）。状態（`batchLast` / `runStepping` / `batchSeq` / `catchUp` / `selfEngine` …）も
// 出口（`stopRun`）も 1 つなので、**ここで割らないこと**（割ると畳み忘れが出る）。
// ⚠️ **解析そのもの（世代・走っているか・起こす）の持ち主は `sidepane.ts`**。ここは getter で読み、
// `startAnalyze` で起こすだけ。全部のエンジンが終わったら `sidepane.ts` の `syncAnalyzeRunning` が `step` を呼ぶ。
// ⚠️ **受け渡しは `SidePaneRunOptions` / `SidePaneRunHandle` だけ**（`sidepane.ts` が組む）。
import { Events } from "@wailsio/runtime";

import {
  AnalyzeService,
  SettingsService,
  StudyService,
} from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { AppSettings, StudyState } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import { openPopupBelow } from "./popup";
import type { EngineCard } from "./sidepaneengines";

export interface SidePaneRunOptions {
  // batchRun は手順の見出しの行の「x手目から解析」/「停止」のボタン（`#analyze-batch-run`）。
  batchRun: HTMLButtonElement;
  // analyzeMeta は解析の行の右の 1 行（どこまで進んだか・止めた理由）。
  analyzeMeta: HTMLElement;
  // analyzeSeconds は「考える秒数」の欄（自動で指し継ぐ秒数と、連続解析の秒数の選択肢の元）。
  analyzeSeconds: HTMLSelectElement;
  // analyzeContinuous は解析の行の「連続」（連続モード。切ってあれば追いつかない）。
  analyzeContinuous: HTMLInputElement;
  // engineCards はエンジンごとの枠（`sidepaneengines.ts` と同じ Map）。
  engineCards: Map<string, EngineCard>;
  // onState / onSettings / onBusy は `SidePaneOptions` のもの。
  onState(state: StudyState): void;
  onSettings(settings: AppSettings): void;
  onBusy(on: boolean, note: string): void;
  // setStatus は手順の下の 1 行。
  setStatus(message: string, error?: boolean): void;
  // active はこの面が連続解析と自動解析の持ち主か（`SidePaneHandle.setActive`）。
  active(): boolean;
  // analyzeReady / analyzeRunning / analyzeSeq は解析の状態（持ち主は `sidepane.ts`）。
  analyzeReady(): boolean;
  analyzeRunning(): boolean;
  analyzeSeq(): number;
  // playing はエンジンと対局しているか（`sidepaneplay.ts`。対局中は始めない）。
  playing(): boolean;
  // startAnalyze は解析を起こす（seconds を渡すと「考える秒数」の代わりにそれを使う）。
  startAnalyze(seconds?: number): Promise<void>;
  // revealSettled は手順のリストの一番下を見せる（`MoveListHandle.revealSettled`）。
  revealSettled(): void;
  // afterBackToTip は追いつきのあと最新手へ戻ったとき（`sidepanekifufollow.ts` の `runDeferred`）。
  afterBackToTip(): void;
}

export interface SidePaneRunHandle {
  // runActive は連続解析か自動で指し継ぐのどちらかが走っているか。
  runActive(): boolean;
  // batchBusy はボタンの見た目に使う「走っているか」（持ち主でなければ `study:busy` の写し）。
  batchBusy(): boolean;
  // catchUp は今走っている連続解析が追いつきか。
  readonly catchUp: boolean;
  // catchUpSeconds は途中の手に使う秒数。
  readonly catchUpSeconds: number;
  // holdAuto は最新手へ戻ったときの自動解析を 1 回だけ見送るか（`sidepane.ts` の `autoAnalyze` が読んで倒す）。
  holdAuto: boolean;
  // waitingSeq は連続解析（と自動で指し継ぐ）が結果を待っている解析の世代（`batchSeq`）。
  waitingSeq(): number;
  // step は全部のエンジンが終わったあと次へ進める（辿るのか、足して進むのか）。
  step(): void;
  syncBatchButton(): void;
  batchStep(): Promise<void>;
  startCatchUp(got: { added: number; followed: boolean; state: StudyState }): number;
  stopRun(message: string): void;
  finishRun(message: string, analyzeTip: boolean): void;
  stopMessage(): string;
  cancelBatch(): void;
  batchSecondsChoices(): number[];
  startSelfPlay(engineId: string, move: string): void;
  // setPosition は今の局面の手数と経路を写す（`SidePaneHandle.render` の頭で呼ぶ）。
  setPosition(next: StudyState | null): void;
  // setBatchSeconds は連続解析の秒数（設定から。`SidePaneHandle.setEngines`）。
  setBatchSeconds(batchSeconds: number): void;
  // resetRemoteBusy は持ち主が変わったとき、引き継いだ「走っているか」を捨てて描き直す。
  resetRemoteBusy(): void;
}

export function mountSidePaneRun(opts: SidePaneRunOptions): SidePaneRunHandle {
  const {
    batchRun, analyzeMeta, analyzeSeconds, analyzeContinuous, engineCards,
    onState, onSettings, onBusy, setStatus,
    active, analyzeReady, analyzeRunning, analyzeSeq, playing, startAnalyze,
    revealSettled, afterBackToTip,
  } = opts;

  // 持ち主の側で連続解析が走っているか（**持ち主でないときだけ見る**）。
  //
  // ⚠️ **手順の窓にも連続解析のボタンがある**ので、走っているかどうかが分からないと
  // **「停止」に変わらないし、押しても二重に起こすことになる。** 状態は
  // `study:busy` で届く（幕と同じ知らせ）。
  // ⚠️ **ここで数えないこと**（持っているのは持ち主だけ。2 か所で数えると食い違う）。
  let remoteBusy = false;

  // ---- 連続解析（旧「全て解析」。2026-08-12）-------------------------------
  //
  // **今見ている局面から最後の手までを、順にまとめて解析する。** 中身は
  // 「手順リストを 1 つずつ押しては、考える秒数だけ待つ」の繰り返しで、
  // **押す操作を人がやらなくてよくなるだけ**。棋譜を読み込んだ直後に一度かけると、
  // 評価値グラフが全部埋まる。
  //
  // ⚠️ **ボタンは手順の見出しの行にある**（解析の行ではない）。**解析する対象が
  // 「今の局面」ではなく「そこに書いてある手順」**なので、「1手戻す」と同じ高さに
  // 置いて、位置で対象を示している。
  //
  // ⚠️ **範囲は指定しない**（2026-08-12 に手数の欄を外した）。**今見ている局面から
  // 最後の手まで**を順に解析する。始点を決めるのは手順リストや評価値グラフを押す操作で、
  // **「どこから始めるか」は「今どこを見ているか」で既に決まっている** ——
  // 同じことを数字でもう一度言わせない（2 か所に持つと食い違う）。
  //
  // ⚠️ **解析の行の「連続」（連続モード。`analyzeContinuous`）とは別物。**
  // あちらは「手を進めるたびに今の局面を解析し直す」で、**局面を動かすのは人**。
  // こちらは**局面を動かすほうも自分でやる**（`GoTo` を順に押していく）。
  // 名前が似ているので、片方を直すときにもう片方と混同しないこと。
  //
  // ⚠️ **並べて走らせない。** 1 局面ずつ順に解析する —— エンジンのプロセスは
  // 1 回の解析のあいだだけ生きる作りなので、まとめて起こすと**手数ぶんの
  // プロセスが同時に立つ**（`USI_Hash` は GB 級になりうる）。
  //
  // ⚠️ **進めるのは「全部のエンジンが終わったら」**（`syncAnalyzeRunning`）。
  // 1 つ終わっただけで次へ行くと、残りのエンジンの結果が次の局面の裏で届く。
  //
  // **ここが順番を決めているだけで、評価値の記録は普段と同じ経路**（Go 側の
  // `recordEval`）。⚠️ **連続解析だけの特別な記録の道を作らないこと。**

  // 解析する最後の手数。**-1 なら走っていない。**
  let batchLast = -1;
  // 次に解析する手数。
  let batchNext = -1;
  // 次へ進んでいる最中か（done はエンジンの数だけ届くので、二重に進めない）。
  let runStepping = false;
  // 連続解析が結果を待っている解析の世代（`analyzeSeq` の写し）。
  //
  // ⚠️ **自分が起こした世代の done でだけ次へ進むこと**（2026-09-09）。
  // 世代を見ないと、**別の窓が起こした解析の done**でも進んでしまう。
  let batchSeq = -1;
  // 結果が返ってこないのを見切るタイマー。
  //
  // ⚠️ **これが無いと黙って止まる。** done が 1 通でも迷子になると
  // （世代が入れ替わった・エンジンが応えない）**幕が出たまま何も起きなくなり、
  // 止める以外にできることが無くなる。**
  let runWatch = 0;
  // 今の経路の節点 id（`StudyState.line`）。**連続解析が次に進む先はここから取る。**
  //
  // ⚠️ **手数から `GoTo` の引数を作らないこと** —— 枝が入ってからは
  // 「手数 → 局面」が一意に決まらない。
  let studyLine: number[] = [];
  // 今見ている局面の棋譜の手数（`StudyState` 由来）。
  //
  // ⚠️ **`studyPly` は根からの手数**（＝`studyLine` の添字）で、`studyFirst` を
  // 足すと棋譜の手数になる。**連続解析の始点はこれ** —— カーソル位置がそのまま始点。
  // ⚠️ **`GoTo` に渡すのは手数ではなく `studyLine[ply]`**（節点の id）。
  let studyFirst = 0;
  let studyMoveCount = 0;
  let studyPly = 0;
  // 本譜の先端の節点 id（`StudyState.mainTip`）。**追いついたあとに戻る先。**
  // ⚠️ **フロントで本譜の先端を探さないこと**（判断は Go 側の 1 か所）。
  let studyMainTip = 0;

  const batchActive = () => batchLast >= 0;

  // ---- 途中の手の解析（棋譜の自動更新。2026-10-02）---------------------------
  //
  // **自動更新で最新手へ付いていったとき、一度に何手も来ていたら、途中の手も
  // 順に解析してから最新手へ戻る。** 間隔は分単位なので、そのあいだに 2 手 3 手
  // 進むのは普通にあり、付いていくだけだと**途中の手の評価値が抜けたまま**になる。
  //
  // ⚠️ **中身は連続解析そのもの**（`batchStep` が範囲を辿る）。違うのは
  // **秒数が設定に依らず `catchUpSeconds`**・**終わったら最新手へ戻る**の 2 つだけ。
  // 連続解析だけの特別な記録の道を作らないのと同じで、**追いつき専用の道を作らない。**
  //
  // ⚠️ **最新手そのものは連続モードの自動解析に任せる**（設定の秒数のまま。
  // 「無制限」で見続ける使い方を変えない）。途中の手を先に、最新手を最後に。
  // ⚠️ **付いていかなかったとき（先端を見ていなかった）は解析しない** ——
  // 戻って読んでいる最中に盤を動かすことになる。
  // ⚠️ **連続モードが切ってあれば解析しない**（最新手も解析されない設定なので）。

  // 途中の手に使う秒数（2026-10-02 のユーザー指定）。⚠️ **「考える秒数」の設定に
  // 依らない** —— 設定は最新手を見るためのもので、「無制限」のこともある。
  const catchUpSeconds = 5;
  // 今走っている連続解析が追いつきか（**畳むのは `stopRun` だけ**）。
  let catchUp = false;
  // 最新手へ戻ったときの自動解析を 1 回だけ見送る（追いつきを人が止めたとき）。
  // ⚠️ **止めた直後に最新手で起こし直さないこと** —— 止める手段が無くなる。
  let holdAuto = false;

  // runSeconds は今走っているものが 1 手に使う秒数（解析に渡す・残り時間と見切りの計算用）。
  const runSeconds = () => (catchUp ? catchUpSeconds : batchRunSeconds);

  // ---- 自動で指し継ぐ（2026-09-14）------------------------------------------
  //
  // **候補手の右クリックの「手順を指す」から始まり、止めるまでエンジンの最善手を
  // 1 手ずつ指し続ける。** 連続解析と骨格は同じ（**1 局面ずつ順に・全部のエンジンが
  // 終わってから次へ・幕を被せる・世代を見て進む**）で、**違うのは辿る先だけ**:
  //
  //     連続解析     既にある手順を `GoTo` で辿る（**手は増えない**）
  //     指し継ぐ     そのとき出た最善手を `PlayLine` で足して進む（**手が増える**）
  //
  // ⚠️ **同時には走らない**（`runActive`）。どちらも局面を動かすので、並べると
  // **2 つが同じ局面を取り合う**（連続モードを止めてあるのと同じ理由）。
  //
  // ⚠️ **指すエンジンは右クリックしたカードのエンジン**（選ばせる欄は作らない）。
  // **押した場所がそのまま「誰に指させるか」**なので、聞くまでもない。
  // 他のエンジンは今までどおり並走して評価値を出す（**合成はしない**）。
  //
  // ⚠️ **1 手目は選んだ候補の手そのもの**（rank は問わない）。**次善手を選んで
  // 「その先どう転ぶか」を辿れること**がこの機能の眼目で、2 手目から先が
  // 最善手なのはそのため（1 手目まで最善手だと、ただの自己対局になる）。

  // 指し継がせているエンジンの登録 ID（**空なら走っていない**）。
  let selfEngine = "";
  // これまで自動で指した手数（幕に出す。**1 手目かどうかの判断も兼ねる**）。
  let selfPlayed = 0;
  // 同じ局面が何回現れたか（**千日手で止めるため**）。
  //
  // ⚠️ **これが無いと終わらない。** 同じエンジンが両方の手番を指すので、
  // **千日手の局面に入ると同じ手を延々と繰り返す**（止めるまで CPU を食い続け、
  // 手順だけが伸びる）。連続解析には終わり（手順の最後）があるが、こちらには無い。
  const selfSeen = new Map<string, number>();

  const selfActive = () => selfEngine !== "";
  // runActive は**どちらかが走っているか**（幕・停止・十字キーの横取りは共通）。
  const runActive = () => batchActive() || selfActive();

  // batchBusy は**ボタンの見た目に使う「走っているか」**。
  //
  // ⚠️ **持ち主でなければ、走っているのは自分ではない**（`study:busy` で届く）。
  // これを見ないと、手順だけの窓のボタンが「連続解析」のまま押せてしまい、
  // **持ち主に二重に頼む**ことになる。
  const batchBusy = () => (active() ? runActive() : remoteBusy);

  const syncBatchButton = () => {
    // ⚠️ **幕の出し入れはここ 1 か所**（走っているかの判定が 2 か所に散ると、
    // 幕だけ残って何も触れなくなる）。
    // ⚠️ **幕そのものは呼び出し側が持つ**（2026-09-08）——**盤も塞ぐ必要がある**
    // ので、切り離した窓の中だけに被せても足りない。
    //
    // ⚠️ **変わったときだけ知らせること**（2026-09-09 に踏んだ）。ここは
    // **局面が変わるたび・設定が届くたびに通る**ので、毎回配ると
    // **窓をまたぐ知らせ（`study:busy`）が連続解析の最中に何度も飛び**、
    // 向こうの幕が瞬く。**幕は連続解析の状態であって、描き直しの結果ではない。**
    // ⚠️ **出ているあいだは触らないこと。** 文言は `showBatchProgress` が
    // 1 秒ごとに入れているので、ここから配り直すと**残り時間が消えて戻る。**
    if (runActive() !== busyShown) {
      showBusy(runActive(), selfActive() ? "自動で指しています…" : runLabel());
    }
    // ⚠️ **どこから始まるかをボタン自身に出す**（2026-08-15。以前は「連続解析」の
    // 一言で、始点はツールチップにしか無かった）。始点は**今どこを見ているか**で
    // 決まるので、**押す前に読めないと押せない**（範囲の欄を置かない代わりの表示）。
    //
    // **秒数も出す**（「3秒毎2手目から解析」）。出すのは**連続解析の秒数**（前に選んだ値。
    // 押すとダイアログで選び直せる。2026-10-08 に「考える秒数」から分けた）。
    // ⚠️ **設定が届く前は書かない**（0 秒と書かないこと）。
    batchRun.textContent = batchBusy()
      ? "停止"
      : `${batchSecondsLabel()}${batchFrom()}手目から解析`;
    batchRun.classList.toggle("is-active", batchBusy());
    // 走っている最中は止められる。走っていないときは、解析できる局面なら押せる。
    // ⚠️ **手が 1 つも無くても押せてよい**（根の局面だけを解析するのは正当）。
    // ⚠️ **「考える秒数」が無制限でも押せること**（2026-10-08。秒数はダイアログで選ぶ）。
    // ⚠️ **エンジンと対局しているあいだは始められない**（2026-12-03。どちらも局面を動かす）。
    batchRun.disabled = !batchBusy() && (!analyzeReady() || playing());
    // ⚠️ **持ち主でない窓では「連続解析」の言い方になる**（走っているのが
    // どちらかは `study:busy` では届かない）。**幕の文言が本当のことを言っている**
    // ので、ここは押せば止まることが読めれば足りる。
    batchRun.title = batchBusy()
      ? (selfActive()
        ? "自動で指すのを止めます（そこまでの手順と評価値は残ります）"
        : "連続解析を止めます（そこまでの評価値は残ります）")
      : batchRangeText();
  };

  // batchFrom は連続解析が**最初に考えさせる手**の手数。
  //
  // ⚠️ **今見ている手の「次の手」**（＝ +1）。解析は「この局面で次に何を指すか」を
  // 出すものなので、**1 手目を見ているなら答えは 2 手目**になる。
  // `position/AGENTS.md` の「手数と手番は互いを縛る」と同じ話で、
  // **「次は x 手目」と書けば、どちらの数え方かを聞くまでもなく決まる。**
  //
  // ⚠️ **手順リストのチップや幕の進み具合とは 1 つずれる**（あちらは
  // **指した手**の番号で、リストの位置と一致していないと辿れない）。
  // **どちらも正しい** —— ボタンは「何を考えさせるか」、リストは「どこに居るか」。
  const batchFrom = () => studyFirst + studyPly + 1;
  // batchTo は最後に考えさせる手の手数（同じ数え方）。
  const batchTo = () => studyFirst + studyMoveCount + 1;

  // batchCount は連続解析が考えさせる局面の数（始点から手順の最後まで）。
  const batchCount = () => batchTo() - batchFrom() + 1;

  // 連続解析の 1 手の秒数（2026-10-08）。**「考える秒数」とは別に持つ** ——
  // あちらは 1 局面を見続けるための値で「無制限」のことが多く、それを使っていた頃は
  // 連続解析を押す前に毎回秒数を選び直すことになっていた。
  // ⚠️ **既定の解決は Go 側**（`Config.BatchThinkSeconds`）。**0 は設定が届く前**。
  let batchSecondsSaved = 0;
  // 今走っている連続解析の秒数（**押したときにダイアログで選んだ値**）。
  // ⚠️ **走っている途中で設定が変わっても動かさない**（残り時間の見積もりがずれる）。
  let batchRunSeconds = 0;
  const batchSecondsLabel = () => (batchSecondsSaved > 0 ? `${batchSecondsSaved}秒毎` : "");

  // thinkSeconds は「考える秒数」（**0 は無制限**）。自動で指し継ぐのはこちらを使う。
  const thinkSeconds = () => Math.max(0, Number(analyzeSeconds.value) || 0);

  const batchRangeText = () => {
    const per = batchSecondsSaved > 0 ? `1 手あたり ${batchSecondsSaved} 秒。` : "";
    return (
      per +
      (batchFrom() === batchTo()
        ? `${batchFrom()}手目を考えさせます（手順の最後に居ます）`
        : `${batchFrom()}手目から${batchTo()}手目まで、1 手ずつ順に考えさせます` +
          `（今見ている局面から手順の最後まで）` +
          (batchSecondsSaved > 0
            ? `。全部で ${durationText(batchCount() * batchSecondsSaved)}ほど`
            : ""))
    );
  };

  // batchSecondsChoices はダイアログに並べる秒数（**「考える秒数」の欄の選択肢から無制限を除いたもの**）。
  //
  // ⚠️ **一覧を 2 つ持たないこと** —— 欄の選択肢を写すので、刻みを変えるときは欄だけ直せばよい。
  // ⚠️ **前に選んだ値が一覧に無ければ足す**（設定ファイルを手で書けば 15 でも入る）。
  const batchSecondsChoices = (): number[] => {
    const set = new Set(
      [...analyzeSeconds.options].map((o) => Number(o.value) || 0).filter((v) => v > 0),
    );
    if (batchSecondsSaved > 0) {
      set.add(batchSecondsSaved);
    }
    return [...set].sort((a, b) => a - b);
  };

  // askBatchSeconds は連続解析の秒数を選ばせ、**選んだらその秒数で始める**（2026-10-08）。
  //
  // 各行に**その秒数で全部にかかる時間の目安**を添える（手数 × 秒数。`batchEndAt` と同じ掛け算で、
  // エンジンの起動や局面の移動のぶんは入っていない —— だから「約」）。
  // ⚠️ **選んだ秒数は保存する**（次に押したときの初期値。ボタンの「3秒毎」もこれ）。
  // ⚠️ **選ばずに閉じたら始めない**（`openPopup` の約束）。
  // ⚠️ **出す場所はボタンの真下（収まらなければ真上）**（`openPopupBelow`。2026-10-10）。
  const askBatchSeconds = () => {
    const n = batchCount();
    const choices = batchSecondsChoices();
    const now = choices.indexOf(batchSecondsSaved);
    openPopupBelow(batchRun, {
      label: "連続解析の秒数",
      title: n <= 1
        ? `${batchFrom()}手目を解析`
        : `${batchFrom()}〜${batchTo()}手目（${n}手）を連続解析`,
      items: choices.map((sec) => ({
        label: `${sec}秒`,
        note: `約${durationText(n * sec)}`,
        checked: sec === batchSecondsSaved,
        onPick: () => pickBatchSeconds(sec),
      })),
      focus: now >= 0 ? now : 0,
    });
  };

  const pickBatchSeconds = (sec: number) => {
    batchSecondsSaved = sec;
    void (async () => {
      try {
        onSettings(await SettingsService.SetBatchSeconds(sec));
      } catch (err) {
        // ⚠️ **保存に失敗しても連続解析は始める**（設計原則3。次に押したときの初期値が戻るだけ）。
        setStatus(
          `連続解析の秒数を保存できませんでした: ${String(err instanceof Error ? err.message : err)}`,
          true,
        );
      }
    })();
    // ⚠️ **持ち主でなければ頼むだけ**（下の `study:batch`。秒数も一緒に渡す）。
    if (!active()) {
      void Events.Emit("study:batch", { seconds: sec });
      return;
    }
    startBatch(sec);
  };

  // durationText は秒数を「3分20秒」の形にする。**0 なら空。**
  const durationText = (sec: number) => {
    const n = Math.max(0, Math.ceil(sec));
    if (n < 60) {
      return `${n}秒`;
    }
    const m = Math.floor(n / 60);
    const s = n % 60;
    return s === 0 ? `${m}分` : `${m}分${s}秒`;
  };

  // 連続解析の残り時間（**単純な掛け算**）。
  //
  // ⚠️ **これは目安であって予測ではない。** 掛けているのは「残りの手数 × 1 手の秒数」
  // だけで、**エンジンの起動・局面の移動・解析の後始末は入っていない**ので、
  // 実際は少し長くかかる。⚠️ **だから「約」を外さないこと。**
  //
  // ⚠️ **1 手ごとに引き直す**（`batchEndAt` を毎手入れ替える）。通しで 1 回だけ
  // 計算すると、上のぶんの遅れが積もって**最後は大きく外れる**。
  let batchEndAt = 0;
  let batchTick = 0;

  // 幕に出す「今どこまで来たか」。⚠️ **手数は指した手の番号**（手順リストと
  // 揃える。ボタンの「x手目から」とは 1 つずれるが、あちらは考えさせる手の番号）。
  // 幕を出しているか。**同じ値は配らない**（上の ⚠️）。
  let busyShown = false;

  // showBusy は幕の出し入れと文言を知らせる。
  //
  // ⚠️ **出し入れの判断はここには無い**（呼ぶ側が持つ）。ここは
  // **「今出ているか」を控える**だけ —— それが無いと、描き直しのたびに
  // 同じ値を配ってしまう。
  const showBusy = (on: boolean, note: string) => {
    busyShown = on;
    onBusy(on, note);
  };

  // runLabel は幕の見出し（**追いつきは連続解析と言わない** —— 人が押していない）。
  const runLabel = () => (catchUp ? "途中の手を解析中…" : "連続解析中…");

  const showBatchProgress = (n: number) => {
    const left = batchEndAt > 0 ? (batchEndAt - Date.now()) / 1000 : 0;
    // ⚠️ **見積もりを過ぎても「終わった」と書かないこと**（まだ走っている）。
    const rest = left > 0 ? `／残り約 ${durationText(left)}` : "／まもなく終わります";
    showBusy(true, `${runLabel()} ${n} / ${batchLast}手目${rest}`);
  };

  // startBatchTick は残り時間を 1 秒ごとに描き直す。
  //
  // ⚠️ **止めるときは必ず消すこと**（`stopRun`）。残すと、幕を畳んだあとも
  // 動き続けて**存在しない要素を書き換える**。
  const startBatchTick = (n: number) => {
    stopBatchTick();
    showBatchProgress(n);
    batchTick = window.setInterval(() => showBatchProgress(n), 1000);
  };

  const stopBatchTick = () => {
    if (batchTick) {
      window.clearInterval(batchTick);
      batchTick = 0;
    }
  };

  // startRunWatch は「1 手ぶんの結果が返ってこない」を見切る。
  //
  // ⚠️ **頼んだ秒数より十分長く取ること** —— エンジンの起動（評価関数の読み込み）は
  // 数秒かかることがあり、**そこで見切ると起動の遅いエンジンでは 1 手も進まない。**
  const startRunWatch = () => {
    stopRunWatch();
    const limit = (runSeconds() * 2 + 30) * 1000;
    runWatch = window.setTimeout(() => {
      if (!runActive()) {
        return;
      }
      void AnalyzeService.Stop();
      finishRun(
        stopMessage() +
          ": 1 手ぶんの結果が返ってきません（エンジンが応えていないか、解析が別のものに入れ替わっています）",
        false,
      );
    }, limit);
  };

  const stopRunWatch = () => {
    if (runWatch) {
      window.clearTimeout(runWatch);
      runWatch = 0;
    }
  };

  // stopRun は走っているもの（連続解析／自動で指し継ぐ）をやめる。**そこまでの評価値は残る**（設計原則3）。
  const stopRun = (message: string) => {
    batchLast = -1;
    batchNext = -1;
    // ⚠️ **自動で指すほうもここで畳むこと**（出口は 1 か所）。別に持つと、
    // **幕だけ消えて指し続ける**（止める手段が画面から無くなる）。
    selfEngine = "";
    selfPlayed = 0;
    selfSeen.clear();
    // ⚠️ **追いつきの印もここで畳むこと**（残すと、次に人が押した連続解析が
    // 5 秒で回って最新手へ飛ぶ）。
    catchUp = false;
    runStepping = false;
    batchSeq = -1;
    // ⚠️ **見切りのタイマーも消すこと**（残すと、止めたあとに幕の文言だけ
    // 書き換わる）。
    stopRunWatch();
    // ⚠️ **残り時間の更新を止めること**（残すと、幕を畳んだあとも動き続ける）。
    stopBatchTick();
    batchEndAt = 0;
    syncBatchButton();
    if (message) {
      analyzeMeta.textContent = message;
    }
  };

  // backToTip は追いつきのあと**最新手（本譜の先端）へ戻る**。
  //
  // analyze が偽なら、戻った局面の自動解析（連続モード）を 1 回見送る
  // （人が止めたとき・解析が起こせなかったとき）。
  // ⚠️ **戻ること自体はやめない** —— 途中の手に置いたままだと「先端を見ていない」
  // ことになり、**次の自動更新から付いていかなくなる。**
  const backToTip = async (analyze: boolean) => {
    holdAuto = !analyze;
    try {
      onState(await StudyService.GoTo(studyMainTip));
    } catch (err) {
      setStatus(`最新手へ戻れませんでした: ${String(err instanceof Error ? err.message : err)}`, true);
    } finally {
      holdAuto = false;
    }
    // ⚠️ **追いつきのあいだに見送った自動更新をここで 1 回やる**（`followTick`）。
    // 最新手に居る今なら、そのあいだに来た手にも付いていける。
    // ⚠️ **刻んでいないなら（タブを離れた等）やらない** —— 付いていった先で
    // 見ていないタブのためにエンジンが起きる。刻み直すときに 1 回取り直すので取りこぼさない。
    // 中身は `sidepanekifufollow.ts` の `runDeferred`。
    afterBackToTip();
  };

  // finishRun は走っているものを畳み、**追いつきだったなら最新手へ戻る**。
  // analyzeTip は戻った最新手を連続モードで解析させるか（**最後まで辿れたときだけ真**）。
  const finishRun = (message: string, analyzeTip: boolean) => {
    const back = catchUp;
    stopRun(message);
    if (back) {
      void backToTip(analyzeTip);
    }
  };

  // batchStep は次の手へ進めて解析を仕掛ける。
  const batchStep = async () => {
    if (runStepping || !batchActive()) {
      return;
    }
    runStepping = true;
    try {
      if (batchNext > batchLast) {
        // ⚠️ **追いつきは黙って最新手へ戻る**（来たことは自動更新の 1 行が既に言っている。
        // ここで書いても、最新手の解析の「起動しています…」がすぐ上書きする）。
        const done = !catchUp;
        finishRun(catchUp ? "" : `連続解析: ${batchLast}手目まで終わりました`, true);
        // ⚠️ **最後の手（と「投了」の行）を見せて終わる**（2026-11-20）。終わった瞬間に上の行が
        // 変わって器が縮むので、落ち着いてから一番下へ。追いつきは最新手へ戻る側が描き直す。
        if (done) {
          revealSettled();
        }
        return;
      }
      const n = batchNext;
      batchNext++;
      // ⚠️ **手順リストを押すのと同じ経路**（`GoTo`。手順は消さない）。
      // 「解析のために局面を動かす」専用の道を作らないこと。
      // ⚠️ **渡すのは節点の id**（今の経路の ply 番目）。手数ではない。
      const id = studyLine[n - studyFirst];
      if (id === undefined) {
        finishRun(catchUp ? "" : "連続解析: 手順の終わりまで来ました", true);
        return;
      }
      onState(await StudyService.GoTo(id));
      // ⚠️ **`showStudy` の中の自動解析（連続モード）には任せない。**
      // あちらは「まだ解析していない局面なら」という条件で動くので、
      // **連続モードが切ってあると 1 手目で止まる。**
      // ⚠️ **追いつきは設定に依らず `catchUpSeconds`**（途中の手の秒数はユーザー指定）。
      // ⚠️ **秒数は走っているものの秒数**（追いつきは `catchUpSeconds`、連続解析はダイアログで選んだ値）。
      // 「考える秒数」を使わないこと —— 無制限だと 1 手目で考え続ける。
      await startAnalyze(runSeconds());
      // ⚠️ **待つ世代を控えること。** これと違う世代の done では進まない。
      batchSeq = analyzeSeq();
      startRunWatch();
      analyzeMeta.textContent = catchUp
        ? `途中の手を解析しています: ${n}〜${batchLast}手目のうち ${n}手目（${catchUpSeconds}秒ずつ）`
        : `連続解析: ${n}〜${batchLast}手目のうち ${n}手目`;
      // ⚠️ **幕にも出すこと。** 下の行は幕越しで読みにくいので、
      // **どこまで進んだか**が分からないと、止めるかどうかを判断できない。
      //
      // 残り時間は**この手を含めた残り手数 × 1 手の秒数**（単純な掛け算）。
      // ⚠️ **1 手ごとに引き直す** —— 通しで 1 回だけ計算すると、起動や移動のぶんの
      // 遅れが積もって最後は大きく外れる。
      batchEndAt = Date.now() + (batchLast - n + 1) * runSeconds() * 1000;
      startBatchTick(n);
      if (!analyzeRunning()) {
        // 起動そのものに失敗した（エンジンが選ばれていない等）。
        // **ここで止めないと、残りの手でも同じ失敗を繰り返す。**
        finishRun("", false);
      }
    } catch (err) {
      finishRun(
        `${catchUp ? "途中の手の解析" : "連続解析"}を止めました: ` +
          String(err instanceof Error ? err.message : err),
        false,
      );
    } finally {
      runStepping = false;
    }
  };

  // startCatchUp は**自動更新で付いていった直後**に、途中の手の解析を始めるか決める。
  //
  // got は `FollowKifu` の戻り値。**`onState` に渡す前に呼ぶこと** —— 先に描くと
  // 最新手で連続モードの自動解析が起き、すぐ途中の手へ移って打ち切ることになる
  // （エンジンを 1 回ぶん無駄に起こす）。範囲を先に入れておけば `runActive` が立つので、
  // 描いたときの自動解析は見送られる。
  // 始めたなら途中の手の数を返す（0 なら始めていない）。
  const startCatchUp = (got: { added: number; followed: boolean; state: StudyState }): number => {
    // ⚠️ **付いていったときだけ**（戻って読んでいるなら盤を動かさない）。
    // ⚠️ **1 手だけなら途中の手は無い**（最新手は連続モードが解析する）。
    // ⚠️ **対局中は追いつかない**（途中の手を辿ると対局の局面を取り合う）。
    if (!got.followed || got.added < 2 || runActive() || !active() || playing()) {
      return 0;
    }
    // ⚠️ **連続モードが切ってあれば何もしない**（最新手も解析しない設定）。
    if (!analyzeContinuous.checked || !analyzeReady()) {
      return 0;
    }
    // 付いていった直後なので**今見ているのが最新手**（ply 番目）。新しく生えたのは
    // その手を含めて後ろの added 手で、**最新手を除いたもの**が途中の手。
    const tip = (got.state.first ?? 0) + (got.state.ply ?? 0);
    batchNext = tip - got.added + 1;
    batchLast = tip - 1;
    catchUp = true;
    return got.added - 1;
  };


  // selfKey は千日手を数えるための鍵（**手数を落とした SFEN**）。
  //
  // ⚠️ **SFEN をそのまま使わないこと** —— 末尾の手数が 1 手ごとに変わるので、
  // **同じ局面が二度と一致しない**（数えているつもりで何も数えないコードになる）。
  const selfKey = (sfen: string) => sfen.split(" ").slice(0, 3).join(" ");

  // 指し継がせているエンジンの表示名（**止めた理由に出す**）。
  const selfLabel = () => engineCards.get(selfEngine)?.label ?? "エンジン";

  // showSelfProgress は幕に「どこまで来たか」を出す。
  //
  // ⚠️ **残り時間は出せない**（止めるまで続くので終わりが無い）。連続解析の
  // 「残り約 n分」は**手数 × 秒数**という掛け算の相手があってのもので、
  // ここには無い。**無いものを推測して書かないこと。**
  const showSelfProgress = () => {
    showBusy(true, `自動で指しています… ${selfPlayed}手（${selfLabel()}）`);
  };

  // selfStep は 1 手指して、その局面を考えさせる。
  //
  // move を渡すとその手を指す（**始めの 1 手＝右クリックで選んだ候補**）。
  // 省くと、指し継いでいるエンジンの**今の最善手**（rank 1）を指す。
  const selfStep = async (move?: string) => {
    if (runStepping || !selfActive()) {
      return;
    }
    runStepping = true;
    try {
      const card = engineCards.get(selfEngine);
      const usi = move ?? card?.best?.moves?.[0] ?? "";
      if (!usi) {
        // ⚠️ **「居ない」と「答えない」を分けること。** 設定で「解析に使う」が
        // 外れているエンジン（詰み探索の枠など）から始めると**枠ごと現れない**ので、
        // 「手を返しませんでした」では何を直せばよいのか読めない。
        stopRun(
          card
            ? `自動で指すのを止めました: ${card.label} が手を返しませんでした`
            : "自動で指すのを止めました: そのエンジンは今の解析に参加していません" +
              "（設定タブで「解析に使う」を付けてください）",
        );
        return;
      }
      // ⚠️ **変化の頭にするのは 1 手目だけ**（毎手立てると手順が 1 段ずつ下がり、
      // 40 手指させたら 40 段の階段になる）。⚠️ **棋譜の本譜は 1 手も動かない** ——
      // エンジンが指した手は**実際に現れた指し手ではない**ので、候補手を足すのと
      // 同じ扱いにする（判断は Go 側の `position.Study.PlayLine`）。
      const st = await StudyService.PlayLine(selfEngine, usi, selfPlayed === 0);
      onState(st);
      selfPlayed++;
      // **終わりは自分で見つける。** 以下はどれも「止めた」ではなく
      // **指し切った**ので、⚠️ **失敗のように書かないこと。**
      if (st.legalError) {
        stopRun(`自動で指すのを止めました: ${st.legalError}`);
        return;
      }
      if ((st.legal ?? []).length === 0) {
        stopRun(`自動で ${selfPlayed}手指して、詰みました`);
        return;
      }
      // ⚠️ **千日手で止めること**（同じ局面が 4 回）。同じエンジンが両方を指すので、
      // **ここが無いと止めるまで同じ手を繰り返す。**
      const seen = (selfSeen.get(selfKey(st.sfen)) ?? 0) + 1;
      selfSeen.set(selfKey(st.sfen), seen);
      if (seen >= 4) {
        stopRun(`自動で ${selfPlayed}手指して、同じ局面が 4 回現れました（千日手）`);
        return;
      }
      await startAnalyze();
      // ⚠️ **待つ世代を控えること**（連続解析と同じ。これと違う世代の done では
      // 進まない —— 別の窓が起こした解析で指し継ぐと、**考えていない手を指す**）。
      batchSeq = analyzeSeq();
      startRunWatch();
      showSelfProgress();
      analyzeMeta.textContent = `自動で指しています: ${selfPlayed}手目まで（${selfLabel()}）`;
      if (!analyzeRunning()) {
        // 起動そのものに失敗した。**ここで止めないと同じ失敗を繰り返す。**
        stopRun("");
      }
    } catch (err) {
      stopRun(`自動で指すのを止めました: ${String(err instanceof Error ? err.message : err)}`);
    } finally {
      runStepping = false;
    }
  };

  // startSelfPlay は候補手の右クリック →「手順を指す」の入口。
  //
  // ⚠️ **ボタンは作っていない**（2026-09-14）。**どのエンジンに、どの手から
  // 指させるか**が決まっていないと始められない操作で、そのどちらも
  // **右クリックした行が既に答えている** —— 行の外に置くと、同じことを
  // もう一度選ばせることになる。
  const startSelfPlay = (engineId: string, move: string) => {
    if (runActive()) {
      return;
    }
    // ⚠️ **エンジンと対局しているあいだは指し継がせない**（どちらも局面を動かす）。
    if (playing()) {
      setStatus("対局中は自動で指し継げません（対局を中止してから）", true);
      return;
    }
    // ⚠️ **「無制限」では次の手へ進めない**（1 手目で考え続ける）。
    // ⚠️ **メニューから消さないこと** —— 消すと、なぜ無いのかが画面から読めない。
    // ⚠️ **こちらは「考える秒数」のまま**（連続解析の秒数とは分けていない。2026-10-08）。
    if (thinkSeconds() <= 0) {
      setStatus(
        "自動で指すには、考える秒数を決めてください（「無制限」では次の手へ進めません）",
        true,
      );
      return;
    }
    selfEngine = engineId;
    selfPlayed = 0;
    selfSeen.clear();
    syncBatchButton();
    void selfStep(move);
  };

  // cancelBatch は走っているものをやめる（**幕のボタンと「停止」の共通の口**）。
  //
  // ⚠️ **走っている解析も止めること。** 順番を止めるだけだと、今の 1 手の解析が
  // 秒数いっぱい走り続ける（止めたのに止まっていないように見える）。
  // ⚠️ **追いつきを止めたら最新手へ戻る（解析はしない）**（`finishRun`）。
  const cancelBatch = () => {
    if (analyzeRunning()) {
      void AnalyzeService.Stop();
    }
    finishRun(stopMessage(), false);
  };

  // stopMessage は人が止めたときの 1 行（何を止めたのかを言う）。
  const stopMessage = () =>
    selfActive()
      ? "自動で指すのを止めました"
      : catchUp
        ? "途中の手の解析を止めました"
        : "連続解析を止めました";

  // ⚠️ **Esc でも止められること。** 幕が出ているあいだ他に押せるものは無いので、
  // 取り違えようが無い（普段の Esc はダイアログを閉じる操作で、そちらは
  // 幕が出ているあいだ開かない）。
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && runActive()) {
      e.preventDefault();
      cancelBatch();
    }
  });

  // startBatch は連続解析を sec 秒ずつで始める（**持ち主だけが実際に回す**）。
  const startBatch = (sec: number) => {
    // ⚠️ **エンジンと対局しているあいだは始めない**（どちらも局面を動かす）。
    if (runActive() || sec <= 0 || playing()) {
      return;
    }
    // ⚠️ **始点は「今どこを見ているか」**（カーソル位置）。範囲を打ち込ませない
    // ——手順リストや評価値グラフを押して戻れば、そこが始点になる。
    // 数え方は**棋譜の手数**（評価値グラフの横軸と同じ）。
    batchRunSeconds = sec;
    batchNext = studyFirst + studyPly;
    batchLast = studyFirst + studyMoveCount;
    syncBatchButton();
    void batchStep();
  };

  batchRun.addEventListener("click", () => {
    // ⚠️ **走っているあいだは「停止」**（自動で指しているときも。ボタンは 1 つ）。
    // ⚠️ **持ち主でなければ頼むだけ**（2026-09-12）。手順を切り離すと、
    // ボタンは**候補手の面を持っていない窓**に居る —— そこで自分が回すと、
    // **エンジンを持っている側と局面を取り合う**（互いの解析を打ち切り合う）。
    // ⚠️ **持ち主は「候補手の面を出している窓」ただ 1 つ**（`setActive`）。
    if (batchBusy()) {
      if (!active()) {
        void Events.Emit("study:batch", null);
        return;
      }
      cancelBatch();
      return;
    }
    // 始めるときは**秒数を選ばせてから**（2026-10-08）。ダイアログは押した窓に出す。
    askBatchSeconds();
  });

  // ⚠️ **頼まれる側。持ち主だけが応じること**（`study:cancel` と同じ形）。
  // 応じる相手が複数居ると、**押した 1 回で入って即座に切れる。**
  // **秒数が付いていれば始める、付いていなければ止める**（2026-10-08。以前は入切の
  // トグルだったが、始めるには秒数が要るようになった）。⚠️ **秒数の無い頼みで始めないこと**
  // —— 止めるつもりの頼みが、すれ違いで始める頼みになる。
  Events.On("study:batch", (event: { data: { seconds?: number } | null }) => {
    if (!active()) {
      return;
    }
    const sec = event.data?.seconds ?? 0;
    if (runActive()) {
      if (sec <= 0) {
        cancelBatch();
      }
      return;
    }
    startBatch(sec);
  });

  // 持ち主の側の連続解析の状態（**ボタンの文字がこれで決まる**）。
  // ⚠️ **持ち主のときは聞かないこと** —— 自分が持っている値のほうが正しく、
  // 自分が出した知らせで上書きすると 1 手ごとにちらつく。
  Events.On("study:busy", (event: { data: { on: boolean } }) => {
    if (active()) {
      return;
    }
    remoteBusy = !!event.data?.on;
    syncBatchButton();
  });

  return {
    runActive,
    batchBusy,
    get catchUp() {
      return catchUp;
    },
    catchUpSeconds,
    get holdAuto() {
      return holdAuto;
    },
    set holdAuto(on: boolean) {
      holdAuto = on;
    },
    waitingSeq: () => batchSeq,
    step() {
      void (selfActive() ? selfStep() : batchStep());
    },
    syncBatchButton,
    batchStep,
    startCatchUp,
    stopRun,
    finishRun,
    stopMessage,
    cancelBatch,
    batchSecondsChoices,
    startSelfPlay,
    setPosition(next: StudyState | null) {
      // 連続解析が進む範囲。**棋譜の手数で数える**（評価値グラフの横軸と同じ）。
      // ⚠️ **`Move.Number` も `Ply` も根からの手数**なので、起点を足す。
      studyFirst = next?.first ?? 0;
      // ⚠️ **数えるのは「今の経路」**（木の全部の手ではない）。
      studyLine = next?.line ?? [];
      studyMoveCount = Math.max(0, studyLine.length - 1);
      // ⚠️ **連続解析の始点になる。** 手順リストで戻れば、そこから解析し直せる。
      studyPly = next?.ply ?? 0;
      studyMainTip = next?.mainTip ?? 0;
    },
    setBatchSeconds(batchSeconds: number) {
      // 連続解析の秒数（2026-10-08）。⚠️ **既定の解決は Go 側**（`Config.BatchThinkSeconds`）。
      // ⚠️ **ボタンが秒数を出している**ので、一緒に描き直すこと。
      batchSecondsSaved = Math.max(0, batchSeconds || 0);
      syncBatchButton();
    },
    resetRemoteBusy() {
      // ⚠️ **持ち主が変われば「走っているか」の出どころも変わる**ので、
      // 引き継いだ値を捨てて描き直す（持ち主になった瞬間は自分の値が正）。
      remoteBusy = false;
      syncBatchButton();
    },
  };
}
