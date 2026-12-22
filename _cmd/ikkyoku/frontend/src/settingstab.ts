// 設定タブ（2026-11-13 に `mainscreen.ts` から切り出した）。
//
// **関わりでまとめてある**(2026-09-12。撮る / 解析 / 見た目 / 棋譜データベース /
// 盤面認識(suteme))。⚠️ **足した順に積まないこと。**
// ⚠️ **畳むのは区切りの単位で、中でもう一度畳まない**(解析エンジンは
// 「解析」の中の 1 項目)。⚠️ **見出し(.setting-section)は 2 つ以上を
// 畳まずに並べるときだけ** —— 今は「撮る」だけ。
// ⚠️ **並びの基準は「どれだけの人が触るか」** —— よく触るものが上、
// **既定のままで動くものは下**。⚠️ **盤面認識をベース機能だからと上へ
// 戻さないこと**(認識器の置き場所や学習データへの登録は相当な上級者の操作)。
// ⚠️ **認識器の読み込み元と「訂正盤面を suteme に登録する」を離さないこと**
// (相手が同じ suteme)。項目を足すときはこの 5 つのどれかに入れる。
// 詳しくは `_docs/ui/screens.md`
//
// ⚠️ **受け渡しは `SettingsTabOptions`（もらうもの）と `SettingsTabHandle`（返すもの）だけ**
// （`sidepane.ts` と同じ型）。**盤にも手順にも触れない** —— 設定が効く先（盤の周り・側の列・
// 評価値グラフ・訂正データの送信）へは `onSettings` で配り、配る中身は `mainscreen.ts` が持つ。
// ⚠️ **設定の写しを持たない**（局面と同じ理由）。書き換えはどれも `AppSettings` を返すので、
// 返ってきたもので描き直す。
//
// 2026-12-06 に分けた: 中身の HTML は `settingsmarkup.ts`、駒の字と盤と駒台の色は
// `settingsfont.ts`（`mountSettingsFont`）、解析エンジンの一覧は `settingsengines.ts`
// （`mountSettingsEngines`）。ここに残るのはそれ以外の項目の配線と `showSettings`。
import { Clipboard, Events } from "@wailsio/runtime";
// ⚠️ **CaptureService だけ出所が違う**（`mainscreen.ts` の import の注記）。
import { CaptureService } from "../bindings/ikkyoku";
import {
  KifuService,
  SettingsService,
  TrainingService,
} from "../bindings/github.com/ShinteLab/ikkyoku/app";
import type { RecognizerStatus } from "../bindings/ikkyoku/models";
import type {
  AppSettings,
  KifuDBStatus,
} from "../bindings/github.com/ShinteLab/ikkyoku/app/models";
import { attachHints } from "./hint";
import { renderSettingsMarkup } from "./settingsmarkup";
import { mountSettingsEngines } from "./settingsengines";
import { mountSettingsFont } from "./settingsfont";
import { applyTheme } from "./theme";

export interface SettingsTabOptions {
  // pieceBoards は王/玉・左馬を当てる盤。**2 つの盤の両方**（訂正タブと解析タブ）。
  // ⚠️ **片方だけだと、採った瞬間に字が変わって見える。**
  pieceBoards: Element[];
  // onSettings は設定を描いたあとに呼ぶ（設定タブの外へ配る）。
  // ⚠️ **起動直後の形もここで決まる**（評価値グラフの置き場所・縦軸・盤の上の 1 行など）。
  onSettings(settings: AppSettings): void;
  // onRecognizer は認識器の読み込み元を変えて読み直したとき（訂正タブの「認識器: …」へ）。
  // ⚠️ **「今どこから読んでいるか」もそこから `showSutemeState` で戻ってくる**（更新の経路を 1 本にする）。
  onRecognizer(status: RecognizerStatus): void;
  // onKifuDBChanged は棚を開き直したとき（棋譜タブの一覧を取り直す）。
  // ⚠️ **設定タブから棋譜タブの DOM を触らないこと** —— 一覧を持っているのは
  // あちらなので、繋ぐのはこの 1 本にする。
  onKifuDBChanged(): void;
}

