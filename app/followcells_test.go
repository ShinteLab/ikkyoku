package app

// 速い経路（FollowCells）と行き先の確かめのテスト（2026-12-06 に followstudy_test.go から分けた）。

import (
	"slices"
	"strings"
	"testing"

	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/position"
	"github.com/ShinteLab/ikkyoku/recognize"
)

// cellIdx は USI のマス（"7g" など）を、撮った画像の向きの 81 マスの番号（行優先）にする。
func cellIdx(sq ...string) []int {
	out := make([]int, 0, len(sq))
	for _, s := range sq {
		out = append(out, int(s[1]-'a')*9+(9-int(s[0]-'0')))
	}
	return out
}

// cellsSorted は cellIdx を昇順にしたもの（速い経路が頼むマスは昇順）。
func cellsSorted(sq ...string) []int {
	out := cellIdx(sq...)
	slices.Sort(out)
	return out
}

// vacant は撮った画像の向きのマス sq を**空きと読んだ**ことにする（速い経路は駒が抜けたマスも読む。2026-12-09）。
func vacant(sq ...string) []followcam.CellPiece {
	var out []followcam.CellPiece
	for _, i := range cellIdx(sq...) {
		out = append(out, followcam.CellPiece{Cell: i, Piece: ""})
	}
	return out
}

// readAfter は**平手から moves を指した盤を撮った 1 枚**の、マス idx（撮った画像の向き）を読んだことにする
// （`followcam.Camera.ReadCells` の代わり）。rotated は後手目線（撮った画像は解析の向きを 180 度回したもの）。
// 撮った画像の向きなので、手前側の駒が大文字で `Side` が up になる。
func readAfter(t *testing.T, rotated bool, idx []int, moves ...string) []followcam.CellPiece {
	t.Helper()
	p, err := position.FromFullSFEN(hirateBoard + " b - 1")
	if err != nil {
		t.Fatalf("FromFullSFEN: %v", err)
	}
	for _, m := range moves {
		if err := p.ApplyMove(m); err != nil {
			t.Fatalf("ApplyMove(%q): %v", m, err)
		}
	}
	out := make([]followcam.CellPiece, 0, len(idx))
	for _, c := range idx {
		i := c
		if rotated {
			i = 80 - c
		}
		cell, err := p.Board.At(i/9, i%9)
		if err != nil {
			t.Fatalf("At(%d): %v", i, err)
		}
		cp := followcam.CellPiece{Cell: c}
		if !cell.IsEmpty() {
			up := cell.Black() != rotated
			l := strings.TrimPrefix(cell.Mark(), "+")
			if up {
				l = strings.ToUpper(l)
			} else {
				l = strings.ToLower(l)
			}
			if cell.Promoted() {
				l = "+" + l
			}
			cp.Piece, cp.Side = l, recognize.SideDown
			if up {
				cp.Side = recognize.SideUp
			}
		}
		out = append(out, cp)
	}
	return out
}

