package app

// followProbe / followApply と、何手も写った 1 枚を繋ぐ深さのテスト（2026-12-06 に followstudy_test.go から分けた）。
// 共通の手助け（following / probe / boardAfter / shot など）は followstudy_test.go。

import (
	"strings"
	"testing"

	"github.com/ShinteLab/ikkyoku/analyze"
	"github.com/ShinteLab/ikkyoku/position"
)

// 撮った盤面が 1 手進んでいたら、その 1 手で繋がって本譜が伸びること。
//
// ⚠️ **根に手が 1 つも無い状態から繋ぐのが「普通」。** 画像から追うときは
// **最初の 1 回が必ずこれ**（`MainTip` は 0 のまま正しい）。
// **「手順があること」を繋ぐ条件にしないこと** —— 画面側でそうして
// **本来の使い方でボタンが出なかった**（2026-09-15 に直した）。
//
// ⚠️ **手番も駒台の先後も未決のまま通ること**が肝（`Adopt` との一番の違い）。
// 撮った盤面には手番も駒台も付かない（`boardAfter`）。追従しながら人が駒台を
// 埋めるのは不可能なので、ここで確定を求めると Phase 6 そのものが成り立たない。
func TestFollowProbeUnique(t *testing.T) {
	s, _ := following(t)
	p, err := shot(t, s, "7g7f")
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind != FollowUnique {
		t.Fatalf("Kind = %q, want %q（%s）", p.Kind, FollowUnique, p.Reason)
	}
	if len(p.Candidates) != 1 || len(p.Candidates[0].Moves) != 1 || p.Candidates[0].Moves[0] != "7g7f" {
		t.Fatalf("候補 = %+v, want [7g7f]", p.Candidates)
	}
	// 日本語表記が付いていること（**画面に並べるのはこちら**）。
	if txt := p.Candidates[0].Text; len(txt) != 1 || !strings.Contains(txt[0], "歩") {
		t.Errorf("日本語表記が付いていません: %v", txt)
	}

	a, err := s.followApply(p.Candidates[0].Moves, p.Rev, true)
	if err != nil {
		t.Fatalf("followApply: %v", err)
	}
	if a.Added != 1 || len(a.State.Nodes) != 1 {
		t.Fatalf("本譜が伸びていません: added=%d nodes=%+v", a.Added, a.State.Nodes)
	}
	// **goTo が真なら繋いだ先へ移る**（先端を見ていたとき）。
	if a.State.CurrentID != a.State.MainTip || a.State.Ply != 1 {
		t.Errorf("繋いだ先に移っていません: cur=%d tip=%d ply=%d",
			a.State.CurrentID, a.State.MainTip, a.State.Ply)
	}
}

