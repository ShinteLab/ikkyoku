package app

// 打ってすぐ取られた駒の種類が決まらないとき（2026-12-10。中継の録画で見た形を、架空の手順に置き換えたもの）。
//
// △1六歩 のあと ▲1五歩打 △同香 ▲1八歩打 △6五歩 と進んだ。▲1五歩打 △同香 のあとの 1 枚は、打った駒がもう盤に無いので
// ▲1五歩打 △同香 と ▲1五角打 △同香 のどちらでも説明が付く（違うのは持ち駒だけ）。以前はこれを「盤面は変わっていません」に
// 倒して待ち、▲1八歩打 まで進んだ 1 枚を先端から浅く ▲1八歩打 △1五香 の 2 手で説明して手番がずれ、次の △6五歩 を
// ▲6五角打 △同歩 で埋めた。

import (
	"slices"
	"strings"
	"testing"
)

// madeUpLine は平手からの架空の 40 手（実際の対局の棋譜ではない。⚠️ **実際の棋譜をテストに置かないこと** —— 再配布になる）。
// 36 手目 △1六歩 までに角を持ち合い、先手の持ち駒が角と歩 2 枚になる。そのあとが見たい形:
// ▲1五歩打 △同香 ▲1八歩打 △6五歩。
var madeUpLine = strings.Fields(`7g7f 3c3d 2g2f 8c8d 2f2e 4a3b 8h2b+ 3a2b 7i8h 7a6b
1g1f 1c1d 2e2d 2c2d 2h2d P*2c 2d3d 2b3c 3d3f 1d1e 6i7h 6c6d 3i3h 6b6c 4g4f 5a4b 9g9f 9c9d 5i5h 4b5b
8h7g 7c7d 3h4g 8a7c 4i3h 1e1f P*1e 1a1e P*1h 6d6e`)

// madeUpAt36 は △1六歩（36 手目）のあとの局面を根にして追う解析タブ（本譜の手順はここから数える）。
func madeUpAt36(t *testing.T) *StudyService {
	t.Helper()
	return studyAt(t, hirateBoard+" b - 1", madeUpLine[:36]...)
}

// ⚠️ **打った駒がその答えの中ですぐ取られていて種類が決まらないなら、人に聞くこと**（「変わっていない」に倒さない・
// 見た目は比べない —— 打ったマスには取った駒が写っている）。
func TestFollowAutoAsksCapturedDrop(t *testing.T) {
	s := madeUpAt36(t)
	board := boardAfter(t, madeUpLine[:38]...)
	a, err := s.FollowAuto(board, evenConf(0.9), nil, nil)
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if len(a.Compare) > 0 {
		t.Fatalf("取られて盤に無い駒の見た目を比べるよう頼みました: %v", a.Compare)
	}
	if a.Applied || a.Pending || len(a.DropChoices) < 2 {
		t.Fatalf("打った駒が決まらないのに、人に聞いていません: kind=%s reason=%s applied=%v pending=%v choices=%v", a.Kind, a.Reason, a.Applied, a.Pending, a.DropChoices)
	}
	var pawn []string
	for _, c := range a.DropChoices {
		if slices.Equal(c.Moves, []string{"P*1e", "1a1e"}) {
			pawn = c.Moves
		}
	}
	if pawn == nil {
		t.Fatalf("▲1五歩打 △同香 が候補にありません: %+v", a.DropChoices)
	}
}

