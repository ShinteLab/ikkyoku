// 棋譜の再読み込みと自動更新（2026-09-26。2026-12-06 に `sidepane.ts` から切り出した）。
//
// 手順の見出しの「再読み込み」（`#study-reload`）と「自動更新」（`#study-kifu-follow`）。
// ⚠️ **出す条件（`StudyState.sourceUrl`）と入切の写しは `sidepane.ts` の `render` が入れる**（`setOn`）。
// ⚠️ **途中の手の解析（追いつき）は `sidepanerun.ts`**。ここは付いていったあと `startCatchUp` に頼むだけ。
// ⚠️ **受け渡しは `SidePaneKifuFollowOptions` / `SidePaneKifuFollowHandle` だけ**（`sidepane.ts` が組む）。
import { Events } from "@wailsio/runtime";

import { StudyService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { StudyState } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import { isFollowing as isFollowingNow, stopFollow } from "./followguard";

export interface SidePaneKifuFollowOptions {
  // studyReload は「棋譜を再読み込み」（`#study-reload`）。
  studyReload: HTMLButtonElement;
  // kifuFollowBtn は「棋譜を自動更新」（`#study-kifu-follow`）。
  kifuFollowBtn: HTMLButtonElement;
  // studyMoveStatus は手順の下の 1 行（再読み込みの結果を出す）。
  studyMoveStatus: HTMLParagraphElement;
  // onState は `SidePaneOptions.onState`。
  onState(state: StudyState): void;
  // setStatus は手順の下の 1 行（空なら消す）。
  setStatus(message: string, error?: boolean): void;
  // active はこの面が持ち主か（刻むのは持ち主の窓だけ）。
  active(): boolean;
  // studyLoaded は解析タブに局面があるか（持ち主は `sidepane.ts`）。
  studyLoaded(): boolean;
  // 以下は `sidepanerun.ts`（連続解析と追いつき）。
  runActive(): boolean;
  catchUp(): boolean;
  catchUpSeconds: number;
  startCatchUp(got: { added: number; followed: boolean; state: StudyState }): number;
  syncBatchButton(): void;
  batchStep(): Promise<void>;
}

export interface SidePaneKifuFollowHandle {
  // setOn は Go 側の入切（`StudyState.kifuFollow`）を写してアイコンを描く（`render` から）。
  setOn(on: boolean): void;
  // sync は刻むかどうかを今の状態に合わせる（局面・持ち主が変わったとき）。
  sync(): void;
  // setMinutes は取り直す間隔（分。設定から）。
  setMinutes(minutes: number): void;
  // setShown は解析タブが開いているか。
  setShown(on: boolean): void;
  // runDeferred は追いつきのあいだに見送った自動更新を 1 回やる（最新手へ戻ったとき。`backToTip`）。
  runDeferred(): void;
}

export function mountSidePaneKifuFollow(opts: SidePaneKifuFollowOptions): SidePaneKifuFollowHandle {
  const {
    studyReload, kifuFollowBtn, studyMoveStatus, onState, setStatus, active, studyLoaded,
    runActive, catchUp, catchUpSeconds, startCatchUp, syncBatchButton, batchStep,
  } = opts;

  // ⚠️ **残す/捨てるの判断は Go 側**（`StudyService.ReloadKifu`）。手順の
  // 突き合わせをこちらでやると、評価値を捨てる側（Go）と 2 か所に散る。
  //
  // ⚠️ **結果は必ず出すこと。** 手順が伸びていなければ画面はほとんど変わらないので、
  // 何も出さないと**押しても効いていないように見える**。差し替えが起きたときは
  // 自分で指した手が消えているので、なおさら黙って済ませない。
  studyReload.addEventListener("click", () => {
    void (async () => {
      studyReload.disabled = true;
      studyMoveStatus.textContent = "棋譜を取り直しています…";
      studyMoveStatus.hidden = false;
      studyMoveStatus.classList.remove("is-error");
      try {
        const got = await StudyService.ReloadKifu();
        onState(got.state);
        // ⚠️ **note が空でないことをエラー扱いしないこと**（貼り付けと同じ）。
        // 途中で止まってもそこまでの手順は正しく、その局面は解析できる。
        studyMoveStatus.textContent = got.note ? `${got.summary}（${got.note}）` : got.summary;
        studyMoveStatus.hidden = false;
      } catch (err) {
        // **今の手順は壊れていない**（Go 側が組み立てが通ってから入れ替える）ので、
        // 理由だけ出して検討を続けられるようにする。
        studyMoveStatus.textContent =
          `棋譜を取り直せませんでした: ${String(err instanceof Error ? err.message : err)}`;
        studyMoveStatus.hidden = false;
        studyMoveStatus.classList.add("is-error");
      } finally {
        studyReload.disabled = false;
      }
    })();
  });

  // ---- 棋譜の自動更新（2026-09-26） ----------------------------------------
  //
  // **一定の間隔で取得元の URL を取り直し、最新手を見ていれば新しい手へ付いていく。**
  // 中継の .kif は 1 手進むたびに書き換わるので、「再読み込み」を押し続ける代わり。
  //
  // ⚠️ **付いていくかどうかの判断は Go 側**（`StudyService.FollowKifu`）。
  // 「最新手を見ていたか」は**据え直す直前**に見ないと、取っているあいだに
  // 人が押した手順と食い違う。**フロントで先端かどうかを判定しないこと。**
  //
  // ⚠️ **刻むのは持ち主の窓だけ**（`active`。連続解析と同じ）。切り離すと
  // ドック側も隠れたまま生きているので、両方が刻むと**同じ URL を 2 倍叩く。**
  // ⚠️ **解析タブを離れているあいだは刻まない**（`shown`）。付いていった先で
  // 連続モードの自動解析が起き、**見ていないタブのためにエンジンが起動する**
  // （`_docs/app-kifu-load.md` の「自動更新」）。
  // 戻ってきたらすぐ 1 回取り直すので、そのあいだの手は取りこぼさない。

  // 取り直す間隔（分）。⚠️ **値は設定から押し込まれる**（`setKifuFollowMinutes`。
  // 解決は Go の `Config.KifuFollowInterval`、既定 5 分）。**ここに既定を
  // 書かないこと** —— 0 のあいだ（設定がまだ届いていない）は刻まない。
  // ⚠️ **画面に分数の欄を置かない**（設定ファイルを手で書くだけ）。
  let followMinutes = 0;
  const followMs = () => followMinutes * 60_000;
  // Go 側の入切（`StudyState.kifuFollow`）の写し。**書き換えるのは `render` だけ。**
  let followOn = false;
  // 解析タブが開いているか（`setTabShown`）。**切り離した窓は `active` が兼ねる**
  // ので既定は真（あちらには来ない）。
  let shown = true;
  let followTimer = 0;
  let followBusy = false;
  // 途中の手の解析のあいだに見送った回があるか（**戻ったら 1 回やる**。`backToTip`）。
  let followDeferred = false;

  // showFollowNote は自動更新の結果の 1 行。⚠️ **持ち主でない窓にも送ること** ——
  // 手順を切り離していると、持ち主の窓の手順の行は隠れている。
  const showFollowNote = (message: string, error: boolean) => {
    setStatus(message, error);
    void Events.Emit("study:follow-note", { message, error });
  };

  // followTick は自動更新の 1 回ぶん。
  const followTick = async () => {
    // ⚠️ **手で押した再読み込みの最中も見送る**（アイコンが押せない＝取っている最中）。
    // 重ねると、先に終わったほうがアイコンを戻してしまう。
    if (followBusy || !followOn || studyReload.disabled) {
      return;
    }
    // ⚠️ **途中の手を解析しているあいだは取りに行かない**（2026-10-02）。
    // 取ると付いていけない（局面を追いつきが握っている）まま手が伸び、
    // **終わって戻る先が古い最新手になる** —— そこはもう先端ではないので、
    // **以後の自動更新が付いていかなくなる。** 戻ったところで 1 回やる（`backToTip`）。
    if (catchUp()) {
      followDeferred = true;
      return;
    }
    followBusy = true;
    // ⚠️ **取っているあいだは再読み込みのアイコンを回す**（押した取り直しと同じ見た目）。
    // 回ることが「追っている」の手応えにもなる。二重に押させない役も兼ねる。
    studyReload.disabled = true;
    try {
      // ⚠️ **連続解析（と自動で指し継ぐ）の最中は付いていかない。** あちらが局面を
      // 1 手ずつ動かしているので、横から動かすと解析を打ち切り合う。
      // 手順は伸ばしておく（取り直すだけなら見ている位置は動かない）。
      const got = await StudyService.FollowKifu(!runActive());
      // ⚠️ **途中の手の解析は描く前に決めること**（`startCatchUp`）。
      const between = startCatchUp(got);
      onState(got.state);
      if (between > 0) {
        syncBatchButton();
        void batchStep();
      }
      // ⚠️ **手が来ていなければ黙ること**（定期的に通るので、毎回出すと
      // 他の操作の理由を押し流す）。**来たとき・断りがあるときだけ出す。**
      if (got.added > 0 || got.note) {
        const parts: string[] = [];
        if (got.added > 0) {
          parts.push(
            between > 0
              ? `新しい手が${got.added}手来ました（途中の${between}手を${catchUpSeconds}秒ずつ解析してから最新手へ移ります）`
              : got.followed
                ? `新しい手が${got.added}手来ました`
                : `新しい手が${got.added}手来ました（見ている局面はそのままです）`,
          );
        }
        if (got.note) {
          parts.push(got.note);
        }
        showFollowNote(parts.join("／"), false);
      }
    } catch (err) {
      // **今の手順は壊れていない**（Go 側が組み立てが通ってから入れ替える）ので、
      // 理由を出して**次の回も試す**（中継サーバが一時的に落ちるのは普通にある）。
      showFollowNote(
        `自動更新: 取り直せませんでした（${String(err instanceof Error ? err.message : err)}）。` +
          `${followMinutes}分後にもう一度試します`,
        true,
      );
    } finally {
      studyReload.disabled = false;
      followBusy = false;
    }
  };

  // paintFollow はアイコンの入切と説明を描く（**入切と間隔のどちらが変わっても呼ぶ**）。
  const paintFollow = () => {
    kifuFollowBtn.setAttribute("aria-pressed", String(followOn));
    // ⚠️ **アイコンだけなので title を空にしないこと。** 押すと何が起きるかを言う。
    kifuFollowBtn.title = followOn
      ? `自動更新中: ${followMinutes}分ごとに取り直し、最新手を見ているときは` +
        `新しい手へ付いていきます（押すと止めます）`
      : `棋譜を自動更新: ${followMinutes}分ごとに取り直し、最新手を見ていれば` +
        `新しい手へ付いていきます（終局したら止まります）`;
    kifuFollowBtn.setAttribute("aria-label", followOn ? "棋譜の自動更新を止める" : "棋譜を自動更新");
  };

  // syncFollow は刻むかどうかを今の状態に合わせる。**出入りは全部ここを通す。**
  // ⚠️ **始めた瞬間に 1 回取り直す**（入れた直後・タブに戻った直後に間隔ぶん待たせない）。
  const syncFollow = () => {
    const want = followOn && active() && shown && studyLoaded() && followMinutes > 0;
    if (want && !followTimer) {
      followTimer = window.setInterval(() => void followTick(), followMs());
      void followTick();
    } else if (!want && followTimer) {
      window.clearInterval(followTimer);
      followTimer = 0;
    }
  };

  kifuFollowBtn.addEventListener("click", () => {
    void (async () => {
      try {
        // ⚠️ **入れるときは中継を追うを止める**（2026-10-10。同じ対局を両方で追う意味はほぼ無いので、
        // 後から押したほうが勝つ。聞かない）。逆向き（中継を追うを押したら自動更新を止める）は `followcontrol.ts`。
        // 理由は `_docs/app-kifu-load.md` の「自動更新」。
        const stopped = !followOn && isFollowingNow();
        if (stopped) {
          await stopFollow();
        }
        // ⚠️ **ここでは刻み始めない** —— 戻ってきた状態を `render` が受けて
        // `syncFollow` が決める（切り離した窓から押しても持ち主が刻む）。
        onState(await StudyService.SetKifuFollow(!followOn));
        if (!followOn) {
          setStatus("自動更新を止めました");
        } else if (stopped) {
          setStatus("中継の追跡を止めて、棋譜の自動更新を始めました");
        }
      } catch (err) {
        setStatus(String(err instanceof Error ? err.message : err), true);
      }
    })();
  });

  // 持ち主の窓から届く自動更新の結果（**持ち主は自分で出しているので聞かない**）。
  Events.On("study:follow-note", (event: { data: { message: string; error: boolean } }) => {
    if (active()) {
      return;
    }
    setStatus(event.data?.message ?? "", !!event.data?.error);
  });

  return {
    setOn(on: boolean) {
      followOn = on;
      paintFollow();
    },
    sync() {
      syncFollow();
    },
    setMinutes(minutes: number) {
      if (minutes === followMinutes) {
        return;
      }
      followMinutes = minutes;
      paintFollow();
      // ⚠️ **刻んでいる最中に変わったら刻み直す**（前の間隔のまま残さない）。
      // 刻み直すと 1 回取り直すが、設定を変えたときだけなので構わない。
      if (followTimer) {
        window.clearInterval(followTimer);
        followTimer = 0;
      }
      syncFollow();
    },
    setShown(on: boolean) {
      // ⚠️ **自動更新は解析タブに居るあいだだけ刻む**（入切は残す）。見ていない
      // タブのために付いていくと、連続モードの自動解析でエンジンが起きる。
      // 戻ってきたら `syncFollow` がすぐ 1 回取り直すので、離れていた間の手も拾う。
      // ⚠️ **`reveal` に混ぜないこと** —— あちらは切り離しているあいだ呼ばれない
      // ので、ドックに戻したときに止まったままになる。
      if (shown === on) {
        return;
      }
      shown = on;
      syncFollow();
    },
    runDeferred() {
      if (followDeferred) {
        followDeferred = false;
        if (followTimer) {
          void followTick();
        }
      }
    },
  };
}
