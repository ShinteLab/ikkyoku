package app

import (
	"strings"
	"testing"
)

const hirateBoard = "lnsgkgsnl/1r5b1/ppppppppp/9/9/9/PPPPPPPPP/1B5R1/LNSGKGSNL"

// adopted は初期局面を採った StudyService を返す。
func adopted(t *testing.T) *StudyService {
	t.Helper()
	pos := NewPositionService()
	if _, err := pos.Load(hirateBoard); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := pos.SetTurn(1); err != nil { // 先手番
		t.Fatalf("SetTurn: %v", err)
	}
	study := NewStudyService(pos)
	if _, err := study.Adopt(); err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	return study
}

// adoptedFrom は**指定した盤面**を採った解析タブを返す（途中の局面を根にする用）。
func adoptedFrom(t *testing.T, board string) *StudyService {
	t.Helper()
	pos := NewPositionService()
	if _, err := pos.Load(board); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := pos.SetTurn(2); err != nil { // 後手番
		t.Fatalf("SetTurn: %v", err)
	}
	study := NewStudyService(pos)
	if _, err := study.Adopt(); err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	return study
}

// 採った直後は根に居て、合法手が出ていること。
// **合法手が出ないと、盤を押しても何も光らない**（画面が死んで見える）。
func TestStudyServiceAdoptHasLegalMoves(t *testing.T) {
	st := adopted(t).State()
	if !st.Loaded {
		t.Fatal("採ったのに Loaded が false です")
	}
	if st.Ply != 0 || len(st.Nodes) != 0 {
		t.Errorf("採った直後に手順があります: ply=%d moves=%+v", st.Ply, st.Nodes)
	}
	if len(st.Legal) != 30 {
		t.Errorf("合法手 = %d, want 30", len(st.Legal))
	}
	if st.LegalError != "" {
		t.Errorf("LegalError = %q", st.LegalError)
	}
	if st.RootSFEN != st.SFEN {
		t.Errorf("根に居るのに RootSFEN(%q) と SFEN(%q) が違います", st.RootSFEN, st.SFEN)
	}
}

// ⚠️ **解析に渡すのは「根 + そこまでの手順」。** 組み立て直した 1 つの SFEN を
// 渡すと、千日手と連続王手をエンジンが判定できない。
//
// **Current は別に返すこと** —— 手を進めても根は変わらないので、根で
// 「局面が変わった」を判定すると**前の手の評価値が今の盤の上に残る。**
func TestStudyServiceAnalyzeTarget(t *testing.T) {
	s := adopted(t)
	root, err := s.analyzeTarget()
	if err != nil {
		t.Fatalf("analyzeTarget: %v", err)
	}
	if len(root.Moves) != 0 {
		t.Errorf("根なのに手順があります: %v", root.Moves)
	}
	if root.Current != root.Root {
		t.Errorf("根なのに Current(%q) と Root(%q) が違います", root.Current, root.Root)
	}

	for _, m := range []string{"7g7f", "3c3d"} {
		if _, err := s.Play(m); err != nil {
			t.Fatalf("Play(%s): %v", m, err)
		}
	}
	got, err := s.analyzeTarget()
	if err != nil {
		t.Fatalf("analyzeTarget: %v", err)
	}
	if got.Root != root.Root {
		t.Errorf("根が動いています: %q -> %q", root.Root, got.Root)
	}
	if strings.Join(got.Moves, " ") != "7g7f 3c3d" {
		t.Errorf("Moves = %v", got.Moves)
	}
	if got.Current == got.Root {
		t.Error("手を進めたのに Current が根のままです（結果が消えなくなる）")
	}
}

