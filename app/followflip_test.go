package app

import (
	"slices"
	"testing"

	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/position"
)

// flippedShot は平手から moves だけ進んだ盤が**上下逆に映った** 1 枚。
func flippedShot(t *testing.T, moves ...string) followcam.Shot {
	t.Helper()
	b, err := position.FromSFEN(boardAfter(t, moves...))
	if err != nil {
		t.Fatalf("FromSFEN: %v", err)
	}
	board := b.Rotate180().SFEN()
	return followcam.Shot{SFEN: board, CellConfidence: realConf(board, 0.9)}
}

// stoppedByFlip は上下逆の 1 枚で止まったところまで進める。
func stoppedByFlip(t *testing.T, shot followcam.Shot, played ...string) (*StudyService, *PositionService, *fakeCamera, *sessionUpdates) {
	t.Helper()
	cam := &fakeCamera{anchor: shot}
	s, u := sessionFollowing(t, cam)
	for _, m := range played {
		if _, err := s.Play(m); err != nil {
			t.Fatalf("Play(%s): %v", m, err)
		}
	}
	if err := s.StartFollow(); err != nil {
		t.Fatalf("StartFollow: %v", err)
	}
	waitFor(t, "上下逆で止まる", func() bool { return !u.last().On && u.last().Notice != nil })
	return s, s.src, cam, u
}

// ⚠️ **盤が上下逆なら止めて知らせ、「目線を変えて追い直す」を 1 つ添えること**（2026-12-27）。
// ⚠️ **押すまでは目線を変えないこと**（気づくのは機械、決めるのは人）。
func TestFollowFlipIsOfferedNotApplied(t *testing.T) {
	s, pos, _, u := stoppedByFlip(t, flippedShot(t, "7g7f"))
	n := u.last().Notice
	if n.Kind != "warn" || n.Fade || len(n.Choices) != 1 || !n.Choices[0].Flip || n.Choices[0].Label == "" {
		t.Fatalf("追い直すボタンを出していません: %+v", n)
	}
	if pos.State().NearWhite {
		t.Error("押していないのに目線を変えました")
	}
	if got := mainLine(s); len(got) != 0 {
		t.Errorf("上下逆の盤から手を足しました: %v", got)
	}
}

// ⚠️ **押したら目線を変えて追い直し、知らせに出した手から繋がること。手順は作り直さないこと**（手の木は正しい向きなので、
// 途中から追っていても、それまでの手順と評価値が残る）。
func TestFollowFlipKeepsMovesAndContinues(t *testing.T) {
	s, pos, _, u := stoppedByFlip(t, flippedShot(t, "7g7f", "3c3d", "2g2f"), "7g7f", "3c3d")
	session := s.Session()

	st, err := s.RefollowFlipped()
	if err != nil {
		t.Fatalf("RefollowFlipped: %v", err)
	}
	if !st.NearWhite || !pos.State().NearWhite {
		t.Fatalf("目線が変わっていません: %+v", st.NearWhite)
	}
	waitFor(t, "▲2六歩 が足される", func() bool {
		return slices.Equal(mainLine(s), []string{"7g7f", "3c3d", "2g2f"})
	})
	if s.Session() != session {
		t.Error("根を入れ替えました（手順と評価値が消える）")
	}
	if !u.last().On {
		t.Errorf("追い直していません: %+v", u.last())
	}
}

// ⚠️ **手前が後手のまま、先手が手前の盤を追ったときは、逆向きに直すこと**（目線は撮り直しても残るので、前の対局の
// 「手前: 後手」のまま次を追うと起きる）。
func TestFollowFlipBackToBlack(t *testing.T) {
	board := boardAfter(t, "7g7f")
	cam := &fakeCamera{anchor: followcam.Shot{SFEN: board, CellConfidence: realConf(board, 0.9)}}
	s, u := sessionFollowing(t, cam)
	if _, err := s.src.SetViewpoint(true); err != nil {
		t.Fatalf("SetViewpoint: %v", err)
	}
	if err := s.StartFollow(); err != nil {
		t.Fatalf("StartFollow: %v", err)
	}
	waitFor(t, "上下逆で止まる", func() bool { return !u.last().On && u.last().Notice != nil })
	if st, err := s.RefollowFlipped(); err != nil || st.NearWhite {
		t.Fatalf("手前: 先手 に直していません: nearWhite=%v（%v）", st.NearWhite, err)
	}
	waitFor(t, "▲7六歩 が足される", func() bool { return slices.Equal(mainLine(s), []string{"7g7f"}) })
}

// ⚠️ **止まったあとに人が訂正タブで目線を直していても、押して元の逆に戻さないこと**（行き先で持つ。`follower.flipTo`）。
func TestFollowFlipAfterManualFix(t *testing.T) {
	s, pos, _, _ := stoppedByFlip(t, flippedShot(t, "7g7f"))
	if _, err := pos.SetViewpoint(true); err != nil {
		t.Fatalf("SetViewpoint: %v", err)
	}
	if st, err := s.RefollowFlipped(); err != nil || !st.NearWhite {
		t.Fatalf("直した目線を元の逆に戻しました: nearWhite=%v（%v）", st.NearWhite, err)
	}
}

// ⚠️ **勧めていないときは断ること**（追い始めたら勧めは消える。追っている最中に目線を変えない）。
func TestFollowFlipRefusedWithoutOffer(t *testing.T) {
	s, pos, _, _ := stoppedByFlip(t, flippedShot(t, "7g7f"))
	if _, err := s.RefollowFlipped(); err != nil {
		t.Fatalf("1 回目: %v", err)
	}
	if _, err := s.RefollowFlipped(); err == nil {
		t.Fatal("追っている最中にもう一度押せました")
	}
	if !pos.State().NearWhite {
		t.Error("断ったのに目線を変えました")
	}
}

// ⚠️ **追い始められなければ、目線も元に戻すこと**（変えただけで止まると、次に採った局面が黙って回る）。
func TestFollowFlipRestoresWhenItCannotStart(t *testing.T) {
	s, pos, cam, _ := stoppedByFlip(t, flippedShot(t, "7g7f"))
	s.Camera = nil
	defer func() { s.Camera = cam }()
	if _, err := s.RefollowFlipped(); err == nil {
		t.Fatal("撮る側が無いのに始めました")
	}
	if pos.State().NearWhite {
		t.Error("始められなかったのに目線が変わったままです")
	}
}
