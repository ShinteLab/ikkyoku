// 解析タブの「エンジンと対局」（入口・札・中止・モーダル。2026-12-03。2026-12-06 に `studytab.ts` から切り出した）。
//
// **始める・止める・盤を回すだけ。** 状態は Go（`StudyState.play`）で、エンジンに考えさせて指させる
// 繰り返しは側の列（`sidepane.ts` の `playTick`）。理由は `_docs/ui/study-pane.md` の「エンジンと対局」。
//
// ⚠️ **受け渡しは `StudyPlayOptions` / `StudyPlayHandle` だけ**（`followcontrol.ts` と同じ型）。
// ⚠️ **視点は持たない**（持ち主は `studytab.ts` の `studyFlipped`。`flipped` で読み、`setViewpoint` で回す）。
import { SettingsService, StudyService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type {
  AppSettings,
  EngineSettings,
  PlayInfo,
  StudyState,
} from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import { isFollowing, onFollowingChange } from "./followguard";

export interface StudyPlayOptions {
  // isShown は解析タブを見ているか（Esc で中止するのは解析タブに居るときだけ）。
  isShown(): boolean;
  // flipped は解析タブの表示視点（手前が後手か）。始める前の向きを覚える・モーダルの初期の側。
  flipped(): boolean;
  // setViewpoint は解析タブの視点を回す（「自分がどちら側か」を渡す。`studytab.ts` の `setStudyViewpoint`）。
  setViewpoint(black: boolean): void;
  // sideName は側の呼び名（駒落ちなら下手／上手。`studyhands.ts`）。
  sideName(black: boolean): string;
  // secondsChoices は考える秒数の一覧（連続解析と同じ。`sidePane.secondsChoices`。⚠️ 刻みを 2 つ持たない）。
  secondsChoices(): number[];
  // setStatus は止めるのに失敗したときの一言（`sidePane.setStatus`）。
  setStatus(text: string): void;
  // showStudy は始めた／止めたあとの状態を描く（`studytab.ts` の `showStudy`）。
  showStudy(st: StudyState): void;
  // onSettings は秒数を保存したとき（設定タブを描き直す）。
  onSettings(settings: AppSettings): void;
}

export interface StudyPlayHandle {
  // sync は `StudyState.play` を写して入口・札を描く（`showStudy` から。⚠️ **投了のボタンより先に**）。
  sync(st: StudyState): void;
  // playing はエンジンと対局しているか。
  playing(): boolean;
  // stop は対局をやめる（していなければ何もしない）。
  stop(): Promise<void>;
  // applySettings は設定のうちモーダルに効くもの（エンジンの一覧・前に選んだ秒数）。
  applySettings(s: AppSettings): void;
}

export function mountStudyPlay(root: HTMLElement, opts: StudyPlayOptions): StudyPlayHandle {
  // ---- エンジンと対局する（2026-12-03）---------------------------------------
  //
  // **入口・札・中止は盤の脇のセル**（視点のボタンと中継の札と同じ）。状態は Go（`StudyState.play`）で、
  // エンジンに考えさせて指させる繰り返しは側の列（`sidepane.ts`）。ここは**始める・止める・盤を回す**だけ。
  // ⚠️ **始める前の向きを覚えて、対局が終わったら（中止・終局・根の入れ替え）戻す。**
  // エンジンとの対局（`StudyState.play` の写し。**書き換えるのは `syncPlay` だけ**）。
  let studyPlayInfo: PlayInfo | null = null;
  const studyPlayBtn = root.querySelector<HTMLButtonElement>("#study-play")!;
  const studyLivePlay = root.querySelector<HTMLElement>("#study-live-play")!;
  // 設定から入るもの（エンジンの一覧・前に選んだ秒数）。
  let playEngines: EngineSettings[] = [];
  let playSecondsSaved = 0;
  // 前に選んだエンジン（モーダルの初期値。保存はしない）。
  let playEngineLast = "";
  // 対局を始める前の表示視点（`studyFlipped`。対局していなければ null）。
  let flipBeforePlay: boolean | null = null;
  // 局面があるか・詰将棋か（モーダルが使う。**局面の写しではない**）。
  let playLoaded = false;
  let playMateProblem = false;

  const engineName = (id: string) => playEngines.find((e) => e.id === id)?.name || id;

  const paintPlayButton = () => {
    const playing = studyPlayInfo !== null;
    studyPlayBtn.hidden = !playLoaded;
    studyPlayBtn.textContent = playing ? "対局を中止" : "対局開始";
    studyPlayBtn.classList.toggle("is-playing", playing);
    // 始める前は色付き（is-primary）、対局中は危ない操作の色（is-playing）。両方は付けない。
    studyPlayBtn.classList.toggle("is-primary", !playing);
    studyPlayBtn.disabled = !playing && isFollowing();
    studyPlayBtn.title = playing
      ? "対局をやめます（指した手は枝として残ります）"
      : isFollowing()
        ? "中継を追っているあいだはエンジンと対局できません"
        : "今の局面からエンジンと対局します";
  };
  onFollowingChange(() => paintPlayButton());

  const syncPlay = (st: StudyState) => {
    const loaded = !!st.loaded;
    const play = loaded ? st.play ?? null : null;
    playLoaded = loaded;
    playMateProblem = loaded && !!st.mateProblem;
    studyPlayInfo = play;
    if (play && flipBeforePlay === null) {
      // 始まった。**人の持つ側を手前に回す。**
      flipBeforePlay = opts.flipped();
      opts.setViewpoint(play.human === 1);
    } else if (!play && flipBeforePlay !== null) {
      // 終わった（中止・終局・根の入れ替え）。**始める前の向きに戻す。**
      const back = flipBeforePlay;
      flipBeforePlay = null;
      opts.setViewpoint(!back);
    }
    studyLivePlay.hidden = !play;
    if (play) {
      studyLivePlay.title = `${engineName(play.engineId)}と対局中（あなたは${opts.sideName(play.human === 1)}・` +
        `エンジンは 1 手 ${play.seconds} 秒）`;
    }
    paintPlayButton();
  };

  // モーダル（⚠️ **盤のグリッドの外に置く**。`showModal` で最上段に出る）。
  const playDialog = document.createElement("dialog");
  playDialog.className = "library-modal play-modal";
  playDialog.innerHTML = `
    <div class="library-head">
      <span class="field-label library-modal-title">エンジンと対局</span>
    </div>
    <div class="play-sides">
      <div class="play-side">
        <span class="play-side-label">奥</span>
        <span id="play-far-name" class="play-side-name"></span>
        <select id="play-engine" class="play-engine"></select>
      </div>
      <button id="play-swap" class="ghost-btn play-swap" type="button"
              title="先手と後手を入れ替えます">⇅</button>
      <div class="play-side">
        <span class="play-side-label">手前</span>
        <span id="play-near-name" class="play-side-name"></span>
        <span class="play-you">あなた</span>
      </div>
    </div>
    <label class="play-seconds-row">
      <span class="field-label">エンジンの考える秒数</span>
      <select id="play-seconds"></select>
    </label>
    <p id="play-status" class="status" role="status" aria-live="polite" hidden></p>
    <div class="library-modal-foot">
      <button id="play-cancel" class="ghost-btn" type="button">やめる</button>
      <button id="play-ok" class="ghost-btn is-primary" type="button">対局を始める</button>
    </div>
  `;
  root.appendChild(playDialog);
  const playFarName = playDialog.querySelector<HTMLElement>("#play-far-name")!;
  const playNearName = playDialog.querySelector<HTMLElement>("#play-near-name")!;
  const playEngineSel = playDialog.querySelector<HTMLSelectElement>("#play-engine")!;
  const playSecondsSel = playDialog.querySelector<HTMLSelectElement>("#play-seconds")!;
  const playStatus = playDialog.querySelector<HTMLParagraphElement>("#play-status")!;
  const playOk = playDialog.querySelector<HTMLButtonElement>("#play-ok")!;
  // モーダルで人が持つ側（true = 先手）。**開くたびに今の手前の側から始める。**
  let playHumanBlack = true;

  const setPlayStatus = (text: string) => {
    playStatus.textContent = text;
    playStatus.hidden = text === "";
  };
  const paintPlaySides = () => {
    playNearName.textContent = opts.sideName(playHumanBlack);
    playFarName.textContent = opts.sideName(!playHumanBlack);
  };

  // openPlayDialog は「エンジンと対局」のモーダルを開く。
  // **「解析に使う」を外したエンジンも並べる**（普段出したいエンジンと対局したいエンジンは別。2027-01-02）・
  // ⚠️ **詰み探索のエンジンと「無効」のエンジンは出さない**・
  // **詰将棋の局面なら同梱エンジンだけ**（攻方の玉が無い局面は外部エンジンに渡さない）。
  const openPlayDialog = () => {
    if (playDialog.open || studyPlayInfo !== null || isFollowing()) {
      return;
    }
    const engines = playEngines.filter((e) => !e.disabled && !e.mate && (!playMateProblem || e.builtin));
    playEngineSel.replaceChildren(...engines.map((e) => {
      const o = document.createElement("option");
      o.value = e.id;
      o.textContent = e.name || e.id;
      return o;
    }));
    if (engines.some((e) => e.id === playEngineLast)) {
      playEngineSel.value = playEngineLast;
    }
    // ⚠️ **無制限は選べない**（エンジンが指さない）。一覧は連続解析と同じ（刻みを 2 つ持たない）。
    const choices = new Set(opts.secondsChoices());
    if (playSecondsSaved > 0) {
      choices.add(playSecondsSaved);
    }
    const list = [...choices].sort((a, b) => a - b);
    playSecondsSel.replaceChildren(...list.map((v) => {
      const o = document.createElement("option");
      o.value = String(v);
      o.textContent = `${v}秒`;
      return o;
    }));
    if (playSecondsSaved > 0) {
      playSecondsSel.value = String(playSecondsSaved);
    }
    playHumanBlack = !opts.flipped();
    paintPlaySides();
    setPlayStatus(engines.length > 0
      ? ""
      : playMateProblem
        ? "詰将棋の局面と対局できるのは同梱エンジンだけです"
        : "対局できるエンジンがありません");
    playEngineSel.disabled = engines.length === 0;
    playOk.disabled = engines.length === 0 || list.length === 0;
    playDialog.showModal();
  };

  const startPlay = async () => {
    const id = playEngineSel.value;
    const sec = Number(playSecondsSel.value) || 0;
    if (!id || sec <= 0) {
      return;
    }
    playOk.disabled = true;
    try {
      // 秒数は次に開いたときの初期値（保存できなくても対局は始める）。
      if (sec !== playSecondsSaved) {
        try {
          const saved = await SettingsService.SetPlaySeconds(sec);
          playSecondsSaved = saved.playSeconds;
          opts.onSettings(saved);
        } catch {
          // 初期値が残らないだけ。
        }
      }
      const st = await StudyService.StartPlay(id, playHumanBlack ? 1 : 2, sec);
      playEngineLast = id;
      playDialog.close();
      opts.showStudy(st);
    } catch (err) {
      setPlayStatus(String(err instanceof Error ? err.message : err));
    } finally {
      playOk.disabled = false;
    }
  };

  const stopPlay = async () => {
    if (studyPlayInfo === null) {
      return;
    }
    try {
      opts.showStudy(await StudyService.StopPlay(""));
    } catch (err) {
      opts.setStatus(String(err instanceof Error ? err.message : err));
    }
  };

  playDialog.querySelector<HTMLButtonElement>("#play-swap")!.addEventListener("click", () => {
    playHumanBlack = !playHumanBlack;
    paintPlaySides();
  });
  playDialog.querySelector<HTMLButtonElement>("#play-cancel")!.addEventListener("click", () => playDialog.close());
  playOk.addEventListener("click", () => void startPlay());
  studyPlayBtn.addEventListener("click", () => {
    if (studyPlayInfo !== null) {
      void stopPlay();
      return;
    }
    openPlayDialog();
  });
  // **Esc でも中止できる**（解析タブに居て、ほかに閉じるもの —— ダイアログ・小さなメニュー —— が無いとき）。
  // ⚠️ **連続解析の幕の Esc とは取り合わない**（対局中は連続解析を始めない）。
  document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || studyPlayInfo === null || !opts.isShown()) {
      return;
    }
    if (document.querySelector("dialog[open]") || document.querySelector(".popup-menu")) {
      return;
    }
    e.preventDefault();
    void stopPlay();
  });

  // 設定から入るもの（`studytab.ts` の `applySettings` から）。
  const applySettings = (s: AppSettings) => {
    playEngines = s.engines ?? [];
    playSecondsSaved = s.playSeconds;
  };

  return {
    sync: syncPlay,
    playing: () => studyPlayInfo !== null,
    stop: stopPlay,
    applySettings,
  };
}
