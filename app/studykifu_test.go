package app

// studykifu.go（棋譜を入れる口・新規対局）のテスト。2026-12-06 に studyservice_test.go から分けた。

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"
)

// 棋譜を貼り付けると指し手が全て載り、**見ているのは開始局面**であること。
//
// ⚠️ **最終手に置かないこと**（2026-08-18 に変えた）。棋譜を読むのは
// 「この対局を初手から解析する」ためで、連続解析の始点は**今見ている手**なので、
// 最終手に置くと押す前に必ず戻る操作が要る。
func TestStudyServiceLoadKifu(t *testing.T) {
	s := NewStudyService(NewPositionService())

	load, err := s.LoadKifu("棋戦：テスト戦\n先手：先手太郎\n後手：後手花子\n" +
		"手数----指手---------消費時間--\n" +
		"   1 ７六歩(77)\n   2 ３四歩(33)\n   3 ２二角成(88)\n   4 同　銀(31)\n   5 投了\n")
	if err != nil {
		t.Fatalf("LoadKifu: %v", err)
	}
	if load.Note != "" {
		t.Errorf("止まった理由が出ている: %s", load.Note)
	}
	st := load.State
	if !st.Loaded || len(st.Nodes) != 4 || len(st.Line) != 5 {
		t.Fatalf("指し手が全て載っていません: %+v", st)
	}
	// ⚠️ **見ているのは開始局面**（手順は 1 手も消えていない）。
	if st.Ply != 0 || st.CurrentID != 0 {
		t.Fatalf("開始局面を見ていません: ply=%d current=%d", st.Ply, st.CurrentID)
	}
	// **解析に渡すのも開始局面**（根そのもの。手順は付かない）。
	target, err := s.analyzeTarget()
	if err != nil {
		t.Fatalf("analyzeTarget: %v", err)
	}
	if len(target.Moves) != 0 || target.Root != target.Current {
		t.Errorf("解析対象が開始局面になっていません: %+v", target)
	}
	// **最終手まで辿れること**（載っているものは全部指せる形で残っている）。
	last := st.Line[len(st.Line)-1]
	if _, err := s.GoTo(last); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	target, err = s.analyzeTarget()
	if err != nil {
		t.Fatalf("analyzeTarget: %v", err)
	}
	if len(target.Moves) != 4 {
		t.Errorf("解析対象が手順を持っていません: %+v", target)
	}
	// **採り直しと同じで、根ごと入れ替わること。**
	if !strings.Contains(load.Summary, "4手") {
		t.Errorf("読み込んだ手数が出ない: %q", load.Summary)
	}
	if !strings.Contains(load.Summary, "先手太郎") {
		t.Errorf("対局者が出ない: %q", load.Summary)
	}
}

