package app

// studymoves.go（手の木を動かす操作）のテスト。2026-12-06 に studyservice_test.go から分けた。

import (
	"strings"
	"testing"
)

// 指すと盤・手番・手順・合法手がまとめて追随すること。
func TestStudyServicePlay(t *testing.T) {
	s := adopted(t)
	st, err := s.Play("7g7f")
	if err != nil {
		t.Fatalf("Play: %v", err)
	}
	if st.Ply != 1 || len(st.Nodes) != 1 {
		t.Fatalf("手順が記録されていません: ply=%d moves=%+v", st.Ply, st.Nodes)
	}
	if st.Nodes[0].Text != "▲７六歩" {
		t.Errorf("手順の表記 = %q, want %q", st.Nodes[0].Text, "▲７六歩")
	}
	if st.Turn != 2 {
		t.Errorf("手番 = %d, want 2（後手番）", st.Turn)
	}
	// **合法手は進めたあとの局面のもの。** 根のままだと嘘の移動先が光る。
	for _, m := range st.Legal {
		if m.USI == "7g7f" {
			t.Fatal("動かしたはずの手がまだ合法手に入っています")
		}
	}
	// ⚠️ **盤の SFEN も追随すること**（根を描き続けると、指したのに動かないように見える）。
	if !strings.HasPrefix(st.BoardSFEN, "lnsgkgsnl/1r5b1/ppppppppp/9/9/2P6/") {
		t.Errorf("盤が進んでいません: %q", st.BoardSFEN)
	}

	if _, err := s.Play("7f7e"); err == nil {
		t.Error("後手番なのに先手の手が指せました")
	}
}

