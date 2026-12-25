package followcam

// 速い経路の撮る側（`fastCells`）の歯止め（2026-10-07）。
//
// ⚠️ **ここが守っているのは 3 つ。**
//   - **比べる相手（`SetCellBase`）が無ければ使わないこと**（81 マスを読む）
//   - **ふるいが「変化して止まった」と言った 1 枚でしか使わないこと**（保険の 1 枚は答え合わせの役）
//   - **変わったマスの番号が、塗り替えたマスだけになること**
//
// 下半分は**変わったマスの組で「止まった」と見なすふるい**（`gateReadCells`。2026-10-07）の歯止め:
//   - **盤全体が動き続けても、変わったマスの組が 2 枚続けて同じなら速い経路に入ること**（ゲーム画面の演出）
//   - **組が毎周変わるあいだは待つこと**（手が盤の上を動いている）
//   - **速い経路で決まらなかった組は見なさないこと**（`cellsFailed`。それでも待つ上限で読むこと）
//   - **何も変わっていない組が続くのは「変わっていない」に数えること**（保険の 1 枚を飢えさせない）
//   - **説明の付かない組（`CellsUnclear`）は盤全体が止まっていても待つ上限まで待つこと**（2026-10-08。組が変われば待たない）
//   - **81 マスで「何も指していない」と出た組・光っているだけの組（`CellsUnmoved`）は「変わっていない」に数えること**（2026-10-08。保険は残る）
//   - **変わったマスが多い組も解析タブ側へ渡すこと**（2026-10-08。光っているだけかはあちらが決める）
//   - **81 マスの読みで手が見つかったら「動いていない」組を忘れること**（2026-10-08。`ForgetUnmoved`）

import (
	"image"
	"image/color"
	"slices"
	"testing"
)

// fastImg は `CaptureQuiet` と同じ順に、変わったマスを測ってから速い経路で扱えるかを返す。
func (s *Camera) fastImg(img image.Image) (cells []int, comparable, fast bool) {
	fc := s.cellsOf(img)
	return fc.cells, fc.ok, s.fastCells(fc)
}

// paintCell は r 行 c 列のマスを塗りつぶす（指し手のつもり）。
func paintCell(img *image.RGBA, r, c int) {
	x, y := gateBoard.Min.X+c*20, gateBoard.Min.Y+r*20
	for yy := y; yy < y+20; yy++ {
		for xx := x; xx < x+20; xx++ {
			img.SetRGBA(xx, yy, color.RGBA{R: 30, G: 20, B: 10, A: 255})
		}
	}
}

