package app

import (
	"slices"
	"testing"
	"time"

	"github.com/ShinteLab/core/sfen"
	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/position"
)

// 見失ったら今の盤から読み直す（仕切り直す。2026-12-09。`followrestart.go`）。
//
// ⚠️ 歯止めは ——
//   - **見失いが続いたら、今の盤から読み直して先へ進むこと**（棋譜が繋がらなくても今の局面は解析できる。設計原則3）
//   - **手番は次の 1 手で決め、2 枚続けて同じ答えのときだけ据えること**（1 枚では決めない。設計原則5）
//   - **前の手順を消さないこと**（根からの手順は仕切り直しの手前で残る）
//   - **元の先端から繋がる 1 枚が来たら、候補を捨てて今までどおり繋ぐこと**（読み違いが続いただけのとき）

// restartFar は平手から 12 手進んだ手順（追従が見失った手のつもり。▲2四歩の交換で歩を 1 枚ずつ持ち合う）。
var restartFar = []string{"7g7f", "3c3d", "2g2f", "8c8d", "2f2e", "8d8e", "6i7h", "4a3b", "2e2d", "2c2d", "2h2d", "8e8f"}

// 駒台の推測: 盤の上で先手の駒が減ったぶんは後手の駒台へ、後手の駒が減ったぶんは先手の駒台へ。合計は駒数保存則と合う。
func TestFollowRestartHands(t *testing.T) {
	prev, err := position.FromFullSFEN(hirateBoard + " b - 1")
	if err != nil {
		t.Fatalf("FromFullSFEN: %v", err)
	}
	board, err := position.FromSFEN(boardAfter(t, "7g7f", "3c3d", "8h2b+", "3a2b"))
	if err != nil {
		t.Fatalf("FromSFEN: %v", err)
	}
	black, white := followRestartHands(prev, board)
	if !mapsEqual(black, map[int]int{sfen.Bishop: 1}) || !mapsEqual(white, map[int]int{sfen.Bishop: 1}) {
		t.Fatalf("角の交換の駒台: 先手 %v・後手 %v", black, white)
	}
	far, err := position.FromSFEN(boardAfter(t, restartFar...))
	if err != nil {
		t.Fatalf("FromSFEN: %v", err)
	}
	black, white = followRestartHands(prev, far)
	if !mapsEqual(black, map[int]int{sfen.Pawn: 1}) || !mapsEqual(white, map[int]int{sfen.Pawn: 1}) {
		t.Fatalf("歩の交換の駒台: 先手 %v・後手 %v", black, white)
	}
}

// ⚠️ **局面として成り立たない 1 枚では立てない**（2026-12-09。録画で、先手の玉が 2 枚・角が 3 枚に読めた 1 枚を候補にした）。
func TestFollowRestartSidesRejectsBrokenBoard(t *testing.T) {
	prev, err := position.FromFullSFEN(hirateBoard + " b - 1")
	if err != nil {
		t.Fatalf("FromFullSFEN: %v", err)
	}
	for _, s := range []string{
		"ln6p/1kgs2+B2/1p1s1pn2/pnpsP1p1l/3p1P3/PPP1S1P1P/2NP5/1KGG3KR/L6+rL", // 先手の玉が 2 枚
		"ln6p/1kgs2+B2/1p1s1pn2/pnpsP1p1l/3p1P3/PPP1S1P1P/2NP5/1KGG3B1/L6+bL", // 角が 3 枚
	} {
		b, err := position.FromSFEN(s)
		if err != nil {
			t.Fatalf("FromSFEN: %v", err)
		}
		if sides := followRestartSides(prev, prev, b); len(sides) != 0 {
			t.Errorf("成り立たない盤を候補にしました: %s", s)
		}
	}
	ok, err := position.FromSFEN(boardAfter(t, restartFar...))
	if err != nil {
		t.Fatalf("FromSFEN: %v", err)
	}
	if sides := followRestartSides(prev, prev, ok); len(sides) != 2 {
		t.Errorf("成り立つ盤の候補が %d 個（2 のはず）", len(sides))
	}
}