// ⚠️ **人に聞いているあいだに次の手が指されても、聞いた候補の先から説明が付くなら、先端から浅い別の答えを足さないこと**。
// ▲1八歩打 まで進んだ 1 枚は、先端からは ▲1八歩打 △1五香 の 2 手で一意に繋がる（手番がずれる元）。
func TestFollowAutoHoldsCapturedDropOffer(t *testing.T) {
	s := madeUpAt36(t)
	if _, err := s.FollowAuto(boardAfter(t, madeUpLine[:38]...), evenConf(0.9), nil, nil); err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	board := boardAfter(t, madeUpLine[:39]...)
	// 前提: 先端からは浅い 2 手で一意に繋がる。
	if p, err := probe(t, s, board, evenConf(0.9)); err != nil || len(p.Candidates) == 0 || !slices.Equal(p.Candidates[0].Moves, []string{"P*1h", "1a1e"}) {
		t.Fatalf("前提: 先端からは ▲1八歩打 △1五香 のはず: %+v（%v）", p, err)
	}
	for range 2 {
		a, err := s.FollowAuto(board, evenConf(0.9), nil, []PromoEvidence{})
		if err != nil {
			t.Fatalf("FollowAuto: %v", err)
		}
		if a.Applied || len(a.DropChoices) < 2 {
			t.Fatalf("聞いている候補を捨てて先端から足しました: kind=%s reason=%s pending=%v（本譜 %v）", a.Kind, a.Reason, a.Pending, mainLine(s))
		}
	}
	// 速い経路も決めずに 81 マスへ回す（変わったマスは 1一・1五・1六・1八）。
	a, err := s.FollowCells(cellIdx("1a", "1e", "1f", "1h"), nil, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || len(a.ReadCells) > 0 || a.NoMoves {
		t.Fatalf("速い経路が聞いている候補を飛ばして決めに行きました: applied=%v pending=%v read=%v noMoves=%v",
			a.Applied, a.Pending, a.ReadCells, a.NoMoves)
	}
	// 人が選べば、その先は先端から繋がる。
	if got, err := s.FollowChoose([]string{"P*1e", "1a1e"}); err != nil || !got.Applied {
		t.Fatalf("FollowChoose: %+v (%v)", got, err)
	}
	for range 2 {
		if _, err := s.FollowAuto(board, evenConf(0.9), nil, []PromoEvidence{}); err != nil {
			t.Fatalf("FollowAuto: %v", err)
		}
	}
	if want := madeUpLine[36:39]; !slices.Equal(mainLine(s), want) {
		t.Fatalf("本譜 = %v, want %v", mainLine(s), want)
	}
}

// ⚠️ **聞いた候補の先から説明が付かない 1 枚が来たら、聞くのをやめて今までどおり追うこと**（聞いた 1 枚が読み違いだった）。
func TestFollowAutoDropsCapturedDropOfferThatDoesNotExtend(t *testing.T) {
	s := madeUpAt36(t)
	if _, err := s.FollowAuto(boardAfter(t, madeUpLine[:38]...), evenConf(0.9), nil, nil); err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	// △1六歩 のあと実は ▲6八玉 だった（1五 に香が来たのは読み違い）。
	board := boardAfter(t, append(slices.Clone(madeUpLine[:36]), "5h6h")...)
	for range 2 {
		if _, err := s.FollowAuto(board, evenConf(0.9), nil, []PromoEvidence{}); err != nil {
			t.Fatalf("FollowAuto: %v", err)
		}
	}
	if got := mainLine(s); !slices.Equal(got, []string{"5h6h"}) {
		t.Fatalf("本譜 = %v, want [5h6h]", got)
	}
}

// setDropOffer は先端で打った駒を人に聞いている形を据える（clear は何も隠れていない 1 枚から聞いたか）。
func setDropOffer(s *StudyService, clear bool, cands ...[]string) {
	tip := s.mainTip()
	s.follow.smu.Lock()
	s.follow.dropOffer = &followDropOffer{tip: tip, cands: cands, clear: clear}
	s.follow.smu.Unlock()
}

// ⚠️ **手が覆った 1 枚から聞いた候補では聞き続けないこと**（2026-12-10。再生で、手が覆った 1 枚の ▲1二歩打 / ▲1二角打 を
// 掴んだまま、そのあとの手を 30 秒以上足さなかった）。
func TestFollowAutoDoesNotHoldOfferFromCoveredFrame(t *testing.T) {
	s := madeUpAt36(t)
	setDropOffer(s, false, []string{"P*1h"}, []string{"B*1h"})
	board := boardAfter(t, append(slices.Clone(madeUpLine[:36]), "P*1h", "1a1b")...)
	for range 2 {
		if _, err := s.FollowAuto(board, evenConf(0.9), nil, []PromoEvidence{}); err != nil {
			t.Fatalf("FollowAuto: %v", err)
		}
	}
	if got := mainLine(s); len(got) == 0 {
		t.Fatalf("覆った 1 枚から聞いた候補を掴んだまま、手を足しませんでした")
	}
}

// ⚠️ **続きの手が聞いている候補の触ったマスに触れるなら、聞くのをやめること**（候補の跡を消して辻褄を合わせただけ）。
// 読み違いの ▲1二歩打 を聞いているところへ ▲1五歩打 △同香 の 1 枚が来ると、▲1二歩打 の先からは △1二同香 ▲1五歩打 △1五香 で
// 説明が付いてしまう。
func TestFollowAutoStopsHoldingWhenRestErasesOffer(t *testing.T) {
	s := madeUpAt36(t)
	setDropOffer(s, true, []string{"P*1b"}, []string{"B*1b"})
	a, err := s.FollowAuto(boardAfter(t, madeUpLine[:38]...), evenConf(0.9), nil, nil)
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if !slices.ContainsFunc(a.DropChoices, func(c FollowChoice) bool { return slices.Equal(c.Moves, []string{"P*1e", "1a1e"}) }) {
		t.Fatalf("読み違いの候補を聞き続けました: kind=%s reason=%s choices=%v", a.Kind, a.Reason, a.DropChoices)
	}
}

// ---- 打った駒の読みが控えと食い違うとき（`followPendingContradicted`。2026-12-10）----------------------------
//
// ▲1八歩打 を指している途中の 1 枚を 81 マスで読み、1八 を角と読んで ▲1八角打 を控えた。次の止まった 1 枚では速い経路が
// 1八 を歩と読んだのに、答えの「▲1八歩打 / ▲1八角打」を控えで角打に絞り、角打で足した（実機の 38 手目）。

// madeUpBeforeP1h は ▲1五歩打 △同香 まで進め、81 マスの読みで ▲1八角打 を控えた解析タブ。
func madeUpBeforeP1h(t *testing.T) *StudyService {
	t.Helper()
	s := madeUpAt36(t)
	if _, err := s.followApply(madeUpLine[36:38], s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	s.setPending(&followPending{tip: s.mainTip(), moves: []string{"B*1h"}})
	return s
}

// ⚠️ **打った駒の種類で分かれたら、止まった 1 枚の読みが控えと食い違うときは控えで絞らないこと**（81 マスを読み直す）。
func TestFollowCellsDropReadOverridesPending(t *testing.T) {
	s := madeUpBeforeP1h(t)
	a := followCellsRead(t, s, cellIdx("1h"), false, madeUpLine[:39]...)
	if a.Applied || a.Pending {
		t.Fatalf("1八 を歩と読んだのに、控えの ▲1八角打 で進めました: %+v（本譜 %v・控え %v）", a, mainLine(s), s.pendingMoves())
	}
	if a.Kind != FollowUnreachable {
		t.Fatalf("81 マスを読み直す合図を返していません: kind=%s reason=%s", a.Kind, a.Reason)
	}
}

// ⚠️ **読みが控えと合うなら、今までどおり控えで進めること**（食い違ったときだけ読み直す）。
func TestFollowCellsDropReadAgreesWithPending(t *testing.T) {
	s := madeUpBeforeP1h(t)
	moves := append(slices.Clone(madeUpLine[:38]), "B*1h")
	a := followCellsRead(t, s, cellIdx("1h"), false, moves...)
	if !a.Applied || !slices.Equal(a.Moves, []string{"B*1h"}) {
		t.Fatalf("1八 を角と読み、控えとも合うのに足していません: %+v", a)
	}
}
