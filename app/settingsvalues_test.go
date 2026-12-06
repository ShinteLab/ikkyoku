package app

// settingsvalues.go のテスト。2026-12-06 に settings_test.go から分けた。

import (
	"testing"

	"github.com/ShinteLab/ikkyoku/config"
)

// TestSetClickThrough は「枠の内側で後ろの画面を操作する」を固定する。
//
// ⚠️ **一番の要点は「保存されたうえで、その場で効くこと」。** これは
// 中継を触りたくなったその瞬間に切り替える設定なので、次の起動まで待たせない
// （「起動時に盤面を探す」とはそこが違う）。効かせる相手は枠の HWND を持っている
// `CaptureService` なので、間にフックが 1 本入っている。
func TestSetClickThrough(t *testing.T) {
	s := newTestSettings(t, nil)
	var got []bool
	s.OnClickThrough = func(v bool) { got = append(got, v) }

	st, err := s.SetClickThrough(true)
	if err != nil {
		t.Fatalf("SetClickThrough: %v", err)
	}
	if !st.ClickThrough {
		t.Errorf("ClickThrough = false, want true")
	}
	if len(got) != 1 || !got[0] {
		t.Errorf("フックの呼ばれ方 = %v, want [true]", got)
	}

	// **切ったことも設定ファイルに残ること**（キーが消えると、手で編集する側から
	// 存在に気づけない。FitOnStartup と同じ扱い）。
	if _, err := s.SetClickThrough(false); err != nil {
		t.Fatalf("SetClickThrough(false): %v", err)
	}
	cfg, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.ClickThrough {
		t.Errorf("保存された ClickThrough = true, want false")
	}
	if len(got) != 2 || got[1] {
		t.Errorf("フックの呼ばれ方 = %v, want [true false]", got)
	}
}

// TestSetEvalGraphDetached は評価値グラフの切り離しを固定する（2026-09-08）。
//
// ⚠️ **一番の要点は「入口が 2 つあっても食い違わないこと」。** 解析タブのトグル
// （切り離す）と**グラフ窓を閉じる操作**（戻す）の両方がここを通るので、
// **設定と窓の状態がずれない。**
//
// ⚠️ **残すこと自体も要点。** 枠の表示（残さない）とは扱いが違い、こちらは
// **画面の組み方の好み**なので、次の起動でも同じ形で始まってほしい。
func TestSetEvalGraphDetached(t *testing.T) {
	s := newTestSettings(t, nil)
	var got []bool
	s.OnEvalGraphDetached = func(v bool) { got = append(got, v) }

	st, err := s.SetEvalGraphDetached(true)
	if err != nil {
		t.Fatalf("SetEvalGraphDetached: %v", err)
	}
	if !st.EvalGraphDetached {
		t.Errorf("EvalGraphDetached = false, want true")
	}
	if len(got) != 1 || !got[0] {
		t.Errorf("フックの呼ばれ方 = %v, want [true]", got)
	}
	cfg, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.EvalGraphDetached {
		t.Error("保存されていません（次の起動でドックに戻ってしまう）")
	}

	// **戻したことも残ること**（キーが消えると、手で編集する側から存在に気づけない）。
	if _, err := s.SetEvalGraphDetached(false); err != nil {
		t.Fatalf("SetEvalGraphDetached(false): %v", err)
	}
	cfg, err = config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.EvalGraphDetached {
		t.Errorf("保存された EvalGraphDetached = true, want false")
	}
	if len(got) != 2 || got[1] {
		t.Errorf("フックの呼ばれ方 = %v, want [true false]", got)
	}
}

// TestSetStudyPaneDetached は**盤の右の列**の切り離しを固定する（2026-09-08）。
//
// ⚠️ **評価値グラフとは別の設定であること。** 片方だけ切り離す使い方が普通なので、
// **一方を切り替えたときにもう一方が巻き添えにならない**ことを見ている。
func TestSetStudyPaneDetached(t *testing.T) {
	s := newTestSettings(t, nil)
	var got []bool
	s.OnStudyPaneDetached = func(v bool) { got = append(got, v) }

	if _, err := s.SetEvalGraphDetached(true); err != nil {
		t.Fatalf("SetEvalGraphDetached: %v", err)
	}
	st, err := s.SetStudyPaneDetached(true)
	if err != nil {
		t.Fatalf("SetStudyPaneDetached: %v", err)
	}
	if !st.StudyPaneDetached || !st.EvalGraphDetached {
		t.Errorf("両方立っているはずです: study=%v graph=%v",
			st.StudyPaneDetached, st.EvalGraphDetached)
	}
	if len(got) != 1 || !got[0] {
		t.Errorf("フックの呼ばれ方 = %v, want [true]", got)
	}

	// ⚠️ **片方を戻してももう一方は残ること。**
	st, err = s.SetStudyPaneDetached(false)
	if err != nil {
		t.Fatalf("SetStudyPaneDetached(false): %v", err)
	}
	if st.StudyPaneDetached {
		t.Error("戻っていません")
	}
	if !st.EvalGraphDetached {
		t.Error("評価値グラフまで戻っています（別の設定であること）")
	}
	cfg, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.StudyPaneDetached || !cfg.EvalGraphDetached {
		t.Errorf("保存された値が違います: study=%v graph=%v",
			cfg.StudyPaneDetached, cfg.EvalGraphDetached)
	}
}

