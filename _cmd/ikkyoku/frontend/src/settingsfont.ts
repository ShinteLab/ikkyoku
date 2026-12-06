// 設定タブの「駒の字」と「盤と駒台」の色（2026-12-06 に `settingstab.ts` から切り出した）。
//
// 見た目の区切りのうち **`FontService` が持つもの**（登録した駒の字の一覧・端末のフォントの
// 一覧と見本・王/玉・左馬・字の色と濃さ・盤と駒台の色）。駒の字を画面に当てる
// `applyPieceFont` / `applyPieceStyle` もここ。
// ⚠️ **受け渡しは `SettingsFontOptions` / `SettingsFontHandle` だけ**。
// ⚠️ **設定（`AppSettings`）とは別の経路** —— 書き換えはどれも `FontState` を返し、
// 返ってきたもので描き直す（`showSettings` は通らない）。配色（テーマ）は `settingstab.ts`。
import { FontService } from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { FontChoice, FontState } from "../bindings/github.com/ShinteLab/ikkyoku/app/models";

export interface SettingsFontOptions {
  // pieceBoards は王/玉・左馬を当てる盤。**2 つの盤の両方**（訂正タブと解析タブ）。
  // ⚠️ **片方だけだと、採った瞬間に字が変わって見える。**
  pieceBoards: Element[];
}

export interface SettingsFontHandle {
  // load は今の駒の字を Go から読んで画面に当てる（起動時に 1 回。`mountSettingsTab` が
  // 設定の読み込みを始めたあとに呼ぶ —— 切り出す前と同じ順番）。
  load(): void;
}

// registerFontFace は data URL のフォントをドキュメントに登録する（`<style>` 1 枚）。
//
// **同じ id を渡せば中身ごと差し替わる**（前の `@font-face` は消える）ので、
// 家族名を使い回さない限り取り違えは起きない。
function registerFontFace(id: string, family: string, dataUrl: string): void {
  let style = document.getElementById(id) as HTMLStyleElement | null;
  if (!style) {
    style = document.createElement("style");
    style.id = id;
    document.head.appendChild(style);
  }
  style.textContent =
    `@font-face { font-family: "${family}"; src: url("${dataUrl}") format("truetype"); }`;
}

// applyPieceFont は設定の「駒の字」で選んだフォントを画面に当てる
// （**端末に入っているフォントから焼いた駒の字**。Go 側の `FontService`）。
//
// ⚠️ **当て方は `--shogi-font` ただ 1 つ。** `<shogi-board>`（core/web）も、
// 駒台の駒も、掴んだ駒の絵も、候補手の重ね表示も、この変数を見ている
// （css/*.css）。**要素ごとに font-family を書かないこと** —— 1 か所でも
// 直し忘れると、そこだけ書体が食い違う。
//
// ⚠️ **同梱の ShogiSFEN は上書きしない**（`registerBoardFont` が登録したまま）。
// 同名の family を二重に登録すると**どちらが当たるかがブラウザ任せ**になり、
// 同梱に戻せなくなる。だから family は登録ごとに違う名前になっている
// （Go 側の `ikkyoku.PieceFontFamily`）。
function applyPieceFont(face: { family: string; dataUrl: string } | null): void {
  const id = "shinte-piece-font";
  if (!face) {
    // 同梱に戻す。**変数を消すだけ**で、CSS の既定値（"ShogiSFEN"）に落ちる。
    document.getElementById(id)?.remove();
    document.documentElement.style.removeProperty("--shogi-font");
    return;
  }
  registerFontFace(id, face.family, face.dataUrl);
  // ⚠️ **引用符ごと入れること**（値は CSS の font-family。core/web の README）。
  document.documentElement.style.setProperty("--shogi-font", `"${face.family}"`);
}

