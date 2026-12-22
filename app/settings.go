package app

import (
	"os"
	"sync"
	"time"

	"github.com/ShinteLab/ikkyoku/analyze"
	"github.com/ShinteLab/ikkyoku/config"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/recognize"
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
	// 配るビルドでなければ `0.2.4+DEV`・`0.2.4+Local` の形で来る。空なら出さない。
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

// SettingsService は設定ファイル(config.json)の読み書きを Wails にバインドする Service。
//
// CaptureService と分けてあるのは、あちらが「撮る」ことの責務だから。設定は
// 起動時にも読むので、**main() が最初に作って、読み込み済みの Config を配る**役でもある。
type SettingsService struct {
	// AppVersion はアプリの版（設定タブの隅に出す。2026-10-05）。**`_cmd/ikkyoku` が差し込む** ——
	// 版は exe に焼き込まれていて、配るビルドかどうかの印もビルドのときに埋め込むので、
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
