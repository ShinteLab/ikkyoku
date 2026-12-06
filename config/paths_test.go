package config

// paths.go のテスト。2026-12-06 に config_test.go から分けた。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 旧形式の接続先（host / port）を url へ移すこと（2026-11-08）。
// ⚠️ 歯止めは —— **移さないと、上げたあと黙って既定（127.0.0.1:8080）へ送る**こと。
// 旧形式の読み方（scheme があれば host がそのまま宛先・無ければ既定で埋める）を写すこと・
// url があれば旧欄は捨てること・保存し直したら旧欄がファイルから消えること。
func TestLoadConfigMigratesLegacyTraining(t *testing.T) {
	cases := []struct{ json, want string }{
		{`{"training":{"enabled":true,"host":"192.168.0.5","port":9000}}`, "http://192.168.0.5:9000"},
		{`{"training":{"enabled":true,"host":"192.168.0.5"}}`, "http://192.168.0.5:8080"},
		{`{"training":{"enabled":true,"port":9000}}`, "http://127.0.0.1:9000"},
		{`{"training":{"enabled":true,"host":"::1","port":9000}}`, "http://[::1]:9000"},
		{`{"training":{"enabled":true,"host":"https://example.test/suteme","port":9000}}`, "https://example.test/suteme"},
		{`{"training":{"enabled":true,"url":"http://new:1/st","host":"old","port":2}}`, "http://new:1/st"},
		{`{"training":{"enabled":true}}`, ""},
	}
	for _, tc := range cases {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(tc.json), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		tr := got.Training
		if tr.URL != tc.want || tr.Host != "" || tr.Port != 0 || !tr.Enabled {
			t.Errorf("%s → %+v, want url=%q（旧欄は空）", tc.json, tr, tc.want)
		}
		if err := SaveConfig(path, got); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(path)
		if strings.Contains(string(b), `"host"`) || strings.Contains(string(b), `"port"`) {
			t.Errorf("保存後も旧欄が残っている: %s", b)
		}
	}
}

// SutemeSourceOr は**空・未知の値を auto に倒す**(設定ファイルは手で編集する前提で、
// 綴り間違いでアプリが認識できなくなるより既定へ倒す)。
func TestConfigSutemeSourceOr(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", SutemeSourceAuto},
		{"auto", SutemeSourceAuto},
		{"dir", SutemeSourceDir},
		{"model", SutemeSourceModel},
		{"embed", SutemeSourceEmbed},
		{"EMBED", SutemeSourceAuto},
		{"でたらめ", SutemeSourceAuto},
	}
	for _, tt := range tests {
		c := Config{SutemeSource: tt.in}
		if got := c.SutemeSourceOr(); got != tt.want {
			t.Errorf("Config{SutemeSource: %q}.SutemeSourceOr() = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// 配布モデルの置き場所（2026-10-04）。**空なら既定、指定があればそれ**で、既定は
// **exe の隣ではない**こと（Program Files には書けない）・設定の %APPDATA% とも別の
// %LOCALAPPDATA% の下であること。⚠️ ここが崩れると、置いたモデルを黙って読まなくなる。
func TestConfigModelDir(t *testing.T) {
	def, err := DefaultModelDir()
	if err != nil {
		t.Skip(err)
	}
	cache, _ := os.UserCacheDir()
	if filepath.Dir(filepath.Dir(def)) != cache || filepath.Base(def) != "model" {
		t.Fatalf("既定 = %q（%s の下の ikkyoku/model であること）", def, cache)
	}
	if got, _ := (Config{}).ModelDir(); got != def {
		t.Fatalf("空なら既定: %q", got)
	}
	if got, _ := (Config{SutemeModelDir: "D:/models"}).ModelDir(); got != "D:/models" {
		t.Fatalf("指定が効いていない: %q", got)
	}
}

// 棋譜データベースの場所。**「空なら既定」の解決は Config.KifuDB の 1 か所。**
//
// ⚠️ **既定は kicho アプリのものとは別**（os.UserConfigDir()/ikkyoku/kicho.db）。
// 同じ SQLite ファイルを 2 プロセスから書くと `database is locked` になりうるので、
// **共用はユーザーが設定で指定したときだけ**にしてある。
func TestConfigKifuDB(t *testing.T) {
	// 指定してあればそのまま。
	c := Config{KifuDBPath: `D:\shogi\kicho.db`}
	got, err := c.KifuDB()
	if err != nil {
		t.Fatalf("KifuDB: %v", err)
	}
	if got != `D:\shogi\kicho.db` {
		t.Errorf("指定したパスが使われていません: %q", got)
	}

	// 空なら既定（ikkyoku 配下）。
	def, err := Config{}.KifuDB()
	if err != nil {
		t.Fatalf("KifuDB(既定): %v", err)
	}
	if filepath.Base(def) != "kicho.db" || filepath.Base(filepath.Dir(def)) != "ikkyoku" {
		t.Errorf("既定の場所が違います: %q", def)
	}
	// ⚠️ **kicho アプリの既定を指さないこと**（同じ DB を 2 プロセスから開かない）。
	if filepath.Base(filepath.Dir(def)) == "kicho" {
		t.Errorf("kicho の既定を指しています: %q", def)
	}

	// 空白だけのときも既定へ倒す（設定ファイルは手で編集する前提）。
	blank, err := Config{KifuDBPath: "  "}.KifuDB()
	if err != nil {
		t.Fatalf("KifuDB(空白): %v", err)
	}
	if blank != def {
		t.Errorf("空白が既定に倒れていません: %q", blank)
	}
}

// 検討の控えの置き場（2026-09-16）。
//
// ⚠️ **棚（`KifuDB`）と同じ場所に倒さないこと。** あちらは「棋譜」の置き場で、
// こちらは**棋譜になる前の検討**も含めて残す場所。**同じ入れ物にすると、
// 中継を撮っている最中の検討が置けない**（棚の主キーは取得元）。
func TestConfigStudyDir(t *testing.T) {
	// 指定してあればそのまま。
	c := Config{StudyDirPath: `D:\shogi\studies`}
	got, err := c.StudyDir()
	if err != nil {
		t.Fatalf("StudyDir: %v", err)
	}
	if got != `D:\shogi\studies` {
		t.Errorf("指定したパスが使われていません: %q", got)
	}

	// 空なら既定（ikkyoku 配下の studies）。
	def, err := Config{}.StudyDir()
	if err != nil {
		t.Fatalf("StudyDir(既定): %v", err)
	}
	if filepath.Base(def) != "studies" || filepath.Base(filepath.Dir(def)) != "ikkyoku" {
		t.Errorf("既定の場所が違います: %q", def)
	}

	// 空白だけのときも既定へ倒す（設定ファイルは手で編集する前提）。
	blank, err := Config{StudyDirPath: "  "}.StudyDir()
	if err != nil {
		t.Fatalf("StudyDir(空白): %v", err)
	}
	if blank != def {
		t.Errorf("空白が既定に倒れていません: %q", blank)
	}

	// ⚠️ **棚と同じファイルを指さないこと。**
	db, err := Config{}.KifuDB()
	if err != nil {
		t.Fatalf("KifuDB: %v", err)
	}
	if def == db || def == filepath.Dir(db) {
		t.Errorf("棚と同じ場所を指しています: studies=%q db=%q", def, db)
	}
}