// applyPieceStyle は「王/玉」「馬/左馬」を画面に当てる。
//
// 中身は**駒フォントの stylistic set**（`ss01` = 王→玉 / `ss02` = 馬→左馬）。
// ⚠️ **`K` と `k` はフォント上で同じグリフ**なので、盤全体にまとめて当てると
// **先後を分けられない。** そのため当て方が 2 通りある:
//
//   盤（`<shogi-board>`）    … `gyoku` / `hidari-uma` 属性。core/web が駒 1 つずつに当てる
//   ikkyoku が自分で描く駒  … 先手用・後手用の 2 つを CSS 変数で配る（css/*.css）
//
// 後者に当たるのは**「足りない駒」の王**と**掴んだ駒の絵**（駒台に王も馬も
// 出てこないので、そこは実質効かない）。⚠️ **どちらか片方だけ直すと、
// 「盤は玉なのに掴むと王」という見ないと分からない食い違いが出る。**
//
// ⚠️ **組み立ては Go 側**（`pieceStyle`）。`font-feature-settings` は
// **個別の値が積み上がらない**（後から当てた宣言が丸ごと勝つ）ので玉と左馬を
// 1 つの値にまとめる必要があり、**その判断を 2 か所に持たない。**
function applyPieceStyle(
  style: {
    boardGyoku: string;
    boardGyokuOn: boolean;
    boardHidariUma: boolean;
    black: string;
    white: string;
    ink: string;
    board: string;
    line: string;
    stand: string;
  },
  boards: Element[],
): void {
  const root = document.documentElement.style;
  root.setProperty("--piece-features-black", style.black);
  root.setProperty("--piece-features-white", style.white);
  // 駒の字の色。⚠️ **濃さ込みの 1 つの値**（Go 側の `PieceInk` が合成する）。
  // 盤（core/web の `--shogi-piece-color`）と、ikkyoku が HTML で描く駒
  // （駒台のチップ・掴んだ駒の絵）の**両方が同じ値を見る** ——
  // 濃さを別に当てると、HTML 側は element の `opacity` になり
  // **駒の背景（木地）ごと透ける。**
  root.setProperty("--shogi-piece-color", style.ink);
  // 盤面・線・駒台の色（2026-10-02）。盤は core/web の差し替え口、駒台は css/editor.css。
  // ⚠️ **既定の解決は Go 側**（`ikkyoku.ColorOr`）。いつも解決済みの値が来る。
  root.setProperty("--shogi-board-color", style.board);
  root.setProperty("--shogi-line-color", style.line);
  root.setProperty("--stand-color", style.stand);
  for (const b of boards) {
    // ⚠️ **属性そのものを外すこと。** 値を空にして残すと「値なし」＝
    // **先後とも玉**になる（`core/web/README.md` の表）。
    if (style.boardGyokuOn) {
      b.setAttribute("gyoku", style.boardGyoku);
    } else {
      b.removeAttribute("gyoku");
    }
    // ⚠️ **左馬は有無だけ**（値を書いても見られない。盤全体に効く）。
    if (style.boardHidariUma) {
      b.setAttribute("hidari-uma", "");
    } else {
      b.removeAttribute("hidari-uma");
    }
  }
}