// followCellsRead は `FollowCells` を、フロントと同じく**頼まれたマスを 1 回だけ読んで**もう一度呼ぶ。
// 読むのは平手から moves を指した盤（＝撮った 1 枚。`readAfter`）。⚠️ 1 回目で控えたり足したりしたら失敗にする
// （行き先を読まずに決めている）。
func followCellsRead(t *testing.T, s *StudyService, changed []int, rotated bool, moves ...string) FollowAuto {
	t.Helper()
	a, err := s.FollowCells(changed, nil, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || len(a.ReadCells) == 0 {
		t.Fatalf("行き先を読むよう頼まずに決めました: %+v", a)
	}
	a, err = s.FollowCells(changed, readAfter(t, rotated, a.ReadCells, moves...), nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	return a
}

// ⚠️ **速い経路（変わったマスだけで割り出す）も、1 枚だけでは足さないこと**（2026-10-07）。
// 変わったマスが 1 通りの手に決まったら控え、次の 1 枚が変わっていなければ（`FollowConfirm`）足す。
// 足したら**この 1 枚は先端そのもの**なので `AtFrame` を立てる（次の比べる相手になる）。
// 控える前に行き先（7六）を読んで確かめる（`followCellsRead`。確かめそのものは `TestFollowCellsArrival*`）。
func TestFollowCellsPendsThenConfirms(t *testing.T) {
	s, _ := following(t)
	a := followCellsRead(t, s, cellIdx("7g", "7f"), false, "7g7f")
	if a.Applied || !a.Pending {
		t.Fatalf("1 枚目で足したか、控えていません: %+v", a)
	}
	a, err := s.FollowConfirm()
	if err != nil {
		t.Fatalf("FollowConfirm: %v", err)
	}
	if !a.Applied || len(a.Moves) != 1 || a.Moves[0] != "7g7f" || !a.AtFrame {
		t.Fatalf("変わっていない 1 枚で確かめたのに足していないか、AtFrame が立っていません: %+v", a)
	}
}

// ⚠️ **決まらなければ何もしないこと**（フロントが 81 マスを読み直す合図）。
func TestFollowCellsFallsBackWhenUnclear(t *testing.T) {
	s, _ := following(t)
	a, err := s.FollowCells(cellIdx("5e", "4e", "5g", "4f"), nil, nil) // 手が被ったような 1 枚（5七 の歩が隠れた）
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending {
		t.Fatalf("合う手が無いのに足すか控えました: %+v", a)
	}
	// ⚠️ **合う手順が 1 つも無いことを添えること**（`NoMoves`。2026-10-08。フロントはすぐ 81 マスを読まずに待つ）。
	if !a.NoMoves {
		t.Fatalf("合う手順が無いのに NoMoves が立っていません: %+v", a)
	}
}

// ⚠️ **直前の手のマス（色付け）に打たれた手を落とさないこと**（2026-10-08。ゲーム画面で踏んだ）。
// ▲2四歩 △同歩 のあと ▲2四飛 △2三歩 が 1 枚に写った。2三 は △同歩 の元のマスで、色付けが消えただけとも
// 読めるので、[2h2d] だけで足すと △2三歩 が落ち、次の手と順序が入れ替わって持ち駒が狂った。
// 2 通りに分かれ、2三 を読んで決めること。
func TestFollowCellsDropOnHighlightedCell(t *testing.T) {
	line := []string{"2g2f", "8c8d", "2f2e", "8d8e", "2e2d", "2c2d"}
	changed := cellIdx("2c", "2d", "2h")
	for name, tc := range map[string]struct {
		seen []string // 撮った 1 枚の局面（平手からの手順）
		want []string
	}{
		"歩を打っていた":   {append(slices.Clone(line), "2h2d", "P*2c"), []string{"2h2d", "P*2c"}},
		"色付けが消えただけ": {append(slices.Clone(line), "2h2d"), []string{"2h2d"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := following(t)
			for _, m := range line {
				if _, err := s.Play(m); err != nil {
					t.Fatalf("Play(%q): %v", m, err)
				}
			}
			a := followCellsRead(t, s, changed, false, tc.seen...)
			if !a.Pending {
				t.Fatalf("控えていません: %+v", a)
			}
			a, err := s.FollowConfirm()
			if err != nil || !a.Applied || !slices.Equal(a.Moves, tc.want) {
				t.Fatalf("got %+v（%v）, want %v", a.Moves, err, tc.want)
			}
		})
	}
}

// ⚠️ **空きのマスだけが変わり、打つ手でも説明が付かないなら `LooksOnly`（駒は動いていない）を返すこと**
// （2026-10-08。`followGlowOnly`）。駒台の歩をつまむと、打てるマスが光る（実機で 15 マス）。81 マスを読むと
// 光ったマスを歩と読み、3〜5 秒かけて繋がらないだけだった。⚠️ **読むマスを頼まない・手を足さない・控えない・
// `AtFrame` を立てない**。多い組（撮る側の上限を超える）でも同じ。
func TestFollowCellsLooksOnlyWhenOnlyEmptyCellsGlow(t *testing.T) {
	cases := map[string][]int{
		"多い（打てるマスが光った）": cellIdx("1d", "1e", "1f", "2d", "2e", "2f", "3d", "3e", "3f", "4d", "4e", "4f", "5d", "5e", "5f"),
		"少ない（打つ手は無い）":   cellIdx("5e", "4e"),
	}
	for name, changed := range cases {
		t.Run(name, func(t *testing.T) {
			s, _ := following(t)
			a, err := s.FollowCells(changed, nil, nil)
			if err != nil {
				t.Fatalf("FollowCells: %v", err)
			}
			if !a.LooksOnly || a.Applied || a.Pending || a.AtFrame || a.NoMoves || len(a.ReadCells) > 0 {
				t.Fatalf("空きのマスだけが光った 1 枚で LooksOnly になっていないか、余計なことをしました: %+v", a)
			}
		})
	}
}

// ⚠️ **81 マスで読んだ 1 枚で、変わったマスに「先端では駒があるのに空きと読めたマス」があれば、「動いていない」と
// 言わないこと**（`CellsLookUnmoved`。2026-10-08）。▲7八金 の金が直前の手の色付けで空きと読まれ、「何も指していない」の
// 組として覚えたせいで 1 分見なかった。光ったマスを駒と読んだだけ（先端では空き）なら「動いていない」でよい。
func TestCellsLookUnmoved(t *testing.T) {
	s, _ := following(t)
	// 7七 の歩が空きに読めた 1 枚（5五 は光ったマスを歩と読んだ）。
	const seen = "lnsgkgsnl/1r5b1/ppppppppp/9/4P4/9/PP1PPPPPP/1B5R1/LNSGKGSNL"
	if _, err := s.FollowAuto(seen, realConf(seen, 0.9), nil, nil); err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if s.CellsLookUnmoved(cellIdx("7g", "5e")) {
		t.Fatal("先端では駒がある 7七 が空きと読めたのに「動いていない」と言いました")
	}
	if !s.CellsLookUnmoved(cellIdx("5e", "4e")) {
		t.Fatal("光ったマス（先端では空き）を駒と読んだだけなのに「動いていない」と言いませんでした")
	}
}

// ⚠️ **駒のあるマスが 1 つでも変わったら `LooksOnly` にしないこと**（駒が動いたかもしれない）。
// 多い組なら今までどおり 81 マスを読む合図（`NoMoves` も立てない）。
func TestFollowCellsNotLooksOnlyWhenAPieceCellChanged(t *testing.T) {
	s, _ := following(t)
	changed := cellIdx("1d", "1e", "1f", "2d", "2e", "2f", "3d", "3e", "3f", "7g") // 7七 の歩のマスも変わった
	a, err := s.FollowCells(changed, nil, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.LooksOnly || a.NoMoves || a.Applied || a.Pending {
		t.Fatalf("駒のあるマスが変わったのに LooksOnly にしたか、すぐ読む合図になっていません: %+v", a)
	}
}

// ⚠️ **駒のあったマスが 2 つ以上変わった組では、合う手順が無くても `NoMoves` を立てないこと**（2026-10-08）。
// 速い経路の手数を超えて指された 1 枚で、待つと次の手で跡が消える。ゲーム画面で △2三歩打 ▲2九飛 △6四桂 ▲4三歩打 の
// 4 手が写った 1 枚を待ったあいだに △同歩 が指され、▲4三歩打 △同歩 が △4三歩 になって手番と持ち駒の歩がずれた。
// 駒をつまんだ 1 枚（駒のあったマスは浮いた駒の 1 マスだけ）は今までどおり待つ。
func TestFollowCellsNoMovesOnlyForAPickedPiece(t *testing.T) {
	s, _ := following(t)
	a, err := s.FollowCells(cellIdx("7g", "7f", "3c", "3d", "2g", "2f", "4c", "4d"), nil, nil) // 4 手が 1 枚に写った
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || a.NoMoves || a.LooksOnly {
		t.Fatalf("速い経路の手数を超えて指された 1 枚で、待つ合図を出したか足しました: %+v", a)
	}
}

// ⚠️ **手はあるが決まらなかった周に `NoMoves` を立てないこと**（成・不成や打った駒。すぐ 81 マスを読む）。
func TestFollowCellsNoMovesOnlyWithoutMoves(t *testing.T) {
	s, _ := following(t)
	// ▲7六歩 は 1 通りに決まるが、行き先（7六）に空きと読めた（指した側の駒が来ていない）。
	changed := cellIdx("7g", "7f")
	a, err := s.FollowCells(changed, nil, nil)
	if err != nil || len(a.ReadCells) == 0 {
		t.Fatalf("前提: 行き先を読むよう頼むはず: %+v（%v）", a, err)
	}
	read := readAfter(t, false, a.ReadCells)
	a, err = s.FollowCells(changed, read, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || a.NoMoves {
		t.Fatalf("手はあるのに NoMoves を立てたか、足しました: %+v", a)
	}
}

// ⚠️ **後手目線で採った局面では、撮った向きのマスを回してから割り出すこと。**
func TestFollowCellsRotatesForGoteView(t *testing.T) {
	pos := NewPositionService()
	if _, err := pos.Load(hirateBoard); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := pos.SetViewpoint(true); err != nil {
		t.Fatalf("SetViewpoint: %v", err)
	}
	if _, err := pos.SetTurn(1); err != nil {
		t.Fatalf("SetTurn: %v", err)
	}
	s := NewStudyService(pos)
	if _, err := s.Adopt(); err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	// 画面では上下逆なので、▲7六歩 は 3三→3四 が変わったように見える。
	// 撮った画像では、来た先手の歩は向こう向き（"p"・down）に見える（readAfter が回して読む）。
	if a := followCellsRead(t, s, cellIdx("3c", "3d"), true, "7g7f"); !a.Pending {
		t.Fatalf("FollowCells: %+v", a)
	}
	a, err := s.FollowConfirm()
	if err != nil || !a.Applied || a.Moves[0] != "7g7f" {
		t.Fatalf("▲7六歩 になっていません: %+v（%v）", a, err)
	}
}

// ⚠️ **ぴったり「変わっていない」1 枚だけ AtFrame を立てること**（読めていないマスがある 1 枚は立てない）。
func TestFollowAutoAtFrameOnlyWhenExact(t *testing.T) {
	s, _ := following(t)
	a, err := s.FollowAuto(hirateBoard, realConf(hirateBoard, 0.9), nil, nil)
	if err != nil || a.Kind != FollowSame || !a.AtFrame {
		t.Fatalf("ぴったり合う 1 枚で AtFrame が立っていません: %+v（%v）", a, err)
	}
	// 7七 の歩が読めなかった 1 枚（行き先の読めない手の名残など）。
	const missing = "lnsgkgsnl/1r5b1/ppppppppp/9/9/9/PP1PPPPPP/1B5R1/LNSGKGSNL"
	a, err = s.FollowAuto(missing, realConf(missing, 0.9), nil, nil)
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if a.AtFrame {
		t.Fatalf("読めていないマスがあるのに AtFrame が立ちました: %+v", a)
	}
}

// ⚠️ **駒の種類の読み違いだけなら AtFrame を立てること**（2026-10-07。成った駒を少し読み違える
// ゲーム画面で、比べる相手になれず速い経路が止まった）。
func TestFollowAutoAtFrameDespiteKindMisread(t *testing.T) {
	s, _ := following(t)
	// 3九 の銀を香と読んだ 1 枚（駒の有無と先後は合っている）。
	const misread = "lnsgkgsnl/1r5b1/ppppppppp/9/9/9/PPPPPPPPP/1B5R1/LNSGKGLNL"
	a, err := s.FollowAuto(misread, realConf(misread, 0.9), nil, nil)
	if err != nil || a.Kind != FollowSame || !a.AtFrame {
		t.Fatalf("種類の読み違いだけなのに AtFrame が立っていません: %+v（%v）", a, err)
	}
}

// ⚠️ **何かが被って見えないマスがある 1 枚は、ぴったり合っても AtFrame を立てないこと**（2026-10-07。
// ShogiHome のダイアログが被った 1 枚が比べる相手になり、閉じたあと速い経路が二度と使えなくなった）。
func TestFollowAutoNoAtFrameWhenCovered(t *testing.T) {
	s, _ := following(t)
	hidden := make([]bool, 81)
	for i := 0; i < 81; i += 4 {
		hidden[i] = true
	}
	a, err := s.FollowAuto(hirateBoard, realConf(hirateBoard, 0.9), hidden, nil)
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	if a.AtFrame {
		t.Fatalf("見えないマスがあるのに AtFrame が立ちました: %+v", a)
	}
}

// ⚠️ **本譜の先端が比べる相手より先へ進んでいても、速い経路で残りの手を割り出すこと**（2026-10-07）。
//
// **実機の症状**: 81 マスの読みで手を足すと先端だけが進み、比べる相手は古いまま。変わったマスには
// 足し済みの手のマスも入るので、先端から突き合わせて「合う手順 0」が続き、速い経路がほとんど効かなかった。
func TestFollowCellsFromBaseWhenTipIsAhead(t *testing.T) {
	s, _ := following(t)
	// 平手の 1 枚が先端とぴったり合った ＝ 比べる相手になる。
	if a, err := s.FollowAuto(hirateBoard, realConf(hirateBoard, 0.9), nil, nil); err != nil || !a.AtFrame {
		t.Fatalf("前提: 平手の 1 枚で AtFrame が立つはず: %+v（%v）", a, err)
	}
	// 81 マスの読みで ▲7六歩 を足した（比べる相手は平手の 1 枚のまま）。
	if _, err := s.followApply([]string{"7g7f"}, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	// 平手の 1 枚から見ると、▲7六歩 △3四歩 の 4 マスが変わっている。
	if a := followCellsRead(t, s, cellIdx("7g", "7f", "3c", "3d"), false, "7g7f", "3c3d"); !a.Pending {
		t.Fatalf("残りの △3四歩 を控えていません: %+v", a)
	}
	a, err := s.FollowConfirm()
	if err != nil || !a.Applied || len(a.Moves) != 1 || a.Moves[0] != "3c3d" {
		t.Fatalf("△3四歩 を足していません: %+v（%v）", a, err)
	}
}

// ⚠️ **足した手で変わったマスの説明が付くなら、比べる相手を今の 1 枚に替えること**（`FrameFits`）。
// ⚠️ **説明が付かない変化があれば替えないこと**（読めていない手が残っている 1 枚を相手にしない）。
func TestFrameFits(t *testing.T) {
	s, _ := following(t)
	if a, _ := s.FollowAuto(hirateBoard, realConf(hirateBoard, 0.9), nil, nil); !a.AtFrame {
		t.Fatalf("前提: 平手の 1 枚で AtFrame が立つはず: %+v", a)
	}
	if _, err := s.followApply([]string{"7g7f"}, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	if s.FrameFits(cellIdx("7g", "7f", "3c")) {
		t.Fatal("足していない変化（3三）があるのに、比べる相手を替えました")
	}
	if !s.FrameFits(cellIdx("7g", "7f")) {
		t.Fatal("▲7六歩 で説明が付くのに、比べる相手を替えませんでした")
	}
	// 替えたあとは、▲7六歩 のあとの局面から割り出す。
	if a := followCellsRead(t, s, cellIdx("3c", "3d"), false, "7g7f", "3c3d"); !a.Pending {
		t.Fatalf("新しい比べる相手から △3四歩 を控えていません: %+v", a)
	}
}

// ⚠️ **成・不成で分かれたら、違いの出るマスだけを読んで決めること**（2026-10-07）。
//
// **実機の症状**: ShogiHome の 3 秒おきの再生で ▲3三角成 が速い経路で決まらず、81 マスの読み
// （CPU が混んでいて 1 回 8 秒）を 2 回待って 16 秒遅れ、そのあいだに次の手が進んで見失いかけた。
// ⚠️ **読めなければ（"?"）決め打ちしないこと**（81 マスを読む）。
func TestFollowCellsReadsTheCellToDecidePromotion(t *testing.T) {
	s, _ := following(t)
	if _, err := s.followApply([]string{"7g7f", "3c3d"}, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	changed := cellIdx("8h", "2b") // 角が 2二 の角を取る（成・不成の両方が指せる）
	a, err := s.FollowCells(changed, nil, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	// 違いの出る 2二 と、駒が抜けた 8八（2026-12-09）。
	if a.Applied || a.Pending || !slices.Equal(a.ReadCells, cellsSorted("2b", "8h")) {
		t.Fatalf("2二 と 8八 だけを読むよう頼むはず: %+v", a)
	}
	// 空きに読めたら決めない（手が被っているなど別の事情）。
	if a, _ := s.FollowCells(changed, append([]followcam.CellPiece{{Cell: cellIdx("2b")[0], Piece: ""}}, vacant("8h")...), nil); a.Applied || a.Pending {
		t.Fatalf("空きに読めたのに決め打ちしました: %+v", a)
	}
	// 角（成っていない姿）と読めたら ▲2二角不成。
	if a, err := s.FollowCells(changed, append([]followcam.CellPiece{{Cell: cellIdx("2b")[0], Piece: "B"}}, vacant("8h")...), nil); err != nil || !a.Pending {
		t.Fatalf("角と読めたのに控えていません: %+v（%v）", a, err)
	}
	if a, err := s.FollowConfirm(); err != nil || !a.Applied || a.Moves[0] != "8h2b" {
		t.Fatalf("▲2二角不成 になっていません: %+v（%v）", a, err)
	}
}

// ⚠️ **成駒を読めなくても、動いた駒の成っていない姿と読めなければ成りと決めること**（2026-10-07。ユーザーの判断）。
//
// 実際の中継では成駒は滅多に出ず、学習データに入らないので読めないのが普通。**どの駒が動いたかは局面から
// 分かる**ので、行き先が「その駒」と読めなければ成っている。⚠️ **将棋の見込みは使わない**（証拠だけ）。
func TestFollowCellsPromotesWhenNotTheMovedPiece(t *testing.T) {
	// 読めない・馬と読めた・別の駒に読めた。⚠️ "?" でも向き（手前向き ＝ 先手）は読めている
	// （`recognize.ReadCells` は種類が読めなくても向きを返す。行き先の確かめはそれで通る）。
	for _, read := range []string{"?", "+B", "S"} {
		s, _ := following(t)
		if _, err := s.followApply([]string{"7g7f", "3c3d"}, s.State().Rev, false); err != nil {
			t.Fatalf("followApply: %v", err)
		}
		changed := cellIdx("8h", "2b")
		if a, err := s.FollowCells(changed, append([]followcam.CellPiece{{Cell: cellIdx("2b")[0], Piece: read, Side: recognize.SideUp}}, vacant("8h")...), nil); err != nil || !a.Pending {
			t.Fatalf("%q と読めたとき、成りで控えていません: %+v（%v）", read, a, err)
		}
		if a, err := s.FollowConfirm(); err != nil || !a.Applied || a.Moves[0] != "8h2b+" {
			t.Fatalf("%q と読めたとき ▲2二角成 になっていません: %+v（%v）", read, a, err)
		}
	}
}

// ⚠️ **成ったかどうかが盤から消えた 1 枚では、控えた手と合う候補を採ること**（2026-10-07）。
//
// **実機の症状**: ▲3三角成 を 81 マスの読みで控えたあと △同金 が指され、3三 が金になって成・不成の
// 2 通りが残り、速い経路で決まらずにもう一度 81 マス（8 秒）を読んだ。
func TestFollowCellsUsesPendingWhenPromotionVanished(t *testing.T) {
	s, _ := following(t)
	if _, err := s.followApply([]string{"7g7f", "3c3d", "2g2f", "4a3b"}, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	// 81 マスの読みで ▲2二角成 を控えた（ここでは控えを直に置く）。
	s.setPending(&followPending{tip: s.mainTip(), moves: []string{"8h2b+"}})
	// 次の 1 枚: ▲2二角成 △同銀 —— 2二 は銀になり、成ったかどうかは見えない（行き先の 2二 は後手の銀と読む）。
	a := followCellsRead(t, s, cellIdx("8h", "2b", "3a"), false, "7g7f", "3c3d", "2g2f", "4a3b", "8h2b+", "3a2b")
	if !a.Applied || len(a.Moves) == 0 || a.Moves[0] != "8h2b+" {
		t.Fatalf("控えた ▲2二角成 で始まる答えを採っていません: %+v", a)
	}
}

// ---- 速い経路の行き先の確かめ（`followBackedByRead`。2026-10-07）----------------------------
//
// ⚠️ **ここが守っているのは「速い経路でも、行き先に指した側の駒が読めてから足す」こと**
// （`position.backed` と同じ約束）。変わったマスの組だけで 1 通りに決まっても、画像の行き先に
// 相手の駒が居るなら、その手順は指されていない。

// ⚠️ **行き先に相手の駒が読めたら、1 通りに決まった手順でも控えも足しもしないこと**（2026-10-07 に実機で踏んだ）。
//
// **実機の症状**（ゲーム画面の 47 手目）: 変わったマスは 8f・8g・7h で、実際は後手の飛車が 8g へ成っただけ
// （7h は先手の駒が別の先手の駒に見えた）。速い経路は [8f8g 7h8g]（8g で先手が取り返す）を 1 通りと
// 割り出して足し、画像の 8g に居た後手の龍を見ていなかった。ここでは同じ形を ▲2四歩 の局面で作る:
// 実際は △2四同歩 だけで 2h は見た目だけ変わった 1 枚 —— 変わったマスの組だけなら [2c2d 2h2d]
// （▲同飛）が 1 通りに決まるが、2四 には後手の歩が居る。
func TestFollowCellsRejectsPhantomRecapture(t *testing.T) {
	s, _ := following(t)
	played := []string{"2g2f", "8c8d", "2f2e", "8d8e", "2e2d"}
	if _, err := s.followApply(played, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	changed := cellIdx("2c", "2d", "2h")
	a, err := s.FollowCells(changed, nil, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || !slices.Equal(a.ReadCells, cellsSorted("2c", "2d", "2h")) {
		t.Fatalf("前提: [2c2d 2h2d] に決まり、行き先の 2四 と駒が抜けた 2三・2八 を読むよう頼むはず: %+v", a)
	}
	// 撮った 1 枚は △2四同歩 のあと（2四 は後手の歩）。
	read := readAfter(t, false, a.ReadCells, append(slices.Clone(played), "2c2d")...)
	a, err = s.FollowCells(changed, read, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || len(a.ReadCells) > 0 {
		t.Fatalf("行き先に後手の歩が居るのに ▲同飛 を控えたか足しました: %+v", a)
	}
	if p := s.pendingMoves(); p != nil {
		t.Fatalf("控えが残っています: %v", p)
	}
	if n := len(s.study.MainLine()); n != len(played) {
		t.Fatalf("本譜が動きました: %d 手", n)
	}
}

// ⚠️ **駒が抜けたはずのマスに駒が読めたら、控えも足しもしないこと**（2026-12-09 に実機で踏んだ。`followVacatedByRead`）。
//
// **実機の症状**（ゲーム画面の CPU 対局）: △5三同銀 のすぐあとに CPU が ▲6二銀打 を指し、撮った 1 枚に 2 手とも写っていた。
// 変わったマスは 6二 と 5三 だけなので速い経路は △5三同銀 と割り出し、行き先だけ読んで足した —— 抜けたはずの 6二 に銀が居た。
// その 1 枚が比べる相手になり、▲6二銀打 を足すまで 23 秒かかった。ここでは同じ形を角換わりの局面で作る:
// ▲7八金（6九→7八）のすぐあとに △6九角打。変わったマスは 6九 と 7八 だけで、[6i7h] に決まる。
func TestFollowCellsRejectsWhenVacatedSquareIsTaken(t *testing.T) {
	s, _ := following(t)
	played := []string{"7g7f", "3c3d", "8h2b+", "3a2b"}
	if _, err := s.followApply(played, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	changed := cellIdx("6i", "7h")
	a, err := s.FollowCells(changed, nil, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || !slices.Equal(a.ReadCells, cellsSorted("6i", "7h")) {
		t.Fatalf("前提: [6i7h] に決まり、行き先の 7八 と駒が抜けた 6九 を読むよう頼むはず: %+v", a)
	}
	read := readAfter(t, false, a.ReadCells, append(slices.Clone(played), "6i7h", "B*6i")...)
	a, err = s.FollowCells(changed, read, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || a.Kind != FollowUnreachable {
		t.Fatalf("駒が抜けたはずの 6九 に後手の角が居るのに ▲7八金 を控えたか足しました: %+v", a)
	}
	// 抜けたマスが空きに読めれば今までどおり控える。
	read = readAfter(t, false, cellsSorted("6i", "7h"), append(slices.Clone(played), "6i7h")...)
	if a, err := s.FollowCells(changed, read, nil); err != nil || !a.Pending {
		t.Fatalf("6九 が空いているのに控えていません: %+v（%v）", a, err)
	}
}

// ⚠️ **行き先が空き・切り出せない（向きも無い "?"）なら決めないこと**（81 マスを読む）。
// ⚠️ **種類が読めない "?" でも、向きが読めていれば先後で確かめること**（成駒は読めないのが普通）。
func TestFollowCellsArrivalMustBeReadable(t *testing.T) {
	to := cellIdx("7f")[0]
	for _, tc := range []struct {
		name string
		read followcam.CellPiece
		ok   bool
	}{
		{"空き", followcam.CellPiece{Cell: to, Piece: ""}, false},
		{"切り出せない", followcam.CellPiece{Cell: to, Piece: "?"}, false},
		{"向きだけ読めて相手の駒", followcam.CellPiece{Cell: to, Piece: "?", Side: recognize.SideDown}, false},
		{"向きだけ読めて指した側の駒", followcam.CellPiece{Cell: to, Piece: "?", Side: recognize.SideUp}, true},
	} {
		s, _ := following(t)
		a, err := s.FollowCells(cellIdx("7g", "7f"), append([]followcam.CellPiece{tc.read}, vacant("7g")...), nil)
		if err != nil {
			t.Fatalf("%s: FollowCells: %v", tc.name, err)
		}
		if a.Pending != tc.ok || a.Applied || len(a.ReadCells) > 0 {
			t.Fatalf("%s: 控えた = %v, want %v: %+v", tc.name, a.Pending, tc.ok, a)
		}
	}
}

// ⚠️ **行き先の駒の種類は比べないこと**（`position.backed` と同じ。種類は認識が一番外すところで、
// 求めると正しい手まで落ちる）。▲7六歩 の 7六 を「先手の香」と読んでも ▲7六歩 を控える。
func TestFollowCellsArrivalIgnoresKind(t *testing.T) {
	s, _ := following(t)
	a, err := s.FollowCells(cellIdx("7g", "7f"), append([]followcam.CellPiece{{Cell: cellIdx("7f")[0], Piece: "L", Side: recognize.SideUp}}, vacant("7g")...), nil)
	if err != nil || !a.Pending {
		t.Fatalf("先後が合っているのに控えていません: %+v（%v）", a, err)
	}
	if a, err := s.FollowConfirm(); err != nil || !a.Applied || a.Moves[0] != "7g7f" {
		t.Fatalf("▲7六歩 になっていません: %+v（%v）", a, err)
	}
}

// ⚠️ **後手目線では、撮った画像の手前側が後手**（先後を入れ替えて比べること）。
// 画面では上下逆なので、▲7六歩 は 3三→3四 が変わったように見え、来た先手の歩は向こう向き（"p"）に読める。
func TestFollowCellsArrivalSideWhenRotated(t *testing.T) {
	for _, tc := range []struct {
		read followcam.CellPiece
		ok   bool
	}{
		{followcam.CellPiece{Cell: cellIdx("3d")[0], Piece: "p", Side: recognize.SideDown}, true},
		{followcam.CellPiece{Cell: cellIdx("3d")[0], Piece: "P", Side: recognize.SideUp}, false},
	} {
		pos := NewPositionService()
		if _, err := pos.Load(hirateBoard); err != nil {
			t.Fatalf("Load: %v", err)
		}
		if _, err := pos.SetViewpoint(true); err != nil {
			t.Fatalf("SetViewpoint: %v", err)
		}
		if _, err := pos.SetTurn(1); err != nil {
			t.Fatalf("SetTurn: %v", err)
		}
		s := NewStudyService(pos)
		if _, err := s.Adopt(); err != nil {
			t.Fatalf("Adopt: %v", err)
		}
		// 駒が抜けた 7七 は、撮った画像では 3三。
		a, err := s.FollowCells(cellIdx("3c", "3d"), append([]followcam.CellPiece{tc.read}, vacant("3c")...), nil)
		if err != nil {
			t.Fatalf("FollowCells: %v", err)
		}
		if a.Pending != tc.ok || a.Applied {
			t.Fatalf("%q（%s）と読んだとき 控えた = %v, want %v: %+v", tc.read.Piece, tc.read.Side, a.Pending, tc.ok, a)
		}
	}
}

// ⚠️ **手が分かれたときは、違いの出るマスと、どの候補の行き先も 1 回で頼むこと**（フロントが読むのは 1 回だけ）。
// ⚠️ **選ぶのには違いの出るマスの読みだけを使うこと** —— 行き先の読みまで渡すと、駒の種類まで比べる
// `followCellFits` が、種類を読み違えた行き先で正しい手まで落とす。
// ▲2二角成（成・不成で分かれる）△3二金: 違いの出るマスは 2二、行き先は 2二 と 3二。3二 の金を銀と読み違えても決まる。
func TestFollowCellsAsksDiffAndArrivalsTogether(t *testing.T) {
	s, _ := following(t)
	if _, err := s.followApply([]string{"7g7f", "3c3d"}, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	changed := cellIdx("8h", "2b", "4a", "3b")
	a, err := s.FollowCells(changed, nil, nil)
	if err != nil {
		t.Fatalf("FollowCells: %v", err)
	}
	if a.Applied || a.Pending || !slices.Equal(a.ReadCells, cellsSorted("3b", "2b", "8h", "4a")) {
		t.Fatalf("違いの出る 2二 と行き先の 3二・駒が抜けた 8八 と 4一 を頼むはず: %+v", a)
	}
	read := readAfter(t, false, a.ReadCells, "7g7f", "3c3d", "8h2b+", "4a3b")
	for i := range read {
		if read[i].Cell == cellIdx("3b")[0] {
			read[i].Piece = "s" // 後手の金を後手の銀と読み違えた（先後は合っている）
		}
	}
	a, err = s.FollowCells(changed, read, nil)
	if err != nil || !a.Pending {
		t.Fatalf("行き先の種類の読み違いで決まりませんでした: %+v（%v）", a, err)
	}
	if a, err := s.FollowConfirm(); err != nil || !a.Applied || !slices.Equal(a.Moves, []string{"8h2b+", "4a3b"}) {
		t.Fatalf("▲2二角成 △3二金 になっていません: %+v（%v）", a, err)
	}
}
