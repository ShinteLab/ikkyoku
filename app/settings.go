package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ShinteLab/ikkyoku/analyze"
	"github.com/ShinteLab/ikkyoku/config"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/recognize"
	"github.com/ShinteLab/ikkyoku/training"
)

// AppSettings はメイン画面の設定タブに出す設定。
//
// **config.Config そのものを返していない。** あちらは CLI 用の項目(領域・ディスプレイ番号)
// まで含む「設定ファイルの形」で、画面に出すものとは範囲が違う。ここは
// 「設定タブが読み書きするもの」だけを持つ。
type AppSettings struct {
	// FitOnStartup は起動時に盤面を探してガイド枠を合わせるか。
	FitOnStartup bool `json:"fitOnStartup"`
	// ClickThrough はガイド枠の内側のクリックを後ろの画面へ素通しするか（Windows のみ）。
	ClickThrough bool `json:"clickThrough"`
	// FollowFirst は中継を追っているあいだ、盤の読みを外部エンジンより優先するか（2026-10-07。Windows のみ）。
	FollowFirst bool `json:"followFirst"`
	// FollowDebug は中継を追うときに、デバッグ用の録画とログを残すか（2026-10-11。`Config.FollowDebug`）。
	FollowDebug bool `json:"followDebug"`
	// LogLevel はログの全体のレベル（2026-10-11。空は既定。`config.NormalizeLogLevel` 済み）。
	LogLevel string `json:"logLevel"`
	// LogLevels は選べるログの細かさ（**フロントに表を書かせない**）。
	LogLevels []config.LogLevelOption `json:"logLevels"`
	// EvalGraphDetached は評価値グラフを**別ウィンドウに切り離しているか**
	// （2026-09-08）。
	//
	// ⚠️ **設定タブには出していない。** 切り替えるのは解析タブのスプリットバーの
	// トグルと、グラフ窓を閉じる操作の 2 つ（**画面の組み方は、その画面で
	// 切り替えるのが素直**）。ここに載せてあるのは、**起動時にどちらで始めるかを
	// フロントが知る必要がある**から。
	EvalGraphDetached bool `json:"evalGraphDetached"`
	// StudyPaneDetached は**候補手の面**を別ウィンドウに切り離しているか
	// （2026-09-08。2026-09-12 に**手順を分けた**ので、右の列まるごとではない）。
	// ⚠️ **評価値グラフとは別の設定**（片方だけ切り離す使い方が普通）。
	StudyPaneDetached bool `json:"studyPaneDetached"`
	// MovePaneDetached は**手順の面**を別ウィンドウに切り離しているか（2026-09-12）。
	// ⚠️ **候補手とは別の設定。** 両方切り離すとメイン画面の右の列ごと消える。
	MovePaneDetached bool `json:"movePaneDetached"`
	// EvalGraphAxis は評価値グラフの**縦軸**（2026-09-13。
	// "eval" / "scaled" / "winrate"。**既定は "eval"**）。
	//
	// ⚠️ **設定タブには出していない。** 切り替えるのは**グラフの見出しの
	// トグル**（見えているものを切り替える操作は、その場に置く）。
	// ここに載せてあるのは、**起動時にどれで始めるかをフロントが知る必要が
	// ある**から（切り離した窓も同じ設定を読む）。
	//
	// ⚠️ **解決済みの値が返る**（`config.NormalizeEvalAxis`）。フロントに
	// 「知らない値をどうするか」を書かせないこと。
	//
	// ⚠️ **勝率バーを隠す設定とは別物**（あちらは盤の上の帯）。
	EvalGraphAxis string `json:"evalGraphAxis"`
	// HideWinRateBar は解析タブの**勝率バー（評価値バー）を隠しているか**
	// （2026-09-10）。
	//
	// ⚠️ **設定タブには出していない**（切り離しと同じ）。切り替えるのは
	// **解析タブの黒地の右クリック** —— 見えているものを消す操作なので、
	// その場で切り替えるほうが素直。ここに載せてあるのは、**起動時に
	// どちらで始めるかをフロントが知る必要がある**から。
	HideWinRateBar bool `json:"hideWinRateBar"`
	// HidePlayerNames は解析タブの**対局者名を隠しているか**（2026-09-10）。
	// ⚠️ **勝率バーとは別の設定**（帯だけ消して名前は残す使い方が普通）。
	HidePlayerNames bool `json:"hidePlayerNames"`
	// FlipWinRateBar は解析タブの**勝率バーの左右を入れ替えているか**（2026-10-02）。
	// 立っていれば**左が先手・右が後手**。⚠️ **盤の視点とは別の設定**
	// （`config.Config.FlipWinRateBar`）。
	FlipWinRateBar bool `json:"flipWinRateBar"`
	// SkipStudyResume は**起動したときに前回の検討を開かないか**（2026-12-06。`config.Config.SkipStudyResume`）。
	// 設定タブの「起動したら前回の検討を開く」の裏返し。⚠️ **効くのは次の起動から**。
	SkipStudyResume bool `json:"skipStudyResume"`
	// ShowMoveComment は解析タブの**手順の下にコメント欄を出しているか**（2026-10-04。
	// 手順の左下のボタン）。⚠️ **既定は出さない**（`config.Config.ShowMoveComment`）。
	ShowMoveComment bool `json:"showMoveComment"`
	// Theme は画面の配色（2026-10-02。"dark" / "light" / "system"。**既定は "dark"**）。
	//
	// ⚠️ **解決済みの値が返る**（`config.NormalizeTheme`）。ただし "system" は
	// "system" のまま返す —— OS の設定は WebView からしか読めないので、
	// **ライトかダークかを決めるのはフロント**（`theme.ts`）。
	// ⚠️ **切り離した窓も枠も起動時にここを読む**（どの窓も同じ配色で始める）。
	Theme string `json:"theme"`
	// Themes は選べる配色の一覧（**フロントに表を書かせない**）。
	Themes []config.ThemeOption `json:"themes"`
	// Training は訂正した局面を suteme へ登録する設定。
	Training TrainingSettings `json:"training"`
	// Engines は登録した USI エンジンの一覧（登録順）。
	//
	// ⚠️ **1 つに絞らない**（2026-08-11）。「解析に使う」を付けたものが
	// **同時に走って結果が並ぶ**ので、ここは常に一覧で扱う。
	Engines []EngineSettings `json:"engines"`
	// EngineColors は折れ線の色として**画面から選べる**色の一覧。
	//
	// ⚠️ **フロントに色の表を書かないこと**（既定色の解決も Go 側なので、
	// 2 つ持つと「選べる色」と「既定で付く色」が食い違う）。
	EngineColors []config.EngineColorOption `json:"engineColors"`
	// AnalyzeSeconds は解析タブの「考える秒数」（**0 は無制限**）。
	//
	// **既定値（3）は解決済みで返る**（`config.Config.ThinkSeconds`）。
	// ⚠️ **フロントに既定値を書かないこと。**
	AnalyzeSeconds int `json:"analyzeSeconds"`
	// BatchSeconds は連続解析の 1 手の秒数（2026-10-08。**必ず 1 以上**。無制限は無い）。
	//
	// **既定値は解決済みで返る**（`config.Config.BatchThinkSeconds`）。
	// ⚠️ **フロントに既定値を書かないこと。**
	BatchSeconds int `json:"batchSeconds"`
	// PlaySeconds はエンジンと対局するときの 1 手の秒数（2026-12-03。**必ず 1 以上**。無制限は無い）。
	//
	// **既定値は解決済みで返る**（`config.Config.PlayThinkSeconds`）。
	// ⚠️ **フロントに既定値を書かないこと。**
	PlaySeconds int `json:"playSeconds"`
	// PonanzaConstant は評価値 → 勝率の変換に使う定数（解析タブの勝率バー）。
	//
	// **既定値（1500）は解決済みで返る**（`analyze.PonanzaConstantOr`）。
	// ⚠️ **フロントに既定値を書かないこと** —— training の URL と同じで、
	// 2 か所に持つと既定を変えたときに食い違う。
	PonanzaConstant float64 `json:"ponanzaConstant"`
	// KifuFollowMinutes は棋譜の自動更新の間隔（分。**解決済み**）。
	//
	// ⚠️ **設定タブには出さない**（設定ファイルを手で書くだけ）。側の列が
	// タイマーを刻むのに使う。
	KifuFollowMinutes int `json:"kifuFollowMinutes"`
	// SutemeSource は認識器の読み込み元（`config.SutemeSourceAuto` / `Dir` / `Model` / `Embed`）。
	// **どの段から見始めるか**（学習データ → 配布モデル → 焼き込み。2026-10-04）。
	//
	// **正規化済みで返る**（空は "auto"）。⚠️ **フロントで「空なら auto」を
	// 書かないこと** —— 既定の解決を 2 か所に持たない。
	SutemeSource string `json:"sutemeSource"`
	// SutemeDataDir は学習データを置いたディレクトリ（1 段目）。
	SutemeDataDir string `json:"sutemeDataDir"`
	// SutemeModelDir は配布モデルを置いたディレクトリ（2 段目。2026-10-04）。**設定の値そのまま**
	// で、空なら既定の置き場所。⚠️ **既定の場所をフロントで組み立てないこと** —— 実際に
	// 探した場所は `RecognizerStatus.ModelDir`（解決は `config.Config.ModelDir` の 1 か所）。
	SutemeModelDir string `json:"sutemeModelDir"`
	// SutemeEmbedAvailable はこのビルドに認識器が焼き込まれているか
	// （`-tags embedmodel`）。**false なら「焼き込み」は選ばせない。**
	SutemeEmbedAvailable bool `json:"sutemeEmbedAvailable"`
	// SutemeEmbedSource は焼き込んだデータの出所（表示用。焼き込みが無ければ空）。
	SutemeEmbedSource string `json:"sutemeEmbedSource"`
	// KifuDBPath は棋譜データベース（棚）の場所。**既定は解決済みで返る**
	// （`config.Config.KifuDB`）。⚠️ **フロントに既定値を書かないこと。**
	//
	// **実際に開けているかどうかはここには出ない**（`KifuService.Status`）——
	// 設定は「どこを開こうとしているか」、状態は「開けたか」で別のもの。
	KifuDBPath string `json:"kifuDbPath"`
	// Path は設定ファイルの場所。**表示のためだけ。** 手で編集したくなったときに
	// 探さずに済むよう出しておく(学習データの置き場所もこのファイルにある)。
	Path string `json:"path"`
	// AppVersion はアプリの版（`SettingsService.AppVersion`。2026-10-05）。**表示のためだけ。**
	// 開発ビルドは `0.2.4+dev` の形で来る。空なら出さない。
	AppVersion string `json:"appVersion"`
}

