package position_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/ShinteLab/ikkyoku/position"
)

// 仕切り直しの節点（2026-12-09。`Study.Restart`）。中継を見失ったときに、撮った盤から読み直す所。
//
// ⚠️ 歯止めは ——
//   - **前の手順を消さないこと**（設計原則3。前の断片はそのまま残る）
//   - **仕切り直しの先の局面は、その節点の局面から組み立てること**（根から組むと別の局面になる）
//   - **根からの手順（`MainLine`）は仕切り直しで止まり、追従の繋ぐ相手（`TailRoot` / `TailLine`）は最後の断片になること**
//   - **解析に渡す局面と手（`PlayedRoot` / `Played`）が、今居る断片の頭からになること**
//   - **控えを通しても仕切り直しの局面が残ること**

const restartStart = "lnsgkgsnl/1r5b1/ppppppppp/9/9/9/PPPPPPPPP/1B5R1/LNSGKGSNL b - 1"

// restartStudy は平手から 2 手指した検討と、そのあと 3 手（▲2六歩 △8四歩 ▲2五歩）進んだ局面を返す。
// 後ろの 3 手は追従が見失った手のつもり（局面だけが分かる）。
func restartStudy(t *testing.T) (*position.Study, *position.Position) {
	t.Helper()
	root, err := position.FromFullSFEN(restartStart)
	if err != nil {
		t.Fatalf("FromFullSFEN: %v", err)
	}
	s := position.NewStudy(root)
	for _, m := range []string{"7g7f", "3c3d"} {
		if err := s.Play(m); err != nil {
			t.Fatalf("Play(%s): %v", m, err)
		}
	}
	_, tip, err := s.MainTip()
	if err != nil {
		t.Fatalf("MainTip: %v", err)
	}
	for _, m := range []string{"2g2f", "8c8d", "2f2e"} {
		if err := tip.ApplyMove(m); err != nil {
			t.Fatalf("ApplyMove(%s): %v", m, err)
		}
	}
	return s, tip
}

func sfenOf(t *testing.T, p *position.Position) string {
	t.Helper()
	v, err := p.SFEN()
	if err != nil {
		t.Fatalf("SFEN: %v", err)
	}
	return v
}