// gameFrame は**ゲーム画面の演出が重なった 1 枚**（2026-10-07）。cells のマスを塗り（指し手のつもり）、
// 7 行目に小さな光を 3 つ置く。光は n で場所が変わり、前の 1 枚との画素差分はふるいのしきい値を超えるが、
// 1 マスの内側の 1 割強しか塗らないので変わったマスには数えない。
func gameFrame(n int, cells ...int) *image.RGBA {
	img := gateFrame()
	for _, i := range cells {
		paintCell(img, i/9, i%9)
	}
	for k := 0; k < 3; k++ {
		col := (n*3 + k) % 9
		x, y := gateBoard.Min.X+col*20+8, gateBoard.Min.Y+6*20+8
		for yy := y; yy < y+5; yy++ {
			for xx := x; xx < x+5; xx++ {
				img.SetRGBA(xx, yy, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	return img
}

// gameService は比べる相手（演出の無い 1 枚）を入れ、ふるいに 1 枚目を通した Camera。
func gameService(t *testing.T) *Camera {
	t.Helper()
	s := fastService()
	s.fol.lastQuiet = gateFrame()
	s.SetCellBase()
	if got := s.gateImg(gameFrame(0)); got != "" {
		t.Fatalf("1 枚目なのに省きました: %q", got)
	}
	return s
}

// fastService は 9x9（1 マス 20px）のマス割りを控えた Camera。
func fastService() *Camera {
	s := gateService()
	rects := make([]image.Rectangle, 81)
	for r := 0; r < 9; r++ {
		for c := 0; c < 9; c++ {
			x, y := gateBoard.Min.X+c*20, gateBoard.Min.Y+r*20
			rects[r*9+c] = image.Rect(x, y, x+20, y+20)
		}
	}
	s.fol.cellRects, s.fol.cellRegion, s.fol.cellBounds = rects, gateBoard, image.Rect(0, 0, 400, 300)
	return s
}

func TestFastCellsNeedsBase(t *testing.T) {
	s := fastService()
	s.fol.gateRead = gateReadSettled
	if _, comparable, fast := s.fastImg(gateMoved(0)); comparable || fast {
		t.Fatal("比べる相手が無いのに速い経路を使いました")
	}
}

func TestFastCellsOnlyWhenSettled(t *testing.T) {
	s := fastService()
	s.fol.lastQuiet = gateFrame()
	s.SetCellBase()
	for _, why := range []string{gateReadFirst, gateReadRestless, gateReadInsurance} {
		s.fol.gateRead = why
		cells, comparable, fast := s.fastImg(gateMoved(0))
		if fast {
			t.Fatalf("ふるいの理由が %q なのに速い経路を使いました", why)
		}
		// ⚠️ **変わったマスは返すこと**（81 マスを読んだあと `FrameFits` に使う）。
		if !comparable || !slices.Equal(cells, []int{1*9 + 1}) {
			t.Fatalf("ふるいの理由が %q のとき、変わったマスを返していません: %v（%v）", why, cells, comparable)
		}
	}
}

func TestFastCellsFindsTheChangedCell(t *testing.T) {
	s := fastService()
	s.fol.lastQuiet = gateFrame()
	s.SetCellBase()
	s.fol.gateRead = gateReadSettled
	// gateMoved(0) は (120,80)-(140,100) ＝ 2 行目・2 列目のマス。
	cells, _, fast := s.fastImg(gateMoved(0))
	if !fast {
		t.Fatal("速い経路を使いませんでした")
	}
	if !slices.Equal(cells, []int{1*9 + 1}) {
		t.Fatalf("変わったマス = %v, want [10]", cells)
	}
	// 何も変わっていなければ空（ok は真。呼ぶ側は「同じ」として省く）。
	if cells, _, fast := s.fastImg(gateFrame()); !fast || len(cells) != 0 {
		t.Fatalf("何も変わっていないのに %v（fast=%v）", cells, fast)
	}
}

// ⚠️ **盤全体が動き続けても、変わったマスの組が 2 枚続けて同じなら止まったと見なすこと**（2026-10-07 に実機で踏んだ）。
//
// **実機の症状**: ゲーム画面は駒を掴むと行き先が光り、「技有」の演出や盤の減光が重なるので、盤全体の画素は
// 止まらなかった。ふるいは `moving` を言い続け、待つ上限で 81 マスを読み（3〜5 秒）、確かめでもう一度読んで、
// 指してから手が入るまで 1 手 10 秒かかった（速い経路は止まってからでないと使えなかった）。
func TestGateSettlesWhenCellsStayTheSame(t *testing.T) {
	s := gameService(t)
	moved := 1*9 + 1
	if got := s.gateImg(gameFrame(1, moved)); got != gateSkipMoving {
		t.Fatalf("指した 1 枚目で %q（組がまだ 1 枚しか無いので待つはず）", got)
	}
	if got := s.gateImg(gameFrame(2, moved)); got != "" || s.fol.gateRead != gateReadCells {
		t.Fatalf("組が 2 枚続けて同じなのに %q / %q（止まったと見なしていない）", got, s.fol.gateRead)
	}
	cells, _, fast := s.fastImg(gameFrame(2, moved))
	if !fast || !slices.Equal(cells, []int{moved}) {
		t.Fatalf("速い経路を使っていません: %v（fast=%v）", cells, fast)
	}
}

// ⚠️ **組が毎周変わるあいだは待つこと**（手が盤の上を動いている）。⚠️ 待つ上限では今までどおり読む。
func TestGateWaitsWhileCellsChange(t *testing.T) {
	s := gameService(t)
	for i := 1; i < gateMovingMax; i++ {
		if got := s.gateImg(gameFrame(i, 9+i%9)); got != gateSkipMoving {
			t.Fatalf("%d 周目で %q（変わったマスが動いているのに止まったと見なした）", i, got)
		}
	}
	if got := s.gateImg(gameFrame(gateMovingMax, 9+gateMovingMax%9)); got != "" || s.fol.gateRead != gateReadRestless {
		t.Fatalf("待つ上限で %q / %q（止まらなくても、いずれ読むはず）", got, s.fol.gateRead)
	}
}

// ⚠️ **速い経路で決まらなかった組は、続いても止まったと見なさないこと**（`cellsFailed`）。
// 駒を掴んだまま行き先が光り続けると同じ組が続くので、見なすと 0.5 秒ごとに 81 マスを読む。
// ⚠️ **それでも待つ上限では読むこと**（止まらなくても、いずれ読む）。
func TestGateIgnoresFailedCells(t *testing.T) {
	s := gameService(t)
	moved := 1*9 + 1
	s.markCellsFailed(s.cellsOf(gameFrame(0, moved))) // フロントが 81 マスを読み直した（`RecognizeQuiet`）
	for i := 1; i < gateMovingMax; i++ {
		if got := s.gateImg(gameFrame(i, moved)); got != gateSkipMoving {
			t.Fatalf("%d 周目で %q（決まらなかった組で止まったと見なした）", i, got)
		}
	}
	if got := s.gateImg(gameFrame(gateMovingMax, moved)); got != "" || s.fol.gateRead != gateReadRestless {
		t.Fatalf("待つ上限で %q / %q（止まらなくても、いずれ読むはず）", got, s.fol.gateRead)
	}
}

// ⚠️ **変わったマスが多い組も解析タブ側へ渡すこと**（2026-10-08。駒台の駒をつまむと打てるマスが光る。光っているだけかは
// 解析タブ側が決める）。⚠️ **そこで決まらずに 81 マスへ回した組（`RecognizeQuiet`）は、決まらなかった組として覚えること**。
func TestFastCellsPassesManyCells(t *testing.T) {
	s := gameService(t)
	many := []int{}
	for i := 0; i <= cellFastMax; i++ {
		many = append(many, 2*9+i%9+9*(i/9))
	}
	s.gateImg(gameFrame(1, many...))
	if got := s.gateImg(gameFrame(2, many...)); got != "" || s.fol.gateRead != gateReadCells {
		t.Fatalf("前提: 組が 2 枚続けて同じなら読むはず: %q / %q", got, s.fol.gateRead)
	}
	if cells, _, fast := s.fastImg(gameFrame(2, many...)); !fast || len(cells) != len(many) {
		t.Fatalf("変わったマスが多い組を渡していません: fast=%v cells=%v", fast, cells)
	}
	s.markCellsFailed(s.cellsOf(gameFrame(2, many...))) // 解析タブ側で決まらず、81 マスを読んだ（`RecognizeQuiet`）
	if got := s.gateImg(gameFrame(3, many...)); got != gateSkipMoving {
		t.Fatalf("81 マスへ回した組で、また止まったと見なしました: %q", got)
	}
}

// ⚠️ **比べる相手を替えたら、決まらなかった組と前の周の組を忘れること**（相手が違えば同じ組でも意味が違う）。
func TestSetCellBaseForgetsCells(t *testing.T) {
	s := gameService(t)
	s.markCellsFailed(s.cellsOf(gameFrame(0, 10)))
	gen := s.fol.cellGen
	s.fol.lastQuiet = gameFrame(0, 10)
	s.SetCellBase()
	if s.fol.cellsFailed.ok || s.fol.gateCells.ok || s.fol.cellGen == gen {
		t.Fatalf("比べる相手を替えたのに残っています: failed=%+v gate=%+v gen=%d→%d", s.fol.cellsFailed, s.fol.gateCells, gen, s.fol.cellGen)
	}
	// 替える前に測った組（前の版）とは、同じ組でも「2 枚続けて同じ」にならないこと。
	old := frameCells{cells: []int{}, ok: true, gen: gen}
	if old.same(s.cellsOf(gameFrame(1, 10))) {
		t.Fatal("前の版の組と比べました")
	}
}

// ⚠️ **何も変わっていない組が続くのは「変わっていない」に数えること**（2026-10-07）。
//
// 演出だけが動いているあいだ（比べる相手から、どのマスも変わっていない）は `same` で省く（81 マスは読まない）。
// ⚠️ **それでも保険（`gateSkipMax`）では読むこと** —— 待つ上限の周に数えると演出のあいだ 8 周ごとに 81 マスを
// 読み、数え直すと保険が二度と来ない（変わったマスの測り違いで手を見落としたとき戻れない）。
func TestGateCountsEmptyCellsAsUnchanged(t *testing.T) {
	s := gameService(t)
	for i := 1; i < gateSkipMax; i++ {
		if got := s.gateImg(gameFrame(i)); got != cellSkipSame {
			t.Fatalf("%d 周目で %q（何も変わっていないのに待つか読みました）", i, got)
		}
	}
	if got := s.gateImg(gameFrame(gateSkipMax)); got != "" || s.fol.gateRead != gateReadInsurance {
		t.Fatalf("省き続けたのに %q / %q（保険の 1 枚が来ない）", got, s.fol.gateRead)
	}
}

// ⚠️ **読んで「駒は動いていない」と確かめた組（`CellsUnmoved`）は、続くあいだ「変わっていない」に数えること**
// （2026-10-08）。駒を掴んで行き先が光っているあいだ、81 マスを読まない。⚠️ **それでも保険（`gateSkipMax`）では
// 読むこと**・⚠️ **組が変われば（指した）すぐ止まったかを見ること**・⚠️ **止まった 1 枚でも同じ組なら読まないこと**。
func TestGateCountsUnmovedCellsAsUnchanged(t *testing.T) {
	s := gameService(t)
	lifted := 7*9 + 1
	s.fol.lastQuiet = gameFrame(0, lifted)
	s.CellsUnmoved() // 解析タブ側が `LooksOnly` を返した
	for i := 1; i < gateSkipMax; i++ {
		if got := s.gateImg(gameFrame(i, lifted)); got != cellSkipSame {
			t.Fatalf("%d 周目で %q（駒は動いていないと確かめた組なのに待つか読みました）", i, got)
		}
	}
	if got := s.gateImg(gameFrame(gateSkipMax, lifted)); got != "" || s.fol.gateRead != gateReadInsurance {
		t.Fatalf("省き続けたのに %q / %q（保険の 1 枚が来ない）", got, s.fol.gateRead)
	}

	// 指した（組が変わった）。2 枚続けて同じなら速い経路に入る。
	moved := []int{lifted, 6*9 + 1}
	s.gateImg(gameFrame(1, moved...))
	if got := s.gateImg(gameFrame(2, moved...)); got != "" || s.fol.gateRead != gateReadCells {
		t.Fatalf("組が変わったのに %q / %q（止まったと見なしていない）", got, s.fol.gateRead)
	}

	// 盤全体が止まった 1 枚でも、確かめた組のままなら読まない。
	s.gateImg(gameFrame(3, lifted))
	s.fol.gateDirty = true
	if got := s.gateImg(gameFrame(3, lifted)); got != cellSkipSame {
		t.Fatalf("止まった 1 枚で %q（確かめた組なのに読みました）", got)
	}
}

// ⚠️ **説明の付かない組（`CellsUnclear`）は、盤全体が止まっていても待つ上限まで待ってから読むこと**（2026-10-08）。
// 駒を掴んで考えているあいだ、すぐ 81 マスを読むと 1 周が塞がり、指した手と応手がまとめて遅れた。
// ⚠️ **待つ上限では読むこと**・⚠️ **組が変われば（指した）待たずに止まったかを見ること**。
func TestGateWaitsOnUnclearCells(t *testing.T) {
	s := gateServiceStatic(t)
	lifted := 7*9 + 1
	still := gameFrame(1, lifted)
	if got := s.gateImg(still); got != gateSkipMoving {
		t.Fatalf("前提: 変わった 1 枚目は待つはず: %q", got)
	}
	if got := s.gateImg(still); got != "" || s.fol.gateRead != gateReadSettled {
		t.Fatalf("前提: 止まったら速い経路へ: %q / %q", got, s.fol.gateRead)
	}
	s.fol.lastQuiet = still
	s.CellsUnclear() // 速い経路が NoMoves を返した
	for i := 1; i < gateMovingMax; i++ {
		if got := s.gateImg(still); got != gateSkipMoving {
			t.Fatalf("%d 周目で %q（説明の付かない組のまま読むか、待つのをやめました）", i, got)
		}
	}
	if got := s.gateImg(still); got != "" || s.fol.gateRead != gateReadRestless {
		t.Fatalf("待つ上限で %q / %q（止まらなくても、いずれ読むはず）", got, s.fol.gateRead)
	}

	// 指した（組が変わった）なら、待たずに止まったかを見る。
	s.fol.lastQuiet = still
	s.CellsUnclear()
	moved := gameFrame(1, lifted, 6*9+1)
	if got := s.gateImg(moved); got != gateSkipMoving {
		t.Fatalf("指した 1 枚目で %q", got)
	}
	if got := s.gateImg(moved); got != "" || s.fol.gateRead != gateReadSettled {
		t.Fatalf("組が変わって止まったのに %q / %q（待ち続けた）", got, s.fol.gateRead)
	}
}

// gateServiceStatic は gameService のあと、光の位置が同じ 1 枚を 2 回通して「変わっていない」まで落ち着かせる。
func gateServiceStatic(t *testing.T) *Camera {
	t.Helper()
	s := gameService(t)
	s.gateImg(gameFrame(1))
	s.gateImg(gameFrame(1))
	return s
}

// ⚠️ **比べる相手を替えたら、「駒は動いていない」組も忘れること**（相手が違えば同じ組でも意味が違う）。
func TestSetCellBaseForgetsUnmovedCells(t *testing.T) {
	s := gameService(t)
	s.fol.lastQuiet = gameFrame(0, 10)
	s.CellsUnmoved()
	if !s.fol.cellsUnmoved.ok {
		t.Fatal("前提: 組を覚えていません")
	}
	s.SetCellBase()
	if s.fol.cellsUnmoved.ok {
		t.Fatalf("比べる相手を替えたのに残っています: %+v", s.fol.cellsUnmoved)
	}
}

// ⚠️ **1 つの判定に「動いていない」と「先端と合っている」が並んだら、組を覚えたまま残さないこと**（2026-11-13。`Judge`）。
// 中継セッションが `CellsUnmoved` → `SetCellBase` を続けて呼んでいたときと同じ結果（上のテスト）。
func TestJudgeForgetsWhenBaseChanges(t *testing.T) {
	s := gameService(t)
	s.fol.lastQuiet = gameFrame(0, 10)
	s.Judge(Verdict{Unmoved: true})
	if !s.fol.cellsUnmoved.ok {
		t.Fatal("前提: 組を覚えていません")
	}
	s.Judge(Verdict{Unmoved: true, AtFrame: true})
	if s.fol.cellsUnmoved.ok {
		t.Fatalf("比べる相手を替えたのに組が残っています: %+v", s.fol.cellsUnmoved)
	}
}

// ⚠️ **81 マスの読みで手が見つかったら、「駒は動いていない」組を忘れること**（`ForgetUnmoved`。2026-10-08）。
// 覚えたままだと次の 1 枚が `same` で省かれ、控えが捨てられて確かめが次の保険（10 秒後）まで延びた。
func TestForgetUnmovedReadsTheSetAgain(t *testing.T) {
	s := gameService(t)
	lifted := 7*9 + 1
	s.fol.lastQuiet = gameFrame(0, lifted)
	s.CellsUnmoved()
	if got := s.gateImg(gameFrame(1, lifted)); got != cellSkipSame {
		t.Fatalf("前提: 覚えた組は省くはず: %q", got)
	}
	s.ForgetUnmoved()
	if got := s.gateImg(gameFrame(2, lifted)); got == cellSkipSame {
		t.Fatalf("忘れたのにまだ省きました: %q", got)
	}
}

// ⚠️ **ComparePieces は測るだけ**（2026-10-07）。比べる相手が無ければ -1（証拠にしない）、同じ駒なら 1 に近いこと。
func TestComparePieces(t *testing.T) {
	s := fastService()
	if got := s.ComparePieces([]CellPair{{From: 10, To: 10}}); len(got) != 1 || got[0] != -1 {
		t.Fatalf("比べる相手が無いのに測りました: %v", got)
	}
	img := gateFrame()
	// 2 行目・2 列目のマスに字の代わりの模様（L 字）を描く。
	x0, y0 := gateBoard.Min.X+20, gateBoard.Min.Y+20
	for y := y0 + 4; y < y0+16; y++ {
		for x := x0 + 4; x < x0+8; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 30, G: 20, B: 10, A: 255})
		}
	}
	for x := x0 + 4; x < x0+16; x++ {
		for y := y0 + 13; y < y0+16; y++ {
			img.SetRGBA(x, y, color.RGBA{R: 30, G: 20, B: 10, A: 255})
		}
	}
	s.fol.lastQuiet = img
	s.SetCellBase()
	got := s.ComparePieces([]CellPair{{From: 10, To: 10}, {From: 10, To: 99}})
	if got[0] < 0.99 {
		t.Fatalf("同じ駒なのに %.3f", got[0])
	}
	if got[1] != -1 {
		t.Fatalf("盤の外のマスを測りました: %v", got[1])
	}
}

// faintMoved は paintFaint の 1 枚で、マスの縁（変わったマスの測りに入らない外側 15%）も塗って、盤全体の差が線を越えるようにしたもの。
func faintMoved(cells ...int) *image.RGBA {
	img := gateFrame()
	for _, i := range cells {
		paintFaint(img, i/9, i%9)
		x0, y0 := gateBoard.Min.X+i%9*20, gateBoard.Min.Y+i/9*20
		for x := x0; x < x0+20; x++ {
			img.SetRGBA(x, y0, color.RGBA{R: 30, G: 20, B: 10, A: 255})
			img.SetRGBA(x, y0+1, color.RGBA{R: 30, G: 20, B: 10, A: 255})
		}
	}
	return img
}

// paintFaint は (r, c) のマスの内側の 1/4 ほどだけを塗る（薄く変わったマス。`cellFaint` 以上 `cellChanged` 未満）。
func paintFaint(img *image.RGBA, r, c int) *image.RGBA {
	x0, y0 := gateBoard.Min.X+c*20+3, gateBoard.Min.Y+r*20+3
	for y := y0; y < y0+7; y++ {
		for x := x0; x < x0+7; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 30, G: 20, B: 10, A: 255})
		}
	}
	return img
}

