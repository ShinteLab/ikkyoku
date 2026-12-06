package app

// settingsengines.go のテスト。2026-12-06 に settings_test.go から分けた。

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ShinteLab/ikkyoku/config"
)

// TestMoveEngine は**エンジンの並べ替え**を固定する。
//
// 並び順は表示の順序そのもの（解析タブのエンジンごとの結果・評価値グラフの折れ線・
// 勝率バーが最初に出すエンジン）なので、**動かした結果が保存されること**と、
// ⚠️ **端で回り込まないこと**（一番上を上げたら一番下へ飛ぶ、では驚く）を見る。
func TestMoveEngine(t *testing.T) {
	list := []config.EngineEntry{
		{ID: "a", Enabled: true},
		{ID: "b", Enabled: false},
		{ID: "c", Enabled: true},
	}

	t.Run("下へ動かす", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		got, err := s.MoveEngine("a", 1)
		if err != nil {
			t.Fatalf("MoveEngine: %v", err)
		}
		want := []string{"b", "a", "c"}
		if ids := engineIDs(got); !equalStrings(ids, want) {
			t.Errorf("並び = %v, want %v", ids, want)
		}
		// 保存されていること（読み直しても同じ順であること）。
		cfg, err := config.LoadConfig(s.path)
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		if len(cfg.Engines) != 3 || cfg.Engines[0].ID != "b" || cfg.Engines[1].ID != "a" {
			t.Errorf("保存された並び = %v", cfg.Engines)
		}
	})

	t.Run("上へ動かす", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		got, _ := s.MoveEngine("c", -1)
		want := []string{"a", "c", "b"}
		if ids := engineIDs(got); !equalStrings(ids, want) {
			t.Errorf("並び = %v, want %v", ids, want)
		}
	})

	// ⚠️ **端では動かない。回り込ませない。**
	t.Run("端では動かない", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		got, _ := s.MoveEngine("a", -1)
		want := []string{"a", "b", "c"}
		if ids := engineIDs(got); !equalStrings(ids, want) {
			t.Errorf("先頭を上へ: 並び = %v, want %v", ids, want)
		}
		got, _ = s.MoveEngine("c", 1)
		if ids := engineIDs(got); !equalStrings(ids, want) {
			t.Errorf("末尾を下へ: 並び = %v, want %v", ids, want)
		}
	})

	// ⚠️ **「解析に使う」を外した登録も数に入れる。** 走るものだけを詰めて数えると、
	// チェックを外した瞬間に見えている順番と食い違う。
	t.Run("解析に使わない登録も飛ばさない", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		got, _ := s.MoveEngine("c", -1) // b（無効）と入れ替わる
		want := []string{"a", "c", "b"}
		if ids := engineIDs(got); !equalStrings(ids, want) {
			t.Errorf("並び = %v, want %v", ids, want)
		}
	})

	t.Run("知らない ID では何も変えない", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		got, _ := s.MoveEngine("zzz", 1)
		want := []string{"a", "b", "c"}
		if ids := engineIDs(got); !equalStrings(ids, want) {
			t.Errorf("並び = %v, want %v", ids, want)
		}
	})
}

// TestSetEngineColor は**エンジンの色**を固定する（2026-08-14）。
//
// 色は**エンジンの登録に紐づく**（並び順ではない）。複数のエンジンを並べて読むのが
// この一覧の目的なので、**どの線がどのエンジンか**は見た目で覚えるもの。
// ⚠️ **並べ替えたり 1 つ外したりして色が入れ替わると、前に見ていた線と同じ色が
// 別のエンジンを指す**ことになるので、そこを見ている。
func TestSetEngineColor(t *testing.T) {
	list := []config.EngineEntry{
		{ID: "a", Enabled: true},
		{ID: "b", Enabled: true},
	}

	t.Run("色が保存され、返る設定にも入る", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		got, err := s.SetEngineColor("b", "#FF8FA3") // 大文字でも受ける
		if err != nil {
			t.Fatalf("SetEngineColor: %v", err)
		}
		if got.Engines[1].Color != "#ff8fa3" {
			t.Errorf("色 = %q, want #ff8fa3", got.Engines[1].Color)
		}
		cfg, err := config.LoadConfig(s.path)
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		if cfg.Engines[1].Color != "#ff8fa3" {
			t.Errorf("保存された色 = %q", cfg.Engines[1].Color)
		}
	})

	// ⚠️ **未設定なら登録順の既定色**（解決するのは Go 側。フロントに書かない）。
	t.Run("未設定は登録順の既定色", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		got := s.Settings()
		for i, e := range got.Engines {
			if want := config.DefaultEngineColor(i); e.Color != want {
				t.Errorf("engines[%d].Color = %q, want %q", i, e.Color, want)
			}
		}
	})

	// ⚠️ **並べ替えても、色を付けたエンジンの色は動かない。**
	t.Run("並べ替えても色は付いてくる", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		if _, err := s.SetEngineColor("a", "#6fd3c7"); err != nil {
			t.Fatalf("SetEngineColor: %v", err)
		}
		got, err := s.MoveEngine("a", 1)
		if err != nil {
			t.Fatalf("MoveEngine: %v", err)
		}
		if got.Engines[1].ID != "a" || got.Engines[1].Color != "#6fd3c7" {
			t.Errorf("並べ替え後 = %+v", got.Engines[1])
		}
	})

	t.Run("空にすると既定へ戻る", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		if _, err := s.SetEngineColor("a", "#6fd3c7"); err != nil {
			t.Fatalf("SetEngineColor: %v", err)
		}
		got, err := s.SetEngineColor("a", "")
		if err != nil {
			t.Fatalf("SetEngineColor(空): %v", err)
		}
		if want := config.DefaultEngineColor(0); got.Engines[0].Color != want {
			t.Errorf("色 = %q, want %q（既定）", got.Engines[0].Color, want)
		}
	})

	// 壊れた値は断る。**そのとき今の設定は変えない**（画面が食い違ったままにならない）。
	t.Run("色の形が違えば断る", func(t *testing.T) {
		s := newTestSettings(t, append([]config.EngineEntry(nil), list...))
		got, err := s.SetEngineColor("a", "赤")
		if err == nil {
			t.Fatal("エラーになるべき")
		}
		if want := config.DefaultEngineColor(0); got.Engines[0].Color != want {
			t.Errorf("断ったのに色が変わった: %q", got.Engines[0].Color)
		}
	})
}

