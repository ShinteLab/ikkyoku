// 入力タブ（2026-11-13 に `mainscreen.ts` から切り出した）。
//
// **局面を取り込む面。** 口は 6 つで、**何を通って、どこへ行くか**で行き先が決まる:
//
//   画面から撮る / 画像ファイル … 認識を通るので**訂正タブ**（撮るタイルは枠を出すだけ。撮るのは枠のツールバー）
//   新規対局                   … ダイアログで手合割と手番を決めて**解析タブ**（「訂正タブで調整」だけは訂正タブ。独自ハンデの入口）
//   詰将棋                     … 空の盤を**訂正タブ**へ
//   棋譜を読み込む              … 貼り付け・手入力（URL も棋譜も）・ファイルの**どれもカードに積む**（`fetchcards.ts`）。
//                                 カードの「解析する」で**解析タブ**、「棋譜に登録」で棋譜タブ
//   棋譜を貼り付け              … クリップボードの中身を**ダイアログを通さずに**カードに積む（2026-12-10）。
//                                 「棋譜を読み込む」の「貼り付け」と同じ道（`addText`）
//
// **6 つとも大きなタイル**（2026-12-06）。押して選び、その先へ移る（選ぶものがある棋譜と対局はダイアログで聞く）。
// 棋譜を読み込む・貼り付けるだけは、出てきたものを**タイルの下のカード**に積む。
//
// ⚠️ **受け渡しは `InputTabOptions`（もらうもの）と `InputTabHandle`（返すもの）だけ**
// （`sidepane.ts` と同じ型）。**訂正タブにも解析タブにも直には触れない** —— 局面を出すのも、
// 訂正タブを置き換えるのも呼び出し側（撮った画像に紐づくものの片付けは `edittab.ts` の `clearShotContext`）。
// ⚠️ **局面の写しを持たない**（frontend/src/AGENTS.md の 5）。
import { Clipboard, Events } from "@wailsio/runtime";
import { FiCamera, FiClipboard, FiFileText, FiGrid, FiImage, FiPlay } from "react-icons/fi";
import { CaptureService } from "../bindings/ikkyoku";
import { KifuService, StudyService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { StudyState } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import { mountFetchCards } from "./fetchcards";
import { mountOwnCards } from "./owncards";
import { confirmStopFollow } from "./followguard";
import { attachHints } from "./hint";
import { iconMarkup } from "./icon";
import { openPopup } from "./popup";

export interface InputTabOptions {
  // openStudy は局面を解析タブへ出す（新規対局・棋譜の読み込み・カードの「解析する」）。
  // ⚠️ **タブを開いてから描くのは呼び出し側**（`display: none` の中では手順の scrollIntoView も盤のグリッドも効かない）。
  openStudy(state: StudyState): void;
  // setStudyViewpoint は解析タブの視点（新規対局の「あなたの手番」。⚠️ **局面を描く前に呼ぶ**）。
  setStudyViewpoint(black: boolean): void;
  // editLoaded は訂正タブに局面が載っているか（置き換える前に聞くかどうか）。
  editLoaded(): boolean;
  // editHandicap / editEmpty は訂正タブを手合割の初期局面 / 空の盤で置き換えて開く。
  // ⚠️ **撮った画像に紐づくもの（画像・認識の情報・学習への送信）を片付けるのは呼び出し側。**
  editHandicap(handicap: string): Promise<void>;
  editEmpty(): Promise<void>;
  // onKifuSaved は棚に入れたとき（棋譜タブの一覧を取り直す）。
  onKifuSaved(): void;
}

export interface InputTabHandle {
  // captureStatus は撮った／読み込んだ結果の 1 行（`#status`）。
  // ⚠️ **撮る経路と共用する**（撮ったのか読み込んだのかで別の面を作らない）。
  // 書くのは `edittab.ts` の showShot / showResult / showError と、ここの画像ファイルの読み込みの失敗だけ。
  captureStatus: HTMLParagraphElement;
  // shown は入力タブを開いたとき（自分の棋譜のカードを取り直す。2026-12-08）。
  shown(): void;
}

export function mountInputTab(root: HTMLElement, opts: InputTabOptions): InputTabHandle {
  // ⚠️ **この中の HTML コメントにバッククォートを書かないこと**（`mainscreen.ts` の同じ注記。`check-css.mjs` が見ている）。
  root.innerHTML = `
    <!-- 入口のタイル（2026-12-06）。**大きなタイルで何をするかを選び、その先へ移る。**
         選ぶものが要るタイル（棋譜を読み込む・新しく対局を始める）はダイアログで聞く。
         ほかの 4 つは押せばそのまま進む（撮る = 枠を出す・画像 = ファイルを選ぶ・貼り付け = クリップボードをカードへ・
         詰将棋 = 空の盤を訂正タブへ）。

         ⚠️ **並びは 撮る → 画像 → 棋譜 → 貼り付け → 対局 → 詰将棋**。前の 4 つは**外から局面を持ってくる**口、
         後の 2 つは**自分で局面を用意する**口。撮ることが先頭で、画像は撮ることの隣 ——
         どちらも認識を通って訂正タブへ行く同じ経路。
         「棋譜を読み込む」だけは**行き先がタイルの下のカード**（そこから解析タブ・棋譜タブへ）。
         ⚠️ **タイルの中に操作の説明を書かない**。説明はホバーの吹き出し（data-hint）。

         「画面から撮る」は**枠を出すだけ**（ShowFrame。出ていれば手前に出す）。⚠️ **隠す側には回さない**
         （出し入れのトグルはタイトルバーの枠のボタン。タイルは「撮りに行く」口）。
         ⚠️ **「盤に合わせる」はここに置かない**（合わせる相手は枠なので、枠のツールバーの □）。 -->
    <div class="input-tiles">
      <button id="tile-capture" class="input-tile" type="button" data-hint="hint-capture">
        <span class="input-tile-icon" aria-hidden="true">${iconMarkup(FiCamera)}</span>
        <span class="input-tile-title">画面から撮る</span>
      </button>
      <!-- 画像ファイルを読み込む（2026-09-12）。**撮るのと同じ経路**で、行き先も同じ**訂正タブ**。
           ⚠️ **枠は要らない**（どこを撮るかの話が無いので、枠が出ていなくても押せる）。
           ⚠️ **画像ファイルを落とせるのはこのタイルだけ**（2026-11-15。data-file-drop-target）。
           id は Go 側の imageDropTarget と揃える。落とした画像は押したときと同じ経路で読む。 -->
      <button id="image-drop" class="input-tile file-drop" type="button"
              data-file-drop-target data-hint="hint-image">
        <span class="input-tile-icon" aria-hidden="true">${iconMarkup(FiImage)}</span>
        <span class="input-tile-title">画像ファイルを読み込む</span>
      </button>
      <!-- 棋譜を読み込む（2026-12-06 にタイルにした）。押すと**ダイアログ**（貼り付け・ファイル・手入力）。
           出てきたものは**タイルの下のカード**に積む（行き先はカードが持つ）。
           ⚠️ **棋譜ファイルを落とせるのはこのタイルだけ**（2026-11-15。data-file-drop-target）。
           id は Go 側の KifuDropTarget と揃える（Go は落ちた要素の id で確かめる）。 -->
      <button id="kifu-drop" class="input-tile file-drop" type="button"
              data-file-drop-target data-hint="hint-kifu">
        <span class="input-tile-icon" aria-hidden="true">${iconMarkup(FiFileText)}</span>
        <span class="input-tile-title">棋譜を読み込む</span>
      </button>
      <!-- 棋譜を貼り付け（2026-12-10）。**押せばクリップボードの中身がそのままカードになる**（ダイアログを開かない）。
           「棋譜を読み込む」の「貼り付け」と同じ道（addText。URL・棋譜 ID なら取得、本文なら貼り付けたカード）で、
           中継の URL をコピーしては貼る、を繰り返すときにダイアログの 1 手間を省くための口。
           ⚠️ **返事は #fetch-status**（ダイアログが無いので。失敗もここ）。
           ⚠️ **ドロップ先にしない**（落とせるのは「棋譜を読み込む」のタイルだけ）。 -->
      <button id="tile-kifu-paste" class="input-tile" type="button" data-hint="hint-kifu-paste">
        <span class="input-tile-icon" aria-hidden="true">${iconMarkup(FiClipboard)}</span>
        <span class="input-tile-title">棋譜を貼り付け</span>
      </button>
      <button id="tile-newgame" class="input-tile" type="button" data-hint="hint-newgame">
        <span class="input-tile-icon" aria-hidden="true">${iconMarkup(FiPlay)}</span>
        <span class="input-tile-title">新しく対局を始める</span>
      </button>
      <!-- 詰将棋。**手合割とは別の口**（2026-09-12）。初期局面が無い（人が並べる）ので
           手合割の表は引けず、行き先も訂正タブ（自由に置ける盤が要る）。
           ⚠️ **対局のダイアログの手合割に「詰将棋」を足さないこと**（あちらは確定した局面を解析タブへ渡す経路）。
           ⚠️ **詰将棋は「属性」**（訂正タブのチェック 1 つ）。余った駒は全部 玉方（奥）の持駒になり、
           手番は攻方（先手）固定・目線も先手固定。**手合割とは排他。** -->
      <button id="tile-mate" class="input-tile" type="button" data-hint="hint-mate">
        <span class="input-tile-icon" aria-hidden="true">${iconMarkup(FiGrid)}</span>
        <span class="input-tile-title">詰将棋を並べる</span>
      </button>
      <!-- 説明（ホバーで出す。hint.ts）。⚠️ **is-hint は絶対配置で潰してあるのでグリッドの升を取らない。** -->
      <span id="hint-capture" class="setting-note is-hint">
        <strong>ガイド枠</strong>を出します。中継の盤面に合わせてから、
        枠のツールバーのカメラを押すと<strong>訂正タブ</strong>が開きます
        （枠の □ で盤に合わせられます）。
        枠はタイトルバーの枠のボタンでも出し入れできます。
        <strong>枠が出ていないあいだは撮れません</strong>
        （どこを撮るのかが画面に見えていない状態で撮らないため）。
        撮った画像のファイル名は<strong>訂正タブの「認識詳細情報」</strong>に出ます
        （押すとフルパスをコピーできます）。
      </span>
      <span id="hint-image" class="setting-note is-hint">
        手元の画像（PNG / JPEG / GIF）から盤面を認識します。
        撮るのと同じで、読み込むと<strong>訂正タブ</strong>が開きます。
        <strong>枠は要りません</strong>（どこを撮るかの指定が無いので）。
        撮り溜めた PNG を<strong>認識し直す</strong>のにも使えます。
        ここへのドラッグ＆ドロップでも読み込めます。
      </span>
      <span id="hint-kifu-paste" class="setting-note is-hint">
        コピーした<strong>棋譜の URL</strong> か <strong>KIF / KI2 / CSA の棋譜</strong>を、
        押すだけで<strong>下のカード</strong>にします
        （「棋譜を読み込む」の「貼り付け」と同じです）。
      </span>
      <span id="hint-newgame" class="setting-note is-hint">
        手合割とあなたの手番を選んで、初期局面から始めます。<strong>解析タブ</strong>が開いて、
        盤の駒を押せばそのまま手を進められます。
        <strong>あなたの手番に選んだ側が手前に来ます</strong>
        （盤の向きが変わるだけで、局面は変わりません）。
        表に無いハンデは<strong>「訂正タブで調整」</strong>から
        （初期局面を訂正タブに出すので、駒を足し引きできます）。
      </span>
      <span id="hint-kifu" class="setting-note is-hint">
        <span class="hint-para">
        コピーした<strong>棋譜の URL</strong> か <strong>KIF / KI2 / CSA の棋譜</strong>を、
        <strong>貼り付け・ファイル・手入力</strong>のどれかで取り込むと、<strong>下にカードが出ます。</strong>
        このタイルへ .kif / .ki2 / .csa をドラッグ＆ドロップしても読み込めます。
        カードの<strong>「解析する」</strong>で、<strong>指し手を全て反映した局面</strong>で
        <strong>解析タブ</strong>が開きます（<strong>訂正タブは通りません</strong>）。
        </span>
        <span class="hint-para">
        <strong>URL はどのサイトのものでもかまいません。</strong>
        <strong>読売（竜王戦）の対局ページ</strong>・<strong>日本将棋連盟の棋譜中継</strong>・
        <strong>将棋DB2</strong>・<strong>ふわりと将棋の棋譜速報</strong>・<strong>朝日新聞の中継</strong>・
        ほかのサイトの <code>.kif</code>・読売の棋譜 ID を扱います
        （<strong>URL か棋譜か、どこのものかは自動で見分けます</strong>）。
        対局中は棋譜が伸びるので、カードの<strong>「更新」</strong>で取り直せます
        （<strong>同じ棋譜を保存し直しても増えません</strong>）。
        </span>
        <span class="hint-para">
        カードの<strong>「棋譜に保存」</strong>で<strong>棋譜タブに残り、カードは消えます</strong>
        （解析するだけでは残りません）。解析したあとに保存しても、
        <strong>その解析は棋譜タブの「解析する」から続きを開けます</strong>。
        </span>
        <span class="hint-para">
        <strong>URL から取ったカードは再起動しても残ります。</strong>2 日制の対局で翌日また URL を
        貼り直さずに済むよう、「どのサイトのどの棋譜か」を覚えておきます
        （<strong>棋譜そのものではありません</strong>）。起動したときにサイトから取り直します
        （取れなかったときは「更新」で取り直せます）。
        <strong>棋譜を貼ったカードは再起動すると消えます</strong>（残すなら棋譜タブに保存してください）。
        追うのをやめるときはカードを「削除」します。
        </span>
      </span>
      <span id="hint-mate" class="setting-note is-hint">
        空の盤を<strong>訂正タブ</strong>に出します。駒を置けば、
        <strong>余った駒は玉方（奥）の持駒になります</strong>（並べるだけで確定します）。
        手番は<strong>攻方（先手）</strong>固定です。
      </span>
    </div>

    <!-- タイルの結果の 1 行（2026-12-06 からタイル 4 つで共用）。
         ⚠️ **撮る経路（edittab.ts）と共用する** —— 撮ったのか読み込んだのかで別の面を作らない。
         ほかのタイル（詰将棋・訂正タブで調整）は**しくじったときだけ**ここに書く（うまく行けば行き先のタブが開く）。
         ⚠️ **初めは空**（空のあいだは CSS で畳む）。操作の案内をここに書かない。 -->
    <p id="status" class="status" role="status" aria-live="polite"></p>

    <!-- 新しく対局を始める（2026-08-13。2026-12-06 からタイル → このダイアログ）。
         行き先は棋譜と同じ**解析タブ**で、訂正タブは通らない（初期局面は手合割で一意に決まるので、直すものが無い）。

         ⚠️ **初期局面をここに書かない。** 手合割 → 盤面は将棋の**仕様**なので
         core/kifu.StartSFEN の 1 か所だけが持つ（Go 側の position.NewGame がそれを引く）。

         ⚠️ **手合割の値は core/kifu が読める表記そのまま**（value に書き写しているだけ）。
         ⚠️ **出しているのは代表的な 6 つだけ**（2026-09-12）。

         ⚠️ **「あなたの手番」が今決めているのは視点（画面の向き）だけ。**
         ⚠️ **駒落ちではラベルを「下手／上手」に替える**（2026-09-12）。側そのものは平手と同じ
         （下手＝先手＝b、上手＝後手＝w）で、**呼び名だけが替わる**。⚠️ **上手が「先手」になるのではない。**

         ⚠️ **群（ドロップ先）の外に置く**（中に置くと、ダイアログに落としたファイルが群へのドロップになる）。 -->
    <dialog id="newgame-dialog" class="library-modal newgame-modal">
      <div class="library-head">
        <span class="field-label library-modal-title">新しく対局を始める</span>
      </div>
      <label class="newgame-row">
        <span class="field-label">手合割</span>
        <select id="newgame-handicap">
          <option value="平手" selected>平手</option>
          <option value="香落ち">香落ち</option>
          <option value="角落ち">角落ち</option>
          <option value="飛車落ち">飛車落ち</option>
          <option value="二枚落ち">二枚落ち</option>
          <option value="四枚落ち">四枚落ち</option>
          <option value="六枚落ち">六枚落ち</option>
        </select>
      </label>
      <div class="newgame-row">
        <span class="field-label">あなたの手番</span>
        <div class="turn-group" role="group" aria-label="あなたの手番">
          <button id="newgame-black" class="turn-btn is-active" type="button"
                  data-side="black">先手</button>
          <button id="newgame-white" class="turn-btn" type="button"
                  data-side="white">後手</button>
        </div>
      </div>
      <p id="newgame-status" class="status" role="status" aria-live="polite" hidden></p>
      <div class="library-modal-foot">
        <!-- ⚠️ **左端に離して置く**（行き先が訂正タブで、右の 2 つとは別の道）。 -->
        <button id="newgame-edit" class="ghost-btn newgame-edit" type="button"
                title="選んだ手合割の初期局面を訂正タブに出します。駒を足し引きすれば、表に無い独自のハンデも作れます（そのあと「この局面を解析する」で解析タブへ）">訂正タブで調整</button>
        <button id="newgame-cancel" class="ghost-btn" type="button">やめる</button>
        <button id="newgame-start" class="ghost-btn is-primary" type="button">対局を始める</button>
      </div>
    </dialog>

    <!-- 棋譜のカード（2026-11-18。2026-12-06 からタイルの下）。
         **画像を通らない入口**なので、行き先も違う
         （撮影は認識を通るので訂正タブ、棋譜は既に確定しているので解析タブ）。

         **入り方は「貼り付け」「ファイル」「手入力」**（どれも「棋譜を読み込む」のダイアログ）と、タイルへのドロップ。
         どれも URL・棋譜 ID・KIF・CSA を受け、**URL・棋譜 ID なら取得したカード、本文なら貼り付けたカード**になる
         （見分けは Go の IsKifuRef。⚠️ **判別を画面に書かないこと**）。ファイル・ドロップは本文として貼り付けたカード。
           取得したカード   … 更新で取り直す・再起動後も残る
           貼り付けたカード … 取りに行く先が無いので更新は無い・再起動すると消える
         どちらのカードからも「解析する」で解析タブ、「棋譜に保存」で棋譜タブ（保存したカードは削除する）。
         ⚠️ **二系統を残してある**（2026-09-04。棚は解析の前提条件ではない）。

         ⚠️ **ここに入力欄を置かないこと**（2026-11-18 に URL の欄も本文の欄も外した）。打つなら
         ダイアログ。⚠️ **入れる場所を 2 つにしないこと** —— URL と本文で欄を分けると、
         どちらに入れたかで通る道が変わる（2026-09-12 に URL の欄を 1 つにしたのと同じ理由）。
         ⚠️ **ここに「解析する」「登録する」を置かないこと**（行き先の口が 2 か所になる）。 -->
    <div class="input-cards">
      <!-- ⚠️ **カードの状態表示は 1 つ**（#fetch-status。持ち主は fetchcards.ts。入力タブは setStatus を借りる）。
           ドロップ・保存・起動時の復元の返事はここ。**ダイアログから入れたものの返事はダイアログの中**、
           カード自身の返事はカードの中。 -->
      <p id="fetch-status" class="status" role="status" aria-live="polite" hidden></p>
      <!-- カード。**新しいものが先頭。** 同じ棋譜を取り直した・貼り直したときは
           カードを増やさない（取得は key = 取得元:棋譜 ID、貼り付けは本文のハッシュ）。
           ⚠️ **起動時は仮の一覧（DB）から取得したカードだけを復元し、裏で 1 枚ずつ取り直す**（2026-11-18）。 -->
      <!-- 自分の棋譜のカード（2026-12-08。owncards.ts）。新規対局と、自分で起こした検討で中継を追い始めたときに Go が立てる。
           ⚠️ **中身は検討の控え**（本文を持たない）。並びは取得・貼り付けたカードの前（今起こしている棋譜が先）。 -->
      <div id="own-cards" class="fetch-cards"></div>
      <div id="fetch-cards" class="fetch-cards"></div>
    </div>

    <!-- 棋譜を読み込むダイアログ（2026-12-06。2026-11-18 の「手入力」のダイアログに貼り付けとファイルを足した）。
         **どれもカードを 1 枚出すだけ**で、出せたらダイアログを閉じる。通る道は貼り付けも手入力も addText。
         ⚠️ **失敗はダイアログの中に出して閉じない**（直して出し直せる）。
         ⚠️ **やめても書きかけは残す**（手入力で取り込めたら空にする）。
         ⚠️ **初期フォーカスは「貼り付け」**（中継の URL をコピーしてきて押す、が一番多い道）。
         ⚠️ **クリップボードは Wails ランタイムで読む**（navigator.clipboard はカスタムスキーム配信の
         webview では当てにできない）。
         ⚠️ **取得も文字コードの判別も Go 側**（kicho）。webview の fetch では CORS で弾かれるうえ、
         **中継の .kif は Shift_JIS** なので、いずれにせよこちらでは扱えない。
         ⚠️ **タイル（ドロップ先）の外に置く**。 -->
    <dialog id="kifu-dialog" class="library-modal kifu-manual">
      <div class="library-head">
        <span class="field-label library-modal-title">棋譜を読み込む</span>
      </div>
      <div class="kifu-dialog-actions">
        <button id="kifu-paste" class="ghost-btn is-primary" type="button"
                title="クリップボードの URL・棋譜 ID・棋譜（KIF / KI2 / CSA）をカードにします">貼り付け</button>
        <button id="kifu-file" class="ghost-btn" type="button"
                title=".kif / .ki2 / .csa を開いてカードにします">ファイルを開く…</button>
      </div>
      <textarea id="kifu-manual-text" class="kifu-text" spellcheck="false"
                placeholder="URL / 棋譜 ID / KIF / KI2 / CSA"></textarea>
      <p id="kifu-manual-status" class="status" role="status" aria-live="polite" hidden></p>
      <div class="library-modal-foot">
        <button id="kifu-manual-cancel" class="ghost-btn" type="button">やめる</button>
        <button id="kifu-manual-ok" class="ghost-btn" type="button">取り込む</button>
      </div>
    </dialog>
  `;

  // 項目の説明をホバーで出す（`hint.ts`）。⚠️ **innerHTML を組んだ直後に 1 回だけ**
  // （中身を描き直さないので付け直しは要らない）。
  attachHints(root);

  // タイルの結果の 1 行（#status）。⚠️ **撮る経路（edittab.ts）と共用する**（HTML の #status の注記）。
  // ほかのタイルはしくじったときだけ書く（うまく行けば行き先のタブが開くので、ここは見えない）。
  const status = root.querySelector<HTMLParagraphElement>("#status")!;
  const errText = (err: unknown) => String(err instanceof Error ? err.message : err);
  const showError = (msg: string) => {
    status.textContent = msg;
    status.classList.add("is-error");
    status.classList.remove("is-warn");
  };
  // 次の操作を始めたら、前にしくじった 1 行は消す（⚠️ **撮った結果の行は消さない** —— 書き換えるのは撮る経路）。
  const clearError = () => {
    if (status.classList.contains("is-error")) {
      status.textContent = "";
      status.classList.remove("is-error");
    }
  };

  // 画面から撮る（2026-12-06 にタイルにした）。**枠を出すだけ**で、撮るのは枠のツールバーのカメラ。
  // ⚠️ **隠す側に回さない** —— 出ていれば手前に出し直す（Go の ShowFrame が Show + Focus）。
  // 出し入れのトグルはタイトルバー。⚠️ **枠の状態をここで覚えない**（`frame:visible` は mainscreen.ts）。
  root.querySelector<HTMLButtonElement>("#tile-capture")!.addEventListener("click", () => {
    clearError();
    void CaptureService.ShowFrame();
  });

  // 画像ファイルを読み込む（2026-09-12）。**撮るのと同じ経路に載る**ので、
  // ここでやるのは Go 側を呼ぶことだけ —— 盤も訂正タブも
  // `capture:shot` / `capture:done` が運ぶ（**受け側を 2 系統にしない**）。
  //
  // ⚠️ **取り消しは失敗ではない**（ダイアログを閉じただけ）。Go 側はパスが空の
  // 結果を返し、イベントも出さないので、**画面を 1 つも変えずに黙って戻る**。
  const imageOpen = root.querySelector<HTMLButtonElement>("#image-drop")!;
  // 落とした画像が読めなかった（2026-11-15。Go の `registerFileDrop`）。**出し方は押したときと同じ**。
  // ⚠️ **読めたときはここでは何もしない** —— 撮った 1 枚と同じ `capture:shot` / `capture:done` が運ぶ。
  Events.On("image:drop-failed", (event: { data: string }) => {
    showError(`画像を読み込めませんでした: ${event.data}`);
  });
  imageOpen.addEventListener("click", () => {
    clearError();
    void (async () => {
      imageOpen.disabled = true;
      try {
        const picked = await CaptureService.OpenImage();
        if (!picked?.path) {
          return; // 取り消し
        }
      } catch (err) {
        showError(`画像を読み込めませんでした: ${errText(err)}`);
      } finally {
        imageOpen.disabled = false;
      }
    })();
  });

  // 新しく対局を始める（2026-08-13。2026-12-06 からタイル → ダイアログ）。**行き先は解析タブ。**
  //
  // ⚠️ **初期局面をフロントで作らない**（Go 側の `position.NewGame` →
  // `core/kifu.StartSFEN`）。手合割 → 盤面は将棋の**仕様**なので、
  // ここに SFEN を書き写すと棋譜から読んだ平手と食い違いうる。
  //
  // ⚠️ **「あなたの手番」が決めているのは視点だけ。** Go 側には渡さない
  // （平手の初期局面はどちらを持っても同じで、局面には効かない）。
  const newgameDialog = root.querySelector<HTMLDialogElement>("#newgame-dialog")!;
  const newgameHandicap = newgameDialog.querySelector<HTMLSelectElement>("#newgame-handicap")!;
  const newgameStart = newgameDialog.querySelector<HTMLButtonElement>("#newgame-start")!;
  const newgameEdit = newgameDialog.querySelector<HTMLButtonElement>("#newgame-edit")!;
  const newgameCancel = newgameDialog.querySelector<HTMLButtonElement>("#newgame-cancel")!;
  const newgameStatus = newgameDialog.querySelector<HTMLParagraphElement>("#newgame-status")!;
  const newgameSides = Array.from(
    newgameDialog.querySelectorAll<HTMLButtonElement>(".turn-group .turn-btn"),
  );
  const showNewgameStatus = (msg: string, kind?: "error") => {
    newgameStatus.textContent = msg;
    newgameStatus.hidden = msg === "";
    newgameStatus.classList.toggle("is-error", kind === "error");
  };
  // 既定は先手（中継の原則と同じ「手前が先手」）。**駒落ちでは下手**で、
  // これも既定のままでよい（下手＝先手＝`b` で、側は平手と同じ）。
  // ⚠️ **選んだ手合割と手番はダイアログを閉じても覚えておく**（次に開いたときに同じ選択から始める）。
  let newgameBlack = true;
  for (const b of newgameSides) {
    b.addEventListener("click", () => {
      newgameBlack = b.dataset.side === "black";
      for (const x of newgameSides) {
        x.classList.toggle("is-active", x === b);
      }
    });
  }
  // 駒落ちのときだけ「先手／後手」を「下手／上手」に言い替える（2026-09-12）。
  //
  // ⚠️ **替えるのは呼び名だけ。** `data-side` も `newgameBlack` も触らない
  // （下手＝先手＝`b`、上手＝後手＝`w` は駒落ちでも同じ）。
  // ⚠️ **「上手が先手」にしないこと** —— 上手が指すのは**初手**で、
  // SFEN 上は後手のまま（駒落ちの初期局面が `w` から始まる。Go 側が持っている）。
  const applyNewgameLabels = () => {
    const dropped = newgameHandicap.value !== "平手";
    for (const b of newgameSides) {
      const black = b.dataset.side === "black";
      b.textContent = dropped ? (black ? "下手" : "上手") : black ? "先手" : "後手";
    }
  };
  newgameHandicap.addEventListener("change", applyNewgameLabels);
  applyNewgameLabels();

  let newgameBusy = false;
  root.querySelector<HTMLButtonElement>("#tile-newgame")!.addEventListener("click", () => {
    showNewgameStatus("");
    newgameDialog.showModal();
    newgameStart.focus();
  });
  newgameCancel.addEventListener("click", () => newgameDialog.close());
  // ⚠️ **作っているあいだは Esc で閉じさせない**（閉じた後に結果が届くと、どこにも出せない）。
  newgameDialog.addEventListener("cancel", (e) => {
    if (newgameBusy) e.preventDefault();
  });

  // ⚠️ **失敗はダイアログの中に出して閉じない**（選び直して出し直せる）。
  newgameStart.addEventListener("click", () => {
    void (async () => {
      if (newgameBusy) return;
      if (!(await confirmStopFollow("新しい対局を始める"))) {
        return;
      }
      newgameBusy = true;
      newgameStart.disabled = true;
      newgameEdit.disabled = true;
      newgameCancel.disabled = true;
      showNewgameStatus("対局を作っています…");
      try {
        const got = await StudyService.NewGame(newgameHandicap.value);
        newgameDialog.close();
        showNewgameStatus("");
        // ⚠️ **視点は局面を描く前に決める。** 後から反転すると、盤とグリッドを
        // 二度組み直すことになる（そのぶん 1 マスずれる隙ができる）。
        opts.setStudyViewpoint(newgameBlack);
        // ⚠️ **タブを先に開いてから描く**（棋譜の読み込みと同じ理由。
        // `display: none` の中ではグリッドを測れないし scrollIntoView も効かない）。
        opts.openStudy(got.state);
      } catch (err) {
        showNewgameStatus(`対局を始められませんでした: ${errText(err)}`, "error");
      } finally {
        newgameBusy = false;
        newgameStart.disabled = false;
        newgameEdit.disabled = false;
        newgameCancel.disabled = false;
      }
    })();
  });

  // 訂正タブを置き換えるタイルの共通（「訂正タブで調整」と詰将棋）。
  //
  // ⚠️ **撮った画像に紐づくものを全部片付けること**（呼び出し側の editHandicap / editEmpty）。
  // 訂正タブは元々「撮った 1 枚を直す面」で、画像・認識の情報・学習への送信がぶら下がっている。
  // 残したまま別の局面を入れると、**別の画像のラベルとして訂正結果を送れてしまう**。
  //
  // ⚠️ **確認を挟むこと** —— 訂正中の局面を捨てる操作なので、撮ったものが載っているときは黙って上書きしない。
  // ⚠️ **`window.confirm` は使わない**（`popup.ts` の先頭の理由。押した場所で聞く）。
  // ⚠️ **初期フォーカスは「やめる」**（捨てる操作なので、Enter の連打で消えない）。
  // うまく行けば訂正タブが開くので、ここに書くのはしくじったときだけ。
  const replaceEdit = (x: number, y: number, label: string, run: () => Promise<void>) => {
    const go = () => {
      clearError();
      void (async () => {
        try {
          await run();
        } catch (err) {
          showError(`並べられませんでした: ${errText(err)}`);
        }
      })();
    };
    if (!opts.editLoaded()) {
      go();
      return;
    }
    openPopup(x, y, {
      label: "訂正タブの局面を置き換え",
      focus: 1,
      items: [
        { label, kind: "danger", onPick: go },
        { label: "やめる", onPick: () => {} },
      ],
    });
  };

  // 「訂正タブで調整」（2026-09-12）。**独自ハンデの入口**で、行き先だけが訂正タブ。
  // 表に無いハンデは `core/kifu` の表には無いので、**近い手合割から始めて駒を足し引きする**。
  // ⚠️ **ダイアログを閉じてから聞く** —— 確認のメニュー（`popup.ts`）は body に置くので、
  // モーダルのダイアログが開いたままだとその下に隠れる（`asktext.ts` の注記と同じ話）。
  newgameEdit.addEventListener("click", (e) => {
    if (newgameBusy) return;
    const handicap = newgameHandicap.value;
    newgameDialog.close();
    replaceEdit(e.clientX, e.clientY, `訂正タブを「${handicap}」で置き換える`, () =>
      opts.editHandicap(handicap),
    );
  });

  // 詰将棋（2026-09-12）。**空の盤を訂正タブへ。** 決めるものが無いのでダイアログは出さない。
  // ⚠️ **こちらは駒台を逆算したまま始める**（「残り全部は玉方の持駒」）。**手合割のチェックは入れない。**
  root.querySelector<HTMLButtonElement>("#tile-mate")!.addEventListener("click", (e) => {
    replaceEdit(e.clientX, e.clientY, "訂正タブを空の盤で置き換える", () => opts.editEmpty());
  });

  // ---- 棋譜を読み込む（カード）--------------------------------------------
  //
  // ⚠️ **取得元の判別も取得も、URL か本文かの見分けも、棋譜かどうかの判定も Go 側（KifuService）。**
  // ここは入り方（貼り付け・手入力・ファイル・ドロップ）をカードへ繋ぐだけ。
  // ⚠️ **状態の行・カードはあちらが持つ**（2026-09-12）。
  // 解析も登録も**カード**の操作なので、こちらが触るのは行き先（解析タブ・棋譜タブの一覧）だけ。
  // ⚠️ **フロントで KIF を解釈しないこと**（将棋の仕様は core に一本化する）。
  const cards = mountFetchCards(root, {
    confirmAnalyze: () => confirmStopFollow("棋譜を解析タブへ送る"),
    // 棚を通らない経路だが、**描き方は棚から送ったときと同じ**（KifuLoad）。
    onAnalyze: (got) => opts.openStudy(got.state),
    onSaved: () => opts.onKifuSaved(),
  });

  // 自分の棋譜のカード（2026-12-08。owncards.ts）。⚠️ **状態の行は取得カードのものを借りる**（行は 1 つ）。
  const ownCards = mountOwnCards(root, {
    confirmAnalyze: () => confirmStopFollow("自分の棋譜を解析タブで開く"),
    onAnalyze: (got) => opts.openStudy(got.state),
    onSaved: () => opts.onKifuSaved(),
    setStatus: (msg, kind) => cards.setStatus(msg, kind),
  });

  // 棋譜を読み込むダイアログ（2026-12-06。タイルから開く）。**貼り付け・ファイル・手入力のどれもカードを 1 枚出すだけ**で、
  // 出せたら閉じる。⚠️ **失敗はダイアログの中に出して閉じない**（直して出し直せるように）。
  // ⚠️ **やめても書きかけは残す**（手入力で取り込めたときだけ空にする）。
  const kifuDialog = root.querySelector<HTMLDialogElement>("#kifu-dialog")!;
  const manualText = kifuDialog.querySelector<HTMLTextAreaElement>("#kifu-manual-text")!;
  const manualStatus = kifuDialog.querySelector<HTMLParagraphElement>("#kifu-manual-status")!;
  const manualOk = kifuDialog.querySelector<HTMLButtonElement>("#kifu-manual-ok")!;
  const manualCancel = kifuDialog.querySelector<HTMLButtonElement>("#kifu-manual-cancel")!;
  const kifuPaste = kifuDialog.querySelector<HTMLButtonElement>("#kifu-paste")!;
  const kifuFile = kifuDialog.querySelector<HTMLButtonElement>("#kifu-file")!;
  const kifuButtons = [kifuPaste, kifuFile, manualOk, manualCancel];
  const showManualStatus = (msg: string, kind?: "error") => {
    manualStatus.textContent = msg;
    manualStatus.hidden = msg === "";
    manualStatus.classList.toggle("is-error", kind === "error");
  };
  root.querySelector<HTMLButtonElement>("#kifu-drop")!.addEventListener("click", () => {
    showManualStatus("");
    kifuDialog.showModal();
    kifuPaste.focus();
  });
  manualCancel.addEventListener("click", () => kifuDialog.close());
  // ⚠️ **取り込んでいるあいだは Esc で閉じさせない**（閉じた後に結果が届くと、どこにも出せない）。
  let kifuBusy = false;
  kifuDialog.addEventListener("cancel", (e) => {
    if (kifuBusy) e.preventDefault();
  });
  // run はダイアログの 3 つの入り方の共通の段取り。got が false なら取り消し（ダイアログは閉じない・何も出さない）。
  const runKifu = async (run: () => Promise<boolean>) => {
    if (kifuBusy) return;
    kifuBusy = true;
    for (const b of kifuButtons) b.disabled = true;
    // 状態の行は始める前に消す（⚠️ 終わってから消すと、取得が出した「取れなかった対局」も消える）。
    cards.setStatus("");
    try {
      if (await run()) {
        showManualStatus("");
        kifuDialog.close();
      }
    } catch (err) {
      showManualStatus(errText(err), "error");
    } finally {
      kifuBusy = false;
      for (const b of kifuButtons) b.disabled = false;
    }
  };

  // readClipboard はクリップボードの文字を読む（ダイアログの「貼り付け」とタイルの「棋譜を貼り付け」で共用）。
  // ⚠️ **クリップボードは Wails ランタイム**（`navigator.clipboard` は当てにできない。`library.ts` と同じ）。
  const readClipboard = async (): Promise<string> => {
    let text: string;
    try {
      text = (await Clipboard.Text()).trim();
    } catch (err) {
      throw new Error(`クリップボードを読めませんでした: ${errText(err)}`);
    }
    if (!text) {
      throw new Error("クリップボードに文字がありません。");
    }
    return text;
  };

  // 貼り付け（2026-11-18）。**クリップボードの中身をカードにするだけ**（URL でも棋譜でもよい）。
  kifuPaste.addEventListener("click", () => {
    void runKifu(async () => {
      const text = await readClipboard();
      showManualStatus("読み込んでいます…");
      await cards.addText(text, "貼り付け");
      return true;
    });
  });

  // 棋譜を貼り付けのタイル（2026-12-10）。**ダイアログを通さず**、上の「貼り付け」と同じ道でカードにする。
  // ⚠️ **返事は群の状態の行**（`#fetch-status`。ダイアログが無いので失敗もここ）。
  const pasteTile = root.querySelector<HTMLButtonElement>("#tile-kifu-paste")!;
  pasteTile.addEventListener("click", () => {
    if (pasteTile.disabled) return;
    pasteTile.disabled = true;
    void (async () => {
      try {
        const text = await readClipboard();
        cards.setStatus("読み込んでいます…");
        await cards.addText(text, "貼り付け");
        cards.setStatus("");
      } catch (err) {
        cards.setStatus(errText(err), "error");
      } finally {
        pasteTile.disabled = false;
      }
    })();
  });

  // 手入力（2026-11-18）。**貼り付けと同じものを打ち込む**だけで、通る道も同じ（`addText`）。
  const submitManual = () =>
    runKifu(async () => {
      showManualStatus("読み込んでいます…");
      await cards.addText(manualText.value, "手入力");
      manualText.value = "";
      return true;
    });
  manualOk.addEventListener("click", () => void submitManual());
  // Ctrl+Enter でも取り込む（Enter は改行。⚠️ **変換中は確定であって取り込みではない**）。
  manualText.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && !e.isComposing) {
      e.preventDefault();
      void submitManual();
    }
  });
  // 打ち始めたら「取り込む」を主役にする（空のあいだは「貼り付け」が主役）。
  const applyManualPrimary = () => {
    const typed = manualText.value.trim() !== "";
    manualOk.classList.toggle("is-primary", typed);
    kifuPaste.classList.toggle("is-primary", !typed);
  };
  manualText.addEventListener("input", applyManualPrimary);
  kifuDialog.addEventListener("close", applyManualPrimary);
  applyManualPrimary();

  // ファイルを開く（2026-11-15。2026-11-18 から**カードにする**）。⚠️ **文字コードをここで持たないこと** ——
  // 開いた本文のまま登録されたら元の文字コードを残すのは Go 側（`KifuService.ImportKIF`）。
  // ⚠️ **取り消しは失敗ではない**（空の本文が返る。ダイアログを閉じず、何も出さない）。
  // ⚠️ **ファイルの中身は本文として扱う**（`addPasted`。URL かどうかを見ない）。
  kifuFile.addEventListener("click", () => {
    void runKifu(async () => {
      let got;
      try {
        got = await KifuService.OpenKifuFile();
      } catch (err) {
        throw new Error(`ファイルを読み込めませんでした: ${errText(err)}`);
      }
      if (!got?.text) {
        return false; // 取り消し
      }
      showManualStatus("読み込んでいます…");
      await cards.addPasted(got.text, got.name);
      return true;
    });
  });
  // `kifu:dropped` の中身（Go の `app.KifuDrop`）。⚠️ **bindings には出ない**（`DropKifuFiles` は
  // `//wails:ignore` なので型が生成されない）ので、ここで形を書く。**Go の json タグと揃えること。**
  type KifuDrop = { name: string; text: string; encoding: string; error: string; skipped: number };
  // ドラッグ＆ドロップ（2026-11-15）。**読むのは Go 側**（`KifuService.DropKifuFiles`。落ちた先が
  // この群のときだけ）で、ここは届いた中身をカードにするだけ。⚠️ **2 つ目以降は読まない**（Go 側）。
  Events.On("kifu:dropped", (event: { data: KifuDrop }) => {
    const got = event.data;
    if (got.error) {
      cards.setStatus(`ファイルを読み込めませんでした: ${got.error}`, "error");
      return;
    }
    void cards.addPasted(got.text, got.name).then(
      () => {
        cards.setStatus(
          got.skipped > 0 ? `${got.name} を読み込みました。ほかの ${got.skipped} 個は読んでいません` : "",
          got.skipped > 0 ? "warn" : "",
        );
      },
      (err) => cards.setStatus(`ファイルを読み込めませんでした: ${errText(err)}`, "error"),
    );
  });

  return { captureStatus: status, shown: () => void ownCards.refresh() };
}
