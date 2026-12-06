package app

// 成・不成と打った駒を見た目で決める（`PromoEvidence`・`followApplyPromo`・`looksFlipped`）と、USI の升の小物。
// 2026-12-06 に followstudy.go から分けた。

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/legal"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// PromoEvidence は followcam.CellPair を測った**見た目の近さ**（`ikkyoku.PieceSimilarity`。-1〜1。2026-10-07）。
// 中継セッションは測れなかった組（ちょうど -1）を渡さない（2026-10-08 から、負の近さは渡す —— 似ていない駒どうしは負になりうる）。
type PromoEvidence struct {
	From int     `json:"from"`
	To   int     `json:"to"`
	Sim  float64 `json:"sim"`
	// Same は測った組の `followcam.CellPair.Same`（打った駒の比べ。成・不成の証拠には使わない）。
	Same bool `json:"same,omitempty"`
}

// 成・不成を見た目で決めるしきい値（2026-10-07）。⚠️ **仮の値**（実機で詰めること）。
//
// 録画の全部（今日のゲーム画面と 10/05〜10/06 の中継。約 580 手）を、動く前のマスと動いた先のマスの
// 正規化相互相関で測った: 成った 39 手（中継の 6 手を含む。重複を除くと約 15 手）は 0.19〜0.55、
// 成っていない約 540 手のうち 516 手は 0.9 以上（中継の 1 局だけ 0.77〜0.88）。龍を飛と読んで不成で
// 記録した 2 手（▲2三飛成 を 2f2c、△8七飛成 を 8f8g）は 0.552 と 0.555。
// 計り直しはスキル `ikkyoku-follow` の `references/promo_similarity.py`。
const (
	// promoChangedBelow より低ければ**見た目が変わった ＝ 成った**。
	promoChangedBelow = 0.65
	// promoSameFrom 以上なら**見た目が同じ ＝ 成っていない**。間は証拠にしない（今までどおりの決め方）。
	promoSameFrom = 0.80
)

// promoVerdict は近さ sim から成ったかを返す。decided が偽なら証拠にならない（間の値・測れなかった）。
func promoVerdict(sim float64) (promoted, decided bool) {
	switch {
	case sim < 0:
		return false, false
	case sim < promoChangedBelow:
		return true, true
	case sim >= promoSameFrom:
		return false, true
	}
	return false, false
}

// usiSquare は USI のマス（"7g"）を盤の座標にする。
func usiSquare(sq string) (rank, file int, ok bool) {
	if len(sq) != 2 || sq[0] < '1' || sq[0] > '9' || sq[1] < 'a' || sq[1] > 'i' {
		return 0, 0, false
	}
	return int(sq[1] - 'a'), 9 - int(sq[0]-'0'), true
}

// usiFromTo は盤の上を動く手の元と行き先を、解析の向きの 81 マスの番号で返す（打つ手・読めない手は ok が偽）。
func usiFromTo(mv string) (from, to int, ok bool) {
	if len(mv) < 4 || mv[1] == '*' {
		return 0, 0, false
	}
	fr, ff, ok1 := usiSquare(mv[0:2])
	tr, tf, ok2 := usiSquare(mv[2:4])
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	return fr*9 + ff, tr*9 + tf, true
}

// usiTouches は手 mv がマス i（解析の向き）を動かすか（元か行き先）。
func usiTouches(mv string, i int) bool {
	if m := usiCells(mv); m != nil {
		return m[i/9][i%9]
	}
	return false
}

// followPromoPairs は**成・不成を見た目で確かめられる手**の、動く前と動いた先のマス（撮った画像の向き）を返す
// （2026-10-07）。
//
// base は速い経路の比べる相手の局面（`followFromBase`）、since はそこから本譜の先端までの手、moves は
// 先端から足そうとしている手順。拾うのは次の 3 つを満たす手だけ:
//
//   - **その時点で成りも不成も合法**（どちらか一方しか指せないなら見た目に頼る必要が無い）
//   - **動く前のマスを since と、それより前の手が 1 度も動かしていない**（比べる相手の 1 枚のそのマスに、
//     指した駒がそのまま写っている）
//   - **動いた先のマスを、それより後の手が動かしていない**（今の 1 枚のそのマスに、指した駒が写っている）
//
// ⚠️ **将棋の見込み（敵陣に入った飛車はほぼ成る、など）は使わない**（ユーザーの判断）。ここは
// 「比べられるか」を決めるだけで、成ったかどうかは測った見た目で決める。
func followPromoPairs(base *position.Position, since, moves []string, rotated bool) []followcam.CellPair {
	p := base.Clone()
	for _, m := range since {
		if p.ApplyMove(m) != nil {
			return nil
		}
	}
	var out []followcam.CellPair
	for j, mv := range moves {
		from, to, ok := usiFromTo(mv)
		plain := strings.TrimSuffix(mv, "+")
		if ok && followBothLegal(p, plain) && !slices.ContainsFunc(since, func(m string) bool { return usiTouches(m, from) }) &&
			!slices.ContainsFunc(moves[:j], func(m string) bool { return usiTouches(m, from) }) &&
			!slices.ContainsFunc(moves[j+1:], func(m string) bool { return usiTouches(m, to) }) {
			pair := followcam.CellPair{From: from, To: to}
			if rotated {
				pair = followcam.CellPair{From: 80 - from, To: 80 - to} // 解析の向き → 撮った画像の向き
			}
			if !slices.Contains(out, pair) {
				out = append(out, pair)
			}
		}
		if p.ApplyMove(mv) != nil {
			break
		}
	}
	return out
}

