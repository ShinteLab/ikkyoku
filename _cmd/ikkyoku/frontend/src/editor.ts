// 訂正 UI（Phase 5 の必須コンポーネント）。**訂正タブの中身。**
//
// ⚠️ **訂正モードのトグルは無い（2026-08-10）。訂正タブに居ること自体が訂正モード。**
// 以前は盤面タブ 1 枚の中で「訂正する ⇄ 盤面を確定する」を切り替えており、
// **同じ盤に「自由編集」と「確定した局面」の 2 つの意味**が乗っていた。タブを
// 分けたので、出口は「この局面を解析する」（＝解析タブへ写しを渡す）だけになった。
// **ここにモードを戻さないこと。**
//
// **「存在するはずの駒」を中心に回す。** 将棋の駒は先後合わせて枚数が決まっているので、
// 「盤上に何枚あるか」ではなく「**あと何枚あるはずか**」を駒箱に出す。認識は
// **余計な駒を作る**（実測で香が 11 枚）ので、過剰は駒箱側に負の数（"+2 多い"）として
// 出して、盤から外す先を用意する。
//
// 操作はドラッグ＆ドロップが主:
//
//   足りない駒 → 盤   置く（先手の駒として置く。右クリックで後手に）
//   足りない駒をクリック  掴む。**盤を押すたびに置く**（掴んだまま。Esc で離す）
//   盤 → 盤外        外す（**どこにも落とさなければ捨てる**。先後は決めない）
//   盤 → 盤           動かす（**移動先に駒があれば入れ替わる**。取るのではない）
//   盤 → 駒台         外して、その側の持ち駒にする（**外すのと先後を決めるのが 1 操作**）
//   駒台 → 盤         打つ（その側の駒台にある駒だけ）
//   盤 → 足りない駒   先後を決めずに外す（**認識が作った余計な駒を消す操作**）
//   駒台 ⇄ 駒台       持ち主を変える
//   右クリック        1 マスを回す（先手不成 → 先手成 → 後手不成 → 後手成 → …）
//
// **先後と成/不成を左右のクリックに分けない。** マスに対してやりたいことはこの
// 4 通りしかないので、1 つの操作で回すほうが覚えることが少ない。
//
// **置き場は 3 つ: 先手の駒台・後手の駒台・「足りない駒」。** 盤に無い駒は駒数保存則から
// どちらかの駒台にあるはずだが、**どちらかは盤面からは決まらない**（設計原則5）ので、
// 決まるまで「足りない駒」に居る。決まるまで SFEN は組み上がらない。
//
// ⚠️ **その逆算が成り立たない局面がある**（駒落ち・詰将棋。2026-09-12）。落とした駒は
// どちらの駒台にも無いので、逆算したままだと**未決が永久に消えず確定できない**。
// そのため枠の中に**「手合割」のチェック**（`#edit-handicap` →
// `PositionService.SetHandsFixed`）を置いてあり、入れると 3 つめの置き場は
// **「使わない駒」**（この対局に存在しない駒）になる。**置き場の数は 3 つのまま。**
//
// ⚠️ **手合割では側の呼び名が「下手 / 上手」に替わる**（`sideName`）。手番のボタンも
// 目線のボタンも手番マークのツールチップも**この 1 つの値を見る**こと ——
// 「手前: 先手」のままだと、下手を持っているのにどちらを選べばよいか分からない。
//
// **駒種ごとの見本（駒箱）は置かない。** 置きたい駒は必ず「足りない駒」として現れる
// （認識が駒種を間違えていれば、正しいほうの駒が足りなくなる）ので、見本は重複になる。
//
// **盤の描画は `<shogi-board>`（core/web）のまま。** 訂正用に盤を描き直さない
// （描画が 2 実装になると、訂正中と確定後で見た目が変わる）。当たり判定は
// 透明な 9x9 のグリッドを**その上に重ねて**取る。重ね方は座標を持たない
// パーセント指定なので、盤の表示サイズが変わっても付いてくる。
//
// **状態は Go 側（PositionService）が持つ。** ここは操作を送って、返ってきた
// EditState をそのまま描くだけ。フロントに局面の写しを持つと、ずれたときに
// どちらが本当か分からなくなる。
import { PositionService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { EditState, EditCell } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import { mountEditorGrid } from "./editorgrid";
import { mountEditorHands } from "./editorhands";
import { mountEditorDrag } from "./editordrag";

// 手番。Go 側（position.Turn）と同じ値。
const TURN_UNKNOWN = 0;
const TURN_BLACK = 1;
const TURN_WHITE = 2;

const RANK_KANJI = ["一", "二", "三", "四", "五", "六", "七", "八", "九"];
const cellLabel = (rank: number, file: number) => `${9 - file}${RANK_KANJI[rank] ?? "?"}`;

export interface EditorHandle {
  // load は認識結果（盤面部分の SFEN）を読み込んで訂正を始める。撮るたびに呼ぶ。
  load(boardSFEN: string): Promise<void>;
  // loadHandicap は**手合割の初期局面**から並べ始める（独自ハンデ。2026-09-12）。
  //
  // ⚠️ **画像の無い局面が訂正タブに入る唯一の口。** 撮った画像・認識の情報・
  // 学習への送信は**呼び出し側が片付けること**（こちらは画像を知らない）。
  loadHandicap(handicap: string): Promise<void>;
  // loadEmpty は**空の盤**から並べ始める（詰将棋。2026-09-12）。
  //
  // ⚠️ **手番は攻方＝先手で始まる**（Go 側が決めている）。画像の後片付けは
  // `loadHandicap` と同じで呼び出し側。
  loadEmpty(): Promise<void>;
  // clear は局面が無い状態に戻す（撮る前の表示）。
  clear(): void;
  // relayout は盤に重ねるグリッドを置き直す。
  //
  // ⚠️ **訂正タブを開いた瞬間に呼ぶこと。** グリッドの位置は `getScreenCTM()` で
  // 測っているが、**`display: none` の中では CTM が取れない**（隠れているパネルの
  // 中では null が返る）。タブで隠している以上、開いたときに測り直さないと
  // グリッドが出ないか、前回の大きさのまま残って**1 マスずれたところを編集する**。
  relayout(): void;
  // release は掴んでいるもの（「足りない駒」のクリックで掴んだ駒・引きかけの
  // ドラッグ）を離す。
  //
  // ⚠️ **訂正タブを離れるときに呼ぶこと。** 掴んだままタブを移ると、
  // **見えない盤に対して掴んだ状態**が残り、カーソルには駒の絵が付いてくる。
  release(): void;
  // showViewpoint は**訂正タブの外で変わった目線**を描く（中継を追うときの「目線を変えて追い直す」。2026-12-27）。
  // ⚠️ **局面を載せていなければ何もしない**（次に載せたときの状態に入っている）。
  showViewpoint(next: EditState): void;
}

export interface EditorOptions {
  // stage は <shogi-board> を包む要素。ここにグリッドを重ねる。
  stage: HTMLElement;
  // handSlots は駒台と「足りない駒」を置く場所。**後手は盤の左上、先手は右下**
  // (実際の将棋盤と同じ並び)で、足りない駒は**先手の駒台の上**。
  // 位置は CSS(.board-with-hands のグリッド)が決めるので、ここは中身を入れるだけ。
  handSlots: { black: HTMLElement; white: HTMLElement; missing: HTMLElement };
  // panel は訂正ツールバーを置く場所。
  panel: HTMLElement;
  // confirmHost は「この局面を解析する」を置く場所（**一番下**）。
  //
  // ⚠️ **手番より上に戻さないこと**（2026-08-18 に移した）。**手番を決めないと
  // 解析できない**のに、その手番より上にボタンがあるのは順序として逆。
  confirmHost: HTMLElement;
  // viewHost は「目線」のボタンを置く場所（**盤のすぐ下**）。
  //
  // ⚠️ **手番と同じ行に並べないこと**（2026-08-18 に `.edit-meta` から出した）。
  // 「目線」と「手番」は**別の事実**（どちら側から写したか / どちらが指す番か）
  // なのに、同じ見た目のボタンが隣り合っていると同じものの選択肢に見える。
  viewHost: HTMLElement;
  // resetButton は「認識結果に戻す」。**訂正した内容を捨てる操作**なので、盤の近くの
  // ツールバーではなく右上に離してある(押し間違い対策)。置き場所は呼び出し側が持つ。
  resetButton: HTMLButtonElement;
  // onState は操作のたびに呼ばれる。盤・SFEN・警告の表示は呼び出し側（edittab）が持つ。
  onState(state: EditState | null): void;
  // onConfirm は「この局面を解析する」が押されたときに呼ばれる。
  //
  // **訂正タブの唯一の出口。** ここから先（確定した局面を解析タブへ渡す・タブを
  // 移る）は呼び出し側（edittab と mainscreen の adoptToStudy）の仕事で、**この UI は確定の可否を判定しない**
  // （手番や駒台の先後が未決かどうかは Go 側の StudyService.Adopt が言う。
  // フロントで同じ判定を書くと 2 か所に散る）。
  //
  // follow が真なら「そのまま追跡」（2026-10-08）—— 解析タブへ渡したあと、
  // **そのまま中継を追い始める**（盤の下の「中継を追う」を押すのと同じ）。
  onConfirm(follow: boolean): void;
  // onError は操作が通らなかったときの理由（「移動元が空マスです」など）。
  onError(message: string): void;
}

export function mountEditor(opts: EditorOptions): EditorHandle {
  const {
    stage,
    panel,
    viewHost,
    confirmHost,
    handSlots,
    resetButton: resetBtn,
    onState,
    onConfirm,
    onError,
  } = opts;

  // ---- 盤に重ねるグリッドと視点は `editorgrid.ts`（2026-12-06 に分けた） ----
  const { grid, cells, flipped, layoutGrid } = mountEditorGrid(stage);

  // ⚠️ **「訂正する」のトグルは置かない。** 訂正タブに居ること自体が訂正モード。
  //
  // ⚠️ **出口（「この局面を解析する」）はここではなく `confirmHost`**（2026-08-18 に
  // panel の先頭から一番下へ移した）。**手番を決めないと解析できない**のに、
  // その手番より上にボタンがあるのは順序として逆だった。下の並びを崩さないこと:
  //
  //     手番・手数 → SFEN → 訂正データを送信 → この局面を解析する
  //
  // （SFEN は手番が決まって初めて組み上がり、送信はその SFEN を送り、
  //   解析はそこまでが済んで初めて押せる。**上から順に効く**）。
  panel.innerHTML = `
    <div id="edit-body" class="edit-body">
      <div class="edit-meta">
        <span class="field-label">手番</span>
        <div class="turn-group" role="group" aria-label="手番">
          <button class="turn-btn" type="button" data-turn="1">先手番</button>
          <button class="turn-btn" type="button" data-turn="2">後手番</button>
          <button class="turn-btn" type="button" data-turn="0">不明</button>
        </div>
        <span class="field-label">手数</span>
        <input id="edit-movenum" class="movenum" type="number" min="0" step="1" value="0"
               title="0 なら不明。撮った 1 枚からは分からないのが普通です" />
        <span class="note">盤面からは決まりません</span>
      </div>
    </div>
  `;

  // 出口（＝確定して解析タブへ渡す）と、盤の操作の説明。**一番下**（上の ⚠️）。
  confirmHost.innerHTML = `
    <button id="edit-confirm" class="ghost-btn is-primary" type="button">この局面を解析する</button>
    <button id="edit-confirm-follow" class="ghost-btn" type="button">そのまま追跡</button>
    <span class="edit-hint">
      盤 ⇄ 駒台をドラッグ（外すと同時に持ち主が決まる） /
      <strong>「<span id="edit-stock-name">足りない駒</span>」をクリックすると掴んだまま連続で置ける</strong>（残り 0 でも置ける。Esc で離す） /
      盤の外へ放ると外れる /
      右クリックで先後と成・不成を切り替え
    </span>
  `;

  // 目線（2026-08-18 に手番の行から盤の下へ出した）。**撮った画像がどちら側から
  // 写したものか。**
  //
  // ⚠️ **盤の絵は 1 マスも動かない。** 訂正は「見えているものを直す」作業で、
  // 学習ラベルも画素と一致していなければならない。効くのは
  // **解析へ渡す局面を 180 度回すかどうか**だけ。
  //
  // ⚠️ **手番と並べないこと。** 別の事実なのに、同じ見た目のボタンが隣り合うと
  // 同じものの選択肢に見える（実際に紛らわしかった）。**盤の下に 1 つだけ**置き、
  // **押すたびに入れ替わる**形にする（状態は 2 つしかないので選択肢を並べなくてよい）。
  //
  // ⚠️ **ボタンの横に注記を出さないこと**（2026-08-18 に外した）。後手目線のときだけ
  // 文字が増えると、**出たり消えたりするたびにボタンの位置がずれて押しづらい**。
  // 「解析へは反転して送信」は**SFEN の後ろ**に添えてある（edittab の #sfen-note）。
  //
  // ⚠️ **「手合割か」はここに置かない**（2026-09-12 に一度ここへ置いて外した）。
  // あれは**「足りない駒」の枠の意味そのもの**を変えるので、枠の中に置く
  // （`missing-zone`）。ここに並べると、**目線と同じ「画像の話」に見える**うえ、
  // 何が変わるのかが離れていて分からなかった。
  viewHost.innerHTML = `<button id="edit-near" class="ghost-btn" type="button"></button>`;

  // 駒台は盤の脇（後手=左上 / 先手=右下）に置く。**訂正ツールバーの中ではない。**
  // 盤との位置関係そのものが「どちらの駒台か」の説明になるので、離さないこと。
  const handZone = (black: boolean) => {
    const zone = document.createElement("div");
    zone.className = "hand-zone";
    zone.dataset.black = String(black);
    // 手番のマーク（2026-08-13）。**駒台の外側の角に絶対配置**なので、
    // 高さを 1px も食わない（盤が小さくならない）。
    // ⚠️ **常に両側に置いて、手番側だけ光らせる。** 手番側にだけ出すと、
    // 切り替えるたびに駒台の中身が動く（出たり消えたりするものを作らない）。
    // ⚠️ **見出しは「手前 / 奥」**（2026-08-18。以前は「先手 / 後手」）。
    // 訂正タブは**撮った画像を直す面**なので、後手目線では手前に写っているのが
    // 後手 —— そこに「先手の駒台」と書いてあると、**画面が嘘をつく**。
    // 位置なら目線に関わらず必ず正しい。文字は `showHandLabels` が入れる
    // （**表示視点を反転すると手前と奥が入れ替わる**ので、作るときには決まらない）。
    zone.innerHTML =
      `<span class="turn-mark">${black ? "▲" : "△"}</span>` +
      `<span class="hand-zone-label"></span>` +
      `<div class="hand-chips"></div>`;
    (black ? handSlots.black : handSlots.white).appendChild(zone);
    return zone;
  };

  // 足りない駒（盤にも駒台にも無い＝**まだ先後を決めていない**駒）。
  // **先手の駒台の上**に置く。駒種ごとの見本を並べる駒箱は廃した
  // （置きたい駒は「足りない駒」として必ずここに出るので、見本は要らない）。
  const missing = document.createElement("div");
  missing.className = "missing-zone";
  missing.innerHTML =
    `<span class="hand-zone-label">足りない駒</span><div class="missing-chips"></div>`;
  handSlots.missing.appendChild(missing);

  // 「手合割の対局か」のチェック（2026-09-12）。**変えるのはこの枠の意味そのもの**
  // （「まだ持ち主が決まっていない駒」⇄「この対局で使わない駒」）なので、
  // **変わるものの隣**に置く。盤の下の目線の行に置いてみたが、**何が変わるのか
  // 分からない**うえ、目線（撮った画像の話）と同じ種類の設定に見えた。
  //
  // ⚠️ **枠の外（下）に置くこと**（2026-09-12）。中に入れると**歩のチップと
  // 隣り合う**ので、駒を掴むつもりで押し間違える。外に出せば枠と駒台の
  // 隙間に入り、**どちらの操作対象とも重ならない**。
  //
  // ⚠️ **言葉は「手合割」**（「駒台を逆算しない」ではない）。逆算はこちらの都合で、
  // ユーザが知っているのは**駒を落として指す対局かどうか**のほう。
  const handicapLabel = document.createElement("label");
  handicapLabel.className = "handicap-check";
  handicapLabel.innerHTML = `<input id="edit-handicap" type="checkbox" />手合割`;
  handSlots.missing.appendChild(handicapLabel);

  // 「詰将棋」のチェック（2026-09-12）。**手合割の隣、同じ枠の下。**
  //
  // ⚠️ **これも操作ではなく属性。** 入れた瞬間に、盤にも駒台にも無い駒が
  // **全部 玉方（奥）の持駒**になり、**盤を直すたびに追随する**（1 枚外せば
  // その駒がそのまま玉方の持駒に増える）。**まとめて寄せるボタンは要らない**
  // （一度入れて外した —— 押し忘れれば確定できず、押す意味も説明が要った）。
  //
  // ⚠️ **手合割とは排他**（Go 側が外す）。同じ「盤に無い駒」への別の答えなので、
  // **両方入った状態を作らない。**
  const mateLabel = document.createElement("label");
  mateLabel.className = "handicap-check";
  mateLabel.innerHTML = `<input id="edit-mate" type="checkbox" />詰将棋`;
  mateLabel.title =
    "余った駒を全部 玉方（奥）の持駒として扱います。" +
    "手番は攻方（先手）に固定され、目線も先手で固定されます";
  handSlots.missing.appendChild(mateLabel);
  const mateCheck = mateLabel.querySelector<HTMLInputElement>("#edit-mate")!;
  const missingChips = missing.querySelector<HTMLDivElement>(".missing-chips")!;
  // ⚠️ **見出しは手合割かで替わる**（2026-09-12）。手合割では、ここに出ている数の
  // 意味が「まだ持ち主が決まっていない」から**「この対局で使わない」**に変わるので、
  // **文字を替えないと嘘になる。**
  const missingLabel = missing.querySelector<HTMLSpanElement>(".hand-zone-label")!;
  const handicapCheck = handicapLabel.querySelector<HTMLInputElement>("#edit-handicap")!;
  // ⚠️ **説明文の中の枠の名前も一緒に替えること**（下の操作の説明）。
  // 片方だけ替えると、画面に無い名前で操作を説明することになる。
  const stockName = confirmHost.querySelector<HTMLElement>("#edit-stock-name")!;
  handicapLabel.title =
    "駒落ちのように、はじめから盤に無い駒がある対局。" +
    "チェックすると「足りない駒」を「使わない駒」として扱い、局面を確定できます" +
    "（詰将棋もこちら）。盤や駒台は動きません";

  // nearSide は「その駒台が画面の手前にあるか」。**表示視点で入れ替わる**
  // （盤を裏から眺めると、上向きの駒の駒台が奥へ回る）。
  const nearSide = (black: boolean) => black !== flipped();

  // showHandLabels は駒台の見出しを位置で言い直す（手前 / 奥）。
  // ⚠️ **表示視点を切り替えたら呼ぶこと** —— 呼ばないと、入れ替わった駒台に
  // 前の見出しが残る（**位置で説明しているのに位置と食い違う**）。
  const showHandLabels = () => {
    for (const zone of handZones) {
      const label = zone.querySelector<HTMLElement>(".hand-zone-label")!;
      label.textContent = `${nearSide(zone.dataset.black === "true") ? "手前" : "奥"}の駒台`;
    }
  };

  const confirmBtn = confirmHost.querySelector<HTMLButtonElement>("#edit-confirm")!;
  // 「そのまま追跡」（2026-10-08）。出口は同じで、渡したあと中継を追い始めるだけ。
  const confirmFollowBtn = confirmHost.querySelector<HTMLButtonElement>("#edit-confirm-follow")!;
  const body = panel.querySelector<HTMLDivElement>("#edit-body")!;
  const handZones = [handZone(true), handZone(false)];
  const moveNum = panel.querySelector<HTMLInputElement>("#edit-movenum")!;
  const turnBtns = Array.from(panel.querySelectorAll<HTMLButtonElement>(".turn-btn[data-turn]"));
  const nearBtn = viewHost.querySelector<HTMLButtonElement>("#edit-near")!;
  // 目線のボタン 1 つぶんの見た目。**文字がそのまま今の状態**で、押すと反対になる
  // （何が起きるかはツールチップが言う）。
  //
  // ⚠️ **「目線: 先手」ではなく「手前: 先手」**（2026-08-18）。「目線」だと
  // **盤が反転すると思われる** —— この盤は 1 マスも動かない。言っているのは
  // **「手前に写っているのはどちらの駒か」という、撮った画像についての事実**なので、
  // 位置で書く。
  // handicap は**手合割の対局か**（＝ Go 側の `HandsFixed`）。
  //
  // ⚠️ **側の呼び名がまるごと替わる。** 手合割では先手を**下手**、後手を**上手**と
  // 呼ぶので、画面から「先手／後手」が消える（手番のボタン・目線のボタン・
  // 手番マークのツールチップ）。**呼び名だけ**で、側も手番も局面も変わらない
  // （下手＝先手＝`b`、上手＝後手＝`w`）。
  //
  // ⚠️ **替え忘れると画面が嘘をつく。** 二枚落ちで「手前: 先手」と出ていると、
  // 下手を持っているのに何を選べばよいのか分からなくなる（実際に分からなかった）。
  // **側の名前を出すところは必ずこの 1 つの値を見ること。**
  let handicap = false;
  // mate は**詰将棋か**（＝ Go 側の `MateProblem`）。⚠️ **手合割とは排他。**
  //
  // ⚠️ **手番と目線は選ばせない** —— 詰将棋では攻方（先手）から指すと決まって
  // いて、図も攻方が手前と決まっている。**決まっているものを選ばせない。**
  let mate = false;

  // sideName は側の呼び名（手合割なら下手／上手、詰将棋なら攻方／玉方）。
  // **先手・後手と書かないこと。**
  const sideName = (black: boolean) => {
    if (mate) {
      return black ? "攻方" : "玉方";
    }
    return handicap ? (black ? "下手" : "上手") : black ? "先手" : "後手";
  };
  // turnName は手番の呼び名。**「不明」は手合割でも不明のまま。**
  const turnName = (turn: number, fallback: string) => {
    if (!handicap && !mate) {
      return fallback;
    }
    if (turn === TURN_BLACK || turn === TURN_WHITE) {
      return `${sideName(turn === TURN_BLACK)}番`;
    }
    return fallback;
  };

  const paintNearButton = (nearWhite: boolean) => {
    nearBtn.textContent = `手前: ${sideName(!nearWhite)}`;
    nearBtn.title = nearWhite
      ? `撮った画像は手前が${sideName(false)}。押すと「手前が${sideName(true)}」に戻ります。盤は変わらず、解析へ渡すときに上下を反転します`
      : `撮った画像は手前が${sideName(true)}。押すと「手前が${sideName(false)}」になります。盤は変わりません（解析へ渡すときだけ反転します）`;
    nearBtn.setAttribute("aria-pressed", String(nearWhite));
  };

  // 手合割かどうかで替わるものを**まとめて**塗り直す（2026-09-12）。
  //
  // ⚠️ **チェック自体もここで入れる**（`state` が唯一の値で、押した瞬間の
  // 見た目を自前で持たない）。⚠️ **手番のボタンの文字もここ** —— 手合割で
  // 「先手番／後手番」と出ていると、下手を持っている人が選べない。
  const paintHandicap = (next: EditState | null) => {
    handicap = !!next?.handsFixed;
    mate = !!next?.mateProblem;
    handicapCheck.checked = handicap;
    mateCheck.checked = mate;
    // ⚠️ **見出しは手合割のときだけ替える。** 詰将棋では余りが玉方の駒台に
    // 並ぶので、この枠に残るのは**攻方の玉 1 枚**（＝本当に足りない駒）だけ。
    // **枠の役割は変わらない**（ここから盤に置く）ので、名前も変えない。
    const stock = handicap ? "使わない駒" : "足りない駒";
    missingLabel.textContent = stock;
    stockName.textContent = stock;
    for (const b of turnBtns) {
      const turn = Number(b.dataset.turn);
      b.textContent =
        turn === TURN_BLACK || turn === TURN_WHITE
          ? `${sideName(turn === TURN_BLACK)}番`
          : "不明";
      // ⚠️ **詰将棋では手番を選ばせない**（攻方から指すと決まっている）。
      // **押せない理由を出すこと** —— 出さないと「押しても何も起きない」になる。
      b.disabled = mate;
      b.title = mate ? "詰将棋は攻方（先手）から指すと決まっています" : "";
    }
    // ⚠️ **目線も選ばせない**（詰将棋の図は攻方が手前と決まっている）。
    nearBtn.disabled = mate;
    paintNearButton(!!next?.nearWhite);
    if (mate) {
      nearBtn.title = "詰将棋は攻方が手前と決まっています";
    }
  };
  // ⚠️ **一度は通すこと。** 駒台の見出し（「手前の駒台」）と目線のボタンの文字は
  // ここで入れているので、通さないと見出しの無い駒台と空のボタンが出る。
  paintHandicap(null);
  showHandLabels();

  let state: EditState | null = null;
  // editable は「局面を読み込んでいるか」。**訂正モードのフラグではない**
  // （訂正タブに居ること自体が訂正モードなので、モードは無い）。
  // 撮る前は盤も駒台も無いので、ドラッグ類を全部止めるために要る。
  let editable = false;

  // syncLoaded は局面の有無だけで見た目を決める。
  //
  // **駒台も「足りない駒」も、読み込んでいれば常に出す。** 以前は訂正モードの
  // 出入りで畳んでいたが、モードが無くなったので出しっぱなしでよい
  // （駒台は局面の一部、足りない駒は訂正タブ専用の置き場）。
  const syncLoaded = () => {
    editable = !!state?.loaded;
    if (!editable && isArmed()) {
      setArmed(null);
    }
    confirmBtn.disabled = !editable;
    confirmBtn.title = editable
      ? "この局面を解析タブへ渡します（あとから訂正タブに戻って直せます）"
      : "まだ局面がありません";
    confirmFollowBtn.disabled = !editable;
    confirmFollowBtn.title = editable
      ? "この局面を解析タブへ渡して、そのまま中継を追い始めます（枠を中継の盤に合わせておいてください）"
      : "まだ局面がありません";
    body.hidden = !editable;
    stage.classList.toggle("is-editing", editable);
    grid.classList.toggle("is-active", editable);
    handSlots.black.hidden = !editable;
    handSlots.white.hidden = !editable;
    handSlots.missing.hidden = !editable;
    // 駒台や足りない駒の出し入れで盤の位置が動く（グリッドの並びが変わる）。
    layoutGrid();
  };

  // 操作の結果を反映する。**失敗しても状態は返ってくる**ので、まず描いてから
  // 理由を出す（画面が古いまま残るほうが分かりにくい）。
  const apply = async (op: () => Promise<EditState>) => {
    try {
      render(await op());
    } catch (err) {
      // Wails は Go の error を例外にして返すが、状態は同時に取れないので取り直す。
      try {
        render(await PositionService.State());
      } catch {
        /* 取れないなら描き直さない。理由だけ出す。 */
      }
      onError(String(err instanceof Error ? err.message : err));
    }
  };

  function render(next: EditState) {
    state = next;
    if (!next.loaded) {
      syncLoaded();
      resetBtn.hidden = true;
      onState(null);
      return;
    }
    syncLoaded();
    resetBtn.hidden = !next.dirty;

    paintCells(next);

    for (const b of turnBtns) {
      b.classList.toggle("is-active", Number(b.dataset.turn) === next.turn);
    }
    // ⚠️ **側の呼び名が先。** 手番マークも目線のボタンもこの値で文字を作るので、
    // 後ろに回すと**1 回ぶん古い呼び名**が残る。
    paintHandicap(next);
    // ⚠️ **手番の値は 1 つ（`EditState.turn`）。** ボタンとマークは同じ値を
    // 2 か所に描くだけで、**更新経路もここ 1 本**にする（片方だけ更新する道を
    // 作ると、どちらが本当の手番か分からなくなる）。
    //
    // ⚠️ **マークに渡すのは `seenTurn`（見た目の手番）。** ▲/△ は
    // **上向きに写っている側**に付いているので、後手目線では `turn` と逆になる
    // （後手番なら、上向きに見えている手前の側が指す）。
    // **`turn` を渡さないこと** —— 後手目線のときだけ光る側が入れ替わる。
    showTurnMarks(next.seenTurn ?? next.turn, turnName(next.turn, next.turnLabel ?? ""));
    if (document.activeElement !== moveNum) {
      moveNum.value = String(next.moveNumber ?? 0);
    }
    const inv = next.inventory ?? [];
    renderMissing(inv, !!next.handsFixed, !!next.mateProblem);
    renderHands(inv);
    // チップは作り直されているので、掴んでいる印を付け直す。
    //
    // ⚠️ **残りが 0 になっても離さないこと**（2026-08-18 に一度入れて戻した）。
    // 「足りない駒」の数が正しいのは**認識が完璧なときだけ**で、先に駒台を
    // 埋めてから盤を直すと**残り 0 のまま盤に足したい**場面が普通に来る。
    // そこで勝手に離れると、1 枚置くたびに掴み直すことになって使えない
    // （`Place` が在庫を見ないのと同じ話。設計原則3・4）。
    // **離すのは人が離したときだけ。**
    paintArmed();
    // onState が盤の sfen 属性を書き換える（= <shogi-board> が SVG を描き直す）ので、
    // グリッドの位置合わせはそのあと。
    onState(next);
    layoutGrid();
  }

  // paintCells は 9x9 のマスに中身（駒・掴めるか・ツールチップ）を入れる。
  //
  // ⚠️ **`cells` の並びは見た目の順、`EditState.cells` の並びは局面の順**なので、
  // **配列の添字で突き合わせないこと**（反転すると 1 マスどころか盤ごと裏返る）。
  // 突き合わせるのは `dataset` に入れた局面座標のほう（`applyFlip` が入れる）。
  function paintCells(next: EditState) {
    for (const el of cells) {
      const rank = Number(el.dataset.rank);
      const file = Number(el.dataset.file);
      const c: EditCell | undefined = next.cells?.[rank * 9 + file];
      const empty = c?.empty ?? true;
      el.classList.toggle("is-empty", empty);
      el.dataset.mark = c?.mark ?? "";
      el.title = `${cellLabel(rank, file)} ${c?.name ?? "空"}`;
    }
  }

  // showTurnMarks は駒台の角のマークを手番に合わせる。
  //
  // ⚠️ **訂正タブには「不明」がある**（手番は盤面からは決まらない。設計原則5）。
  // そのときは**どちらも光らせない** —— 先手に倒すと、決めていない手番が
  // 決まったように見える。**理由はツールチップに出す**（光っていない駒台が
  // 2 つ並んでいるだけでは、未決なのか壊れているのか分からない）。
  //
  // ⚠️ **駒台の名前（▲先手 / △後手）は「見たとおり」のまま。** 後手目線なら
  // そこに写っているのは実際には後手の駒だが、**訂正タブは撮った画像を直す面**
  // なので、盤の駒も駒台も見えているとおりに呼ぶ（学習ラベルもこの向き）。
  // ⚠️ **そのぶんツールチップで側の名前を言わないこと** —— 「▲側が指す」のに
  // 「後手番」を選んでいる、という組み合わせが後手目線では普通に起きるので、
  // **「この側が指します」と手番の名前を並べて出す**（どちらも本当）。
  function showTurnMarks(seenTurn: number, turnLabel: string) {
    for (const zone of handZones) {
      const black = zone.dataset.black === "true";
      const mark = zone.querySelector<HTMLElement>(".turn-mark")!;
      const mine = seenTurn === (black ? TURN_BLACK : TURN_WHITE);
      const name = nearSide(black) ? "手前" : "奥";
      mark.classList.toggle("is-active", mine);
      mark.title = mine
        ? `この側が指します（${turnLabel}）`
        : seenTurn === TURN_UNKNOWN
          ? `${name}の駒台（手番はまだ決まっていません）`
          : `${name}の駒台（今は反対側の番・${turnLabel}）`;
    }
  }

  // ---- 足りない駒と駒台を描くのは `editorhands.ts`（2026-12-06 に分けた） ----
  const { renderMissing, renderHands } = mountEditorHands({ missingChips, handZones, flipped });

  // ---- ドラッグと掴んだまま連続で置くは `editordrag.ts`（2026-12-06 に分けた） ----
  const { isArmed, setArmed, paintArmed, release } = mountEditorDrag({
    grid,
    cells,
    missing,
    missingChips,
    handZones,
    isEditable: () => editable,
    getState: () => state,
    apply,
  });

  // ---- 手番・手数・トグル -------------------------------------------------

  // 訂正タブの唯一の出口。**可否の判定はここでしない**（Go 側の
  // StudyService.Adopt が言う。フロントで同じ判定を書くと 2 か所に散る）。
  confirmBtn.addEventListener("click", () => onConfirm(false));
  confirmFollowBtn.addEventListener("click", () => onConfirm(true));

  resetBtn.addEventListener("click", () => {
    void apply(() => PositionService.Reset());
  });

  for (const b of turnBtns) {
    b.addEventListener("click", () => {
      const turn = Number(b.dataset.turn);
      if (turn !== TURN_UNKNOWN && turn !== TURN_BLACK && turn !== TURN_WHITE) {
        return;
      }
      void apply(() => PositionService.SetTurn(turn));
    });
  }

  // ⚠️ **今の値は `state` から読む**（自前で覚えない）。返ってくる `EditState` が
  // 唯一の値で、2 か所に持つと食い違う。
  nearBtn.addEventListener("click", () => {
    const next = !state?.nearWhite;
    void apply(() => PositionService.SetViewpoint(next));
  });

  // 詰将棋か。⚠️ **手合割と同じで、今の値は `state` から読む**（見た目は
  // 返ってきた `EditState` で入れ直す。Go 側が排他にするので、こちらで
  // もう片方のチェックを外さないこと —— 2 か所で決めると必ず食い違う）。
  mateCheck.addEventListener("change", () => {
    void apply(() => PositionService.SetMateProblem(mateCheck.checked));
  });

  // 手合割の対局か（駒落ち）。⚠️ **今の値は `state` から読む**
  // （チェックの見た目は返ってきた `EditState` で入れ直す）。
  handicapCheck.addEventListener("change", () => {
    const next = handicapCheck.checked;
    void apply(() => PositionService.SetHandsFixed(next));
  });

  moveNum.addEventListener("change", () => {
    const n = Number(moveNum.value);
    if (!Number.isInteger(n) || n < 0) {
      moveNum.value = String(state?.moveNumber ?? 0);
      return;
    }
    void apply(() => PositionService.SetMoveNumber(n));
  });

  return {
    async load(boardSFEN: string) {
      await apply(() => PositionService.Load(boardSFEN));
      syncLoaded();
    },
    // 手合割の初期局面から並べ始める（入力タブの「訂正タブで調整」。2026-09-12）。
    //
    // ⚠️ **撮った画像の後片付けは呼び出し側**（`edittab.ts`）。こちらには
    // 画像に関する状態が無く（盤の左の画像も認識の情報も学習への送信も
    // あちらが持っている）、**残っていると別の画像のラベルとして送れてしまう。**
    async loadHandicap(handicap: string) {
      await apply(() => PositionService.LoadHandicap(handicap));
      syncLoaded();
    },
    async loadEmpty() {
      await apply(() => PositionService.LoadEmpty());
      syncLoaded();
    },
    clear() {
      state = null;
      syncLoaded();
      resetBtn.hidden = true;
      onState(null);
    },
    relayout: layoutGrid,
    release,
    showViewpoint(next: EditState) {
      if (state?.loaded && next.loaded) {
        render(next);
      }
    },
  };
}