// ⚠️ **繋ぎ先は本譜の先端で、「今見ている場所」ではない。**
//
// ユーザーが枝の途中を読んでいるのは普通にある。そこへ繋ぐと**検討の枝に
// 中継の手が生える**（本譜が枝の下にぶら下がる）。
// ⚠️ **下見だけで今見ている場所が動かないこと**も一緒に見ている。
func TestFollowProbeAnchorsAtMainTip(t *testing.T) {
	s, _ := following(t)
	for _, m := range []string{"7g7f", "3c3d"} {
		if _, err := s.Play(m); err != nil {
			t.Fatalf("Play(%q): %v", m, err)
		}
	}
	tip := s.State().MainTip
	// 1 手目へ戻って**自分の検討の枝**を生やし、そこを見たままにする。
	if _, err := s.GoTo(1); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	if _, err := s.Play("8c8d"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	branch := s.State().CurrentID
	if branch == tip {
		t.Fatal("枝が生えていません（前提が崩れています）")
	}

	// 中継は本譜の続きへ進んだ。
	p, err := shot(t, s, "7g7f", "3c3d", "2g2f")
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind != FollowUnique || len(p.Candidates[0].Moves) != 1 {
		t.Fatalf("本譜の先端から 1 手で繋がるはず: %+v（%s）", p.Candidates, p.Reason)
	}
	// ⚠️ **下見は木も選択も動かさない。**
	if st := s.State(); st.CurrentID != branch {
		t.Errorf("下見で見ている場所が動きました: %d (want %d)", st.CurrentID, branch)
	}

	// 据えたあとも**枝は残る**（`Graft` は消さずに据える）。
	if _, err := s.followApply(p.Candidates[0].Moves, p.Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	st := s.State()
	// ⚠️ **goTo が偽なら見ている場所は動かない**（自動追従はこちらで呼ぶ）。
	if st.CurrentID != branch {
		t.Errorf("goTo=false なのに見ている場所が動きました: %d (want %d)", st.CurrentID, branch)
	}
	found := false
	for _, n := range st.Nodes {
		if n.ID == branch {
			found = true
		}
	}
	if !found {
		t.Error("繋いだら自分の検討の枝が消えました")
	}
}

// ⚠️ **繋がらないとき・順番が決まらないときは木を 1 手も触らないこと。**
//
// `Rev` が進まない ＝ `study:changed` も出ない（設計原則3。繋がらなくても何も失わない）。
func TestFollowProbeLeavesTreeAlone(t *testing.T) {
	s, _ := following(t)
	before := s.State()
	// 歩が一気に 2 マス進んだ盤面（＝認識の誤りの模擬。合法手では到達できない）。
	p, err := probe(t, s, "lnsgkgsnl/1r5b1/ppppppppp/9/2P6/9/PP1PPPPPP/1B5R1/LNSGKGSNL", nil)
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind != FollowUnreachable {
		t.Fatalf("Kind = %q, want %q", p.Kind, FollowUnreachable)
	}
	if p.Reason == "" {
		t.Error("理由が空です（画面に何も出せない）")
	}
	after := s.State()
	if after.Rev != before.Rev || len(after.Nodes) != len(before.Nodes) {
		t.Errorf("下見で木が動きました: rev %d→%d, nodes %d→%d",
			before.Rev, after.Rev, len(before.Nodes), len(after.Nodes))
	}
}

// ⚠️ **順番が決められないときは候補を並べるだけで、1 本選ばないこと。**
//
// **一番大事。** ここが崩れると、空想の手順が「実際に現れた指し手」として棋譜に残る
// （`TODO.md`「本譜のロック」）。
func TestFollowProbeAmbiguous(t *testing.T) {
	s, _ := following(t)
	p, err := shot(t, s, "7g7f", "3c3d", "2g2f", "8c8d")
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind != FollowChoices {
		t.Fatalf("Kind = %q, want %q（%s）", p.Kind, FollowChoices, p.Reason)
	}
	if len(p.Candidates) < 2 {
		t.Fatalf("候補が %d 本しかありません", len(p.Candidates))
	}
	if p.Reason == "" {
		t.Error("理由が空です（なぜ選ばされているのか分からない）")
	}
	for _, c := range p.Candidates {
		if len(c.Text) != len(c.Moves) {
			t.Fatalf("日本語表記の数が合いません: %+v", c)
		}
	}
	// 選べば据わること。
	if _, err := s.followApply(p.Candidates[0].Moves, p.Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	if n := len(s.State().Nodes); n != 4 {
		t.Fatalf("手順 = %d, want 4", n)
	}
}

// 盤面が変わっていなければ `same`（何もすることが無い）。
func TestFollowProbeSame(t *testing.T) {
	s, _ := following(t)
	p, err := shot(t, s)
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind != FollowSame || p.Depth != 0 {
		t.Fatalf("Kind = %q depth = %d, want %q/0", p.Kind, p.Depth, FollowSame)
	}
}

// ⚠️ **下見と据えるのは別の呼び出し。** その間に局面が変わっていたら断ること
// （別の窓が手を指しうる。**違う局面の先に繋がない**）。
func TestFollowApplyRejectsStaleRev(t *testing.T) {
	s, _ := following(t)
	p, err := shot(t, s, "7g7f")
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	// 下見のあとで誰かが手を指した。
	if _, err := s.Play("2g2f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	if _, err := s.followApply(p.Candidates[0].Moves, p.Rev, false); err == nil {
		t.Fatal("古い版のまま据えられてしまいました")
	}
}

// ⚠️ **評価値を捨てないこと。** `evals.reset` も `dropAfter` も世代を進めるので、
// **走っている解析の途中経過が消える** —— 中継を追うたびにそれが起きる。
func TestFollowApplyKeepsEvals(t *testing.T) {
	s, _ := following(t)
	if _, err := s.Play("7g7f"); err != nil {
		t.Fatalf("Play: %v", err)
	}
	target, err := s.analyzeTarget()
	if err != nil {
		t.Fatalf("analyzeTarget: %v", err)
	}
	for ply := 0; ply <= 1; ply++ {
		s.recordEval(target.Epoch, ply, "e1", "エンジン", analyze.Score{CP: 10 * ply}, 12)
	}

	p, err := shot(t, s, "7g7f", "3c3d")
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if _, err := s.followApply(p.Candidates[0].Moves, p.Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	g := s.Evals()
	if len(g.Series) != 1 || len(g.Series[0].Points) != 2 {
		t.Fatalf("評価値が消えました: %+v", g.Series)
	}
}

// 解析タブに何も無ければ断ること（繋ぐ先が無い）。**理由を出す。**
func TestFollowProbeWithoutStudy(t *testing.T) {
	pos := NewPositionService()
	if _, err := pos.Load(hirateBoard); err != nil {
		t.Fatalf("Load: %v", err)
	}
	s := NewStudyService(pos)
	if _, err := shot(t, s, "7g7f"); err == nil {
		t.Fatal("繋ぐ先が無いのに通りました")
	}
}

// ⚠️ **認識が外したマスを覆して繋ぐ**（修復。2026-09-15）。
//
// **これが入ると認識が 1 マス外しても追い続けられる**（人が直さなくてよい）。
// ⚠️ **直したマスを必ず返すこと**（`Fixed`）。黙って直すと、盤に出ている局面が
// 「撮ったもの」なのか「こちらが直したもの」なのか区別が付かなくなる。
func TestFollowProbeRepairs(t *testing.T) {
	s, _ := following(t)
	// ▲7六歩まで進んでいて、認識が 9三の歩を落とした盤面。

	p, err := probe(t, s, "lnsgkgsnl/1r5b1/1pppppppp/9/9/2P6/PP1PPPPPP/1B5R1/LNSGKGSNL", evenConf(0.3))
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind != FollowUnique {
		t.Fatalf("Kind = %q, want %q（%s）", p.Kind, FollowUnique, p.Reason)
	}
	if len(p.Candidates) != 1 || len(p.Candidates[0].Moves) != 1 || p.Candidates[0].Moves[0] != "7g7f" {
		t.Fatalf("候補 = %+v, want [7g7f]", p.Candidates)
	}
	if len(p.Fixed) != 1 {
		t.Fatalf("直したマスが返っていません: %+v", p.Fixed)
	}
	if p.Fixed[0].Square != "９三" {
		t.Errorf("直したマス = %q, want ９三", p.Fixed[0].Square)
	}
	if p.Fixed[0].Was != "空" || p.Fixed[0].Now != "後手の歩" {
		t.Errorf("直した中身 = %q → %q", p.Fixed[0].Was, p.Fixed[0].Now)
	}
}

// ⚠️ **確信度が無い盤（手合割・詰将棋）では修復しないこと。**
//
// 人が並べたものを機械が覆す理由は無い。**厳密一致のままにする。**
func TestFollowProbeNoRepairWithoutConfidence(t *testing.T) {
	s, _ := following(t)
	// 同じ盤面を、確信度を付けずに置く。
	p, err := probe(t, s, "lnsgkgsnl/1r5b1/1pppppppp/9/9/2P6/PP1PPPPPP/1B5R1/LNSGKGSNL", nil)
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind == FollowUnique {
		t.Fatalf("確信度が無いのに修復しました: %+v", p.Candidates)
	}
}

// ⚠️ **認識が大きく外していても、候補の中から選んで繋げること**（2026-09-15）。
//
// **これが「認識器が 100% でないと動かない」への答え。** 厳密一致も修復も
// 空振りしたら、**問いを変えて「どの候補が一番よく合うか」を聞く。**
func TestFollowProbeGuesses(t *testing.T) {
	s, _ := following(t)
	// ▲7六歩まで進み、**さらに認識が 3 マス外している**盤面。
	p, err := probe(t, s, "lnsgkgsnl/1r5b1/2ppppppp/9/4p4/2P6/PP1PPPPPP/1B5R1/LNSGKGSNL",
		evenConf(0.5))
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind != FollowUnique {
		t.Fatalf("Kind = %q, want %q（%s）", p.Kind, FollowUnique, p.Reason)
	}
	if !p.Guess {
		t.Error("ぴったり一致ではないので Guess が立つはず")
	}
	if len(p.Candidates) != 1 || p.Candidates[0].Moves[0] != "7g7f" {
		t.Fatalf("候補 = %+v, want [7g7f]", p.Candidates)
	}
	// ⚠️ **どこを覆すのかは必ず返すこと**（黙って直さない）。
	if len(p.Fixed) == 0 {
		t.Error("外していたマスが返っていません")
	}
	if p.Fit < 0.9 {
		t.Errorf("Fit = %v, want 0.9 以上", p.Fit)
	}
	// 据えられること。
	if _, err := s.followApply(p.Candidates[0].Moves, p.Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	if n := len(s.State().Nodes); n != 1 {
		t.Fatalf("手順 = %d, want 1", n)
	}
}

// ⚠️ **盤が映っていない画面は候補を出さないこと**（CM・解説）。
//
// ここで落とせないと、**映っていない盤から適当な手を選んで棋譜に足す**ことになる。
// ⚠️ **「繋がらない」とは別の種類**にすること —— 次にすることが違う（撮り直す）。
func TestFollowProbeUnreadableFrame(t *testing.T) {
	s, _ := following(t)
	p, err := probe(t, s, "9/9/9/9/9/9/9/9/9", evenConf(0.5))
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind != FollowUnreadable {
		t.Fatalf("Kind = %q, want %q（%s）", p.Kind, FollowUnreadable, p.Reason)
	}
	if len(p.Candidates) != 0 {
		t.Fatalf("読めていないのに候補を出しました: %+v", p.Candidates)
	}
}

// ⚠️ **1 手では説明が付かない盤面を、推測で 1 手に決め打たないこと。**
//
// **これが推測を入れたことで増えた一番の危険。** 「一番よく合う候補」は必ず 1 つ
// 出てしまうので、**差が付いていないのに採る**と指していない手が棋譜に残る。
//
// ⚠️ **どの `Kind` に落ちるかは固定しない** —— 厳密一致が深いところで拾えば
// それでよいし（そちらのほうが確か）、拾えなければ候補を並べる。
// **見るのは「推測で 1 本に決めていないこと」だけ。**
func TestFollowProbeDoesNotGuessWhenUnclear(t *testing.T) {
	s, _ := following(t)
	// ▲7六歩 と ▲8六歩 の両方が指されている（1 手では説明が付かない）。
	p, err := probe(t, s, "lnsgkgsnl/1r5b1/ppppppppp/9/9/1PP6/P2PPPPPP/1B5R1/LNSGKGSNL",
		evenConf(0.5))
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind == FollowUnique && p.Guess {
		t.Fatalf("1 手では説明が付かないのに推測で決め打ちました: %+v", p.Candidates)
	}
}

// ⚠️ **`Rank` が 1 手で決めても、その手のあとに指された跡が残るなら先を探すこと**（`decided`。2026-10-07 に実機で踏んだ）。
//
// **実機の症状**（2026-10-07 の中継の録画）: △6五桂 のあと ▲同桂 △同歩 ▲2四歩 と進んだ 1 枚で、
// `Rank` が ▲2四歩 だけを 1 位にした（7七・6四 が空いたのは空きの読みなので安い）。それを足して ▲同桂 △同歩 が落ち、
// 局面がずれて △1八馬 ▲2六飛 も繋がらなくなった。確信度は録画を読み直した値（8二 の玉を金、2七 の飛を香、
// 4八 の銀を金と読んでいる）。
func TestFollowProbeLooksPastRankWhenMovesRemain(t *testing.T) {
	root, err := position.FromFullSFEN("ln1g3nl/1ks3p2/1pp1s2p1/p2p1b1lp/5p1P1/P1P1p4/1PNP1PSRP/2KGGS3/L7+b w RGPnp 1")
	if err != nil {
		t.Fatalf("FromFullSFEN: %v", err)
	}
	if err := root.ApplyMove("N*6e"); err != nil {
		t.Fatalf("ApplyMove: %v", err)
	}
	s := NewStudyService(NewPositionService())
	s.mu.Lock()
	s.study = position.NewStudy(root)
	s.mu.Unlock()

	const shot = "ln1g3nl/1gs3p2/1pp1s2p1/p4b1Pp/3p1p3/P1P1p4/1P1P1PSLP/2KGGG3/L7+b"
	conf := []float64{
		1.00, 1.00, 0, 1.00, 0, 0, 0, 1.00, 1.00,
		0, 0.80, 1.00, 0, 0, 0, 1.00, 0, 0,
		0, 1.00, 1.00, 0, 1.00, 0, 0, 1.00, 0,
		1.00, 0, 0, 0, 0, 1.00, 0, 1.00, 1.00,
		0, 0, 0, 1.00, 0, 1.00, 0, 0, 0,
		1.00, 0, 1.00, 0, 1.00, 0, 0, 0, 0,
		0, 1.00, 0, 1.00, 0, 1.00, 1.00, 0.56, 1.00,
		0, 0, 0.80, 0.69, 0.68, 0.39, 0, 0, 0,
		0.85, 0, 0, 0, 0, 0, 0, 0, 0.98,
	}
	p, err := probe(t, s, shot, conf)
	if err != nil {
		t.Fatalf("followProbe: %v", err)
	}
	if p.Kind != FollowUnique || len(p.Candidates) != 1 || strings.Join(p.Candidates[0].Moves, " ") != "7g6e 6d6e 2e2d" {
		t.Fatalf("▲同桂 △同歩 ▲2四歩 を返していません: kind=%q reason=%q candidates=%+v", p.Kind, p.Reason, p.Candidates)
	}
}

// hakureiStudy / hakureiShot / hakureiConf は 2026-10-10 の中継（白玲戦）の録画で、大盤と解説の画面のあとに写った 1 枚の根・本譜（△2一飛 まで）と、
// その 1 枚を読み直した盤と確信度。1一 の香を後手の飛と読んだ 1 枚（実際に出た）にしてある。
func hakureiStudy(t *testing.T) *StudyService {
	t.Helper()
	return studyAt(t, "l6rl/1kg2b3/1png1snpp/p1psppp2/7P1/P1PSSPP2/1P1P2N1P/1BK1G4/LN1G3RL b 2P 1",
		"6i6h", "4c5b", "2i4i", "2a4a", "2e2d", "2c2d", "P*2c", "4a2a")
}

const hakureiShot = "l7r/1kg1sb3/1png3rp/p1pspPp2/7p1/P1PSS1P2/1P1P4P/1BKGG4/LN3R2L"

// hakureiWant は正しい 6 手のあとの局面（2五 は後手の歩・先手の持ち駒は桂 1 歩 2）。
const hakureiWant = "l7l/1kg1sb3/1png3rp/p1pspPp2/7p1/P1PSS1P2/1P1P4P/1BKGG4/LN3R2L b N2Pn2p "

var hakureiConf = []float64{
	1.00, 0, 0, 0, 0, 0, 0, 0, 1.00,
	0, 1.00, 1.00, 0, 1.00, 1.00, 0, 0, 0,
	0, 1.00, 1.00, 1.00, 0, 0, 0, 1.00, 1.00,
	1.00, 0, 1.00, 1.00, 1.00, 1.00, 1.00, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 1.00, 0,
	1.00, 0, 1.00, 1.00, 1.00, 0, 1.00, 0, 0,
	0, 1.00, 0, 1.00, 0, 0, 0, 0, 1.00,
	0, 1.00, 1.00, 1.00, 1.00, 0, 0, 0, 0,
	1.00, 1.00, 0, 0, 0, 1.00, 0, 0, 1.00,
}

// tipSFEN は本譜の先端の局面。
func tipSFEN(t *testing.T, s *StudyService) string {
	t.Helper()
	s.mu.Lock()
	_, tip, err := s.study.MainTip()
	s.mu.Unlock()
	if err != nil {
		t.Fatalf("MainTip: %v", err)
	}
	got, err := tip.SFEN()
	if err != nil {
		t.Fatalf("SFEN: %v", err)
	}
	return got
}

// ⚠️ **何手も写った 1 枚は 1 回の答えで取り、修復の答えを継ぎ足さないこと**（2026-10-10 に中継で踏んだ）。
//
// **実機の症状**（2026-10-10 の中継（白玲戦）の録画）: 大盤と解説の画面のあいだに ▲2五桂 △4五桂 ▲同歩
// △2五歩 ▲4四歩 △2三飛 の 6 手が進んだ 1 枚で、1 回目の下見が深さ 4 の修復 ▲4五歩 △2五歩 ▲4四歩 △2三飛 を返し、
// 同じ 1 枚の 2 回目が ▲2五桂 △同桂（2五 の歩を桂に覆した）を継ぎ足した。盤の上では 2五 の種類しか違わないので、
// そのまま追い続けた。盤と確信度は録画を読み直した値で、1一 の香を後手の飛と読んだ 1 枚（実際に出た）にしてある
// （ぴったりの手順が無い側。修復の答えより安い深い手順で届く）。
func TestFollowAutoTakesManyMovesInOneAnswer(t *testing.T) {
	s := hakureiStudy(t)
	shot, conf := hakureiShot, hakureiConf
	a, err := followAuto(t, s, shot, conf)
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if !a.Applied || a.Added != 6 || len(a.Moves) != 6 {
		t.Fatalf("6 手を 1 回で足していません: applied=%v added=%d moves=%v reason=%q", a.Applied, a.Added, a.Moves, a.Reason)
	}
	// ⚠️ **順番は決まらないので推測の印**（行き着く局面は同じ）。
	if !a.Guess {
		t.Errorf("順番を選んだのに推測になっていません")
	}
	// 2五 は後手の歩・先手の持ち駒は桂 1 歩 2（取り違えたときは 2五 が後手の桂・先手は歩 3 だった）。
	if got := tipSFEN(t, s); !strings.HasPrefix(got, hakureiWant) {
		t.Errorf("局面 = %s, want %s…", got, hakureiWant)
	}

	// **同じ 1 枚をもう一度渡しても、1 手も増えないこと**（継ぎ足さない）。
	again, err := followAuto(t, s, shot, conf)
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if again.Applied {
		t.Fatalf("同じ 1 枚から継ぎ足しました: %v", again.Moves)
	}
}
