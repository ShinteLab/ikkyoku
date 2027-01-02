// 解析の結果の枠（エンジンごとのカード）・候補手の選択・折れ線の色・解析結果と手順の境目のバー
// （2026-12-06 に `sidepane.ts` から切り出した）。
//
// ⚠️ **解析を起こすのはここではない**（`sidepane.ts` の `startAnalyze`）。ここは届いた結果を枠に描き、
// 選んだ候補手を盤へ（`onHint`）、エンジンごとの最善手を勝率バーへ（`onScores`）渡すだけ。
// ⚠️ **受け渡しは `SidePaneEnginesOptions` / `SidePaneEnginesHandle` だけ**（`sidepane.ts` が組む）。
// `engineCards` は同じ Map をそのまま渡す（連続解析・対局・詰み探索が同じ枠を読む。写しを持たない）。
import { SettingsService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type {
  AppSettings,
  EngineSettings,
} from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import type { EngineColorOption } from "../bindings/github.com/ShinteLab/ikkyoku/config/models";
import { openPopup } from "./popup";
import type { AnalyzeLine, AnalyzeProgress } from "./analyzeevents";
import type { EngineScore } from "./sidepane";

// エンジンごとの表示（2026-08-11）。**複数のエンジンが同時に走る**ので、
// 届いたイベントは engineId で振り分ける。**seq だけでは行き先を決められない。**
//
// ⚠️ **エンジンをまたいで結果を合成しないこと**（平均も多数決も取らない）。
// 食い違うところを並べて人が読むのが目的。
export interface EngineCard {
  // label は設定タブで付けた名前。**エンジンが名乗る名前とは別に持つ**
  // （同じ exe を option 違いで 2 つ登録していると、名乗る名前では区別が付かない）。
  label: string;
  // multiPv はこのエンジンの候補手の本数。**一覧の高さを決めるのに要る**
  // （「全て表示」を切り替えたときに、枠を作り直さずに背を変えるため）。
  multiPv: number;
  // custom は label を人が付けたか。**名乗った名前を見出しに足すかの判断**
  // （`showEngineName`）。⚠️ **判断は Go 側の値を使うこと** —— 名前を付けたか
  // どうかは設定が持っている事実で、`label === name` かどうかとは別物。
  custom: boolean;
  // まだ結果が届いていないエンジンか（走っているエンジンの数を数えるのに使う）。
  pending: boolean;
  // 起動〜readyok にかかった時間（done で届く）。**エンジンごとに違う。**
  // ⚠️ **接続を使い回したときは 0**（下の reused）。
  startupMs: number;
  // 繋ぎっぱなしの接続を使い回したか。**startupMs が 0 の理由がこれ。**
  reused: boolean;
  // bestmove はエンジンが返した `bestmove`（done で届く。2026-12-03。エンジンと対局するときに指す手）。
  bestmove: string;
  name: HTMLElement;
  meta: HTMLElement;
  lines: HTMLOListElement;
  error: HTMLElement;
  // best は最後に届いた**順位 1 の候補**（勝率バーが読む）。まだ無ければ null。
  //
  // ⚠️ **バーは 1 本しか出ないが、値はエンジンごとに覚えておくこと。**
  // 押して切り替えた瞬間に、そのエンジンの今の値が出るのが期待どおり
  // （切り替えたら次の更新まで空になる、では比べられない）。
  best: AnalyzeLine | null;
  // id は設定の登録 ID。**選択（下記）がどのエンジンの候補かを指す鍵。**
  id: string;
  // list は今この枠に出ている候補手。**選んだ手を足すときに読む。**
  //
  // ⚠️ **選んだ瞬間の写しを持たないこと。** 読み筋は深さが進むたびに伸びるので、
  // **足すのは押した時点の最新**でなければ「画面に出ているものと違う手順が入る」。
  list: AnalyzeLine[];
}

export interface SidePaneEnginesOptions {
  // host は側の列（`#study-side`。境目のバーの上限を測る相手）。
  host: HTMLElement;
  // analyzeEnginesBox はエンジンの枠を並べる器（`#analyze-engines`）。
  analyzeEnginesBox: HTMLDivElement;
  // analyzeSplit は解析結果と手順の境目のバー（`#analyze-split`）。
  analyzeSplit: HTMLDivElement;
  // analyzeStatus は解析の行の下の 1 行（色・本数の保存に失敗した理由を出す）。
  analyzeStatus: HTMLParagraphElement;
  // onHint / onScores / onSettings は `SidePaneOptions` のもの。
  onHint(usi: string | null): void;
  onScores(scores: EngineScore[]): void;
  onSettings(settings: AppSettings): void;
  // analyzeRunning は解析が走っているか（持ち主は `sidepane.ts`）。
  analyzeRunning(): boolean;
  // startAnalyze は解析を起こし直す（本数を変えたとき）。
  startAnalyze(): Promise<void>;
  // playing はエンジンと対局しているか（候補手の右クリックの「手順を指す」を出さない）。
  playing(): boolean;
  // startSelfPlay は候補手の右クリック →「手順を指す」（`sidepanerun.ts`）。
  startSelfPlay(engineId: string, move: string): void;
  // addLineToStudy は候補手の右クリック →「手順を追加」（`sidepane.ts`）。
  addLineToStudy(engineId: string, moves: string[]): Promise<void>;
}

export interface SidePaneEnginesHandle {
  // engineCards は今の解析に参加しているエンジンの枠（鍵は登録 ID）。
  engineCards: Map<string, EngineCard>;
  // engineNames は設定タブで付けた名前（鍵は登録 ID）。
  engineNames: Map<string, string>;
  // engineOf は手順リストの「誰が言った手か」の色と名前（`mountMoveList` に渡す）。
  engineOf(engineId: string): { color: string; label: string };
  // pushScores はエンジンごとの最善手を勝率バーへ渡す。
  pushScores(): void;
  // reserveLines は枠がまだ無いときの一覧の高さを取り直す。
  reserveLines(): void;
  // buildEngineCards は解析に参加するエンジンぶんの枠を作り直す。
  buildEngineCards(
    engines: { id: string; label: string; name: string; custom: boolean; multiPv: number }[],
  ): void;
  // showEngineName はエンジンが名乗った名前を見出しに足す。
  showEngineName(card: EngineCard, name: string): void;
  // showAnalyzeProgress は届いた途中経過（と結果）を枠に描く。
  showAnalyzeProgress(card: EngineCard, p: AnalyzeProgress["progress"]): void;
  // clearResult は枠・選択・盤の矢印・勝率バーを空に戻す（局面が変わったとき）。
  clearResult(): void;
  // isRegular は普段の解析に出すエンジンか（設定の「解析に使う」。対局の相手だけのものは false）。
  isRegular(id: string): boolean;
  // dropCard はエンジン 1 つの枠を外す（対局が終わったあとの、対局の相手だけだったエンジン）。
  dropCard(id: string): void;
  // paintEngineColors は見出しの色見本を今の色に塗り直す。
  paintEngineColors(): void;
  // setEngines は設定（色・名前・候補手の本数・選べる色）を入れ直す。
  setEngines(engines: EngineSettings[], colors: EngineColorOption[]): void;
  // setWinRateEngine は勝率バーに出しているエンジンの枠に印を付ける（空なら外す）。
  setWinRateEngine(id: string): void;
}

export function mountSidePaneEngines(opts: SidePaneEnginesOptions): SidePaneEnginesHandle {
  const {
    host, analyzeEnginesBox, analyzeSplit, analyzeStatus, onHint, onScores, onSettings,
    analyzeRunning, startAnalyze, playing, startSelfPlay, addLineToStudy,
  } = opts;

  // エンジンごとの枠（`EngineCard`。鍵は登録 ID）。
  const engineCards = new Map<string, EngineCard>();

  // pushScores は**エンジンごとの最善手**を呼び出し側へ渡す（勝率バーの材料）。
  // ⚠️ **候補手の一覧を更新するのと同じ 1 か所から呼ぶこと** ——
  // 別々に更新すると、バーと評価値の数字が食い違う。
  const pushScores = () => {
    onScores(
      [...engineCards.values()].map((c) => ({
        id: c.id,
        label: c.label,
        winRate: c.best ? c.best.score.winRate : null,
        scoreLabel: c.best ? c.best.score.label : "",
      })),
    );
  };

  // エンジンの色（評価値グラフの折れ線・見出しの色見本）。**2026-08-14。**
  //
  // ⚠️ **色はエンジンの登録に紐づく**（以前は「グラフに登場した順」で決めていた）。
  // 複数のエンジンを並べて読むのがこの画面の目的なので、**どの線がどのエンジンか**は
  // 見た目で覚えるもの。並べ替えたり 1 つ外したりするたびに色が入れ替わると、
  // **前に見ていた線と同じ色が別のエンジンを指す**ことになる。
  //
  // ⚠️ **決めるのは Go 側**（`SettingsService`。既定色の解決も向こう）。ここは
  // 受け取った写しで、**フロントに色の表を持たないこと**（2 か所に持つと、
  // 選べる色と既定で付く色が食い違う）。
  const engineColors = new Map<string, string>();
  // 設定タブで付けた名前（**色の丸のツールチップ**に出す。色だけでは読めない人が居る）。
  const engineNames = new Map<string, string>();
  // 候補手の本数（**解析に使うエンジンだけ**）。⚠️ **一覧に確保する高さを決めるのに要る**
  // ——本数はエンジンごとに違うので、**一番多いもの**に合わせる（`reserveLines`）。
  const engineMultiPV = new Map<string, number>();
  let engineColorOptions: EngineColorOption[] = [];
  // 設定に無いエンジンの色。**普通は通らない**（一覧に無いものは解析にも出ない）。
  const UNKNOWN_ENGINE_COLOR = "#b8c0d0";
  const colorOf = (engineId: string) => engineColors.get(engineId) ?? UNKNOWN_ENGINE_COLOR;
  // engineOf は手順リストの「誰が言った手か」の見た目（`study.ts` に渡す）。
  //
  // ⚠️ **色は折れ線と同じ 1 か所から引くこと**（違う色になったら、丸と線を
  // 結び付けられないので出す意味が無い）。
  const engineOf = (engineId: string) => ({
    color: colorOf(engineId),
    // 一覧から消えたエンジンでも丸は残る（手順のほうが長生きする）。**id を出す**
    // —— 空にすると「誰かが言った手」とだけ分かって誰かが分からない。
    label: engineNames.get(engineId) || engineId,
  });

  // 見出しの色見本を今の色に塗り直す。**枠を作り直さない**
  // （色を変えただけで候補手の一覧が消えると、何が起きたのか分からない）。
  const paintEngineColors = () => {
    for (const el of analyzeEnginesBox.querySelectorAll<HTMLElement>(".analyze-engine")) {
      const dot = el.querySelector<HTMLElement>(".analyze-engine-color");
      if (dot) {
        dot.style.background = colorOf(el.dataset.id ?? "");
      }
    }
  };

  // 勝率バーに出しているエンジン（2026-10-02。**空なら印を付けない**）。
  //
  // ⚠️ **ここで選ばないこと** —— どれをバーに出すかは盤の側（`studytab.ts` の
  // `winrateEngineId`）が持っていて、ここは**言われた id のカードに薄い枠を付けるだけ**。
  // 盤は別の窓にありうるので、選択を 2 か所に持つと食い違う。
  // ⚠️ **id で覚えること**（要素を覚えない）。カードは解析のたびに作り直される。
  let winrateMarkId = "";
  const paintWinRateMark = () => {
    for (const el of analyzeEnginesBox.querySelectorAll<HTMLElement>(".analyze-engine")) {
      el.classList.toggle("is-winrate", winrateMarkId !== "" && el.dataset.id === winrateMarkId);
    }
  };

  // 色を選ばせる（見出しの色見本を押したとき）。**押した場所に出す**
  // （`window.confirm` を使わないのと同じ理由。popup.ts に寄せてある）。
  //
  // ⚠️ **入口をここに置いてあるのが要点。** 色を変えたくなるのは
  // **折れ線と候補手を見比べている最中**なので、設定タブまで行かせない。
  const askEngineColor = (id: string, x: number, y: number) => {
    const now = colorOf(id);
    openPopup(x, y, {
      label: "折れ線の色",
      items: [
        ...engineColorOptions.map((c) => ({
          label: c.label + (c.value === now ? "（今の色）" : ""),
          swatch: c.value,
          onPick: () => void setEngineColor(id, c.value),
        })),
        // ⚠️ **既定に戻す口を残すこと。** 既定色は登録順で決まるので、
        // 「元は何色だったか」をユーザーが覚えている必要が無いようにする。
        { label: "既定の色に戻す", onPick: () => void setEngineColor(id, "") },
      ],
    });
  };

  const setEngineColor = async (id: string, color: string) => {
    try {
      onSettings(await SettingsService.SetEngineColor(id, color));
      // ⚠️ **グラフも塗り直すこと**（描き直さないと前の色のまま）。
      // 点を取り直す必要は無いので、今持っているものをそのまま描き直す。
          } catch (err) {
      // ⚠️ **理由は解析タブに出すこと**（設定タブの行ではなく）。押したのは
      // こちらの画面なので、あちらに出しても読まれない。
      analyzeStatus.textContent = String(err instanceof Error ? err.message : err);
      analyzeStatus.hidden = false;
    }
  };

  // 選んでいる候補手（**枝にする相手**。2026-08-13）。
  //
  // ⚠️ **エンジンと順位で指す**（要素を覚えない）。候補の行は `analyze:info` が
  // 届くたびに作り直されるので、**要素を持つとすぐ迷子になる**。
  //
  // ⚠️ **1 つだけ。** エンジンをまたいで複数選べるようにしない —— 足すのは
  // 「この読み筋」という 1 本で、**どれを足したのかが分からなくなる**のが一番困る。
  let selectedLine: { engineId: string; rank: number } | null = null;

  // linesPx は候補 n 本ぶんの一覧の高さ（px）。
  //
  // 1 行 28px + 行間 2px（**CSS の `--analyze-line-h` と揃えること**）。
  //
  // ⚠️ **頭打ちは「全て表示」で変わる**（2026-08-15。**エンジンごと**）:
  //
  //   切（既定）… **3 本ぶん**。溢れたぶんは枠の中でスクロール
  //   入        … **10 本ぶん**（＝選べる本数の上限。事実上「全部出す」）
  //
  // **既定を低くしてあるのは、枠が縦に伸びると同じ列の手順のリストが短くなるから。**
  // 伸ばすのは「今そうしたい」と言ったときだけにする。
  // ⚠️ **設定に無い本数（手で書いた 20 など）でもここで止まる** —— 止めないと
  // 枠が画面いっぱいまで伸びて、手順が見えなくなる。
  const LINES_CAP = 3;
  const LINES_CAP_ALL = 10;
  const linesPx = (n: number, all: boolean) => {
    const want = Math.min(Math.max(n || 1, 1), all ? LINES_CAP_ALL : LINES_CAP);
    return want * 28 + (want - 1) * 2;
  };

  // 「全て表示」の状態（エンジンごと）。**画面だけの状態**（`config.json` には
  // 持たない。視点・グラフの高さと同じ扱い）。
  //
  // ⚠️ **既定は入**（2026-08-15）。**読ませた候補は全部見えているのが素直**で、
  // 隠すほうが「今そうしたい」と言う操作。だから**入っていないことだけを覚える**
  // （Map に無い＝入）。
  //
  // ⚠️ **枠は解析のたびに作り直される**ので、**ここで覚えていないと 1 手ごとに
  // 既定へ戻る**（勝率バーで選んだエンジンを覚えているのと同じ理由）。
  const engineShowAll = new Map<string, boolean>();
  const showsAll = (id: string) => engineShowAll.get(id) ?? true;

  // sizeLines は**そのエンジンの本数**で一覧の高さを決める（2026-08-15）。
  //
  // ⚠️ **枠ごとに違ってよい。** 本数がエンジンごとになったので、一番多いものに
  // 揃えると**1 本しか出さないエンジンの下に 3 行ぶんの空白**が残る。
  // ⚠️ **1 つの枠の中では固定であることは変わらない** —— 候補の本数は深さごとに
  // 変わりうるので、届いた数で伸び縮みさせると**そのたびに画面が上下に動く**
  // （連続モードでは 1 手ごとに「消す → 起こす → 結果が届く」を繰り返す）。
  const sizeLines = (card: EngineCard) => {
    card.lines.style.height = `${linesPx(card.multiPv, showsAll(card.id))}px`;
  };

  // reserveLines は**枠がまだ無いとき**の一覧の高さを決める。
  //
  // ⚠️ **`--analyze-lines-h` は既定**（`.analyze-lines` の CSS が読む）。
  // 実際の高さは枠ごとに `sizeLines` が入れる。
  //
  // ⚠️ **枠全体（`--analyze-engines-h`）はここでは触らない**（2026-08-15）。
  // **あれはスプリットバーで人が決める値**になった —— 候補の本数で勝手に動くと、
  // **手で決めた高さが解析のたびに上書きされる**。
  //
  // ⚠️ **:root（documentElement）に入れること**（2026-08-12）。**カスタム
  // プロパティは下へしか継承しない**ので、枠の要素に入れると読めない側が出る。
  const reserveLines = () => {
    const counts = [...engineMultiPV.values()];
    // ⚠️ **既定（＝「全て表示」が入）で見積もること。** 枠の CSS の既定値
    // （`--analyze-card-h` 経由）がこれを読むので、切った状態で見積もると
    // **初回だけ枠が足りない**。
    document.documentElement.style.setProperty(
      "--analyze-lines-h", `${linesPx(Math.max(1, ...counts), true)}px`);
  };

  // ---- 解析結果と手順の境目（スプリットバー。2026-08-15）--------------------
  //
  // **書き換えるのは `--analyze-engines-h` ただ 1 つ**で、余りは手順のリストが
  // もらう（`.study-moves` は `flex: 1 1 0`）。評価値グラフ・解析の列のバーと
  // **同じ形**にしてある（掴む・上下キー・遅れて光る）。
  //
  // ⚠️ **候補の本数では動かさないこと**（2026-08-15 にそう決めた）。動かすと、
  // **手で決めた高さが解析のたびに上書きされる。**
  // 下限はカード 1 つぶん（**2 つ目のエンジンが見えなくても、1 つは読める**）。
  const ANALYZE_H_MIN = 60;
  let analyzeH = 0; // 0 = まだ人が決めていない（CSS の既定に任せる）

  // 上限は**手順のリストに残す最低限**から決める（列の高さは窓で変わるので、
  // px の定数ではなく**その場で測る**）。⚠️ **手順を 0 まで潰させないこと。**
  const analyzeMax = () => {
    const side = host.clientHeight;
    return Math.max(ANALYZE_H_MIN, (side > 0 ? side : window.innerHeight) - 160);
  };

  const setAnalyzeH = (px: number) => {
    const next = Math.min(Math.max(Math.round(px), ANALYZE_H_MIN), analyzeMax());
    if (next === analyzeH) {
      return;
    }
    analyzeH = next;
    // ⚠️ **:root に入れること**（`--analyze-card-h` 経由で他からも読まれる）。
    document.documentElement.style.setProperty("--analyze-engines-h", `${next}px`);
    analyzeSplit.setAttribute("aria-valuenow", String(next));
  };

  // ドラッグ。**下へ引くと解析結果が高くなる**（境目そのものを掴む感覚）。
  // ⚠️ **pointer capture を取ること** —— 掴んだままバーの外へ出るのが普通。
  analyzeSplit.addEventListener("pointerdown", (e) => {
    e.preventDefault();
    analyzeSplit.setPointerCapture(e.pointerId);
    analyzeSplit.classList.add("is-dragging");
    const startY = e.clientY;
    // ⚠️ **起点は「今の実寸」**（まだ人が決めていないときは CSS の既定なので、
    // 変数からは読めない）。測れば、どちらの経路でも掴んだ位置から動く。
    const startH = analyzeEnginesBox.clientHeight;
    const onMove = (ev: PointerEvent) => setAnalyzeH(startH + (ev.clientY - startY));
    const onUp = () => {
      analyzeSplit.classList.remove("is-dragging");
      analyzeSplit.removeEventListener("pointermove", onMove);
      analyzeSplit.removeEventListener("pointerup", onUp);
      analyzeSplit.removeEventListener("pointercancel", onUp);
    };
    analyzeSplit.addEventListener("pointermove", onMove);
    analyzeSplit.addEventListener("pointerup", onUp);
    analyzeSplit.addEventListener("pointercancel", onUp);
  });

  analyzeSplit.addEventListener("keydown", (e) => {
    const step = e.shiftKey ? 32 : 8;
    if (e.key === "ArrowUp") {
      e.preventDefault();
      setAnalyzeH((analyzeH || analyzeEnginesBox.clientHeight) - step);
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      setAnalyzeH((analyzeH || analyzeEnginesBox.clientHeight) + step);
    }
  });

  // 窓が低くなると上限も下がる。**はみ出したままにしないこと**
  // （⚠️ **決めていないうちは触らない** —— 0 を書き込むと下限に張り付く）。
  window.addEventListener("resize", () => {
    if (analyzeH > 0) {
      setAnalyzeH(analyzeH);
    }
  });
  // ⚠️ **取り直すのは `showSettings`**（本数は設定の一部になったので）。
  // ここでの 1 回は、設定が届く前の初期値。
  reserveLines();

  // 解析に参加するエンジンぶんの枠を先に作る。
  //
  // **起動を待っているあいだも見出しを出す**（エンジンによっては評価関数の読み込みで
  // 数秒かかる）。何も出ないと、走っていないのか遅いのかが分からない。
  const buildEngineCards = (
    engines: { id: string; label: string; name: string; custom: boolean; multiPv: number }[],
  ) => {
    // ⚠️ **選択は解析ごとに捨てる**（勝率バーのエンジンとは扱いが違う）。
    // あちらは「どのエンジンを見たいか」という好みなので残すが、こちらは
    // **その局面のその読み筋**を指しているので、持ち越すと中身が別物になる。
    selectedLine = null;
    // ⚠️ **盤の矢印も一緒に消す**（選択を捨てたのに矢印だけ残ると、
    // どの行の手なのかを指すものが画面から消える）。
    onHint(null);
    engineCards.clear();
    analyzeEnginesBox.replaceChildren();
    // ⚠️ **どのエンジンをバーに出すかは呼び出し側が持つ**（2026-09-08）。
    // 盤の上のバーは別の窓にありうるので、ここでは選択を持たない。
    for (const e of engines) {
      const card = document.createElement("section");
      card.className = "analyze-engine";
      card.dataset.id = e.id;
      card.innerHTML = `
        <div class="analyze-engine-head">
          <!-- 折れ線の色（2026-08-14）。**押すと変えられる。**
               ⚠️ **入口をここに置いてあるのが要点** —— 色を変えたくなるのは
               評価値グラフと候補手を見比べている最中なので、設定タブまで
               行かせない。色そのものは**エンジンの登録に紐づく**（並べ替えても
               入れ替わらない）。 -->
          <button class="analyze-engine-color" type="button"
                  title="評価値グラフの折れ線の色を変えます"
                  aria-label="折れ線の色を変える"></button>
          <span class="analyze-engine-name"></span>
          <!-- 候補手の本数（MultiPV。2026-08-15 にここへ移した）。
               ⚠️ **エンジンごとの設定**（速いエンジンは多めに、重いエンジンは 1 本）。
               本数を変えたくなるのは**候補手を読んでいる最中**なので、
               設定タブまで行かせない（折れ線の色と同じ考え方）。
               ⚠️ 対応していないエンジンでは 1 本のまま（異常ではない）。 -->
          <select class="analyze-engine-multipv"
                  aria-label="候補手の本数"
                  title="候補手を何本出させるか（MultiPV）。このエンジンの設定として保存します"></select>
          <!-- 全て表示（2026-08-15）。⚠️ **本数とは別物** —— あちらは
               「何本読ませるか」、こちらは**この枠に何本ぶんの高さを取るか**。
               ⚠️ **エンジンごと**（1 本しか出さないエンジンの枠まで伸ばさない）。
               切のときは 3 件まで（溢れたら枠の中でスクロール）。 -->
          <label class="analyze-engine-all"
                 title="このエンジンの候補手を全部出します（切ると 3 件まで。溢れたぶんは中でスクロール）">
            <input class="analyze-engine-all-input" type="checkbox" />
            <span>全て表示</span>
          </label>
          <span class="analyze-engine-meta note"></span>
        </div>
        <ol class="analyze-lines"></ol>
        <p class="analyze-engine-error note is-caution" hidden></p>
      `;
      const entry: EngineCard = {
        label: e.label,
        multiPv: e.multiPv,
        custom: e.custom,
        pending: true,
        startupMs: 0,
        reused: false,
        bestmove: "",
        name: card.querySelector<HTMLElement>(".analyze-engine-name")!,
        meta: card.querySelector<HTMLElement>(".analyze-engine-meta")!,
        lines: card.querySelector<HTMLOListElement>(".analyze-lines")!,
        error: card.querySelector<HTMLElement>(".analyze-engine-error")!,
        best: null,
        id: e.id,
        list: [],
      };
      // 見出しは**設定タブで付けた名前**。エンジンが名乗る名前（`id name`）は
      // 繋いで初めて分かるので、届いたら括弧で足す（下の showEngineName）。
      showEngineName(entry, e.name ?? "");
      entry.meta.textContent = "エンジンを起動しています…";
      const dot = card.querySelector<HTMLButtonElement>(".analyze-engine-color")!;
      dot.addEventListener("click", (ev) => askEngineColor(e.id, ev.clientX, ev.clientY));
      fillMultiPV(card.querySelector<HTMLSelectElement>(".analyze-engine-multipv")!, e);
      // 「全て表示」。⚠️ **エンジンごと**で、**解析をまたいで残す**
      // （枠は 1 手ごとに作り直されるので、覚えていないと毎回切に戻る）。
      const all = card.querySelector<HTMLInputElement>(".analyze-engine-all-input")!;
      all.checked = showsAll(e.id);
      all.addEventListener("change", () => {
        engineShowAll.set(e.id, all.checked);
        // ⚠️ **枠を作り直さないこと**（読んでいた候補が消える）。背だけ変える。
        sizeLines(entry);
      });
      // ⚠️ **高さはこの枠の本数で決める**（他のエンジンに揃えない。2026-08-15）。
      sizeLines(entry);
      engineCards.set(e.id, entry);
      analyzeEnginesBox.appendChild(card);
    }
    // ⚠️ **作り直したら塗り直すこと**（連続モードでは 1 手ごとにここを通る）。
    paintEngineColors();
    // 勝率バーの印も同じ（覚えているのは id なので、新しいカードに付け直す）。
    paintWinRateMark();
    // 起動を待つあいだの見た目（中立）に戻す。**押せるかどうかもここで決まる。**
    pushScores();
  };

  // 候補手の本数の選択肢（**1〜10**）。
  //
  // ⚠️ **設定ファイルにはこれ以外の値も入りうる**（手で書けば 20 でも通る）ので、
  // **今の値が一覧に無ければ足す** —— 足さないと `select.value` が空になり、
  // **選び直すまで画面が嘘をつく**（設定は 20 なのに 1 に見える）。
  const MULTIPV_CHOICES = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10];

  const fillMultiPV = (sel: HTMLSelectElement, e: { id: string; multiPv: number }) => {
    const now = Math.max(1, e.multiPv || 1);
    const values = MULTIPV_CHOICES.includes(now)
      ? MULTIPV_CHOICES
      : [...MULTIPV_CHOICES, now].sort((a, b) => a - b);
    sel.replaceChildren();
    for (const v of values) {
      const opt = document.createElement("option");
      opt.value = String(v);
      opt.textContent = `候補 ${v}`;
      sel.appendChild(opt);
    }
    sel.value = String(now);
    sel.addEventListener("change", () => {
      void setEngineMultiPV(e.id, Number(sel.value) || 1);
    });
  };

  // 本数を変えたら**その場で保存し、走っていれば解析し直す。**
  //
  // ⚠️ **やり直さないと「選んだのに増えない」**（本数は次の `go` から効くので、
  // 走っている探索は最後まで今の本数のまま）。深さは失うが、
  // **候補を増やしたのは今すぐ見たいから**なので、待たせるほうがおかしい。
  const setEngineMultiPV = async (id: string, n: number) => {
    try {
      onSettings(await SettingsService.SetEngineMultiPV(id, n));
    } catch (err) {
      // ⚠️ **理由は解析タブに出す**（押したのはこちらの画面。設定タブの行に
      // 出しても読まれない）。`setEngineColor` と同じ。
      analyzeStatus.textContent = String(err instanceof Error ? err.message : err);
      analyzeStatus.hidden = false;
      return;
    }
    if (analyzeRunning()) {
      await startAnalyze();
      return;
    }
    // 走っていないときは枠を作り直さないので、**その枠の高さだけここで直す**
    // （結果が出たまま残っているので、作り直すと読んでいたものが消える）。
    // ⚠️ **枠全体の取り分は `showSettings` が `reserveLines` で取り直し済み。**
    const card = engineCards.get(id);
    if (card) {
      card.multiPv = n;
      sizeLines(card);
    }
  };

  // エンジンが名乗った名前を見出しに足す。**設定の名前は消さない**
  // （同じ exe を option 違いで 2 つ登録していると、名乗る名前だけでは区別が付かない）。
  //
  // ⚠️ **人が名前を付けていたら足さない**（2026-08-15）。そう呼びたくて付けた名前
  // なので、**横に別の名前を並べる理由が無い**（prokishi 越しだと `id name` に
  // プラグイン名まで並んで長い）。付けていないときの `label` は既定の解決結果
  // （ファイル名 /「同梱エンジン」）でしかないので、**名乗った名前のほうが情報がある**。
  //
  // ⚠️ **足さない場合も `title` には残すこと** —— 何を名乗ったかは繋いで初めて
  // 分かる情報で、**設定が正しい相手に繋がっているかの唯一の手掛かり**になる。
  const showEngineName = (card: EngineCard, name: string) => {
    const add = name && name !== card.label && !card.custom;
    card.name.textContent = add ? `${card.label}（${name}）` : card.label;
    card.name.title = name ? `${card.label} / エンジンの名乗り: ${name}` : card.label;
  };

  // paintSelection は選んでいる候補だけを光らせる（**作り直さない**）。
  //
  // ⚠️ **全部の枠を見ること。** 選択は 1 つだけなので、**他のエンジンの行から
  // 外す**のもここの仕事（別々に消すと、2 本選ばれているように見える）。
  const paintSelection = () => {
    for (const [id, card] of engineCards) {
      for (const li of card.lines.querySelectorAll<HTMLElement>(".analyze-line")) {
        const rank = Number(li.dataset.rank ?? "0");
        li.classList.toggle(
          "is-selected",
          !!selectedLine && selectedLine.engineId === id && selectedLine.rank === rank,
        );
      }
    }
    // ⚠️ **選んだ候補の 1 手目を盤にも出す**（2026-08-14。移動元 → 移動先の矢印）。
    // **光っている行と盤の矢印は必ず同じ手**でなければならないので、
    // **更新はここ 1 か所**にしてある（別々に呼ぶと食い違う）。
    onHint(selectedMoves()[0] ?? null);
  };

  // selectLine は候補手を選ぶ（**同じものをもう一度押したら外す**）。
  //
  // ⚠️ **選ぶだけで、指しも足しもしない。** 足すのは右クリックの「手順を追加」で、
  // **押しただけで手順が伸びない**というこの一覧の約束は変わらない。
  const selectLine = (engineId: string, rank: number) => {
    const same = selectedLine?.engineId === engineId && selectedLine.rank === rank;
    selectedLine = same ? null : { engineId, rank };
    paintSelection();
  };

  // selectedMoves は選んでいる候補の**今の**読み筋（無ければ空）。
  const selectedMoves = (): string[] => {
    if (!selectedLine) {
      return [];
    }
    const card = engineCards.get(selectedLine.engineId);
    return card?.list.find((l) => l.rank === selectedLine?.rank)?.moves ?? [];
  };

  const showAnalyzeProgress = (card: EngineCard, p: AnalyzeProgress["progress"]) => {
    const lines = p.lines ?? [];
    // 盤の上の勝率バーは**最善手（順位 1）の評価値**で描く（評価値グラフに
    // 残すのと同じ値）。⚠️ **候補手の一覧と同じ 1 か所で更新すること。**
    // **値はエンジンごとに覚え、描くのは今選ばれている 1 つだけ**（押すと変わる）。
    card.best = lines[0] ?? null;
    // ⚠️ **選んだ相手を引くのに要る**（読み筋は深さが進むと伸びるので、
    // **足すのは押した時点の最新**）。
    card.list = lines;
    pushScores();
    card.lines.replaceChildren();
    for (const [i, l] of lines.entries()) {
      const li = document.createElement("li");
      // ⚠️ **2 番手以降は一段小さく出す**（`is-sub`）。最善手と同じ大きさで
      // 並べると、どれが 1 番手なのかが順番でしか分からない。
      // 小さくするのは**評価値と次の 1 手だけ** —— その先の読み筋はもともと
      // 小さいので、そちらまで変えると 1 番手の行と揃わなくなる。
      li.className = i === 0 ? "analyze-line" : "analyze-line is-sub";
      // ⚠️ **順位を持たせること**（選択は「エンジン + 順位」で指す。要素は
      // `analyze:info` のたびに作り直されるので覚えられない）。
      li.dataset.rank = String(l.rank);
      li.classList.toggle(
        "is-selected",
        selectedLine?.engineId === card.id && selectedLine.rank === l.rank,
      );

      const score = document.createElement("span");
      score.textContent = l.score.label;
      // 先手が良ければ青、後手が良ければ橙。**符号は Go 側が先手視点に揃えてある。**
      const side = l.score.mate !== 0 ? l.score.mate : l.score.cp;
      score.className =
        "analyze-score" + (side > 0 ? " is-black" : side < 0 ? " is-white" : "");

      // ⚠️ **読み筋の長さはエンジン次第。** 深さより短いこともあるので、
      // 深い読み筋があるかのように見せないこと（無ければ何も出さない）。
      //
      // 出すのは日本語表記（text）。⚠️ **text が無いときに moves へ落とさないこと** ——
      // Go 側は変換に失敗した手も USI のまま text に入れて返すので、text が空なのは
      // 「読み筋そのものが無い」ときだけ。落とすと、古い Go と繋いだときに
      // 静かに USI 表記へ戻る（気づけない）。
      const text = l.text ?? [];

      // **次の 1 手だけ評価値と同じ大きさで出す。** 読むのはほぼ「今この評価値が
      // 付いているのはどの手か」なので、そこだけ拾えれば足りる。以降の手は
      // **手順の裏付け**として小さいまま並べる（読み筋が長くても場所を取らない）。
      const first = document.createElement("span");
      first.className = "analyze-first";
      first.textContent = text[0] ?? "";

      const moves = document.createElement("span");
      moves.className = "analyze-moves";
      moves.textContent = text.slice(1).join(" ");
      // USI 表記はツールチップに残す（エンジンの出力をそのまま確かめたいとき用）。
      // ⚠️ **深さは候補ごとに違うことがある**（MultiPV は順位ごとに別々の info が
      // 来て、進み方も揃わない）。見出しの「深さ」は一番深いところなので、
      // その候補がどこまで読まれた答えなのかはここで確かめられるようにする。
      const usi = l.moves?.join(" ") ?? "";
      // ⚠️ **日本語の読み筋もツールチップに入れること**（2026-08-12）。解析の結果は
      // 盤の右の細い列に入ったので、**長い読み筋は行から溢れて省略される**。
      // 溢れたぶんを読む手段がここしか無い。
      const hint =
        (l.depth > 0 ? `深さ ${l.depth}　` : "") + (text.join(" ") || usi) +
        (text.length > 0 && usi ? `\n${usi}` : "");
      first.title = hint;
      moves.title = hint;

      // ⚠️ **左クリックは「選ぶ」だけ**（2026-08-13）。**指さない・足さない。**
      //
      // ここに並んでいるのは**エンジンが読んだ枝**であって、本譜（＝実際に現れた
      // 指し手）ではない。**押しただけで手順が伸びる**と、枝と本譜の区別が
      // 曖昧になる（2026-08-12 に「押すと指す」を外したのはそのため）。
      // **辿るのは盤の上で駒を動かす操作。**
      //
      // **選ぶ意味は「これを枝にする」** —— 選んでから右クリックで足す。
      // ⚠️ **もう一度押したら外れること**（選びっぱなしにさせない）。
      li.addEventListener("click", () => selectLine(card.id, l.rank));
      //
      // ⚠️ **右クリックで「手順を追加」**（2026-08-13）。読み筋を**枝として**
      // 木に足す —— 指すのではないので、**今見ている局面は動かない**
      // （動くと走っている解析が別の局面のものになり、候補を続けて足せない）。
      // ⚠️ **候補が本譜と同じ手なら枝を増やさず、食い違うところで枝になる。**
      // その判断は Go 側（`StudyService.AddLine`）で、**フロントで手順を
      // 突き合わせないこと。**
      li.addEventListener("contextmenu", (e) => {
        // ⚠️ **webview の既定メニューを止める**（手順リスト・訂正の盤と同じ）。
        e.preventDefault();
        // ⚠️ **右クリックした行を選んでおくこと。** 別の行が選ばれたまま
        // メニューが出ると、**光っている行と足す行が食い違う。**
        if (selectedLine?.engineId !== card.id || selectedLine.rank !== l.rank) {
          selectedLine = { engineId: card.id, rank: l.rank };
          paintSelection();
        }
        // ⚠️ **足すのは「今選ばれている行の、今の読み筋」**（`selectedMoves`）。
        // 閉じ込めた `l` を使わないこと —— あれは**この行を描いた時点**の写しで、
        // 読み筋は深さが進むと伸びるので、**画面に出ているものと違う手順が入る。**
        const usis = selectedMoves();
        if (usis.length === 0) {
          return;
        }
        openPopup(e.clientX, e.clientY, {
          label: "候補手",
          items: [
            {
              label: `手順を追加（${usis.length}手）`,
              kind: "primary",
              onPick: () => void addLineToStudy(card.id, usis),
            },
            // ⚠️ **「追加」と「指す」は別物。** 上は**読み筋をまるごと枝にする**
            // （盤は動かない）、こちらは**この 1 手目を指して、そこから
            // このエンジンに指し継がせる**（盤が動き続ける）。
            // **どちらも同じ行から選べること**が大事 —— 読んでいる候補に対して
            // 「足すか、辿らせるか」を、その場で決められる。
            // ⚠️ **エンジンと対局しているあいだは出さない**（2026-12-03。どちらも局面を動かす）。
            ...(playing() ? [] : [{
              label: "手順を指す（止めるまで指し継ぐ）",
              onPick: () => startSelfPlay(card.id, usis[0]),
            }]),
          ],
        });
      });
      li.title =
        "クリックで選択（その手を盤に矢印で出します）／" +
        "右クリックでこの読み筋を枝として手順に足せます";
      li.append(score, first, moves);
      card.lines.appendChild(li);
    }

    const parts = [`深さ ${p.depth}`];
    if (p.nodes > 0) {
      parts.push(`${p.nodes.toLocaleString()} ノード`);
    }
    parts.push(`${(p.elapsedMs / 1000).toFixed(1)} 秒`);
    // 起動にかかった時間。**エンジンごとに違う**（NNUE を読むものは数秒かかる）ので
    // その行に出す。これが見えないと「遅い理由」が分からない。
    //
    // ⚠️ **接続を使い回したときは 0**（＝払っていない。「速かった」ではない）ので、
    // **0 を「起動 0.0 秒」と書かないこと** —— 意味が 2 通りになって読めなくなる。
    // **その場合は何も書かない**（2026-08-15。以前は「接続を使い回し」と出していたが、
    // **2 回目以降は毎回そうなる**ので、常に出ている文字になっていた）。
    // ⚠️ **区別そのものは捨てない** —— ツールチップには残す。
    if (card.startupMs > 0) {
      parts.push(`起動 ${(card.startupMs / 1000).toFixed(1)} 秒`);
    }
    card.meta.textContent = parts.join(" / ");
    card.meta.title = card.reused
      ? `${parts.join(" / ")}（繋ぎっぱなしの接続を使い回したので、起動を払っていません）`
      : parts.join(" / ");
    // ⚠️ **深さが進むと読み筋は伸び、1 手目も変わりうる。** 盤に出している矢印は
    // **今の読み筋の 1 手目**でなければ、光っている行と食い違う。
    onHint(selectedMoves()[0] ?? null);
  };

  // clearResult は**局面が変わったとき**に枠を空に戻す（`sidepane.ts` の `clearAnalyzeResult` から）。
  const clearResult = () => {
    // ⚠️ **選択も捨てる。** 候補は局面ごとの答えなので、局面が変わったあとも
    // 選ばれたままだと**別の局面の読み筋を足す**ことになる。
    selectedLine = null;
    // ⚠️ **盤の矢印も一緒に消すこと。** 別の局面の候補手が盤に残っていると、
    // **今の局面の読み筋として読まれる**（勝率バーを空に戻すのと同じ理由で、
    // むしろこちらのほうが盤の上にあるぶん目に入る）。
    onHint(null);
    engineCards.clear();
    analyzeEnginesBox.replaceChildren();
    // ⚠️ **勝率バーも一緒に空に戻すこと。** 別の局面の勝率が盤の上に残っていると、
    // **今の盤の形勢として読まれる**（評価値の一覧を消すのと同じ理由で、
    // むしろこちらのほうが目に入る位置にある）。
    // ⚠️ **枠は消さない**（`renderWinRate` が中立の見た目に戻すだけ）——
    // 盤の真上なので、出たり消えたりすると盤ごと動く。
    pushScores();
  };

  // dropCard は枠を 1 つだけ外す（ほかのエンジンの結果は残す）。
  // ⚠️ **その枠の候補を選んでいたら、選択と盤の矢印も捨てる**（`clearResult` と同じ理由）。
  const dropCard = (id: string) => {
    if (!engineCards.delete(id)) {
      return;
    }
    if (selectedLine?.engineId === id) {
      selectedLine = null;
      onHint(null);
    }
    analyzeEnginesBox.querySelector(`.analyze-engine[data-id="${CSS.escape(id)}"]`)?.remove();
    pushScores();
  };

  return {
    engineCards,
    engineNames,
    engineOf,
    pushScores,
    reserveLines,
    buildEngineCards,
    showEngineName,
    showAnalyzeProgress,
    clearResult,
    isRegular: (id) => engineMultiPV.has(id),
    dropCard,
    paintEngineColors,
    setEngines(engines: EngineSettings[], colors: EngineColorOption[]) {
      engineColors.clear();
      engineNames.clear();
      engineMultiPV.clear();
      for (const e of engines) {
        engineColors.set(e.id, e.color);
        engineNames.set(e.id, e.name);
        // ⚠️ **数えるのは「解析に使う」ものだけ**（外した登録の本数で高さを取ると、
        // 出てこない候補手のぶん枠が余る）。
        if (e.enabled && !e.disabled) {
          engineMultiPV.set(e.id, e.multiPv);
        }
      }
      engineColorOptions = colors;
      // ⚠️ **候補手の高さもここで取り直す**（本数は設定の一部）。
      reserveLines();
    },
    setWinRateEngine(id: string) {
      if (id === winrateMarkId) {
        return;
      }
      winrateMarkId = id;
      paintWinRateMark();
    },
  };
}
