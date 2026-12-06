// 詰み探索（2026-09-12。2026-12-06 に `sidepane.ts` から切り出した）。
//
// 解析の行の「詰み」。答えは 1 行の文と、詰みが見つかったら候補手と同じ枠（`sidepaneengines.ts`）。
// ⚠️ **受け渡しは `SidePaneMateOptions` だけ**（`sidepane.ts` が組む。返すものは無い）。
import { AnalyzeService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { AnalyzeLine } from "./analyzeevents";
import type { SidePaneEnginesHandle } from "./sidepaneengines";

export interface SidePaneMateOptions {
  // mateRun は解析の行の「詰み」（`#mate-run`）。
  mateRun: HTMLButtonElement;
  // analyzeStatus は解析の行の下の 1 行（答えを出す）。
  analyzeStatus: HTMLParagraphElement;
  // analyzeSeconds は「考える秒数」の欄（詰み探索にも同じ秒数を渡す）。
  analyzeSeconds: HTMLSelectElement;
  // engines は候補手の枠（詰みを候補手と同じ形で並べる）。
  engines: Pick<SidePaneEnginesHandle, "buildEngineCards" | "engineCards" | "showAnalyzeProgress">;
}

export function mountSidePaneMate(opts: SidePaneMateOptions): void {
  const { mateRun, analyzeStatus, analyzeSeconds } = opts;
  const { buildEngineCards, engineCards, showAnalyzeProgress } = opts.engines;

  // 詰み探索（2026-09-12）。**答えの形が評価値ではない**ので、解析の結果欄ではなく
  // 1 行の文で返し、**詰みが見つかったら手順ツリーへ枝として足す**
  // （`StudyService.AddLine`。候補手の右クリックと同じ入口を使う）。
  //
  // ⚠️ **指さない。** 今見ている局面は動かさない（動くと、解いた局面と盤が食い違う）。
  // ⚠️ **「詰みなし」と「時間切れ」を同じ文言にしないこと** —— 後者は**分からなかった
  // だけ**なので、**時間を伸ばせば答えが変わる**ことが読み取れる言い方にする。
  const solveMate = async () => {
    mateRun.disabled = true;
    analyzeStatus.hidden = false;
    analyzeStatus.textContent = "詰みを探しています…";
    try {
      const r = await AnalyzeService.SolveMate(Number(analyzeSeconds.value) || 0);
      if (r.kind === "mate") {
        // ⚠️ **いきなり手順に足さない**（2026-09-12 にそう直した）。
        // **解析の候補手と同じ枠に出して、足すのは人が選んでから**（右クリック）。
        // 詰将棋では「他の詰み」＝**余詰**で、1 つでもあれば作品としては不完全 ——
        // **並べて見せることに意味がある**（`MultiPV`。エンジンの登録で本数を変える）。
        // ⚠️ **イベントのペイロードの型は手書き**（bindings に出ないもの）なので、
        // **戻り値の型からここで詰め替える**（bindings 側は配列が null になりうる）。
        // 揃えているのは意味があってのことで、**候補手の描画を 2 つ持たない**ため。
        const lines: AnalyzeLine[] = (r.progress?.lines ?? []).map((l) => ({
          rank: l.rank,
          depth: l.depth,
          score: l.score,
          moves: l.moves ?? [],
          text: l.text ?? [],
        }));
        buildEngineCards([
          {
            id: r.engineId ?? "",
            label: r.engine ?? "詰み探索",
            name: r.engine ?? "",
            custom: true,
            // ⚠️ **返ってきた候補の数ではなく、そのエンジンの設定値**
            // （詰みが 1 つしか無ければ 1 本しか返らない）。見出しの「候補 n」の
            // 欄はこの値で開き、**本数を変える入口はそこだけ**（設定タブには無い）。
            multiPv: r.multiPv || 1,
          },
        ]);
        const card = engineCards.get(r.engineId ?? "");
        if (card) {
          card.pending = false;
          showAnalyzeProgress(card, {
            depth: r.progress?.depth ?? 0,
            nodes: r.progress?.nodes ?? 0,
            elapsedMs: r.progress?.elapsedMs ?? 0,
            lines,
          });
        }
        const text = (r.text ?? []).join(" ") || (r.moves ?? []).join(" ");
        const others = lines.length > 1 ? `／ほかに${lines.length - 1}通り` : "";
        analyzeStatus.textContent =
          `詰みました（${r.moves?.length ?? 0}手${others}）: ${text}` +
          `（${r.engine}）。右クリックで手順に足せます`;
      } else if (r.kind === "already") {
        // ⚠️ **手順の無い詰み＝既に詰んでいる**（足すものが無い）。
        analyzeStatus.textContent = `この局面は既に詰んでいます（${r.engine}）`;
      } else if (r.kind === "nomate") {
        analyzeStatus.textContent = `詰みはありません（${r.engine}）`;
      } else if (r.kind === "timeout") {
        analyzeStatus.textContent =
          `時間内に解けませんでした（${r.engine}）。詰みが無いとは限らないので、秒数を伸ばすと変わることがあります`;
      } else {
        analyzeStatus.textContent =
          `このエンジンは詰み探索に対応していません（${r.engine}）。設定タブで詰将棋エンジンを登録してください`;
      }
    } catch (err) {
      analyzeStatus.textContent = `詰みを探せません: ${String(err instanceof Error ? err.message : err)}`;
    } finally {
      mateRun.disabled = false;
    }
  };

  mateRun.addEventListener("click", () => {
    void solveMate();
  });
}
