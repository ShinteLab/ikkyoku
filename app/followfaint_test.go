package app

import (
	"slices"
	"testing"
)

// 歩を突いた手を角打ちと読み違えない（2026-12-07。実物の盤を上から撮った中継・高槻）。
//
// 歩が 1 マス動いた 1 枚で、元のマスの変わり方が「変わった」の線をまたいで揺れ、行き先だけが変わったマスになった。
// その筋には歩が居て歩は打てないので、合うのは持ち駒の角を打つ手だけになり、▲1六歩 を ▲1六角打 と読んだ。

// faintLine は角を交換して、先手が角を持ち、1七 に歩が居る局面（先手の手番）。
var faintLine = []string{"7g7f", "3c3d", "8h2b+", "3a2b"}

// followFaint は速い経路に変わったマスと薄く変わったマスを渡し、頼まれたマスを平手から truth を指した盤で 1 回だけ読んで
// もう一度呼ぶ（中継セッションと同じ）。
func followFaint(t *testing.T, s *StudyService, changed, faint []int, truth ...string) FollowAuto {
	t.Helper()
	a, err := s.follow.followCells(changed, faint, nil, nil)
	if err != nil {
		t.Fatalf("followCells: %v", err)
	}
	if a.Applied || a.Pending || len(a.ReadCells) == 0 {
		t.Fatalf("マスを読むよう頼まずに決めました: %+v", a)
	}
	a, err = s.follow.followCells(changed, faint, readAfter(t, false, a.ReadCells, truth...), nil)
	if err != nil {
		t.Fatalf("followCells: %v", err)
	}
	return a
}

func faintStudy(t *testing.T) *StudyService {
	t.Helper()
	s, _ := following(t)
	for _, m := range faintLine {
		if _, err := s.Play(m); err != nil {
			t.Fatalf("Play(%q): %v", m, err)
		}
	}
	s.markBase()
	return s
}

// ⚠️ **打つ手で説明が付いたら、薄く変わったマスも動いたかもしれないとして探し直し、違いの出るマスを読んで選ぶこと**
// （`followFaintMoves`）。元のマス 1七 が空きに読め、1六 が歩に読めるので ▲1六歩。
func TestFollowCellsFaintSourceIsNotADrop(t *testing.T) {
	s := faintStudy(t)
	truth := append(slices.Clone(faintLine), "1g1f")
	a := followFaint(t, s, cellIdx("1f"), cellIdx("1g"), truth...)
	if !a.Pending {
		t.Fatalf("控えていません: %+v", a)
	}
	a, err := s.FollowConfirm()
	if err != nil || !a.Applied || !slices.Equal(a.Moves, []string{"1g1f"}) {
		t.Fatalf("▲1六歩 になっていません: %+v（%v）", a, err)
	}
}

// ⚠️ **打つ手も候補に残すこと**（差し替えずに並べる）。本当に角を打った 1 枚で 1七 が薄く変わっただけなら、
// 1七 には歩が残って読めるので ▲1六角打。
func TestFollowCellsFaintKeepsRealDrop(t *testing.T) {
	s := faintStudy(t)
	truth := append(slices.Clone(faintLine), "B*1f")
	a := followFaint(t, s, cellIdx("1f"), cellIdx("1g"), truth...)
	if !a.Pending {
		t.Fatalf("控えていません: %+v", a)
	}
	a, err := s.FollowConfirm()
	if err != nil || !a.Applied || !slices.Equal(a.Moves, []string{"B*1f"}) {
		t.Fatalf("▲1六角打 になっていません: %+v（%v）", a, err)
	}
}