// 直前の手（`LastMove`）は**今見ている局面に至った手**で、根では nil（2026-10-07）。
//
// ⚠️ **戻って見ているときは、その局面の手に替わること** —— 本譜の最後の手のままだと、
// 盤に出ている局面と塗っているマスが食い違う。⚠️ **座標は局面の向き**（7g は 7 筋 7 段）。
func TestStudyServiceLastMove(t *testing.T) {
	s := adopted(t)
	if st := s.State(); st.LastMove != nil {
		t.Fatalf("根なのに直前の手があります: %+v", st.LastMove)
	}
	if _, err := s.Play("7g7f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	st, err := s.Play("3c3d")
	if err != nil {
		t.Fatalf("Play: %v", err)
	}
	// 3c3d: 3 筋（file 6）の 3 段（rank 2）→ 4 段（rank 3）。
	if m := st.LastMove; m == nil || m.FromRank != 2 || m.FromFile != 6 || m.ToRank != 3 || m.ToFile != 6 {
		t.Fatalf("直前の手 = %+v, want 3c3d（rank 2→3, file 6）", m)
	}
	// 1 手目へ戻ると 7g7f（file 2 の rank 6 → 5）。
	back, err := s.GoTo(st.Line[1])
	if err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	if m := back.LastMove; m == nil || m.FromRank != 6 || m.FromFile != 2 || m.ToRank != 5 || m.ToFile != 2 {
		t.Fatalf("戻ったときの直前の手 = %+v, want 7g7f", m)
	}
	root, err := s.GoTo(0)
	if err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	if root.LastMove != nil {
		t.Fatalf("根へ戻ったのに直前の手が残っています: %+v", root.LastMove)
	}
}

// 戻る操作の使い分け。**GoTo は手順を消さない / DropFrom は消す。**
func TestStudyServiceGoToAndDropFrom(t *testing.T) {
	s := adopted(t)
	for _, m := range []string{"7g7f", "3c3d"} {
		if _, err := s.Play(m); err != nil {
			t.Fatalf("Play(%s): %v", m, err)
		}
	}
	st, err := s.GoTo(1)
	if err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	if st.Ply != 1 || len(st.Nodes) != 2 {
		t.Errorf("GoTo で手順が消えました: ply=%d moves=%d", st.Ply, len(st.Nodes))
	}
	if strings.Join(st.Played, " ") != "7g7f" {
		t.Errorf("Played = %v（先の手を渡さないこと）", st.Played)
	}

	// **1 手目から下を消す。** 戻って見ている最中でも、消える範囲は押した手で決まる。
	st, err = s.DropFrom(1)
	if err != nil {
		t.Fatalf("DropFrom: %v", err)
	}
	if st.Ply != 0 || len(st.Nodes) != 0 {
		t.Errorf("DropFrom で消えていません: ply=%d moves=%d", st.Ply, len(st.Nodes))
	}
	if _, err := s.DropFrom(1); err == nil {
		t.Error("無い手を消せました")
	}
}

// 何も採っていなければ手は指せない（**エラーで、落ちないこと**）。
func TestStudyServicePlayWithoutPosition(t *testing.T) {
	s := NewStudyService(NewPositionService())
	if _, err := s.Play("7g7f"); err == nil {
		t.Error("局面が無いのに指せました")
	}
	st := s.State()
	if st.Loaded {
		t.Error("局面が無いのに Loaded です")
	}
	if st.Legal == nil || st.Nodes == nil || st.Played == nil {
		t.Error("空でも配列を返すこと（フロントが null を踏む）")
	}
}

// 候補手の読み筋を枝として足せること（解析タブの候補手の右クリック）。
//
// ⚠️ **足しただけで今見ている局面が動かないこと。** 動くと走っている解析が
// 別の局面のものになり、候補を続けて足せない。
func TestStudyServiceAddLine(t *testing.T) {
	s := adopted(t)
	if _, err := s.Play("7g7f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	at := s.State().CurrentID

	got, err := s.AddLine("e1", []string{"3c3d", "2g2f"})
	if err != nil {
		t.Fatalf("AddLine: %v", err)
	}
	if got.Added != 2 || got.FirstID == 0 {
		t.Fatalf("枝が生えていません: %+v", got)
	}
	if got.State.CurrentID != at {
		t.Errorf("足しただけで局面が動きました: %d -> %d", at, got.State.CurrentID)
	}
	// **見ている局面は動かないが、経路（＝この先どう続くか）はそこへ伸びる。**
	// ⚠️ 続きが他に無いのだから、それが今の経路になるのが正しい
	// （連続解析もそこを辿る）。**カーソルが動いていないことと混同しないこと。**
	if got.State.Ply != 1 || len(got.State.Line) != 4 {
		t.Errorf("経路がおかしい: ply=%d line=%+v", got.State.Ply, got.State.Line)
	}
}

// ⚠️ **候補が本譜と同じ手なら枝を増やさないこと**（食い違うところまで辿る）。
func TestStudyServiceAddLineFollowsMainLine(t *testing.T) {
	s := adopted(t)
	for _, mv := range []string{"7g7f", "3c3d"} {
		if _, err := s.Play(mv); err != nil {
			t.Fatalf("Play %s: %v", mv, err)
		}
	}
	if _, err := s.GoTo(0); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	got, err := s.AddLine("e1", []string{"7g7f", "3c3d"})
	if err != nil {
		t.Fatalf("AddLine: %v", err)
	}
	if got.Added != 0 || got.FirstID != 0 {
		t.Errorf("同じ手順で枝が増えました: %+v", got)
	}
	if len(got.State.Nodes) != 2 {
		t.Errorf("節点が増えました: %+v", got.State.Nodes)
	}
}

// ⚠️ **枝を消しても、他の枝と本譜は残ること**（消えるのは子孫だけ）。
func TestStudyServiceDropFromKeepsSiblings(t *testing.T) {
	s := adopted(t)
	if _, err := s.Play("7g7f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	got, err := s.AddLine("e1", []string{"3c3d"})
	if err != nil {
		t.Fatalf("AddLine: %v", err)
	}
	branch := got.FirstID
	other, err := s.AddLine("e1", []string{"8c8d"})
	if err != nil {
		t.Fatalf("AddLine: %v", err)
	}

	st, err := s.DropFrom(branch)
	if err != nil {
		t.Fatalf("DropFrom: %v", err)
	}
	if len(st.Nodes) != 2 {
		t.Fatalf("消しすぎ/消し足りません: %+v", st.Nodes)
	}
	for _, n := range st.Nodes {
		if n.ID == branch {
			t.Errorf("消えていません: %+v", n)
		}
	}
	if _, err := s.GoTo(other.FirstID); err != nil {
		t.Errorf("兄弟の枝まで消えました: %v", err)
	}
}

// TestStudyServiceAddLineSource は**誰が言った手か**が手順に残ることを固定する
// （2026-08-14）。枝は「エンジンがそう読んだ」だけの手なので、**本譜と同じ
// 見た目で並ぶとどれが誰の読み筋か分からない**（手順リストで色の丸になる）。
func TestStudyServiceAddLineSource(t *testing.T) {
	s := adopted(t)
	got, err := s.AddLine("engine-1", []string{"7g7f", "3c3d"})
	if err != nil {
		t.Fatalf("AddLine: %v", err)
	}
	found := false
	for _, n := range got.State.Nodes {
		if n.ID == got.FirstID {
			found = true
			if len(n.Sources) != 1 || n.Sources[0] != "engine-1" {
				t.Errorf("Sources = %v, want [engine-1]", n.Sources)
			}
		}
	}
	if !found {
		t.Fatalf("足した節点が見つかりません: %+v", got)
	}
}

// エンジンに指し継がせる口（2026-09-14。候補手の右クリック →「手順を指す」）。
//
// ⚠️ **見ているのは「1 手ごとに呼べる形になっているか」。** 自動で指し継ぐ側は
// **done のたびにこれを 1 回ずつ呼ぶ**ので、ここが「進んだ局面」と「次の合法手」を
// まとめて返さないと、次の 1 手を考えさせる局面が作れない。
func TestStudyServicePlayLine(t *testing.T) {
	s := adopted(t)
	st, err := s.PlayLine("e1", "7g7f", true)
	if err != nil {
		t.Fatalf("PlayLine: %v", err)
	}
	if st.Ply != 1 || st.CurrentID == 0 {
		t.Fatalf("指した手へ進んでいません: ply=%d id=%d", st.Ply, st.CurrentID)
	}
	// **誰が挙げた手かが残ること**（手順リストの色の丸）。
	if len(st.Nodes) != 1 || len(st.Nodes[0].Sources) != 1 || st.Nodes[0].Sources[0] != "e1" {
		t.Errorf("Sources = %+v, want [e1]", st.Nodes)
	}
	// **次の 1 手を考えさせられること**（合法手が後手のものになっている）。
	if st.Turn != 2 || len(st.Legal) == 0 {
		t.Errorf("次の局面になっていません: turn=%d legal=%d", st.Turn, len(st.Legal))
	}

	// ⚠️ **2 手目は頭にしない**（毎手立てると手順が階段になる）。
	if _, err := s.PlayLine("e1", "3c3d", false); err != nil {
		t.Fatalf("PlayLine 2: %v", err)
	}

	// 指せない手は断ること（**そのとき局面を壊さない**）。
	if _, err := s.PlayLine("e1", "5i5a", false); err == nil {
		t.Error("指せない手が通りました")
	}
	if got := s.State(); got.Ply != 2 {
		t.Errorf("断ったのに局面が動きました: ply=%d", got.Ply)
	}
}

// 何も採っていなければ指し継げない（**エラーで、落ちないこと**）。
func TestStudyServicePlayLineWithoutPosition(t *testing.T) {
	s := NewStudyService(NewPositionService())
	if _, err := s.PlayLine("e1", "7g7f", true); err == nil {
		t.Error("局面が無いのに指せました")
	}
}