// TrainingSettings は「訂正盤面を suteme に登録する」の設定。
//
// **config.TrainingConfig をそのまま返していない。** 画面に出すのは
// 既定値を解決した URL と「実際に送る先(Target)」で、既定値の解決を
// フロントに持たせないため(既定は training パッケージが持つ)。
type TrainingSettings struct {
	Enabled bool `json:"enabled"`
	// URL は欄に出す接続先(2026-11-08 にホストとポートの 2 欄から 1 つにした)。
	// 未設定なら既定(training.DefaultURL)が入る。
	URL   string `json:"url"`
	Token string `json:"token"`
	// Target は URL から組み立てた実際に送る先(suteme の「登録先」を貼れば
	// 末尾の /api/register を剥がしたもの)。**表示用。** 組み立てられなければ空。
	Target string `json:"target"`
}

// EngineSettings は登録した USI エンジン 1 つ（設定タブの 1 行）。
//
// **「外部エンジンを使うか」の真偽値は持たない。** パスが空なら同梱のエンジン、
// 入っていれば外部エンジン。2 つ持つと「パスが入っているのに無効」という
// 食い違いが起きる（config.EngineEntry の注記と同じ）。
type EngineSettings struct {
	// ID は一覧の中でこのエンジンを指す識別子（操作のときに渡す）。
	ID string `json:"id"`
	// Name は画面に出す名前。**空欄なら Go 側が解決した既定の名前が入る**
	// （**前に繋いだときの名乗り** → パスのファイル名 → 「同梱エンジン」）。
	// フロントで組み立てないこと。
	Name string `json:"name"`
	// Custom は名前を人が付けたか（false なら Name は既定の解決結果）。
	//
	// 入力欄に既定の名前を書き込んでしまうと、パスを変えても名前が追従しなく
	// なるので、フロントは Custom のときだけ Name を欄に入れる。
	Custom bool `json:"custom"`
	// Path は USI エンジンの実行ファイル。空なら同梱。
	Path string `json:"path"`
	// Builtin は同梱のエンジンを使う状態か（Path が空）。**表示用。**
	// フロントで `path === ""` を判定させないため（判断の基準を Go 側に置く）。
	Builtin bool `json:"builtin"`
	// OptionCount は既定から変えた setoption の数。**表示用**（折りたたみの見出し）。
	OptionCount int `json:"optionCount"`
	// Options はこのエンジンの設定項目（宣言順 → 宣言に無いものの順）。
	//
	// **エンジンに繋ぐまでは空**（宣言は繋がないと分からない）。`OptionsKnown` が
	// その区別で、⚠️ **フロントで `options.length === 0` を「宣言が無い」と
	// 読まないこと** —— 「まだ確かめていない」と「宣言が 1 つも無い（同梱エンジン）」は
	// 別の状態で、画面に出す文言も違う。
	Options []EngineOptionSettings `json:"options"`
	// OptionsKnown は option の宣言を読み込み済みか（「接続を確認」で入る）。
	OptionsKnown bool `json:"optionsKnown"`
	// MultiPV は候補手の本数（**解析タブのエンジンの見出しで変える**）。
	//
	// ⚠️ **`Options` の一覧には出さない**（編集口を 2 つにしない。`engineOptionSettings`）。
	// **既定は解決済みで返る**（`config.DefaultMultiPV`）。
	MultiPV int `json:"multiPv"`
	// Enabled は解析に使うか。**外した登録も残る。**
	Enabled bool `json:"enabled"`
	// Mate は**詰み探索に使うか**（`go mate` で解かせる相手。2026-09-12）。
	//
	// ⚠️ **`Enabled`（解析に使う）とは独立した軸**（両方入れれば両方に使う）。
	// **片方がもう片方を外さないこと** —— チェックを入れたのに使われないのは、
	// 画面から理由が読めない。
	Mate bool `json:"mate"`
	// Color は評価値グラフの折れ線の色（`#rrggbb`）。
	//
	// **常に解決済みで返る**（未設定なら登録順の既定色）。⚠️ **フロントで
	// 「空なら既定」を書かないこと** —— Name / Host / Port と同じで、
	// 既定を 2 か所に持つと変えたときに食い違う。
	Color string `json:"color"`
}

// EngineOptionSettings は USI の option 1 つを画面に出す形にしたもの。
//
// **入力欄の形は Type で決まる**（check → チェックボックス、spin → 数値、
// combo → 選択、string/filename → テキスト、button → 押すだけ）。
// ⚠️ **フロントで型ごとの既定値や範囲を組み立てないこと** —— 宣言はエンジンごとに
// 違うので、写しを持つと必ず食い違う。
type EngineOptionSettings struct {
	Name string `json:"name"`
	// Type は "check" / "spin" / "combo" / "button" / "string" / "filename"。
	//
	// ⚠️ **宣言が無い（設定ファイルに手で書いた）ものは "string" で返す。**
	// 型が分からないだけで、値としては正当（宣言していない option を受け付ける
	// エンジンがある）。⚠️ **黙って捨てないこと。**
	Type string `json:"type"`
	// Value は今の値（設定に無ければ宣言された既定値）。
	Value string `json:"value"`
	// Default は宣言された既定値（**「既定に戻す」で戻る先**）。
	Default string `json:"default"`
	// Custom は人が既定から変えたか（＝設定ファイルに書いてあるか）。
	Custom bool `json:"custom"`
	// Known はエンジンが宣言している option か。
	//
	// false は「設定ファイルに書いてあるが、エンジンは宣言していない」。
	// **送りはする**（`core/usi/client.plannedOptions` が拾う）ので、
	// 画面でもそう出す（消す口だけ用意する）。
	Known bool `json:"known"`
	// Min / Max は spin の範囲（Has* が false なら宣言が無かった）。
	Min    int  `json:"min"`
	Max    int  `json:"max"`
	HasMin bool `json:"hasMin"`
	HasMax bool `json:"hasMax"`
	// Vars は combo の選択肢。
	Vars []string `json:"vars"`
}