// faintService は比べる相手を入れ、1 枚目を通し、演出の無い盤で落ち着かせた Camera。
func faintService(t *testing.T) *Camera {
	t.Helper()
	s := fastService()
	s.fol.lastQuiet = gateFrame()
	s.SetCellBase()
	s.gateImg(gateFrame())
	fc := s.cellsOf(paintFaint(gateFrame(), 5, 5))
	if !fc.ok || len(fc.cells) != 0 || !slices.Equal(fc.faint, []int{50}) {
		t.Fatalf("前提: 薄いマスが 1 つのはず: %+v", fc)
	}
	return s
}

// ⚠️ **薄く変わったマスだけの 1 枚を「どのマスも変わっていない」で省かないこと**（2026-12-26）。駒と盤の色が近い中継で、
// △4六歩打（0.23）などが保険の 1 枚まで入らなかった。⚠️ **速い経路には渡さず 81 マスを読むこと**・
// ⚠️ **同じマスは 1 回だけ**（照明の揺れで読み続けない）。
func TestGateReadsFaintOnce(t *testing.T) {
	s := faintService(t)
	faint := faintMoved(50)
	if got := s.gateImg(faint); got != gateSkipMoving {
		t.Fatalf("変わった 1 枚目で %q（止まるのを待つはず）", got)
	}
	if got := s.gateImg(faint); got != "" || s.fol.gateRead != gateReadFaint {
		t.Fatalf("止まったのに %q / %q（読むはず）", got, s.fol.gateRead)
	}
	if _, _, fast := s.fastImg(faint); fast {
		t.Fatal("薄いマスだけの 1 枚を速い経路に渡しました")
	}
	// 一度戻って、また同じマスが薄く変わった（揺れ）。もう読まない。
	s.gateImg(gateFrame())
	s.gateImg(gateFrame())
	for i := 0; i < 3; i++ {
		if got := s.gateImg(faint); got == "" {
			t.Fatalf("%d 周目: 確かめたマスなのに読みました（%q）", i, s.fol.gateRead)
		}
	}
	// 別のマスが加われば読む。
	more := faintMoved(50, 20)
	s.gateImg(more)
	if got := s.gateImg(more); got != "" || s.fol.gateRead != gateReadFaint {
		t.Fatalf("新しい薄いマスが増えたのに %q / %q", got, s.fol.gateRead)
	}
}