// TestSetMovePaneDetached は**手順の面**の切り離しを固定する（2026-09-12）。
//
// ⚠️ **一番の要点は「候補手とは別の設定であること」。** 2026-09-12 に右の列を
// **候補手と手順に割った**ので、片方だけ外に出す使い方が普通になった ——
// 1 つにまとめると、**手順を大きく見たいだけで候補手まで外へ飛ぶ。**
//
// ⚠️ **戻したことも残ること**（切り離しの 2 つと同じ。キーが消えると、手で
// 編集する側から存在に気づけない）。
func TestSetMovePaneDetached(t *testing.T) {
	s := newTestSettings(t, nil)
	var got []bool
	s.OnMovePaneDetached = func(v bool) { got = append(got, v) }

	// 何もしていない状態は**ドック**（両方とも右の列の中）。
	if s.Settings().MovePaneDetached {
		t.Fatal("既定で切り離されています")
	}

	if _, err := s.SetStudyPaneDetached(true); err != nil {
		t.Fatalf("SetStudyPaneDetached: %v", err)
	}
	st, err := s.SetMovePaneDetached(true)
	if err != nil {
		t.Fatalf("SetMovePaneDetached: %v", err)
	}
	if !st.MovePaneDetached || !st.StudyPaneDetached {
		t.Errorf("両方立っているはずです: moves=%v study=%v",
			st.MovePaneDetached, st.StudyPaneDetached)
	}
	if len(got) != 1 || !got[0] {
		t.Errorf("フックの呼ばれ方 = %v, want [true]", got)
	}

	// ⚠️ **片方を戻してももう一方は残ること**（候補手を巻き添えにしない）。
	st, err = s.SetMovePaneDetached(false)
	if err != nil {
		t.Fatalf("SetMovePaneDetached(false): %v", err)
	}
	if st.MovePaneDetached {
		t.Error("戻っていません")
	}
	if !st.StudyPaneDetached {
		t.Error("候補手まで戻っています（別の設定であること）")
	}
	cfg, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.MovePaneDetached || !cfg.StudyPaneDetached {
		t.Errorf("保存された値が違います: moves=%v study=%v",
			cfg.MovePaneDetached, cfg.StudyPaneDetached)
	}
	if len(got) != 2 || got[1] {
		t.Errorf("フックの呼ばれ方 = %v, want [true false]", got)
	}
}

// TestSetTheme は画面の配色を固定する（2026-10-02）。
//
// ⚠️ **一番の要点は「既定がダークであること」。** ライトを足す前の設定ファイルには
// 項目が無いので、ここが崩れると**更新しただけで画面の色が変わる。**
// ⚠️ **"system" は解決せずに返すこと**（OS の設定を読めるのはフロントだけ）。
func TestSetTheme(t *testing.T) {
	s := newTestSettings(t, nil)

	st := s.Settings()
	if st.Theme != config.ThemeDark {
		t.Errorf("既定の配色 = %q, want %q（触っていないのに色が変わります）",
			st.Theme, config.ThemeDark)
	}
	if len(st.Themes) == 0 {
		t.Error("選べる配色の一覧が空です（設定タブの選択肢が出ません）")
	}

	for _, theme := range []string{config.ThemeLight, config.ThemeSystem, config.ThemeDark} {
		st, err := s.SetTheme(theme)
		if err != nil {
			t.Fatalf("SetTheme(%q): %v", theme, err)
		}
		if st.Theme != theme {
			t.Errorf("Theme = %q, want %q", st.Theme, theme)
		}
		cfg, err := config.LoadConfig(s.path)
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		if config.NormalizeTheme(cfg.Theme) != theme {
			t.Errorf("保存された Theme = %q, want %q（次の起動で戻ってしまう）", cfg.Theme, theme)
		}
	}

	// ⚠️ **知らない値はダークに倒すこと**（エラーにしない）。
	st, err := s.SetTheme("あるはずのない配色")
	if err != nil {
		t.Fatalf("SetTheme(知らない値): %v", err)
	}
	if st.Theme != config.ThemeDark {
		t.Errorf("知らない値の配色 = %q, want %q", st.Theme, config.ThemeDark)
	}
}