// engineOptionSettings は 1 つの登録の option を画面に出す順に並べる。
//
// 並びは**エンジンが宣言した順**、そのあとに**宣言に無い値**（設定ファイルに
// 手で書いたもの・実行ファイルを差し替えて宣言だけ捨てたもの）を名前順で。
// ⚠️ **宣言の順を並べ替えないこと**（`EngineInfo.Declared` の注記）。
// ⚠️ **MultiPV はこの一覧に出さない**（2026-08-15）。**入口は解析タブの
// エンジンの見出し**（候補手を見ながら増やすものなので）。ここにも欄を置くと
// **同じ値の編集口が 2 つ**になり、どちらが今の値か分からなくなる。
// ⚠️ **値そのものは `Options` に入っている**（`EngineEntry.MultiPV`）。
// 「出さない」だけで「持たない」ではない。
func engineOptionSettings(e config.EngineEntry) []EngineOptionSettings {
	out := make([]EngineOptionSettings, 0, len(e.OptionSpecs)+len(e.Options))
	seen := map[string]bool{config.MultiPVOption: true}
	for _, o := range e.OptionSpecs {
		if o.Name == config.MultiPVOption {
			continue
		}
		seen[o.Name] = true
		value, custom := e.OptionValue(o)
		out = append(out, EngineOptionSettings{
			Name: o.Name, Type: o.Type, Value: value, Default: o.Default,
			Custom: custom, Known: true,
			Min: o.Min, Max: o.Max, HasMin: o.HasMin, HasMax: o.HasMax, Vars: o.Vars,
		})
	}
	rest := make([]string, 0, len(e.Options))
	for name := range e.Options {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		out = append(out, EngineOptionSettings{
			Name: name, Type: "string", Value: e.Options[name], Custom: true,
		})
	}
	return out
}

// engineSettings は設定ファイルのエントリを画面に出す形にする。
//
// i は**一覧の中での位置**（未設定の色を登録順で決めるのに要る）。
func engineSettings(e config.EngineEntry, i int) EngineSettings {
	opts := engineOptionSettings(e)
	custom := 0
	for _, o := range opts {
		if o.Custom {
			custom++
		}
	}
	return EngineSettings{
		ID:           e.ID,
		Name:         e.DisplayName(),
		Custom:       e.Name != "",
		Path:         e.Path,
		Builtin:      e.Path == "",
		OptionCount:  custom,
		Options:      opts,
		OptionsKnown: len(e.OptionSpecs) > 0,
		MultiPV:      e.MultiPV(),
		Enabled:      e.Enabled,
		Mate:         e.Mate,
		Color:        e.DisplayColor(i),
	}
}

// SettingsService は設定ファイル(config.json)の読み書きを Wails にバインドする Service。
//
// CaptureService と分けてあるのは、あちらが「撮る」ことの責務だから。設定は
// 起動時にも読むので、**main() が最初に作って、読み込み済みの Config を配る**役でもある。
type SettingsService struct {
	// AppVersion はアプリの版（設定タブの隅に出す。2026-10-05）。**`_cmd/ikkyoku` が差し込む** ——
	// 版は exe に焼き込まれていて、開発ビルドかどうかもビルドタグでしか分からないので、
	// こちらでは決められない（`_cmd/ikkyoku/appversion.go`）。起動前に 1 回入れるだけ。
	AppVersion string

	// PickFile はファイル選択ダイアログ。**`_cmd/ikkyoku` が差し込む。**
	//
	// ⚠️ **ここで Wails を import しないこと。** ダイアログは Wails の口だが、
	// 設定のロジックは Wails と関係が無いので、**口だけを関数で受け取る**。
	// nil のまま呼ばれたら「開けません」と返す（設計原則3。ダイアログが無くても
	// パスは手で打てる）。
	PickFile FilePicker

	// OnEvalGraphDetached は評価値グラフの切り離しを切り替えたときに呼ぶ
	// （`CaptureService.applyEvalGraphDetached`。窓を出し入れするのはあちらの仕事）。
	// ⚠️ **SettingsService からウィンドウを直に触らないこと**（持っていない）。
	OnEvalGraphDetached func(bool)

	// OnStudyPaneDetached は**候補手の面**の切り離しを切り替えたときに呼ぶ
	// （`CaptureService.applyStudyPaneDetached`）。
	OnStudyPaneDetached func(bool)

	// OnMovePaneDetached は**手順の面**の切り離しを切り替えたときに呼ぶ
	// （`CaptureService.applyMovePaneDetached`。2026-09-12）。
	// ⚠️ **OnStudyPaneDetached と揃えておくこと** —— 2 つの窓で作法が違うと、
	// どちらがどうだったかを覚えることになる。
	OnMovePaneDetached func(bool)

	// OnClickThrough は「枠の内側で後ろの画面を操作する」を切り替えたときに呼ぶ。
	// 実体は `CaptureService.applyClickThrough`（枠の HWND を触るのはあちらの仕事）。
	// ⚠️ **SettingsService から枠を直に触らないこと**（ウィンドウを持っていない）。
	OnClickThrough func(bool)
	// OnFollowFirst は「中継を追うあいだは盤の読みを優先する」を切り替えたときに呼ぶ（2026-10-07）。
	// ⚠️ **設定のロックを持ったまま呼ぶ**ので、先で `Config()` を呼び返さないこと（値は引数で渡す）。
	OnFollowFirst func(bool)
	// OnFollowDebug は「中継の録画とログを残す（デバッグ）」を切り替えたときに呼ぶ（2026-10-11）。
	// ⚠️ **設定のロックを持ったまま呼ぶ**ので、先で `Config()` を呼び返さないこと（値は引数で渡す）。
	OnFollowDebug func(bool)
	// OnLogLevel は「ログの細かさ」を切り替えたときに呼ぶ（2026-10-11。値は `config.NormalizeLogLevel` 済み）。
	// ⚠️ **設定のロックを持ったまま呼ぶ**ので、先で `Config()` を呼び返さないこと（値は引数で渡す）。
	OnLogLevel func(string)

	// OnSutemeSource は「認識器の読み込み元」を切り替えたときに呼ぶ
	// （`CaptureService.applyRecognizerSource`。その場で読み直す）。
	OnSutemeSource func(string)

	// OnSutemeDataDir は学習データの置き場所を変えたときに呼ぶ（同じく読み直す）。
	OnSutemeDataDir func(string)

	// OnSutemeModelDir は配布モデルの置き場所を変えたときに呼ぶ（同じく読み直す。2026-10-04）。
	OnSutemeModelDir func(string)

	// OnKifuDBPath は棋譜データベースの場所を変えたときに呼ぶ
	// （`KifuService.open`。その場で開き直す）。
	// ⚠️ **SettingsService から DB を直に触らないこと**（棚を持っているのはあちら）。
	OnKifuDBPath func(string)

	mu   sync.Mutex
	path string
	cfg  config.Config

	// loadErr は起動時に設定を読めなかった理由（2026-10-04）。**起動は止めない**
	// （既定の設定で動く）が、黙っていると**次に設定を 1 つ変えた瞬間に上書きして、
	// 元の設定が全部消える**。画面の ⚠ に出すため `LoadProblem` で渡す。
	loadErr error
	// loadBackup は読めなかった設定ファイルを写した先（写せなかったら空）。
	loadBackup string
}

// NewSettingsService は設定を読み込んだ状態で作る。
// 読めなければゼロ値で続ける(設定ファイルが無いのは正常な状態)。
func NewSettingsService() *SettingsService {
	s := &SettingsService{}
	path, err := config.DefaultConfigPath()
	if err != nil {
		log.Warn("設定ファイルの場所を決められませんでした", "error", err)
		return s
	}
	s.path = path
	cfg, err := config.LoadConfig(path)
	if err != nil {
		log.Warn("設定を読み込めませんでした", "path", path, "error", err)
		s.loadErr = err
		s.loadBackup = backupBrokenConfig(path)
		return s
	}
	s.cfg = cfg
	return s
}

// backupBrokenConfig は読めなかった設定ファイルを別名で写し、写した先を返す。
//
// ⚠️ **元のファイルは動かさない（写すだけ）。** 既定の設定のまま何かを変えると元の
// 場所へ保存されるので、**写しておかないと手で直す材料が残らない**。ファイル自体が
// 読めない（権限など）なら写せないので空を返す。
func backupBrokenConfig(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	dst := path + ".broken-" + time.Now().Format("20060102-150405")
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		log.Warn("読めなかった設定ファイルを写せませんでした", "path", dst, "error", err)
		return ""
	}
	log.Warn("読めなかった設定ファイルを写しました", "path", dst)
	return dst
}

// LoadProblem は起動時に設定を読めなかった理由と、壊れたファイルを写した先を返す
// （読めていれば err は nil）。画面の ⚠ に出すための口。
//
// ⚠️ **`//wails:ignore` を外さないこと**（`Config` と同じ。`main` から呼ぶ口）。
//
//wails:ignore
func (s *SettingsService) LoadProblem() (backup string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadBackup, s.loadErr
}

// FilePicker はファイル選択ダイアログ。取り消したら空文字を返す。
//
// filters は「表示名 → ワイルドカード」の並び（例 "実行ファイル", "*.exe"）。
type FilePicker func(title, startDir string, filters ...string) (string, error)