// ⚠️ **盤全体が動いていても、薄いマスの組が 2 枚続けて同じなら読むこと。手が見つかったら忘れること**（確かめの 1 枚を読む）・
// ⚠️ **比べる相手を替えても忘れること**。
func TestGateReadsFaintWhileMoving(t *testing.T) {
	s := gameService(t)
	frame := func(n int) *image.RGBA { return paintFaint(gameFrame(n), 5, 5) }
	if fc := s.cellsOf(frame(1)); len(fc.cells) != 0 || !slices.Equal(fc.faint, []int{50}) {
		t.Fatalf("前提: 薄いマスが 1 つのはず: %+v", fc)
	}
	s.gateImg(frame(1))
	if got := s.gateImg(frame(2)); got != "" || s.fol.gateRead != gateReadFaint {
		t.Fatalf("2 枚続けて同じ薄いマスなのに %q / %q", got, s.fol.gateRead)
	}
	if got := s.gateImg(frame(3)); got != cellSkipSame {
		t.Fatalf("確かめたマスなのに %q", got)
	}
	s.ForgetUnmoved() // 手が見つかった（控えた）
	if got := s.gateImg(frame(4)); got != "" || s.fol.gateRead != gateReadFaint {
		t.Fatalf("手が見つかったあとの確かめで %q / %q", got, s.fol.gateRead)
	}
	s.SetCellBase()
	if s.fol.faintRead.ok {
		t.Fatal("比べる相手を替えたのに、確かめたマスが残っています")
	}
}

// ⚠️ **盤全体の差が線（`gateChangedRatio`）に届かなくても、薄いマスが残っていれば保険の 1 枚を待たずに読むこと**。
// ⚠️ **最初の 1 周は「変わっていない」と返すこと**（控えた手の確かめに使う）。
func TestGateReadsFaintBelowRatio(t *testing.T) {
	s := faintService(t)
	faint := paintFaint(gateFrame(), 5, 5)
	for i := 1; i <= faintQuiet; i++ {
		if got := s.gateImg(faint); got != gateSkipUnchanged {
			t.Fatalf("%d 周目で %q", i, got)
		}
	}
	if got := s.gateImg(faint); got != "" || s.fol.gateRead != gateReadFaint {
		t.Fatalf("薄いマスが残っているのに %q / %q", got, s.fol.gateRead)
	}
	if got := s.gateImg(faint); got != gateSkipUnchanged {
		t.Fatalf("読んだ次の周で %q", got)
	}
}
