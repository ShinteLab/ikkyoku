// 訂正タブの中身の HTML（`writeEditTabMarkup`）。要素を引いて組むのは `edittab.ts` とそこから組む部品。
// 2026-12-06 に edittab.ts から分けた。⚠️ id と class を変えるときは、それらの querySelector も直すこと。
import { FiCopy, FiImage } from "react-icons/fi";
import { iconMarkup } from "./icon";

export function writeEditTabMarkup(root: HTMLElement): void {
  // ⚠️ **この中の HTML コメントにバッククォートを書かないこと**（`mainscreen.ts` の同じ注記。`check-css.mjs` が見ている）。
  root.innerHTML = `
    <!-- 何も載せていないときの 1 行（2026-12-06。ユーザーの指定の文言「局面がありません。入力へ」）。
         「入力へ」を押すと入力タブへ移る。⚠️ **ほかの説明を足さない**（まっさらの面に置くのはこれだけ）。 -->
    <div class="blank-note" hidden>
      <span>局面がありません。</span>
      <button class="ghost-btn is-primary blank-note-go" type="button">入力へ</button>
    </div>
    <!-- 上段。左に警告、右に「認識結果に戻す」。
         局面として成立していない点は**盤より上に出す**(訂正しながら見るものなので、
         盤の下だと見落とすし、件数で下の行が動く)。中身は**今の局面**(EditState)の
         値で、「認識詳細情報」側の同じ見出しとは別物(あちらは認識した時点の記録)。
         やり直しのボタンは**訂正した内容を捨てる操作**なので、押し間違えないよう
         盤から遠い右上に離し、赤くしてある。 -->
    <div class="board-head">
      <ul id="board-warnings" class="warnings is-compact" hidden></ul>
      <!-- ⚠️ **表示視点（反転）のボタンはここに戻さないこと**（2026-08-18 に外した）。
           訂正は**撮った画像と見比べて直す**作業なので、盤は撮ったとおりで固定する。
           裏から眺める選択肢があると、盤の下の「目線」と混同する
           （あちらは**局面そのものの向き**の話で、押すと解析へ渡す局面が回る）。
           反転が要るのは解析タブのほうで、そちらには残してある。 -->
      <button id="edit-reset" class="danger-btn" type="button" hidden
              title="訂正を捨てて、認識したときの盤面に戻します">認識結果に戻す</button>
    </div>

    <div class="board-area">
      <!-- 撮った画像。**訂正中だけ盤の左に出す**(確定したら畳む)。
           訂正は「原本を見ながら 1 マスずつ直す」作業なので、原本が折りたたみの
           中にあると成立しない（**畳んでいても必ず見えていること**）。
           **盤は 560px より大きくならない**ので、
           左の余白はもともと遊んでおり、ここに置くのは盤を狭めない。

           ⚠️ **盤だと判定した矩形とマス割りをここに重ねる**(2026-09-13)。
           以前は矩形で黙って切り取るだけで、**矩形そのものは「認識詳細情報」の
           折りたたみの中にしか無かった**。そのため認識がおかしいときに
           「矩形がずれているのか、駒種を外しているのか」が訂正の手を止めずには
           分からず、**撮った画像のほうを疑うことになった**(2026-09-12 の
           撮った 1 枚。実際には矩形はピクセル単位で合っていた)。
           **判断に要るものを、判断する場所に出す。**

           ⚠️ **切り取っても余白を残すこと。** 矩形が画像の縁と重なると線が
           見えず、「判定した範囲」を確かめられない(切り取ったことすら分からない)。

           ⚠️ **信頼度・保存先・推論器は「認識詳細情報」のまま。** あちらは
           「認識がどれくらい外したか」の記録で、ここは「今直している 1 枚」。
           もとの画像は「認識詳細情報」と**同じ CaptureResult.thumbnail**。 -->
      <div id="capture-ref" class="capture-ref" hidden>
        <div class="capture-ref-head">
          <span class="field-label">撮った画像</span>
          <button id="capture-ref-scope" class="ghost-btn is-tiny" type="button"
                  title="盤だと判定した範囲を拡大するか、撮った画像の全体を出すかを切り替えます">画像全体</button>
        </div>
        <svg id="capture-ref-svg" class="capture-ref-svg" preserveAspectRatio="xMidYMid meet"
             role="img" aria-label="訂正のもとになった画像">
          <image id="capture-ref-image" />
          <g id="capture-ref-marks" class="capture-ref-marks"></g>
        </svg>
      </div>
      <!-- 盤と駒台の配置。**後手の駒台は盤の左上、先手の駒台は右下**
           (実際の将棋盤と同じ並び)。訂正モードのときだけ出る。 -->
      <div id="board-with-hands" class="board-with-hands">
        <div id="hand-white-slot" class="hand-slot"></div>
        <!-- .board-stage は盤と同じ大きさの箱。訂正 UI の 9x9 グリッドを
             ここに重ねる(editor.ts)。**幅の上限は盤の固有サイズと揃えること**
             (--board-max。ずれるとマスの当たり判定が 1 マスずれる)。 -->
        <div id="board-stage" class="board-stage">
          <shogi-board id="board" hidden></shogi-board>
        </div>
        <!-- 「足りない駒」は先手の駒台の**上**（後手の駒台と左右対称の位置）。
             縦 1 列に 8 種を並べるので、盤の半分の高さが要る。 -->
        <div id="missing-slot" class="hand-slot"></div>
        <div id="hand-black-slot" class="hand-slot"></div>
      </div>
      <p id="board-placeholder" class="board-placeholder">まだ撮っていません。</p>
    </div>
    <!-- 目線（2026-08-18 に手番の行から盤の下へ出した）。中身は editor.ts が入れる。
         **撮った画像がどちら側から写したものか**で、⚠️ **盤は 1 マスも動かない**
         （効くのは解析へ渡すときに 180 度回すかどうかだけ）。

         ⚠️ **手番の行に戻さないこと。** 「目線」と「手番」は別の事実なのに、
         同じ見た目のボタンが隣り合っていると同じものの選択肢に見える。
         ⚠️ **盤のすぐ下に置くこと** —— 言っているのは「この盤がどちら向きか」なので、
         盤から離すと何に対する設定なのか分からなくなる。


         ⚠️ **「手合割か」をここに並べないこと**（2026-09-12 に一度置いて外した）。
         あれは「足りない駒」の枠の意味そのものを変えるので、**枠の中**に置く
         （missing-zone のチェック）。ここに出すと、何が変わるのか分からない。 -->
    <div id="edit-view-row" class="edit-view-row"></div>

    <!-- 認識詳細情報（旧デバッグタブ）。**盤の下・「この局面を解析する」の上**
         （2026-08-18。盤の上＝警告のすぐ下から移した）。

         ⚠️ **盤より上へ戻さないこと。** 開くと**盤が下へ押される**ので、
         中を見たいときに**盤が視界から消える**（そのために訂正タブを
         スクロールさせていた）。下なら**盤は動かず、下に伸びるだけ**。

         ⚠️ **幅は「撮った画像 + 盤」の全体**（盤の左の列に押し込まない）。
         中身は横に長い行（推論器のパス・警告の文）と等倍のサムネイルなので、
         半分の幅では折り返しと縦スクロールだらけになる。

         ⚠️ **中身は認識した時点の記録**（CaptureResult）。盤の上の警告や
         盤の脇の駒台（EditState）とは**別の値**で、訂正しても変わらない。
         同じ見出しが 1 つの画面に 2 度出るが、**読む目的が違う**ので
         片方を消さないこと（上＝今の局面を直すための情報、
         ここ＝認識がどれくらい外したかの記録）。

         ⚠️ **中は「撮った画像 → 認識の情報」の順**（2026-08-18 に入れ替えた）。
         最初に見るのは**撮れているかどうか**で、確信度や推論器はそれを見た
         あとの話。畳んだ状態から開いて、まず画像が目に入るのが正しい。

         ⚠️ **撮った画像（.capture-ref）はこの折りたたみの外**（盤の左）。
         訂正は「原本を見ながら直す」作業なので、**畳んだら消えるところに
         原本を置かない**（中にも画像はあるが、あちらは重ね表示つきの記録）。 -->
    <details id="debug-details" class="debug-details">
      <summary id="debug-summary">認識詳細情報</summary>
      <div class="debug-body">
        <div class="debug-shot">
          <div class="debug-shot-head">
            <span class="field-label">撮った画像</span>
            <button id="shot-path" class="path-btn" type="button" hidden>
              <span class="path-name"></span>${iconMarkup(FiCopy)}
            </button>
            <button id="shot-copy-image" class="path-btn is-icon-only" type="button" hidden
                    aria-label="画像をコピー"
                    title="画像そのものをクリップボードにコピー">${iconMarkup(FiImage)}</button>
            <label class="overlay-toggle">
              <input id="overlay-toggle" type="checkbox" checked />
              認識の重ね表示
            </label>
          </div>
          <div id="shot" class="shot" hidden>
            <img id="thumbnail" class="thumbnail" alt="直近のキャプチャ" />
            <svg id="overlay" class="overlay" preserveAspectRatio="none" aria-hidden="true"></svg>
          </div>
        </div>

        <div class="debug-row">
          <button id="reload-btn" class="ghost-btn" type="button"
                  title="学習データを更新したあとに押すと、認識器を読み込み直します">認識器を再読み込み</button>
          <p id="recognizer" class="recognizer"></p>
        </div>

        <div id="confidence-row" class="hand-row" hidden>
          <span class="field-label">検出</span>
          <span id="confidence" class="note"></span>
        </div>
        <div id="region-row" class="hand-row" hidden>
          <span class="field-label">盤面</span>
          <span id="region" class="note"></span>
        </div>
        <div id="predictor-row" class="hand-row" hidden>
          <span class="field-label">推論器</span>
          <span id="predictor" class="note"></span>
        </div>
        <div id="hand-row" class="hand-row" hidden>
          <span class="field-label">駒台</span>
          <span id="hand" class="hand"></span>
          <span class="note">先後不明</span>
        </div>
        <ul id="warnings" class="warnings" hidden></ul>
      </div>
    </details>

    <!-- ⚠️ **この並びを崩さないこと**（2026-08-18 に並べ替えた）:
         **手番・手数 → SFEN → 訂正データを送信 → この局面を解析する。**

         上から順に効く。**SFEN は手番が決まって初めて組み上がり**、
         送信はその SFEN を送り、解析はそこまでが済んで初めて通る。
         以前は「この局面を解析する」が一番上（手番より上）にあり、
         **手番を入れないと押せないボタンが、その手番より上にある**という
         順序になっていた。 -->
    <div id="editor" class="editor"></div>
    <p id="edit-status" class="status" role="status" aria-live="polite"></p>
    <!-- ⚠️ **「解析へ渡す SFEN」の行と「駒台」の行はここに戻さないこと**
         （2026-08-18 に外した）。

         駒台は**盤の脇に駒そのものが並んでいる**ので、文字の要約は同じことを
         2 度言っているだけだった。解析へ渡す SFEN は、**後手目線のときだけ
         行が増えて下がずれる**うえ、丸ごと読みたい場面がほとんど無い。

         ⚠️ **黙って回さない、という約束は残す** —— 後手目線のときは
         SFEN の後ろに「（解析へは反転して送信）」と添える（下の #sfen-note）。 -->
    <div class="sfen-row">
      <span class="field-label">SFEN</span>
      <code id="sfen" class="sfen">-</code>
      <!-- ⚠️ **後手目線のときだけ出す。** 画面に出ている局面と、エンジンが読む
           局面が上下逆になるので、**何も言わずに回さない**。全文は title に出す。 -->
      <span id="sfen-note" class="note is-caution" hidden>（解析へは反転して送信）</span>
    </div>
    <!-- 訂正した局面を suteme の学習データとして送る。設定で有効にしていない
         ときは行ごと出さない。**押したときだけ送る**(自動送信はしない)。

         ⚠️ **確定を待たない。** 送るのは labelSfen（未確定でも持ち駒を
         落とさない画像ラベル用の SFEN）なので、手番や駒台の先後が決まって
         いなくても学習の役には立つ（設計原則3）。何が落ちるかは note に出る。
         ⚠️ **だから「この局面を解析する」より上**（手番に依らない操作を、
         手番が決まって初めて押せるボタンの下に置かない）。 -->
    <div id="train-row" class="train-row" hidden>
      <button id="train-send" class="ghost-btn" type="button"
              title="この画像と訂正した盤面を、suteme の学習データとして登録します">訂正データを送信</button>
      <!-- 送る SFEN のために妥協した点(手番が未決・先後未決の持ち駒)。
           **送る前に出す**(何が落ちるか分からないまま送らせない)。 -->
      <span id="train-note" class="note is-caution"></span>
      <span id="train-send-status" class="note"></span>
    </div>
    <!-- 訂正タブの唯一の出口。中身は editor.ts が入れる（ボタンと操作の説明）。 -->
    <div id="edit-confirm-row" class="edit-bar"></div>
  `;
}