// followLookPairs は手順 moves のうち**成らない手**（打つ手を除く）の、動く前と動いた先のマス（撮った画像の向き）を返す
// （2026-10-08。`followLooksDiffer`）。比べてよいのは、動く前のマスを since とその手より前の手が動かしておらず、
// 動いた先のマスをその手より後の手が動かしていない手だけ（比べる相手の 1 枚と今の 1 枚に、指した駒がそれぞれ写っている）。
// 条件は `followPromoPairs` と同じで、成りも不成も指せるかは問わない。
func followLookPairs(since, moves []string, rotated bool) []followcam.CellPair {
	var out []followcam.CellPair
	for j, mv := range moves {
		if strings.HasSuffix(mv, "+") {
			continue // 成る手は見た目が変わる（`followPromoPairs` の受け持ち）
		}
		from, to, ok := usiFromTo(mv)
		if !ok ||
			slices.ContainsFunc(since, func(m string) bool { return usiTouches(m, from) }) ||
			slices.ContainsFunc(moves[:j], func(m string) bool { return usiTouches(m, from) }) ||
			slices.ContainsFunc(moves[j+1:], func(m string) bool { return usiTouches(m, to) }) {
			continue
		}
		pair := followcam.CellPair{From: from, To: to}
		if rotated {
			pair = followcam.CellPair{From: 80 - from, To: 80 - to} // 解析の向き → 撮った画像の向き
		}
		if !slices.Contains(out, pair) {
			out = append(out, pair)
		}
	}
	return out
}

// followBackedByLooks は、手順 moves の行き先（`followArrivals`）が**どれも、読みか見た目で「指した側の駒が来た」と
// 言えるか**を返す（2026-10-08）。読みで言えないマスは、成らない手の組 looks で動いた先がそのマスのもの（撮った画像の
// 向き）に、近さ `promoSameFrom` 以上の証拠があるときだけ来たと見なす。
//
// ⚠️ **見た目で救うのは「空き・読めない」と読めたマスだけ**（相手の駒と読めたマスは救わない —— 読みが違うと言っている）。
// ⚠️ **証拠が無い・間の値なら救わない**（今までどおり 81 マスを読む）。
func followBackedByLooks(base *position.Position, since, moves []string, read []followcam.CellPiece, looks []followcam.CellPair,
	promo []PromoEvidence, rotated bool) bool {
	final := followBoard(base, since, moves)
	if final == nil {
		return false
	}
	for _, i := range followArrivals(base, since, moves) {
		c, err := final.At(i/9, i%9)
		if err != nil {
			return false
		}
		cp, found := followReadAt(read, i, rotated)
		up, readable := cellPieceUp(cp)
		if found && readable {
			if (up != rotated) != c.Black() {
				return false // 相手の駒と読めた
			}
			continue
		}
		img := i
		if rotated {
			img = 80 - i // 解析の向き → 撮った画像の向き
		}
		same := false
		for _, l := range looks {
			if l.To != img {
				continue
			}
			for _, e := range promo {
				if e.From == l.From && e.To == l.To && e.Sim >= promoSameFrom {
					same = true
				}
			}
		}
		if !same {
			return false
		}
	}
	return true
}

// followLooksDiffer は、成らない手の組 looks のどれかで、**行き先の見た目が動く前の駒と違う**（近さが
// `promoChangedBelow` より低い）かを返す。測れなかった組（promo に無い）は証拠にしない。
func followLooksDiffer(looks []followcam.CellPair, promo []PromoEvidence) (followcam.CellPair, float64, bool) {
	for _, l := range looks {
		for _, e := range promo {
			if e.From == l.From && e.To == l.To && e.Sim < promoChangedBelow {
				return l, e.Sim, true
			}
		}
	}
	return followcam.CellPair{}, 0, false
}

