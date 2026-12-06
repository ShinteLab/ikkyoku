package app

// 値 1 つを書き換えるだけの設定（秒数・追従・ログ・窓・帯・テーマなど）。
// 2026-12-06 に settings.go から分けた。どれも settings.go の `save` を通る。

import (
	"fmt"

	"github.com/ShinteLab/ikkyoku/analyze"
	"github.com/ShinteLab/ikkyoku/config"
)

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
