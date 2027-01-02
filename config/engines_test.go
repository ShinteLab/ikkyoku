package config

// engines.go のテスト。2026-12-06 に config_test.go から分けた。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// エンジンの設定が往復すること。**設定ファイルは手で編集する前提**でもあるので、
// 書いたものがそのまま読めることを固定しておく。
func TestConfigEngineRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	want := Config{Engines: []EngineEntry{
		{ID: "engine-1", Name: "やねうら王", Path: filepath.Join(dir, "engine.exe"),
			Options: map[string]string{"USI_Hash": "1024", "Threads": "4"}, Enabled: true},
		// **外した登録も残ること。** 入れ替えて比べる作業では戻すことが多い。
		{ID: "engine-2", Path: filepath.Join(dir, "other.exe")},
	}}
	if err := SaveConfig(path, want); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if !reflect.DeepEqual(got.Engines, want.Engines) {
		t.Errorf("Engines = %+v, want %+v", got.Engines, want.Engines)
	}
	if en := got.EnabledEngines(); len(en) != 1 || en[0].ID != "engine-1" {
		t.Errorf("EnabledEngines() = %+v, want engine-1 だけ", en)
	}
}

// エンジンが宣言した option（`optionSpecs`）が設定ファイルに残ること。
//
// **控えておかないと、設定タブを開くたびにエンジンを起こす**ことになる
// （NNUE の読み込みで数秒かかるものがある）。⚠️ **値（`options`）とは別物**なので、
// 両方が往復することを見ている。
func TestConfigEngineOptionSpecsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	want := Config{Engines: []EngineEntry{{
		ID: "engine-1", Path: filepath.Join(dir, "engine.exe"), Enabled: true,
		Options: map[string]string{"USI_Hash": "1024"},
		OptionSpecs: []EngineOption{
			{Name: "USI_Hash", Type: "spin", Default: "256", Min: 1, Max: 33554432, HasMin: true, HasMax: true},
			{Name: "USI_Ponder", Type: "check", Default: "false"},
			{Name: "EvalDir", Type: "string", Default: "eval"},
			{Name: "BookMoves", Type: "combo", Default: "no_book", Vars: []string{"no_book", "standard_book"}},
			{Name: "Clear Hash", Type: "button"},
		},
	}}}
	if err := SaveConfig(path, want); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if !reflect.DeepEqual(got.Engines, want.Engines) {
		t.Fatalf("Engines = %+v, want %+v", got.Engines, want.Engines)
	}

	e := got.Engines[0]
	// 設定してある値はその値、していない値は**宣言された既定値**。
	// ⚠️ **「空なら既定」を呼び出し側に書かせないための解決**なので、両方見る。
	spec, ok := e.OptionSpec("USI_Hash")
	if !ok {
		t.Fatal("OptionSpec(USI_Hash) が引けない")
	}
	if v, custom := e.OptionValue(spec); v != "1024" || !custom {
		t.Errorf("OptionValue(USI_Hash) = %q, %v, want \"1024\", true", v, custom)
	}
	spec, _ = e.OptionSpec("EvalDir")
	if v, custom := e.OptionValue(spec); v != "eval" || custom {
		t.Errorf("OptionValue(EvalDir) = %q, %v, want 既定の \"eval\", false", v, custom)
	}
	if _, ok := e.OptionSpec("NoSuchOption"); ok {
		t.Error("宣言に無い名前が引けてしまった")
	}
	// button は「押すだけ」。値を持つ項目と混ぜないための印。
	if spec, _ := e.OptionSpec("Clear Hash"); !spec.IsButton() {
		t.Error("Clear Hash が button と判定されない")
	}
}

// 登録が 1 つも無いときは**同梱エンジン 1 つ**として振る舞うこと。
// 設定ファイルを作っていない状態でも解析できる、という既定の挙動。
func TestEngineListDefaultsToBuiltin(t *testing.T) {
	got := Config{}.EngineList()
	if len(got) != 1 || got[0].Path != "" || !got[0].Enabled {
		t.Fatalf("EngineList() = %+v, want 同梱エンジン 1 つ（有効）", got)
	}
	if name := got[0].DisplayName(); name != BuiltinEngineName {
		t.Errorf("DisplayName() = %q, want %q", name, BuiltinEngineName)
	}
	if len(Config{}.EnabledEngines()) != 1 {
		t.Errorf("EnabledEngines() が空。既定で同梱エンジンが使えなくなっている")
	}
}

