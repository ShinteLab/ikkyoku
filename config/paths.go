package config

// 置き場所（認識器のモデル・検討の控え・棚）と学習データの送り先（`TrainingConfig`）。
// 2026-12-06 に config.go から分けた。

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// 認識器の読み込み元（`Config.SutemeSource`）。**文字列を直に書かないこと** ——
// 設定ファイル・Go・フロントの 3 か所に散ると綴りの食い違いに気づけない。
const (
	// SutemeSourceAuto は 3 段を上から順に見る（既定）。
	SutemeSourceAuto = "auto"
	// SutemeSourceDir は学習データ（`SutemeDataDir`）から見始める。
	SutemeSourceDir = "dir"
	// SutemeSourceModel は配布モデル（`SutemeModelDir`）から見始める（2026-10-04）。
	SutemeSourceModel = "model"
	// SutemeSourceEmbed は焼き込んだものから見始める。
	SutemeSourceEmbed = "embed"
)

// SutemeSourceOr は認識器の読み込み元を正規化して返す。
//
// **空・未知の値は auto** として扱う（設定ファイルは手で編集する前提なので、
// 綴り間違いでアプリが認識できなくなるより既定へ倒す）。
// ⚠️ **これが「どの段が在るか」までは見ない。** 実際にどこから読むかの解決は
// `recognize` の `LoadSources` の仕事。
func (c Config) SutemeSourceOr() string {
	switch c.SutemeSource {
	case SutemeSourceDir, SutemeSourceModel, SutemeSourceEmbed:
		return c.SutemeSource
	default:
		return SutemeSourceAuto
	}
}

// DefaultModelDir はダウンロードした配布モデルの既定の置き場所を返す
// （Windows では %LOCALAPPDATA%\ikkyoku\model。2026-10-04）。
//
// ⚠️ **設定（os.UserConfigDir = %APPDATA%）ではなく %LOCALAPPDATA% に置く** —— 10MB 級の
// データで、移動プロファイルに乗せるものではない。⚠️ **exe の隣にしない**（書けない場所に
// 置かれることがあり、exe を置き換えるたびに一緒に動かすことになる）。
func DefaultModelDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ikkyoku", "model"), nil
}

// ModelDir は配布モデルの置き場所を返す（空なら DefaultModelDir）。
// **既定の解決はここ 1 か所**（呼び出し側にもフロントにも書かない）。
func (c Config) ModelDir() (string, error) {
	if c.SutemeModelDir != "" {
		return c.SutemeModelDir, nil
	}
	return DefaultModelDir()
}

// migrateTraining は旧形式（`host` / `port`）の接続先を `url` へ移す。
//
// **読み込みの一度きり**（`migrateEngines` と同じ）。旧欄は空にするので、次に保存した時点で
// ファイルからも消える。`url` が既にあれば旧欄は捨てる（新しいほうを正とする）。
// 旧形式の読み方をそのまま写す —— host に scheme があればそれが宛先（port は使われていなかった）、
// 無ければ `http://host:port`（空の host は 127.0.0.1、0 の port は 8080）。
func migrateTraining(t *TrainingConfig) {
	host, port := strings.TrimSpace(t.Host), t.Port
	t.Host, t.Port = "", 0
	if t.URL != "" || (host == "" && port <= 0) {
		return
	}
	if strings.Contains(host, "://") {
		t.URL = host
		return
	}
	if host == "" {
		host = "127.0.0.1"
	}
	if port <= 0 {
		port = 8080
	}
	t.URL = "http://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
}

// TrainingConfig は訂正済みの局面を suteme に登録するための接続設定。
//
// **既定は無効。** 訂正結果の還元は 2026-08-07 に決めた方針だが、
// **自動では送らない**（人間が直したのは 1 マスで残り 80 マスは推論結果のまま、
// という「自分の出力を正解として食う」形になるため）。設定で有効にしたうえで、
// 局面ごとにボタンを押したときだけ送る。
type TrainingConfig struct {
	// Enabled は「訂正盤面を suteme に登録する」を使うか。
	// **これは送信ボタンを出すかどうかであって、自動送信のスイッチではない。**
	//
	// omitempty を付けないのは Config.ClickThrough と同じ理由（切ってあること自体を残す）。
	Enabled bool `json:"enabled"`
	// URL は suteme の学習用サーバの場所（2026-11-08。`http://127.0.0.1:8080` や、
	// `-base /st` で載せたなら `http://host:8080/st`）。空なら既定（`training.DefaultURL`）。
	// **書いたとおりに残す**（読み方と既定の解決は `training.ParseURL` の 1 か所）。
	URL string `json:"url,omitempty"`
	// Host / Port は**旧形式**（2026-11-08 までホストとポートを別の欄で持っていた）。
	// ⚠️ **移行のためだけに残してある**（`migrateTraining` が URL へ移して空にする）。
	// これより上のコードは URL しか見ない。
	Host string `json:"host,omitempty"`
	Port int    `json:"port,omitempty"`
	// Token は Bearer トークン。**同じマシンで動かすなら不要**
	// （suteme はループバックからのアクセスを認証免除にしている）。
	// 別のマシンへ送るときだけ、suteme の APIタブで発行したものを入れる。
	Token string `json:"token,omitempty"`
}

// DefaultStudyDir は既定の**検討の控え**の置き場を返す
// （os.UserConfigDir()/ikkyoku/studies）。
//
// ⚠️ **棚（`kicho.db`）とは別。** 棚は「棋譜」の置き場で、こちらは
// **棋譜になる前の検討**も含めて丸ごと残す場所（`app/studyrecord.go`）。
// **同じ入れ物にしないこと** —— 棚の主キーは `(source, source_id)` なので、
// 中継を撮っている最中の検討は行が作れない。
func DefaultStudyDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("ikkyoku: 設定ディレクトリの取得に失敗しました: %w", err)
	}
	return filepath.Join(dir, "ikkyoku", "studies"), nil
}

// StudyDir は実際に使う控えの置き場を返す。
//
// ⚠️ **「空なら既定」の解決はここ 1 か所**（`KifuDB` と同じ約束）。
func (c Config) StudyDir() (string, error) {
	if p := strings.TrimSpace(c.StudyDirPath); p != "" {
		return p, nil
	}
	return DefaultStudyDir()
}

// DefaultKifuDBPath は既定の棋譜データベースのパスを返す
// （os.UserConfigDir()/ikkyoku/kicho.db）。
//
// ⚠️ **kicho アプリの既定（os.UserConfigDir()/kicho/kicho.db）とは別**にしてある。
// 同じ SQLite ファイルを 2 つのプロセスから書くと `database is locked` に
// なりうるので、**共用はユーザーが設定で指定したときだけ**にする。
func DefaultKifuDBPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("ikkyoku: 設定ディレクトリの取得に失敗しました: %w", err)
	}
	return filepath.Join(dir, "ikkyoku", "kicho.db"), nil
}

// KifuDB は実際に開く棋譜データベースのパスを返す。
//
// ⚠️ **「空なら既定」の解決はここ 1 か所。** 呼び出し側にもフロントにも
// 書かないこと（`ThinkSeconds` / `DisplayName` / 折れ線の色と同じ約束）。
func (c Config) KifuDB() (string, error) {
	if p := strings.TrimSpace(c.KifuDBPath); p != "" {
		return p, nil
	}
	return DefaultKifuDBPath()
}