func TestStudyRestart(t *testing.T) {
	s, at := restartStudy(t)
	id, g, err := s.Restart(at, 1, []string{"8d8e"}, 1)
	if err != nil {
		t.Fatalf("Restart: %v", err)
	}
	if g.Added != 1 || g.Note != "" {
		t.Fatalf("仕切り直しの先の手が据わらない: %+v", g)
	}

	// 前の断片は残る。根からの手順は仕切り直しで止まる。
	if got := s.MainLine(); !slices.Equal(got, []string{"7g7f", "3c3d"}) {
		t.Fatalf("MainLine が仕切り直しで止まらない: %v", got)
	}
	// 追従の繋ぐ相手は最後の断片。
	if got := sfenOf(t, s.TailRoot()); got != sfenOf(t, at) {
		t.Fatalf("TailRoot が仕切り直しの局面でない: %s", got)
	}
	if got := s.TailLine(); !slices.Equal(got, []string{"8d8e"}) {
		t.Fatalf("TailLine: %v", got)
	}
	// 本譜の先端は仕切り直しの先。局面はその節点の局面から組み立てる。
	tipID, tip, err := s.MainTip()
	if err != nil {
		t.Fatalf("MainTip: %v", err)
	}
	want := at.Clone()
	if err := want.ApplyMove("8d8e"); err != nil {
		t.Fatalf("ApplyMove: %v", err)
	}
	if sfenOf(t, tip) != sfenOf(t, want) {
		t.Fatalf("先端の局面が違う: %s", sfenOf(t, tip))
	}

	// 手順リスト: 仕切り直しの節点は手ではなく、手数は抜けた手の下限ぶん進む。
	nodes := s.Nodes()
	if len(nodes) != 4 {
		t.Fatalf("節点の数: %d", len(nodes))
	}
	r := nodes[2]
	if r.ID != id || !r.Reset || r.USI != "" || !r.Main || r.Number != 3 {
		t.Fatalf("仕切り直しの節点: %+v", r)
	}
	if n := nodes[3]; n.Number != 4 || !n.Guess || n.Parent != id || !n.Main {
		t.Fatalf("仕切り直しの先の手: %+v", n)
	}

	// 解析に渡す局面と手は、今居る断片の頭から。
	if err := s.GoTo(tipID); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	if sfenOf(t, s.PlayedRoot()) != sfenOf(t, at) || !slices.Equal(s.Played(), []string{"8d8e"}) {
		t.Fatalf("先端の解析の対象: %s %v", sfenOf(t, s.PlayedRoot()), s.Played())
	}
	if err := s.GoTo(id); err != nil {
		t.Fatalf("GoTo(仕切り直し): %v", err)
	}
	if sfenOf(t, s.Current()) != sfenOf(t, at) || len(s.Played()) != 0 {
		t.Fatalf("仕切り直しの節点の局面: %s %v", sfenOf(t, s.Current()), s.Played())
	}
	if err := s.GoTo(nodes[1].ID); err != nil {
		t.Fatalf("GoTo(前の断片): %v", err)
	}
	if sfenOf(t, s.PlayedRoot()) != restartStart || !slices.Equal(s.Played(), []string{"7g7f", "3c3d"}) {
		t.Fatalf("前の断片の解析の対象: %s %v", sfenOf(t, s.PlayedRoot()), s.Played())
	}

	// 仕切り直しの先で盤から指せる（局面はその節点から）。
	if err := s.GoTo(tipID); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	if err := s.Play("6i7h"); err != nil {
		t.Fatalf("仕切り直しの先で指せない: %v", err)
	}
	// 追従は最後の断片の先へ据える。
	if g := s.GraftTail([]string{"8d8e", "6i7h", "8e8f"}, 1); g.Added != 1 || g.Note != "" {
		t.Fatalf("GraftTail: %+v", g)
	}
	if got := s.TailLine(); !slices.Equal(got, []string{"8d8e", "6i7h", "8e8f"}) {
		t.Fatalf("GraftTail のあとの TailLine: %v", got)
	}
}

// 控えを通しても、仕切り直しの節点と、その先の局面の組み立てが残る。
func TestStudyRestartSnapshot(t *testing.T) {
	s, at := restartStudy(t)
	if _, _, err := s.Restart(at, 2, []string{"8d8e"}, 1); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	back, err := position.RestoreStudy(snap)
	if err != nil {
		t.Fatalf("RestoreStudy: %v", err)
	}
	if !reflect.DeepEqual(back.Nodes(), s.Nodes()) {
		t.Fatalf("控えで手順が変わった:\n%+v\n%+v", back.Nodes(), s.Nodes())
	}
	if sfenOf(t, back.TailRoot()) != sfenOf(t, at) || !slices.Equal(back.TailLine(), []string{"8d8e"}) {
		t.Fatalf("控えで最後の断片が変わった: %s %v", sfenOf(t, back.TailRoot()), back.TailLine())
	}
	_, a, _ := s.MainTip()
	_, b, err := back.MainTip()
	if err != nil || sfenOf(t, a) != sfenOf(t, b) {
		t.Fatalf("控えで先端の局面が変わった: %v", err)
	}
}

// 手番か駒台の決まっていない局面では仕切り直さない（手番は局面から決まらない。設計原則5）。終局していても断る。
func TestStudyRestartRefuses(t *testing.T) {
	s, at := restartStudy(t)
	undecided := at.Clone()
	undecided.Turn = position.TurnUnknown
	if _, _, err := s.Restart(undecided, 1, nil, 0); err == nil {
		t.Fatal("手番の決まっていない局面で仕切り直した")
	}
	if err := s.Resign(); err != nil {
		t.Fatalf("Resign: %v", err)
	}
	if _, _, err := s.Restart(at, 1, nil, 0); err == nil {
		t.Fatal("終局したあとに仕切り直した")
	}
	if len(s.Nodes()) != 2 {
		t.Fatalf("断ったのに節点が増えた: %d", len(s.Nodes()))
	}
}
