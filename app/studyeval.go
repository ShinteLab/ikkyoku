package app

// 評価値の記録（`Evals` / `recordEval`）と、エンジンに渡す「根 + 手順」（`analyzeTarget`）。
// 2026-12-06 に studyservice.go から分けた。

import (
	"fmt"

	"github.com/ShinteLab/ikkyoku/analyze"
)

// Evals は評価値グラフの中身を返す（解析タブ）。
//
// **フロントはこれを描くだけ。** 点の並びも横軸の範囲を決める材料もここが返すので、
// **フロント側で `StudyState` と突き合わせて計算しないこと**
// （2 つの値が別のタイミングで届くぶんだけずれる）。
//
// ⚠️ **エンジンごとに別の折れ線。** 合成しない（平均も多数決も取らない）。
func (s *StudyService) Evals() EvalGraph {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return EvalGraph{Series: []EvalSeries{}, IDs: []int{}, Ref: []EvalSeries{}, Branches: []int{}}
	}
	// ⚠️ **点は「今の経路」だけ**（枝と本譜を 1 本の折れ線に混ぜない）。
	line := s.study.Line()
	g := EvalGraph{Series: s.evals.series(line), IDs: line, Session: s.session}
	if g.Series == nil {
		g.Series = []EvalSeries{}
	}
	base := s.moveBaseLocked()
	g.First = base
	g.Ply = s.study.Ply()
	g.Number = base + s.study.Ply()
	if ply := s.study.Ply(); ply > 0 && ply < len(line) {
		if n, found := s.nodeLocked(line[ply]); found {
			g.Move = n.Text
		}
	}
	// ⚠️ **右端は「今辿っている 1 本」の終わり**（木全体の最大手数ではない）。
	g.Last = base + len(line) - 1
	// **枝に居るなら、分かれなかったほうの線も薄く出す**（2026-08-13）。
	// 枝を選んだ結果がどう転んだかは、**元の線と並べて初めて読める。**
	if forkID, ref, ok := s.study.Fork(); ok {
		fork := 0
		if n, found := s.nodeLocked(forkID); found {
			fork = n.Number
		}
		g.Fork = base + fork
		// ⚠️ **共有している手前は落とす**（同じ点を 2 本描くことになる）。
		for _, se := range s.evals.series(ref) {
			pts := make([]EvalPoint, 0, len(se.Points))
			for _, p := range se.Points {
				if p.Ply > fork {
					pts = append(pts, p)
				}
			}
			if len(pts) > 0 {
				se.Points = pts
				g.Ref = append(g.Ref, se)
			}
		}
		// ⚠️ **元の線が先まで伸びているなら、横軸もそこまで広げること** ——
		// 切ると**枝が今どのあたりに居るのか**が読めない（それがこの線の目的）。
		if end := base + len(ref) - 1; end > g.Last {
			g.Last = end
		}
	}
	if g.Ref == nil {
		g.Ref = []EvalSeries{}
	}
	// **枝が分かれている手に、欄外の印を打つ**（2026-09-16）。
	//
	// ⚠️ **id ではなく棋譜手数で渡すこと** —— 印を置くのは横軸の上で、
	// **押せるようにはしない**（複数の枝があるとどれへ行くのか決まらない。
	// 決まらないものを選ばせないのがこのアプリの方針）。
	// ⚠️ **手数は `line` の添字から出す**（`Branching` が返すのは同じ 1 本の上の
	// 節点なので、節点を引き直す必要が無い）。
	branching := map[int]bool{}
	for _, id := range s.study.Branching() {
		branching[id] = true
	}
	g.Branches = []int{}
	for i, id := range line {
		if branching[id] {
			g.Branches = append(g.Branches, base+i)
		}
	}
	return g
}

// moveBaseLocked は根の局面までに指された手数（＝横軸の左端）。
//
// ⚠️ **SFEN の手数は「次に指す手の番号」**なので 1 を引く（棋譜の数え方に直す）。
// 根が初期局面なら 0、撮った 40 手目の局面が根なら 40 になる。手数が不明（0）の
// ときは 0 として扱う —— **勝手に推測しない**（分からないものは分からない）。
func (s *StudyService) moveBaseLocked() int {
	n := s.study.Root().MoveNumber
	if n <= 0 {
		return 0
	}
	return n - 1
}

