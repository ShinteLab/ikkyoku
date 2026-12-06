package config

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ShinteLab/ikkyoku"
)

func TestConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	display := 1
	want := Config{
		Display: &display,
		Region:  &ikkyoku.Region{X: 0, Y: 0, Width: 1920, Height: 1080},
		OutDir:  filepath.Join(dir, "captures"),
	}

	if err := SaveConfig(path, want); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}

	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.Display == nil || *got.Display != *want.Display {
		t.Errorf("Display = %v, want %v", got.Display, *want.Display)
	}
	if got.Region == nil || *got.Region != *want.Region {
		t.Errorf("Region = %v, want %v", got.Region, *want.Region)
	}
	if got.OutDir != want.OutDir {
		t.Errorf("OutDir = %q, want %q", got.OutDir, want.OutDir)
	}
}

// 勝率バーのポナンザ定数が往復すること。
//
// ⚠️ **既定値（1500）をここに書き残さないこと。** 0 は「未設定」で、既定への
// 解決は `analyze.PonanzaConstantOr` の 1 か所（設定ファイルに 1500 を焼くと、
// 既定を変えたときにその設定ファイルだけ追従しない）。
func TestConfigPonanzaConstantRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := SaveConfig(path, Config{PonanzaConstant: 600}); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.PonanzaConstant != 600 {
		t.Errorf("PonanzaConstant = %v, want 600", got.PonanzaConstant)
	}

	// 未設定は 0 のまま（既定への倒しはここではしない）。
	bare := filepath.Join(t.TempDir(), "config.json")
	if err := SaveConfig(bare, Config{}); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	if got, err := LoadConfig(bare); err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	} else if got.PonanzaConstant != 0 {
		t.Errorf("PonanzaConstant = %v, want 0（未設定）", got.PonanzaConstant)
	}
}

func TestLoadConfigMissingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "does-not-exist.json")

	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v, want nil (ファイル無しはエラーにしない)", err)
	}
	// Config は map（Engine.Options）を含むので == で比べられない。
	if !reflect.DeepEqual(got, Config{}) {
		t.Errorf("LoadConfig() = %+v, want zero value", got)
	}
}

func TestDefaultConfigPath(t *testing.T) {
	path, err := DefaultConfigPath()
	if err != nil {
		t.Fatalf("DefaultConfigPath() error = %v", err)
	}
	if filepath.Base(path) != "config.json" {
		t.Errorf("DefaultConfigPath() = %q, want basename %q", path, "config.json")
	}
}