// 採り直したら手順ごと入れ替わること。**前の局面の手順を引き継がない。**
func TestStudyServiceAdoptResetsMoves(t *testing.T) {
	pos := NewPositionService()
	if _, err := pos.Load(hirateBoard); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := pos.SetTurn(1); err != nil {
		t.Fatalf("SetTurn: %v", err)
	}
	s := NewStudyService(pos)
	if _, err := s.Adopt(); err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if _, err := s.Play("7g7f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	st, err := s.Adopt()
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if st.Ply != 0 || len(st.Nodes) != 0 {
		t.Errorf("採り直したのに手順が残っています: ply=%d moves=%+v", st.Ply, st.Nodes)
	}
}

const kifuHead = "先手：先手太郎\n後手：後手花子\n手数----指手---------消費時間--\n"

// ---- study:changed（別ウィンドウとの連動の土台。2026-09-08）----------------

// studyEvents は流れたイベントを控える（`Emit` の差し込み先）。
type studyEvents struct {
	names []string
	revs  []int
	last  StudyState
}

func (e *studyEvents) emit(name string, data any) {
	e.names = append(e.names, name)
	st, _ := data.(StudyState)
	e.revs = append(e.revs, st.Rev)
	e.last = st
}

// watched は Emit を差し込んだ StudyService を返す。
func watched(t *testing.T) (*StudyService, *studyEvents) {
	t.Helper()
	s := adopted(t)
	ev := &studyEvents{}
	s.Emit = ev.emit
	return s, ev
}

// ⚠️ **変えたら必ず知らせること。** これが無いと、別ウィンドウは
// 「自分が呼んでいない変更」に気づけない（連動の土台そのもの）。
// ⚠️ **rev が進むこと**も見ている —— 受け取る側は「既に描いた版より新しいときだけ
// 描く」で古いイベントを弾くので、進まないと**2 回目以降が全部捨てられる**。
func TestStudyServicePublishesOnChange(t *testing.T) {
	s, ev := watched(t)
	st, err := s.Play("7g7f")
	if err != nil {
		t.Fatalf("Play: %v", err)
	}
	if len(ev.names) != 1 || ev.names[0] != "study:changed" {
		t.Fatalf("流れたイベント = %v, want [study:changed]", ev.names)
	}
	// ⚠️ **戻り値とイベントは同じ版であること。** 食い違うと、呼んだ窓と
	// 別の窓が違う局面を描く。
	if ev.last.Rev != st.Rev {
		t.Errorf("イベントの rev = %d, 戻り値の rev = %d（同じであること）", ev.last.Rev, st.Rev)
	}
	if ev.last.SFEN != st.SFEN {
		t.Errorf("イベントの SFEN = %q, 戻り値 = %q", ev.last.SFEN, st.SFEN)
	}

	before := st.Rev
	next, err := s.Play("3c3d")
	if err != nil {
		t.Fatalf("Play: %v", err)
	}
	if next.Rev <= before {
		t.Errorf("rev が進んでいません: %d → %d", before, next.Rev)
	}
	if len(ev.names) != 2 {
		t.Errorf("イベントの数 = %d, want 2", len(ev.names))
	}
}

// ⚠️ **失敗したら出さないこと。** 状態は変わっていないので、出すと
// 全部の窓が同じ絵を描き直すだけになる。
func TestStudyServiceNoPublishOnError(t *testing.T) {
	s, ev := watched(t)
	if _, err := s.Play("5e5d"); err == nil { // 5e には駒が居ない
		t.Fatal("指せない手が通りました")
	}
	if len(ev.names) != 0 {
		t.Errorf("失敗したのにイベントが流れました: %v", ev.names)
	}
	if _, err := s.GoTo(999); err == nil { // 無い節点
		t.Fatal("無い節点へ行けました")
	}
	if len(ev.names) != 0 {
		t.Errorf("失敗したのにイベントが流れました: %v", ev.names)
	}
}

// ⚠️ **読むだけでは rev を進めないこと**（進めると全部の窓が無駄に描き直す）。
func TestStudyServiceStateDoesNotBumpRev(t *testing.T) {
	s, ev := watched(t)
	first := s.State().Rev
	for i := 0; i < 3; i++ {
		if got := s.State().Rev; got != first {
			t.Fatalf("State を呼んだだけで rev が動きました: %d → %d", first, got)
		}
	}
	if len(ev.names) != 0 {
		t.Errorf("読んだだけでイベントが流れました: %v", ev.names)
	}
}

// ⚠️ **Emit が nil でも動くこと**（設計原則3）。イベントを捨てても、
// 呼んだ窓は戻り値で描けるので今までどおり動く。
func TestStudyServiceWithoutEmitter(t *testing.T) {
	s := adopted(t) // Emit は nil のまま
	if _, err := s.Play("7g7f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	if s.State().Ply != 1 {
		t.Error("Emit が無いと手が進みません")
	}
}
