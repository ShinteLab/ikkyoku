package config

// values.go のテストと、bool の設定の往復。2026-12-06 に config_test.go から分けた。

import (
	"os"
	"path/filepath"
	"testing"
)

// 「考える秒数」が設定ファイルに残ること（2026-08-15）。
//
// ⚠️ **一番の要点は「無制限（0）」が消えないこと。** 値で持って `omitempty` を
// 付けると、**0 を選んだ設定がファイルから消えて次の起動で既定（3 秒）に戻る**
// （しかも画面では「設定が効いていない」としか分からない）。だからポインタ。
func TestConfigAnalyzeSecondsRoundTrip(t *testing.T) {
	dir := t.TempDir()

	for _, tt := range []struct {
		name string
		set  *int
		want int
	}{
		{"未設定なら既定", nil, DefaultAnalyzeSeconds},
		{"選んだ秒数が残る", ptr(7), 7},
		{"無制限(0)も残る", ptr(0), 0},
		{"壊れた値は無制限に倒す", ptr(-5), 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, tt.name+".json")
			if err := SaveConfig(path, Config{AnalyzeSeconds: tt.set}); err != nil {
				t.Fatalf("SaveConfig() error = %v", err)
			}
			got, err := LoadConfig(path)
			if err != nil {
				t.Fatalf("LoadConfig() error = %v", err)
			}
			if n := got.ThinkSeconds(); n != tt.want {
				t.Errorf("ThinkSeconds() = %d, want %d", n, tt.want)
			}
		})
	}
}

// 連続解析の秒数（2026-10-08）。⚠️ **歯止めは 2 つ** —— **「考える秒数」と別に残ること**
// （無制限で見ている人が連続解析を押すたびに選び直さない）・**無制限（0）を返さないこと**
// （1 手目で考え続けて、連続解析が次の手へ進まない）。
func TestConfigBatchSecondsRoundTrip(t *testing.T) {
	dir := t.TempDir()

	for _, tt := range []struct {
		name    string
		analyze *int
		batch   int
		want    int
	}{
		{"選んだ秒数が残る", ptr(0), 5, 5},
		{"考える秒数とは別に残る", ptr(7), 2, 2},
		{"未選択なら考える秒数を引き継ぐ", ptr(7), 0, 7},
		{"考える秒数が無制限なら既定", ptr(0), 0, DefaultAnalyzeSeconds},
		{"どちらも未設定なら既定", nil, 0, DefaultAnalyzeSeconds},
		{"壊れた値は未選択として扱う", ptr(0), -3, DefaultAnalyzeSeconds},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, tt.name+".json")
			if err := SaveConfig(path, Config{AnalyzeSeconds: tt.analyze, BatchSeconds: tt.batch}); err != nil {
				t.Fatalf("SaveConfig() error = %v", err)
			}
			got, err := LoadConfig(path)
			if err != nil {
				t.Fatalf("LoadConfig() error = %v", err)
			}
			if n := got.BatchThinkSeconds(); n != tt.want {
				t.Errorf("BatchThinkSeconds() = %d, want %d", n, tt.want)
			}
			// 連続解析の秒数を選んでも、考える秒数（無制限を含む）は動かない。
			if tt.analyze != nil && got.ThinkSeconds() != *tt.analyze {
				t.Errorf("ThinkSeconds() = %d, want %d", got.ThinkSeconds(), *tt.analyze)
			}
		})
	}
}

