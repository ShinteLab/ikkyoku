package app

// 成・不成と打った駒を見た目で決めるテスト（2026-12-06 に followstudy_test.go から分けた）。

import (
	"slices"
	"testing"

	"github.com/ShinteLab/core/sfen"
	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/position"
	"github.com/ShinteLab/ikkyoku/recognize"
)

// ---- 成・不成を見た目で決める（`followPromoPairs` / `followApplyPromo`。2026-10-07）--------------------
//
// ⚠️ **ここが守っているのは「成駒を読めなくても、動く前と後で見た目が変わったかで成・不成を決める」こと**。
// 実機（ゲーム画面）で龍を「飛」と読み、▲2三飛成 を 2f2c、△8七飛成 を 8f8g（不成）と記録した。
// ⚠️ **将棋の見込みは使わない**（敵陣に入った飛車でも、証拠が無ければ今までどおり読んだ盤で決める）。

// promoRookLine は ▲2四飛 まで（飛車が 2四 に居て、次の ▲2三飛 は成りも不成も指せる）。
var promoRookLine = []string{"7g7f", "3c3d", "2g2f", "4a3b", "2f2e", "8c8d", "2e2d", "2c2d", "2h2d", "8d8e"}

// promoStudy は promoRookLine まで進め、先端を比べる相手の局面にした解析タブを返す。
func promoStudy(t *testing.T) *StudyService {
	t.Helper()
	s, _ := following(t)
	if _, err := s.followApply(promoRookLine, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	s.markBase()
	return s
}

// ⚠️ **成りも不成も指せる手は、決める前に見た目を比べてもらうこと。そのとき何も動かさないこと。**
// 2三 を「飛」と読んだ 1 枚（実機と同じ）。
func TestFollowAutoAsksToComparePromotion(t *testing.T) {
	s := promoStudy(t)
	board := boardAfter(t, append(slices.Clone(promoRookLine), "2d2c")...)
	rev := s.State().Rev
	a, err := s.FollowAuto(board, realConf(board, 0.9), nil, nil)
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	want := []followcam.CellPair{{From: cellIdx("2d")[0], To: cellIdx("2c")[0]}}
	if a.Applied || a.Pending || !slices.Equal(a.Compare, want) {
		t.Fatalf("見た目を比べるよう頼むはず: %+v", a)
	}
	if s.State().Rev != rev || s.pendingMoves() != nil || len(s.study.MainLine()) != len(promoRookLine) {
		t.Fatal("頼んだだけなのに局面か控えが動きました")
	}
}

// ⚠️ **成る手と成らない手が同点で 1 つに決まらないときも、見た目を比べてもらうこと**（2026-10-08）。
// ゲーム画面の ▲6四銀成 で、行き先の駒を成銀とも銀とも読めず、2 通りのまま 4 秒ごとに 81 マスを読み直して
// 110 秒かかった（見た目を比べるのは、手が 1 つに決まったときだけだった）。2三 を金と読んだ 1 枚で再現する。
func TestFollowAutoAsksToCompareWhenPromotionTies(t *testing.T) {
	s := promoStudy(t)
	b, err := position.FromSFEN(boardAfter(t, append(slices.Clone(promoRookLine), "2d2c")...))
	if err != nil {
		t.Fatalf("FromSFEN: %v", err)
	}
	gold, err := position.NewCell(sfen.Gold, true, false)
	if err != nil {
		t.Fatalf("NewCell: %v", err)
	}
	if err := b.Set(2, 7, gold); err != nil { // 2三
		t.Fatalf("Set: %v", err)
	}
	board := b.SFEN()
	rev := s.State().Rev
	a, err := s.FollowAuto(board, realConf(board, 0.9), nil, nil)
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	want := []followcam.CellPair{{From: cellIdx("2d")[0], To: cellIdx("2c")[0]}}
	if a.Applied || a.Pending || !slices.Equal(a.Compare, want) {
		t.Fatalf("成・不成が同点なのに見た目を比べるよう頼んでいません: %+v", a)
	}
	if s.State().Rev != rev || s.pendingMoves() != nil {
		t.Fatal("頼んだだけなのに局面か控えが動きました")
	}
	// 証拠（見た目が変わった）を添えると、成りで控える。
	a, err = s.FollowAuto(board, realConf(board, 0.9), nil, []PromoEvidence{{From: want[0].From, To: want[0].To, Sim: 0.4}})
	if err != nil || !a.Pending || !slices.Equal(s.pendingMoves(), []string{"2d2c+"}) {
		t.Fatalf("証拠を添えたのに成りで控えていません: %+v（%v） pending=%v", a, err, s.pendingMoves())
	}
}

// ⚠️ **速い経路で成らない手を決めたら、行き先の見た目が動く前の駒と同じかを確かめること**（2026-10-08。`followLooksDiffer`）。
// ゲーム画面で銀をつまむと、浮いた銀のマスと光った行き先のマスが変わり、光ったマスを手前側の歩と読んで（先後は合う）
// つまんだだけの △5三銀 を足した。実測で、つまんだ銀と光ったマスの近さは 0.499、本当に動いた金は 0.977。
// ⚠️ **行き先を読むのと同じ 1 回で比べも頼むこと**（`Compare`）・⚠️ **測れなければ（証拠が無ければ）止めないこと**。
func TestFollowCellsChecksLooksOfPlainMove(t *testing.T) {
	changed := cellIdx("7f", "7e")
	for _, tc := range []struct {
		name    string
		promo   []PromoEvidence
		pending bool
	}{
		{"見た目が違う（つまんだだけ）", []PromoEvidence{{From: cellIdx("7f")[0], To: cellIdx("7e")[0], Sim: 0.499}}, false},
		{"見た目が同じ（動いた）", []PromoEvidence{{From: cellIdx("7f")[0], To: cellIdx("7e")[0], Sim: 0.977}}, true},
		{"測れなかった", []PromoEvidence{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := promoStudy(t)
			a, err := s.FollowCells(changed, nil, nil)
			if err != nil {
				t.Fatalf("FollowCells: %v", err)
			}
			want := []followcam.CellPair{{From: cellIdx("7f")[0], To: cellIdx("7e")[0]}}
			if len(a.ReadCells) == 0 || !slices.Equal(a.Compare, want) {
				t.Fatalf("行き先を読むのと同じ 1 回で見た目の比べを頼んでいません: %+v", a)
			}
			read := readAfter(t, false, a.ReadCells, append(slices.Clone(promoRookLine), "7f7e")...)
			a, err = s.FollowCells(changed, read, tc.promo)
			if err != nil {
				t.Fatalf("FollowCells: %v", err)
			}
			if a.Pending != tc.pending || a.Applied {
				t.Fatalf("pending=%v, want %v: %+v", a.Pending, tc.pending, a)
			}
		})
	}
}

// ⚠️ **行き先が空きと読めても、動く前の駒と見た目が同じ（`promoSameFrom` 以上）なら「駒が来た」と見なすこと**
// （2026-10-08。`followBackedByLooks`）。ゲーム画面は直前の手のマスを赤く塗り、その上の駒を空きと読む。▲7九玉 が
// 相手の次の手まで入らなかった（実測の近さ 0.982）。⚠️ **間の値・証拠が無ければ今までどおり足さない**。
func TestFollowCellsArrivalBackedByLooks(t *testing.T) {
	changed := cellIdx("7f", "7e")
	ev := func(sim float64) []PromoEvidence {
		return []PromoEvidence{{From: cellIdx("7f")[0], To: cellIdx("7e")[0], Sim: sim}}
	}
	for _, tc := range []struct {
		name    string
		promo   []PromoEvidence
		pending bool
	}{
		{"見た目が同じ", ev(0.982), true},
		{"間の値", ev(0.72), false},
		{"証拠が無い", []PromoEvidence{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := promoStudy(t)
			a, err := s.FollowCells(changed, nil, nil)
			if err != nil || len(a.ReadCells) == 0 {
				t.Fatalf("前提: 行き先を読むよう頼むはず: %+v（%v）", a, err)
			}
			read := readAfter(t, false, a.ReadCells, append(slices.Clone(promoRookLine), "7f7e")...)
			for i := range read {
				if read[i].Cell == cellIdx("7e")[0] {
					read[i].Piece, read[i].Side = "", "" // 色付けの上の駒を空きと読んだ
				}
			}
			a, err = s.FollowCells(changed, read, tc.promo)
			if err != nil {
				t.Fatalf("FollowCells: %v", err)
			}
			if a.Pending != tc.pending || a.Applied {
				t.Fatalf("pending=%v, want %v: %+v", a.Pending, tc.pending, a)
			}
		})
	}
}

// ⚠️ **見た目が変わっていれば、「飛」と読めていても成りで控え、確かめでも成りで足すこと。**
// ⚠️ **同じなら不成・間の値なら今までどおり（読んだ盤で決める）。**
func TestFollowAutoDecidesPromotionByLooks(t *testing.T) {
	ev := func(sim float64) []PromoEvidence {
		return []PromoEvidence{{From: cellIdx("2d")[0], To: cellIdx("2c")[0], Sim: sim}}
	}
	for _, tc := range []struct {
		sim  float64
		want string
	}{{0.5, "2d2c+"}, {0.95, "2d2c"}, {0.7, "2d2c"}} {
		s := promoStudy(t)
		board := boardAfter(t, append(slices.Clone(promoRookLine), "2d2c")...)
		a, err := s.FollowAuto(board, realConf(board, 0.9), nil, ev(tc.sim))
		if err != nil || !a.Pending || len(a.Compare) > 0 {
			t.Fatalf("近さ %.2f: 控えていません: %+v（%v）", tc.sim, a, err)
		}
		if p := s.pendingMoves(); !slices.Equal(p, []string{tc.want}) {
			t.Fatalf("近さ %.2f: 控えた手 = %v, want %s", tc.sim, p, tc.want)
		}
		a, err = s.FollowConfirm()
		if err != nil || !a.Applied || !slices.Equal(a.Moves, []string{tc.want}) {
			t.Fatalf("近さ %.2f: 確かめで %s を足していません: %+v（%v）", tc.sim, tc.want, a, err)
		}
	}
}

// ⚠️ **2 枚目を 81 マスで読んでも、証拠を添えれば控えと同じ答えで足すこと**（2 枚目でも頼み直し、同じ盤になる）。
func TestFollowAutoPromotionSecondFrame(t *testing.T) {
	s := promoStudy(t)
	board := boardAfter(t, append(slices.Clone(promoRookLine), "2d2c")...)
	ev := []PromoEvidence{{From: cellIdx("2d")[0], To: cellIdx("2c")[0], Sim: 0.4}}
	if a, _ := s.FollowAuto(board, realConf(board, 0.9), nil, ev); !a.Pending {
		t.Fatalf("前提: 1 枚目で控えるはず: %+v", a)
	}
	if a, _ := s.FollowAuto(board, realConf(board, 0.9), nil, nil); len(a.Compare) == 0 || s.pendingMoves() == nil {
		t.Fatalf("2 枚目でも見た目を比べるよう頼み、控えは残すはず: %+v", a)
	}
	a, err := s.FollowAuto(board, realConf(board, 0.9), nil, ev)
	if err != nil || !a.Applied || !slices.Equal(a.Moves, []string{"2d2c+"}) {
		t.Fatalf("▲2三飛成 を足していません: %+v（%v）", a, err)
	}
}

// ⚠️ **比べる相手の局面が無ければ頼まず、今までどおり読んだ盤で決めること**（見た目を比べる 1 枚が無い）。
func TestFollowAutoNoComparisonWithoutBase(t *testing.T) {
	s, _ := following(t)
	if _, err := s.followApply(promoRookLine, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	board := boardAfter(t, append(slices.Clone(promoRookLine), "2d2c")...)
	a, err := s.FollowAuto(board, realConf(board, 0.9), nil, nil)
	if err != nil || !a.Pending || len(a.Compare) > 0 {
		t.Fatalf("比べる相手が無いのに頼んだか、控えていません: %+v（%v）", a, err)
	}
	if p := s.pendingMoves(); !slices.Equal(p, []string{"2d2c"}) {
		t.Fatalf("控えた手 = %v, want [2d2c]", p)
	}
}

// ⚠️ **後手の駒・後手目線（撮った画像が上下逆）でも、同じく見た目で決めること。**
// 朝の実機の △8七飛成（8f8g を不成で記録した）と同じ形。撮った画像では後手の龍が手前（大文字の「R」）に写る。
func TestFollowAutoPromotionGoteRotated(t *testing.T) {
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
	line := []string{"7g7f", "8c8d", "2g2f", "8d8e", "2f2e", "8e8f", "8g8f", "8b8f", "2e2d"}
	if _, err := s.followApply(line, s.State().Rev, false); err != nil {
		t.Fatalf("followApply: %v", err)
	}
	s.markBase()
	after, err := position.FromSFEN(boardAfter(t, append(slices.Clone(line), "8f8g")...))
	if err != nil {
		t.Fatalf("FromSFEN: %v", err)
	}
	board := after.Rotate180().SFEN() // 撮った画像の向き
	a, err := s.FollowAuto(board, realConf(board, 0.9), nil, nil)
	if err != nil {
		t.Fatalf("FollowAuto: %v", err)
	}
	pair := followcam.CellPair{From: 80 - cellIdx("8f")[0], To: 80 - cellIdx("8g")[0]}
	if a.Pending || !slices.Equal(a.Compare, []followcam.CellPair{pair}) {
		t.Fatalf("撮った画像の向きで 8六→8七 を比べるよう頼むはず: %+v", a)
	}
	a, err = s.FollowAuto(board, realConf(board, 0.9), nil, []PromoEvidence{{From: pair.From, To: pair.To, Sim: 0.55}})
	if err != nil || !a.Pending {
		t.Fatalf("控えていません: %+v（%v）", a, err)
	}
	if a, err := s.FollowConfirm(); err != nil || !a.Applied || !slices.Equal(a.Moves, []string{"8f8g+"}) {
		t.Fatalf("△8七飛成 になっていません: %+v（%v）", a, err)
	}
}

// ⚠️ **速い経路でも、成・不成で分かれたら見た目を比べてもらい、その証拠を読んだマスより先に使うこと**。
// 2二 を「角」（成っていない姿）と読んでも、見た目が変わっていれば ▲2二角成。
func TestFollowCellsPromotionByLooks(t *testing.T) {
	for _, tc := range []struct {
		sim  float64
		read string
		want string
	}{{0.4, "B", "8h2b+"}, {0.95, "?", "8h2b"}} {
		s, _ := following(t)
		if _, err := s.followApply([]string{"7g7f", "3c3d"}, s.State().Rev, false); err != nil {
			t.Fatalf("followApply: %v", err)
		}
		s.markBase()
		changed := cellIdx("8h", "2b")
		a, err := s.FollowCells(changed, nil, nil)
		pair := followcam.CellPair{From: cellIdx("8h")[0], To: cellIdx("2b")[0]}
		if err != nil || !slices.Equal(a.Compare, []followcam.CellPair{pair}) || !slices.Equal(a.ReadCells, cellsSorted("2b", "8h")) {
			t.Fatalf("2二 を読み、8八→2二 の見た目を比べるよう頼むはず: %+v（%v）", a, err)
		}
		read := append([]followcam.CellPiece{{Cell: cellIdx("2b")[0], Piece: tc.read, Side: recognize.SideUp}}, vacant("8h")...)
		a, err = s.FollowCells(changed, read, []PromoEvidence{{From: pair.From, To: pair.To, Sim: tc.sim}})
		if err != nil || !a.Pending {
			t.Fatalf("近さ %.2f: 控えていません: %+v（%v）", tc.sim, a, err)
		}
		if a, err := s.FollowConfirm(); err != nil || !a.Applied || a.Moves[0] != tc.want {
			t.Fatalf("近さ %.2f: %s になっていません: %+v（%v）", tc.sim, tc.want, a, err)
		}
	}
}