// recordEval は解析の途中経過を評価値グラフに書く（`AnalyzeService` から）。
//
// ⚠️ **公開しない**（Service の公開メソッドはフロントの API になる）。記録するのは
// エンジンの答えであって、フロントが決めることではない。
//
// epoch は `analyzeTarget` で受け取った根の世代。**食い違っていたら捨てる** ——
// 解析は非同期なので、**根を入れ替えた後に前の対局の途中経過が届く**（節点の id は
// 木ごとに 1 から振り直すので、そのままだと別の局面の値として書き戻る）。
//
// ⚠️ **記録の鍵は節点の id**（手数ではない）。**消えた節点には書かない。**
func (s *StudyService) recordEval(epoch, id int, engineID, label string, sc analyze.Score, depth int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return
	}
	// ⚠️ **消えた節点なら捨てる**（右クリックで消した枝の解析が後から届く）。
	node, ok := s.nodeLocked(id)
	if !ok {
		return
	}
	text := node.Text
	if text == "" {
		text = node.USI
	}
	// ⚠️ **ここでも控えを促すこと。** 評価値は `changed()` を通らないので、
	// **これが無いと「手は進めたが解析はまだ」の状態しか残らない**（評価値が
	// 1 つも入っていない控えになる ＝ Step 1 の目的が果たせない）。
	defer s.markDirty()
	s.evals.record(epoch, engineID, label, EvalPoint{
		ID:      id,
		Ply:     node.Number,
		Number:  s.moveBaseLocked() + node.Number,
		CP:      sc.CP,
		Mate:    sc.Mate,
		WinRate: sc.WinRate,
		Label:   sc.Label,
		Depth:   depth,
		Move:    text,
	})
}

// analyzeTarget は解析にかける対象（AnalyzeService 用）。
type analyzeTarget struct {
	// Root は根の局面（採ったときの局面）。
	Root string
	// Moves は根から解析する局面までの手（USI）。
	Moves []string
	// Current は解析する局面そのものの SFEN。
	//
	// **エンジンには渡さない**（渡すのは Root + Moves）。これは画面に「何を評価した
	// 値なのか」を出すためと、**局面が変わったら結果を消す**判定のため。
	// ⚠️ 手を進めても Root は変わらないので、**Root で判定すると結果が残り続ける。**
	Current string
	// NodeID は解析する局面の節点（**評価値の記録先**。0 は根）。
	//
	// ⚠️ **手数ではない**（枝があると同じ手数が何個もある）。手数に丸めると、
	// **枝で出した評価値が本譜の同じ手数の点として書き戻る。**
	NodeID int
	// Epoch は根の世代。**記録を書き戻すときの合鍵**（`recordEval`）。
	//
	// ⚠️ **解析は非同期なので、根を入れ替えた後に途中経過が届く。** 節点の id は
	// 木ごとに 1 から振り直すので、これが無いと**前の対局の評価値が同じ id の
	// 別の局面に書き戻る。**
	Epoch int
}

// analyzeTarget は解析にかける「根 + そこまでの手順」を返す。
//
// **局面はフロントを経由させない。** 解析するのは常に「今ここが持っている局面」で、
// SFEN を渡してもらう形にすると、採り直した直後に古い局面を解析する経路ができる。
//
// ⚠️ **組み立て直した 1 つの SFEN ではなく、根と手順を分けて返す。**
// `position sfen <根> moves ...` でないと、千日手と連続王手をエンジンが判定できない。
// ⚠️ **根は `Root` ではなく `PlayedRoot`**（2026-12-09）。仕切り直しの先では、その節点の局面から指した手になる。
func (s *StudyService) analyzeTarget() (analyzeTarget, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return analyzeTarget{},
			fmt.Errorf("解析する局面がありません。訂正タブで「この局面を解析する」を押してください")
	}
	root, err := s.study.PlayedRoot().SFEN()
	if err != nil {
		return analyzeTarget{}, err
	}
	cur, err := s.study.Current().SFEN()
	if err != nil {
		return analyzeTarget{}, err
	}
	return analyzeTarget{
		Root:    root,
		Moves:   s.study.Played(),
		Current: cur,
		NodeID:  s.study.CurrentID(),
		Epoch:   s.evals.epoch,
	}, nil
}