// followPromoOnly は、下見の候補が**同じ手順で、成るか成らないかだけが違う**なら、その手順（1 本目）を返す（2026-10-08）。
// そうでなければ nil。⚠️ **並べきれなかった（`More`）なら nil**（見えていない候補がある）。
func followPromoOnly(p FollowProbe) []string {
	if len(p.Candidates) < 2 || p.More {
		return nil
	}
	first := p.Candidates[0].Moves
	split := false
	for _, c := range p.Candidates[1:] {
		if len(c.Moves) != len(first) {
			return nil
		}
		for i, m := range c.Moves {
			if strings.TrimSuffix(m, "+") != strings.TrimSuffix(first[i], "+") {
				return nil
			}
			split = split || m != first[i]
		}
	}
	if !split {
		return nil
	}
	return first
}

// followBothLegal は局面 p で、成らない手 plain と成る手 plain+"+" の両方が合法か。
func followBothLegal(p *position.Position, plain string) bool {
	sfenStr, err := p.SFEN()
	if err != nil {
		return false
	}
	moves, err := legal.Moves(sfenStr)
	if err != nil {
		return false
	}
	var bare, promo bool
	for _, m := range moves {
		switch m.USI {
		case plain:
			bare = true
		case plain + "+":
			promo = true
		}
	}
	return bare && promo
}

// followApplyPromo は**成・不成の証拠で、読んだ盤の動いた先のマスを書き換える**（2026-10-07）。
//
// 証拠ごとに、動いた先のマスに**指した側の駒**（比べる相手の局面の、動く前のマスの駒と同じ先後）が
// 読めていれば、近さが `promoChangedBelow` より低ければその駒の成った姿に、`promoSameFrom` 以上なら
// 成っていない姿に置き換える。費用表があればそのマスは確信度 1 にする（覆させない）。
// ⚠️ **空き・相手の駒・間の値なら触らない**（今までどおり読んだ盤で決める）。
// ⚠️ **下見の前に盤を書き換えること** —— `Rank` / `Connect`・控え（`followPending.board`）・確かめ
// （`FollowConfirm`）が同じ盤を見るので、2 枚目でも同じ答えになる。
// board と cost は解析の向き（`followFrame` が回したあと）、証拠は撮った画像の向き。
func (f *follower) followApplyPromo(board *position.Board, cost *position.CellCost, promo []PromoEvidence, rotated bool) {
	if board == nil || len(promo) == 0 {
		return
	}
	base, _, _, ok := f.followFromBase()
	if !ok {
		log.Follow.Info("成・不成の見た目の証拠を使えません（比べる相手の局面がありません）", "証拠", len(promo))
		return
	}
	for _, ev := range promo {
		if ev.Same {
			continue // 打った駒の比べ（`followDropLooks`）
		}
		promoted, decided := promoVerdict(ev.Sim)
		from, to := ev.From, ev.To
		if rotated {
			from, to = 80-from, 80-to // 撮った画像の向き → 解析の向き
		}
		if !decided || from < 0 || from >= 81 || to < 0 || to >= 81 {
			continue
		}
		mover, err := base.Board.At(from/9, from%9)
		if err != nil || mover.IsEmpty() {
			continue
		}
		got, err := board.At(to/9, to%9)
		if err != nil || got.IsEmpty() || got.Black() != mover.Black() {
			continue
		}
		c, err := position.NewCell(mover.Piece(), mover.Black(), promoted)
		if err != nil {
			continue // 成れない駒（金・玉）
		}
		if board.Set(to/9, to%9, c) != nil {
			continue
		}
		if cost != nil {
			cost[to/9][to%9] = 1
		}
		log.Follow.Info("見た目を比べて成・不成を決めました", "元", squareText(from/9, from%9), "先", squareText(to/9, to%9),
			"近さ", fmt.Sprintf("%.3f", ev.Sim), "成り", promoted, "読んだ駒", got.Mark())
	}
}

// followPickByPromo は**成・不成の証拠と食い違う候補を落とす**（速い経路。2026-10-07）。
//
// 候補の手順に、証拠と同じ元と行き先の手があり、その成・不成が証拠と違えば落とす（そういう手を含まない
// 候補は残す）。全部落ちたら空を返す（呼ぶ側は決めない）。
func followPickByPromo(rests [][]string, promo []PromoEvidence, rotated bool) [][]string {
	out := rests
	for _, ev := range promo {
		promoted, decided := promoVerdict(ev.Sim)
		if !decided {
			continue
		}
		from, to := ev.From, ev.To
		if rotated {
			from, to = 80-from, 80-to
		}
		var keep [][]string
		for _, r := range out {
			ok := true
			for _, mv := range r {
				if f, t, isMove := usiFromTo(mv); isMove && f == from && t == to && strings.HasSuffix(mv, "+") != promoted {
					ok = false
					break
				}
			}
			if ok {
				keep = append(keep, r)
			}
		}
		if len(keep) < len(out) {
			log.Follow.Info("見た目を比べて成・不成を決めました（速い経路）", "元", squareText(from/9, from%9),
				"先", squareText(to/9, to%9), "近さ", fmt.Sprintf("%.3f", ev.Sim), "成り", promoted, "候補", len(keep))
		}
		out = keep
	}
	return out
}