// ⚠️ **打つ手が無ければ薄いマスは使わないこと**（揺れのマスで答えを増やさない）。▲7六歩 の 1 枚で 7八 が薄く変わっても
// 今までどおり 1 通り。
func TestFollowCellsFaintIgnoredWithoutDrop(t *testing.T) {
	s, _ := following(t)
	s.markBase()
	a, err := s.follow.followCells(cellIdx("7g", "7f"), cellIdx("7h"), nil, nil)
	if err != nil {
		t.Fatalf("followCells: %v", err)
	}
	// 1 通りに決まったので、頼むのは行き先（7六）と駒が抜けた 7七 だけ。
	if want := cellsSorted("7f", "7g"); !slices.Equal(a.ReadCells, want) {
		t.Fatalf("頼んだマス = %v、want %v（%+v）", a.ReadCells, want, a)
	}
}

// rewindArrivalLine は先手の歩が 5五 に居て、後手の歩が 5三 に居る局面（先手の手番。先手は角を持つ）。
var rewindArrivalLine = []string{"7g7f", "3c3d", "8h2b+", "3a2b", "5g5f", "1c1d", "5f5e", "1d1e"}

// ⚠️ **差し替えは、新しい手順で駒が来たマスが今の先端と違うときだけ**（2026-12-07。`followNewArrival`）。
//
// **実機の形**（高槻）: 推測で足した ▲5四歩 のあと、棋士が 6三 の銀に触れて置き直しただけの 1 枚で、変わったマスが 6三 だけになり、
// ▲5四角打 △同銀 ▲同歩 に差し替えた。来たマスの 5四 は先端でも先手の歩で、差し替えを支えていたのは「6三 が空いた」だけ。
// ここでは 5三 の歩で同じ形を作る（▲5四角打 △同歩 ▲同歩 なら「5三 が空き、5四 に先手の歩」）。
func TestFollowCellsRewindNeedsNewArrival(t *testing.T) {
	s, _ := following(t)
	for _, m := range rewindArrivalLine {
		if _, err := s.Play(m); err != nil {
			t.Fatalf("Play(%q): %v", m, err)
		}
	}
	guessMoves(t, s, "5e5d")
	s.markBase()
	truth := append(slices.Clone(rewindArrivalLine), "5e5d")
	changed := cellIdx("5c")
	a, err := s.FollowCells(changed, nil, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if len(a.ReadCells) > 0 {
		// 読んで（5三 は歩が残る・5四 は先手の歩）もう一度。
		if a, err = s.FollowCells(changed, readAfter(t, false, a.ReadCells, truth...), nil); err != nil {
			t.Fatalf("FollowCells: %v", err)
		}
	}
	if a.Pending || a.Rewound || a.Applied {
		t.Fatalf("駒の来ていない差し替えを控えたか、据えました: %+v", a)
	}
	if got := mainLine(s); !slices.Equal(got, truth) {
		t.Fatalf("本譜 = %v", got)
	}
}

// ⚠️ **変わったマスだけで説明が付かなければ、薄く変わったマスも入れて割り出すこと**（2026-12-26。`followFaintMoves`）。
// 駒と盤の色が近い中継で、動いた 2 マスの片方だけが「変わった」の線を越え、待つ上限（約 2 秒）まで待っていた。
func TestFollowCellsFaintCompletesMove(t *testing.T) {
	for _, c := range []struct{ name, strong, faint string }{
		{"元のマスが薄い", "7f", "7g"},
		{"行き先が薄い", "7g", "7f"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := following(t)
			s.markBase()
			a := followFaint(t, s, cellIdx(c.strong), cellIdx(c.faint), "7g7f")
			if !a.Pending {
				t.Fatalf("控えていません: %+v", a)
			}
			a, err := s.FollowConfirm()
			if err != nil || !a.Applied || !slices.Equal(a.Moves, []string{"7g7f"}) {
				t.Fatalf("▲7六歩 になっていません: %+v（%v）", a, err)
			}
		})
	}
}

// ⚠️ **薄いマスまで入れた手が読みで裏付けられなければ、手が無かったことに戻すこと**（`NoMoves`。組が変わるのを待つ）。
// 駒をつまんで行き先が薄く光っただけの 1 枚で、すぐ 81 マスを読み続けない。
func TestFollowCellsFaintUnbackedWaits(t *testing.T) {
	s, _ := following(t)
	s.markBase()
	a := followFaint(t, s, cellIdx("7g"), cellIdx("7f")) // 盤は平手のまま
	if a.Pending || a.Applied || !a.NoMoves {
		t.Fatalf("待つ側に戻っていません: %+v", a)
	}
}