// **対局の相手は「解析に使う」を外していても、対局しているあいだだけ加わる**（2027-01-02）。
//
// ⚠️ 歯止めは —— **対局していなければ出ないこと**（普段は出したくないから外してある）・
// **両方に当たっても 2 回並ばないこと**（1 つの接続で 2 つ探索することになる）・**登録順のままなこと**。
func TestEnginesWithPlayEngine(t *testing.T) {
	c := Config{Engines: []EngineEntry{
		{ID: DefaultEngineID, Enabled: false},
		{ID: "a", Path: "a.exe", Enabled: true},
		{ID: "b", Path: "b.exe", Enabled: false},
	}}
	for _, tc := range []struct {
		playID string
		want   []string
	}{
		{"", []string{"a"}},
		{DefaultEngineID, []string{DefaultEngineID, "a"}},
		{"a", []string{"a"}},
		{"b", []string{"a", "b"}},
		{"removed", []string{"a"}},
	} {
		var got []string
		for _, e := range c.EnginesWith(tc.playID) {
			got = append(got, e.ID)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("EnginesWith(%q) = %v, want %v", tc.playID, got, tc.want)
		}
	}
	// 「解析に使う」が 1 つも無くても、対局の相手だけで走る。
	only := Config{Engines: []EngineEntry{{ID: "a", Enabled: false}}}
	if got := only.EnginesWith("a"); len(got) != 1 {
		t.Errorf("対局の相手だけでは走らない: %+v", got)
	}
}

// **「無効」はどこでも使わない**（2027-01-02）。⚠️ 歯止めは —— **「解析に使う」「詰み」が入っていても・
// 対局の相手に指定しても出ないこと**・**保存しても元のチェックが残ること**（戻したときに元の使い方へ戻る）。
func TestDisabledEngineIsNeverUsed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := SaveConfig(path, Config{Engines: []EngineEntry{
		{ID: "off", Path: "off.exe", Enabled: true, Mate: true, Disabled: true},
		{ID: "mate", Path: "mate.exe", Mate: true},
	}}); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got := c.EnabledEngines(); len(got) != 0 {
		t.Errorf("無効なのに解析に使う: %+v", got)
	}
	if got := c.EnginesWith("off"); len(got) != 0 {
		t.Errorf("無効なのに対局の相手になる: %+v", got)
	}
	if got, ok := c.MateEngine(); !ok || got.ID != "mate" {
		t.Errorf("MateEngine() = %+v (ok=%v), want 無効を飛ばして mate", got, ok)
	}
	if e := c.EngineList()[0]; !e.Disabled || !e.Enabled || !e.Mate {
		t.Errorf("元のチェックが残らない: %+v", e)
	}
}

// 旧形式（engine.path / engine.options）が読み込み時に engines へ移ること。
//
// **移行を落とすと、設定してあった外部エンジンが黙って同梱に戻る**（画面には
// 何も出ない）ので、ここで固定しておく。
func TestLoadConfigMigratesLegacyEngine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	legacy := `{"engine":{"path":"C:/shogi/YaneuraOu.exe","options":{"Threads":"4"}}}`
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.Engine != nil {
		t.Errorf("Engine = %+v, want nil（移したら旧欄は捨てる）", got.Engine)
	}
	if len(got.Engines) != 1 {
		t.Fatalf("Engines = %+v, want 1 件", got.Engines)
	}
	e := got.Engines[0]
	if e.Path != "C:/shogi/YaneuraOu.exe" || e.Options["Threads"] != "4" || !e.Enabled || e.ID == "" {
		t.Errorf("Engines[0] = %+v, want 旧設定をそのまま引き継いだ有効なエントリ", e)
	}

	// 保存し直したら、ファイルからも旧欄が消えること。
	if err := SaveConfig(path, got); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if strings.Contains(string(b), `"engine"`) {
		t.Errorf("保存後も旧欄が残っている: %s", b)
	}
}

// engines が既にあれば旧欄は無視すること（手で両方書いたときは新しいほうが正）。
func TestLoadConfigPrefersEngines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	both := `{"engine":{"path":"old.exe"},"engines":[{"id":"engine-1","path":"new.exe","enabled":true}]}`
	if err := os.WriteFile(path, []byte(both), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if len(got.Engines) != 1 || got.Engines[0].Path != "new.exe" {
		t.Errorf("Engines = %+v, want new.exe だけ", got.Engines)
	}
}