// TestSetEnginePathDropsOptionSpecs は**実行ファイルを差し替えたら宣言を捨てる**
// ことを固定する。
//
// 別のエンジンの宣言をそのまま出すと、**違うエンジンの入力欄**を出すことになる。
// ⚠️ **値のほうは捨てない**（置き場所を移しただけのことがあり、人が書いた値を
// 黙って消さない）。
func TestSetEnginePathDropsOptionSpecs(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "other.exe")
	if err := os.WriteFile(other, []byte("dummy"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	s := newTestSettings(t, engineWithSpecs())
	if _, err := s.SetEngineOption("a", "USI_Hash", "1024"); err != nil {
		t.Fatalf("SetEngineOption: %v", err)
	}
	got, err := s.SetEnginePath("a", other)
	if err != nil {
		t.Fatalf("SetEnginePath: %v", err)
	}
	if got.Engines[0].OptionsKnown {
		t.Error("実行ファイルを差し替えたのに、前のエンジンの宣言が残っている")
	}
	o, ok := optionOf(got, 0, "USI_Hash")
	if !ok || o.Value != "1024" || o.Known {
		t.Errorf("USI_Hash = %+v, want 値は残り、宣言に無い扱い", o)
	}
}

// ⚠️ **エンジンが名乗った名前は設定ファイルに残すこと。**
//
// 名乗りは**繋がないと分からない**ので、メモリだけで持つとアプリを閉じた時点で
// 消え、次の起動では設定タブも解析タブも exe のファイル名に戻る。
//
// ⚠️ **人が付けた名前は上書きしない**（同じ exe を option 違いで 2 つ登録すると
// 名乗りは同じになるので、潰すと見分けが付かなくなる）。
func TestRememberEngineName(t *testing.T) {
	exe := testEnginePath(t)
	s := newTestSettings(t, []config.EngineEntry{
		{ID: "engine-1", Path: exe, Enabled: true},
		{ID: "engine-2", Path: exe, Name: "水匠5(D12)", Enabled: true},
	})

	s.rememberEngineName("engine-1", "Suisho5")
	s.rememberEngineName("engine-2", "Suisho5")

	e1, _ := s.engineEntry("engine-1")
	if e1.EngineName != "Suisho5" || e1.DisplayName() != "Suisho5" {
		t.Errorf("名乗りが既定の表示名になっていません: %+v / %q", e1, e1.DisplayName())
	}
	e2, _ := s.engineEntry("engine-2")
	if e2.DisplayName() != "水匠5(D12)" {
		t.Errorf("人が付けた名前を上書きしています: %q", e2.DisplayName())
	}

	// ⚠️ **ファイルに残ること**（メモリだけでは次の起動で消える）。
	reloaded, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if reloaded.EngineList()[0].EngineName != "Suisho5" {
		t.Errorf("設定ファイルに残っていません: %+v", reloaded.EngineList()[0])
	}

	// ⚠️ **変わっていなければ書かないこと。** 解析が終わるたびに呼ばれるので、
	// 素通しにすると**1 手ごとに設定ファイルを書く**（連続解析では手数ぶん）。
	// ファイルに目印を入れて、同じ名前で呼んでも残ることで確かめる。
	marked := reloaded
	marked.SutemeDataDir = "書き換えられたら消える目印"
	if err := config.SaveConfig(s.path, marked); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	s.rememberEngineName("engine-1", "Suisho5")
	after, err := config.LoadConfig(s.path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if after.SutemeDataDir != marked.SutemeDataDir {
		t.Error("同じ名前なのに設定ファイルを書き直しています")
	}
}

// ⚠️ **実行ファイルを差し替えたら名乗りは捨てること**（別のエンジンの名乗りなので、
// 残すと違うエンジンの名前を出す）。**人が付けた名前は捨てない。**
func TestSetEnginePathDropsReportedName(t *testing.T) {
	s := newTestSettings(t, []config.EngineEntry{
		{ID: "engine-1", Path: testEnginePath(t), Name: "手で付けた", EngineName: "Suisho5", Enabled: true},
	})

	other := filepath.Join(t.TempDir(), "Nagisa.exe")
	if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetEnginePath("engine-1", other); err != nil {
		t.Fatalf("SetEnginePath: %v", err)
	}
	e, _ := s.engineEntry("engine-1")
	if e.EngineName != "" {
		t.Errorf("前のエンジンの名乗りが残っています: %q", e.EngineName)
	}
	if e.Name != "手で付けた" {
		t.Errorf("人が付けた名前まで捨てています: %q", e.Name)
	}
}
