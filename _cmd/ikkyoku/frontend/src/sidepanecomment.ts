// 手順の下のコメント欄と、手順との境目のバー（2026-12-06 に `sidepane.ts` から切り出した）。
//
// ⚠️ **出すかは設定**（`AppSettings.showMoveComment`）、**中身は今の局面**（`render` で受け取る）。
// ⚠️ **受け渡しは `SidePaneCommentOptions` / `SidePaneCommentHandle` だけ**（`sidepane.ts` が組む）。
import { SettingsService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { AppSettings, StudyState } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";

export interface SidePaneCommentOptions {
  // commentToggle は手順のリストの左下に重ねるボタン（`#study-comment-toggle`）。
  commentToggle: HTMLButtonElement;
  // studyComment はコメント欄（`#study-comment`）。
  studyComment: HTMLDivElement;
  // commentSplit は手順とコメント欄の境目のバー（`#comment-split`）。
  commentSplit: HTMLDivElement;
  // studyMovesBox は手順のリストの器（`.study-moves-box`。バーの上限を測る相手）。
  studyMovesBox: HTMLDivElement;
  // onSettings は設定を書き換えたとき（`SidePaneOptions.onSettings`）。
  onSettings(settings: AppSettings): void;
  // setStatus は手順の下の 1 行（保存に失敗したときの理由を出す）。
  setStatus(message: string, error?: boolean): void;
}

export interface SidePaneCommentHandle {
  // render は今の局面を写して描き直す（`SidePaneHandle.render` から）。
  render(state: StudyState | null): void;
  // setShown は欄を出すか（設定から。`SidePaneHandle.setShowComment`）。
  setShown(on: boolean): void;
}

export function mountSidePaneComment(opts: SidePaneCommentOptions): SidePaneCommentHandle {
  const { commentToggle, studyComment, commentSplit, studyMovesBox, onSettings, setStatus } = opts;

  // コメント欄（2026-10-04）。**出すかは設定**（`showMoveComment`）、**中身は今の局面**。
  let commentShown = false;
  let commentState: StudyState | null = null;
  const paintComment = () => {
    const loaded = !!commentState?.loaded;
    commentToggle.hidden = !loaded;
    commentToggle.setAttribute("aria-pressed", String(commentShown));
    commentToggle.title = commentShown ? "コメント欄をしまう" : "コメント欄を出す";
    studyComment.hidden = !loaded || !commentShown;
    // ⚠️ **境目のバーも欄と一緒に出し入れすること**（分ける相手が居ないのに線だけ浮く）。
    commentSplit.hidden = studyComment.hidden;
    if (!loaded || !commentShown) {
      return;
    }
    // ⚠️ **相手は今見ている手**（光っている行）。0 は開始局面。
    const at = commentState?.currentId ?? 0;
    const text = at === 0
      ? commentState?.rootComment ?? ""
      : (commentState?.nodes ?? []).find((n) => n.id === at)?.comment ?? "";
    studyComment.textContent = text;
    // 手を移ったら先頭から読ませる（前の手で下までスクロールしていても）。
    studyComment.scrollTop = 0;
  };
  // ---- 手順とコメント欄の境目（スプリットバー。2026-10-04）----------------
  //
  // **書き換えるのは `--move-comment-h` ただ 1 つ**で、余りは手順のリストがもらう
  // （`.study-moves-box` は `flex: 1 1 0`）。解析結果と手順の境目と**同じ形**
  // （掴む・上下キー）。⚠️ **バーは欄の上にある**ので、上へ引くと欄が高くなる。
  //
  // ⚠️ **手順を 0 まで潰させないこと**（上限は「リスト + 欄」から最低限を残して決める。
  // 列の高さは窓で変わるので、px の定数ではなく**その場で測る**）。
  const COMMENT_H_MIN = 30;
  const MOVES_KEEP = 60;
  let commentH = 0; // 0 = まだ人が決めていない（CSS の既定に任せる）
  const setCommentH = (px: number) => {
    const max = Math.max(
      COMMENT_H_MIN, studyMovesBox.clientHeight + studyComment.clientHeight - MOVES_KEEP);
    const next = Math.min(Math.max(Math.round(px), COMMENT_H_MIN), max);
    if (next === commentH) {
      return;
    }
    commentH = next;
    // ⚠️ **:root に入れること**（`--analyze-engines-h` と同じ置き場所）。
    document.documentElement.style.setProperty("--move-comment-h", `${next}px`);
    commentSplit.setAttribute("aria-valuenow", String(next));
  };
  commentSplit.addEventListener("pointerdown", (e) => {
    e.preventDefault();
    commentSplit.setPointerCapture(e.pointerId);
    commentSplit.classList.add("is-dragging");
    const startY = e.clientY;
    // ⚠️ **起点は「今の実寸」**（まだ人が決めていないときは CSS の既定なので、
    // 変数からは読めない）。
    const startH = studyComment.offsetHeight;
    const onMove = (ev: PointerEvent) => setCommentH(startH - (ev.clientY - startY));
    const onUp = () => {
      commentSplit.classList.remove("is-dragging");
      commentSplit.removeEventListener("pointermove", onMove);
      commentSplit.removeEventListener("pointerup", onUp);
      commentSplit.removeEventListener("pointercancel", onUp);
    };
    commentSplit.addEventListener("pointermove", onMove);
    commentSplit.addEventListener("pointerup", onUp);
    commentSplit.addEventListener("pointercancel", onUp);
  });
  // ⚠️ **押した向きにバーが動く**（↑ で欄が高くなる）。
  commentSplit.addEventListener("keydown", (e) => {
    const step = e.shiftKey ? 32 : 8;
    if (e.key === "ArrowUp") {
      e.preventDefault();
      setCommentH((commentH || studyComment.offsetHeight) + step);
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      setCommentH((commentH || studyComment.offsetHeight) - step);
    }
  });
  // 窓が低くなると上限も下がる。**はみ出したままにしないこと**
  // （⚠️ **決めていないうちは触らない** —— 0 を書き込むと下限に張り付く）。
  window.addEventListener("resize", () => {
    if (commentH > 0 && !studyComment.hidden) {
      setCommentH(commentH);
    }
  });

  commentToggle.addEventListener("click", () => {
    // **先に見た目を変える**（保存の往復を待たない）。保存した結果は `onSettings` で
    // 受け取り直すので、失敗したら設定の側に戻る。
    commentShown = !commentShown;
    paintComment();
    void (async () => {
      try {
        onSettings(await SettingsService.SetShowMoveComment(commentShown));
      } catch (err) {
        setStatus(String(err instanceof Error ? err.message : err), true);
      }
    })();
  });

  return {
    render(next: StudyState | null) {
      commentState = next;
      paintComment();
    },
    setShown(on: boolean) {
      if (on === commentShown) {
        return;
      }
      commentShown = on;
      paintComment();
    },
  };
}
