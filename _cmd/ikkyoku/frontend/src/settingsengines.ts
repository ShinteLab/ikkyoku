// 設定タブの「解析エンジン」の一覧（2026-12-06 に `settingstab.ts` から切り出した）。
//
// 行ごとの「解析に使う」「詰み」・名前・実行ファイル・並べ替え・接続を確認・削除と、
// 行の中の「エンジンの設定」（option）の折りたたみ。畳んだ「解析」の区切りの見出しの右の 1 行もここ。
// ⚠️ **受け渡しは `SettingsEnginesOptions` / `SettingsEnginesHandle` だけ**。
// ⚠️ **一覧の写しを持たない** —— 書き換えはどれも `AppSettings` を返すので、`showSettings`
// （`settingstab.ts`）へ渡して描き直してもらう。一覧はそこから `show` で戻ってくる（経路は 1 本）。
import { FiChevronDown, FiChevronUp } from "react-icons/fi";
import { AnalyzeService, SettingsService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { AppSettings, EngineSettings } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import { iconMarkup } from "./icon";

export interface SettingsEnginesOptions {
  // showSettings は返ってきた設定で設定タブ全体を描き直す（`settingstab.ts` の `showSettings`）。
  // ⚠️ **関数で渡す** —— あちらはこれより後で組む（呼ばれるのはいつも組み終わったあと）。
  showSettings(settings: AppSettings): void;
}

export interface SettingsEnginesHandle {
  // show はエンジンの一覧を描き直す（`showSettings` が呼ぶ）。
  show(engines: EngineSettings[]): void;
}

export function mountSettingsEngines(
  root: HTMLElement,
  opts: SettingsEnginesOptions,
): SettingsEnginesHandle {
  const { showSettings } = opts;

  // 解析エンジン。**パスが空なら同梱**（「外部を使う」のトグルは持たない）。
  // ⚠️ **一覧**（2026-08-11）。行ごとに「解析に使う」があり、付けたものが同時に走る。
  const engineList = root.querySelector<HTMLUListElement>("#engine-list")!;
  const engineAdd = root.querySelector<HTMLButtonElement>("#engine-add")!;
  const engineAddBuiltin = root.querySelector<HTMLButtonElement>("#engine-add-builtin")!;
  const engineStatus = root.querySelector<HTMLParagraphElement>("#engine-status")!;
  // 畳んでいるときの 1 行（見出しの右）。⚠️ **中身の代わりにはしない** ——
  // 開かなくても「今どうなっているか」が分かるだけの添え物。
  // ⚠️ **畳んでいるのは「解析」の区切りごと**（2026-09-12）。エンジンの一覧は
  // その中の 1 項目で、自分では畳まない（親が畳むので二重にしない）。
  const analyzeFold = root.querySelector<HTMLDetailsElement>("#fold-analyze")!;
  const analyzeFoldSum = root.querySelector<HTMLElement>("#fold-analyze-sum")!;

  // ---- 解析エンジンの一覧 --------------------------------------------------
  //
  // **保存と接続の確認は別の操作。** まだ置いていないパスを先に書いておく、という
  // 順序が普通にあるので、保存時に起動はしない（存在の確認だけ Go 側でする）。
  //
  // **変えたその場で保存する**（他の設定と同じ。適用ボタンは置かない）。
  const engineFailed = (err: unknown) => {
    engineStatus.textContent = String(err instanceof Error ? err.message : err);
    engineStatus.classList.add("is-error");
    // 畳んでいても開く（理由が閉じた中に隠れてはいけない）。
    analyzeFold.open = true;
  };

  // 設定の書き換えはどれも AppSettings を返すので、返ってきたものでそのまま描き直す。
  // ⚠️ **フロントに一覧の写しを持たないこと**（局面と同じ理由。ずれたときに
  // どちらが本当か分からなくなる）。
  const applyEngineChange = async (op: () => Promise<AppSettings>) => {
    engineStatus.classList.remove("is-error");
    try {
      showSettings(await op());
    } catch (err) {
      engineFailed(err);
      // 画面を設定ファイルの内容に戻す（食い違ったまま使わせない）。
      try {
        showSettings(await SettingsService.Settings());
      } catch {
        /* 読み直せないなら画面はそのまま。理由は上に出ている。 */
      }
    }
  };

  // 1 行ぶんの結果表示（「接続を確認」の答えと、保存できなかった理由）。
  const engineRowNote = (row: HTMLElement) =>
    row.querySelector<HTMLElement>(".engine-note")!;

  // 行を id で引き直す。⚠️ **要素を覚えておかないこと** ——「接続を確認」の途中で
  // 設定を読み直して**一覧ごと描き直す**ので、掴んでいた要素は捨てられている
  // （候補手の選択を「エンジン + 順位」で持っているのと同じ話）。
  const engineRow = (id: string) =>
    engineList.querySelector<HTMLElement>(`.engine-row[data-id="${id}"]`);

  // エンジン 1 つに実際に繋いでみる。**1 行ずつ**（まとめて起こすと、どれが遅くて
  // どれが落ちたのか分からない）。確かめたら閉じるので、プロセスは残らない。
  //
  // ⚠️ **繋がったら設定を読み直す。** Go 側がこのときに option の宣言を控えるので、
  // 読み直さないと**設定項目が画面に出てくるのが次に設定タブを開いたとき**になる
  // （押した結果が見えないと、効いたのかどうか分からない）。
  const checkEngine = async (id: string, btn: HTMLButtonElement) => {
    const note = engineRowNote(engineRow(id)!);
    btn.disabled = true;
    note.classList.remove("is-error");
    note.textContent = "起動して確かめています…";
    try {
      const r = await AnalyzeService.CheckEngine(id);
      if (!r.ok) {
        note.textContent = `繋がりません: ${r.error}`;
        note.classList.add("is-error");
        return;
      }
      // 宣言を控えたぶんを画面に出す（**この呼び出しで一覧が描き直される**）。
      try {
        openOptions.add(id); // 読めた設定項目をそのまま開いて見せる
        showSettings(await SettingsService.Settings());
      } catch {
        /* 読み直せないなら一覧はそのまま。結果は下に出る。 */
      }
      const after = engineRow(id);
      if (!after) return; // 行ごと消えた（削除された）。出す先が無い
      const note2 = engineRowNote(after);
      // **何を送ったかまで出す。** setoption には応答が返らないので、
      // 効いているかどうかを確かめる手掛かりがこれしかない。
      const applied =
        r.options > 0
          ? `option ${r.options} 件を宣言、${r.applied} 件を送信（既定値を含む）`
          : "option の宣言はありません";
      // ⚠️ **起動の時間は「解析タブで最初に解析するとき」に 1 回払う**
      // （そのあとは接続を使い回す）。繋ぎ先を選ぶ材料になるので出しておく。
      const startup = `起動 ${(r.startupMs / 1000).toFixed(1)} 秒（解析タブで最初に解析するときにかかります）`;
      note2.textContent = `繋がりました: ${r.name} / ${applied} / ${startup}`;
    } catch (err) {
      const now = engineRow(id);
      if (!now) return;
      const n = engineRowNote(now);
      n.textContent = `確認できませんでした: ${String(err instanceof Error ? err.message : err)}`;
      n.classList.add("is-error");
    } finally {
      // ⚠️ **押したボタンではなく、今そこにあるボタンを戻す**（描き直しで別物になっている）。
      const now = engineRow(id)?.querySelector<HTMLButtonElement>(".engine-check");
      if (now) now.disabled = false;
      btn.disabled = false;
    }
  };

  // フォーカスを戻す相手を引くクラス名を選ぶ。
  //
  // ⚠️ **`engine-` で始まるクラスを優先すること。** 素朴に「最初のクラス」で引くと、
  // `ghost-btn engine-check` のような**見た目のクラスが先に来ているボタン**で
  // **同じ行の別のボタン（参照…）に戻ってしまう**。役割を表しているのは後ろのほう。
  const keepId = (cls: string) => {
    const names = cls.split(" ").filter(Boolean);
    return names.find((n) => n.startsWith("engine-")) ?? names[0] ?? "";
  };

  // 開いているエンジンの設定（折りたたみ）。⚠️ **画面だけの状態なので Go に持たせない**
  // （手順の畳み方と同じ扱い）。一覧は保存のたびに描き直されるので、
  // **覚えておかないと値を 1 つ変えるたびに閉じる。**
  const openOptions = new Set<string>();

  // option 1 つぶんの入力欄を作る。**型ごとに形を変える**のがここの仕事:
  //
  //   check              → チェックボックス
  //   spin               → 数値（min/max つき）
  //   combo              → 選択（var の並び）
  //   string / filename  → テキスト
  //   button             → **押すだけ**。値を持たないので設定できない（下記）
  //
  // ⚠️ **既定値も範囲も選択肢も Go 側が渡したものをそのまま使う。** エンジンごとに
  // 違うので、フロントに表を書くと必ず食い違う。
  const engineOptionRow = (
    id: string,
    o: NonNullable<EngineSettings["options"]>[number],
  ): HTMLElement => {
    const box = document.createElement("div");
    box.className = "engine-option";
    box.dataset.name = o.name;
    box.classList.toggle("is-custom", o.custom);

    const label = document.createElement("label");
    label.className = "engine-option-name";
    label.textContent = o.name;
    // 何を送る項目なのかは名前だけでは分からないので、型と既定値を添える。
    label.title =
      `${o.name}（${o.known ? o.type : "宣言に無い項目"}）` +
      (o.known && o.default !== "" ? ` / 既定: ${o.default}` : "") +
      (o.hasMin || o.hasMax
        ? ` / 範囲: ${o.hasMin ? o.min : ""}〜${o.hasMax ? o.max : ""}`
        : "");
    box.appendChild(label);

    // 保存は**その場で**（設定タブの他の項目と同じ。適用ボタンを置かない）。
    const save = (value: string) => {
      void applyEngineChange(() => SettingsService.SetEngineOption(id, o.name, value));
    };

    if (o.type === "button") {
      // ⚠️ **button は値を持たない**（送ること自体が「押した」という動作）。
      // 押せる相手は**繋がっているエンジン**だけで、ここには居ない
      // （接続は解析タブに居るあいだしか生きていない）。**設定として保存しない。**
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "ghost-btn engine-option-input";
      btn.textContent = o.name;
      btn.disabled = true;
      btn.title = "押すだけの項目です（値を持たないので、ここでは設定できません）";
      box.appendChild(btn);
      return box;
    }

    let input: HTMLInputElement | HTMLSelectElement;
    if (o.type === "check") {
      const el = document.createElement("input");
      el.type = "checkbox";
      el.checked = o.value === "true";
      el.addEventListener("change", () => save(el.checked ? "true" : "false"));
      input = el;
    } else if (o.type === "combo" && (o.vars ?? []).length > 0) {
      const el = document.createElement("select");
      for (const v of o.vars ?? []) {
        const opt = document.createElement("option");
        opt.value = v;
        opt.textContent = v;
        el.appendChild(opt);
      }
      el.value = o.value;
      el.addEventListener("change", () => save(el.value));
      input = el;
    } else if (o.type === "spin") {
      const el = document.createElement("input");
      el.type = "number";
      if (o.hasMin) el.min = String(o.min);
      if (o.hasMax) el.max = String(o.max);
      el.value = o.value;
      // ⚠️ **change（確定時）で拾う**（設定タブのテキスト欄と同じ）。
      // input だと 1 文字ごとに保存して、打っている途中の値で弾かれる。
      el.addEventListener("change", () => save(el.value));
      input = el;
    } else {
      const el = document.createElement("input");
      el.type = "text";
      el.spellcheck = false;
      el.value = o.value;
      el.placeholder = o.default;
      el.addEventListener("change", () => save(el.value));
      input = el;
    }
    input.className = "engine-option-input";
    box.appendChild(input);

    // 既定に戻す口。⚠️ **人が変えた項目にだけ出す**（押せるものが常に並んでいると、
    // どれを変えたのかが分からない）。宣言に無い項目では「消す」ことになる。
    if (o.custom) {
      const reset = document.createElement("button");
      reset.type = "button";
      reset.className = "engine-option-reset";
      reset.textContent = o.known ? "既定" : "消す";
      reset.title = o.known
        ? `既定（${o.default === "" ? "空" : o.default}）に戻します`
        : "この項目を設定から消します";
      reset.addEventListener("click", () => save(""));
      box.appendChild(reset);
    }
    if (!o.known) {
      const note = document.createElement("span");
      note.className = "engine-option-note note";
      note.textContent = "宣言に無い項目";
      note.title =
        "エンジンが宣言していない option です（設定ファイルに書いたものか、" +
        "実行ファイルを差し替えて宣言だけ捨てたもの）。値はそのまま送ります。";
      box.appendChild(note);
    }
    return box;
  };

  // エンジン 1 つぶんの設定（行の中の折りたたみ）。
  //
  // ⚠️ **既定で閉じる。** 数十件あるエンジンが普通なので、開きっぱなしにすると
  // 一覧が読めない。⚠️ **見出しに「何件変えているか」を出すこと** ——
  // 畳んだままでも、既定のままなのかどうかが分かる必要がある。
  const engineOptionsBox = (e: EngineSettings): HTMLElement => {
    const box = document.createElement("details");
    box.className = "engine-options";
    box.open = openOptions.has(e.id);
    box.addEventListener("toggle", () => {
      if (box.open) openOptions.add(e.id);
      else openOptions.delete(e.id);
    });

    const head = document.createElement("summary");
    head.textContent = "エンジンの設定";
    const count = document.createElement("span");
    count.className = "note";
    const options = e.options ?? [];
    count.textContent = e.optionsKnown
      ? `（${options.length} 項目${e.optionCount > 0 ? ` / ${e.optionCount} 件を変更中` : ""}）`
      : options.length > 0
        ? `（${options.length} 件。宣言は未取得）`
        : "（未取得）";
    head.appendChild(count);
    box.appendChild(head);

    const body = document.createElement("div");
    body.className = "engine-options-body";
    if (!e.optionsKnown) {
      // ⚠️ **「宣言が無い」と言い切らないこと。** まだ繋いでいないだけかもしれない。
      const hint = document.createElement("p");
      hint.className = "note";
      hint.textContent =
        "「接続を確認」を押すと、このエンジンが受け付ける設定項目を読み込みます。";
      body.appendChild(hint);
    } else if (options.length === 0) {
      const hint = document.createElement("p");
      hint.className = "note";
      hint.textContent = "このエンジンは設定項目を宣言していません。";
      body.appendChild(hint);
    }
    for (const o of options) body.appendChild(engineOptionRow(e.id, o));

    if (e.optionCount > 0) {
      const reset = document.createElement("button");
      reset.type = "button";
      reset.className = "ghost-btn engine-options-reset";
      reset.textContent = "全部を既定に戻す";
      reset.title = "設定した値を全部捨てて、エンジンの既定値に戻します";
      reset.addEventListener("click", () => {
        void applyEngineChange(() => SettingsService.ResetEngineOptions(e.id));
      });
      body.appendChild(reset);
    }
    box.appendChild(body);
    return box;
  };

  // 一覧を描き直す。
  //
  // ⚠️ **入力中の欄は上書きしない。** 保存のたびに描き直すので、打っている途中の
  // 名前やパスが飛ぶ（フォーカスのある行だけ残す）。
  const showEngineList = (engines: EngineSettings[]) => {
    const active = document.activeElement as HTMLElement | null;
    const keep = active?.closest<HTMLElement>(".engine-row")?.dataset.id;
    const keepValue = active instanceof HTMLInputElement ? active.value : "";
    const keepClass = active?.className ?? "";
    // option の欄はクラス名が全部同じなので、**どの項目だったか**も覚えておく
    // （名前で引き直す。⚠️ 落とすと、1 つ変えるたびに一覧の先頭へフォーカスが飛ぶ）。
    const keepOption = active?.closest<HTMLElement>(".engine-option")?.dataset.name;

    // 畳んでいるときは「何個登録していて、何個が走るか」だけ出す。
    const useCount = engines.filter((e) => e.enabled && !e.disabled).length;
    analyzeFoldSum.textContent =
      engines.length === 0
        ? "エンジンの登録なし"
        : `エンジン ${engines.length} 個 / 解析に使う ${useCount} 個`;

    engineList.replaceChildren();
    for (const [index, e] of engines.entries()) {
      const row = document.createElement("li");
      row.className = "engine-row";
      row.dataset.id = e.id;
      row.innerHTML = `
        <!-- 並べ替え。**押した位置に答えが出る**ように行の先頭に置く。
             ⚠️ ドラッグにしていないのは、行の中に入力欄が 2 つあって掴む場所が
             残らないため（掴み手を別に作るくらいなら、押せば動くほうが速い）。 -->
        <div class="engine-order">
          <button class="engine-up engine-move" type="button"
                  aria-label="上へ" title="1 つ上へ">${iconMarkup(FiChevronUp)}</button>
          <button class="engine-down engine-move" type="button"
                  aria-label="下へ" title="1 つ下へ">${iconMarkup(FiChevronDown)}</button>
        </div>
        <label class="engine-use" title="解析のときにこのエンジンを使います（複数選べます）。外していても対局の相手には選べます">
          <input class="engine-enabled" type="checkbox" />
          <span>解析に使う</span>
        </label>
        <!-- 詰み探索に使うか（2026-09-12）。⚠️ **「解析に使う」とは独立した軸**で、
             両方入れれば両方に使う。**片方がもう片方を外さないこと** ——
             チェックを入れたのに使われないのは、画面から理由が読めない。
             （詰将棋エンジンは通常の go に答えないことがあるが、それを承知で
             使うかどうかを決めるのは人。こちらは title で説明するだけ。） -->
        <label class="engine-use" title="詰みを go mate で解かせる相手にします。「解析に使う」とは別なので、両方入れれば両方に使います（詰将棋エンジンは通常の解析に答えないことがあります）">
          <input class="engine-mate" type="checkbox" />
          <span>詰み</span>
        </label>
        <!-- 登録は残すが、どこでも使わない（2027-01-02）。⚠️ **「解析に使う」「詰み」のチェックは消さず、
             押せなくするだけ**（戻したときに元の使い方へ戻る・使われない理由が見える）。 -->
        <label class="engine-use" title="登録を残したまま、解析・詰み・対局のどれにも使わないようにします">
          <input class="engine-disabled" type="checkbox" />
          <span>無効</span>
        </label>
        <input class="engine-name" type="text" spellcheck="false" />
        <input class="engine-path" type="text" spellcheck="false"
               placeholder="空なら同梱のエンジン" />
        <button class="ghost-btn engine-browse" type="button"
                title="実行ファイルを選び直します">参照…</button>
        <button class="ghost-btn engine-check" type="button"
                title="実際に起動して、USI で応答するか確かめます">接続を確認</button>
        <button class="ghost-btn engine-remove" type="button"
                title="この登録を消します">削除</button>
        <span class="engine-note note"></span>
      `;
      const enabled = row.querySelector<HTMLInputElement>(".engine-enabled")!;
      const mate = row.querySelector<HTMLInputElement>(".engine-mate")!;
      const disabled = row.querySelector<HTMLInputElement>(".engine-disabled")!;
      const name = row.querySelector<HTMLInputElement>(".engine-name")!;
      const path = row.querySelector<HTMLInputElement>(".engine-path")!;
      enabled.checked = e.enabled;
      mate.checked = e.mate;
      disabled.checked = e.disabled;
      enabled.disabled = e.disabled;
      mate.disabled = e.disabled;
      // ⚠️ **既定の名前は placeholder に出し、value には入れない。**
      // 入れてしまうと、パスを変えても名前が追従しなくなる（Go 側が
      // 「人が付けた名前か」を custom で返しているのはこのため）。
      name.value = e.custom ? e.name : "";
      name.placeholder = e.name;
      path.value = e.path;
      // **同梱かどうかの判定は Go 側の値を使う**（フロントで path === "" を書かない）。
      const opts = e.optionCount > 0 ? ` / setoption ${e.optionCount} 件` : "";
      // ⚠️ **「詰み」は「解析に使う」を打ち消さない**ので、並べて出すだけ。
      const kind = [e.builtin ? "同梱のエンジン" : "", e.mate && !e.disabled ? "詰み探索に使う" : ""]
        .filter(Boolean)
        .join(" / ");
      engineRowNote(row).textContent = kind + opts;
      // ⚠️ **薄くするのは「無効」だけ**（「解析に使う」を外しただけの登録は、対局の相手に使える）。
      row.classList.toggle("is-off", e.disabled);

      // 並べ替え。⚠️ **端では押せなくする**（押しても何も起きないボタンは、
      // 壊れているのか端なのかが区別できない）。回り込ませもしない。
      const up = row.querySelector<HTMLButtonElement>(".engine-up")!;
      const down = row.querySelector<HTMLButtonElement>(".engine-down")!;
      up.disabled = index === 0;
      down.disabled = index === engines.length - 1;
      up.addEventListener("click", () => {
        void applyEngineChange(() => SettingsService.MoveEngine(e.id, -1));
      });
      down.addEventListener("click", () => {
        void applyEngineChange(() => SettingsService.MoveEngine(e.id, 1));
      });

      enabled.addEventListener("change", () => {
        void applyEngineChange(() => SettingsService.SetEngineEnabled(e.id, enabled.checked));
      });
      mate.addEventListener("change", () => {
        void applyEngineChange(() => SettingsService.SetEngineMate(e.id, mate.checked));
      });
      disabled.addEventListener("change", () => {
        void applyEngineChange(() => SettingsService.SetEngineDisabled(e.id, disabled.checked));
      });
      name.addEventListener("change", () => {
        void applyEngineChange(() => SettingsService.SetEngineName(e.id, name.value));
      });
      path.addEventListener("change", () => {
        void applyEngineChange(() => SettingsService.SetEnginePath(e.id, path.value));
      });
      row.querySelector<HTMLButtonElement>(".engine-browse")!.addEventListener("click", () => {
        // 参照は「追加」ではなく**この行の差し替え**（取り消したら何も変わらない）。
        void applyEngineChange(() => SettingsService.BrowseEngineFor(e.id));
      });
      const checkBtn = row.querySelector<HTMLButtonElement>(".engine-check")!;
      checkBtn.addEventListener("click", () => {
        void checkEngine(e.id, checkBtn);
      });
      row.querySelector<HTMLButtonElement>(".engine-remove")!.addEventListener("click", () => {
        void applyEngineChange(() => SettingsService.RemoveEngine(e.id));
      });

      // エンジンの設定（option）。⚠️ **行の中に置くこと** —— どのエンジンの設定かは
      // 位置で示す（設定タブに別の区画を作ると、行と結び付かない）。
      row.appendChild(engineOptionsBox(e));

      engineList.appendChild(row);
    }

    // 打っている最中だった欄にフォーカスと文字を戻す。
    //
    // ⚠️ **ボタンにも戻すこと**（並べ替えの ▲▼）。行ごと描き直すので、戻さないと
    // **1 つ動かすたびにフォーカスが飛んで、続けて押せない**（3 つ上げたいときに
    // 毎回カーソルで押しにいくことになる）。ボタンは**役割のクラス名で引く**ので
    // （`keepId`）、`.engine-up` / `.engine-down` の順で書いてある
    // （`.engine-move` を先頭にすると下ボタンを押したのに上ボタンへ戻る）。
    if (keep) {
      const row = engineList.querySelector<HTMLElement>(`.engine-row[data-id="${keep}"]`);
      // option の欄は**その項目の中から**引く（クラス名は全部同じなので、
      // 行から引くと必ず先頭の項目に戻ってしまう）。
      const scope = keepOption
        ? [...(row?.querySelectorAll<HTMLElement>(".engine-option") ?? [])].find(
            (b) => b.dataset.name === keepOption,
          )
        : row;
      const el = scope?.querySelector<HTMLElement>(`.${keepId(keepClass)}`);
      if (el instanceof HTMLInputElement && el.type === "text") {
        el.value = keepValue;
      }
      // 端まで動かしたら押せなくなっているので、そのときは行だけ見えていればよい。
      if (el && !(el instanceof HTMLButtonElement && el.disabled)) {
        el.focus();
      }
    }
  };

  // エンジンを足す。**足したものはそのまま使える状態**にする（Go 側で enabled）。
  engineAdd.addEventListener("click", () => {
    void (async () => {
      engineAdd.disabled = true;
      engineStatus.classList.remove("is-error");
      try {
        // 取り消したときは Go 側が何も変えずに今の設定を返す。
        showSettings(await SettingsService.BrowseEngine());
      } catch (err) {
        engineFailed(err);
      } finally {
        engineAdd.disabled = false;
      }
    })();
  });

  // 同梱エンジンを足す（パスが空の登録）。**外部エンジンと並べて比べるため。**
  engineAddBuiltin.addEventListener("click", () => {
    void applyEngineChange(() => SettingsService.AddEngine(""));
  });

  return { show: showEngineList };
}