// Config は読み込み済みの設定を返す(起動シーケンス用)。
//
// ⚠️ **`//wails:ignore` を外さないこと。** これは `_cmd/ikkyoku` が起動・終了で
// 呼ぶための口で、**フロントの API ではない**（外すと bindings に出てしまう）。
//
//wails:ignore
func (s *SettingsService) Config() config.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// Settings は設定タブに出す値を返す。
func (s *SettingsService) Settings() AppSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings()
}

// settings はロックを取った状態で呼ぶこと。
func (s *SettingsService) settings() AppSettings {
	list := s.cfg.EngineList()
	engines := make([]EngineSettings, 0, len(list))
	for i, e := range list {
		engines = append(engines, engineSettings(e, i))
	}
	return AppSettings{
		FitOnStartup:      s.cfg.FitOnStartup,
		ClickThrough:      s.cfg.ClickThrough,
		FollowFirst:       s.cfg.FollowFirst,
		FollowDebug:       s.cfg.FollowDebug,
		LogLevel:          config.NormalizeLogLevel(s.cfg.LogLevel),
		LogLevels:         config.LogLevelOptions,
		EvalGraphDetached: s.cfg.EvalGraphDetached,
		StudyPaneDetached: s.cfg.StudyPaneDetached,
		MovePaneDetached:  s.cfg.MovePaneDetached,
		EvalGraphAxis:     config.NormalizeEvalAxis(s.cfg.EvalGraphAxis),
		HideWinRateBar:    s.cfg.HideWinRateBar,
		HidePlayerNames:   s.cfg.HidePlayerNames,
		FlipWinRateBar:    s.cfg.FlipWinRateBar,
		SkipStudyResume:   s.cfg.SkipStudyResume,
		ShowMoveComment:   s.cfg.ShowMoveComment,
		Theme:             config.NormalizeTheme(s.cfg.Theme),
		Themes:            config.ThemeOptions,
		Training:          trainingSettings(s.cfg.Training),
		Engines:           engines,
		EngineColors:      config.EngineColors,
		AnalyzeSeconds:    s.cfg.ThinkSeconds(),
		BatchSeconds:      s.cfg.BatchThinkSeconds(),
		PlaySeconds:       s.cfg.PlayThinkSeconds(),
		PonanzaConstant:   analyze.PonanzaConstantOr(s.cfg.PonanzaConstant),
		KifuFollowMinutes: s.cfg.KifuFollowInterval(),

		SutemeSource:         s.cfg.SutemeSourceOr(),
		SutemeDataDir:        s.cfg.SutemeDataDir,
		SutemeModelDir:       s.cfg.SutemeModelDir,
		SutemeEmbedAvailable: recognize.EmbeddedAvailable(),
		SutemeEmbedSource:    recognize.EmbeddedSource(),

		// **既定は解決して返す**（空でも実際に開く場所が画面に出る）。
		// 解決できない環境では空のまま返す（画面には理由が別に出る）。
		KifuDBPath: s.kifuDBPathLocked(),

		Path:       s.path,
		AppVersion: s.AppVersion,
	}
}

// kifuDBPathLocked は棋譜データベースの場所を解決して返す。
//
// ⚠️ **「空なら既定」の解決は `config.Config.KifuDB` の 1 か所。**
// ここに既定のパスを書かないこと。
func (s *SettingsService) kifuDBPathLocked() string {
	p, err := s.cfg.KifuDB()
	if err != nil {
		log.Warn("棋譜データベースの場所を決められませんでした", "error", err)
		return ""
	}
	return p
}

// enabledEngines は解析に使うエンジンを返す(AnalyzeService が使う)。
//
// ⚠️ **「空なら同梱」の解決はここではなく `config.Config.EngineList`。**
// 判断を 2 か所に持たない。
func (s *SettingsService) enabledEngines() []config.EngineEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.EnabledEngines()
}

// mateEngine は詰み探索に使うエンジンを 1 つ返す（**無ければ ok=false**）。
//
// ⚠️ **同梱していないので、入れていない環境が普通**（呼び出し側は「入れてください」
// と言うだけにして、通常の解析を巻き込まないこと）。
func (s *SettingsService) mateEngine() (config.EngineEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.MateEngine()
}

// engineEntry は ID で 1 つ引く（「接続を確認」がこれ 1 つを繋ぐ）。
func (s *SettingsService) engineEntry(id string) (config.EngineEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entryLocked(id)
}

// entryLocked は engineEntry の中身。**ロックを取った状態で呼ぶこと。**
func (s *SettingsService) entryLocked(id string) (config.EngineEntry, bool) {
	for _, e := range s.cfg.EngineList() {
		if e.ID == id {
			return e, true
		}
	}
	return config.EngineEntry{}, false
}

// editEngines は一覧を書き換えて保存する共通処理。**ロックを取った状態で呼ぶこと。**
//
// ⚠️ **書き換える前に `EngineList()` を通す**（＝登録が空なら同梱エンジン 1 件に
// 実体化してから触る）。そうしないと、既定の同梱エンジンの「解析に使う」を外した
// つもりが**何も保存されず、次に開くとまた有効に見える**。
func (s *SettingsService) editEngines(apply func([]config.EngineEntry) []config.EngineEntry) (AppSettings, error) {
	return s.save(func(cfg *config.Config) {
		cfg.Engines = apply(cfg.EngineList())
	})
}

// checkEnginePath は指定された実行ファイルを検分して正規化する。
//
// ⚠️ **起動して繋がるかは確かめない。** 設定を保存する操作と、実際に繋がるかを見る
// 操作(AnalyzeService.CheckEngine)は別にしてある。まだ置いていないパスを先に
// 書いておく、という順序が普通にあるため(接続設定と同じ考え方)。
//
// 存在の確認だけはする。**打ち間違いは「解析を押したら繋がらない」より、
// ここで分かるほうが早い。**
func checkEnginePath(path string) (string, error) {
	p := strings.TrimSpace(strings.Trim(strings.TrimSpace(path), `"`))
	if p == "" {
		return "", nil
	}
	if info, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("その実行ファイルが見つかりません: %s", p)
	} else if info.IsDir() {
		return "", fmt.Errorf("ディレクトリではなく実行ファイルを指定してください: %s", p)
	}
	return p, nil
}

// AddEngine は一覧にエンジンを 1 つ足す（**空のパスなら同梱エンジン**）。
//
// **同じ実行ファイルを 2 つ登録できる。** option（置換表・スレッド数）を変えて
// 比べるのは正当な使い方なので、パスの重複では断らない。
func (s *SettingsService) AddEngine(path string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, err := checkEnginePath(path)
	if err != nil {
		return s.settings(), err
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		// 足したものは**そのまま使える状態**にする（追加したのに解析に出てこないと、
		// なぜ出ないのかを探すことになる）。
		return append(list, config.EngineEntry{
			ID: config.NextEngineID(list), Path: p, Enabled: true,
		})
	})
}

// pickEngineFile は実行ファイルを選ぶダイアログを出す（取り消したら空文字）。
//
// **パスを手で打たせない。** 将棋エンジンは深いディレクトリに置かれることが多く、
// 打ち間違いが一番起きやすい入口。startDir はダイアログの開き始めの場所。
func (s *SettingsService) pickEngineFile(startDir string) (string, error) {
	if s.PickFile == nil {
		return "", fmt.Errorf("ダイアログを開けません")
	}
	var filters []string
	if runtime.GOOS == "windows" {
		filters = []string{"実行ファイル", "*.exe"}
	}
	picked, err := s.PickFile("USI エンジンの実行ファイルを選ぶ", startDir, filters...)
	if err != nil {
		return "", fmt.Errorf("ファイルを選べませんでした: %w", err)
	}
	return picked, nil
}

// BrowseEngine は実行ファイルを選ぶダイアログを出し、選ばれたものを一覧に**足す**。
//
// 取り消したら何もしない。
func (s *SettingsService) BrowseEngine() (AppSettings, error) {
	// 既に登録があれば、最後に足したものの場所から開く(辿り直さずに済む)。
	start := ""
	if list := s.Config().Engines; len(list) > 0 {
		if cur := list[len(list)-1].Path; cur != "" {
			start = filepath.Dir(cur)
		}
	}
	picked, err := s.pickEngineFile(start)
	if err != nil {
		return s.Settings(), err
	}
	if picked == "" {
		return s.Settings(), nil // 取り消し。**何も変えない。**
	}
	return s.AddEngine(picked)
}