// followPromoSplit は**成・不成だけで分かれた候補**の、成・不成を見た目で確かめられる手のマスを返す（速い経路）。
// 候補のどれかに成る手 mv+"+" があり、別の候補の同じ位置に成らない mv があるもの。確かめられるかの条件は
// `followPromoPairs` と同じ（成りも不成も合法かは、候補に両方あることで分かっている）。
func followPromoSplit(since []string, rests [][]string, rotated bool) []followcam.CellPair {
	var out []followcam.CellPair
	for _, r := range rests {
		for j, mv := range r {
			if !strings.HasSuffix(mv, "+") {
				continue
			}
			plain := strings.TrimSuffix(mv, "+")
			if !slices.ContainsFunc(rests, func(o []string) bool { return len(o) > j && o[j] == plain }) {
				continue
			}
			from, to, ok := usiFromTo(mv)
			if !ok || slices.ContainsFunc(since, func(m string) bool { return usiTouches(m, from) }) ||
				slices.ContainsFunc(r[:j], func(m string) bool { return usiTouches(m, from) }) ||
				slices.ContainsFunc(r[j+1:], func(m string) bool { return usiTouches(m, to) }) {
				continue
			}
			pair := followcam.CellPair{From: from, To: to}
			if rotated {
				pair = followcam.CellPair{From: 80 - from, To: 80 - to}
			}
			if !slices.Contains(out, pair) {
				out = append(out, pair)
			}
		}
	}
	return out
}

// looksFlipped は**盤を 180 度回したら 1 手で説明が付くか**を見る（2026-09-15。2026-10-06 に見直した）。
//
// ⚠️ **読むだけ。木も訂正タブも 1 つも触らない。**
// ⚠️ **呼ぶのは「駒が来たのに今の向きでは説明が付かない」ときだけ**（呼び出し側の `Unexplained`）。
//
// ⚠️ **`Rank`（1 手）だけで見ること。`Connect` は回さない。** 以前は回した盤で下見を丸ごと
// やり直しており、何手先まで探す分（約 1 秒）が毎周乗っていた。逆に映っているのは追い始めた
// ときからなので、**相手が 1 手指した最初の 1 枚で必ず 1 手の答えが出る**（その 1 枚を逃しても
// 次の手でまた出る）。
//
// ⚠️ **言い切れるときだけ「逆」と言う**（`Decided`。差の付かない 1 位では言わない）。
// fit は**今の向きでの一致度**（`FollowProbe.Fit`）で、⚠️ **回した説明はそれより良く合うときだけ採る**
// （2026-10-06 に実機で踏んだ。▲6八玉 のあとで目線を後手にして採ると、回した盤が
// 玉の 2 マスを直して △4二玉 で説明が付いてしまい、正しく追えているのに止められた）。
func (f *follower) looksFlipped(board *position.Board, cost *position.CellCost, unseen *position.CellMask, fit float64) (bool, string) {
	if board == nil {
		return false, ""
	}
	f.smu.Lock()
	if f.tree() == nil {
		f.smu.Unlock()
		return false, ""
	}
	_, from, err := f.tree().MainTip()
	main, rootSfen := f.tree().MainLine(), rootSFEN(f.tree())
	f.smu.Unlock()
	if err != nil {
		return false, ""
	}

	// ⚠️ **費用表も見えないマスも盤と一緒に回すこと**（回し忘れると別のマスで比べる）。
	opt := position.ConnectOptions{Unseen: unseen.Rotate180()}
	if cost != nil {
		opt.Cost, opt.Tolerance = cost.Rotate180(), position.DefaultTolerance
	}
	got, err := position.Rank(from, board.Rotate180(), opt)
	if err != nil || !got.Decided(position.DefaultMinFit, position.DefaultMinMargin) {
		return false, ""
	}
	top := got.Candidates[0]
	if len(top.Moves) == 0 || top.Fit <= fit {
		return false, ""
	}
	text := strings.Join(followText(rootSfen, main, top.Moves), " ")
	log.Follow.Info("盤を回すと 1 手で説明が付きます（目線が逆かもしれません）",
		"moves", top.Moves, "fit", top.Fit, "margin", got.Margin, "今の向きの一致度", fit)
	return true, text
}
