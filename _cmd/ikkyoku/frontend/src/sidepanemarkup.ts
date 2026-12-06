// 盤の右の列（解析の面）の中身の HTML（2026-12-06 に `sidepane.ts` から切り出した）。
//
// ⚠️ **組むのは `sidepane.ts` の `mountSidePane`**（`host.innerHTML` に入れる）。ここは文字列を返すだけ。
// 要素を引くのも、イベントを付けるのもあちら（と、あちらが組む `sidepane*.ts`）。
// ⚠️ **template literal の中なので、コメントにもバッククォートを使わないこと**（文字列がそこで切れる）。
import { FiMessageSquare, FiRefreshCw, FiRss } from "react-icons/fi";

import { iconMarkup } from "./icon";

// sidePaneMarkup は `#study-side` の中身（警告・解析の行・エンジンの枠・境目のバー・手順・コメント欄）。
export function sidePaneMarkup(): string {
  return `
            <!-- 確定した局面でも警告は出うる（詰将棋のように「論理的におかしくても
                 正しい」局面があるため。設計原則3）。変な評価値が出たときの手掛かり。
                 ⚠️ **盤の上に置かないこと**（2026-08-12 に上段ごと外した）——
                 めったに出ないもののために、盤の高さを常に削ることになる。 -->
            <ul id="study-warnings" class="warnings is-compact side-part-analyze" hidden></ul>
            <!-- エンジン解析（Phase 4）。**確定した局面にだけかかる。**
                 確定していない局面はそもそもこのタブに来ない（Go 側の
                 StudyService.Adopt が断る）ので、ここでの「押せない理由」は
                 「まだ何も採っていない」だけになった。

                 ⚠️ **局面を採り直したら結果を消す。** 評価値は「その局面の」値なので、
                 盤が変わったあとも残っていると、別の局面の値を今の盤の評価だと読ませる。 -->
            <div id="analyze-row" class="analyze-row side-part-analyze" hidden>
              <button id="analyze-run" class="ghost-btn" type="button">解析</button>
              <!-- 詰み探索（2026-09-12）。**通常の解析とは別のエンジンに投げる**
                   （設定タブで「詰将棋」を付けた登録。go mate → checkmate）。

                   ⚠️ **詰将棋のときだけ出す、にはしていない。** 「ここで詰むか」は
                   普通の対局でも読みたいもので、詰将棋かどうかは押す理由の一部でしかない。
                   ⚠️ **詰将棋エンジンが無ければ押したときに理由が出る**（出し分けない
                   ——「押せないボタン」より「押したら理由が出る」ほうが次の一手が分かる）。 -->
              <button id="mate-run" class="ghost-btn" type="button"
                      title="今の局面が詰むかを詰将棋エンジンに解かせます（設定タブで「詰将棋」を付けた登録を使います）">詰み</button>
              <!-- 連続モード（2026-08-11）。**既定で入**。
                   手を進めるたびに勝手に解析し直すので、押す操作が要らなくなる。
                   手順を辿りながら評価値の変化を追うのがこのタブの目的なので、
                   **1 手ごとにボタンを押すほうが例外的**。

                   ⚠️ **エンジンの寿命は変わらない**（解析 1 回ぶん）。前の解析を止めて
                   から起こし直すだけで、常駐にはしない。 -->
              <label class="analyze-continuous"
                     title="手を進めるたびに解析し直します。前の解析は止めてから起こし直すので、エンジンが常駐するわけではありません">
                <input id="analyze-continuous" type="checkbox" checked />
                <span>連続</span>
              </label>
              <label class="analyze-time">
                <select id="analyze-seconds"
                        title="考える時間。途中で切っても、そこまでの評価値は出ます。「無制限」は停止するまで考え続けます（そのあいだエンジンは起動したままです）">
                  <!-- 1〜10 秒を刻んで、そのあと 30 秒と無制限（2026-08-15）。
                       ⚠️ **細かいのは短いほうだけでよい** —— 連続解析は
                       「手数 × 秒数」で待ち時間が決まるので、**1 秒の差が
                       150 手では 2 分半になる**（長いほうは刻んでも使い分けない）。
                       ⚠️ **既定は 3 秒**（selected を付けた option）。変えると
                       連続解析のボタンの文言と見積もりが一緒に動く。
                       ⚠️ template literal の中なので、コメントにバッククォートを
                       使わないこと（文字列がそこで切れる）。 -->
                  <option value="1">1秒</option>
                  <option value="2">2秒</option>
                  <option value="3" selected>3秒</option>
                  <option value="4">4秒</option>
                  <option value="5">5秒</option>
                  <option value="6">6秒</option>
                  <option value="7">7秒</option>
                  <option value="8">8秒</option>
                  <option value="9">9秒</option>
                  <option value="10">10秒</option>
                  <option value="30">30秒</option>
                  <option value="0">無制限</option>
                </select>
              </label>
              <!-- ⚠️ **「全て表示」もここには無い**（2026-08-15）。**エンジンごと**なので、
                   入口は本数（MultiPV）と同じ**エンジンの見出し**。 -->
              <!-- ⚠️ **候補手の本数（MultiPV）の欄はここには無い**（2026-08-15 に外した）。
                   **エンジンごとの設定**になったので、入口は下の**エンジンの見出し**。
                   全エンジン共通の欄を 1 つ置くと、速いエンジンは多めに・重いエンジンは
                   1 本、という使い分けができない（複数を同時に走らせる意味が薄れる）。
                   ⚠️ **ここに戻さないこと**（同じ値の入口が 2 つになる）。 -->
              <span id="analyze-meta" class="note"></span>
              <!-- 押せない理由。**ツールチップだけにしない**（ホバーしないと読めない）。 -->
              <span id="analyze-hint" class="note is-caution" hidden></span>
            </div>
            <!-- エンジンごとの結果（2026-08-11）。設定で「解析に使う」を付けたエンジンが
                 **同時に走り、ここに縦に並ぶ**。エンジンが違えば同じ局面の評価が食い違う
                 のが普通で、**その食い違いこそ見たいもの**（どれが正しいかは局面による）。

                 ⚠️ **エンジンをまたいで結果を合成しないこと**（平均も多数決も取らない）。
                 並べて人が読む。中の候補手（MultiPV）は **1 本しか来なくても一覧の形で
                 出す** —— 次善手を辿るのが構想の中心なので、複数本になるのが前提の作り。 -->
            <div id="analyze-engines" class="analyze-engines side-part-analyze" hidden></div>
            <!-- エンジンの結果と手順の境目（2026-08-15）。**高さは人が決める。**
                 ⚠️ **候補の本数で自動では動かさない** —— 動かすと、手で決めた高さが
                 解析のたびに上書きされる。書き換えるのは --analyze-engines-h
                 ただ 1 つで、余りは手順のリストがもらう。
                 ⚠️ **他の 2 本（評価値グラフ・解析の列）と操作の形を揃えること。** -->
            <div id="analyze-split" class="split-bar side-part-analyze" role="separator" hidden
                 aria-orientation="horizontal" aria-label="解析結果の高さ" tabindex="0"
                 title="ドラッグで解析結果の高さを変えます（余りは手順に渡ります）。上下キーでも動きます"></div>
            <p id="analyze-status" class="note is-caution side-part-analyze" hidden></p>
            <!-- 手順（Phase 5「手を進める UI」）。**盤の右の列の下半分。**
                 ⚠️ **高さを中身に依存させないこと**（中でスクロールさせる）。 -->
            <!-- 手順の見出しの行。**連続解析もここに置く**（2026-08-12）。
                 「1手戻す」と同じ高さに並べて、**手順に対する操作**であることを
                 位置で示す（下に並んでいるリストが対象）。

                 ⚠️ **解析の行に戻さないこと。** あちらは「今の局面」に対する操作の行。

                 ⚠️ **解析の行の「連続」（連続モード）とは別物。** あちらは
                 「手を進めるたびに今の局面を解析し直す」で、局面を動かすのは人。
                 こちらは**局面を動かすほうも自分でやる**。名前が似ているので、
                 片方を直すときにもう片方と混同しないこと。

                 ⚠️ **範囲の指定は無い**（2026-08-12 に手数の欄を外した）。
                 **今見ている局面から最後の手まで**を順に解析する。始点は
                 手順リストや評価値グラフを押して決める —— **どこから始めるかは
                 「今どこを見ているか」で既に決まっている**ので、同じことを
                 数字でもう一度言わせない。

                 ⚠️ **考える秒数が「無制限」だと使えない**（1 手目で止まったまま
                 次へ進めない）。理由は押せない側に出す。 -->
            <!-- 再読み込み（2026-08-13）。**URL から読み込んだときだけ出す。**
                 中継の .kif は 1 手進むたびに書き換わるので、同じ URL を
                 読み直して**手順を最新にする**のがこのボタン。

                 ⚠️ **入力タブから読み直させないこと** —— あちらを通ると
                 根ごと入れ替わるので**評価値が全部消える**。こちらは
                 食い違ったところから先だけを差し替える（判断は Go 側の
                 StudyService.ReloadKifu。**フロントで手順を突き合わせない**）。

                 ⚠️ **出す条件は StudyState.sourceUrl。** 入力タブの URL 欄の
                 中身で判断しないこと（欄はいつでも書き換えられるので、
                 **今の手順がどこから来たか**とは別物になる）。 -->
            <div class="study-move-head side-part-moves">
              <!-- ⚠️ **十字キーの上下で辿れることは title でしか言っていない**
                   （2026-08-18）。行に文字を足すと、そのぶん手順のリストが
                   短くなる（この列は縦の取り合いが厳しい）。 -->
              <span class="field-label" title="↑ で1手戻る／↓ で1手進む">手順</span>
              <!-- 取り直しは**「手順」の真横**（2026-08-15。以前は右側の
                   ghost-btn だった）。⚠️ **取り直す相手は「その手順」**なので、
                   見出しの隣に置いて位置で対象を示す（連続解析のボタンを
                   手順の見出しの行へ移したのと同じ考え方）。
                   ⚠️ **アイコンだけなので、意味は aria-label / title が持つ。**
                   文言は showStudy が URL つきで入れ替える。 -->
              <button id="study-reload" class="icon-btn" type="button" hidden
                      aria-label="棋譜を再読み込み">${iconMarkup(FiRefreshCw)}</button>
              <!-- 自動更新（2026-09-26）。**再読み込みの隣**（取り直す相手が同じ）。
                   押すたびに入切が入れ替わり、入っているあいだは一定の間隔で
                   取り直して、**最新手を見ていれば新しい手へ付いていく**。
                   ⚠️ **出す条件は再読み込みと同じ**（StudyState.sourceUrl）。
                   ⚠️ **入切は Go 側が持つ**（StudyState.kifuFollow）—— 切り離した
                   窓でも同じ入切が見えるように。刻むのは持ち主の窓だけ。
                   ⚠️ **絵は変わらないので、今どちらかは aria-pressed の色だけが伝える。**
                   ⚠️ **盤の脇の「中継を追う」（study-follow）とは別物。** あちらは
                   **画面を撮って**盤から手を起こす（Phase 6）。こちらは **URL の棋譜**。
                   ⚠️ **絵は枠の「中継を追う」（電波。FiRadio）と同じにしないこと**（2026-10-10）——
                   同じ絵だと同じ機能に見える。こちらは URL から取り直すのでフィードの絵（FiRss）。
                   ⚠️ **入のときの色は盤の札（棋譜を自動更新中）と同じ緑**（is-kifu-live）。
                   既定の入（青）だと、札と同じものの入切だと読めなかった。 -->
              <button id="study-kifu-follow" class="icon-btn is-kifu-live" type="button" hidden
                      aria-pressed="false"
                      aria-label="棋譜を自動更新">${iconMarkup(FiRss)}</button>
              <!-- ⚠️ **「棋譜に登録」のアイコンは外した**（2026-09-26）。棋譜タブに
                   入れるのは終局してからで、しかも再読み込みの隣では押し間違える。
                   **棋譜タブに入れたときに同じ出どころの検討が結ばれる**ので
                   （入力タブのカードの「棋譜に保存」）、ここは要らない。
                   **この行に戻さないこと。** -->
              <!-- ⚠️ **文言は syncBatchButton が入れる**（「x手目から解析」）。
                   ここに書いてあるのは、まだ局面が無いときの見た目だけ。
                   ⚠️ この markup は template literal の中なので、
                   コメントにバッククォートを使わないこと（文字列がそこで切れる）。 -->
              <button id="analyze-batch-run" class="ghost-btn" type="button">連続解析</button>
            </div>
            <!-- ⚠️ **「1手戻す」は無くなった**（2026-08-13。分岐を入れる前段）。
                 手順を短くするのは**リストの手を右クリック**するだけで、
                 消えるのは**その手とその先**。ボタンは「今どこを見ているか」に
                 依存していて、戻って見ている最中に押すと何が消えるのか
                 画面から読めなかった。**ボタンを戻さないこと。** -->
            <!-- 手順のリストと、その左下に重ねるコメント欄のボタン（2026-10-04）。
                 ⚠️ **ボタンに行を割かないこと**（一度ボタンだけの行を作って、
                 手順が 1 行減るのを嫌われた）。**リストの左下に重ねる**（手数の列に
                 被ってよい）。リストがスクロールしてもボタンは動かない（器が基準）。
                 ⚠️ **アイコンだけなので、意味は aria-label / title が持つ。** -->
            <div class="study-moves-box side-part-moves">
              <div id="study-moves" class="study-moves side-part-moves"></div>
              <button id="study-comment-toggle" class="icon-btn study-comment-toggle" type="button"
                      hidden aria-pressed="false"
                      aria-label="コメント欄">${iconMarkup(FiMessageSquare)}</button>
            </div>
            <p id="study-move-status" class="note is-caution side-part-moves" hidden></p>
            <!-- コメント欄（2026-10-04）。出すのは**今見ている手の棋譜のコメント**
                 （開始局面なら開始局面のコメント）。⚠️ **無ければ欄は空のまま**（閉じない。
                 手を辿るたびに欄が出たり消えたりすると、手順のリストの高さが跳ねる）。
                 ⚠️ **入切は設定が持つ**（次の起動でも同じ形で始める）。 -->
            <!-- 手順とコメント欄の境目（2026-10-04）。**高さは人が決める。**
                 ⚠️ **他のバー（解析結果と手順の境目など）と操作の形を揃えること**
                 （掴む・上下キー）。書き換えるのは --move-comment-h ただ 1 つで、
                 余りは手順のリストがもらう。 -->
            <div id="comment-split" class="split-bar side-part-moves" role="separator" hidden
                 aria-orientation="horizontal" aria-label="コメント欄の高さ" tabindex="0"
                 title="ドラッグでコメント欄の高さを変えます（余りは手順に渡ります）。上下キーでも動きます"></div>
            <div id="study-comment" class="study-comment side-part-moves" hidden></div>
`;
}