// ⚠️ **薄いマスまで入れて打つ手になったら、速い経路で決めずに 81 マスへ回すこと**（待たせない）。動かす手の元のマスが
// 薄い線にも届かないと、打つ手に化ける。
func TestFollowCellsFaintDropIsReadWhole(t *testing.T) {
	s := faintStudy(t)
	// 薄く変わったのは 2八 と空いている 5五。2八 の飛車は 5五 へ行けないので、合うのは持ち駒の角を打つ手だけ。
	a, err := s.follow.followCells(nil, cellIdx("5e", "2h"), nil, nil)
	if err != nil {
		t.Fatalf("followCells: %v", err)
	}
	if a.Pending || a.Applied || a.NoMoves || len(a.ReadCells) > 0 {
		t.Fatalf("81 マスへ回していません: %+v", a)
	}
}

// ⚠️ **薄いマスを動かした手でも、比べる相手を替えられること**（`frameFits`）。落とすと比べる相手が古いまま残る。
// ⚠️ **何も足していないのに薄いマスがあるなら、合っていると言わないこと**。
func TestFrameFitsFaint(t *testing.T) {
	s, _ := following(t)
	s.markBase()
	if s.follow.frameFits([]int{}, cellIdx("7f")) {
		t.Fatal("手を足していないのに、薄く変わった 1 枚を合っていると言いました")
	}
	guessMoves(t, s, "7g7f")
	if s.follow.frameFits(cellIdx("7f"), nil) {
		t.Fatal("前提: 元のマスが変わっていないなら合わない")
	}
	if !s.follow.frameFits(cellIdx("7f"), cellIdx("7g", "1a")) {
		t.Fatal("薄いマスを入れれば説明が付くのに、合わないと言いました")
	}
}

// ⚠️ **静止した盤の読み違いを控えたままにしないこと**（2026-12-26。`followRefuseStill`）。駒が来たはずのマスの絵が変わって
// いなければ、控えを捨てる。⚠️ **そのマスが変わっていれば残すこと**・⚠️ **比べる相手と中身が同じになるマスでは捨てないこと**。
func TestFollowRefuseStill(t *testing.T) {
	pend := func(s *StudyService, moves ...string) {
		s.follow.setPending(&followPending{tip: s.follow.mainTip(), moves: moves})
	}
	s := faintStudy(t)
	pend(s, "B*5e")
	if s.follow.followRefuseStill(cellIdx("5d", "1a")) || len(s.follow.pendingMoves()) == 0 {
		t.Fatal("行き先が変わっているのに控えを捨てました")
	}
	if !s.follow.followRefuseStill(cellIdx("5e", "1a")) || len(s.follow.pendingMoves()) != 0 {
		t.Fatal("行き先が変わっていないのに控えを残しました")
	}
	// 比べる相手を覚えていなければ捨てない。
	pend(s, "B*5e")
	s.follow.base = nil
	if s.follow.followRefuseStill(cellIdx("5e")) {
		t.Fatal("比べる相手が無いのに控えを捨てました")
	}
	// ▲2二角成 △同銀 の先端で、比べる相手は角交換の前。▲7八金 △3一銀 と戻った 3一 は中身が同じなので見ない。
	s, _ = following(t)
	for _, m := range []string{"7g7f", "3c3d"} {
		if _, err := s.Play(m); err != nil {
			t.Fatalf("Play(%q): %v", m, err)
		}
	}
	s.markBase()
	guessMoves(t, s, "8h2b+", "3a2b", "6i7h")
	pend(s, "2b3a")
	if s.follow.followRefuseStill(cellIdx("3a")) {
		t.Fatal("比べる相手と中身が同じマスで控えを捨てました")
	}
}
