package app

import (
	"strings"
	"testing"

	"github.com/ShinteLab/ikkyoku/config"
)

// **エンジンと対局する**（2026-12-03。`studyplay.go`）。
//
// ⚠️ 歯止めは —— **対局の手で本譜が伸びないこと**（`Play` は本譜の先端で指すと伸ばす）・
// **相手の手番の手を断ること**（すれ違いで届いた古い答え・盤の操作）・
// **投了は自分の手番だけ押せること**（URL の棋譜でも・本譜の先端でなくても）。
func TestStudyPlayKeepsMainLine(t *testing.T) {
	s := adopted(t)
	if _, err := s.Play("7g7f"); err != nil { // 本譜の 1 手目
		t.Fatalf("Play: %v", err)
	}
	st, err := s.StartPlay("eng1", 2, 3) // 人が後手・エンジンが先手（今は後手番）
	if err != nil {
		t.Fatalf("StartPlay: %v", err)
	}
	if st.Play == nil || st.Play.EngineID != "eng1" || st.Play.Human != 2 || st.Play.Seconds != 3 {
		t.Fatalf("Play = %+v", st.Play)
	}
	if !st.CanResign {
		t.Error("自分の手番なのに投了できない")
	}
	if _, err := s.PlayEngine("2g2f"); err == nil {
		t.Error("人の手番にエンジンの手が通る")
	}
	if _, err := s.Play("3c3d"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	st = s.State()
	if st.CanResign {
		t.Error("エンジンの手番に投了できる")
	}
	if _, err := s.Play("2g2f"); err == nil {
		t.Error("エンジンの手番に盤で指せる")
	}
	st, err = s.PlayEngine("2g2f")
	if err != nil {
		t.Fatalf("PlayEngine: %v", err)
	}
	if got := s.study.MainLine(); len(got) != 1 || got[0] != "7g7f" {
		t.Errorf("対局の手で本譜が動いた: %v", got)
	}
	if n := st.Nodes[len(st.Nodes)-1]; n.USI != "2g2f" || len(n.Sources) != 1 || n.Sources[0] != "eng1" {
		t.Errorf("エンジンの手に出所が無い: %+v", n)
	}
	if _, err := s.StartPlay("eng1", 1, 3); err == nil {
		t.Error("対局中に二重に始められる")
	}
}

// **人の投了は対局を終えるだけ**（終局印を立てない＝棋譜タブへの登録の口にならない）。
func TestStudyPlayResign(t *testing.T) {
	s := adopted(t)
	if _, err := s.StartPlay("eng1", 1, 3); err != nil {
		t.Fatalf("StartPlay: %v", err)
	}
	if _, err := s.Play("7g7f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	if _, err := s.Resign(); err == nil {
		t.Error("エンジンの手番に投了できる")
	}
	if _, err := s.PlayEngine("3c3d"); err != nil {
		t.Fatalf("PlayEngine: %v", err)
	}
	st, err := s.Resign()
	if err != nil {
		t.Fatalf("Resign: %v", err)
	}
	if st.Play != nil || !strings.Contains(st.PlayResult, "投了") {
		t.Fatalf("対局が終わらない: play=%+v result=%q", st.Play, st.PlayResult)
	}
	if st.CanRegister || st.CanUnresign || s.study.RecordEnd() != 0 {
		t.Errorf("対局の投了で終局印が立った: register=%v unresign=%v", st.CanRegister, st.CanUnresign)
	}
	// ⚠️ **指した手は枝として残る**・見ている局面は動かない。
	if len(st.Nodes) != 2 || st.CurrentID != st.Nodes[1].ID {
		t.Errorf("手か位置が変わった: %d 手・cur=%d", len(st.Nodes), st.CurrentID)
	}
}

// **中止しても手は残り、結果の 1 行が出る**。根を入れ替えたら対局も結果も消える。
func TestStudyPlayStopAndRootChange(t *testing.T) {
	s := adopted(t)
	if _, err := s.StartPlay("eng1", 1, 3); err != nil {
		t.Fatalf("StartPlay: %v", err)
	}
	if _, err := s.Play("7g7f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	st, err := s.StopPlay("")
	if err != nil {
		t.Fatalf("StopPlay: %v", err)
	}
	if st.Play != nil || st.PlayResult != "対局を中止しました" || len(st.Nodes) != 1 {
		t.Fatalf("中止: play=%+v result=%q nodes=%d", st.Play, st.PlayResult, len(st.Nodes))
	}

	if _, err := s.StartPlay("eng1", 1, 3); err != nil {
		t.Fatalf("StartPlay: %v", err)
	}
	if _, err := s.Adopt(); err != nil { // 根を入れ替える
		t.Fatalf("Adopt: %v", err)
	}
	st = s.State()
	if st.Play != nil || st.PlayResult != "" {
		t.Errorf("根を入れ替えても対局が残る: play=%+v result=%q", st.Play, st.PlayResult)
	}
	if s.playEngineID() != "" {
		t.Error("根を入れ替えても候補手を 1 本にし続ける")
	}
}

// **エンジンの投了・宣言は bestmove のまま受ける**（読み筋の先頭では投了が分からない）。
func TestStudyPlayEngineResign(t *testing.T) {
	s := adopted(t)
	if _, err := s.StartPlay("eng1", 2, 3); err != nil { // エンジンが先手（今は先手番）
		t.Fatalf("StartPlay: %v", err)
	}
	st, err := s.PlayEngine("resign")
	if err != nil {
		t.Fatalf("PlayEngine: %v", err)
	}
	if st.Play != nil || !strings.Contains(st.PlayResult, "あなたの勝ち") {
		t.Errorf("エンジンの投了で終わらない: play=%+v result=%q", st.Play, st.PlayResult)
	}
	if _, err := s.PlayEngine(""); err == nil {
		t.Error("対局していないのに指せる")
	}
}

// **詰ませたら対局が終わる**（ルールで決まるものだけ）。
func TestStudyPlayMate(t *testing.T) {
	s := studyAt(t, "4k4/9/4P4/9/9/9/9/9/4K4 b G 1")
	if _, err := s.StartPlay("eng1", 1, 3); err != nil {
		t.Fatalf("StartPlay: %v", err)
	}
	st, err := s.Play("G*5b")
	if err != nil {
		t.Fatalf("Play: %v", err)
	}
	if st.Play != nil || !strings.Contains(st.PlayResult, "詰ませました") {
		t.Errorf("詰みで終わらない: play=%+v result=%q", st.Play, st.PlayResult)
	}
}

// **対局で指しているエンジンだけ候補手を 1 本にする**（設定は書き換えない）。
func TestMultiPVForPlay(t *testing.T) {
	opts := map[string]string{config.MultiPVOption: "3"}
	e := config.EngineEntry{ID: "eng1", Options: opts}
	other := config.EngineEntry{ID: "eng2", Options: opts}
	if got := multiPVFor(e, "eng1"); got != 1 {
		t.Errorf("指しているエンジン = %d, want 1", got)
	}
	if got := multiPVFor(other, "eng1"); got != 3 {
		t.Errorf("他のエンジン = %d, want 3", got)
	}
	if got := multiPVFor(e, ""); got != 3 {
		t.Errorf("対局していない = %d, want 3", got)
	}
}
