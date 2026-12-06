// 解析タブの中身の HTML（2026-12-06 に `studytab.ts` から切り出した）。
//
// **置くのは markup だけ。** 要素を引いて組むのは `studytab.ts` とそこから組む部品
// （`studyhands.ts` / `studytoprow.ts` / `studyplay.ts` / `sidepane.ts` / `evalgraphpane.ts` / `studylayout.ts`）。
// ⚠️ **id と class を変えるときは、それらの querySelector も直すこと**（ここからは見えない）。
// ⚠️ **呼ぶのは `mountStudyTab` の先頭の 1 回だけ**（ほかの部品は、ここで入れた要素を引いて組む）。
// ⚠️ **下のバッククォートの注記の「`check-css.mjs` が見ている」は、その対象一覧（`files`）にこのファイルが
// 入っていてのこと**（入っていなければ止めるのは tsc だけ）。

// writeStudyTabMarkup は解析タブの器（`#panel-study`）に中身の HTML を入れる。
export function writeStudyTabMarkup(root: HTMLElement): void {
  // ⚠️ **この中の HTML コメントにバッククォートを書かないこと**（`mainscreen.ts` の同じ注記。`check-css.mjs` が見ている）。
  root.innerHTML = `
    <div class="board-area">
      <!-- 盤と駒台の配置。**後手の駒台は盤の左上、先手の駒台は右下**
           (訂正タブと同じ並び＝実際の将棋盤と同じ)。
           ⚠️ **こちらは読み取り専用**（駒を掴めない）。訂正タブの
           「足りない駒」はここには無い —— 未決が残った局面はそもそも
           このタブに来ない（StudyService.Adopt が断る）。 -->
      <div id="study-board-with-hands" class="board-with-hands">
        <!-- 勝率バー（2026-08-12）。**盤の真上・盤と同じ幅。**
             評価値を読むより先に「どちらがどれくらい良いか」が目に入るほうが速い
             （数字は下の候補手の行にある）。**左が後手（青）・右が先手（赤）**で、
             盤の向き（後手が上）とは別に、横棒として一般的な並びに合わせてある。

             ⚠️ **盤と同じグリッドの列に入れてあるのが要点**（board-area の
             直下に置くと、右の手順リストのぶん盤が左に寄っているので**盤と
             左右がずれる**）。列の幅＝盤の幅なので、width: 100% で揃う。

             勝率 = 1 / (1 + exp(-評価値 / ポナンザ定数))。定数は設定タブ（既定 1500）。
             ⚠️ **計算はフロントでしない**（Go 側の analyze.WinRate。式を 2 か所に
             持つと、定数を変えたときに片方だけ古い値で描く）。

             ⚠️ **出すのは 1 つのエンジンだけ**（押すと切り替わる）。
             **合成ではない** —— 複数走っていても、今見ているのはどれか 1 つ。
             ⚠️ **数字とエンジン名は出さない**（盤の上に文字を積むと、そのぶん
             盤が小さくなる）。値はカーソルを当てたときに出す。 -->
        <!-- 対局者（2026-08-13）。**グリッドの左右の列**（駒台の上の空きセル）に
             出す。勝率バーは盤と同じ幅のまま **1 行目の真ん中の列**なので、
             その左右がちょうど空いている。

             ⚠️ **左が後手・右が先手**（バーの左右と同じ並び）。
             ⚠️ **視点を反転しても入れ替えないこと** —— 勝率バーそのものが
             反転しないので、名前だけ動くと帯との対応が壊れる。
             **入れ替わるのは帯の左右を反転したときだけ**（2026-10-02。黒地の
             右クリック。applyWinRateFlip が帯と名前を一緒に動かす）。

             ⚠️ **名前が無いときの「後手」「先手」は表示側の既定。**
             Go 側は空を返す（名前が分かっているのか、既定を出しているだけ
             なのかを区別できるようにするため）。 -->
        <span id="player-name-white" class="player-name is-white" hidden></span>
        <div id="winrate-row" class="winrate-row" hidden>
          <button id="winrate-bar" class="winrate-bar is-empty" type="button">
            <span class="winrate-track">
              <span id="winrate-white" class="winrate-white"></span>
              <!-- 真ん中（互角）の目印。**これが無いと、どちらへ傾いているのかが
                   バーの端との比較でしか読めない。** -->
              <span class="winrate-mid" aria-hidden="true"></span>
            </span>
          </button>
        </div>
        <span id="player-name-black" class="player-name is-black" hidden></span>
        <!-- 視点（2026-08-13 に右の列から移した）。**表示だけの反転で、
             局面には効かない。**

             ⚠️ **置き場所はグリッドの右の列の真ん中のセル**（先手の対局者名の下・
             先手の駒台の上）。ここは元から空いているので、**盤の上下にも
             右の列にも行が増えない**（＝盤が小さくならない）。

             ⚠️ **視点を反転しても列を移さないこと。** 駒台は左右が入れ替わるが、
             **押すたびにボタンが飛ぶと、もう一度押すのに探すことになる**。
             どちら側が手前かはボタンの文字が言っている。

             中継の札（2026-10-08）。**視点のボタンの上に積む**（同じ空きのセル）。
             画面を撮って追っているあいだは赤、URL の棋譜を自動更新しているあいだは緑
             （ユーザー指定）。**両方入っていれば 2 枚とも出す**（別物なので 1 枚にまとめない）。
             ⚠️ **押せない**（入り切りは「中継を追う」と自動更新のアイコンが持つ）。 -->
        <div class="view-side">
          <span id="study-live-follow" class="live-badge is-follow" hidden
                title="中継の画面を撮って、進んだ手を本譜に足しています">中継を追跡中</span>
          <span id="study-live-kifu" class="live-badge is-kifu" hidden
                title="棋譜の URL を取り直して、新しい手に付いていきます">棋譜を自動更新中</span>
          <!-- エンジンと対局する（2026-12-03）。札は中継の札と同じ形（⚠️ 押せない）。
               入口と中止は 1 つのボタン（対局中は「対局を中止」に替わる。セルに要素を増やさない）。
               2026-12-06: 文字は「対局開始」（「エンジンと対局」は駒台の幅で省略された）。
               表示の切り替え（手前）ではなく局面を動かし始める操作なので色付き（is-primary）で、
               手前のボタンとは間を空ける。 -->
          <span id="study-live-play" class="live-badge is-play" hidden>対局中</span>
          <button id="study-play" class="ghost-btn view-flip is-primary" type="button" hidden>対局開始</button>
          <button id="study-flip" class="ghost-btn view-flip" type="button" hidden></button>
        </div>
        <div id="study-hand-white-slot" class="hand-slot" hidden></div>
        <div id="study-stage" class="board-stage">
          <!-- ⚠️ fluid: 置き場所の幅いっぱいに広げる（core/web の属性。2026-08-12）。
               これが無いと**盤は固有サイズの 560px 止まり**で、盤を主役に
               大きく見せられない。訂正タブの盤には付けていない（あちらは
               撮った画像を並べる面なので、盤だけ大きくしても仕方がない）。 -->
          <shogi-board id="study-board" fluid hidden></shogi-board>
        </div>
        <div id="study-hand-black-slot" class="hand-slot" hidden></div>
        <!-- 今見ている局面の SFEN（2026-08-14 に手順の列から**盤の下**へ戻した）。
             ⚠️ **盤の下に行を積んでも盤は小さくしない** —— 評価値グラフの箱を
             38px 詰めたぶんの空きに収める（.board-area は align-items: center
             なので、そこは元から遊んでいる）。**そのため 1 行に収めること**
             （4 行目 + gap 6px で 23px ほど。⚠️ **折り返させると盤が押し出される**）。

             ⚠️ **盤と同じグリッドの列に入れる**（勝率バーと同じ理由）。
             .board-area の直下に置くと、**右の列のぶん盤が左に寄っている**ので
             盤と左右がずれる。

             溢れたぶんは省略して title に出す（**選んでコピーはできる**）。 -->
        <div id="study-sfen-row" class="study-sfen-row" hidden>
          <!-- 中継を追う（2026-09-15）。**押しているあいだ撮り続けて、繋がるなら
               人に聞かずに手を足す。**

               ⚠️ **訂正タブへは飛ばさない。** 「訂正を挟むかどうか」を
               こちらが決めることになる（それは人が決めること）。
               **おかしくてもとにかく進み、違うと思ったら人が戻る。**

               ⚠️ **置き場所が盤の下なのは、行を増やさないため**（SFEN の行に
               相乗り）。盤の大きさは式で決まるので、行を足すと盤が縮む。 -->
          <button id="study-follow" class="ghost-btn is-tiny" type="button" hidden
                  aria-pressed="false"
                  title="中継の画面を撮り続けて、進んだ手を本譜に足します（枠を出しておいてください）">中継を追う</button>
          <span class="field-label">SFEN</span>
          <code id="study-sfen" class="sfen" title="今見ている局面">-</code>
        </div>
      </div>
      <!-- 縦のスプリットバー（2026-08-13）。**盤と、右の解析の列の境目。**
           ドラッグで盤の大きさを変える。⚠️ **変えているのは
           --study-side-min ただ 1 つ**で、盤の大きさはその式から付いてくる。

           ⚠️ **掴んだ時点で列の幅が固定される**（2026-09-12。--study-side-max）。
           そこから先は右へ引けば列が下限（300px）まで狭まり、**盤が伸びない
           ぶんは余白になって盤が中央へ寄る**（列は右端のまま）。
           判定は**実際の盤の幅を測って**行う（式の定数を JS に写さない）。 -->
      <div id="study-split" class="split-bar is-vertical" role="separator"
           aria-orientation="vertical" aria-label="盤と解析の列の幅" tabindex="0"
           title="ドラッグで盤と解析の列の幅を変えます。左右キーでも動きます">
        <!-- 解析の列の折り畳み（2026-08-13）。⚠️ **バーの上に置くのが要点** ——
             畳むと列ごと消えるので、列の中に置いたら戻す手段が無くなる
             （評価値グラフで見出しの行を残しているのと同じ話）。
             ⚠️ **押してもドラッグが始まらないようにすること**
             （pointerdown を止める）。 -->
        <button id="study-split-toggle" class="split-toggle" type="button"
                aria-expanded="true"></button>
      </div>
      <!-- 盤の右の列（2026-08-12 に作り替えた）。**解析のものは全部ここに入る**
           —— 解析の行・エンジンごとの結果・手順。⚠️ **SFEN は盤の下**
           （2026-08-14 に戻した）、**評価値グラフは盤の下・横いっぱい**。

           ⚠️ **盤の下に行を積まないこと。** 盤の大きさは
           「ウィンドウの高さ − 上下に積んだ行」で決まるので、**下に積むほど
           盤が小さくなる**（実際、エンジンの結果と評価値グラフを下に置いていた
           ときは 560px の盤すら出せていなかった）。横に置けば、盤の高さを
           削るのはウィンドウの高さだけになる。

           手順は「駒をクリック → 動かせる位置が光る → そこをクリックで指す」の
           結果が縦に積まれる列（棋譜ソフトと同じ並び）。⚠️ **チップを押すと
           戻れるが、手順は消えない**（進め直せる）。消えるのは戻った先で別の手を
           指したとき。「1手戻す」は指し間違えの取り消しなので**手順からも消す**。 -->
      <!-- ⚠️ 中身は sidepane.ts が組む（2026-09-08）。別ウィンドウへ
           切り離せるようにするため、器だけをここに置いて中身は向こうが持つ
           （切り離した窓には同じ中身が入る。片方だけ直せないように）。
           ⚠️ この中はテンプレートリテラルなので、コメントにも
           バッククォートを書かないこと（文字列がそこで終わる）。 -->
      <div id="study-side" class="study-side" hidden></div>
      <!-- ⚠️ **局面が無いあいだは「局面がありません。入力へ」だけ**（2026-12-06。まっさら。.blank-note は
           パネルの末尾に重ねて置く）。以前はここに「訂正タブで「この局面を解析する」を押すと…」と案内を出していた。
           盤・駒台・SFEN・側の列・評価値グラフ・視点などは showStudy が局面の有無で出し入れする。 -->
    </div>
    <!-- 評価値グラフ（2026-08-12）。**手順の 1 手ごとの最善手の評価値**を
         折れ線にする。**「次善手を選んだらどう転ぶか」を辿った結果が
         どう転んだか**を見せる面で、この画面の目的そのもの。

         ⚠️ **エンジンごとに別の折れ線**（合成しない。平均も多数決も取らない）。
         ⚠️ **高さは CSS で固定すること**（--eval-graph-h）。連続モードでは
         1 手ごとに点が増えるので、中身で伸び縮みすると盤ごと画面が跳ねる。 -->
    <div id="eval-graph-row" class="eval-graph-row" hidden>
      <!-- スプリットバー（2026-08-13）。**盤とグラフの境目。**
           ドラッグでグラフの高さを変える。⚠️ **変えているのは
           --eval-graph-h ただ 1 つ**で、盤の大きさはその式から自動で
           付いてくる（--board-size がこれを引いている）。
           ⚠️ **一番下まで下げると畳む**（＝高さ 0）ので、
           「畳む」と「高さを変える」は**同じ 1 つの値**。 -->
      <div id="eval-graph-split" class="split-bar" role="separator"
           aria-orientation="horizontal" aria-label="評価値グラフの高さ" tabindex="0"
           title="ドラッグで高さを変えます（一番下まで下げると畳みます）。上下キーでも動きます">
        <!-- 折り畳み。**畳むと高さ 0** になり、そのぶん盤が大きくなる。
             ⚠️ **縦のバーと同じくバーの上に載せる**（2026-08-13 に見出しの行から
             移した）。畳んでも残るのはバーと見出しの行の両方だが、**戻す入口は
             バーの上に統一する** —— 2 本のバーで操作の形が違うと、どちらが
             どうだったかを覚えることになる。
             ⚠️ **押してもドラッグが始まらないようにすること**（pointerdown を止める）。 -->
        <button id="eval-graph-toggle" class="split-toggle" type="button"
                aria-expanded="true"></button>
      </div>
      <div class="eval-graph-head">
        <!-- 縦軸（2026-09-13）。**評価値と勝率は同じ点の別の読み方。**
             評価値は「どれくらい差が付いたか」、勝率は「その差がどれくらい
             勝ちに効くか」で、**同じ +500 でも序盤と終盤では意味が違う。**

             ⚠️ **見出しの札の代わりに置いてある** —— どれで見ているかが
             グラフの題そのもの。⚠️ **今どれかが読めること**（aria-pressed）:
             軸が変わると折れ線の形も変わるので、分からないと数字を読み違える。
             ⚠️ **記録は 1 つも変わらない**（点が評価値も勝率も持っている）。

             ⚠️ **「圧縮」は「評価値」の代わりではない。** 等間隔の目盛りには
             「傾きがそのまま点差の動き」という読み方があるので、**素の
             評価値グラフは残すこと。** ⚠️ **「勝率」もその代わりではない**
             （0 の近くを広げるために足したものではなく、勝率で見たい人の軸）。 -->
        <span id="eval-graph-mode" class="eval-graph-mode" role="group"
              aria-label="縦軸">
          <button type="button" data-mode="eval" class="is-on" aria-pressed="true"
                  title="評価値（センチポーン）そのまま。目盛りは等間隔で、±3000 で頭打ちです">評価値</button>
          <button type="button" data-mode="scaled" aria-pressed="false"
                  title="圧縮: ±500 までで上下半分、±3000（まぁ勝ち）までで 8 割、±30000（詰み・必至）までを端に畳みます。目盛りの数字は評価値のままです">圧縮</button>
          <button type="button" data-mode="winrate" aria-pressed="false"
                  title="先手の勝率（0〜100%）で見ます。評価値からの変換で、定数は設定タブ">勝率</button>
        </span>
        <!-- 横軸の範囲。**既定は「全て」＝ 指した手が全部見えている状態。**
             ⚠️ **1 から始まるとは限らない** —— 根は初期局面とは限らないので、
             撮った 40 手目の局面から始めたなら 40 手目から始まる。

             **絞るのはグラフの上をドラッグする**のが本筋で、選んだ範囲は
             そのまま下の欄に入る（＝見えている数字が今の範囲）。
             「1-150 の中のどこに居るか」で読みたいときは欄に直接書く。 -->
        <label class="eval-graph-all"
               title="全て: 指した手が全部見える範囲にします。外すと右の欄の手数がそのまま横軸になります">
          <input id="eval-graph-all" type="checkbox" checked />
          <span>全て</span>
        </label>
        <!-- 横軸の範囲の欄。⚠️ **「全て」のときも隠さないこと**（2026-09-10）——
             今どの範囲を見ているのかが画面から読めなくなる。「全て」のあいだは
             触れなくして、実際の範囲（根の手数〜最終手）を書き込む。
             ⚠️ **「自由入力」という札は要らない** —— チェックを外せば
             触れるようになる欄そのものが、そう言っている。 -->
        <span id="eval-graph-fields" class="eval-graph-fields">
          <input id="eval-graph-from" class="eval-graph-num" type="number"
                 min="0" max="999" step="1" value="1" title="左端の手数" />
          <span class="eval-graph-dash">-</span>
          <input id="eval-graph-to" class="eval-graph-num" type="number"
                 min="1" max="999" step="1" value="150" title="右端の手数" />
        </span>
        <!-- どの色がどのエンジンか。**グラフの中に重ねない**（目盛りと重なるうえ、
             折れ線の描ける範囲がそのぶん狭くなる）。 -->
        <span id="eval-graph-legend" class="eval-graph-legend"></span>
        <!-- 触った位置の中身。**ツールチップだけにしない**（点の上にぴったり
             乗せないと出ないので、線を目で追いながらは読めない）。 -->
        <span id="eval-graph-readout" class="note eval-graph-readout"></span>
        <!-- 切り離し（2026-09-09 にバーの上からここへ移した）。
             ⚠️ **切り離した窓の「ドックに戻す」と同じ場所**にすること ——
             出す/戻すが同じ位置にあると、どちらの状態でも探す場所が変わらない。
             ⚠️ 畳む（高さ 0）とは別物。畳むのは「今は見ない」で、
             こちらは別の窓で見る（盤の大きさに効かなくなる）。 -->
        <button id="eval-graph-detach" class="icon-btn" type="button"
                title="切り離す: 評価値グラフを別ウィンドウに出します（盤の大きさに効かなくなります）"
                aria-label="評価値グラフを切り離す"></button>
      </div>
      <div id="eval-graph" class="eval-graph"
           title="押すとその局面に戻ります（手順は消えません）。横にドラッグするとその範囲に絞ります。押したあとは ← / → で 1 手ずつ動かせます"></div>
    </div>
    <!-- 連続解析のあいだ被せる幕（2026-08-14）。**触れなくするのが目的。**
         連続解析は 1 手ずつ局面を動かしながら走るので、その最中に盤や
         手順を触ると**自分の操作と連続解析が同じ局面を取り合う**
         （押した手からまた解析が進んでいくように見える）。

         ⚠️ **止める口をこの中に置くこと。** 幕は下を全部塞ぐので、
         側の列の「停止」も押せなくなる。**出口が無い幕にしない。**
         ⚠️ **薄くすること** —— 下で盤と評価値グラフが 1 手ずつ進むのが
         見えていないと、待っているあいだ何が起きているのか分からない。 -->
    <div id="batch-veil" class="veil" hidden>
      <div class="veil-box" title="ドラッグで動かせます（盤や評価値グラフが隠れているとき）">
        <p id="batch-veil-note" class="veil-note">連続解析中…</p>
        <button id="batch-veil-cancel" class="veil-btn" type="button">解析をキャンセル</button>
      </div>
    </div>
    <!-- 何も載せていないときの 1 行（2026-12-06。ユーザーの指定の文言「局面がありません。入力へ」）。
         「入力へ」を押すと入力タブへ移る。⚠️ **ほかの説明を足さない**（まっさらの面に置くのはこれだけ）。 -->
    <div class="blank-note" hidden>
      <span>局面がありません。</span>
      <button class="ghost-btn is-primary blank-note-go" type="button">入力へ</button>
    </div>
  `;
}