// エンジンの ID を**発行する**こと（2026-09-16）。
//
// ⚠️ **空いた番号を使い回さないこと**がここの要点。以前は空きを順に探していたので
// **`engine-2` を消して別のエンジンを足すとまた `engine-2`** になった。
// **検討の控えが評価値をこの ID で指す**ようになったので、使い回すと
// **前のエンジンの評価値が別のエンジンのものとして読まれる**（画面を見ても
// 気づけない壊れ方）。
func TestNextEngineID(t *testing.T) {
	engines := []EngineEntry{{ID: "engine-1"}, {ID: "engine-3"}}
	got := NextEngineID(engines)
	// ⚠️ **空いている "engine-2" を拾わないこと。**
	if got == "engine-2" {
		t.Fatalf("空いた番号を使い回しています: %q", got)
	}
	for _, e := range engines {
		if got == e.ID {
			t.Fatalf("既存とぶつかっています: %q", got)
		}
	}
	// 続けて発行しても重ならないこと。
	seen := map[string]bool{got: true}
	for i := 0; i < 50; i++ {
		id := NextEngineID(engines)
		if seen[id] {
			t.Fatalf("同じ ID を 2 回発行しています: %q", id)
		}
		seen[id] = true
	}
}

// TestEngineDisplayColor は**折れ線の色の既定の解決**を固定する（2026-08-14）。
//
// ⚠️ **「空なら登録順の既定色」を呼び出し側に書かせない**（DisplayName と同じ）。
// 2 か所に持つと、画面から選べる色と既定で付く色が食い違う。
func TestEngineDisplayColor(t *testing.T) {
	if got := (EngineEntry{Color: "#123456"}).DisplayColor(3); got != "#123456" {
		t.Errorf("指定した色 = %q, want #123456", got)
	}
	if got := (EngineEntry{}).DisplayColor(1); got != EngineColors[1].Value {
		t.Errorf("既定色 = %q, want %q", got, EngineColors[1].Value)
	}
	// 一覧を超えたら回す（登録の数に上限は無い）。
	n := len(EngineColors)
	if got := (EngineEntry{}).DisplayColor(n); got != EngineColors[0].Value {
		t.Errorf("%d 番目の既定色 = %q, want %q", n, got, EngineColors[0].Value)
	}
}

// ⚠️ **表示名の優先順位** —— 人が付けた名前 → エンジンが名乗った名前 →
// exe のファイル名 → 「同梱エンジン」。
//
// 名乗りを既定にしてあるのは、`YaneuraOu_NNUE-tournament-clang++-avx2.exe` より
// エンジン自身の名乗りのほうが読めるから。⚠️ **人が付けた名前より前に出さないこと**
// —— 同じ exe を option 違いで 2 つ登録すると名乗りは同じになるので、
// **見分けが付くのは人が付けた名前だけ**。
func TestEngineDisplayNamePrefersReportedNameOverExe(t *testing.T) {
	exe := filepath.Join("D:", "ShogiEngine", "YaneuraOu_NNUE-tournament.exe")

	for _, tc := range []struct {
		label string
		e     EngineEntry
		want  string
	}{
		{"人が付けた名前が最優先",
			EngineEntry{Name: "水匠5(D12)", EngineName: "Suisho5", Path: exe}, "水匠5(D12)"},
		{"付けていなければ名乗り",
			EngineEntry{EngineName: "Suisho5", Path: exe}, "Suisho5"},
		{"名乗りも無ければファイル名",
			EngineEntry{Path: exe}, "YaneuraOu_NNUE-tournament.exe"},
		{"同梱は名乗りがあればそちら",
			EngineEntry{EngineName: "ikkyoku (engine 同梱)"}, "ikkyoku (engine 同梱)"},
		{"同梱で名乗りが無ければ既定の文言",
			EngineEntry{}, BuiltinEngineName},
	} {
		if got := tc.e.DisplayName(); got != tc.want {
			t.Errorf("%s: DisplayName = %q, want %q", tc.label, got, tc.want)
		}
	}
}

// 名乗りは設定ファイルに残る（繋がないと分からないので、消えると二度と出てこない）。
func TestEngineNameRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := Config{Engines: []EngineEntry{
		{ID: "engine-1", Path: "D:/e.exe", EngineName: "Suisho5", Enabled: true},
	}}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got.EngineList()[0].EngineName != "Suisho5" {
		t.Fatalf("名乗りが残っていません: %+v", got.EngineList()[0])
	}
}