export interface SettingsTabHandle {
  // showSettings は設定を描き直す（側の列で書き換えたとき。`onSettings` まで通る）。
  showSettings(settings: AppSettings): void;
  // showSutemeState は認識器を今どこから読んでいるかを映す（**Go の RecognizerStatus を写すだけ**）。
  showSutemeState(status: RecognizerStatus): void;
}

export function mountSettingsTab(root: HTMLElement, opts: SettingsTabOptions): SettingsTabHandle {
  // ⚠️ **中身の HTML は `settingsmarkup.ts`**（バッククォートの注記もあちら）。
  renderSettingsMarkup(root);

  // 項目の説明をホバーで出す（`hint.ts`）。⚠️ **innerHTML を組んだ直後に 1 回だけ**
  // （中身を描き直さないので付け直しは要らない）。
  attachHints(root);

  // 設定タブ。「起動時に盤面を探す」と「訂正盤面を suteme に登録する」。
  //
  // **変えたその場で保存する**(適用ボタンを置かない)。押し忘れて反映されないほうが
  // 分かりにくいため。保存に失敗したら画面の値を元に戻す(画面の状態と設定ファイルを
  // 食い違わせない)。テキスト欄は change(確定時)で拾うので、1 文字ごとには書かない。
  const fitOnStartup = root.querySelector<HTMLInputElement>("#fit-on-startup")!;
  // 起動したら前回の検討を開く（2026-12-06）。⚠️ **チェックと設定の値は裏返し**（`skipStudyResume`）。
  const studyResume = root.querySelector<HTMLInputElement>("#study-resume")!;
  const clickThrough = root.querySelector<HTMLInputElement>("#click-through")!;
  // 中継を追うあいだは盤の読みを優先する（2026-10-07）。**切り替えたその場で効く**（追っている最中なら）。
  const followFirst = root.querySelector<HTMLInputElement>("#follow-first")!;
  // 中継の録画とログを残す（デバッグ。2026-10-11）。追従のログは切り替えたその場から、録画は次に追い始めたときから。
  const followDebug = root.querySelector<HTMLInputElement>("#follow-debug")!;
  // ログの細かさ（2026-10-11）。選択肢は Go 側が返したものをそのまま並べる（**フロントに表を書かない**）。
  const logLevel = root.querySelector<HTMLSelectElement>("#log-level")!;
  // 認識器の読み込み元。**「焼き込みがあるビルドか」は Go が返す**
  // （`sutemeEmbedAvailable`）。⚠️ **フロントで判定できない**（バイナリの中身の話）。
  const sutemeSource = root.querySelector<HTMLSelectElement>("#suteme-source")!;
  const sutemeDataDir = root.querySelector<HTMLInputElement>("#suteme-data-dir")!;
  const sutemeModelDir = root.querySelector<HTMLInputElement>("#suteme-model-dir")!;
  const sutemeSourceNote = root.querySelector<HTMLParagraphElement>("#suteme-source-note")!;

  // 認識器を今どこから読んでいるか（2026-10-04）。**Go が返した RecognizerStatus を写すだけ**
  // —— 設定の値から推し量らないこと（読めない段は飛ばされるので食い違う）。
  // ⚠️ **状態の行なので is-hint にしない**（frontend/src/AGENTS.md の 14）。
  const recognizerModeLabel: Record<string, string> = {
    dir: "学習データ",
    model: "配布モデル",
    embed: "焼き込み",
  };
  const showSutemeState = (st: RecognizerStatus) => {
    // 配布モデルの欄が空なら、実際に探した既定の場所を薄く見せる（**組み立てるのは Go**）。
    sutemeModelDir.placeholder = st.modelDir ? `(空なら ${st.modelDir})` : "(空なら既定の場所)";
    const lines = st.ready
      ? [`今は${recognizerModeLabel[st.mode] ?? st.mode}から読んでいます（${st.source}）。`]
      : ["認識器がありません。撮った画像から盤面を読めません。"];
    lines.push(...(st.skipped ?? []));
    sutemeSourceNote.textContent = lines.join("\n");
    sutemeSourceNote.classList.toggle("is-warn", !st.ready || (st.skipped ?? []).length > 0);
  };
  const kifuDBPath = root.querySelector<HTMLInputElement>("#kifudb-path")!;
  const kifuDBBrowse = root.querySelector<HTMLButtonElement>("#kifudb-browse")!;
  const kifuDBNote = root.querySelector<HTMLParagraphElement>("#kifudb-note")!;
  const kifuDBFold = root.querySelector<HTMLDetailsElement>("#fold-kifudb")!;
  const kifuDBFoldSum = root.querySelector<HTMLElement>("#fold-kifudb-sum")!;
  const settingsStatus = root.querySelector<HTMLParagraphElement>("#settings-status")!;
  const themeSelect = root.querySelector<HTMLSelectElement>("#theme-select")!;
  const themeFoldSum = root.querySelector<HTMLElement>("#fold-theme-sum")!;
  const settingsPath = root.querySelector<HTMLButtonElement>("#settings-path")!;
  // アプリの版（2026-10-05）。設定ファイルの場所と同じく**設定の項目ではない**ので、隅に小さく出す。
  const appVersion = root.querySelector<HTMLSpanElement>("#app-version")!;
  // ⚠️ **クリップボードは Wails ランタイム**（`navigator.clipboard` は secure context
  // 前提で、カスタムスキーム配信のこの webview では当てにできない）。
  settingsPath.addEventListener("click", () => {
    const path = settingsPath.dataset.path ?? "";
    if (!path) {
      return;
    }
    void Clipboard.SetText(path).then(() => {
      settingsPath.classList.add("is-copied");
      window.setTimeout(() => settingsPath.classList.remove("is-copied"), 900);
    });
  });
  const trainEnabledInput = root.querySelector<HTMLInputElement>("#train-enabled")!;
  const trainURL = root.querySelector<HTMLInputElement>("#train-url")!;
  const trainToken = root.querySelector<HTMLInputElement>("#train-token")!;
  // 勝率バーの変換に使う定数（解析タブ）。**空欄なら既定に戻す。**
  const ponanzaConstant = root.querySelector<HTMLInputElement>("#ponanza-constant")!;
  const trainCheck = root.querySelector<HTMLButtonElement>("#train-check")!;
  const trainCheckStatus = root.querySelector<HTMLParagraphElement>("#train-check-status")!;

  // 解析エンジンの一覧（`settingsengines.ts`）。⚠️ **showSettings は関数で渡す**（まだ組んでいない）。
  const enginesUI = mountSettingsEngines(root, { showSettings: (s) => showSettings(s) });

  // 駒の字と盤と駒台の色（`settingsfont.ts`）。起動時の読み込みは下の `fontUI.load()`。
  const fontUI = mountSettingsFont(root, { pieceBoards: opts.pieceBoards });

  // 認識器の読み込み元を画面に映す。
  //
  // ⚠️ **既定の解決（空なら auto）は Go 側**（`Config.SutemeSourceOr`）。
  // 返ってきた値をそのまま入れるだけにすること。
  const showSutemeSource = (s: {
    sutemeSource: string;
    sutemeDataDir: string;
    sutemeModelDir: string;
    sutemeEmbedAvailable: boolean;
    sutemeEmbedSource: string;
  }) => {
    sutemeSource.value = s.sutemeSource;
    sutemeDataDir.value = s.sutemeDataDir;
    sutemeModelDir.value = s.sutemeModelDir;
    const embedOption = sutemeSource.querySelector<HTMLOptionElement>('option[value="embed"]')!;
    // 焼き込みの無いビルドでは選ばせない。**選択肢ごと消さない** ——
    // 設定ファイルが "embed" のまま開かれることがあり、消すと選択が勝手に変わる。
    embedOption.disabled = !s.sutemeEmbedAvailable;
    embedOption.textContent = s.sutemeEmbedAvailable
      ? `焼き込みから（${s.sutemeEmbedSource || "出所不明"}）`
      : "焼き込みから（このビルドには入っていません）";
    // 欄は「焼き込みから」のときも残す（戻すときに打ち直させない）。
    sutemeDataDir.disabled = false;
    sutemeModelDir.disabled = false;
    // ⚠️ **今どこから読んでいるか（sutemeSourceNote）はここで書かない** —— 設定の値からは
    // 決まらない。showSutemeState（Go の RecognizerStatus）が書く。
  };

  const showSettings = (s: AppSettings) => {
    fitOnStartup.checked = s.fitOnStartup;
    studyResume.checked = !s.skipStudyResume;
    clickThrough.checked = s.clickThrough;
    followFirst.checked = s.followFirst;
    followDebug.checked = s.followDebug;
    if (logLevel.options.length !== (s.logLevels ?? []).length) {
      logLevel.replaceChildren();
      for (const o of s.logLevels ?? []) {
        const opt = document.createElement("option");
        opt.value = o.value;
        opt.textContent = o.label;
        logLevel.appendChild(opt);
      }
    }
    logLevel.value = s.logLevel;
    // 配色。選択肢は Go 側が返したものをそのまま並べる（**フロントに表を書かない**）。
    if (themeSelect.options.length !== (s.themes ?? []).length) {
      themeSelect.replaceChildren();
      for (const o of s.themes ?? []) {
        const opt = document.createElement("option");
        opt.value = o.value;
        opt.textContent = o.label;
        themeSelect.appendChild(opt);
      }
    }
    themeSelect.value = s.theme;
    themeFoldSum.textContent = themeSelect.selectedOptions[0]?.textContent ?? "";
    applyTheme(s.theme);
    showSutemeSource(s);
    // ⚠️ **既定の解決は Go 側**（`Config.KifuDB`）。返ってきた場所をそのまま入れる。
    kifuDBPath.value = s.kifuDbPath;
    void refreshKifuDBNote();
    // ⚠️ **既定値の解決は Go 側**（`analyze.PonanzaConstantOr`）。返ってきた値を
    // そのまま入れるだけにすること（フロントに既定を書くと 2 か所に散る）。
    ponanzaConstant.value = String(s.ponanzaConstant);
    // ⚠️ **押せるかどうかは場所が分かっているかで決める**（決められなかったときに
    // 空をコピーさせない）。コピーするのは `dataset` のほうで、表示は短くしない。
    settingsPath.textContent = s.path
      ? `設定ファイル: ${s.path}`
      : "設定ファイル: (保存先を決められませんでした)";
    settingsPath.dataset.path = s.path ?? "";
    settingsPath.disabled = !s.path;
    // ⚠️ **版の組み立ては Go 側**（`+DEV` / `+Local` の印もあちら）。来たものを出すだけ。
    appVersion.textContent = s.appVersion ? `ikkyoku v${s.appVersion}` : "";
    appVersion.hidden = !s.appVersion;
    enginesUI.show(s.engines ?? []);
    // 既定値の解決は Go 側(training パッケージ)が済ませて返す。**フロントに
    // 既定値を書かないこと**(2 か所に持つと、既定を変えたときに食い違う)。
    const t = s.training;
    trainEnabledInput.checked = t.enabled;
    trainURL.value = t.url;
    trainToken.value = t.token;
    // 設定タブの外（盤の周り・側の列・評価値グラフ・訂正データの送信）へ配る。
    // ⚠️ **配る先はここ 1 本**（設定が唯一の出所。配る中身は mainscreen.ts の applySettings）。
    opts.onSettings(s);
  };

  // 接続設定の保存。**接続の確認はしない**(保存と疎通は別の操作)。
  // 先に設定を入れてから suteme を起動する、という順序が普通にあるため。
  // ⚠️ **URL の読み方をここに書かない**(既定の補い・/api/register を剥がすのは Go の training.ParseURL)。
  const saveTraining = async () => {
    settingsStatus.textContent = "";
    settingsStatus.classList.remove("is-error");
    try {
      showSettings(
        await SettingsService.SetTraining(
          trainEnabledInput.checked,
          trainURL.value,
          trainToken.value,
        ),
      );
    } catch (err) {
      settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
      settingsStatus.classList.add("is-error");
      // 画面を設定ファイルの内容に戻す(食い違ったまま使わせない)。
      try {
        showSettings(await SettingsService.Settings());
      } catch {
        /* 読み直せないなら画面はそのまま。理由は上に出ている。 */
      }
    }
  };

  for (const el of [trainEnabledInput, trainURL, trainToken]) {
    el.addEventListener("change", () => {
      void saveTraining();
    });
  }

  // 配色の保存（2026-10-02）。⚠️ **ほかの窓へは `theme:changed` で知らせる** ——
  // 枠と切り離した窓も同じ配色にする（受け取るのは `theme.ts`）。
  themeSelect.addEventListener("change", () => {
    void (async () => {
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        const st = await SettingsService.SetTheme(themeSelect.value);
        showSettings(st);
        await Events.Emit("theme:changed", st.theme);
      } catch (err) {
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
        try {
          showSettings(await SettingsService.Settings());
        } catch {
          /* 読み直せないなら画面はそのまま。理由は上に出ている。 */
        }
      }
    })();
  });

  // 勝率の定数の保存。**空欄なら既定に戻す**（0 を渡すと Go 側が既定に倒す）。
  //
  // ⚠️ **次に解析したときから効く。** 走っている解析の途中経過は、そのときの
  // 定数で計算された値なので変わらない（`AnalyzeService.Start` が設定を読む）。
  ponanzaConstant.addEventListener("change", () => {
    void (async () => {
      const raw = ponanzaConstant.value.trim();
      const v = raw === "" ? 0 : Number(raw);
      if (!Number.isFinite(v) || v < 0) {
        settingsStatus.textContent = "ポナンザ定数は正の数で指定してください。";
        settingsStatus.classList.add("is-error");
        return;
      }
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetPonanzaConstant(v));
      } catch (err) {
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
        try {
          showSettings(await SettingsService.Settings());
        } catch {
          /* 読み直せないなら画面はそのまま。理由は上に出ている。 */
        }
      }
    })();
  });

  // 「今このサーバに送ってよいか」の問い合わせ(`GET /api/status`)。
  //
  // ⚠️ **結果で送信を止めない。** suteme はループバックからのアクセスを受付判定の
  // 手前で素通しにするので、「登録受付は無効」でも同じマシンからなら送れる。
  // ここに出すのは状態であって、可否の判定ではない。
  trainCheck.addEventListener("click", () => {
    void (async () => {
      trainCheck.disabled = true;
      trainCheckStatus.classList.remove("is-error", "is-warn");
      trainCheckStatus.textContent = "確認しています…";
      try {
        const st = await TrainingService.Status();
        if (!st.reachable) {
          trainCheckStatus.textContent = `つながりません: ${st.error}`;
          trainCheckStatus.classList.add("is-error");
          return;
        }
        const parts = [`${st.target} に接続できました`];
        parts.push(st.accepting ? "登録受付: 有効" : "登録受付: 無効");
        if (st.detailed) {
          parts.push(`履歴 ${st.entries}/${st.capacity} 件`);
          if (st.dataVersion) {
            parts.push(st.dataVersion);
          }
        }
        trainCheckStatus.textContent = parts.join(" / ") + (st.note ? `。${st.note}` : "");
        if (st.note) {
          trainCheckStatus.classList.add("is-warn");
        }
      } catch (err) {
        trainCheckStatus.textContent = `確認できませんでした: ${String(err)}`;
        trainCheckStatus.classList.add("is-error");
      } finally {
        trainCheck.disabled = false;
      }
    })();
  });

  studyResume.addEventListener("change", () => {
    void (async () => {
      const want = studyResume.checked;
      studyResume.disabled = true;
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetSkipStudyResume(!want));
      } catch (err) {
        studyResume.checked = !want;
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
      } finally {
        studyResume.disabled = false;
      }
    })();
  });

  fitOnStartup.addEventListener("change", () => {
    void (async () => {
      const want = fitOnStartup.checked;
      fitOnStartup.disabled = true;
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetFitOnStartup(want));
      } catch (err) {
        fitOnStartup.checked = !want;
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
      } finally {
        fitOnStartup.disabled = false;
      }
    })();
  });

  // 枠の内側の素通し。**切り替えたその場で効く**（起動時に盤面を探す、とはそこが違う）。
  clickThrough.addEventListener("change", () => {
    void (async () => {
      const want = clickThrough.checked;
      clickThrough.disabled = true;
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetClickThrough(want));
      } catch (err) {
        clickThrough.checked = !want;
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
      } finally {
        clickThrough.disabled = false;
      }
    })();
  });

  followFirst.addEventListener("change", () => {
    void (async () => {
      const want = followFirst.checked;
      followFirst.disabled = true;
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetFollowFirst(want));
      } catch (err) {
        followFirst.checked = !want;
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
      } finally {
        followFirst.disabled = false;
      }
    })();
  });

  logLevel.addEventListener("change", () => {
    void (async () => {
      const want = logLevel.value;
      logLevel.disabled = true;
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetLogLevel(want));
      } catch (err) {
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
        try {
          showSettings(await SettingsService.Settings());
        } catch {
          /* 読み直せないなら画面はそのまま。理由は上に出ている。 */
        }
      } finally {
        logLevel.disabled = false;
      }
    })();
  });

  followDebug.addEventListener("change", () => {
    void (async () => {
      const want = followDebug.checked;
      followDebug.disabled = true;
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetFollowDebug(want));
      } catch (err) {
        followDebug.checked = !want;
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
      } finally {
        followDebug.disabled = false;
      }
    })();
  });

  // 棋譜データベース（棚）。
  //
  // ⚠️ **「開けているか」は設定ではなく状態**なので、AppSettings ではなく
  // `KifuService.Status` から取る（設定は「どこを開こうとしているか」）。
  // ⚠️ **開けなくてもエラー色にしすぎないこと** —— 棚は解析の前提条件ではない
  // （設計原則3）。「棋譜タブだけが使えない」ことが読めるように書く。
  const refreshKifuDBNote = async () => {
    let st: KifuDBStatus;
    try {
      st = await KifuService.Status();
    } catch (err) {
      kifuDBNote.textContent = `状態を取得できませんでした: ${String(err)}`;
      kifuDBNote.classList.add("is-error");
      kifuDBFoldSum.textContent = "状態が取れません";
      kifuDBFold.open = true;
      return;
    }
    if (st.ready) {
      kifuDBNote.textContent = `開いています（${st.count}件）。`;
      kifuDBNote.classList.remove("is-error");
      kifuDBFoldSum.textContent = `${st.count}件`;
    } else {
      kifuDBNote.textContent = st.error
        ? `開けていません: ${st.error}（棋譜タブだけが使えません）`
        : "開けていません（棋譜タブだけが使えません）。";
      kifuDBNote.classList.add("is-error");
      kifuDBFoldSum.textContent = "開けていません";
      // ⚠️ **開けていないときは畳んでいても開く**（理由が閉じた中に隠れてはいけない）。
      kifuDBFold.open = true;
    }
  };

  // ⚠️ **change（確定時）で拾う。** パスを 1 文字打つたびに DB を開き直さない。
  const applyKifuDBPath = async (want: string) => {
    kifuDBPath.disabled = true;
    kifuDBBrowse.disabled = true;
    settingsStatus.textContent = "";
    settingsStatus.classList.remove("is-error");
    try {
      showSettings(await SettingsService.SetKifuDBPath(want));
      // ⚠️ **開き直した結果はここで取り直す**（showSettings は設定しか映さない）。
      await refreshKifuDBNote();
      opts.onKifuDBChanged();
    } catch (err) {
      settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
      settingsStatus.classList.add("is-error");
      try {
        showSettings(await SettingsService.Settings());
      } catch {
        // 読み直せないなら画面はそのまま。
      }
    } finally {
      kifuDBPath.disabled = false;
      kifuDBBrowse.disabled = false;
    }
  };

  kifuDBPath.addEventListener("change", () => {
    void applyKifuDBPath(kifuDBPath.value);
  });

  kifuDBBrowse.addEventListener("click", () => {
    void (async () => {
      kifuDBBrowse.disabled = true;
      try {
        showSettings(await SettingsService.BrowseKifuDB());
        await refreshKifuDBNote();
        opts.onKifuDBChanged();
      } catch (err) {
        settingsStatus.textContent = `選べませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
      } finally {
        kifuDBBrowse.disabled = false;
      }
    })();
  });

  // 認識器の読み込み元。**切り替えたその場で読み直す**（Go 側が ReloadRecognizer を呼ぶ）。
  // 読み直した結果は撮影タブの「認識器: …」に出るので、ここでも取り直して映す。
  const reloadRecognizerView = async () => {
    try {
      opts.onRecognizer(await CaptureService.Recognizer());
    } catch {
      // 表示の更新に失敗しても設定の保存は済んでいる。黙って諦める。
    }
  };

  sutemeSource.addEventListener("change", () => {
    void (async () => {
      const want = sutemeSource.value;
      sutemeSource.disabled = true;
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetSutemeSource(want));
        await reloadRecognizerView();
      } catch (err) {
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
        try {
          showSettings(await SettingsService.Settings());
        } catch {
          // 読み直せないなら画面はそのまま。
        }
      } finally {
        sutemeSource.disabled = false;
      }
    })();
  });

  // 配布モデルの置き場所（2026-10-04）。学習データの欄と同じく change で拾う。
  sutemeModelDir.addEventListener("change", () => {
    void (async () => {
      const want = sutemeModelDir.value;
      sutemeModelDir.disabled = true;
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetSutemeModelDir(want));
        await reloadRecognizerView();
      } catch (err) {
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
      } finally {
        sutemeModelDir.disabled = false;
      }
    })();
  });

  // ⚠️ **change（確定時）で拾う。** パスを 1 文字打つたびに読み込み直すと、
  // 20MB 級の学習データを何度も読むことになる。
  sutemeDataDir.addEventListener("change", () => {
    void (async () => {
      const want = sutemeDataDir.value;
      sutemeDataDir.disabled = true;
      settingsStatus.textContent = "";
      settingsStatus.classList.remove("is-error");
      try {
        showSettings(await SettingsService.SetSutemeDataDir(want));
        await reloadRecognizerView();
      } catch (err) {
        settingsStatus.textContent = `設定を保存できませんでした: ${String(err)}`;
        settingsStatus.classList.add("is-error");
      } finally {
        sutemeDataDir.disabled = false;
      }
    })();
  });

  void (async () => {
    try {
      showSettings(await SettingsService.Settings());
    } catch (err) {
      settingsStatus.textContent = `設定を読み込めませんでした: ${String(err)}`;
      settingsStatus.classList.add("is-error");
    }
  })();

  // 駒の字。**起動した時点で当てる**（中身と注記は `settingsfont.ts` の `load`）。
  // ⚠️ **設定の読み込みを始めたあとに呼ぶ**（切り出す前と同じ順番）。
  fontUI.load();

  // 切り離した窓で色や本数を変えたら、設定タブと折れ線の色も追随させる。
  Events.On("settings:changed", () => {
    void (async () => {
      try {
        showSettings(await SettingsService.Settings());
      } catch {
        /* 読めなくても今の表示のまま（設計原則3）。 */
      }
    })();
  });

  return { showSettings, showSutemeState };
}
