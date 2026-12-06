// 解析タブの十字キー（↑ / ↓ で手順を辿る・Delete で今の手から下を消す。2026-12-06 に `studytab.ts` から切り出した）。
//
// ⚠️ **受け渡しは `StudyKeysOptions` だけ**（`followcontrol.ts` と同じ型。返すものは無い）。
// ⚠️ **局面を動かすのは盤（`step`）と側の列（`dropCurrent`）**。ここはキーを受けて、
// 横取りしてよいかを決めるだけ。← / → は評価値グラフ（`evalgraphpane.ts` の `canStep`）。

export interface StudyKeysOptions {
  // isShown は解析タブを見ているか（訂正タブにも盤がある）。
  isShown(): boolean;
  // stepping は連続解析が走っているか（`sidePane.stepping`）。
  // ⚠️ **関数で渡す** —— 側の列も盤もこれより後で組む（呼ばれるのはいつも組み終わったあと）。
  stepping(): boolean;
  // dropCurrent は今見ている手から下を消す（`sidePane.dropCurrent`）。
  dropCurrent(): void;
  // step は手順を 1 手辿る（-1 で戻る・1 で進む。`studyBoardUI.step`）。
  step(delta: number): void;
}

export function mountStudyKeys(opts: StudyKeysOptions): void {
  // ---- 十字キーの上下で手順を辿る（2026-08-18）----------------------------
  //
  // **↑ で 1 手戻り、↓ で 1 手進む。** 手順リストの上下の並びと同じ向きなので、
  // 押した方向とカーソルの動く向きが一致する。**盤の右のリストを押すのと同じ操作**
  // （`GoTo`）で、**手順は 1 手も消えない。**
  //
  // ⚠️ **どこを押していても効く**（リストにフォーカスを当てさせない）。手を辿る
  // ときに見ているのは**盤**なので、先にリストを掴ませるのは 1 手多い。
  // そのぶん**横取りしてはいけない相手**を並べて外してある（下記）。
  //
  // ⚠️ **Delete キー（2026-09-26）もここで受ける** —— 今見ている手から下を消す
  // （手順リストの右クリック →「以降の手を削除」と同じ。**1 手だけなら聞かずに
  // 消し、2 手以上なら確認が出る**。判断は `movelist.ts` の `dropAt`）。
  // ⚠️ **手順リストにフォーカスがあるときだけ、にはしない。** 手のボタンは押すと
  // 描き直されてフォーカスが外れるので、それでは**押した直後に効かない**。
  // 止める相手は ↑ / ↓ と同じ（欄の中の Delete は文字を消す操作）。
  // ⚠️ **手順を切り離しているときはあちらの窓が受ける**（`sidePane.dropCurrent` が
  // 「この窓に手順が出ているか」を見て何もしない）。
  const studyStep = (e: KeyboardEvent) => {
    const drop = e.key === "Delete";
    const delta = e.key === "ArrowUp" ? -1 : e.key === "ArrowDown" ? 1 : 0;
    if (!delta && !drop) {
      return;
    }
    // ⚠️ **解析タブに居るときだけ。** 訂正タブにも盤があるので、
    // タブを見ずに動かすと**見えていない盤の局面が変わる**。
    if (!opts.isShown()) {
      return;
    }
    // ⚠️ **修飾キー付きは触らない**（ブラウザや OS 側の操作なので横取りしない）。
    if (e.ctrlKey || e.altKey || e.metaKey || e.shiftKey) {
      return;
    }
    // ⚠️ **連続解析が走っているあいだは動かさない**（2026-08-14 の幕と同じ理由）。
    // あちらが 1 手ずつ局面を動かしているので、横から動かすと**自分の操作と
    // 連続解析が同じ局面を取り合う**。幕はポインタしか塞げない。
    if (opts.stepping()) {
      return;
    }
    // ⚠️ **小さなダイアログが開いているあいだも動かさない**（成る/成らず・
    // 手順を消す・手順を追加）。局面が変われば `study.ts` が黙って閉じるので、
    // **聞かれている最中に盤が進んで、答えが別の手に効く**ように見える。
    if (document.querySelector(".popup-menu")) {
      return;
    }
    // ⚠️ **モーダル（エンジンと対局）が開いているあいだも動かさない**（裏の盤が動く）。
    if (document.querySelector("dialog[open]")) {
      return;
    }
    // ⚠️ **上下キーを本来の意味で使う相手から奪わないこと。** 数値欄・選択・
    // テキスト欄と、**3 本のスプリットバー**（`role="separator"`。上下キーで
    // 大きさを変える）がそれで、奪うと**掴んでいるつもりの操作が盤を動かす**。
    const el = e.target as HTMLElement | null;
    const tag = el?.tagName ?? "";
    if (
      tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" ||
      el?.isContentEditable || el?.closest('[role="separator"]')
    ) {
      return;
    }
    // ⚠️ **ここまで来たら既定の動作は止める**（パネルが縦にスクロールする）。
    e.preventDefault();
    if (drop) {
      opts.dropCurrent();
      return;
    }
    opts.step(delta);
  };
  document.addEventListener("keydown", studyStep);
}