// BrowseEngineFor は既存の登録の実行ファイルを**選び直す**（一覧の行の「参照…」）。
//
// ⚠️ **BrowseEngine（追加）と混ぜないこと。** 差し替えのつもりで押したら
// 登録が増えていた、という事故になる。
func (s *SettingsService) BrowseEngineFor(id string) (AppSettings, error) {
	entry, ok := s.engineEntry(id)
	if !ok {
		return s.Settings(), fmt.Errorf("そのエンジンの登録が見つかりません")
	}
	start := ""
	if entry.Path != "" {
		start = filepath.Dir(entry.Path)
	}
	picked, err := s.pickEngineFile(start)
	if err != nil {
		return s.Settings(), err
	}
	if picked == "" {
		return s.Settings(), nil // 取り消し。**何も変えない。**
	}
	return s.SetEnginePath(id, picked)
}

// SetEnginePath は登録済みエンジンの実行ファイルを差し替える。
//
// **空にするとその登録は同梱のエンジンになる**（登録そのものは消えない）。
func (s *SettingsService) SetEnginePath(id, path string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, err := checkEnginePath(path)
	if err != nil {
		return s.settings(), err
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID != id || list[i].Path == p {
				continue
			}
			list[i].Path = p
			// ⚠️ **控えてある option の宣言は捨てる**（別のエンジンの宣言なので、
			// 残すと**違うエンジンの入力欄を出す**ことになる）。
			// **値のほうは捨てない** —— 置き場所を移しただけのことがあるうえ、
			// 人が書いた値を黙って消さない（宣言に無い値として画面に残る）。
			list[i].OptionSpecs = nil
			// ⚠️ **名乗った名前も捨てる**（同じ理由。残すと**違うエンジンの
			// 名前を出す**。人が付けた `Name` のほうは捨てない）。
			list[i].EngineName = ""
		}
		return list
	})
}

// setEngineOptionSpecs はエンジンが宣言した option を控える（「接続を確認」の後）。
//
// ⚠️ **公開しない**（Service の公開メソッドはフロントの API になる）。宣言は
// **繋いで初めて分かる**ので、入口は `AnalyzeService.CheckEngine` の 1 つだけ。
//
// ⚠️ **控えるのは宣言だけで、値（`Options`）には触らない。** 人が書いた値を
// 繋ぎ直しただけで消さない（宣言に無い値は画面でもそう出る）。
func (s *SettingsService) setEngineOptionSpecs(id string, specs []config.EngineOption) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].OptionSpecs = specs
			}
		}
		return list
	}); err != nil {
		log.Warn("エンジンの option を控えられませんでした", "id", id, "error", err)
	}
}

// rememberEngineName はエンジンが名乗った名前（`id name`）を控える。
//
// **`Name` を付けていないときの既定の表示名になる**（`EngineEntry.DisplayName`）。
// exe のファイル名より読めるので、繋いだ時点でそちらへ寄せる。
//
// ⚠️ **公開しない**（Service の公開メソッドはフロントの API になる）。名乗りは
// **繋いで初めて分かる**ので、入口は `AnalyzeService`（「接続を確認」と解析の完了）だけ。
//
// ⚠️ **変わっていなければ書かないこと。** 解析が終わるたびに呼ばれるので、
// 素通しにすると**1 手ごとに設定ファイルを書く**（連続解析では手数ぶん）。
//
// ⚠️ **人が付けた名前（`Name`）には触らない。**
func (s *SettingsService) rememberEngineName(id, name string) {
	if id == "" || name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entryLocked(id); !ok || e.EngineName == name {
		return
	}
	if _, err := s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].EngineName = name
			}
		}
		return list
	}); err != nil {
		log.Warn("エンジンの名乗りを控えられませんでした", "id", id, "error", err)
	}
}

// SetEngineOption は `setoption` で送る値を 1 つ決める（設定タブのエンジンの行）。
//
// **空文字にすると設定から消え、エンジンが宣言した既定値に戻る**（＝送られるのは
// 既定値。`core/usi/client.plannedOptions`）。⚠️ **既定と同じ値を書き込んだときも
// 消す** —— 書き残すと「エンジンの既定に従う」という指定ができなくなり、
// **エンジンのバージョンが上がって既定が変わっても古い値で固まる**（しかも
// 画面では気づけない）。
//
// ⚠️ **値の検分は宣言があるときだけ。** 宣言に無い名前も受ける（宣言していない
// option を受け付けるエンジンがあり、**設定ファイルを手で編集する経路を塞がない**）。
//
// ⚠️ **`isready` の前にしか効かない option なので、繋ぎ直しが要る。** 判断は
// `AnalyzeService.engineKey`（パス + options の指紋）が持っているので、
// **ここで接続を触らないこと。**
func (s *SettingsService) SetEngineOption(id, name, value string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	n := strings.TrimSpace(name)
	if n == "" {
		return s.settings(), fmt.Errorf("option 名が空です")
	}
	entry, ok := s.entryLocked(id)
	if !ok {
		return s.settings(), fmt.Errorf("そのエンジンの登録が見つかりません")
	}
	v := strings.TrimSpace(value)
	spec, known := entry.OptionSpec(n)
	if known {
		var err error
		if v, err = checkOptionValue(spec, v); err != nil {
			return s.settings(), err
		}
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			// **既定に戻すときは行ごと消す**（上の注記）。
			if v == "" || (known && v == spec.Default) {
				delete(list[i].Options, n)
				if len(list[i].Options) == 0 {
					list[i].Options = nil
				}
				continue
			}
			if list[i].Options == nil {
				list[i].Options = map[string]string{}
			}
			list[i].Options[n] = v
		}
		return list
	})
}

// checkOptionValue は宣言に照らして値を検分する（通れば送る形に正規化して返す）。
//
// **弾くのは「エンジンが必ず断る値」だけ。** 範囲外の spin や、選択肢に無い combo は
// 送っても無視されるうえ、**`setoption` には応答が返らないので画面では気づけない**。
// 入れた瞬間に断るほうが早い。
func checkOptionValue(o config.EngineOption, v string) (string, error) {
	switch o.Type {
	case "button":
		// ⚠️ **button は値を持たない**（送ること自体が「押した」という動作）。
		// 設定として保存する対象ではない。
		return "", fmt.Errorf("%s は押すだけの項目で、値を設定できません", o.Name)
	case "check":
		if v == "" {
			return "", nil
		}
		switch strings.ToLower(v) {
		case "true":
			return "true", nil
		case "false":
			return "false", nil
		}
		return "", fmt.Errorf("%s は true / false で指定してください: %s", o.Name, v)
	case "spin":
		if v == "" {
			return "", nil
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return "", fmt.Errorf("%s は整数で指定してください: %s", o.Name, v)
		}
		if o.HasMin && n < o.Min {
			return "", fmt.Errorf("%s は %d 以上で指定してください: %d", o.Name, o.Min, n)
		}
		if o.HasMax && n > o.Max {
			return "", fmt.Errorf("%s は %d 以下で指定してください: %d", o.Name, o.Max, n)
		}
		return strconv.Itoa(n), nil
	case "combo":
		if v == "" || len(o.Vars) == 0 {
			return v, nil
		}
		if slices.Contains(o.Vars, v) {
			return v, nil
		}
		return "", fmt.Errorf("%s に選べない値です: %s", o.Name, v)
	}
	// string / filename と、型の分からないもの。**そのまま通す。**
	return v, nil
}

// SetEngineMultiPV は候補手の本数を決める（解析タブのエンジンの見出し）。
//
// **入口をそこに置いてあるのが要点**（2026-08-15。以前は解析の行に**全エンジン
// 共通**の欄が 1 つあった）。本数を変えたくなるのは**候補手を読んでいる最中**で、
// しかも**どれくらい出すかはエンジンごとに変えたい**（速いエンジンは多めに、
// 重いエンジンは 1 本、など）。
//
// ⚠️ **保存先は `Options["MultiPV"]`**（エンジンが宣言している option そのもの）。
// 専用の欄を作らないのは、**同じ値の置き場所を 2 つ持たない**ため。
//
// ⚠️ **繋ぎ直しは要らない。** これは探索ごとに送る option なので、
// `AnalyzeService.engineKey`（接続の指紋）からは外してある。
func (s *SettingsService) SetEngineMultiPV(id string, n int) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n < 1 {
		return s.settings(), fmt.Errorf("候補手の本数は 1 以上で指定してください: %d", n)
	}
	entry, ok := s.entryLocked(id)
	if !ok {
		return s.settings(), fmt.Errorf("そのエンジンの登録が見つかりません")
	}
	// エンジンが上限を宣言しているなら、それを超える値は断る（送っても無視されるうえ、
	// **`setoption` には応答が返らないので画面では気づけない**）。
	if spec, known := entry.OptionSpec(config.MultiPVOption); known && spec.HasMax && n > spec.Max {
		return s.settings(), fmt.Errorf("このエンジンの候補手は %d 本までです: %d", spec.Max, n)
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			if list[i].Options == nil {
				list[i].Options = map[string]string{}
			}
			// ⚠️ **既定（`DefaultMultiPV`）と同じでも書き残す。** ほかの option と
			// 違って、ここでの既定は**エンジンの宣言ではなくアプリの都合**なので、
			// 消すと「エンジンの既定に従う」ではなく「アプリの既定に戻る」になる。
			// **選んだ値がそのまま残るほうが素直。**
			list[i].Options[config.MultiPVOption] = strconv.Itoa(n)
		}
		return list
	})
}