export function mountSettingsFont(root: HTMLElement, opts: SettingsFontOptions): SettingsFontHandle {
  // ---- 駒の字（2026-08-16）----
  //
  // **端末に入っているフォントから駒の 19 グリフだけを焼いて使う**（Go 側の
  // `FontService`）。同梱できるフォントがライセンスの都合で限られる一方、
  // 自分の端末のフォントを自分の端末で表示に使うのは再配布ではない、というのが
  // この機能の拠り所。⚠️ **書き出す口は作らないこと。**
  const fontRequired = root.querySelector<HTMLElement>("#font-required")!;
  const fontList = root.querySelector<HTMLUListElement>("#font-list")!;
  const fontScanBtn = root.querySelector<HTMLButtonElement>("#font-scan")!;
  const fontStatus = root.querySelector<HTMLParagraphElement>("#font-status")!;
  const fontPicker = root.querySelector<HTMLDivElement>("#font-picker")!;
  const fontFilter = root.querySelector<HTMLInputElement>("#font-filter")!;
  const fontOnlyUsable = root.querySelector<HTMLInputElement>("#font-only-usable")!;
  const fontSample = root.querySelector<HTMLParagraphElement>("#font-sample")!;
  const fontChoices = root.querySelector<HTMLUListElement>("#font-choices")!;
  const fontDirs = root.querySelector<HTMLParagraphElement>("#font-dirs")!;
  const fontGyoku = root.querySelector<HTMLSelectElement>("#font-gyoku")!;
  const fontHidariUma = root.querySelector<HTMLInputElement>("#font-hidari-uma")!;
  const fontInkColor = root.querySelector<HTMLInputElement>("#font-ink-color")!;
  const fontInkOpacity = root.querySelector<HTMLInputElement>("#font-ink-opacity")!;
  const fontInkOpacityValue = root.querySelector<HTMLOutputElement>("#font-ink-opacity-value")!;
  const fontInkReset = root.querySelector<HTMLButtonElement>("#font-ink-reset")!;
  const boardColor = root.querySelector<HTMLInputElement>("#board-color")!;
  const lineColor = root.querySelector<HTMLInputElement>("#line-color")!;
  const standColor = root.querySelector<HTMLInputElement>("#stand-color")!;
  const boardColorReset = root.querySelector<HTMLButtonElement>("#board-color-reset")!;
  const fontFold = root.querySelector<HTMLDetailsElement>("#fold-look")!;
  const fontFoldSum = root.querySelector<HTMLElement>("#fold-piecefont-sum")!;

  // 王/玉・左馬を当てる相手。**2 つの盤の両方**（訂正タブと解析タブ）。
  // ⚠️ **片方だけだと、採った瞬間に字が変わって見える。**
  const pieceBoards = opts.pieceBoards;

  // 探した結果。**探したときだけ埋まる**（1 秒近くかかるので、絞り込みのたびに
  // 探し直さない —— 手元に持っておいて絞るのはこちらの仕事）。
  let fontChoiceRows: FontChoice[] = [];
  // 見本に出す字（＝駒に要る字）。**Go 側が返したものをそのまま使う**
  // （`core/shogifont.Required`。フロントで並べ直さないこと）。
  let fontSampleText = "";

  const setFontStatus = (msg: string, kind: "" | "error" | "warn" = "") => {
    fontStatus.textContent = msg;
    fontStatus.classList.toggle("is-error", kind === "error");
    fontStatus.classList.toggle("is-warn", kind === "warn");
    // ⚠️ **知らせるときは畳んでいても開く。** 畳めるようにした以上、
    // 起動時に焼けなかった等の理由が**閉じた中に隠れてはいけない**。
    if (msg && kind) {
      fontFold.open = true;
    }
  };

  // 一覧の 1 行。**先頭は必ず同梱**（id は空文字）で、ラジオで 1 つだけ選ぶ。
  //
  // ⚠️ **「使う」を行の中のチェックにしないこと。** 盤は 1 つしかなく駒の字も
  // 同時に 1 つしか使えないので、**2 つに印が付いている状態を作れてはいけない**
  // （エンジンの `Enabled` とは性格が違う）。
  const fontRow = (
    opts: {
      id: string;
      name: string;
      custom?: boolean;
      file?: string;
      note?: string;
      ok: boolean;
      copyright?: string;
      license?: string;
      licenseUrl?: string;
    },
    selected: boolean,
  ): HTMLLIElement => {
    const li = document.createElement("li");
    li.className = "engine-row font-row";
    li.classList.toggle("is-selected", selected);

    const head = document.createElement("label");
    head.className = "font-row-head";
    const radio = document.createElement("input");
    radio.type = "radio";
    radio.name = "piece-font";
    radio.checked = selected;
    // ⚠️ **使えない登録でも選べること。** フォントを入れ直せばそのまま戻るので、
    // 選択ごと奪うと「入れ直したのに戻らない」に見える（理由は下の行に出る）。
    radio.addEventListener("change", () => {
      void useFont(opts.id);
    });
    head.appendChild(radio);

    if (opts.id === "") {
      const span = document.createElement("span");
      span.className = "font-row-name";
      span.textContent = opts.name;
      head.appendChild(span);
    } else {
      // ⚠️ **既定の名前を value に入れないこと**（エンジンの行と同じ）。
      // 入れると、元フォントの名前が変わっても追従しなくなる。
      const input = document.createElement("input");
      input.type = "text";
      input.className = "font-row-name-input";
      input.placeholder = opts.name;
      input.value = opts.custom ? opts.name : "";
      input.title = "この登録に付ける名前（空にすると元フォントの名前に戻ります）";
      input.addEventListener("change", () => {
        void renameFont(opts.id, input.value);
      });
      head.appendChild(input);
    }
    li.appendChild(head);

    const meta = document.createElement("div");
    meta.className = "font-row-meta";
    if (opts.file) {
      const file = document.createElement("span");
      file.className = "font-row-file";
      file.textContent = opts.file;
      meta.appendChild(file);
    }
    // 権利表記。**何に由来する字かを利用者が判断できるように出す。**
    // ⚠️ **空でも「制約が無い」ではない**ので、無いときに「自由に使えます」とは書かない。
    const rights = [opts.copyright, opts.license].filter(Boolean).join(" / ");
    if (rights) {
      const span = document.createElement("span");
      span.className = "font-row-rights";
      span.textContent = rights;
      span.title = rights + (opts.licenseUrl ? `\n${opts.licenseUrl}` : "");
      meta.appendChild(span);
    }
    if (meta.childElementCount > 0) {
      li.appendChild(meta);
    }

    if (opts.note) {
      const note = document.createElement("p");
      note.className = "status is-warn";
      note.textContent = opts.note;
      li.appendChild(note);
    }

    if (opts.id !== "") {
      const actions = document.createElement("div");
      actions.className = "font-row-actions";
      const del = document.createElement("button");
      del.type = "button";
      del.className = "ghost-btn";
      del.textContent = "削除";
      del.title = "この登録を消します（フォントそのものは消えません）";
      del.addEventListener("click", () => {
        void removeFont(opts.id);
      });
      actions.appendChild(del);
      li.appendChild(actions);
    }
    return li;
  };

  const showFontState = (st: FontState) => {
    fontRequired.textContent = st.required;
    fontSampleText = st.required;
    // ⚠️ **当てるのはここ 1 か所。** 盤も駒台も候補手の重ね表示も
    // `--shogi-font` を見ているので、要素ごとに書かない。
    applyPieceFont(st.face);
    // 王/玉と馬/左馬。**盤（属性）と自前の駒（CSS 変数）を一緒に当てる**
    // ——別々に当てると「盤は玉なのに掴むと王」になる。
    applyPieceStyle(st.style, pieceBoards);

    // 選択肢は Go 側が返したものをそのまま並べる（**フロントに表を書かない**）。
    if (fontGyoku.options.length !== (st.gyokuOptions ?? []).length) {
      fontGyoku.replaceChildren();
      for (const o of st.gyokuOptions ?? []) {
        const opt = document.createElement("option");
        opt.value = o.value;
        opt.textContent = o.label;
        fontGyoku.appendChild(opt);
      }
    }
    // ⚠️ **Go 側が倒した結果をそのまま入れること**（知らない値は「王のまま」に
    // 倒して返ってくるので、選び直されたことが画面に出る）。
    fontGyoku.value = st.gyoku;
    fontHidariUma.checked = st.hidariUma;
    // 字の色と濃さ。⚠️ **既定も下限も Go 側が解決して返す**ので、
    // フロントに数値を書かない（丸めた結果もそのまま返るので、画面に出る）。
    fontInkColor.value = st.pieceColor;
    fontInkOpacity.min = String(Math.round(st.minPieceOpacity * 100));
    fontInkOpacity.value = String(Math.round(st.pieceOpacity * 100));
    fontInkOpacityValue.textContent = `${Math.round(st.pieceOpacity * 100)}%`;
    // 盤・線・駒台の色。⚠️ **既定は Go 側が解決して返す**（フロントに書かない）。
    boardColor.value = st.boardColor;
    lineColor.value = st.lineColor;
    standColor.value = st.standColor;
    // ⚠️ **見本の色をここで当てないこと。** `.font-sample` も CSS で
    // `--shogi-piece-color` を見ているので、当てると同じ値を 2 経路で書くことになる
    // （実際に盤へ出る濃さのまま見える、という狙いは CSS 側で満たされている）。

    // 畳んでいるときは「今どの書体か」だけ見出しの右に出す。
    fontFoldSum.textContent =
      st.current === ""
        ? st.builtinName
        : (st.fonts ?? []).find((f) => f.id === st.current)?.name ?? st.builtinName;

    fontList.replaceChildren();
    fontList.appendChild(
      fontRow({ id: "", name: st.builtinName, ok: true }, st.current === ""),
    );
    for (const f of st.fonts ?? []) {
      fontList.appendChild(
        fontRow(
          {
            id: f.id, name: f.name, custom: f.custom, file: f.file,
            note: f.note, ok: f.ok,
            copyright: f.copyright, license: f.license, licenseUrl: f.licenseUrl,
          },
          st.current === f.id,
        ),
      );
    }
    // ⚠️ **焼けなくてもエラーにしない**（同梱の字で描けている。設計原則3）。
    if (st.note) {
      setFontStatus(st.note, "warn");
    } else {
      setFontStatus("");
    }
    // 一覧が開きっぱなしなら、登録済みの印を取り直す。
    if (!fontPicker.hidden) {
      const registered = new Set((st.fonts ?? []).map((f) => `${f.path.toLowerCase()}|${f.index}`));
      for (const c of fontChoiceRows) {
        c.registered = registered.has(`${c.path.toLowerCase()}|${c.index}`);
      }
      renderFontChoices();
    }
  };

  // 端末のフォントの一覧を描く。**足りないものも出して、選べない見た目にするだけ**
  // （消すと、探しているのか対象外なのかが画面から分からない）。
  const renderFontChoices = () => {
    const q = fontFilter.value.trim().toLowerCase();
    const onlyUsable = fontOnlyUsable.checked;
    const rows = fontChoiceRows.filter((c) => {
      if (onlyUsable && c.missing) {
        return false;
      }
      if (!q) {
        return true;
      }
      return (
        c.name.toLowerCase().includes(q) ||
        c.file.toLowerCase().includes(q) ||
        (c.family ?? "").toLowerCase().includes(q)
      );
    });

    fontChoices.replaceChildren();
    if (rows.length === 0) {
      const li = document.createElement("li");
      li.className = "font-choice is-empty";
      li.textContent = fontChoiceRows.length === 0
        ? "フォントが見つかりませんでした。"
        : "絞り込みに合うフォントがありません。";
      fontChoices.appendChild(li);
      return;
    }

    for (const c of rows) {
      const li = document.createElement("li");
      li.className = "font-choice";
      li.classList.toggle("is-unusable", !!c.missing);

      const name = document.createElement("span");
      name.className = "font-choice-name";
      name.textContent = c.name;
      li.appendChild(name);

      const meta = document.createElement("span");
      meta.className = "font-choice-meta";
      // ⚠️ **ファイル名も出すこと。** 同じ名前の書体が別のファイルに入っていることが
      // あるうえ、日本語名を持たないフォントはファイル名が唯一の手掛かりになる。
      meta.textContent = c.family ? `${c.family} — ${c.file}` : c.file;
      meta.title = c.path;
      li.appendChild(meta);

      if (c.missing) {
        const why = document.createElement("span");
        why.className = "font-choice-why";
        why.textContent = `字が足りません: ${c.missing}`;
        why.title = `駒に要る字のうち ${c.missing} がこのフォントにありません`;
        li.appendChild(why);
      } else {
        const actions = document.createElement("span");
        actions.className = "font-choice-actions";

        const preview = document.createElement("button");
        preview.type = "button";
        preview.className = "ghost-btn";
        preview.textContent = "見本";
        preview.title = "このフォントで駒の字を焼いて、下に見本を出します（登録はしません）";
        preview.addEventListener("click", () => {
          void previewFont(c);
        });
        actions.appendChild(preview);

        const use = document.createElement("button");
        use.type = "button";
        use.className = "ghost-btn";
        use.textContent = c.registered ? "これにする" : "追加して使う";
        use.title = c.registered
          ? "この書体は登録済みです。押すと駒の字をこれに切り替えます"
          : "この書体を登録して、駒の字をこれに切り替えます";
        use.addEventListener("click", () => {
          void addFont(c);
        });
        actions.appendChild(use);

        li.appendChild(actions);
      }
      fontChoices.appendChild(li);
    }
  };

  // 見本。**実際に焼いてから当てる**ので、盤に出る字そのものになる。
  // ⚠️ **family は Go 側が毎回変えて返す** —— 同じ名前で焼き直すと、
  // どちらが当たるかがブラウザ任せになって**前のフォントのまま**に見えることがある。
  const previewFont = async (c: FontChoice) => {
    setFontStatus(`「${c.name}」の駒の字を作っています…`);
    try {
      const face = await FontService.Preview(c.path, c.index);
      registerFontFace("shinte-piece-font-preview", face.family, face.dataUrl);
      fontSample.hidden = false;
      fontSample.style.fontFamily = `"${face.family}", serif`;
      fontSample.textContent = fontSampleText;
      fontSample.title = `${c.name}（${c.file}）`;
      setFontStatus(`「${c.name}」の見本です。使うには「追加して使う」を押してください。`);
    } catch (err) {
      setFontStatus(`見本を作れませんでした: ${String(err)}`, "error");
    }
  };

  const addFont = async (c: FontChoice) => {
    setFontStatus(`「${c.name}」を登録しています…`);
    try {
      showFontState(await FontService.Add(c.path, c.index));
      setFontStatus(`駒の字を「${c.name}」にしました。`);
    } catch (err) {
      setFontStatus(`登録できませんでした: ${String(err)}`, "error");
    }
  };

  const useFont = async (id: string) => {
    try {
      showFontState(await FontService.Use(id));
    } catch (err) {
      setFontStatus(`切り替えられませんでした: ${String(err)}`, "error");
      // 画面を設定ファイルの内容に戻す（食い違ったまま使わせない）。
      try {
        showFontState(await FontService.State());
      } catch {
        /* 読み直せないなら画面はそのまま。理由は上に出ている。 */
      }
    }
  };

  const removeFont = async (id: string) => {
    try {
      showFontState(await FontService.Remove(id));
    } catch (err) {
      setFontStatus(`消せませんでした: ${String(err)}`, "error");
    }
  };

  const renameFont = async (id: string, name: string) => {
    try {
      showFontState(await FontService.Rename(id, name));
    } catch (err) {
      setFontStatus(`名前を変えられませんでした: ${String(err)}`, "error");
    }
  };

  // ⚠️ **押したときだけ探す**（実測 1 秒弱）。**待ちを出すこと** ——
  // 押しても何も起きない時間があると、壊れているように見える。
  fontScanBtn.addEventListener("click", () => {
    void (async () => {
      fontScanBtn.disabled = true;
      const label = fontScanBtn.textContent;
      fontScanBtn.textContent = "探しています…";
      setFontStatus("端末に入っているフォントを探しています…");
      try {
        const scan = await FontService.Scan();
        fontChoiceRows = scan.fonts ?? [];
        fontPicker.hidden = false;
        fontDirs.textContent = `探した場所: ${(scan.dirs ?? []).join(" / ")}`;
        renderFontChoices();
        setFontStatus(
          `${fontChoiceRows.length} 書体のうち、${scan.usable} 書体で駒の字を作れます。`,
        );
      } catch (err) {
        setFontStatus(`フォントを探せませんでした: ${String(err)}`, "error");
      } finally {
        fontScanBtn.disabled = false;
        fontScanBtn.textContent = label;
      }
    })();
  });

  fontFilter.addEventListener("input", renderFontChoices);
  fontOnlyUsable.addEventListener("change", renderFontChoices);

  // 王/玉・左馬。**変えたその場で保存して、その場で盤に出る**
  // （設定タブの他の項目と同じで、適用ボタンは置かない）。
  fontGyoku.addEventListener("change", () => {
    void (async () => {
      try {
        showFontState(await FontService.SetGyoku(fontGyoku.value));
      } catch (err) {
        setFontStatus(`保存できませんでした: ${String(err)}`, "error");
      }
    })();
  });
  fontHidariUma.addEventListener("change", () => {
    void (async () => {
      try {
        showFontState(await FontService.SetHidariUma(fontHidariUma.checked));
      } catch (err) {
        setFontStatus(`保存できませんでした: ${String(err)}`, "error");
      }
    })();
  });

  // 字の色と濃さ。**色と濃さを 1 回で送る**（設定を書く経路を 2 つに分けない）。
  //
  // ⚠️ **`rgba` の合成をここに書かないこと。** 当てる値を作るのは Go 側
  // （`ikkyoku.PieceInk`）だけで、**引いている最中の見た目のためだけに
  // フロントで作り直すと、丸め方が食い違ったときに「離した瞬間に色が飛ぶ」**
  // という追いにくい壊れ方をする（`Score.Label` / 折れ線の色と同じ理由）。
  //
  // 代わりに**送るのを間引く**。引いている最中も反映されるが、
  // 設定ファイルへの書き込みは止まったときの 1 回で済む。
  let inkTimer = 0;
  const saveInk = async (color: string, opacity: number) => {
    window.clearTimeout(inkTimer);
    try {
      showFontState(await FontService.SetPieceInk(color, opacity));
    } catch (err) {
      setFontStatus(`保存できませんでした: ${String(err)}`, "error");
    }
  };
  const saveInkSoon = () => {
    window.clearTimeout(inkTimer);
    inkTimer = window.setTimeout(() => {
      void saveInk(fontInkColor.value, Number(fontInkOpacity.value) / 100);
    }, 150);
  };

  fontInkOpacity.addEventListener("input", () => {
    // 数字だけは即座に動かす（**これは合成ではないので Go を待たなくてよい**）。
    fontInkOpacityValue.textContent = `${fontInkOpacity.value}%`;
    saveInkSoon();
  });
  fontInkColor.addEventListener("input", saveInkSoon);
  // 離したときは待たずに送る（**間引きの取りこぼしを残さない**）。
  for (const el of [fontInkOpacity, fontInkColor]) {
    el.addEventListener("change", () => {
      void saveInk(fontInkColor.value, Number(fontInkOpacity.value) / 100);
    });
  }
  fontInkReset.addEventListener("click", () => {
    // ⚠️ **既定の値をここに書かないこと。** 空を送れば Go 側が既定に倒す。
    void saveInk("", 0);
  });

  // 盤・線・駒台の色（2026-10-02）。**3 つを 1 回で送る**（字の色と同じく、
  // 引いている最中は間引いて送り、離したときは待たずに送る）。
  let boardTimer = 0;
  const saveBoardColors = async (board: string, line: string, stand: string) => {
    window.clearTimeout(boardTimer);
    try {
      showFontState(await FontService.SetBoardColors(board, line, stand));
    } catch (err) {
      setFontStatus(`保存できませんでした: ${String(err)}`, "error");
    }
  };
  for (const el of [boardColor, lineColor, standColor]) {
    el.addEventListener("input", () => {
      window.clearTimeout(boardTimer);
      boardTimer = window.setTimeout(() => {
        void saveBoardColors(boardColor.value, lineColor.value, standColor.value);
      }, 150);
    });
    el.addEventListener("change", () => {
      void saveBoardColors(boardColor.value, lineColor.value, standColor.value);
    });
  }
  boardColorReset.addEventListener("click", () => {
    // ⚠️ **既定の値をここに書かないこと。** 空を送れば Go 側が既定に倒す。
    void saveBoardColors("", "", "");
  });

  const load = () => {
    // 駒の字。**起動した時点で当てる**（設定タブを開くまで同梱の字、では遅い ——
    // 最初に見えるのは盤なので、そこが既に選んだ書体になっている必要がある）。
    //
    // ⚠️ **失敗しても黙って同梱のままにすること**（設計原則3）。フォントを
    // 消していても、盤は描けるし解析もできる。理由は設定タブに出る。
    void (async () => {
      try {
        showFontState(await FontService.State());
      } catch (err) {
        fontStatus.textContent = `駒の字の設定を読み込めませんでした: ${String(err)}`;
        fontStatus.classList.add("is-error");
      }
    })();
  };

  return { load };
}
