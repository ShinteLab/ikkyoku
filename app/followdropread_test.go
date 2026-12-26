package app

// 聞いている打った駒を、後の 1 枚の読みで決める（2026-12-10。`followDropRead`）。
//
// 中継の録画で見た形（手順は架空の `madeUpLine`。その 39 手目 ▲1八歩打）。先手の角が盤に無いので見た目で比べられず、歩か角かを人に聞いた。打った歩は 1八 に
// 残っていて、聞いたあとの 1 枚はどれも 1八 を先手の歩と読んでいたが、人は聞かれていることに気づかず、△6五歩 ▲6八玉 と
// 進んでから 3 手まとめて繋ぎ直し、順番を逆に足した。

import (
	"slices"
	"testing"
)

// madeUpAt38 は △1五同香（38 手目）までを根にして追う解析タブで、▲1八歩打 / ▲1八角打 を人に聞いているところ。
func madeUpAt38(t *testing.T) *StudyService {
	t.Helper()
	s := studyAt(t, hirateBoard+" b - 1", madeUpLine[:38]...)
	setDropOffer(s, true, []string{"P*1h"}, []string{"B*1h"})
	return s
}

// ⚠️ **聞いたあと、打ったマスを候補の駒と続けて読めたら、聞くのをやめてその駒で足すこと**（推測の印を付けて）。
// ⚠️ **1 枚目では決めないこと**（`dropReadFrames`）。
func TestFollowAutoDecidesDropFromLaterRead(t *testing.T) {
	s := madeUpAt38(t)
	board := boardAfter(t, madeUpLine[:39]...)
	a, err := s.FollowAuto(board, evenConf(0.95), nil, []PromoEvidence{})
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if a.Applied {
		t.Fatalf("1 枚目で決めました: %v", mainLine(s))
	}
	a, err = s.FollowAuto(board, evenConf(0.95), nil, []PromoEvidence{})
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if !a.Applied || !slices.Equal(mainLine(s), []string{"P*1h"}) {
		t.Fatalf("1八 を歩と 2 枚続けて読んだのに決めませんでした: kind=%s reason=%s choices=%v 本譜=%v", a.Kind, a.Reason, a.DropChoices, mainLine(s))
	}
	if !a.Guess {
		t.Errorf("読みで決めた手に推測の印がありません")
	}
	if s.follow.dropAsking() {
		t.Errorf("決めたのに聞き続けています")
	}
}

// ⚠️ **聞いているあいだに先の手が指されていても、打ったマスが読めれば決め、その先を正しい順で足すこと**（実機の 39〜41 手目）。
func TestFollowAutoDecidesDropThenAddsRest(t *testing.T) {
	s := madeUpAt38(t)
	board := boardAfter(t, madeUpLine[:40]...) // ▲1八歩打 △6五歩
	for range 4 {
		if _, err := s.FollowAuto(board, evenConf(0.95), nil, []PromoEvidence{}); err != nil {
			t.Fatalf("FollowAuto: %v", err)
		}
	}
	if want := madeUpLine[38:40]; !slices.Equal(mainLine(s), want) {
		t.Fatalf("本譜 = %v, want %v", mainLine(s), want)
	}
}

// ⚠️ **打ったマスの読みが確かでなければ、決めずに聞き続けること**（`dropReadMin`）。
func TestFollowAutoKeepsAskingWhenDropReadIsWeak(t *testing.T) {
	s := madeUpAt38(t)
	board := boardAfter(t, madeUpLine[:39]...)
	for range 3 {
		if _, err := s.FollowAuto(board, evenConf(0.6), nil, []PromoEvidence{}); err != nil {
			t.Fatalf("FollowAuto: %v", err)
		}
	}
	if got := mainLine(s); len(got) != 0 {
		t.Fatalf("確かでない読みで決めました: %v", got)
	}
}