// ResetEngineOptions は設定した値を全部捨てて、エンジンの既定に戻す。
//
// **宣言（`OptionSpecs`）は捨てない** —— 入力欄が作れなくなるので、
// 戻す先が画面から消えてしまう。
//
// ⚠️ **候補手の本数（`MultiPV`）も残す。** このボタンが並んでいるのは
// 設定タブの option の一覧で、**そこに MultiPV は出ていない**（入口は解析タブ）。
// 出ていないものを巻き添えで戻すと、**押した本人に何が起きたか分からない。**
func (s *SettingsService) ResetEngineOptions(id string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			keep := list[i].Options[config.MultiPVOption]
			list[i].Options = nil
			if keep != "" {
				list[i].Options = map[string]string{config.MultiPVOption: keep}
			}
		}
		return list
	})
}

// SetEngineName は表示名を付ける（空にすると既定の名前に戻る）。
//
// **同じ exe を option 違いで 2 つ登録したときに、どちらか分かるようにするため。**
// エンジンが `id name` で名乗る名前は繋がないと分からないので、それとは別に要る。
func (s *SettingsService) SetEngineName(id, name string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := strings.TrimSpace(name)
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].Name = n
			}
		}
		return list
	})
}

// SetEngineColor は評価値グラフの折れ線の色を決める（空にすると既定色に戻る）。
//
// **入口は解析タブのエンジンの見出し**（候補手を出しているところ）。設定タブでは
// なくそこに置いてあるのは、**色を変えたくなるのは折れ線と結果を見比べている
// 最中**だから。
//
// ⚠️ **色は登録に紐づく**（一覧の何番目か、ではない）。並べ替えたり 1 つ
// 外したりしても色が動かないので、**前に見ていた線と同じ色が別のエンジンを
// 指すことがない**。
func (s *SettingsService) SetEngineColor(id, color string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := strings.ToLower(strings.TrimSpace(color))
	if c != "" && !isHexColor(c) {
		return s.settings(), fmt.Errorf("色は #rrggbb で指定してください: %s", color)
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].Color = c
			}
		}
		return list
	})
}

// isHexColor は `#rrggbb` かどうか。
//
// ⚠️ **選べる色の一覧（`config.EngineColors`）に限定しないこと** —— 設定ファイルは
// 手で編集する前提で、一覧の外の色を書くのは正当。画面から選べる範囲と、
// 受け付ける範囲は別物。
func isHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// SetEngineEnabled は「解析に使う」を切り替える。
//
// **外しても登録は消えない。** エンジンを入れ替えて比べる作業では、外したものを
// また戻すことが多い。
func (s *SettingsService) SetEngineEnabled(id string, enabled bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].Enabled = enabled
			}
		}
		return list
	})
}

// SetEngineMate は**詰み探索に使うか**を切り替える（2026-09-12）。
//
// ⚠️ **「解析に使う」とは独立した軸。** 両方入れれば両方に使うし、詰将棋だけ
// 入れれば詰み探索にだけ使う。**片方がもう片方を外さないこと** ——
// **チェックを入れたのに使われない**のは、画面から理由が読めない
// （一度そうして直した）。詰将棋エンジンが通常の `go` にどう答えるかは
// **繋いでみないと分からない**し、**どう使うかを決めるのは人**。
//
// ⚠️ **複数入れても使うのは最初の 1 つ**（`Config.MateEngine`）。**排他にはしない** ——
// 入れ替えて比べる作業では、外したものをまた戻すことが多い（`Enabled` と同じ考え方）。
func (s *SettingsService) SetEngineMate(id string, mate bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].Mate = mate
			}
		}
		return list
	})
}

// MoveEngine は一覧の中で登録の位置を 1 つ動かす（delta は -1 で上、+1 で下）。
//
// **並び順は表示の順序そのもの。** 解析タブのエンジンごとの結果も、評価値グラフの
// 折れ線も、勝率バーが最初に出すエンジンも、この一覧の順で決まる。**同時に走らせて
// 比べる**のが複数登録の目的なので、**よく見るものを上に置けること**は要る。
//
// ⚠️ **並び順は「優先度」ではない。** 上のエンジンが正しいという意味も、
// 先に走るという意味も無い（**解析は全部同時に走る**）。
//
// ⚠️ **「解析に使う」を外した登録も含めた一覧の中で動かす。** 走るものだけを
// 詰めて数えると、**チェックを外した瞬間に見えている順番と食い違う**。
//
// 端から先へは動かさない（**回り込ませない**）。押しても何も起きないのは、
// 一番上のものが一番下へ飛ぶより分かりやすい。
func (s *SettingsService) MoveEngine(id string, delta int) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		from := -1
		for i, e := range list {
			if e.ID == id {
				from = i
				break
			}
		}
		to := from + delta
		if from < 0 || to < 0 || to >= len(list) {
			return list
		}
		list[from], list[to] = list[to], list[from]
		return list
	})
}

// RemoveEngine は登録を消す。
//
// **全部消すと同梱エンジン 1 つに戻る**（`config.Config.EngineList`）。
// 解析できない状態に落とし込まないため。
func (s *SettingsService) RemoveEngine(id string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		out := list[:0]
		for _, e := range list {
			if e.ID != id {
				out = append(out, e)
			}
		}
		return out
	})
}

// trainingSettings は設定ファイルの値を、画面に出す形(既定値を解決した接続先つき)にする。
func trainingSettings(c config.TrainingConfig) TrainingSettings {
	u := c.URL
	if u == "" {
		u = training.DefaultURL
	}
	target, err := training.ParseURL(c.URL)
	if err != nil {
		target = "" // 組み立てられない設定。画面側で「宛先が不正」と出す
	}
	return TrainingSettings{
		Enabled: c.Enabled,
		URL:     u,
		Token:   c.Token,
		Target:  target,
	}
}

// trainingConfig は今の接続設定を返す(TrainingService が使う)。
func (s *SettingsService) trainingConfig() config.TrainingConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Training
}

// SetTraining は「訂正盤面を suteme に登録する」の設定を保存する。
//
// **接続の確認はしない。** 設定を保存する操作と、相手が受け付けているかを見る操作
// (TrainingService.Status)は別。書けないサーバでも設定は保存できたほうがよい
// (先に設定を入れてから suteme を起動する、という順序が普通にある)。
func (s *SettingsService) SetTraining(enabled bool, rawURL string, token string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := config.TrainingConfig{
		Enabled: enabled,
		URL:     strings.TrimSpace(rawURL),
		Token:   strings.TrimSpace(token),
	}
	// ⚠️ **組み立てられない URL は保存しない**(保存すると、送るたびに失敗する設定が残る)。
	target, err := training.ParseURL(next.URL)
	if err != nil {
		return s.settings(), err
	}
	// 既定値そのものは書き残さない(既定が変わったときに追従できるように)。
	if target == training.DefaultURL {
		next.URL = ""
	}

	return s.save(func(cfg *config.Config) { cfg.Training = next })
}

// ponanzaConstant は評価値 → 勝率の変換に使う定数を返す（AnalyzeService が使う）。
//
// **設定ファイルの生の値をそのまま返す**（0 = 未設定）。既定値の解決は
// `analyze.PonanzaConstantOr` の 1 か所で行うので、ここでは倒さない。
func (s *SettingsService) ponanzaConstant() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.PonanzaConstant
}

// SetPonanzaConstant は勝率の変換に使う定数を保存する（解析タブの勝率バー）。
//
// **0 以下なら既定に戻す**（設定ファイルからも消える）。欄を空にしたときの
// 素直な意味が「既定でよい」なので、そこでエラーにしない。
func (s *SettingsService) SetPonanzaConstant(v float64) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v < 0 {
		return s.settings(), fmt.Errorf("ポナンザ定数は正の数で指定してください: %v", v)
	}
	// **既定値そのものは書き残さない**（既定が変わったときに追従できるように。
	// training の URL と同じ扱い）。
	if v == analyze.DefaultPonanzaConstant {
		v = 0
	}
	return s.save(func(cfg *config.Config) { cfg.PonanzaConstant = v })
}