// エンジンと対局するときの秒数（2026-12-03）。⚠️ **歯止めは 2 つ** —— **連続解析の秒数と別に残ること**・
// **無制限（0）を返さないこと**（エンジンが指さず、対局が進まない）。
func TestConfigPlaySecondsRoundTrip(t *testing.T) {
	dir := t.TempDir()

	for _, tt := range []struct {
		name  string
		batch int
		play  int
		want  int
	}{
		{"選んだ秒数が残る", 5, 2, 2},
		{"未選択なら連続解析の秒数を引き継ぐ", 5, 0, 5},
		{"どちらも未選択なら既定", 0, 0, DefaultAnalyzeSeconds},
		{"壊れた値は未選択として扱う", 4, -1, 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, tt.name+".json")
			if err := SaveConfig(path, Config{AnalyzeSeconds: ptr(0), BatchSeconds: tt.batch, PlaySeconds: tt.play}); err != nil {
				t.Fatalf("SaveConfig() error = %v", err)
			}
			got, err := LoadConfig(path)
			if err != nil {
				t.Fatalf("LoadConfig() error = %v", err)
			}
			if n := got.PlayThinkSeconds(); n != tt.want {
				t.Errorf("PlayThinkSeconds() = %d, want %d", n, tt.want)
			}
			// 対局の秒数を選んでも、連続解析の秒数は動かない。
			if tt.batch > 0 && got.BatchThinkSeconds() != tt.batch {
				t.Errorf("BatchThinkSeconds() = %d, want %d", got.BatchThinkSeconds(), tt.batch)
			}
		})
	}
}

func ptr(v int) *int { return &v }