func mapsEqual(a, b map[int]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// ⚠️ **駒台は推測の手を外した局面から推測する**（2026-12-09。見失う前の推測の手は違っていることが多い）。
// 角を交換したあと、追従が ▲4五角打 を推測で足したが、実際は △5五角打 だった —— 先端から推測すると角が後手の駒台へ行く。
func TestFollowRestartHandsIgnoreGuesses(t *testing.T) {
	f, h := newFakeFollower(t)
	sure := []string{"7g7f", "3c3d", "8h2b+", "3a2b"}
	for _, m := range sure {
		if err := h.study.Play(m); err != nil {
			t.Fatalf("Play: %v", err)
		}
	}
	if r := h.study.GraftTail(append(slices.Clone(sure), "B*4e"), 1); r.Added != 1 {
		t.Fatalf("GraftTail: %+v", r)
	}
	lost := followcam.Shot{SFEN: boardAfter(t, append(slices.Clone(sure), "6i7h", "B*5e")...)}
	if !f.followBeginRestart(lost) {
		t.Fatal("仕切り直しの候補を立てませんでした")
	}
	f.smu.Lock()
	defer f.smu.Unlock()
	for _, side := range f.restart.sides {
		black, white := side.pos.Hands()
		if !mapsEqual(black, map[int]int{sfen.Bishop: 1}) || !mapsEqual(white, map[int]int{}) {
			t.Fatalf("推測の手を元に駒台を推測しました: 先手 %v・後手 %v", black, white)
		}
		// 手数は先端（推測の手を含む 5 手。次は 6 手目）から数える。
		if want := 6 + side.skip; side.pos.MoveNumber != want {
			t.Errorf("手数 %d（%d のはず）", side.pos.MoveNumber, want)
		}
	}
}

// restartCamHost は偽の口に撮る側を足したもの（仕切り直しは録画に残すので撮る側が要る）。
type restartCamHost struct {
	*fakeHost
	cam FollowCamera
}

func (h restartCamHost) hostCamera() FollowCamera { return h.cam }

// 候補を立てたら、候補の盤のままでは待ち、1 手進んだ盤を 2 枚続けて見たら、その手番で仕切り直して手を足す。
func TestFollowRestartSettlesOnNextMove(t *testing.T) {
	f, h := newFakeFollower(t)
	f.host = restartCamHost{fakeHost: h, cam: &fakeCamera{}}
	for _, m := range []string{"7g7f", "3c3d"} {
		if err := h.study.Play(m); err != nil {
			t.Fatalf("Play: %v", err)
		}
	}
	lost := followcam.Shot{SFEN: boardAfter(t, restartFar...)}
	if !f.followBeginRestart(lost) {
		t.Fatal("仕切り直しの候補を立てませんでした")
	}
	// 候補の盤のまま: 手番が決まらないので待つ（何も足さない）。
	if soon, err := f.followRestartStep(f.gen, lost); err != nil || soon {
		t.Fatalf("候補の盤のままで進みました: soon=%v err=%v", soon, err)
	}
	next := followcam.Shot{SFEN: boardAfter(t, append(slices.Clone(restartFar), "8g8f")...)}
	if _, err := f.followRestartStep(f.gen, next); err != nil {
		t.Fatalf("1 枚目: %v", err)
	}
	if !f.restarting() || len(h.study.Nodes()) != 2 {
		t.Fatalf("1 枚だけで据えました: %+v", h.study.Nodes())
	}
	if _, err := f.followRestartStep(f.gen, next); err != nil {
		t.Fatalf("2 枚目: %v", err)
	}
	if f.restarting() {
		t.Fatal("据えたのに候補が残っています")
	}
	if got := h.study.MainLine(); !slices.Equal(got, []string{"7g7f", "3c3d"}) {
		t.Fatalf("前の手順が変わりました: %v", got)
	}
	if got := h.study.TailLine(); !slices.Equal(got, []string{"8g8f"}) {
		t.Fatalf("仕切り直しの先の手: %v", got)
	}
	root := h.study.TailRoot()
	if root.Turn != position.TurnBlack {
		t.Fatalf("手番が次の手で決まっていません: %v", root.Turn)
	}
	nodes := h.study.Nodes()
	r := nodes[2]
	if !r.Reset || !r.Main || r.Number != 4 {
		t.Fatalf("仕切り直しの節点: %+v", r)
	}
	if last := nodes[3]; last.Guess || !last.Main {
		t.Fatalf("認識とぴったり合った手に推測の印: %+v", last)
	}
	if id, _, _ := h.study.MainTip(); h.study.CurrentID() != id {
		t.Errorf("先端を見ていたのに先端へ移っていません")
	}
}

// ⚠️ **打つ手では手番を決めない**（2026-12-09。駒台は推測なので、持っていない駒を打つ手で繋がって手番が逆に決まる）。
// 打つ手で 1 手進んだ 1 枚は新しい候補にし、次の盤の上の手で手番を決める。
func TestFollowRestartSkipsDropForTurn(t *testing.T) {
	f, h := newFakeFollower(t)
	f.host = restartCamHost{fakeHost: h, cam: &fakeCamera{}}
	if !f.followBeginRestart(followcam.Shot{SFEN: boardAfter(t, restartFar...)}) {
		t.Fatal("仕切り直しの候補を立てませんでした")
	}
	dropped := append(slices.Clone(restartFar), "P*2f")
	drop := followcam.Shot{SFEN: boardAfter(t, dropped...)}
	for range 2 {
		if _, err := f.followRestartStep(f.gen, drop); err != nil {
			t.Fatalf("followRestartStep: %v", err)
		}
	}
	if !f.restarting() || len(h.study.Nodes()) != 0 {
		t.Fatalf("打つ手で手番を決めて据えました: %+v", h.study.Nodes())
	}
	next := followcam.Shot{SFEN: boardAfter(t, append(dropped, "3b3c")...)}
	for range 2 {
		if _, err := f.followRestartStep(f.gen, next); err != nil {
			t.Fatalf("followRestartStep: %v", err)
		}
	}
	if f.restarting() {
		t.Fatal("盤の上の手を 2 枚見たのに据えていません")
	}
	if got := h.study.TailLine(); !slices.Equal(got, []string{"3b3c"}) {
		t.Fatalf("仕切り直しの先の手: %v", got)
	}
	root := h.study.TailRoot()
	if root.Turn != position.TurnWhite || root.Board.SFEN() != drop.SFEN {
		t.Fatalf("打ったあとの盤から後手番で仕切り直していません: %v %s", root.Turn, root.Board.SFEN())
	}
}

// 候補の盤から 1 手で繋がらない 1 枚（2 手進んでいる）は足さずに数え、続いたらその 1 枚で候補を取り直す。
func TestFollowRestartRetakesWhenUnreachable(t *testing.T) {
	f, h := newFakeFollower(t)
	f.host = restartCamHost{fakeHost: h, cam: &fakeCamera{}}
	if !f.followBeginRestart(followcam.Shot{SFEN: boardAfter(t, restartFar...)}) {
		t.Fatal("仕切り直しの候補を立てませんでした")
	}
	two := followcam.Shot{SFEN: boardAfter(t, append(slices.Clone(restartFar), "8g8f", "8b8f")...)}
	for range followLostLimit - 1 {
		if _, err := f.followRestartStep(f.gen, two); err != nil {
			t.Fatalf("followRestartStep: %v", err)
		}
	}
	f.smu.Lock()
	before := f.restart
	f.smu.Unlock()
	if before == nil || before.misses != followLostLimit-1 || len(h.study.Nodes()) != 0 {
		t.Fatalf("繋がらない 1 枚の数え方: %+v nodes=%d", before, len(h.study.Nodes()))
	}
	if _, err := f.followRestartStep(f.gen, two); err != nil {
		t.Fatalf("followRestartStep: %v", err)
	}
	f.smu.Lock()
	after := f.restart
	f.smu.Unlock()
	if after == nil || after == before || after.misses != 0 {
		t.Fatalf("繋がらない 1 枚が続いたのに候補を取り直していません: %+v", after)
	}
}

// 中継セッションの通しで: 元の先端から繋がらない 1 枚が続いたら仕切り直しの候補を立て、次の手を 2 枚見て仕切り直す。
func TestFollowSessionRestartsWhenLost(t *testing.T) {
	far := boardAfter(t, restartFar...)
	next := boardAfter(t, append(slices.Clone(restartFar), "8g8f")...)
	cam := &fakeCamera{anchor: followcam.Shot{SFEN: far}}
	for range followLostLimit - 1 {
		cam.shots = append(cam.shots, followcam.Shot{SFEN: far})
	}
	cam.shots = append(cam.shots, followcam.Shot{SFEN: next}, followcam.Shot{SFEN: next})
	s, _ := sessionFollowing(t, cam)
	if err := s.StartFollow(); err != nil {
		t.Fatalf("StartFollow: %v", err)
	}
	waitLong(t, "仕切り直す", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return slices.Equal(s.study.TailLine(), []string{"8g8f"})
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.study.MainLine()) != 0 {
		t.Fatalf("根からの手順が増えました: %v", s.study.MainLine())
	}
}

// 候補を立てても、元の先端から繋がる 1 枚が来たら候補を捨てて、今までどおり本譜に足す。
func TestFollowSessionDropsRestartWhenBackOnTrack(t *testing.T) {
	far := boardAfter(t, restartFar...)
	back := boardAfter(t, "7g7f")
	cam := &fakeCamera{anchor: followcam.Shot{SFEN: far}}
	for range followLostLimit - 1 {
		cam.shots = append(cam.shots, followcam.Shot{SFEN: far})
	}
	cam.shots = append(cam.shots, followcam.Shot{SFEN: back}, followcam.Shot{SFEN: back})
	s, _ := sessionFollowing(t, cam)
	if err := s.StartFollow(); err != nil {
		t.Fatalf("StartFollow: %v", err)
	}
	waitLong(t, "元の手順に足す", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return slices.Equal(s.study.MainLine(), []string{"7g7f"})
	})
	if s.follow.restarting() {
		t.Fatal("元の先端から繋がったのに候補が残っています")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.study.Nodes() {
		if n.Reset {
			t.Fatalf("仕切り直しました: %+v", s.study.Nodes())
		}
	}
}

// waitLong は cond が真になるまで待つ（見失いを数える周が 250ms ずつ挟まるので、`waitFor` より長く待つ）。
func waitLong(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s まで待ちましたが、そうなりませんでした", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