// SetAnalyzeSeconds は「考える秒数」を保存する（解析タブの選択。**0 は無制限**）。
//
// ⚠️ **0 も保存すること**（「無制限」は正当な選択）。`Config.AnalyzeSeconds` が
// ポインタなのはこのため —— 値で持って省略すると、**次の起動で既定に戻る**。
//
// ⚠️ **連続モードのチェックとは扱いが違う**（あちらは起動のたびに入で始まる
// その場かぎりの操作）。秒数は待ち時間を決める値なので、**選び直しを毎回やらせない。**
// ⚠️ **連続解析の秒数は別**（`SetBatchSeconds`。2026-10-08）。
func (s *SettingsService) SetAnalyzeSeconds(v int) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v < 0 {
		return s.settings(), fmt.Errorf("考える秒数は 0 以上で指定してください（0 は無制限）: %d", v)
	}
	return s.save(func(cfg *config.Config) { cfg.AnalyzeSeconds = &v })
}

// SetBatchSeconds は連続解析の 1 手の秒数を保存する（連続解析を押したときのダイアログで選んだ値）。
//
// ⚠️ **0 以下は受け付けない**（無制限では 1 手目で考え続けて次へ進めない）。
// ⚠️ **「考える秒数」は動かさない**（あちらは 1 局面を見続けるための値。2026-10-08 に分けた）。
func (s *SettingsService) SetBatchSeconds(v int) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v <= 0 {
		return s.settings(), fmt.Errorf("連続解析の秒数は 1 以上で指定してください: %d", v)
	}
	return s.save(func(cfg *config.Config) { cfg.BatchSeconds = v })
}

// SetPlaySeconds はエンジンと対局するときの 1 手の秒数を保存する（「エンジンと対局」のモーダルで選んだ値。2026-12-03）。
//
// ⚠️ **0 以下は受け付けない**（無制限ではエンジンが指さない）。
// ⚠️ **「考える秒数」も連続解析の秒数も動かさない**（使い道が違う）。
func (s *SettingsService) SetPlaySeconds(v int) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v <= 0 {
		return s.settings(), fmt.Errorf("対局の秒数は 1 以上で指定してください: %d", v)
	}
	return s.save(func(cfg *config.Config) { cfg.PlaySeconds = v })
}

// SetFollowFirst は「中継を追うあいだは盤の読みを優先する」を切り替えて保存し、**その場で効かせる**
// （`OnFollowFirst`。追っている最中に切り替えたら、次の読みを待たずにエンジンの優先度を変える）。
// ⚠️ **保存できたときだけ効かせること**（`SetClickThrough` と同じ）。
func (s *SettingsService) SetFollowFirst(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.save(func(cfg *config.Config) { cfg.FollowFirst = v })
	if err == nil && s.OnFollowFirst != nil {
		s.OnFollowFirst(v)
	}
	return st, err
}

// SetFollowDebug は「中継の録画とログを残す（デバッグ）」を切り替えて保存し、**その場で効かせる**
// （`OnFollowDebug`。追従のログは次の行から、録画は次に「追う」を押したときから）。
// ⚠️ **保存できたときだけ効かせること**（`SetFollowFirst` と同じ）。
func (s *SettingsService) SetFollowDebug(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.save(func(cfg *config.Config) { cfg.FollowDebug = v })
	if err == nil && s.OnFollowDebug != nil {
		s.OnFollowDebug(v)
	}
	return st, err
}

// SetLogLevel は「ログの細かさ」を切り替えて保存し、**その場で効かせる**（`OnLogLevel`。2026-10-11）。
// ⚠️ **知らない値は既定に倒す**（`config.NormalizeLogLevel`）・⚠️ **保存できたときだけ効かせること**。
func (s *SettingsService) SetLogLevel(v string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lv := config.NormalizeLogLevel(v)
	st, err := s.save(func(cfg *config.Config) { cfg.LogLevel = lv })
	if err == nil && s.OnLogLevel != nil {
		s.OnLogLevel(lv)
	}
	return st, err
}

// SetFitOnStartup は「起動時に盤面を探す」を切り替えて保存する。
func (s *SettingsService) SetFitOnStartup(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(func(cfg *config.Config) { cfg.FitOnStartup = v })
}

// SetSkipStudyResume は「起動したら前回の検討を開く」を切り替えて保存する（2026-12-06。立てると開かない）。
//
// ⚠️ **効くのは次の起動から**（今の検討はそのまま。控えも今までどおり書く）。
func (s *SettingsService) SetSkipStudyResume(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(func(cfg *config.Config) { cfg.SkipStudyResume = v })
}

// SetClickThrough は「枠の内側で後ろの画面を操作する」を切り替えて保存し、**その場で効かせる。**
//
// 起動時まで待たせないのは、これが**中継を触りたくなったその瞬間に切り替える**設定だから
// （「起動時に盤面を探す」とはそこが違う）。
//
// ⚠️ **保存できたときだけ効かせること。** 先に効かせると、保存に失敗したときに
// 「画面のチェックは外れているのに枠は素通しのまま」になる。
func (s *SettingsService) SetClickThrough(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.save(func(cfg *config.Config) { cfg.ClickThrough = v })
	if err != nil {
		return st, err
	}
	if s.OnClickThrough != nil {
		s.OnClickThrough(v)
	}
	return st, nil
}

// SetEvalGraphDetached は評価値グラフの切り離しを切り替えて保存し、**その場で効かせる。**
//
// ⚠️ **入口は 2 つある**（2026-09-08）。解析タブのスプリットバーのトグル（切り離す）と、
// **グラフ窓を閉じる操作**（戻す）。どちらもここを通るので、**どちらから切り替えても
// 設定と窓の状態が食い違わない。**
//
// ⚠️ **保存できたときだけ効かせること**（SetClickThrough と同じ）。先に効かせると、
// 保存に失敗したときに「設定はドックなのに窓は出たまま」になる。
func (s *SettingsService) SetEvalGraphDetached(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.save(func(cfg *config.Config) { cfg.EvalGraphDetached = v })
	if err != nil {
		return st, err
	}
	if s.OnEvalGraphDetached != nil {
		s.OnEvalGraphDetached(v)
	}
	return st, nil
}

// SetStudyPaneDetached は**盤の右の列**の切り離しを切り替えて保存し、**その場で効かせる。**
//
// ⚠️ **入口は 2 つある**（解析タブの縦のスプリットバーのトグルと、**その窓を閉じる操作**）。
// どちらもここを通るので、**設定と窓の状態が食い違わない。**
func (s *SettingsService) SetStudyPaneDetached(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.save(func(cfg *config.Config) { cfg.StudyPaneDetached = v })
	if err != nil {
		return st, err
	}
	if s.OnStudyPaneDetached != nil {
		s.OnStudyPaneDetached(v)
	}
	return st, nil
}

// SetMovePaneDetached は**手順の面**の切り離しを切り替えて保存し、**その場で効かせる。**
//
// ⚠️ **入口は 2 つある**（手順の見出しの行の右端のボタンと、**その窓を閉じる操作**）。
// どちらもここを通るので、**設定と窓の状態が食い違わない**（候補手の面と同じ形。
// **揃えておくこと**）。
func (s *SettingsService) SetMovePaneDetached(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.save(func(cfg *config.Config) { cfg.MovePaneDetached = v })
	if err != nil {
		return st, err
	}
	if s.OnMovePaneDetached != nil {
		s.OnMovePaneDetached(v)
	}
	return st, nil
}

// SetEvalGraphAxis は評価値グラフの縦軸を切り替えて保存する（2026-09-13）。
//
//	"eval"    … 評価値そのまま（**既定**。等間隔の目盛り）
//	"scaled"  … 折れた目盛り（±500 までで上下半分、±30000 まで畳む）
//	"winrate" … 先手の勝率
//
// ⚠️ **効かせるのは画面だけ**（窓の出し入れが無いので `On...` の呼び戻しは
// 持たない）。**記録している点は 1 つも変わらない** —— 変わるのは
// **どれを縦軸にするか**だけ。
//
// ⚠️ **知らない値は評価値に倒す**（`config.NormalizeEvalAxis`）。エラーにしない
// のは、**軸が読めないことで解析まで止める理由が無い**から（設計原則3）。
//
// ⚠️ **勝率バーを隠す設定（`SetHideWinRateBar`）を巻き添えにしないこと。**
// 帯を消したまま、グラフだけ別の軸で見るのも普通の使い方。
func (s *SettingsService) SetEvalGraphAxis(v string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	axis := config.NormalizeEvalAxis(v)
	return s.save(func(cfg *config.Config) { cfg.EvalGraphAxis = axis })
}