// TestNormalizeEvalAxis は評価値グラフの縦軸の語彙を固定する（2026-09-13）。
//
// ⚠️ **知らない値も空も「素の評価値」に倒すこと。** 打ち間違いや将来の版で
// 書かれた値を読んだときに勝率や圧縮へ倒れると、**設定を触っていないのに
// 縦軸が変わって見える**（折れ線の形そのものが変わる）。
//
// ⚠️ **綴りはフロントの `EvalMode` と同じ**（`evalgraph.ts`）。設定に入る
// 文字列なので、片方だけ変えると保存された軸が読めずに既定へ戻る。
func TestNormalizeEvalAxis(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", EvalAxisEval},
		{EvalAxisEval, EvalAxisEval},
		{EvalAxisScaled, EvalAxisScaled},
		{EvalAxisWinRate, EvalAxisWinRate},
		{"winRate", EvalAxisEval},
		{"あるはずのない軸", EvalAxisEval},
	} {
		if got := NormalizeEvalAxis(tc.in); got != tc.want {
			t.Errorf("NormalizeEvalAxis(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestConfigEvalAxisRoundTrip は選んだ縦軸が保存されて戻ること（2026-09-13）。
//
// ⚠️ **残ること自体が要点**（切り離しや帯の設定と同じ。画面の組み方の好みなので、
// 次の起動でも同じ軸で始まってほしい）。
func TestConfigEvalAxisRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := SaveConfig(path, Config{EvalGraphAxis: EvalAxisScaled}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EvalGraphAxis != EvalAxisScaled {
		t.Errorf("EvalGraphAxis = %q, want %q", cfg.EvalGraphAxis, EvalAxisScaled)
	}
}

// TestNormalizeTheme は配色の指定の倒し方を固定する（2026-10-02）。
//
// ⚠️ **知らない値・空はダーク。** ライトを足す前の設定ファイルには項目が無いので、
// ここが崩れると**更新しただけで画面の色が変わる**。
func TestNormalizeTheme(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ThemeDark},
		{ThemeDark, ThemeDark},
		{ThemeLight, ThemeLight},
		{ThemeSystem, ThemeSystem},
		{"Light", ThemeDark},
		{"あるはずのない配色", ThemeDark},
	} {
		if got := NormalizeTheme(tc.in); got != tc.want {
			t.Errorf("NormalizeTheme(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	// 選択肢の一覧は、どれも正規化して自分自身に戻ること（画面で選べるのに
	// 保存すると別の値になる、を防ぐ）。
	for _, o := range ThemeOptions {
		if got := NormalizeTheme(o.Value); got != o.Value {
			t.Errorf("ThemeOptions の %q が NormalizeTheme で %q になる", o.Value, got)
		}
	}
}

// TestConfigThemeRoundTrip は選んだ配色が保存されて戻ること（2026-10-02）。
func TestConfigThemeRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := SaveConfig(path, Config{Theme: ThemeLight}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Theme != ThemeLight {
		t.Errorf("Theme = %q, want %q", cfg.Theme, ThemeLight)
	}
}

// 棋譜の自動更新の間隔（2026-09-26）。**画面には出さず設定ファイルで書くだけ**なので、
// 書いていない・壊れている値は既定（5 分）に倒すこと。
func TestConfigKifuFollowInterval(t *testing.T) {
	for _, tt := range []struct {
		minutes, want int
	}{
		{0, DefaultKifuFollowMinutes},
		{-3, DefaultKifuFollowMinutes},
		{1, 1},
		{10, 10},
	} {
		c := Config{KifuFollowMinutes: tt.minutes}
		if got := c.KifuFollowInterval(); got != tt.want {
			t.Errorf("KifuFollowInterval(%d) = %d, want %d", tt.minutes, got, tt.want)
		}
	}
	if DefaultKifuFollowMinutes != 5 {
		t.Errorf("既定が 5 分ではありません: %d", DefaultKifuFollowMinutes)
	}
}

// ⚠️ **「中継を追うあいだは盤の読みを優先する」は、キーが無ければ偽（解析を優先）・保存したら残ること**（2026-10-07）。
// 偽が既定なのは、解析がこのアプリの本命だから（エンジンの CPU を黙って削らない）。
func TestConfigFollowFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c.FollowFirst {
		t.Fatal("キーが無いのに盤の読みを優先する設定になっています（既定は解析を優先）")
	}
	c.FollowFirst = true
	if err := SaveConfig(path, c); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if c, err = LoadConfig(path); err != nil || !c.FollowFirst {
		t.Fatalf("保存した設定が残っていません: %+v（%v）", c.FollowFirst, err)
	}
}

// ⚠️ **「起動したら前回の検討を開く」は、キーが無ければ開く（`SkipStudyResume` が偽）・保存したら残ること**（2026-12-06）。
// 開くのが既定なのは、それまでずっと前回の続きから始まっていたから（古い設定ファイルで振る舞いを変えない）。
func TestConfigSkipStudyResume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c.SkipStudyResume {
		t.Fatal("キーが無いのに前回の検討を開かない設定になっています（既定は開く）")
	}
	c.SkipStudyResume = true
	if err := SaveConfig(path, c); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if c, err = LoadConfig(path); err != nil || !c.SkipStudyResume {
		t.Fatalf("保存した設定が残っていません: %+v（%v）", c.SkipStudyResume, err)
	}
}

// ⚠️ **「中継の録画とログを残す（デバッグ）」は、キーが無ければ偽（残さない）・保存したら残ること**（2026-10-11）。
// 偽が既定なのは、録画と追従のログは調べるための記録で、ふだん使うときに溜める理由が無いから（1 局で 200MB を超えた）。
func TestConfigFollowDebug(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c.FollowDebug {
		t.Fatal("キーが無いのに録画とログを残す設定になっています（既定は残さない）")
	}
	c.FollowDebug = true
	if err := SaveConfig(path, c); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if c, err = LoadConfig(path); err != nil || !c.FollowDebug {
		t.Fatalf("保存した設定が残っていません: %+v（%v）", c.FollowDebug, err)
	}
}

// ⚠️ **「ログの細かさ」は、キーが無ければ既定（空）・知らない値も既定に倒し・小文字でも読み・保存したら残ること**（2026-10-11）。
// 既定に倒すのは、読めない値で全体のレベルが勝手に変わって、残るはずのログが消えたり埋もれたりしないため。
func TestConfigLogLevel(t *testing.T) {
	for in, want := range map[string]string{"": "", "debug": "DEBUG", " NOTICE ": "NOTICE", "LOUD": "", "INFO+2": ""} {
		if got := NormalizeLogLevel(in); got != want {
			t.Errorf("NormalizeLogLevel(%q) = %q, want %q", in, got, want)
		}
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil || c.LogLevel != "" {
		t.Fatalf("キーが無いのに既定ではありません: %q（%v）", c.LogLevel, err)
	}
	c.LogLevel = "DEBUG"
	if err := SaveConfig(path, c); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if c, err = LoadConfig(path); err != nil || c.LogLevel != "DEBUG" {
		t.Fatalf("保存した設定が残っていません: %q（%v）", c.LogLevel, err)
	}
}