// TestSetEvalGraphAxis は評価値グラフの縦軸を固定する（2026-09-13）。
//
// ⚠️ **一番の要点は「既定が素の評価値であること」。** 空や知らない値が
// 勝率や圧縮に倒れると、**設定を触っていないのに縦軸が変わって見える**
// （折れ線の形そのものが変わるので、壊れたように読める）。
//
// ⚠️ **勝率バーを隠す設定を巻き添えにしないこと**も見ている —— どちらも
// 「勝率」という語が入っているだけで、別の話（帯とグラフの縦軸）。
func TestSetEvalGraphAxis(t *testing.T) {
	s := newTestSettings(t, nil)

	if got := s.Settings().EvalGraphAxis; got != config.EvalAxisEval {
		t.Errorf("既定の縦軸 = %q, want %q（触っていないのに軸が変わります）",
			got, config.EvalAxisEval)
	}

	for _, axis := range []string{config.EvalAxisScaled, config.EvalAxisWinRate} {
		st, err := s.SetEvalGraphAxis(axis)
		if err != nil {
			t.Fatalf("SetEvalGraphAxis(%q): %v", axis, err)
		}
		if st.EvalGraphAxis != axis {
			t.Errorf("EvalGraphAxis = %q, want %q", st.EvalGraphAxis, axis)
		}
		// ⚠️ **帯の設定は動かないこと**（別の設定）。
		if st.HideWinRateBar {
			t.Error("勝率バーまで隠れました（縦軸と帯は別の設定）")
		}
		cfg, err := config.LoadConfig(s.path)
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		if cfg.EvalGraphAxis != axis {
			t.Errorf("保存された EvalGraphAxis = %q, want %q（次の起動で戻ってしまう）",
				cfg.EvalGraphAxis, axis)
		}
	}

	// ⚠️ **知らない値は評価値に倒すこと**（エラーにしない。設計原則3）。
	st, err := s.SetEvalGraphAxis("あるはずのない軸")
	if err != nil {
		t.Fatalf("SetEvalGraphAxis(知らない値): %v", err)
	}
	if st.EvalGraphAxis != config.EvalAxisEval {
		t.Errorf("知らない値の縦軸 = %q, want %q", st.EvalGraphAxis, config.EvalAxisEval)
	}
}

// TestSetHideWinRateBar は勝率バー（評価値バー）の表示を固定する（2026-09-10）。
//
// ⚠️ **一番の要点は「既定が表示であること」。** `Show...` で持つと、bool の
// ゼロ値（false）が「隠す」になり、**この項目を知らない古い設定ファイルで
// 開いたときに帯が消えたまま始まる。**
//
// ⚠️ **残すこと自体も要点**（切り離しと同じ。画面の組み方の好みなので、
// 次の起動でも同じ形で始まってほしい）。
func TestSetHideWinRateBar(t *testing.T) {
	s := newTestSettings(t, nil)

	// 何もしていない状態は**表示**。
	if s.Settings().HideWinRateBar {
		t.Error("既定が「隠す」になっています（設定を触っていないのに帯が出ません）")
	}

	st, err := s.SetHideWinRateBar(true)
	if err != nil {
		t.Fatalf("SetHideWinRateBar: %v", err)
	}
	if !st.HideWinRateBar {
		t.Errorf("HideWinRateBar = false, want true")
	}
	cfg, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.HideWinRateBar {
		t.Error("保存されていません（次の起動で帯が戻ってしまう）")
	}

	// 戻せること（**帯を消したまま戻せないと詰む**）。
	st, err = s.SetHideWinRateBar(false)
	if err != nil {
		t.Fatalf("SetHideWinRateBar(false): %v", err)
	}
	if st.HideWinRateBar {
		t.Error("戻っていません")
	}
	cfg, err = config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.HideWinRateBar {
		t.Errorf("保存された HideWinRateBar = true, want false")
	}
}

