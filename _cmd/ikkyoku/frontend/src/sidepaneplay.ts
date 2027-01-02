// エンジンと対局（2026-12-03。2026-12-06 に `sidepane.ts` から切り出した）。
// `_docs/ui/study-pane.md` の「エンジンと対局」。
//
// ⚠️ **状態は Go（`StudyState.play`）、繰り返しはここ**。ここは `update` で写しを受け取り、
// エンジンの手番なら対局の秒数で解析を起こし（`playTick`）、全部のエンジンが終わったら
// `bestmove` を指す（`playEngineMove`。呼ぶのは `sidepane.ts` の `syncAnalyzeRunning`）。
// ⚠️ **解析そのもの（世代・走っているか・起こす）の持ち主は `sidepane.ts`**（getter で読む）。
// ⚠️ **受け渡しは `SidePanePlayOptions` / `SidePanePlayHandle` だけ**（`sidepane.ts` が組む）。
import { AnalyzeService, StudyService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { PlayInfo, StudyState } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import type { EngineCard } from "./sidepaneengines";

export interface SidePanePlayOptions {
  // analyzeStatus は解析の行の下の 1 行（起こせなかった理由を読む）。
  analyzeStatus: HTMLElement;
  // analyzeMeta は解析の行の右の 1 行（「対局中: …が考えています」）。
  analyzeMeta: HTMLElement;
  // engineCards / engineNames は `sidepaneengines.ts` と同じ Map。
  engineCards: Map<string, EngineCard>;
  engineNames: Map<string, string>;
  // onState は `SidePaneOptions.onState`。
  onState(state: StudyState): void;
  // setStatus は手順の下の 1 行（止めた理由・対局の結果）。
  setStatus(message: string, error?: boolean): void;
  // active はこの面が持ち主か（持ち主だけが回す）。
  active(): boolean;
  // studyLoaded / studySfen は解析タブの局面（持ち主は `sidepane.ts`）。
  studyLoaded(): boolean;
  studySfen(): string;
  // analyzeRunning / analyzeSeq は解析の状態（持ち主は `sidepane.ts`）。
  analyzeRunning(): boolean;
  analyzeSeq(): number;
  // runActive は連続解析か自動で指し継ぐが走っているか（`sidepanerun.ts`）。
  runActive(): boolean;
  // startAnalyze は解析を起こす（対局の秒数で）。
  startAnalyze(seconds?: number): Promise<void>;
}

export interface SidePanePlayHandle {
  playing(): boolean;
  playEngineTurn(): boolean;
  // playEngineId は対局の相手（登録 ID。対局していなければ空）。
  playEngineId(): string;
  playTick(): void;
  playEngineMove(): Promise<void>;
  // playSeq は対局のために起こした解析の世代（-1 なら考えさせていない）。
  readonly playSeq: number;
  // playSfen は対局のために考えさせている局面（空にすると次の `playTick` で考え直す）。
  playSfen: string;
  // update は局面の写しを受け取る（`SidePaneHandle.render` から）。
  update(next: StudyState | null, loaded: boolean): void;
}

export function mountSidePanePlay(opts: SidePanePlayOptions): SidePanePlayHandle {
  const {
    analyzeStatus, analyzeMeta, engineCards, engineNames, onState, setStatus,
    active, studyLoaded, studySfen, analyzeRunning, analyzeSeq, runActive, startAnalyze,
  } = opts;

  // ---- エンジンと対局（2026-12-03。`_docs/ui/study-pane.md` の「エンジンと対局」）------
  //
  // **状態は Go（`StudyState.play`）、繰り返しはここ**（自動で指し継ぐと同じ分け方。Go に持つと
  // 順番の判断が 2 か所に割れる）。ここがするのは「**エンジンの手番になったら対局の秒数で解析を起こし、
  // 全部のエンジンが終わったら、指しているエンジンの `bestmove` を `PlayEngine` へ渡す**」ことだけ。
  // 人の手番の解析は連続モードのまま（対局中も評価値・候補手は全部見せる）。
  //
  // ⚠️ **持ち主（`active`）だけが回す**（連続解析と同じ。2 か所で回すと互いの解析を打ち切り合う）。
  // ⚠️ **連続解析・指し継ぐとは同時に走らせない**（`runActive` には入れない —— 対局中も手順は押せる＝待った）。
  // ⚠️ **局面ごとに 1 回だけ考えさせる**（`playSfen`）。待った（手順を押す）で局面が変わったら、
  // その局面から考え直す。違う局面の答えでは指さない（Go の `PlayEngine` も人の手番なら断る）。
  // ⚠️ **幕は被せない**（人の手番に盤を触る。エンジンの手番に盤を止めるのは `study.ts`）。
  let studyPlay: PlayInfo | null = null;
  let studyTurn = 0;
  // 対局のために考えさせている局面（空なら考えさせていない）と、そのために起こした解析の世代。
  let playSfen = "";
  let playSeq = -1;
  // 「1 手ぶんの結果が返ってこない」の見切り（連続解析の `startRunWatch` と同じ考え方）。
  let playWatch = 0;
  // 最後に出した対局の結果（**変わったときだけ 1 回出す**ため）。
  let playResultSeen = "";
  const playing = () => studyPlay !== null;
  const playEngineTurn = () => !!studyPlay && studyLoaded() && studyTurn !== studyPlay.human;
  const playLabel = () => engineNames.get(studyPlay?.engineId ?? "") || "エンジン";

  const clearPlayWatch = () => {
    if (playWatch) {
      window.clearTimeout(playWatch);
      playWatch = 0;
    }
  };
  const resetPlayThink = () => {
    playSfen = "";
    playSeq = -1;
    clearPlayWatch();
  };

  // stopPlay は**対局をやめる**（エンジンが手を返さない・起こせないとき）。reason は結果の 1 行。
  // ⚠️ **指した手は残る・見ている局面は動かない**（Go の `StopPlay`）。
  const stopPlay = async (reason: string) => {
    if (analyzeRunning() && playSeq >= 0 && analyzeSeq() === playSeq) {
      void AnalyzeService.Stop();
    }
    resetPlayThink();
    try {
      onState(await StudyService.StopPlay(reason));
    } catch (err) {
      setStatus(String(err instanceof Error ? err.message : err), true);
    }
  };

  // playTick は**局面が変わるたびに**呼ぶ（`render`・持ち主になったとき）。
  // エンジンの手番で、まだその局面を考えさせていなければ、対局の秒数で解析を起こす。
  const playTick = () => {
    if (!active() || !playEngineTurn()) {
      // ⚠️ **対局が終わった（中止した）なら、考えさせていた解析も止める**（もう誰も指さない）。
      // 人の手番に移ったときは `render` が局面の食い違いで止めている。
      if (active() && !playing() && playSeq >= 0 && analyzeRunning() && analyzeSeq() === playSeq) {
        void AnalyzeService.Stop();
      }
      resetPlayThink();
      return;
    }
    if (playSfen === studySfen() || runActive()) {
      return;
    }
    const sec = studyPlay?.seconds ?? 0;
    const sfen = studySfen();
    playSfen = sfen;
    playSeq = -1;
    clearPlayWatch();
    void (async () => {
      await startAnalyze(sec);
      // その間に局面が変わった・対局が終わった（そちらで考え直す／止める）。
      if (playSfen !== sfen || !playEngineTurn()) {
        return;
      }
      if (!analyzeRunning()) {
        // 起こせなかった。**ここで止めないと同じ失敗を繰り返す**（理由は解析の行に出ている）。
        const why = analyzeStatus.textContent ?? "";
        await stopPlay(`対局を止めました: エンジンを起こせませんでした${why ? `（${why}）` : ""}`);
        return;
      }
      playSeq = analyzeSeq();
      analyzeMeta.textContent = `対局中: ${playLabel()}が考えています（${sec}秒）`;
      // ⚠️ **頼んだ秒数より十分長く取る**（起動の遅いエンジンで見切らない。`startRunWatch` と同じ）。
      playWatch = window.setTimeout(() => {
        playWatch = 0;
        if (playEngineTurn() && playSeq >= 0 && analyzeSeq() === playSeq) {
          void stopPlay(`対局を止めました: ${playLabel()}が手を返しません`);
        }
      }, (sec * 2 + 30) * 1000);
    })();
  };

  // playEngineMove は**全部のエンジンが終わったあと**、指しているエンジンの `bestmove` を指す。
  // ⚠️ **読み筋の先頭で代わりにしない**（投了・宣言が分からない）。
  const playEngineMove = async () => {
    const card = engineCards.get(studyPlay?.engineId ?? "");
    clearPlayWatch();
    // ⚠️ **1 回だけ**（同じ世代の done で二度指さない）。
    playSeq = -1;
    if (!card) {
      // ⚠️ **「居ない」と「答えない」を分ける**（指し継ぐと同じ。直す先が違う）。
      await stopPlay(
        "対局を止めました: そのエンジンが今の解析に居ません（設定タブの登録から消えていないか確認してください）",
      );
      return;
    }
    if (!card.bestmove) {
      const why = card.error.hidden ? "" : `（${card.error.textContent ?? ""}）`;
      await stopPlay(`対局を止めました: ${card.label}が手を返しませんでした${why}`);
      return;
    }
    try {
      onState(await StudyService.PlayEngine(card.bestmove));
    } catch (err) {
      await stopPlay(`対局を止めました: ${String(err instanceof Error ? err.message : err)}`);
    }
  };

  return {
    playing,
    playEngineTurn,
    playEngineId: () => studyPlay?.engineId ?? "",
    playTick,
    playEngineMove,
    get playSeq() {
      return playSeq;
    },
    get playSfen() {
      return playSfen;
    },
    set playSfen(sfen: string) {
      playSfen = sfen;
    },
    update(next: StudyState | null, loaded: boolean) {
      // エンジンとの対局（2026-12-03）。**状態は Go**（`StudyState.play`）で、ここは写すだけ。
      studyPlay = loaded ? next?.play ?? null : null;
      studyTurn = loaded ? next?.turn ?? 0 : 0;
      // **対局が終わったら結果を 1 回だけ出す**（変わったときだけ。次の操作で消える）。
      const result = loaded ? next?.playResult ?? "" : "";
      if (result !== playResultSeen) {
        playResultSeen = result;
        if (result && !next?.legalError) {
          setStatus(result);
        }
      }
    },
  };
}
