// 設定タブの中身の HTML（2026-12-06 に `settingstab.ts` から切り出した）。
//
// ⚠️ **並べ方の約束は `settingstab.ts` の冒頭**（関わりでまとめる・足した順に積まない・
// 畳むのは区切りの単位・よく触るものが上）。項目を足すときはそちらを先に読むこと。
// ここは HTML を書き込むだけで、要素を引くのも配線も `settingstab.ts`（駒の字は
// `settingsfont.ts`、解析エンジンの一覧は `settingsengines.ts`）。
// ⚠️ **id と class を変えないこと** —— 引く側はどれもそれで引いている。

// renderSettingsMarkup は設定タブの中身を root に書き込む（`mountSettingsTab` の最初に 1 回だけ）。
export function renderSettingsMarkup(root: HTMLElement): void {
  // ⚠️ **この中の HTML コメントにバッククォートを書かないこと**（`mainscreen.ts` の同じ注記。
  // `check-css.mjs` が見るのは一覧に載せたファイルだけなので、このファイルも一覧に載せること）。
  root.innerHTML = `
    <h3 class="setting-section">撮る</h3>
    <label class="setting">
      <input id="fit-on-startup" type="checkbox" />
      <span class="setting-body">
        <span class="setting-title" data-hint="hint-fit">起動時に盤面を探す</span>
        <span id="hint-fit" class="setting-note is-hint">
          起動のたびに一度だけ画面から盤を探して、ガイド枠を合わせます。
          見つからなければ枠はそのままです。
        </span>
      </span>
    </label>

    <!-- 枠の内側で後ろの画面を操作する（2026-08-19）。

         枠は中継の「上」に重ねる最前面のウィンドウなので、合わせたあとは
         **その下にある中継のシークバーや再生ボタンが押せない**（押すには
         枠をどかすしかなく、どかすと位置合わせがやり直しになる）。

         ⚠️ **素通しになるのは「撮る範囲の内側」だけ。** ツールバーと縁は
         押せるまま残す —— 枠ごと素通しにすると、この設定を切るまで
         枠を動かすことも撮ることもできなくなる。 -->
    <label class="setting">
      <input id="click-through" type="checkbox" />
      <span class="setting-body">
        <span class="setting-title" data-hint="hint-clickthrough">枠の内側で後ろの画面を操作する</span>
        <span id="hint-clickthrough" class="setting-note is-hint">
          ガイド枠の内側（撮る範囲）のクリックとホイールを、後ろにある中継の画面へ
          そのまま通します。枠をどかさずにシークや再生ができます。
          ツールバーと枠の縁は今までどおり押せます（移動・リサイズ・撮影）。
          Windows のみ。
        </span>
      </span>
    </label>
    <label class="setting">
      <input id="follow-first" type="checkbox" />
      <span class="setting-body">
        <span class="setting-title" data-hint="hint-followfirst">中継を追うあいだは盤の読みを優先する</span>
        <span id="hint-followfirst" class="setting-note is-hint">
          追っているあいだだけ、外部エンジンの優先度を下げて、盤の読み取りが先に CPU を使えるようにします。
          エンジンは空いた CPU では今までどおり回りますが、解析が遅くなることがあります。
          追うのを止めると元に戻ります。同梱エンジンには効きません。Windows のみ。
        </span>
      </span>
    </label>
    <label class="setting">
      <input id="follow-debug" type="checkbox" />
      <span class="setting-body">
        <span class="setting-title" data-hint="hint-followdebug">中継の録画とログを残す（デバッグ）</span>
        <span id="hint-followdebug" class="setting-note is-hint">
          中継を追うとき、手を決めた画像と追従の細かいログを一時フォルダの ikkyoku に残します。
          追従がおかしいときに調べるためのものです。1 週間より古いものは消えます。
        </span>
      </span>
    </label>
    <div class="setting is-block">
      <span class="setting-body">
        <span class="setting-title" data-hint="hint-loglevel">ログの細かさ</span>
        <span id="hint-loglevel" class="setting-note is-hint">
          一時フォルダの ikkyoku に残すログの細かさです。既定は、開発版が INFO、配布版が NOTICE です。
          何か起きたときに細かくして調べ、済んだら既定に戻してください。
        </span>
      </span>
      <div class="setting-fields">
        <label class="field">
          <span class="field-label">レベル</span>
          <select id="log-level"></select>
        </label>
      </div>
    </div>

    <details id="fold-analyze" class="setting-group setting-fold">
      <summary class="setting-fold-head">
        <span class="setting-title">解析</span>
        <span id="fold-analyze-sum" class="setting-fold-sum"></span>
      </summary>
      <!-- 起動したら前回の検討を開く（2026-12-06）。設定の値は裏返し（skipStudyResume）。
           ⚠️ 止めるのは起動時に開くことだけ。控えは書き続け、棋譜タブの「解析する」や
           同じ棋譜の読み込み直しでは続きが開く（控えごと止めると積み上げた評価値が消える）。 -->
      <div class="setting-group">
        <label class="setting">
          <input id="study-resume" type="checkbox" />
          <span class="setting-body">
            <span class="setting-title" data-hint="hint-studyresume">起動したら前回の検討を開く</span>
            <span id="hint-studyresume" class="setting-note is-hint">
              起動したときに、前回解析していた局面と評価値を解析タブに出します。
              外すと入力タブから始まります。同じ棋譜を開き直したときは、外していても続きから開きます。
              次の起動から効きます。
            </span>
          </span>
        </label>
      </div>
      <!-- 勝率バーの変換に使う定数（解析タブ。2026-08-12）。
           **評価値の尺度はエンジンによって違う**ので、ここで合わせられるように
           してある（⚠️ 自作エンジンの評価値の絶対値は当てにならない）。
           ⚠️ **既定値（1500）は Go 側が解決して返す。フロントに書かないこと。** -->
      <div class="setting-group">
        <span class="setting-title" data-hint="hint-winrate">勝率の表示</span>
        <span id="hint-winrate" class="setting-note is-hint">
          解析タブの盤の上に出る勝率バーの計算に使います。
          <code>勝率(先手) = 1 / (1 + exp(-評価値 / ポナンザ定数))</code>。
          <strong>小さくするほど、同じ評価値でも勝率が振り切れます。</strong>
          空欄にすると既定に戻ります。
        </span>
        <div class="setting-fields">
          <label class="field">
            <span class="field-label">ポナンザ定数</span>
            <input id="ponanza-constant" class="port" type="number" min="1" max="100000"
                   step="10" title="評価値を勝率に直すときの定数（既定 1500）" />
          </label>
        </div>
      </div>

      <!-- 解析エンジン。**繋ぎ先は「USI を話すプロセス」なら何でもよい**
           （やねうら王・水匠・prokishi.exe・同梱のエンジン）。検討ツールとして
           実用になるかは繋ぐエンジンの棋力で決まるので、ここで差し替えられる。

           ⚠️ **1 つに絞らない**（2026-08-11）。**複数登録でき、「解析に使う」を
           付けたものが同時に走る。** どのエンジンが正しいかは局面によって違うので、
           評価が食い違うところを並べて読めることに意味がある。

           ⚠️ **「外部を使う」のチェックボックスは置かない。** パスが空なら同梱、
           入っていれば外部。2 つ持つと「パスが入っているのに無効」という
           食い違いが起きる。 -->
      <div class="setting-group">
        <div class="setting is-block">
          <span class="setting-body">
            <span class="setting-title" data-hint="hint-engine">解析エンジン</span>
            <span id="hint-engine" class="setting-note is-hint">
              USI を話すエンジンの実行ファイルを登録します（やねうら王・水匠など）。
              <strong>「解析に使う」を付けたエンジンが同時に走り、解析タブに結果が並びます。</strong>
              実行ファイルを<strong>空にするとその登録は同梱のエンジン</strong>になります。
              同じエンジンを <code>setoption</code> 違いで 2 つ登録して比べることもできます。
              <strong>「接続を確認」を押すと、そのエンジンの設定項目（option）を読み込んで
              各行の「エンジンの設定」から変えられるようになります。</strong>
              変えた値は次の解析から送られます。
            </span>
          </span>
        </div>
        <ul id="engine-list" class="engine-list"></ul>
        <div class="setting-fields">
          <button id="engine-add" class="ghost-btn" type="button"
                  title="実行ファイルを選んで登録します">エンジンを追加…</button>
          <button id="engine-add-builtin" class="ghost-btn" type="button"
                  title="同梱のエンジンを登録します">同梱エンジンを追加</button>
        </div>
        <p id="engine-status" class="status" role="status" aria-live="polite"></p>
      </div>
    </details>

    <!-- 見た目（2026-10-02）。**画面の配色・盤と駒台の色・駒の字**をまとめた区切り。
         以前は「駒の字」と「配色」が別の区切りだったが、どれも**好みで選ぶ見え方**
         なので 1 つにした。

         ⚠️ **中でもう一度畳まないこと**（区切りの約束）。中の 3 つは素の項目で、
         短いものが上（配色 → 盤と駒台）、**伸びる一覧を持つ駒の字が下**。
         ⚠️ **盤と駒台の色はテーマで切り替えない**（駒の字の色と同じ扱い）。 -->
    <details id="fold-look" class="setting-group setting-fold">
      <summary class="setting-fold-head">
        <span class="setting-title">見た目</span>
        <span class="setting-fold-sum"><span id="fold-theme-sum"></span> / <span
              id="fold-piecefont-sum"></span></span>
      </summary>

      <!-- 配色（2026-10-02）。**盤の外の色だけ**を切り替える。
           ⚠️ **選択肢は Go 側が返す**（themes）。フロントに表を書かないこと。 -->
      <div class="setting-group">
        <span class="setting-title">配色</span>
        <div class="setting-fields">
          <label class="field">
            <span class="field-label">テーマ</span>
            <select id="theme-select"
                    title="画面の配色。盤・駒台・駒の色は変わりません"></select>
          </label>
        </div>
      </div>

      <!-- 盤と駒台の色（2026-10-02）。**駒の字の色と同じ扱い**（好みで選ぶ）。
           ⚠️ **既定は Go 側が解決して返す**（ColorOr）。「既定に戻す」は空を送る。
           線の色は盤の枠・罫線・星と、解析タブの駒台の縁に効く。 -->
      <div class="setting-group">
        <span class="setting-title" data-hint="hint-boardcolor">盤と駒台</span>
        <span id="hint-boardcolor" class="setting-note is-hint">
          盤面・線・駒台の色です。線は盤の枠と罫線・星、解析タブの駒台の縁に使います。
          画面の配色（テーマ）を変えてもこの色は変わりません。
        </span>
        <div class="setting-fields">
          <label class="field">
            <span class="field-label">盤</span>
            <input id="board-color" type="color" title="盤面の色" />
          </label>
          <label class="field">
            <span class="field-label">線</span>
            <input id="line-color" type="color" title="盤の枠・罫線・星と、駒台の縁の色" />
          </label>
          <label class="field">
            <span class="field-label">駒台</span>
            <input id="stand-color" type="color" title="解析タブの駒台の色" />
          </label>
          <button id="board-color-reset" class="ghost-btn" type="button"
                  title="盤・線・駒台の色を既定に戻します">既定に戻す</button>
        </div>
      </div>

        <!-- 駒の字（2026-08-16）。**端末に入っているフォントから駒の字を焼いて使う。**

             同梱できる駒フォントは「派生物の作成と再配布を認める」ライセンスの
             ものに限られる（core/web/README.md。游明朝・どへた・桜鯰は実際に外している）。
             一方**自分の端末に入っているフォントを、自分の端末で表示に使うのは
             再配布ではない**、というのがこの機能の拠り所。

             ⚠️ **焼いた字を書き出す口を作らないこと**（Go 側にも無い）。
             書き出せると「その端末で表示する」を越えてしまい、元フォントの
             条項が効く側の話になる。 -->
      <div class="setting-group">
        <span class="setting-title" data-hint="hint-piecefont">駒の字</span>
        <span id="hint-piecefont" class="setting-note is-hint">
          盤に並ぶ駒の書体です。端末に入っているフォントから、駒に要る
          <code id="font-required"></code> の字だけを抜き出して使います。
          <strong>抜き出した字はこのアプリの表示に使うだけで、ファイルとしては
          保存も配布もされません。</strong>
          <strong>元フォントの利用条件はそのまま効きます</strong>ので、
          作った盤面を配ったり素材として使ったりするときは、そちらを確認してください。
        </span>
        <ul id="font-list" class="engine-list"></ul>

        <!-- 王/玉と馬/左馬（2026-08-16）。**どのフォントでも効く**
             （駒フォントは同じ生成器で焼いているので ss01/ss02 が必ず入っている）。

             ⚠️ **先後を分けられるのは玉だけ。** 玉は王将/玉将という**駒そのものの
             呼び分け**（上位者が王）なので片側だけがありうるが、左馬は**盤の
             見た目の選択**なので、使うと決めたら盤全体がそうなる。
             **左馬に先後の欄を足さないこと**（core/web/README.md）。 -->
        <div class="setting-fields">
          <label class="field">
            <span class="field-label">王 / 玉</span>
            <select id="font-gyoku"
                    title="王を玉で書くか。先手だけ・後手だけも選べます"></select>
          </label>
          <label class="setting is-inline">
            <input id="font-hidari-uma" type="checkbox" />
            <span class="setting-body">
              <span class="setting-title">馬を左馬にする</span>
            </span>
          </label>
        </div>

        <!-- 駒の字の色と濃さ（2026-08-16）。**字の強いフォント（太い明朝・毛筆）は
             少し薄いほうが盤に映える。** 端末のフォントを選べるようにした以上、
             書体ごとに濃さを合わせたくなる。

             ⚠️ **画面では別々の欄だが、当てるのは 1 つの値**（Go 側が rgba に
             合成する）。濃さを別に当てると、HTML で描いている駒台のチップは
             element の opacity になり**木地ごと透ける**。 -->
        <div class="setting-fields">
          <label class="field">
            <span class="field-label">字の色</span>
            <input id="font-ink-color" type="color"
                   title="駒の字の色（盤・駒台・掴んだ駒に効きます）" />
          </label>
          <label class="field">
            <span class="field-label">濃さ</span>
            <input id="font-ink-opacity" class="ink-range" type="range"
                   min="20" max="100" step="5"
                   title="駒の字の濃さ。字の強いフォントは少し薄いほうが盤に映えます" />
            <output id="font-ink-opacity-value" class="ink-value"></output>
          </label>
          <button id="font-ink-reset" class="ghost-btn" type="button"
                  title="字の色と濃さを既定に戻します">既定に戻す</button>
        </div>

        <div class="setting-fields">
          <button id="font-scan" class="ghost-btn" type="button"
                  title="端末に入っているフォントを探します（数秒かかります）">フォントを追加…</button>
        </div>
        <p id="font-status" class="status" role="status" aria-live="polite"></p>

        <!-- 端末のフォントの一覧。**押したときだけ探す**（実測で 190 ファイル・
             577MB を読んで 1 秒弱）。起動のたびに走らせる類の処理ではない。 -->
        <div id="font-picker" class="font-picker" hidden>
          <div class="setting-fields">
            <label class="field">
              <span class="field-label">絞り込み</span>
              <input id="font-filter" type="search" placeholder="名前・ファイル名"
                     spellcheck="false" autocomplete="off" />
            </label>
            <!-- ⚠️ **既定は切**（＝全部出す）。駒の字が無いフォントを消してしまうと、
                 **探しているのか対象外なのかが画面から分からない。** -->
            <label class="setting is-inline">
              <input id="font-only-usable" type="checkbox" />
              <span class="setting-body">
                <span class="setting-title">駒の字が揃うものだけ</span>
              </span>
            </label>
          </div>
          <!-- 選んだ行の見本。**実際に焼いてから当てる**ので、盤に出る字そのもの。 -->
          <p id="font-sample" class="font-sample" hidden></p>
          <ul id="font-choices" class="font-choices"></ul>
          <!-- 探した場所。**目当てのフォントが出てこないときに、どこを見たのかが
               分からないと打つ手が無い。** -->
          <p id="font-dirs" class="setting-path"></p>
        </div>
      </div>
    </details>

    <!-- 棋譜データベース（棚）。**実装は kicho のままで、ikkyoku は利用する側。**

         ⚠️ **棚は解析の前提条件ではない**（設計原則3）。開けなくても
         撮った 1 局面と貼った棋譜の解析は今までどおり動き、棋譜タブだけが
         理由を出して機能しない。**ここでエラーを赤く出しても、他の機能は
         壊れていないことが分かるように書くこと。** -->
    <details id="fold-kifudb" class="setting-group setting-fold">
      <summary class="setting-fold-head">
        <span class="setting-title" data-hint="hint-kifudb">棋譜データベース</span>
        <span id="fold-kifudb-sum" class="setting-fold-sum"></span>
      </summary>
      <span id="hint-kifudb" class="setting-note is-hint">
        棋譜タブに溜める棋譜を置くファイルです。変えるとその場で開き直します。
        <strong>既定のままで動きます</strong>ので、置き場所を変えたいときだけ
        触ってください。<strong>開けなくても撮影・訂正・解析はそのまま使えます</strong>
        （棋譜タブだけが使えなくなります）。
      </span>
      <div class="setting-fields">
        <label class="field is-wide">
          <span class="field-label">場所</span>
          <input id="kifudb-path" type="text" spellcheck="false"
                 placeholder="(空なら既定の場所)" />
        </label>
        <button id="kifudb-browse" type="button">参照…</button>
      </div>
      <p id="kifudb-note" class="setting-note"></p>
    </details>

    <details id="fold-recognize" class="setting-group setting-fold">
      <summary class="setting-fold-head">
        <span class="setting-title" data-hint="hint-recognize">盤面認識（suteme）</span>
        <span class="setting-fold-sum">認識の精度を自分で育てるとき</span>
      </summary>
      <p id="hint-recognize" class="setting-section-note is-hint">
        認識に使う学習データと、訂正した局面の戻し先。<strong>どちらも既定のままで
        動きます</strong>ので、普通に使うぶんには触らなくてかまいません。
        相手はどちらも suteme なので、片方だけ設定しても噛み合いません。
      </p>
      <!-- 認識器の読み込み元（2026-08-27。2026-10-04 に 3 段にした）。

           **認識器は 3 段**: 学習データ（自分で育てたもの）→ 配布モデル（ダウンロードして
           置いたもの）→ 焼き込み（exe に最初から入っているもの）。**基本は焼き込みで動き、
           置いたもの・育てたものがあればそちらを使う。** 選ぶのは「どの段から見始めるか」で、
           読めない段は飛ばして下の段で動く（そのときはツールバーの ⚠ に出る）。

           ⚠️ **「自動」は学習データから。** 焼き込みは固定したデータなので、
           ここが焼き込みへ倒れると**学習データを更新しても反映されない**という
           最も気づきにくい事故になる（Go 側 recognizerOrder）。
           ⚠️ **今どこから読んでいるかは Go が返す**（RecognizerStatus）。設定の値から
           ここで推し量らないこと（読めない段は飛ばされるので食い違う）。 -->
      <div class="setting-group">
        <div class="setting is-block">
          <span class="setting-body">
            <span class="setting-title" data-hint="hint-sutemesource">認識器の読み込み元</span>
            <span id="hint-sutemesource" class="setting-note is-hint">
              盤面認識に使うデータを、学習データ・配布モデル・焼き込みのどこから読むかです。
              読めないものは飛ばして次を使います。切り替えるとその場で読み直します。
            </span>
          </span>
        </div>
        <div class="setting-fields">
          <label class="field">
            <span class="field-label">読み込み元</span>
            <select id="suteme-source">
              <option value="auto">自動（学習データ → 配布モデル → 焼き込み）</option>
              <option value="dir">学習データから</option>
              <option value="model">配布モデルから</option>
              <option value="embed">焼き込みから</option>
            </select>
          </label>
          <label class="field is-wide">
            <span class="field-label">学習データ</span>
            <input id="suteme-data-dir" type="text" spellcheck="false"
                   placeholder="(空なら使わない)" />
          </label>
          <label class="field is-wide">
            <span class="field-label">配布モデル</span>
            <input id="suteme-model-dir" type="text" spellcheck="false"
                   placeholder="(空なら既定の場所)" />
          </label>
        </div>
        <p id="suteme-source-note" class="setting-note"></p>
      </div>

      <!-- 訂正結果を suteme の学習データに戻す設定。**自動送信のスイッチではない**
           (2026-08-07 の決定: 自動で送ると、人が直した 1 マス以外は推論結果のまま
           なので自分の出力を正解として食う)。ここで有効にすると、確定した局面ごとに
           「訂正データを送信」が出るだけ。 -->
      <div class="setting-group">
        <label class="setting">
          <input id="train-enabled" type="checkbox" />
          <span class="setting-body">
            <span class="setting-title" data-hint="hint-training">訂正盤面を suteme に登録する</span>
            <span id="hint-training" class="setting-note is-hint">
              確定した盤面を suteme の学習データとして送れるようにします。
              <strong>送るのはボタンを押したときだけ</strong>で、自動では送りません。
              向こうには「未確認」として入り、suteme の解析タブで人が確認するまで
              学習には使われません。
              <strong>画面に見えていない駒を知識で補った局面は送らないでください</strong>
              （テロップで盤が隠れているときなど。ラベルが画素と一致しなくなります）。
            </span>
          </span>
        </label>
        <div class="setting-fields">
          <!-- 接続先は URL 1 つ(2026-11-08)。suteme を -base で載せたならパスまで書く。
               suteme の APIタブの「登録先」(…/api/register)をそのまま貼ってもよい
               (読み方は Go の training.ParseURL)。 -->
          <label class="field is-wide">
            <span class="field-label">URL</span>
            <input id="train-url" type="text" spellcheck="false" autocomplete="off" />
          </label>
          <!-- トークンは**同じマシンなら要らない**(suteme はループバックを
               認証免除にしている)。別のマシンへ送るときだけ入れる。 -->
          <label class="field">
            <span class="field-label">トークン</span>
            <input id="train-token" type="password" placeholder="同じマシンなら不要"
                   spellcheck="false" autocomplete="off" />
          </label>
          <button id="train-check" class="ghost-btn" type="button"
                  title="suteme が登録を受け付けられる状態か確かめます">接続を確認</button>
        </div>
        <p id="train-check-status" class="status" role="status" aria-live="polite"></p>
      </div>
    </details>

    <p id="settings-status" class="status" role="status" aria-live="polite"></p>
    <!-- 設定ファイルの場所。⚠️ **設定の項目ではない**（触るものが何も無い）ので、
         区切りの外・一番下の右端に小さく置く。以前は他の項目と同じ左端に
         並んでいたため、**何かの設定に見えていた。**
         押すとフルパスがクリップボードに入る（撮った PNG のパスと同じ作法）。 -->
    <p class="setting-footer">
      <span id="app-version" class="app-version" hidden></span>
      <button id="settings-path" class="path-btn" type="button"
              title="押すとフルパスをクリップボードにコピーします">-</button>
    </p>
  `;
}
