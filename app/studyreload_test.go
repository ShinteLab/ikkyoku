package app

// studyreload.go（棋譜の取り直し）のテスト。2026-12-06 に studyservice_test.go から分けた。

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ShinteLab/ikkyoku/analyze"
	"github.com/ShinteLab/ikkyoku/position"
)

// kifuServer は中身を差し替えられる .kif の配信元（再読み込みのテスト用）。
//
// **同じ URL の中身が変わる**のが中継の .kif そのものなので、そこを再現する。
func kifuServer(t *testing.T, body *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, *body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// 再読み込みで手順が伸び、**それまでの解析結果（評価値）が残る**こと。
//
// ⚠️ **ここが崩れると、1 手進むたびに折れ線が消える**（中継を追う使い方が壊れる）。
func TestStudyServiceReloadKifuKeepsEvals(t *testing.T) {
	body := kifuHead + "   1 ７六歩(77)\n   2 ３四歩(33)\n"
	srv := kifuServer(t, &body)

	s := NewStudyService(NewPositionService())
	if _, err := s.LoadKifuURL(srv.URL + "/live.kif"); err != nil {
		t.Fatalf("LoadKifuURL: %v", err)
	}
	if s.State().SourceURL == "" {
		t.Fatal("取得元が記録されていません（再読み込みのボタンが出ない）")
	}
	// ⚠️ **最終手まで進めておく**（読み込んだ直後は開始局面を見ている）。
	// 中継を追っている状態をここで作る。
	line := s.State().Line
	last := line[len(line)-1]
	if _, err := s.GoTo(last); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	// 2 手目まで解析した、という状態を作る。
	target, err := s.analyzeTarget()
	if err != nil {
		t.Fatalf("analyzeTarget: %v", err)
	}
	for ply := 0; ply <= 2; ply++ {
		s.recordEval(target.Epoch, ply, "e1", "エンジン", analyze.Score{CP: 10 * ply}, 12)
	}

	// 中継が進んだ（頭は同じで、後ろに 2 手足された）。
	body = kifuHead + "   1 ７六歩(77)\n   2 ３四歩(33)\n   3 ２六歩(27)\n   4 ８四歩(83)\n"
	load, err := s.ReloadKifu()
	if err != nil {
		t.Fatalf("ReloadKifu: %v", err)
	}
	// ⚠️ **伸びただけなら断りを出さないこと**（中継は 1 手ごとに伸びる）。
	if load.Note != "" {
		t.Errorf("食い違っていないのに差し替えの断りが出ています: %s", load.Note)
	}
	if len(load.State.Nodes) != 4 {
		t.Fatalf("最新の手順が載っていません: %+v", load.State.Nodes)
	}
	// ⚠️ **見ている位置は動かさないこと**（2026-08-19）。**最後の手を見ていても
	// 伸びた先へは進まない** —— どこを見ているかはユーザーが選んだ状態で、
	// 取り直しは「URL の側を正にする」操作でしかない。
	if load.State.CurrentID != last || load.State.Ply != 2 {
		t.Errorf("取り直しで選択が動いています: cur=%d ply=%d (want cur=%d ply=2)",
			load.State.CurrentID, load.State.Ply, last)
	}
	// **解析結果はそのまま**（3 点とも残っていること）。
	g := s.Evals()
	if len(g.Series) != 1 || len(g.Series[0].Points) != 3 {
		t.Fatalf("評価値が残っていません: %+v", g.Series)
	}
	if s.State().SourceURL == "" {
		t.Error("取り直したあとに取得元が消えています")
	}
}

// 食い違ったら**URL の手順を本譜にし、それまでの手順は枝として残す**こと。
//
// ⚠️ **消さないのが要点**（2026-08-13。枝が入るまでは捨てていた）。
// 評価値も節点に紐づいているので、**枝へ戻ればそのまま出る**。
func TestStudyServiceReloadKifuReplacesDivergedMoves(t *testing.T) {
	body := kifuHead + "   1 ７六歩(77)\n   2 ３四歩(33)\n"
	srv := kifuServer(t, &body)

	s := NewStudyService(NewPositionService())
	if _, err := s.LoadKifuURL(srv.URL + "/live.kif"); err != nil {
		t.Fatalf("LoadKifuURL: %v", err)
	}
	target, err := s.analyzeTarget()
	if err != nil {
		t.Fatalf("analyzeTarget: %v", err)
	}
	for ply := 0; ply <= 2; ply++ {
		s.recordEval(target.Epoch, ply, "e1", "エンジン", analyze.Score{CP: 10 * ply}, 12)
	}

	// 2 手目が別の手だった（＝こちらが持っていた手順が誤り）。
	body = kifuHead + "   1 ７六歩(77)\n   2 ８四歩(83)\n"
	load, err := s.ReloadKifu()
	if err != nil {
		t.Fatalf("ReloadKifu: %v", err)
	}
	if load.Note == "" {
		t.Error("差し替えたことが出ていません（黙って本譜が変わる）")
	}
	st := load.State
	// **本譜は URL のもの**（今見ている経路もそちら）。
	if len(st.Line) != 3 {
		t.Fatalf("本譜が 2 手になっていません: %+v", st.Line)
	}
	var main, branch *position.Node
	for i := range st.Nodes {
		n := &st.Nodes[i]
		if n.USI == "8c8d" {
			main = n
		}
		if n.USI == "3c3d" {
			branch = n
		}
	}
	if main == nil || !main.Main {
		t.Fatalf("URL の手が本譜になっていません: %+v", st.Nodes)
	}
	// ⚠️ **前の手順が消えていないこと**（枝として残る）。
	if branch == nil || branch.Main {
		t.Fatalf("前の手順が消えました: %+v", st.Nodes)
	}
	// 一致していた 1 手目までの評価値は今の経路に出る（**枝の点は混ぜない**）。
	g := s.Evals()
	if len(g.Series) != 1 {
		t.Fatalf("折れ線が消えました: %+v", g.Series)
	}
	if n := len(g.Series[0].Points); n != 2 {
		t.Fatalf("今の経路の点だけになっていません: %d点 %+v", n, g.Series[0].Points)
	}
	// ⚠️ **枝へ戻せば、そちらに付けた評価値がそのまま出ること**（消していない）。
	if _, err := s.GoTo(branch.ID); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	if n := len(s.Evals().Series[0].Points); n != 3 {
		t.Errorf("枝の評価値が消えました: %d点", n)
	}
}

// 枝を見ている最中に取り直しても、**選択がそこから動かない**こと（2026-08-19）。
//
// ⚠️ **これが壊れていた。** 「最後の手を見ていたか」を深さ
// （`Ply() >= len(MainLine())`）だけで見ていたので、**枝は本譜より深くなり得る**
// ぶん「最後の手」と誤判定され、**本譜の終わりへ飛ばされていた**。
func TestStudyServiceReloadKifuKeepsBranchSelection(t *testing.T) {
	body := kifuHead + "   1 ７六歩(77)\n   2 ３四歩(33)\n   3 ２六歩(27)\n"
	srv := kifuServer(t, &body)

	s := NewStudyService(NewPositionService())
	if _, err := s.LoadKifuURL(srv.URL + "/live.kif"); err != nil {
		t.Fatalf("LoadKifuURL: %v", err)
	}
	// 1 手目まで戻って別の手を指す（＝**本譜より深い枝**に居る状態）。
	if _, err := s.GoTo(s.State().Line[1]); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	for _, mv := range []string{"8c8d", "2g2f"} {
		if _, err := s.Play(mv); err != nil {
			t.Fatalf("Play(%s): %v", mv, err)
		}
	}
	at := s.State().CurrentID

	// 中継が 1 手進んだ。
	body = kifuHead + "   1 ７六歩(77)\n   2 ３四歩(33)\n   3 ２六歩(27)\n   4 ８四歩(83)\n"
	load, err := s.ReloadKifu()
	if err != nil {
		t.Fatalf("ReloadKifu: %v", err)
	}
	if load.State.CurrentID != at {
		t.Errorf("枝を見ていたのに選択が動きました: cur=%d (want %d)", load.State.CurrentID, at)
	}
}

// URL から読んでいない局面では取り直せないこと（理由を返して局面は壊さない）。
func TestStudyServiceReloadKifuWithoutSource(t *testing.T) {
	s := adopted(t)
	load, err := s.ReloadKifu()
	if err == nil {
		t.Fatal("取得元が無いのにエラーになりませんでした")
	}
	if !load.State.Loaded {
		t.Errorf("失敗したのに局面が消えています: %+v", load.State)
	}
	if load.State.SourceURL != "" {
		t.Errorf("撮った局面に取得元が付いています: %q", load.State.SourceURL)
	}
}

// 取れなかったときは今の手順を壊さないこと（**中継が落ちても検討は続けられる**）。
func TestStudyServiceReloadKifuKeepsMovesOnError(t *testing.T) {
	body := kifuHead + "   1 ７六歩(77)\n   2 ３四歩(33)\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	s := NewStudyService(NewPositionService())
	if _, err := s.LoadKifuURL(srv.URL + "/live.kif"); err != nil {
		t.Fatalf("LoadKifuURL: %v", err)
	}
	body = "これは棋譜ではありません"
	load, err := s.ReloadKifu()
	if err == nil {
		t.Fatal("棋譜でない中身でエラーになりませんでした")
	}
	if len(load.State.Nodes) != 2 || len(load.State.Line) != 3 {
		t.Errorf("失敗したのに手順が壊れています: %+v", load.State)
	}
}
