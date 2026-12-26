// 訂正タブ（2026-11-13 に `mainscreen.ts` から切り出した）。
//
// **認識の誤りを直す面。ここに居ること自体が訂正モード**（自由編集・合法性を問わない・手番も駒台の先後も未決でよい）。
// 撮った結果を受けて描くのもここ —— 盤・SFEN・警告・**撮った画像の参照**（盤の左）・**認識詳細情報**
// （盤の下の折りたたみ。認識器の状態・信頼度・盤面領域・推論器・保存先・撮った画像）・訂正データの送信の行
// （`trainsend.ts`）。盤の操作そのものは `editor.ts`。中身の HTML は `edittabmarkup.ts`、撮った画像の参照は `edittabref.ts`、認識詳細情報は `edittabdetails.ts`（2026-12-06 に分けた）。
//
// ⚠️ **受け渡しは `EditTabOptions` / `EditTabHandle` だけ**（`sidepane.ts` と同じ型）。
// ⚠️ **解析タブとは別の局面**（Go 側も PositionService / StudyService に分かれている）。
// 繋ぐのは「この局面を解析する」の 1 回だけで、その口（`adoptToStudy`）は**両方のタブに触るので
// `mainscreen.ts`** —— こちらは押されたことを `onConfirm` で知らせ、`setStatus` / `shotPath` / `nearWhite` を貸すだけ。
// ⚠️ **駒台と警告は「認識詳細情報」と盤の周りの両方に出すが、出所が違う**（下の要素の注記）。片方の更新をもう片方に流用しないこと。
// ⚠️ **撮る操作そのものはここに置かない**（枠のツールバーで完結する）。撮った結果の 1 行（`#status`）は入力タブにあり、
// `captureStatus` で借りる（撮ったのか読み込んだのかで別の面を作らない）。
import { Events } from "@wailsio/runtime";
import { AnalyzeService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { EditState } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import type { RecognizerStatus } from "../bindings/ikkyoku/models";
// 認識の観測情報。**型を手で書き写さない**(Go 側は suteme の型をそのまま通しており、
// ここで別に定義すると矩形の意味がずれても気づけない)。
import type { Debug } from "../bindings/github.com/ShinteLab/suteme";
import { mountEditor } from "./editor";
import { mountTrainSend, type ShotRegion } from "./trainsend";
import { writeEditTabMarkup } from "./edittabmarkup";
import { mountCaptureRef } from "./edittabref";
import { fillWarnings, LOW_CONFIDENCE, mountEditTabDetails } from "./edittabdetails";

// 「撮れた」ことだけを伝えるイベントのペイロード（Go 側 CaptureShot / `capture:shot`）。
//
// ⚠️ **認識結果は載っていない**（まだ走っている）。撮ってから認識が終わるまでは
// 数秒あるので、そこを 1 つのイベントにまとめると**待っているあいだ画面が
// 前の 1 枚のまま**になる。**続きは capture:done が丸ごと持ってくる。**
//
// **bindings から取れない**（メソッドの戻り値ではないため）。CaptureResult と同じで、
// **Go 側を変えたらここも直すこと。**
interface CaptureShot {
  path: string;
  width: number;
  height: number;
  thumbnail: string;
  // 出どころ（"screen" = 撮った / "file" = 画像ファイルを読み込んだ）。
  // ⚠️ **これで振る舞いを変えないこと**（2026-09-12）——変わるのは言い回しだけで、
  // 認識も訂正も行き先（訂正タブ）も同じ。
  source?: string;
}

interface CaptureResult {
  path: string;
  width: number;
  height: number;
  thumbnail: string;
  source?: string;
  sfen: string;
  confidence: number;
  warnings: string[];
  handTotal: Record<string, number>;
  recognizeError: string;
  debug?: Debug | null;
}

// registerBoardFont は駒文字用フォント(ShogiSFEN)をドキュメント側に登録する。
//
// core/web の `<shogi-board>` は `@font-face` を Shadow DOM 内の style に持っているが、
// **Chromium は shadow root 内の `@font-face` を無視する**(フォントはドキュメント単位で
// 解決される)。そのため登録しないと駒がラテン文字(l/n/s/g/k…)のまま描画される。
//
// ここでやっているのは同じ data URL をドキュメントにも登録し直すことだけで、
// フォントの実体も定義も core/web の font.js のまま。**フォントをコピーはしない。**
// 本来は core/web 側で登録するのが筋なので、直ったらこの関数は消せる。
async function registerBoardFont(): Promise<void> {
  const id = "shinte-shogi-font";
  if (document.getElementById(id)) {
    return;
  }
  const fontModule = "/shinte-web/font.js";
  const { FONT_DATA_URL } = await import(/* @vite-ignore */ fontModule);
  const style = document.createElement("style");
  style.id = id;
  style.textContent =
    `@font-face { font-family: "ShogiSFEN"; src: url("${FONT_DATA_URL}") format("truetype"); }`;
  document.head.appendChild(style);
}

export interface EditTabOptions {
  // captureStatus は撮った／読み込んだ結果の 1 行（入力タブの `#status`。`inputtab.ts` の `captureStatus`）。
  captureStatus: HTMLParagraphElement;
  // openTab は撮った結果に合わせてタブを移る（撮ったら訂正タブ。盤が取れなかったら理由の出ている入力タブ）。
  openTab(tab: "edit" | "input"): void;
  // onConfirm は「この局面を解析する」（follow が真なら「そのまま追跡」）を押したとき（`mainscreen.ts` の `adoptToStudy`）。
  onConfirm(follow: boolean): void;
  // onSutemeState は認識器の状態を設定タブへも流す（`settingstab.ts` の `showSutemeState`。更新の経路を 1 本にする）。
  onSutemeState(status: RecognizerStatus): void;
}

export interface EditTabHandle {
  // board は訂正タブの盤（駒の字の王/玉・左馬を当てる相手。解析タブの盤と両方に当てる）。
  board: HTMLElement;
  // editLoaded は訂正タブに局面が載っているか（置き換える前に聞くかどうか）。
  editLoaded(): boolean;
  // loadHandicap / loadEmpty は手合割の初期局面 / 空の盤で置き換える。
  // ⚠️ **撮った画像に紐づくもの（画像・認識の情報・学習への送信）も片付ける**（`clearShotContext`）。タブを開くのは呼び出し側。
  loadHandicap(handicap: string): Promise<void>;
  loadEmpty(): Promise<void>;
  // release は掴んでいる駒を離す（タブを離れるとき）。relayout はグリッドを測り直す（タブを開いた瞬間）。
  release(): void;
  relayout(): void;
  // setStatus は訂正タブの一行（空で消す。空でなければエラーの色）。
  setStatus(text: string): void;
  // shotPath は今の局面を起こした 1 枚のパス（画像の無い局面なら空）。nearWhite は撮った画像が後手目線か。
  shotPath(): string;
  nearWhite(): boolean;
  // showViewpoint は外から変わった目線を描く（中継を追うときの「目線を変えて追い直す」。`EditorHandle.showViewpoint`）。
  showViewpoint(state: EditState): void;
  // showRecognizer は認識器の状態を描く（「認識詳細情報」の 1 行。設定タブへも流す）。
  showRecognizer(status: RecognizerStatus): void;
  // setTrainEnabled は設定「訂正盤面を suteme に登録する」（送信の行を出し直す）。
  setTrainEnabled(on: boolean): void;
}

export function mountEditTab(root: HTMLElement, opts: EditTabOptions): EditTabHandle {
  writeEditTabMarkup(root);

  const board = root.querySelector<HTMLElement>("#board")!;
  const placeholder = root.querySelector<HTMLParagraphElement>("#board-placeholder")!;

  // まっさら（2026-12-06）。**まだ何も載せていないあいだは、訂正タブに何も出さない**
  // （盤の枠・目線・手番・SFEN・認識詳細情報の見出しが空のまま並んでいると、何かが壊れて見える）。
  // ⚠️ **一度何かを載せたら戻さない**（撮った・画像を読み込んだ・手合割・詰将棋。認識に失敗した 1 枚も
  // 理由と認識詳細情報を見せるので、まっさらには戻さない）。
  // ⚠️ **外すのは盤を測る前**（隠したままだと盤に重ねるグリッドが測れない。測り直しはタブを開いたとき）。
  // ⚠️ **盤の部品を読めなかったときも外す**（理由はこのタブの中にしか出ない）。
  // 何も載せていないときの 1 行（「局面がありません。入力へ」）。押すと入力タブへ。
  const blankNote = root.querySelector<HTMLElement>(".blank-note")!;
  blankNote
    .querySelector<HTMLButtonElement>(".blank-note-go")!
    .addEventListener("click", () => opts.openTab("input"));
  const setBlank = (on: boolean) => {
    root.classList.toggle("is-blank", on);
    blankNote.hidden = !on;
  };
  setBlank(true);
  const sfenOut = root.querySelector<HTMLElement>("#sfen")!;
  // 「解析へは反転して送信」。**後手目線のときだけ出す**（SFEN の後ろに添える）。
  const sfenNote = root.querySelector<HTMLElement>("#sfen-note")!;
  // 駒台と警告は両方のタブに出るが、**出所が違う**。
  //
  //   「認識詳細情報」 … 撮って認識した時点の値。**訂正しても変わらない**
  //                  (どれくらい外したかの記録なので、直した後の値では意味が無い)
  //   盤面タブ     … **今の局面**の値(EditState)。訂正するたびに変わる
  //
  // 同じ見た目で別の値なので、**片方の更新をもう片方に流用しないこと。**
  const boardWarnings = root.querySelector<HTMLUListElement>("#board-warnings")!;
  const status = opts.captureStatus;
  const shot = root.querySelector<HTMLDivElement>("#shot")!;
  const thumbnail = root.querySelector<HTMLImageElement>("#thumbnail")!;

  const {
    markDebug,
    showConfidence,
    showHand,
    showWarnings,
    showRegion,
    showPredictor,
    drawOverlay,
    showPath,
    shotFullPath,
    showRecognizer,
  } = mountEditTabDetails({
    root,
    shot,
    relayout: () => editor.relayout(),
    onSutemeState: (st) => opts.onSutemeState(st),
  });

  // <shogi-board> は core/web の Web Component。Go 側が core の embed から
  // /shinte-web/ 配下に配信している(shinteweb.go)。**フロントにファイルをコピーしない**
  // ので、盤の描画と SFEN の解釈は core の 1 実装のままになる。
  //
  // 実行時に取りに行く URL であって、バンドルに含める依存ではない。
  // パスを変数に逃がしてあるのは、リテラルのままだと tsc が実在しないモジュールとして
  // 解決に失敗するため(@vite-ignore は Vite にしか効かない)。
  void (async () => {
    try {
      const boardModule = "/shinte-web/shogi-board.js";
      await import(/* @vite-ignore */ boardModule);
      await registerBoardFont();
    } catch (err) {
      placeholder.textContent = `盤面コンポーネントを読み込めませんでした: ${String(err)}`;
      placeholder.classList.add("is-error");
      setBlank(false);
    }
  })();

  // 訂正 UI。**盤に描くのは常にここが持つ局面**(EditState)で、認識結果を直接は描かない。
  // 撮った直後は認識結果そのものが入っているので見た目は同じだが、訂正すると
  // 盤・SFEN・駒台・警告がその場で追従する。**2 つの出所を混ぜないこと。**
  const boardStage = root.querySelector<HTMLElement>("#board-stage")!;

  const { setCaptureRef, refShot } = mountCaptureRef({ root });

  // ---- 訂正データの送信（suteme への還元。trainsend.ts）--------------------
  //
  // ⚠️ **送るもの（訂正タブの局面と撮った 1 枚）の持ち主はここ。** 送信の行は
  // `current()` で読むだけ（写しを持たせない）。
  // 今の局面（EditState 由来）と、撮ったときの盤面矩形（CaptureResult 由来）。
  // **出所が違うので別々に持つ**（訂正しても矩形は変わらない。画像は同じ 1 枚）。
  let editSfen = "";
  // editNotes は「送る SFEN のために妥協した点」（手番を先手にした・先後未決の
  // 持ち駒を落とした）。**送る前に出す**（何が落ちるか分からないまま送らせない）。
  let editNotes: string[] = [];
  let editLoaded = false;
  // editNearWhite は**撮った画像が後手目線か**（`EditState.nearWhite` の控え）。
  // ⚠️ **解析タブの表示視点（`studyFlipped`）とは別物。** あちらは盤の絵をどちらから
  // 眺めるかで、こちらは**局面そのものの向き**（採るときに 180 度回る）。
  let editNearWhite = false;
  let lastRegion: ShotRegion | null = null;

  const trainUI = mountTrainSend({
    root: root.querySelector<HTMLElement>("#train-row")!,
    current: () => ({
      loaded: editLoaded,
      path: shotFullPath(),
      sfen: editSfen,
      notes: editNotes,
      region: lastRegion,
    }),
  });

  // 訂正タブ側の一行。訂正の操作が通らなかった理由と、確定できない理由を出す。
  const editStatus = root.querySelector<HTMLParagraphElement>("#edit-status")!;

  const editor = mountEditor({
    stage: boardStage,
    handSlots: {
      black: root.querySelector<HTMLElement>("#hand-black-slot")!,
      white: root.querySelector<HTMLElement>("#hand-white-slot")!,
      missing: root.querySelector<HTMLElement>("#missing-slot")!,
    },
    resetButton: root.querySelector<HTMLButtonElement>("#edit-reset")!,
    panel: root.querySelector<HTMLElement>("#editor")!,
    viewHost: root.querySelector<HTMLElement>("#edit-view-row")!,
    confirmHost: root.querySelector<HTMLElement>("#edit-confirm-row")!,
    onState: (st) => {
      // suteme に送るのは **LabelSFEN**（画像のラベルとしての SFEN）。
      //
      // ⚠️ **`sfen` を送らないこと。** あちらは局面が確定したときだけ埋まるので、
      // 手番や駒台の先後が未決だと空になり、**盤面部分だけ送って持ち駒が落ちる**
      // （実際にそうなっていた）。`labelSfen` は決まっているぶんの持ち駒を必ず載せ、
      // 妥協した点を `labelNotes` で返す。
      editLoaded = !!st?.loaded;
      editSfen = st?.labelSfen ?? "";
      editNotes = st?.labelNotes ?? [];
      // 撮った盤の目線。**採るときに解析タブの見え方を決めるのに使う**
      // （局面そのものを回すのは Go 側の `adoptPosition`）。
      editNearWhite = !!st?.nearWhite;
      trainUI.sync();
      // ⚠️ **ここから解析の状態を触らないこと。** 訂正タブの局面と解析タブの局面は
      // 別物で、繋ぐのは「この局面を解析する」を押したときの 1 回だけ。
      if (!st?.loaded) {
        showSfenNote("");
        fillWarnings(boardWarnings, []);
        return;
      }
      // 局面が載ったらまっさらは外す（撮る・手合割・詰将棋の口で先に外しているが、載った事実で揃える）。
      setBlank(false);
      showBoard(st.boardSfen, "shot");
      sfenOut.textContent = st.sfen || st.boardSfen || "-";
      // 後手目線のときだけ「解析へは反転して送信」と添える（先手目線なら同じ文字列）。
      // ⚠️ **行を増やさない** —— 増やすと出たり消えたりするたびに下のボタンがずれて、
      // 押しづらくなる（実際にそうなっていた）。全文は title で読める。
      showSfenNote(st.analyzeSfen && st.analyzeSfen !== st.sfen ? st.analyzeSfen : "");
      fillWarnings(boardWarnings, st.warnings ?? []);
    },
    onConfirm: (follow) => {
      opts.onConfirm(follow);
    },
    onError: (message) => {
      // **訂正タブの中に出す。** 撮影の結果（入力タブの #status）とは別の話で、
      // タブを跨いだ先に理由が出ても読めない。
      editStatus.textContent = `訂正できませんでした: ${message}`;
      editStatus.classList.add("is-error");
    },
  });

  // SFEN の後ろの注記。**後手目線のときだけ出す**（引数は解析へ渡す SFEN。空なら消す）。
  //
  // ⚠️ **行を増やさないこと**（2026-08-18 に「解析へ」の行から変えた）。後手目線の
  // ときだけ行が増えると、**出たり消えたりするたびに下のボタンが上下にずれて押しづらい**。
  // ⚠️ **黙って回さない、という約束は残す** —— 画面の局面とエンジンが読む局面が
  // 上下逆になるので、**何が渡るのかは見えていること**（全文は title）。
  const showSfenNote = (analyzeSfen: string) => {
    sfenNote.hidden = analyzeSfen === "";
    sfenNote.title = analyzeSfen ? `解析へ渡す SFEN: ${analyzeSfen}` : "";
  };


  // sfen が空なら盤を隠して理由を出す。撮る前と「撮ったが認識できなかった」は別物なので
  // 文言を分ける(認識失敗はキャプチャの失敗ではない。設計原則3)。
  // 盤が無いときに何と書くかは 3 通りある。⚠️ **「まだ撮っていません」と
  // 「認識しています」を混ぜないこと** —— 撮った直後の数秒は盤が無いのが正常で、
  // そこに「まだ撮っていません」と出ると**撮れていないように見える**
  // （撮り直しを誘発する。今どの 1 枚の話なのかが読めなくなる）。
  const showBoard = (sfen: string, phase: "none" | "shot" | "busy") => {
    // 盤ごと箱(.board-stage)を隠す。箱は正方形の場所取りをしているので、
    // 中身が無いまま残すと空白が居座る。
    boardStage.hidden = !sfen;
    if (!sfen) {
      board.hidden = true;
      placeholder.hidden = false;
      placeholder.textContent =
        phase === "busy"
          ? "盤面を認識しています…"
          : phase === "shot"
            ? "盤面を認識できませんでした。画像は保存されています。"
            : "まだ撮っていません。";
      return;
    }
    board.setAttribute("sfen", sfen);
    board.hidden = false;
    placeholder.hidden = true;
  };

  // 出どころの言い回し。**ここでしか分けない**（2026-09-12。画像ファイルの読み込み）。
  // ⚠️ **「撮りました」と出さないこと** —— 押していない操作を報告されると、
  // **どの 1 枚の話なのかが分からなくなる**（撮ったものと読み込んだものが混ざる）。
  const tookVerb = (source?: string) =>
    source === "file" ? "読み込みました" : "撮りました";

  // 撮れた時点で呼ぶ（`capture:shot`）。**認識はまだ走っている。**
  //
  // ⚠️ **撮ることと認識することを 1 つの表示に混ぜないこと**（2026-08-18 に分けた）。
  // 認識は数秒かかるので、`capture:done` まで何も変えないでいると
  // **前の 1 枚が盤に出たまま**になり、枠には「撮影中…」が出続ける ——
  // **今どの画像の話なのかが画面から読めない**（撮れているのかどうかも分からない）。
  //
  // ここでやるのは「新しい 1 枚に入れ替えて、認識の結果だけを待つ状態にする」こと:
  // 撮った画像を出し、前の認識結果と前の解析を捨て、訂正タブを開いて「認識中」と出す。
  // **結果が来たら showResult がそのまま上書きする。**
  const showShot = (taken: CaptureShot) => {
    // ⚠️ **ここにフルパスを出さない**（2026-08-18 に外した）。パスは長くて 1 行を
    // 埋めるうえ、**この行はもう見えていない**（撮ると訂正タブへ移る）。
    // 撮った画像の置き場所は**訂正タブの「認識詳細情報」**が持っている
    // （ファイル名 + 押すとフルパスをコピー）。**2 か所に出さないこと。**
    status.textContent = `${tookVerb(taken.source)}（${taken.width}x${taken.height}）。盤面を認識しています…`;
    status.classList.remove("is-error", "is-warn");
    setBlank(false);
    showPath(taken.path);

    // ⚠️ **撮っても解析タブは消さない**（2026-08-22 に `StudyService.Clear` を
    // やめた）。**撮ることと、解析している局面を捨てることは別の操作** ——
    // 学習データを集めるために撮る（suteme へ送る）使い方では、**解析している
    // 局面はそのまま**でないと、撮るたびに検討が消える。棋譜を読んで解析して
    // いる最中に 1 枚撮ったときも同じ。
    //
    // ⚠️ **捨てるのは「この局面を解析する」を押したとき**（`StudyService.Adopt`
    // が根ごと入れ替える）。**そこが訂正タブと解析タブの唯一の継ぎ目**なので、
    // 撮った時点で先回りして消す必要が無い（消していたのは、撮る＝新しい局面を
    // 採るための操作、という前提を置いていたから）。
    //
    // **解析そのものは止める。** 認識に数秒かかるうえ、このあと訂正タブへ移るので
    // `selectTab` がどのみちエンジンを手放す（`AnalyzeService.Release`）。
    // **そこまでの評価値は残る**（設計原則3。タブを移ったときと同じ約束）。
    // ⚠️ **走っているかどうかは側の列が知っている**（2026-09-08）。
    void AnalyzeService.Stop();

    // 前の 1 枚の認識結果を消す。**残すと、新しい画像の隣に古い駒台と古い警告が並ぶ。**
    editor.clear();
    showBoard("", "busy");
    sfenOut.textContent = "-";
    showConfidence(0, "");
    showRegion(null);
    showPredictor(null);
    showHand({});
    showWarnings([]);
    drawOverlay(null);
    markDebug("");
    trainUI.clearStatus();

    // 撮った画像。**まだ盤面領域が分からないので切り取らずに全体を出す**
    // （領域は認識が出すもの。届いたら showResult が同じ画像を切り取って出し直す）。
    if (taken.thumbnail) {
      thumbnail.src = taken.thumbnail;
      shot.hidden = false;
    }
    lastRegion = null;
    // **まだ盤面領域が分からないので矩形は付かない**（認識はこれから）。
    // 届いたら showResult が同じ 1 枚を矩形つきで出し直す。
    setCaptureRef({
      thumbnail: taken.thumbnail,
      path: taken.path,
      width: taken.width,
      height: taken.height,
      debug: null,
    });
    trainUI.sync();

    // **撮ったら訂正タブへ移る。** 行き先は認識の成否に依らないので、
    // 待たせるならその面で待たせる（結果が出てから移ると、待っているあいだ
    // どこを見ていればよいのか分からない）。盤が取れなかったときだけ、
    // showResult が理由の出ている入力タブへ戻す。
    opts.openTab("edit");
  };

  const showResult = (result: CaptureResult) => {
    // 認識できなくてもキャプチャは成功している(設計原則3: 段階的に劣化する)。
    // 保存できたことと、認識できたかどうかを分けて出す。
    // ⚠️ **フルパスは出さない**（showShot の ⚠️ と同じ。置き場所は「認識詳細情報」）。
    if (result.recognizeError) {
      status.textContent = `${tookVerb(result.source)}（${result.width}x${result.height}）。盤面は認識できませんでした: ${result.recognizeError}`;
      status.classList.add("is-warn");
      status.classList.remove("is-error");
    } else {
      status.textContent = `${tookVerb(result.source)}（${result.width}x${result.height}）。盤面を認識しました。`;
      status.classList.remove("is-error", "is-warn");
    }

    showPath(result.path);
    // ⚠️ **ここで解析タブを触らないこと。** 撮っても解析している局面は消さない
    // （2026-08-22。理由は showShot の ⚠️）。入れ替わるのは「この局面を解析する」
    // を押したときだけ。
    // 盤・SFEN・駒台・警告は訂正 UI 側(EditState)が描く。**認識結果をここで直接
    // 描かない**(訂正した内容が撮り直すまで残る、という食い違いを作らないため)。
    // 認識できていれば読み込んで訂正を始められる状態にし、駄目なら空に戻す。
    //
    // **撮ったら訂正タブへ移る。** 認識結果はまず直すものなので、そこが行き先。
    // 盤が取れなかったときは直すものが無いので、理由の出ている入力タブに留まる。
    if (result.sfen) {
      void editor
        .load(result.sfen)
        .then(() => opts.openTab("edit"));
    } else {
      editor.clear();
      showBoard("", "shot");
      sfenOut.textContent = "-";
      opts.openTab("input");
    }
    showConfidence(result.confidence, result.sfen);
    showRegion(result.debug);
    showPredictor(result.debug);
    showHand(result.handTotal);
    showWarnings(result.warnings);

    if (result.thumbnail) {
      thumbnail.src = result.thumbnail;
      shot.hidden = false;
    }
    // 盤面矩形。**保存した PNG の座標系に直して覚える**
    // （認識はメモリ上の画像の座標系で答えるが、PNG は原点 (0,0) に正規化される。
    //  今は常に一致するはずだが、ずれると学習サンプルの切り出しが黙って 1 マスずれる）。
    // suteme へ送るときと、下の参照画像の切り取りに使う。**同じ値から両方を出す。**
    const dbg = result.debug;
    lastRegion = dbg
      ? {
          x1: dbg.region.Min.X - dbg.image_bounds.Min.X,
          y1: dbg.region.Min.Y - dbg.image_bounds.Min.Y,
          x2: dbg.region.Max.X - dbg.image_bounds.Min.X,
          y2: dbg.region.Max.Y - dbg.image_bounds.Min.Y,
        }
      : null;
    // 訂正中に盤の左へ出す参照画像。**もとの 1 枚は「認識詳細情報」と同じ**で、
    // ここではそれに矩形とマス割りを重ねて出すだけ（別の経路で取り直さない）。
    // ⚠️ **画像と矩形を 1 回で渡すこと** —— 別々に入れると、片方だけ入れ替わった
    // 「新しい画像に前の格子」という状態を作れてしまう。
    setCaptureRef({
      thumbnail: result.thumbnail,
      path: result.path,
      width: result.width,
      height: result.height,
      debug: result.debug,
    });
    trainUI.sync();
    drawOverlay(result.debug);

    // 信頼度が低いのも「見に行くべきもの」に含める。盤が映っていない画面を撮ったときは
    // 警告が 1 件も出ないことがあり、それだと盤面タブ側では何も起きていないように見える。
    const lowConfidence = !!result.sfen && result.confidence < LOW_CONFIDENCE;
    markDebug(
      result.recognizeError
        ? "error"
        : (result.warnings?.length ?? 0) > 0 || lowConfidence
          ? "warn"
          : "",
    );
  };

  const showError = (message: string) => {
    status.textContent = `キャプチャに失敗しました: ${message}`;
    status.classList.add("is-error");
    status.classList.remove("is-warn");
    markDebug("error");
  };

  // clearShotContext は**撮った画像に紐づくものを全部片付ける**（2026-09-12）。
  //
  // ⚠️ **画像の無い局面を訂正タブに入れる口では必ず呼ぶこと**（手合割の調整・
  // 詰将棋）。訂正タブは元々「撮った 1 枚を直す面」で、**画像・認識の情報・
  // 学習への送信**がぶら下がっている。残したまま別の局面を入れると、
  // **別の画像のラベルとして訂正結果を送れてしまう**（学習データが壊れる）。
  const clearShotContext = () => {
    showPath("");
    shot.hidden = true;
    lastRegion = null;
    setCaptureRef(null);
    showConfidence(0, "");
    showRegion(null);
    showPredictor(null);
    showHand({});
    showWarnings([]);
    drawOverlay(null);
    markDebug("");
    trainUI.clearStatus();
    // ⚠️ **最後に呼ぶこと** —— `shotFullPath` と盤面領域を見て
    // 「訂正データを送信」の行を畳むので、先に呼ぶと出たままになる。
    trainUI.sync();
  };

  // ホットキー(Go側の GlobalShortcut)や枠のツールバーからのキャプチャは、この画面が
  // フォーカスされていなくても発生する。結果は Wails イベントで受け取って UI に反映する。
  // ⚠️ **キャプチャのイベントは 2 段**（2026-08-18 に分けた）。撮れた時点で
  // `capture:shot`、認識まで終わってから `capture:done`。**片方だけを見ないこと** ——
  // shot だけでは結果が出ず、done だけでは認識のあいだ前の 1 枚が残る。
  Events.On("capture:shot", (event: { data: CaptureShot }) => {
    showShot(event.data);
  });
  Events.On("capture:done", (event: { data: CaptureResult }) => {
    showResult(event.data);
  });
  Events.On("capture:failed", (event: { data: string }) => {
    showError(event.data);
  });

  return {
    board,
    editLoaded: () => editLoaded,
    loadHandicap: async (handicap) => {
      setBlank(false);
      await editor.loadHandicap(handicap);
      clearShotContext();
    },
    loadEmpty: async () => {
      setBlank(false);
      await editor.loadEmpty();
      clearShotContext();
    },
    release: () => editor.release(),
    relayout: () => editor.relayout(),
    setStatus: (text) => {
      editStatus.textContent = text;
      editStatus.classList.toggle("is-error", text !== "");
    },
    shotPath: () => refShot()?.path ?? "",
    nearWhite: () => editNearWhite,
    showViewpoint: (st) => editor.showViewpoint(st),
    showRecognizer,
    setTrainEnabled: (on) => {
      trainUI.setEnabled(on);
      trainUI.sync();
    },
  };
}
