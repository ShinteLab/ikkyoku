package app

import (
	"testing"

	"github.com/ShinteLab/ikkyoku/position"
)

// asahiAt53 は朝日杯の中継の録画の 53 手目（△2四角打）を指す前の局面（後手番。後手の駒台に角と歩 3 枚）。
const asahiAt53 = "ln7/1r3kg2/2pspgnps/p4p3/3p4l/PPP2BP1p/1SNPPPN2/2GKG1S1P/L6RL w b3p 53"

func asahiPos(t *testing.T, sfen string, moves ...string) *position.Position {
	t.Helper()
	p, err := position.FromFullSFEN(sfen)
	if err != nil {
		t.Fatalf("FromFullSFEN: %v", err)
	}
	got, ok := followReplay(p, moves)
	if !ok {
		t.Fatalf("%v を指せません", moves)
	}
	return got
}

// ⚠️ **差し替えた局面に、先端から取り合いの手を足して手番だけ違う形で行き着くなら「行き着く」と答えること**（2026-12-10）。
//
// 朝日杯の録画: 正しく足した △2四角打 のあと ▲同角 △同銀 ▲4六角打 と 3 手進んだ 1 枚が、△2四角打 を △2四銀 に
// 差し替えた局面と盤も駒台も同じ（違うのは手番だけ）。行き着かないと答えると、正しい △2四角打 を差し替えて手番が 1 つずれる。
func TestFollowTipReachesAsahiBishopTrade(t *testing.T) {
	tip := asahiPos(t, asahiAt53, "B*2d")
	alt := asahiPos(t, asahiAt53, "1c2d")
	if !followTipReaches(tip, alt) {
		t.Fatalf("先端（△2四角打）から ▲同角 △同銀 ▲4六角打 で行き着くのに、行き着かないと答えました")
	}
}

// ⚠️ **手番まで同じ局面・取らずに動く手が要る局面には「行き着く」と答えないこと**（駒台が違う形は
// `TestFollowRewindFromBaseAcrossFrames`。持ち駒の歩を打って盤の形だけ揃う）。
func TestFollowTipReachesRejects(t *testing.T) {
	tip := asahiPos(t, asahiAt53, "B*2d")
	// 取らずに動く手が要る（先端に ▲9五歩 を足した形。手番は違う）。
	if quiet := asahiPos(t, asahiAt53, "B*2d", "9f9e"); followTipReaches(tip, quiet) {
		t.Errorf("取らずに動く手でしか行き着かない局面に、行き着くと答えました")
	}
	// 手番まで同じ（▲同角 △同銀 で行き着く。こちらは `reachedFromTip` が見る）。
	if same := asahiPos(t, asahiAt53, "B*2d", "4f2d", "1c2d"); followTipReaches(tip, same) {
		t.Errorf("手番まで同じ局面に、手番だけ違う形で行き着くと答えました")
	}
}
