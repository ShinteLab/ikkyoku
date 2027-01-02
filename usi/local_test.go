package usi

import (
	"context"
	"testing"

	shogi "github.com/ShinteLab/engine"
)

const startpos = "sfen lnsgkgsnl/1r5b1/ppppppppp/9/9/9/PPPPPPPPP/1B5R1/LNSGKGSNL b - 1"

// searchStart は初期局面を読み、届いた一番深い深さと、読んだノード数を返す。
func searchStart(t *testing.T, e *localEngine) (depth int, nodes int64) {
	t.Helper()
	b, err := shogi.NewBoard(startpos)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.GetBestContext(context.Background(), b, func(i shogi.Info) {
		depth, nodes = i.Depth, i.Nodes
	}); err != nil {
		t.Fatal(err)
	}
	return depth, nodes
}

// **宣言した設定だけを、範囲に収めて受けること。**
// ⚠️ **Threads を宣言しないこと**（Lazy SMP は worker が panic するとアプリごと落ちる。`usi/AGENTS.md`）。
func TestLocalOptions(t *testing.T) {
	e := newLocalEngine()
	var names []string
	for _, o := range e.Options() {
		names = append(names, o.Name)
	}
	if len(names) != 3 || names[0] != hashOption || names[1] != depthLimitOption || names[2] != multiPVOption {
		t.Errorf("宣言 = %v", names)
	}
	for _, tc := range []struct {
		name, value string
		want        localSettings
	}{
		{hashOption, "64", localSettings{hashMB: 64, multiPV: 1}},
		{hashOption, "99999999999999999999", localSettings{hashMB: 1024, multiPV: 1}},
		{hashOption, "0", localSettings{hashMB: 1, multiPV: 1}},
		{depthLimitOption, " 5 ", localSettings{hashMB: 16, depthLimit: 5, multiPV: 1}},
		{depthLimitOption, "-1", localSettings{hashMB: 16, multiPV: 1}},
		{multiPVOption, "3", localSettings{hashMB: 16, multiPV: 3}},
		{multiPVOption, "abc", localSettings{hashMB: 16, multiPV: 1}},
		{"Threads", "8", localSettings{hashMB: 16, multiPV: 1}},
	} {
		e := newLocalEngine()
		e.SetOption(tc.name, tc.value)
		if e.set != tc.want {
			t.Errorf("SetOption(%q, %q) → %+v, want %+v", tc.name, tc.value, e.set, tc.want)
		}
	}
}

// **DepthLimit で止まり、変えたら次の探索から効くこと。**
func TestLocalDepthLimit(t *testing.T) {
	e := newLocalEngine()
	for _, want := range []string{"2", "3"} {
		e.SetOption(depthLimitOption, want)
		if got, _ := searchStart(t, e); got != int(want[0]-'0') {
			t.Errorf("DepthLimit %s なのに深さ %d まで読んだ", want, got)
		}
	}
}

// **置換表は使い回し、usinewgame のあとの最初の探索で消すこと。**
//
// ⚠️ 消えていないと、**前の局面の読みを引きずった評価値**になる（設計原則1）。消えたかどうかは
// ノード数で分かる（同じ局面を同じ深さまで読むので、表が空なら毎回同じ・残っていれば減る）。
func TestLocalTableClearedOnNewGame(t *testing.T) {
	e := newLocalEngine()
	e.SetOption(hashOption, "1")
	e.SetOption(depthLimitOption, "4")

	_, first := searchStart(t, e)
	table := e.table
	if _, again := searchStart(t, e); again >= first {
		t.Errorf("置換表を使い回していない: %d → %d ノード", first, again)
	}
	e.NewGame()
	if _, fresh := searchStart(t, e); fresh != first {
		t.Errorf("usinewgame のあとも前の読みが残っている: %d → %d ノード", first, fresh)
	}
	if e.table != table {
		t.Error("大きさが同じなのに置換表を作り直している")
	}
	e.SetOption(hashOption, "2")
	searchStart(t, e)
	if e.table == table || e.tableMB != 2 {
		t.Errorf("USI_Hash を変えても置換表が変わらない（%d MB）", e.tableMB)
	}
}

// **探索中に設定と usinewgame が来ても、走っている探索には混ざらず、次から効くこと。**
func TestLocalSettingsDuringSearch(t *testing.T) {
	e := newLocalEngine()
	e.SetOption(hashOption, "1")
	e.SetOption(depthLimitOption, "4")
	b, err := shogi.NewBoard(startpos)
	if err != nil {
		t.Fatal(err)
	}
	depth := 0
	if _, err := e.GetBestContext(context.Background(), b, func(i shogi.Info) {
		if depth == 0 { // 最初の深さが届いたところ（＝探索中）で変える
			e.SetOption(depthLimitOption, "2")
			e.SetOption(hashOption, "2")
			e.NewGame()
		}
		depth = i.Depth
	}); err != nil {
		t.Fatal(err)
	}
	if depth != 4 || e.tableMB != 1 {
		t.Errorf("走っている探索に混ざった: 深さ %d・%d MB", depth, e.tableMB)
	}
	if got, _ := searchStart(t, e); got != 2 || e.tableMB != 2 {
		t.Errorf("次の探索に効いていない: 深さ %d・%d MB", got, e.tableMB)
	}
}