// TestSetHidePlayerNames は対局者名の表示を固定する（2026-09-10）。
//
// ⚠️ **一番の要点は「勝率バーとは別の設定であること」。** 帯だけ消して名前は
// 残す使い方も、両方消して盤を大きくする使い方も普通にあるので、
// **片方を切り替えたときにもう片方を巻き添えにしない。**
func TestSetHidePlayerNames(t *testing.T) {
	s := newTestSettings(t, nil)

	if s.Settings().HidePlayerNames {
		t.Error("既定が「隠す」になっています（設定を触っていないのに名前が出ません）")
	}

	if _, err := s.SetHideWinRateBar(true); err != nil {
		t.Fatalf("SetHideWinRateBar: %v", err)
	}
	st, err := s.SetHidePlayerNames(true)
	if err != nil {
		t.Fatalf("SetHidePlayerNames: %v", err)
	}
	if !st.HidePlayerNames || !st.HideWinRateBar {
		t.Errorf("両方立っているはずです: names=%v bar=%v",
			st.HidePlayerNames, st.HideWinRateBar)
	}

	// ⚠️ **片方を戻してももう一方は残ること。**
	st, err = s.SetHidePlayerNames(false)
	if err != nil {
		t.Fatalf("SetHidePlayerNames(false): %v", err)
	}
	if st.HidePlayerNames {
		t.Error("戻っていません")
	}
	if !st.HideWinRateBar {
		t.Error("勝率バーまで戻っています（別の設定であること）")
	}
	cfg, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.HidePlayerNames || !cfg.HideWinRateBar {
		t.Errorf("保存された値が違います: names=%v bar=%v",
			cfg.HidePlayerNames, cfg.HideWinRateBar)
	}
}

// TestSetFlipWinRateBar は勝率バーの左右の入れ替えを固定する（2026-10-02）。
//
// ⚠️ **一番の要点は「既定が入れ替えていないこと」。** この項目を知らない古い
// 設定ファイルで開いたときに、帯の向きが勝手に変わって始まらないこと。
// ⚠️ **隠す設定とは別の設定であること**（帯を消したまま向きだけ変える使い方がある）。
func TestSetFlipWinRateBar(t *testing.T) {
	s := newTestSettings(t, nil)

	if s.Settings().FlipWinRateBar {
		t.Error("既定が「入れ替え」になっています（触っていないのに先手が左に出ます）")
	}

	if _, err := s.SetHideWinRateBar(true); err != nil {
		t.Fatalf("SetHideWinRateBar: %v", err)
	}
	st, err := s.SetFlipWinRateBar(true)
	if err != nil {
		t.Fatalf("SetFlipWinRateBar: %v", err)
	}
	if !st.FlipWinRateBar || !st.HideWinRateBar {
		t.Errorf("両方立っているはずです: flip=%v hide=%v", st.FlipWinRateBar, st.HideWinRateBar)
	}
	cfg, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.FlipWinRateBar {
		t.Error("保存されていません（次の起動で向きが戻ってしまう）")
	}

	// 戻せること。⚠️ **隠す設定は残ること。**
	st, err = s.SetFlipWinRateBar(false)
	if err != nil {
		t.Fatalf("SetFlipWinRateBar(false): %v", err)
	}
	if st.FlipWinRateBar {
		t.Error("戻っていません")
	}
	if !st.HideWinRateBar {
		t.Error("隠す設定まで戻っています（別の設定であること）")
	}
	cfg, err = config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.FlipWinRateBar || !cfg.HideWinRateBar {
		t.Errorf("保存された値が違います: flip=%v hide=%v", cfg.FlipWinRateBar, cfg.HideWinRateBar)
	}
}

// TestSetShowMoveComment は手順の下のコメント欄の出し入れを固定する（2026-10-04）。
//
// ⚠️ **一番の要点は「既定が出さないこと」。** この項目を知らない古い設定ファイルで
// 開いたときに、手順の列が勝手に短くなって始まらないこと。
func TestSetShowMoveComment(t *testing.T) {
	s := newTestSettings(t, nil)

	if s.Settings().ShowMoveComment {
		t.Error("既定が「出す」になっています（触っていないのに手順が短くなります）")
	}
	st, err := s.SetShowMoveComment(true)
	if err != nil {
		t.Fatalf("SetShowMoveComment: %v", err)
	}
	if !st.ShowMoveComment {
		t.Error("立っていません")
	}
	cfg, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.ShowMoveComment {
		t.Error("保存されていません（次の起動で欄が閉じてしまう）")
	}
	if st, err = s.SetShowMoveComment(false); err != nil || st.ShowMoveComment {
		t.Errorf("戻っていません: %v / %v", st.ShowMoveComment, err)
	}
}
