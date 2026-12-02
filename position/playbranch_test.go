package position_test

import (
	"slices"
	"testing"

	"github.com/ShinteLab/ikkyoku/position"
)

// playBranchAll は人と同じ印で対局の手を順に指す（`PlayBranch`）。
func playBranchAll(t *testing.T, s *position.Study, moves ...string) {
	t.Helper()
	for i, m := range moves {
		if err := s.PlayBranch(m, ""); err != nil {
			t.Fatalf("%d手目 %s が指せない: %v", i+1, m, err)
		}
	}
}

// **エンジンと対局する手は本譜を 1 手も動かさない**（2026-12-03）。
//
// ⚠️ 歯止めは —— **本譜の先端で指しても本譜が伸びないこと**（`Play` は伸ばす）・
// **頭は本譜の上から足した 1 手目だけ**（毎手立てると 1 手ごとに 1 段下がる）・
// **エンジンの手には出所が残ること**。
func TestPlayBranchKeepsMainLine(t *testing.T) {
	s := position.NewStudy(hirate(t))
	playAll(t, s, "7g7f", "3c3d")
	if err := s.PlayBranch("2g2f", ""); err != nil {
		t.Fatalf("PlayBranch: %v", err)
	}
	if err := s.PlayBranch("8c8d", "eng1"); err != nil {
		t.Fatalf("PlayBranch: %v", err)
	}
	if got := s.MainLine(); !slices.Equal(got, []string{"7g7f", "3c3d"}) {
		t.Fatalf("本譜が動いた: %v", got)
	}
	nodes := s.Nodes()
	var head, next position.Node
	for _, n := range nodes {
		switch n.USI {
		case "2g2f":
			head = n
		case "8c8d":
			next = n
		}
	}
	// 深さは `PlayLine` と同じ数え方（頭が 1、続きは 1 段下で止まる）。
	if head.Depth != 1 || next.Depth != head.Depth+1 {
		t.Errorf("頭は 1 手目だけ: 2g2f の深さ %d・8c8d の深さ %d", head.Depth, next.Depth)
	}
	if s.CurrentID() != next.ID {
		t.Errorf("指した手へ進まない: cur=%d want %d", s.CurrentID(), next.ID)
	}
	if err := s.PlayBranch("2f2e", ""); err != nil {
		t.Fatalf("PlayBranch: %v", err)
	}
	if n := s.Nodes()[len(s.Nodes())-1]; n.Depth != next.Depth {
		t.Errorf("1 手ごとに下がる: 2f2e の深さ %d, want %d", n.Depth, next.Depth)
	}
	if !slices.Contains(next.Sources, "eng1") {
		t.Errorf("エンジンの手に出所が残らない: %+v", next)
	}
}

// **撮った 1 局面（本譜が無い）から指しても本譜は空のまま**（対局の手は実際の指し手ではない）。
func TestPlayBranchFromBareRoot(t *testing.T) {
	s := position.NewStudy(hirate(t))
	playBranchAll(t, s, "7g7f", "3c3d")
	if got := s.MainLine(); len(got) != 0 {
		t.Errorf("本譜が生えた: %v", got)
	}
}

// **本譜の続きと同じ手を指したら本譜を辿る**（頭を立てて実際の指し手を変化に落とさない）。
func TestPlayBranchFollowsExistingMove(t *testing.T) {
	s := position.NewStudy(hirate(t))
	playAll(t, s, "7g7f", "3c3d")
	if err := s.GoTo(0); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	playBranchAll(t, s, "7g7f")
	if got := s.MainLine(); !slices.Equal(got, []string{"7g7f", "3c3d"}) {
		t.Errorf("本譜が変わった: %v", got)
	}
	if n := len(s.Nodes()); n != 2 {
		t.Errorf("枝が増えた: %d 手", n)
	}
}

// **今の経路で千日手を数える**（2026-12-03。対局は枝に入るので本譜だけを見る `settleRepetition` では足りない）。
//
// ⚠️ 歯止めは —— **終局印を立てないこと**・**3 回では千日手にしないこと**・
// **戻って（待った）別の手を指したら、戻ったぶんを数えないこと**。
func TestRepetitionHere(t *testing.T) {
	s := position.NewStudy(hirate(t))
	cycle := []string{"2h3h", "8b7b", "3h2h", "7b8b"}
	playBranchAll(t, s, append(cycle, cycle...)...)
	if _, ok := s.RepetitionHere(); ok {
		t.Fatal("3 回目で千日手になった")
	}
	playBranchAll(t, s, cycle...)
	rep, ok := s.RepetitionHere()
	if !ok || rep.Checker != "" || rep.Note == "" {
		t.Fatalf("4 回目で千日手にならない: %+v %v", rep, ok)
	}
	if s.RecordEnd() != 0 {
		t.Error("対局の千日手で終局印が立った")
	}
	// 4 手戻って別の手を指す（待った）。戻ったぶんは経路から外れるので数えない。
	line := s.Line()
	if err := s.GoTo(line[len(line)-5]); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	playBranchAll(t, s, "2h4h")
	if _, ok := s.RepetitionHere(); ok {
		t.Error("戻った手順まで数えた")
	}
}

// **連続王手の千日手は王手をかけ続けた側の反則負け**（本譜の判定と同じ）。
func TestRepetitionHerePerpetualCheck(t *testing.T) {
	cycle := []string{"5b5a", "1a1b", "5a5b", "1b1a"}
	s := studyFrom(t, "8k/4R4/9/9/9/9/9/9/K8 b - 1")
	playBranchAll(t, s, append(append(cycle, cycle...), cycle...)...)
	rep, ok := s.RepetitionHere()
	if !ok || rep.Checker != "b" {
		t.Fatalf("▲の連続王手にならない: %+v %v", rep, ok)
	}
}
