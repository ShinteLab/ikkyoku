package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ShinteLab/ikkyoku/config"
)

// newTestSettings は保存先を一時ディレクトリに向けた SettingsService を作る。
//
// **NewSettingsService は使えない**（あちらは os.UserConfigDir を見るので、
// テストが本物の設定ファイルを書き換えてしまう）。
//
// ⚠️ **ファイルにも書いておくこと。** `save` は**保存の前にファイルを読み直す**ので、
// メモリ上の cfg だけ用意しても書き換えの土台にならない（登録が空とみなされ、
// 同梱エンジン 1 件に実体化される）。
func newTestSettings(t *testing.T, engines []config.EngineEntry) *SettingsService {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{Engines: engines}
	if err := config.SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	return &SettingsService{
		path: path,
		cfg:  cfg,
	}
}

func engineIDs(s AppSettings) []string {
	ids := make([]string, 0, len(s.Engines))
	for _, e := range s.Engines {
		ids = append(ids, e.ID)
	}
	return ids
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// testEnginePath は存在する実行ファイルを 1 つ作る（`checkEnginePath` が実在を見る）。
func testEnginePath(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "YaneuraOu.exe")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