// SetHideWinRateBar は解析タブの勝率バー（評価値バー）の表示を切り替えて保存する。
//
// ⚠️ **効かせるのは画面だけ**（切り離しと違って窓の出し入れが無いので、
// `On...` の呼び戻しは持たない）。**解析そのものは止めない** —— 帯を出さない
// だけで、候補手も評価値も右の列には今までどおり出る。
func (s *SettingsService) SetHideWinRateBar(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(func(cfg *config.Config) { cfg.HideWinRateBar = v })
}

// SetHidePlayerNames は解析タブの対局者名の表示を切り替えて保存する。
//
// ⚠️ **勝率バーとは別の設定**（`SetHideWinRateBar`）。**片方を切り替えても
// もう片方を巻き添えにしないこと** —— 帯だけ消して名前は残す使い方も、
// 両方消して盤を大きくする使い方も、どちらも普通にある。
func (s *SettingsService) SetHidePlayerNames(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(func(cfg *config.Config) { cfg.HidePlayerNames = v })
}

// SetFlipWinRateBar は解析タブの勝率バーの左右を入れ替えて保存する（2026-10-02）。
//
// ⚠️ **効かせるのは画面だけ**（`SetHideWinRateBar` と同じ）。評価値の符号も
// 勝率の値も変わらない —— 変わるのは**どちらの端から先手を描くか**だけ。
// ⚠️ **隠す設定を巻き添えにしないこと**（帯を消したまま向きだけ変えても、
// 次に出したときにその向きで出ればよい）。
func (s *SettingsService) SetFlipWinRateBar(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(func(cfg *config.Config) { cfg.FlipWinRateBar = v })
}

// SetShowMoveComment は解析タブの手順の下のコメント欄を出し入れして保存する（2026-10-04）。
//
// ⚠️ **効かせるのは画面だけ**。コメントは欄を閉じていても手順の行には出ている。
func (s *SettingsService) SetShowMoveComment(v bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(func(cfg *config.Config) { cfg.ShowMoveComment = v })
}

// SetTheme は画面の配色を切り替えて保存する（2026-10-02）。
//
// ⚠️ **効かせるのは画面だけ**（`On...` の呼び戻しは持たない）。ほかの窓へ
// 知らせるのはフロント（`theme:changed`）—— 縦軸と同じく、Go 側が持つのは
// 「次の起動でどれで始めるか」だけ。
//
// ⚠️ **知らない値はダークに倒す**（`config.NormalizeTheme`）。エラーにしない
// のは、**配色が読めないことで他の設定の保存まで止める理由が無い**から。
func (s *SettingsService) SetTheme(v string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	theme := config.NormalizeTheme(v)
	return s.save(func(cfg *config.Config) { cfg.Theme = theme })
}

// SetSutemeSource は認識器の読み込み元を切り替えて保存し、**その場で読み直す。**
//
// ⚠️ **保存できたときだけ効かせること**（SetClickThrough と同じ）。先に効かせると、
// 保存に失敗したときに画面の選択と実際の読み込み元が食い違う。
//
// **焼き込みの無いビルドで "embed" を弾いていない。** 設定ファイルは配布ビルドと
// 開発ビルドで共用されるので、「焼き込みで使う」という意思表示は残せたほうがよい
// （実際にどの段から読むかは `recognize` の `recognizerOrder` が上の段へも回して決める）。
func (s *SettingsService) SetSutemeSource(v string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.save(func(cfg *config.Config) { cfg.SutemeSource = v })
	if err != nil {
		return st, err
	}
	if s.OnSutemeSource != nil {
		s.OnSutemeSource(st.SutemeSource)
	}
	return st, nil
}

// SetSutemeDataDir は学習データの置き場所を変えて保存し、**その場で読み直す。**
// 空にするとこの段が無くなり、配布モデル・焼き込みへ落ちる。
func (s *SettingsService) SetSutemeDataDir(dir string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir = strings.TrimSpace(dir)
	st, err := s.save(func(cfg *config.Config) { cfg.SutemeDataDir = dir })
	if err != nil {
		return st, err
	}
	if s.OnSutemeDataDir != nil {
		s.OnSutemeDataDir(dir)
	}
	return st, nil
}

// SetSutemeModelDir は配布モデルの置き場所を変えて保存し、**その場で読み直す**（2026-10-04）。
// **空にすると既定の置き場所**（`config.DefaultModelDir`）。解決は `config.Config.ModelDir`
// の 1 か所なので、ここでは空をそのまま保存する。
func (s *SettingsService) SetSutemeModelDir(dir string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir = strings.TrimSpace(dir)
	st, err := s.save(func(cfg *config.Config) { cfg.SutemeModelDir = dir })
	if err != nil {
		return st, err
	}
	if s.OnSutemeModelDir != nil {
		s.OnSutemeModelDir(dir)
	}
	return st, nil
}

// SetKifuDBPath は棋譜データベース（棚）の場所を変えて保存し、**その場で開き直す。**
//
// **空にすると既定へ戻る**（`os.UserConfigDir()/ikkyoku/kicho.db`）。
// 解決は `config.Config.KifuDB` の 1 か所なので、ここでは空をそのまま保存する。
//
// ⚠️ **保存できたときだけ効かせること**（`SetClickThrough` と同じ）。先に開き直すと、
// 保存に失敗したときに「画面のパスと実際に開いている DB が食い違う」。
//
// ⚠️ **存在チェックをしない。** SQLite は無ければ作るので、まだ無い場所を
// 先に書く順序が普通にある（エンジンのパスとはそこが違う）。
func (s *SettingsService) SetKifuDBPath(path string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path = strings.TrimSpace(path)
	st, err := s.save(func(cfg *config.Config) { cfg.KifuDBPath = path })
	if err != nil {
		return st, err
	}
	if s.OnKifuDBPath != nil {
		s.OnKifuDBPath(st.KifuDBPath)
	}
	return st, nil
}

// BrowseKifuDB は棋譜データベースのファイルを選ぶダイアログを出す。
//
// 取り消したら何もしない。**手で打たせる欄も残してある**（貼り付けと確認のため。
// エンジンのパスと同じ）。
func (s *SettingsService) BrowseKifuDB() (AppSettings, error) {
	if s.PickFile == nil {
		return s.Settings(), fmt.Errorf("ダイアログを開けません")
	}
	start := ""
	if cur, err := s.Config().KifuDB(); err == nil && cur != "" {
		start = filepath.Dir(cur)
	}
	picked, err := s.PickFile("棋譜データベース（kicho の .db）を選ぶ", start,
		"SQLite データベース", "*.db")
	if err != nil {
		return s.Settings(), fmt.Errorf("ファイルを選べませんでした: %w", err)
	}
	if picked == "" {
		return s.Settings(), nil // 取り消し。**何も変えない。**
	}
	return s.SetKifuDBPath(picked)
}

// save は設定を 1 項目書き換えて保存する共通処理。**ロックを取った状態で呼ぶこと。**
//
// **保存の前にファイルを読み直す。** 設定ファイルは手で編集する前提でもあり、
// アプリ起動中に足された項目(学習データの置き場所など)を、こちらが抱えている
// 古い内容で上書きしてしまわないようにするため。
// editConfig は設定を書き換えて保存し、**保存後の設定そのもの**を返す。
//
// `save` が返すのは設定タブの形（`AppSettings`）だが、駒フォント（`FontService`）は
// 自分の形（`FontState`）を組み立てる。**AppSettings に駒フォントの項目を
// 足していないのはそのため** —— あちらは設定タブの 1 枚岩で、
// 焼いた data URL のような「画面に出さない値」を混ぜたくない。
func (s *SettingsService) editConfig(apply func(*config.Config)) (config.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.save(apply); err != nil {
		return s.cfg, err
	}
	return s.cfg, nil
}

func (s *SettingsService) save(apply func(*config.Config)) (AppSettings, error) {
	if s.path == "" {
		// 保存先が決められない環境。今回限りの変更にする。
		apply(&s.cfg)
		return s.settings(), nil
	}
	cfg, err := config.LoadConfig(s.path)
	if err != nil {
		log.Warn("設定を読み直せませんでした。読み込み済みの内容に書きます", "error", err)
		cfg = s.cfg
	}
	apply(&cfg)
	if err := config.SaveConfig(s.path, cfg); err != nil {
		log.Error("設定を保存できませんでした", "path", s.path, "error", err)
		return s.settings(), err
	}
	s.cfg = cfg
	log.Info("設定を保存しました", "path", s.path)
	return s.settings(), nil
}
