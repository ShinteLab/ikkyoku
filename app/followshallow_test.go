package app

// 盤の同じになる浅い別の手順に、正しい手順を取られないこと（2026-12-09。高槻の中継の 61 手目）。
//
// ▲2三歩成 △同飛 ▲2四歩打 の 3 手のあとの盤は、▲2三角打 △同飛 の 2 手のあとの盤とまったく同じ（違うのは手番と持ち駒だけ）。
// 先端から探すと浅い 2 手のほうが一意に繋がるので、▲2四歩打 のあとの 1 枚だけを見ると手番がずれる。
// 正しく追えるのは、間の 1 枚（▲2三歩成 △同飛 のあと。2四 が空いている）で 2 手を掴んだときだけで、その 1 枚を
// 落とさないことがここの歯止め。

import (
	"slices"
	"testing"
)

// takatsukiAt60 は高槻の中継の 60 手目 △6二銀 のあとの局面から追う解析タブ（`takatsukiLine65` の頭 60 手）。
func takatsukiAt60(t *testing.T) *StudyService {
	t.Helper()
	return studyAt(t, hirateBoard+" b - 1", takatsukiLine65[:60]...)
}

// ⚠️ **速い経路でも、答えの行き着く局面が同じなら 1 本目で控えること**（案 2。`followSameEnd`）。
// ▲2三歩成 △同飛 の 1 枚は 2一・2三・2四 が変わり、[2d2c+ 2a2c] と [2d2c 2a2c] の 2 つが合う。取られた歩が
// 成っていたかは盤に残らないので決めようが無く、以前は決めずに 81 マスへ回し、そのあいだに ▲2四歩打 が指されて
// この 1 枚の答えを落とした。
func TestFollowCellsSameEndGoesWithFirst(t *testing.T) {
	s := takatsukiAt60(t)
	shot := append(slices.Clone(takatsukiLine65[:60]), "2d2c+", "2a2c")
	a := followCellsRead(t, s, cellIdx("2a", "2c", "2d"), false, shot...)
	if a.Applied || !a.Pending {
		t.Fatalf("1 枚目で足したか、控えていません: %+v", a)
	}
	a, err := s.FollowConfirm()
	if err != nil {
		t.Fatalf("FollowConfirm: %v", err)
	}
	if !a.Applied || len(a.Moves) != 2 || a.Moves[1] != "2a2c" || (a.Moves[0] != "2d2c+" && a.Moves[0] != "2d2c") {
		t.Fatalf("▲2三歩成（不成）△同飛 を足していません: %+v", a)
	}
	// ⚠️ **推測の印を付けること**（成ったかどうかは決めていない）。
	if !a.Guess {
		t.Errorf("行き着く局面が同じ答えから選んだのに、推測の印がありません: %+v", a)
	}
}

// ⚠️ **控えと揃わない 1 枚でも、控えの先から説明が付くなら控えを採ること**（案 1。`followPendingExtends`）。
// ▲2三歩成 △同飛 を控えたあと ▲2四歩打 まで進んだ 1 枚が来ると、先端からは ▲2三角打 △同飛 で一意に繋がる。
// 以前はそれで控えを上書きし、手番が 1 つずれた。控えの先からは ▲2四歩打 の 1 手で繋がる。
// 足すのは 2 枚で揃った控えの 2 手だけで、▲2四歩打 は控え直して次の 1 枚で確かめる。
func TestFollowAutoExtendsPendingOverShallowAnswer(t *testing.T) {
	s := takatsukiAt60(t)
	s.setPending(&followPending{tip: s.mainTip(), moves: []string{"2d2c+", "2a2c"}})
	board := boardAfter(t, append(slices.Clone(takatsukiLine65[:60]), "2d2c+", "2a2c", "P*2d")...)
	// 前提: 先端からは浅い 2 手で一意に繋がる（これが取り違えの元）。
	if p, err := probe(t, s, board, evenConf(0.9)); err != nil || len(p.Candidates) == 0 || !slices.Equal(p.Candidates[0].Moves, []string{"B*2c", "2a2c"}) {
		t.Fatalf("前提: 先端からは ▲2三角打 △同飛 のはず: %+v（%v）", p, err)
	}
	a, err := s.FollowAuto(board, evenConf(0.9), nil, []PromoEvidence{})
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if !a.Applied || !slices.Equal(a.Moves, []string{"2d2c+", "2a2c"}) || !a.Pending || !a.Guess {
		t.Fatalf("控えた 2 手を推測として足し、続きを控えていません: %+v", a)
	}
	a, err = s.FollowConfirm()
	if err != nil {
		t.Fatalf("FollowConfirm: %v", err)
	}
	if want := []string{"2d2c+", "2a2c", "P*2d"}; !slices.Equal(mainLine(s), want) {
		t.Fatalf("本譜 = %v, want %v（%+v）", mainLine(s), want, a)
	}
}

// ⚠️ **控えの先から説明が付かなければ、控えは採らないこと**（1 枚だけの読み違いの控えを、次の 1 枚に裏付けさせない）。
func TestFollowAutoIgnoresPendingThatDoesNotExtend(t *testing.T) {
	s, _ := following(t)
	s.setPending(&followPending{tip: s.mainTip(), moves: []string{"2g2f"}}) // 手が映った 1 枚の読み違い
	board := boardAfter(t, "7g7f")
	for range 2 {
		if _, err := s.FollowAuto(board, evenConf(0.9), nil, []PromoEvidence{}); err != nil {
			t.Fatalf("FollowAuto: %v", err)
		}
	}
	if got := mainLine(s); !slices.Equal(got, []string{"7g7f"}) {
		t.Fatalf("本譜 = %v, want [7g7f]", got)
	}
}

// ⚠️ **速い経路は、控えと頭が揃う答えが 1 つも無ければ決めずに 81 マスへ回すこと**（控えの先から説明するのは 81 マスの読み）。
// 控えた ▲2三歩成 △同飛 のあと ▲2四歩打 まで進んだ 1 枚は、変わったマスが 2一・2三 だけ（2四 は歩に戻った）で、
// 速い経路の答えは ▲2三角打 △同飛 しかない。
func TestFollowCellsDefersWhenPendingDisagrees(t *testing.T) {
	s := takatsukiAt60(t)
	s.setPending(&followPending{tip: s.mainTip(), moves: []string{"2d2c+", "2a2c"}})
	a, err := s.FollowCells(cellIdx("2a", "2c"), nil, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || len(a.ReadCells) > 0 || a.NoMoves {
		t.Fatalf("控えと揃わない答えで進めたか、81 マスを読む合図になっていません: %+v", a)
	}
	if got := s.pendingMoves(); !slices.Equal(got, []string{"2d2c+", "2a2c"}) {
		t.Fatalf("控えが残っていません: %v", got)
	}
}