// 貼り間違い（棋譜でないテキスト）は、それまでの局面を壊さずにエラーを返すこと。
func TestStudyServiceLoadKifuKeepsPositionOnError(t *testing.T) {
	s := adopted(t)
	if _, err := s.Play("7g7f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	load, err := s.LoadKifu("これは棋譜ではありません")
	if err == nil {
		t.Fatal("棋譜でないテキストでエラーにならなかった")
	}
	if !load.State.Loaded || load.State.Ply != 1 {
		t.Errorf("失敗したのに前の局面が壊れています: %+v", load.State)
	}
}

// URL から棋譜を取って読み込めること（文字コードは Shift_JIS が多い）。
func TestStudyServiceLoadKifuURL(t *testing.T) {
	body, _, err := transform.Bytes(japanese.ShiftJIS.NewEncoder(), []byte(
		"先手：先手太郎\n後手：後手花子\n手数----指手---------消費時間--\n"+
			"   1 ７六歩(77)\n   2 ３四歩(33)\n"))
	if err != nil {
		t.Fatalf("Shift_JIS へ変換できません: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	s := NewStudyService(NewPositionService())
	load, err := s.LoadKifuURL(srv.URL + "/sample.kif")
	if err != nil {
		t.Fatalf("LoadKifuURL: %v", err)
	}
	// **指し手は全て載り、見ているのは開始局面**（貼り付けと同じ）。
	if len(load.State.Nodes) != 2 || load.State.Ply != 0 {
		t.Fatalf("指し手が全て載っていないか、開始局面を見ていません: %+v", load.State)
	}
	// 対局者が化けていないこと（＝文字コードを取り違えていないこと）。
	if !strings.Contains(load.Summary, "先手太郎") {
		t.Errorf("文字が化けています: %q", load.Summary)
	}
	// **何として読んだか**を出す（打ち間違いの切り分けに要る）。
	if !strings.Contains(load.Summary, "shift_jis") {
		t.Errorf("文字コードが出ていません: %q", load.Summary)
	}
}

// 取れなかったときは、それまでの局面を壊さずに理由を返すこと。
func TestStudyServiceLoadKifuURLKeepsPositionOnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	s := adopted(t)
	load, err := s.LoadKifuURL(srv.URL + "/none.kif")
	if err == nil {
		t.Fatal("404 なのにエラーになりませんでした")
	}
	if !load.State.Loaded {
		t.Errorf("失敗したのに前の局面が消えています: %+v", load.State)
	}
}

// 何もないところから対局を始められること（入力タブの「新しく対局を始める」）。
//
// ⚠️ **採ったときと同じ形（確定した局面 + 空の手順 + 合法手）**で返ること。
// ここが揃っていないと、始めた直後に駒を押しても何も光らない。
func TestStudyServiceNewGame(t *testing.T) {
	s := NewStudyService(NewPositionService())

	got, err := s.NewGame("平手")
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	if got.Note != "" {
		t.Errorf("Note = %q（新規作成で読み落とすものは無いはず）", got.Note)
	}
	if !strings.Contains(got.Summary, "平手") {
		t.Errorf("Summary = %q（手合割が出ていない）", got.Summary)
	}
	st := got.State
	if !st.Loaded || st.Ply != 0 || len(st.Nodes) != 0 {
		t.Fatalf("始めた直後の状態が変です: %+v", st)
	}
	if want := hirateBoard; st.BoardSFEN != want {
		t.Errorf("BoardSFEN = %q, want %q", st.BoardSFEN, want)
	}
	if st.Turn != 1 {
		t.Errorf("Turn = %d, want 1(先手番)", st.Turn)
	}
	if len(st.Legal) != 30 {
		t.Errorf("合法手 = %d, want 30", len(st.Legal))
	}
	// **解析にそのまま渡せる形**（根 + 空の手順）であること。
	tg, err := s.analyzeTarget()
	if err != nil {
		t.Fatalf("analyzeTarget: %v", err)
	}
	if tg.Root != st.SFEN || len(tg.Moves) != 0 {
		t.Errorf("解析対象が根になっていません: %+v", tg)
	}
}

// 駒落ちで始められること（2026-09-12）。
//
// ⚠️ **見ているのは 3 つ。** どれが欠けても「駒落ちで始めた」ことが後から失われる:
//
//   - **上手（後手）が初手を指す**こと（`w` + 手数 1 は正当な局面。先手に直さない）
//   - **落とした駒が盤に無い**こと（二枚落ちなら飛角の 2 枚）
//   - ⚠️ **`Handicap` が残る**こと —— ここが空だと、棚に保存する段でも
//     KIF に書き出す段でも**平手の棋譜**になり、そこから先が全部ずれる
func TestStudyServiceNewGameHandicap(t *testing.T) {
	s := NewStudyService(NewPositionService())

	got, err := s.NewGame("二枚落ち")
	if err != nil {
		t.Fatalf("NewGame(二枚落ち): %v", err)
	}
	st := got.State
	if st.Turn != 2 {
		t.Errorf("Turn = %d, want 2(後手番。駒落ちは上手が初手)", st.Turn)
	}
	// 上手の 1〜2 段目だけが平手と違う（2 段目が空＝飛角が落ちている）。
	if want := "lnsgkgsnl/9/ppppppppp/"; !strings.HasPrefix(st.BoardSFEN, want) {
		t.Errorf("BoardSFEN = %q, want %q で始まる（上手の飛角が落ちていない）",
			st.BoardSFEN, want)
	}
	if st.Handicap != "二枚落ち" {
		t.Errorf("Handicap = %q, want %q", st.Handicap, "二枚落ち")
	}
	// **平手は空**（画面は「空でなければ駒落ち」で分岐する）。
	if hirate, err := s.NewGame("平手"); err != nil {
		t.Fatalf("NewGame(平手): %v", err)
	} else if hirate.State.Handicap != "" {
		t.Errorf("平手の Handicap = %q, want \"\"", hirate.State.Handicap)
	}
}

// ⚠️ **始め損ねても、それまでの局面を壊さないこと**（知らない手合割を打ったとき）。
// 壊すと、押し間違えただけで検討が消える（棋譜の貼り間違いと同じ話）。
func TestStudyServiceNewGameKeepsPositionOnError(t *testing.T) {
	s := adopted(t)
	before := s.State()

	if _, err := s.NewGame("そんな手合割は無い"); err == nil {
		t.Fatal("知らない手合割がエラーになりません")
	}
	if after := s.State(); after.SFEN != before.SFEN {
		t.Errorf("失敗したのに局面が変わりました: %q -> %q", before.SFEN, after.SFEN)
	}
}

// ⚠️ **棋譜の読み込みは「取得元まで入った 1 回」で知らせること**（2026-09-08）。
// 2 回に分けると、**取得元が空の状態が 1 回ぶん外へ漏れる** ——
// 別の窓で再読み込みのアイコンが出たり消えたりする。
func TestStudyServiceLoadKifuURLPublishesOnce(t *testing.T) {
	kif := "手合割：平手\n手数----指手---------消費時間--\n   1 ７六歩(77)   ( 0:01/00:00:01)\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, kif)
	}))
	defer srv.Close()

	s, ev := watched(t)
	if _, err := s.LoadKifuURL(srv.URL + "/x.kif"); err != nil {
		t.Fatalf("LoadKifuURL: %v", err)
	}
	if len(ev.names) != 1 {
		t.Fatalf("イベントの数 = %d, want 1（%v）", len(ev.names), ev.names)
	}
	if ev.last.SourceURL == "" {
		t.Error("イベントに取得元が入っていません（別の窓で再読み込みが出せない）")
	}
}
