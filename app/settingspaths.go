package app

// 置き場所の設定（学習データの送り先・認識器・棚）。
// 2026-12-06 に settings.go から分けた。

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ShinteLab/ikkyoku/config"
	"github.com/ShinteLab/ikkyoku/training"
)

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
func (s *SettingsService) BrowseKifuDB(ctx context.Context) (AppSettings, error) {
	if s.PickFile == nil {
		return s.Settings(), fmt.Errorf("ダイアログを開けません")
	}
	start := ""
	if cur, err := s.Config().KifuDB(); err == nil && cur != "" {
		start = filepath.Dir(cur)
	}
	picked, err := s.PickFile(ctx, "棋譜データベース（kicho の .db）を選ぶ", start,
		"SQLite データベース", "*.db")
	if err != nil {
		return s.Settings(), fmt.Errorf("ファイルを選べませんでした: %w", err)
	}
	if picked == "" {
		return s.Settings(), nil // 取り消し。**何も変えない。**
	}
	return s.SetKifuDBPath(picked)
}
