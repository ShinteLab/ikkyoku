package app

import (
	"testing"

	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/position"
)

// lookShot は平手から moves を指した盤を読んだ 1 枚（比べる相手からの変わったマスは測ってある）。
func lookShot(t *testing.T, moves ...string) followcam.Shot {
	t.Helper()
	return followcam.Shot{SFEN: boardAfter(t, moves...), CellConfidence: evenConf(0.9), Cells: []int{}}
}

// ⚠️ **大きさと位置が同じでも、動いていない駒の見た目が軒並み違う 1 枚は別の盤として見送ること**（2026-12-10。
// `followLooksOther`）。朝日杯の中継でスタジオの大盤にカメラが寄り、大盤で並べた変化を本譜に足した。
// 比べる相手（▲2六歩 のあと）から本譜が何手進んでいても、動いていない駒は対局の盤なら同じ見た目のまま。
func TestFollowLooksOtherRejectsBigBoard(t *testing.T) {
	s, _ := following(t)
	cam := &fakeCamera{looks: 0.2}
	s.Camera = cam
	if _, err := s.followApply(asahiLine39[:1], s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	s.markBase()
	guessMoves(t, s, asahiLine39[1:12]...)
	// 解説者が今の局面から 1 手並べた大盤（局面としては先端から 1 手で繋がる）。
	shot := lookShot(t, asahiLine39[:13]...)
	if why := s.follow.followLooksOther(shot); why == "" {
		t.Fatalf("駒の絵がまるごと違う 1 枚を、追っている盤として通しました")
	}
	// 対局の盤: 動いていない駒は同じ見た目。
	cam.looks = 0.96
	if why := s.follow.followLooksOther(shot); why != "" {
		t.Fatalf("対局の盤を別の盤と言いました: %s", why)
	}
	// 変わったマスを測っていない（比べる相手の 1 枚が無い）1 枚では見ない（ヒントであって動作条件ではない）。
	cam.looks = 0.2
	shot.Cells = nil
	if why := s.follow.followLooksOther(shot); why != "" {
		t.Fatalf("比べる相手の 1 枚が無いのに判断しました: %s", why)
	}
}

// ⚠️ **測れない組（-1）は数えないこと**（一様なマス・はみ出し）。測れないのを「似ていない」にしない。
func TestFollowLookLowSkipsUnmeasured(t *testing.T) {
	n, low := followLookLow([]float64{-1, -1, 0.2, 0.98, -1})
	if n != 2 || low != 1 {
		t.Fatalf("n=%d low=%d, want 2 1", n, low)
	}
}

// ⚠️ **手や頭が被って読み違えたマスは数えないこと**（局面で同じ駒が読めたマスだけを比べる）。
func TestFollowLookCellsOnlySamePieces(t *testing.T) {
	s, _ := following(t)
	s.markBase()
	base, _, extra, ok := s.follow.followFromBase()
	if !ok {
		t.Fatalf("前提: 比べる相手の局面があるはず")
	}
	got := base.Board.Clone()
	// 7〜9 段の 1〜4 筋が手で覆われて空きと読んだ。
	for r := 6; r < 9; r++ {
		for f := 5; f < 9; f++ {
			if err := got.Set(r, f, position.Cell{}); err != nil {
				t.Fatalf("Set: %v", err)
			}
		}
	}
	for _, i := range followLookCells(base.Board, got, extra, nil) {
		if r, f := i/9, i%9; r >= 6 && f >= 5 {
			t.Fatalf("空きと読んだマス %d を比べに入れました", i)
		}
	}
}
