// 解析タブの盤の上の 1 行（勝率バー・対局者名）と、黒地の右クリックのメニュー
// （2026-12-06 に `studytab.ts` から切り出した）。
//
// **帯と対局者名を描き、黒地の右クリックで別々に隠す・帯の左右を入れ替える・解析を閉じる。**
// 理由は `_docs/ui/layout-toprow.md` の「隠せる」。
//
// ⚠️ **受け渡しは `StudyTopRowOptions` / `StudyTopRowHandle` だけ**（`followcontrol.ts` と同じ型）。
// ⚠️ **ここは盤の側。候補手も手順も持たない** —— エンジンごとの最善手は側の列から `setScores` で来る
// （切り離すと側の列は別の窓にあるので、そちらの要素をここから触らないこと）。
// ⚠️ **局面があるかは `studyLoaded` で読む**（他の要素の `hidden` から読まない。`studytab.ts` の 1 つで持つ）。
// ⚠️ **閉じる中身（解析と対局を止めてエンジンを手放す）は `studytab.ts` の `closeStudy`**。ここは聞くだけ。
import { Events } from "@wailsio/runtime";
import { SettingsService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { AppSettings } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import type { EngineScore } from "./sidepane";
import { openPopup } from "./popup";
import { isFollowing } from "./followguard";

export interface StudyTopRowOptions {
  // screen はメイン画面（黒地の右クリックを聞く相手）。
  screen: HTMLElement;
  // studyLoaded は解析タブに局面があるか（`studytab.ts` の `studyLoaded`）。
  studyLoaded(): boolean;
  // relayout は盤の上の 1 行が空になった／戻ったとき（盤の大きさが変わる）の後始末。
  // 盤のグリッド・評価値グラフ・縦のスプリットバーの遊びを取り直す。
  // ⚠️ **関数で渡す** —— 盤もグラフも寸法の部品もこれより後で組む（呼ばれるのはいつも組み終わったあと）。
  relayout(): void;
  // closeStudy は「解析を閉じる」を確かめたあと（`studytab.ts` の `closeStudy`）。
  closeStudy(): Promise<void>;
}

export interface StudyTopRowHandle {
  // showPlayers は勝率バーの左右に対局者を出す（局面と一緒に更新する）。
  showPlayers(black: string, white: string, handicap: string): void;
  // setScores は勝率バーの材料（**エンジンごとの最善手**。ドックした側の列か、切り離した窓の `study:scores`）。
  setScores(scores: EngineScore[]): void;
  // apply は盤の上の 1 行の出し入れ（`applyStudyTopRow`。局面の有無が変わったとき）。
  apply(): void;
  // applySettings は設定のうち盤の上の 1 行に効くもの（隠す 2 つと帯の左右。起動直後の形もここで決まる）。
  applySettings(s: AppSettings): void;
  // connectCard は勝率バーのエンジンを側の列のカードに示す口（側の列ができてから繋ぐ）。
  connectCard(fn: (id: string) => void): void;
}

export function mountStudyTopRow(root: HTMLElement, opts: StudyTopRowOptions): StudyTopRowHandle {
  const { screen } = opts;
  const winrateRow = root.querySelector<HTMLDivElement>("#winrate-row")!;
  const playerNames = {
    black: root.querySelector<HTMLElement>("#player-name-black")!,
    white: root.querySelector<HTMLElement>("#player-name-white")!,
  };

  // showPlayers は勝率バーの左右に対局者を出す。
  //
  // ⚠️ **Go 側は空を「先手」「後手」で埋めない**（名前が分かっているのか、
  // 既定を出しているだけなのかが区別できなくなる）。**既定の文言はここが持つ。**
  // ⚠️ **▲△ は名前があっても付ける**（名前だけではどちらか分からない）。
  //
  // ⚠️ **駒落ちでは既定を「下手／上手」にする**（2026-09-12。`StudyState.handicap`
  // が空でなければ駒落ち）。**替わるのは名前が無いときの既定だけ**で、
  // ▲△ も左右も側も動かさない（下手＝先手＝▲のまま）。
  const showPlayers = (black: string, white: string, handicap: string) => {
    const dropped = handicap !== "";
    const blackName = black || (dropped ? "下手" : "先手");
    const whiteName = white || (dropped ? "上手" : "後手");
    playerNames.black.textContent = `▲${blackName}`;
    playerNames.white.textContent = `△${whiteName}`;
    playerNames.black.title = blackName;
    playerNames.white.title = whiteName;
  };

  const winrateBar = root.querySelector<HTMLButtonElement>("#winrate-bar")!;
  const winrateWhite = root.querySelector<HTMLElement>("#winrate-white")!;
  // 今バーに出しているエンジン（**押すと次へ回る**）。
  //
  // ⚠️ **解析をまたいで残すこと。** 連続モードでは 1 手ごとに作り直されるので、
  // 毎回 1 つ目へ戻ると切り替えた意味が無い。
  let winrateEngineId = "";
  // 側の列から届いた**エンジンごとの最善手**。⚠️ **ここで cp から勝率を
  // 計算し直さないこと**（式も定数も Go 側。設定で定数を変えたときに片方だけ古くなる）。
  let winrateScores: EngineScore[] = [];

  // 勝率バーの左右を入れ替えているか（2026-10-02。黒地の右クリック）。
  // 立っていれば**左が先手（赤）・右が後手（青）**。
  //
  // ⚠️ **盤の視点（`studyFlipped`）とは別物。連動させないこと** —— 帯は盤ではなく
  // 横棒なので上下の視点と対応が無い。こちらは「横棒をどちら向きで読みたいか」の好み。
  let winrateFlipped = false;

  // applyWinRateFlip は帯と対局者名の左右を入れ替える（**画面だけ**。保存は呼び出し側）。
  //
  // ⚠️ **対局者名も一緒に動かすこと** —— 名前は帯の左右に並んでいて ▲△ で帯の色と
  // 対応しているので、帯だけ動くと名前が反対側の色の隣に居ることになる。
  // ⚠️ **駒台は動かさない**（盤の一部。遠い側が左上・近い側が右下のまま）。
  // ⚠️ **値の向きは触らない** —— 入れ替えるのは**どちらの端から描くか**（CSS）だけで、
  // `winrateWhite` の幅は後手の勝率のまま。
  const applyWinRateFlip = () => {
    winrateRow.classList.toggle("is-flipped", winrateFlipped);
    playerNames.black.classList.toggle("is-swapped", winrateFlipped);
    playerNames.white.classList.toggle("is-swapped", winrateFlipped);
    // title の並びも見た目の左右に合わせる。
    renderWinRate();
  };

  // 勝率バーに出しているエンジンを**側の列のカードに薄い枠で示す**（2026-10-02）。
  //
  // ⚠️ **選んでいるのはここ**（`winrateEngineId`）で、側の列は言われたカードに
  // 印を付けるだけ。**ドックしている列には直に、切り離した窓には
  // `study:winrate-engine` で**渡す（切り離した窓は切り離す前から生きているので、
  // 変わるたびに送っておけば出たときに揃っている）。
  // ⚠️ **印を付けるのはエンジンが 2 つ以上のときだけ**（1 つなら見れば分かる）。
  // **帯を隠しているあいだも付けない**（見えていない帯の持ち主を示しても意味が無い）。
  // `markWinRateCard` は側の列ができてから差し替える（`studytab.ts` がこれより後で作り、`connectCard` で繋ぐ）。
  let markWinRateCard = (_id: string) => {};
  let winrateMarkSent: string | null = null;
  const syncWinRateMark = () => {
    const one =
      winrateScores.find((e) => e.id === winrateEngineId) ?? winrateScores[0];
    const id = one && winrateScores.length > 1 && !winrateHidden ? one.id : "";
    markWinRateCard(id);
    if (id !== winrateMarkSent) {
      winrateMarkSent = id;
      void Events.Emit("study:winrate-engine", id);
    }
  };

  // renderWinRate は選ばれているエンジンの勝率をバーに描く。
  //
  // ⚠️ **既定は左が後手（青）・右が先手（赤）。符号はここでいじらないこと**
  // （逆に伸びると「エンジンが間違えている」としか読めない壊れ方になる）。
  // **左右の入れ替え**（`winrateFlipped`）は CSS が描く端を変えるだけで、
  // ここが入れる値（後手の幅）は同じ。
  // ⚠️ **出すのは 1 つだけ**（押すと切り替わる）。並べると盤の上に段が積まれて
  // そのぶん盤が小さくなるうえ、**形勢を一目で見るための帯**なので読む対象が増える。
  const renderWinRate = () => {
    const one =
      winrateScores.find((e) => e.id === winrateEngineId) ?? winrateScores[0];
    // **押して切り替えられるのは 2 つ以上あるときだけ。**
    const many = winrateScores.length > 1;
    winrateBar.classList.toggle("is-switchable", many);
    winrateBar.disabled = !many;
    syncWinRateMark();

    if (!one || one.winRate === null) {
      // **まだ値が無いあいだは中立の見た目にして、50% と書かない**
      // ——「互角」と「まだ分からない」は別物。
      winrateBar.classList.add("is-empty");
      winrateWhite.style.width = "50%";
      winrateBar.title = one
        ? `${one.label}: 解析するとここに形勢が出ます`
        : "解析するとここに形勢が出ます";
      return;
    }
    const black = Math.min(Math.max(one.winRate, 0), 1);
    const white = 1 - black;
    winrateBar.classList.remove("is-empty");
    winrateWhite.style.width = `${(white * 100).toFixed(1)}%`;
    // ⚠️ **数字は画面に出さず、カーソルを当てたときだけ出す**（盤の上に文字を
    // 積むと、そのぶん盤が小さくなる）。
    // 並びは見た目の左右に合わせる（入れ替えているなら先手が先）。
    const whiteText = `後手 ${Math.round(white * 100)}%`;
    const blackText = `先手 ${Math.round(black * 100)}%`;
    const head = winrateFlipped
      ? `${blackText} ／ ${whiteText}`
      : `${whiteText} ／ ${blackText}`;
    winrateBar.title =
      `${head}（評価値 ${one.scoreLabel}）／ ${one.label}` +
      (many ? "　押すと別のエンジンに切り替わります" : "");
  };

  // 押すと次のエンジンに切り替える（登録順で回る）。
  winrateBar.addEventListener("click", () => {
    if (winrateScores.length < 2) {
      return;
    }
    const at = winrateScores.findIndex((e) => e.id === winrateEngineId);
    winrateEngineId = winrateScores[(at + 1) % winrateScores.length].id;
    renderWinRate();
  });

  // ---- 勝率バーを隠す（2026-09-10）------------------------------------------
  //
  // **中継を観ながら使うので「評価値を見たくない」場面がある。** 盤の真上の帯は
  // 目に入るのを避けようが無いので、消せるようにした。切り替えるのは
  // **盤の右クリック**（設定タブには置いていない —— 見えているものを消す操作は、
  // その場で切り替えるほうが素直）。
  //
  // ⚠️ **解析は止めない。** 消えるのは帯だけで、候補手も評価値も右の列には
  // 今までどおり出る（**見たくないものだけを消す**）。
  //
  // ⚠️ **帯と対局者名は別々に消せる**（2026-09-10。1 行目に並んでいる 2 つ）。
  // **帯だけ消して名前は残す**（誰の対局かは見ていたい）も、**両方消す**
  // （盤を大きくしたい）も、どちらも普通の使い方なので 1 つにまとめない。
  let winrateHidden = false;
  let playersHidden = false;

  // ⚠️ **`is-toprow-empty` だけはここが持つ**（ほかの `#panel-study` の class と CSS 変数は studylayout.ts）。
  const panelStudy = root;
  // applyStudyTopRow は**盤の上の 1 行**（帯・対局者名）の出し入れ。
  // **画面だけに効かせる**（保存は呼び出し側）。
  //
  // ⚠️ **出す条件をここ 1 か所にまとめてあること。** 「局面がある」と
  // 「隠していない」の掛け算なので、`syncStudyChrome` からもここを呼ぶ ——
  // 2 か所に書くと、**隠したまま別の局面を読み込んだ瞬間に戻る**。
  //
  // ⚠️ **盤の取り分（`--winrate-h`）を返すのは、行が空になったときだけ。**
  // 片方でも出ているなら 1 行目は残るので、引く量だけ減らすと**そのぶん盤が
  // 縦にはみ出す**（対局者名は 24px あり、帯の 34px とほとんど変わらない）。
  const applyStudyTopRow = () => {
    winrateRow.hidden = winrateHidden || !opts.studyLoaded();
    // 帯を隠したらカードの印も外す（出したら戻す）。
    syncWinRateMark();
    playerNames.black.hidden = playersHidden || !opts.studyLoaded();
    playerNames.white.hidden = playersHidden || !opts.studyLoaded();
    // ⚠️ **`studyLoaded` は見ないこと。** 局面が無いあいだも行の高さは
    // 予約したままにする（出たり消えたりすると盤ごと上下に動く）。
    const empty = winrateHidden && playersHidden;
    if (panelStudy.classList.contains("is-toprow-empty") === empty) {
      return;
    }
    panelStudy.classList.toggle("is-toprow-empty", empty);
    // 盤の大きさが変わったので、重ねたグリッドと横の遊びを取り直す
    // （評価値グラフの切り離しと同じ後始末）。
    opts.relayout();
  };

  // askCloseStudy は「解析を閉じる」を押した場所で確かめる（`openPopup`。投了と同じ聞き方）。
  // ⚠️ **初期フォーカスは「やめる」**（Enter の連打で閉じない）。
  const askCloseStudy = (x: number, y: number) => {
    openPopup(x, y, {
      label: "解析を閉じる",
      title: "解析を閉じますか？",
      focus: 1,
      items: [
        // ⚠️ **danger（赤）にしない** —— 赤は元に戻せない操作の色で、こちらは開き直せば続きが出る。
        { label: "閉じる", onPick: () => void opts.closeStudy() },
        { label: "やめる", onPick: () => {} },
      ],
    });
  };

  // 解析タブの**空いているところ**（盤・駒台・帯・右の列のどれでもない黒地）の
  // 右クリックで出すメニュー（2026-09-10）。
  //
  // ⚠️ **盤と駒台の上では出さない。** あちらの右クリックは**掴んだ駒を離す**
  // 操作（2026-08-29）で、指す先を探している最中にメニューが出ると
  // **やめる操作がメニューを閉じる操作に化ける。**
  //
  // ⚠️ **`window.confirm` と同じで、押した場所に出すこと**（`popup.ts`）。
  const openBoardMenu = (x: number, y: number) => {
    // 「解析を閉じる」は局面があるときだけ（中継を追っているあいだは出さない。止めてから閉じる）。
    const closeItems =
      opts.studyLoaded() && !isFollowing()
        ? [{ label: "解析を閉じる", separator: true, onPick: () => askCloseStudy(x, y) }]
        : [];
    openPopup(x, y, {
      label: "盤の表示",
      // ⚠️ **1 つにまとめないこと**（2026-09-10）。**帯だけ消して名前は残す**
      // 使い方があるので、独立したチェック 2 つにしてある。
      items: [
        {
          label: "評価値バー",
          checked: !winrateHidden,
          onPick: () => {
            winrateHidden = !winrateHidden;
            // **先に画面へ効かせる**（押した手応えを保存の往復まで待たせない）。
            applyStudyTopRow();
            // ⚠️ **設定に残すこと** —— 画面の組み方の好みなので、次の起動でも
            // 同じ形で始まってほしい（切り離しと同じ扱い）。
            void SettingsService.SetHideWinRateBar(winrateHidden);
          },
        },
        {
          label: "対局者名",
          checked: !playersHidden,
          onPick: () => {
            playersHidden = !playersHidden;
            applyStudyTopRow();
            void SettingsService.SetHidePlayerNames(playersHidden);
          },
        },
        {
          // 2026-10-02。⚠️ **隠す 2 つとは別のチェック**（帯を消したまま向きだけ
          // 変えても、次に出したときにその向きで出ればよい）。
          label: "評価値バーの左右を反転",
          checked: winrateFlipped,
          onPick: () => {
            winrateFlipped = !winrateFlipped;
            applyWinRateFlip();
            void SettingsService.SetFlipWinRateBar(winrateFlipped);
          },
        },
        // 2026-12-06。⚠️ **表示の切り替えの後ろに置く**（上の 3 つはチェックの行で、こちらは操作）。
        ...closeItems,
      ],
    });
  };

  // isStudyBackdrop は「解析タブの、何も置いていないところを押したか」。
  //
  // ⚠️ **判定は「押した先が入れ物そのものか」で行う。除外リストを持たないこと** ——
  // 盤・駒台・帯・ボタン・右の列・幕はどれも**中身の要素が受ける**ので、入れ物まで
  // 抜けてくるのは何も置いていないところを押したときだけ。除外リストにすると、
  // **行を足すたびに書き足すことになり、書き忘れた場所でだけメニューが出る。**
  //
  // ⚠️ **`#panel-study` の中に限ること。** `.board-area` は訂正タブにもある。
  const isStudyBackdrop = (t: EventTarget | null): boolean => {
    const el = t as HTMLElement | null;
    if (!el?.closest?.("#panel-study")) {
      return false;
    }
    return (
      el.id === "panel-study" ||
      el.id === "study-board-with-hands" ||
      el.classList.contains("board-area")
    );
  };

  screen.addEventListener("contextmenu", (e) => {
    if (!isStudyBackdrop(e.target)) {
      return;
    }
    // ⚠️ **webview の既定メニューは止める**（盤まわりでは意味が無いうえ、
    // こちらのメニューと二重に出る）。
    e.preventDefault();
    openBoardMenu(e.clientX, e.clientY);
  });

  // 設定から入るもの（`studytab.ts` の `applySettings` から）。
  const applySettings = (s: AppSettings) => {
    // ⚠️ **盤の上の 1 行の出し入れも設定から受け取る**（2026-09-10）。切り替えは
    // 黒地の右クリックだが、**起動直後にどちらで始まるかはここで決まる。**
    winrateHidden = !!s.hideWinRateBar;
    playersHidden = !!s.hidePlayerNames;
    applyStudyTopRow();
    winrateFlipped = !!s.flipWinRateBar;
    applyWinRateFlip();
  };

  return {
    showPlayers,
    setScores: (scores) => {
      winrateScores = scores;
      renderWinRate();
    },
    apply: applyStudyTopRow,
    applySettings,
    connectCard: (fn) => {
      markWinRateCard = fn;
    },
  };
}
