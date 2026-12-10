package app

// 打った駒の種類が決まらないとき（2026-10-09）。
//
// **実機の症状**（中継）: ▲3六香打 の香を、認識器が 4 枚とも「先手の歩」（確信度 0.81〜1.00）と読んだ。盤から分かるのは
// 「3六 に先手の駒が打たれた」までで、どの駒かは読んだ種類で選ぶが、歩は持ち駒に無いので打てる 3 通り（香・桂・銀）が同点になり、
// 「一意でないのに 1 本選ばない」で 2 分以上待った。後ろの △4五香打 も、3六 を説明できないので繋がらなかった。
//
// 決め方は 2 段（ユーザーの判断）:
//
//  1. **盤上の同じ側の駒と見た目を比べる**（`followDropPairs` → `followcam.Camera.ComparePieces` → `followPickDrop`）。
//     成・不成を見た目で決めたのと同じ考え方で、認識器の読み違いに左右されない（比べる相手は盤上の実物）
//  2. **それでも決まらなければ人に聞く**（`DropChoices` → 枠の下の帯 → `FollowChoose`）。中継を観ている人なら一目で分かる
//
// ⚠️ **決まらないまま 1 本選ばない**（打った駒の誤りはその駒が動くまで盤に表れず、差し替えで直せないことがある）。
//
// **打ってすぐ取られた駒**（2026-12-10。▲1五歩打 △同香）は打ったマスに居ないので見た目は比べず、すぐ人に聞く（`followDropGone`）。
// 聞いているあいだは、聞いた候補の先から説明が付く限り先端から足さない（`followHoldDrop`）。先端からは盤が同じで手番だけ違う
// 浅い手順（▲1八歩打 △1五香）で説明が付いてしまい、手番がずれる。
//
// **聞いたあとの 1 枚で打った駒が読めたら、聞くのをやめてその駒で決める**（2026-12-10。`followDropRead`）。聞かれていることに
// 人は気づきにくく、速い場面では答える前に手が進む。

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ShinteLab/core/sfen"

	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// 打った駒を見た目で決めるしきい値（2026-10-09）。⚠️ **当て推量**（実機で詰めること）。
// 同じ駒どうしの近さは 0.98 前後（`followBackedByLooks` の実測）。
const (
	// dropLooksMin は「この種類だ」と言い切る近さの下限。
	dropLooksMin = 0.80
	// dropLooksMargin は 1 位と 2 位の種類の近さの差の下限（差が付かなければ決めない）。
	dropLooksMargin = 0.10
	// dropLooksRefs は種類ごとに比べる盤上の駒の数の上限。
	dropLooksRefs = 3
	// dropReadMin は、聞いたあとの 1 枚で**打ったマスの読みから打った駒を決める**確信度の下限（2026-12-10。`followDropRead`）。
	dropReadMin = 0.9
	// dropReadFrames は、打ったマスを同じ駒と読む 1 枚が何枚続けば決めるか（2026-12-10）。
	dropReadFrames = 2
)

// followDropSplit は**下見の候補が、ある 1 手の打つ駒の種類だけで分かれている**形。
type followDropSplit struct {
	// idx はその手の位置（候補の手順の何手目か）。
	idx int
	// to は打ったマス（解析の向きの 81 マスの番号）。
	to int
	// cands は候補の手順（打つ駒の種類ごとに 1 本）。
	cands [][]string
}

// followDropOnly は下見の候補が**同じ手順で、ある 1 手の打つ駒の種類だけが違う**なら、その形を返す（そうでなければ nil）。
// ⚠️ **並べきれなかった（`More`）なら nil**（見えていない候補がある）。
func followDropOnly(p FollowProbe) *followDropSplit {
	if p.More {
		return nil
	}
	sols := make([][]string, 0, len(p.Candidates))
	for _, c := range p.Candidates {
		sols = append(sols, c.Moves)
	}
	return followDropSplitOf(sols)
}

// followDropSplitOf は答えの手順 sols が**同じ手順で、ある 1 手の打つ駒の種類だけが違う**なら、その形を返す（そうでなければ nil）。
func followDropSplitOf(sols [][]string) *followDropSplit {
	if len(sols) < 2 {
		return nil
	}
	first := sols[0]
	idx := -1
	var cands [][]string
	for _, moves := range sols {
		if len(moves) != len(first) {
			return nil
		}
		for i, m := range moves {
			if m == first[i] {
				continue
			}
			// 違うのは打つ手どうしで、打ったマスが同じときだけ。
			if len(m) != 4 || len(first[i]) != 4 || m[1] != '*' || first[i][1] != '*' || m[2:] != first[i][2:] {
				return nil
			}
			if idx >= 0 && idx != i {
				return nil
			}
			idx = i
		}
		if !slices.ContainsFunc(cands, func(x []string) bool { return slices.Equal(x, moves) }) {
			cands = append(cands, slices.Clone(moves))
		}
	}
	if idx < 0 || len(cands) < 2 {
		return nil
	}
	mv := first[idx]
	r, f := int(mv[3]-'a'), 9-int(mv[2]-'0')
	if r < 0 || r > 8 || f < 0 || f > 8 {
		return nil
	}
	return &followDropSplit{idx: idx, to: r*9 + f, cands: cands}
}

// followDropGone は**打った駒が、候補の手順の続きで打ったマスから居なくなる**か（取られた・動いた。2026-12-10）。
// そのマスの今の 1 枚には打った駒が写っていないので、見た目では種類を決められない。
func followDropGone(ds *followDropSplit) bool {
	return slices.ContainsFunc(ds.cands[0][ds.idx+1:], func(m string) bool { return usiTouches(m, ds.to) })
}

// followDropPairs は、打ったマスと、**盤上にある同じ側の各候補の種類の駒**の組（撮った画像の向き。`Same`）を返す。
// letters は組ごとの種類（`ComparePieces` の答えを種類へ戻すため。pairs と同じ並び）。
//
// 比べる駒は、打つ直前の局面（本譜の先端から候補の手順の打つ手の前まで）で**指した側の成っていない同じ種類の駒**で、
// 打つ手のあとの手が動かしていないもの（今の 1 枚のそのマスに写っている）。
// ⚠️ **比べる駒が無い種類が 1 つでもあれば ok は偽**（その種類を外せないので見た目では決められない。人に聞く）。
func (f *follower) followDropPairs(ds *followDropSplit, rotated bool) (pairs []followcam.CellPair, letters []byte, ok bool) {
	f.smu.Lock()
	if f.tree() == nil {
		f.smu.Unlock()
		return nil, nil, false
	}
	_, tip, err := f.tree().MainTip()
	f.smu.Unlock()
	if err != nil {
		return nil, nil, false
	}
	pos, ok := followReplay(tip, ds.cands[0][:ds.idx])
	if !ok {
		return nil, nil, false
	}
	black := pos.Turn == position.TurnBlack
	after := ds.cands[0][ds.idx+1:]
	to := ds.to
	if rotated {
		to = 80 - to // 解析の向き → 撮った画像の向き
	}
	for _, cand := range ds.cands {
		letter := cand[ds.idx][0]
		code, _ := sfen.ParsePieceLetter(letter)
		n := 0
		for i := 0; i < 81 && n < dropLooksRefs; i++ {
			c, err := pos.Board.At(i/9, i%9)
			if err != nil || c.IsEmpty() || c.Promoted() || c.Black() != black || c.Piece() != code || i == ds.to {
				continue
			}
			if slices.ContainsFunc(after, func(m string) bool { return usiTouches(m, i) }) {
				continue
			}
			from := i
			if rotated {
				from = 80 - i
			}
			pairs = append(pairs, followcam.CellPair{From: from, To: to, Same: true})
			letters = append(letters, letter)
			n++
		}
		if n == 0 {
			return nil, nil, false
		}
	}
	return pairs, letters, true
}

// followPickDrop は見た目の証拠から**打った駒の種類**を決める（決まらなければ decided は偽）。
// 種類ごとに盤上の駒との近さの最大を取り、1 位が `dropLooksMin` 以上で 2 位と `dropLooksMargin` 以上離れていれば決める。
// ⚠️ **測れなかった種類があれば決めない**（その種類を外す根拠が無い）。
func followPickDrop(pairs []followcam.CellPair, letters []byte, promo []PromoEvidence) (letter byte, sims string, decided bool) {
	best := map[byte]float64{}
	for i, p := range pairs {
		for _, e := range promo {
			if e.Same && e.From == p.From && e.To == p.To {
				if v, ok := best[letters[i]]; !ok || e.Sim > v {
					best[letters[i]] = e.Sim
				}
			}
		}
	}
	var order []byte
	for _, l := range letters {
		if !slices.Contains(order, l) {
			order = append(order, l)
		}
	}
	var parts []string
	top, second := -2.0, -2.0
	for _, l := range order {
		v, ok := best[l]
		if !ok {
			return 0, "", false
		}
		parts = append(parts, fmt.Sprintf("%c=%.3f", l, v))
		switch {
		case v > top:
			top, second, letter = v, top, l
		case v > second:
			second = v
		}
	}
	sims = strings.Join(parts, ",")
	if top < dropLooksMin || top-second < dropLooksMargin {
		return 0, sims, false
	}
	return letter, sims, true
}

// followSetDrop は読んだ盤の打ったマスを、決めた種類の指した側の駒に書き換える（確信度 1。覆させない）。
// `followApplyPromo` と同じく、**下見の前に盤を書き換えて**下見・控え・確かめが同じ盤を見るようにする。
func followSetDrop(board *position.Board, cost *position.CellCost, ds *followDropSplit, letter byte, black bool) bool {
	code, _ := sfen.ParsePieceLetter(letter)
	c, err := position.NewCell(code, black, false)
	if err != nil || board.Set(ds.to/9, ds.to%9, c) != nil {
		return false
	}
	if cost != nil {
		cost[ds.to/9][ds.to%9] = 1
	}
	return true
}

// followDropOffer は**人に聞いている、打った駒の候補**（`FollowChoose` の合鍵）。
type followDropOffer struct {
	tip   int
	cands [][]string
	// clear は、何も隠れていない 1 枚（`unseen` が 0）から聞いたか。⚠️ **聞き続ける（`followHoldDrop`）のはこのときだけ** ——
	// 手が覆った 1 枚の `Rank` の候補（▲1二歩打 / ▲1二角打）は読み違いのことが多い。
	clear bool
	// holding は、聞いている候補の先から次の 1 枚を説明して聞き続けているか（`followHoldDrop`）。held はそのときの続きの手
	// （ログを変わり目だけにするため）。
	holding bool
	held    []string
	// readMove / readSeen は、聞いたあとの 1 枚で打ったマスの読みと合った候補と、それが続いた枚数（`followDropRead`）。
	readMove []string
	readSeen int
}

// offerDrop は打った駒の候補を人に聞く形で返す（`FollowAuto.DropChoices`）。
// ⚠️ **控えは捨てる**（どれを打ったかが決まるまで、先へ足す手は無い）。
func (f *follower) offerDrop(ds *followDropSplit, p FollowProbe, unseen *position.CellMask) FollowAuto {
	f.setPending(nil)
	f.smu.Lock()
	var choices []FollowChoice
	if f.tree() != nil {
		root, main := rootSFEN(f.tree()), f.tree().MainLine()
		for _, c := range ds.cands {
			choices = append(choices, FollowChoice{Moves: slices.Clone(c), Text: followText(root, main, c)})
		}
	}
	prev := f.dropOffer
	f.dropOffer = &followDropOffer{tip: -1, cands: ds.cands}
	if f.tree() != nil {
		f.dropOffer.tip = mainTipID(f.tree())
	}
	same := prev != nil && prev.tip == f.dropOffer.tip && slices.EqualFunc(prev.cands, ds.cands, slices.Equal[[]string])
	f.dropOffer.clear = unseen.Count() == 0
	if same {
		f.dropOffer.holding, f.dropOffer.held = prev.holding, prev.held
		f.dropOffer.readMove, f.dropOffer.readSeen = prev.readMove, prev.readSeen
		f.dropOffer.clear = f.dropOffer.clear || prev.clear
	}
	f.smu.Unlock()
	if !same {
		var texts []string
		for _, c := range choices {
			texts = append(texts, strings.Join(c.Text, " "))
		}
		log.Follow.Info("打った駒が決まりません（人に聞きます）", "候補", strings.Join(texts, " / "))
	}
	return FollowAuto{Kind: FollowChoices, Reason: "打った駒が決まりません", DropChoices: choices,
		Fit: p.Fit, Unseen: unseen.Count(), State: f.State()}
}

// FollowChoose は**人が選んだ、打った駒の候補**を本譜の先に足す（2026-10-09。枠の下の帯で選ぶ）。
//
// moves は `FollowAuto.DropChoices` のどれか 1 つの `Moves`。⚠️ **聞いたときから本譜の先端が動いていたら断る**
// （違う局面の先に足さない）。⚠️ **1 手なら推測の印を付けない**（人が決めた手。差し替えで戻さない）。
// 2 手以上なら、打つ手のほかは追従が割り出した手なので全部に印を付ける。
func (f *follower) FollowChoose(moves []string) (FollowAuto, error) {
	return f.followTakeDrop(moves, len(moves) > 1, "人が選んだ（打った駒）", "枠の下の帯で選んだ")
}

// followTakeDrop は聞いている打った駒の候補 moves を本譜の先に足す（`FollowChoose` と `followDropRead` の共通）。
// guess は推測の印を付けるか、route と why はログの経路と根拠。
func (f *follower) followTakeDrop(moves []string, guess bool, route, why string) (FollowAuto, error) {
	f.smu.Lock()
	off := f.dropOffer
	f.dropOffer = nil
	var tip, rev int
	atTip := false
	if f.tree() != nil {
		tip, rev = mainTipID(f.tree()), f.host.hostRev()
		atTip = f.tree().CurrentID() == tip
	}
	var root string
	var main []string
	if f.tree() != nil {
		root, main = rootSFEN(f.tree()), f.tree().MainLine()
	}
	f.smu.Unlock()
	if off == nil || off.tip != tip || !slices.ContainsFunc(off.cands, func(c []string) bool { return slices.Equal(c, moves) }) {
		return FollowAuto{}, fmt.Errorf("選べる手が変わりました。追従が次の 1 枚でもう一度聞きます")
	}
	applied, err := f.followGraft(moves, rev, atTip, guess)
	if err != nil {
		return FollowAuto{}, err
	}
	f.setPending(nil)
	text := followText(root, main, moves)
	logAdded(route, len(main)+1, moves, text, guess, why)
	return FollowAuto{Kind: FollowUnique, Applied: true, Moves: slices.Clone(moves), Text: text,
		Added: applied.Added, Guess: guess, Fit: 1, Note: applied.Note, State: applied.State}, nil
}

// dropAsking は本譜の先端で、打った駒を人に聞いているか（`offerDrop`）。
func (f *follower) dropAsking() bool {
	f.smu.Lock()
	defer f.smu.Unlock()
	return f.tree() != nil && f.dropOffer != nil && f.dropOffer.tip == mainTipID(f.tree())
}

// followHoldDrop は**人に打った駒を聞いているあいだに来た 1 枚**の扱い（2026-12-10）。done が真なら、この周の答えは a
// （聞いている候補をそのまま出し直す）。偽なら今までどおり（聞くのをやめたときは `dropOffer` を捨ててある）。
//
// **実機の症状**（朝日杯の中継の録画）: ▲1五歩打 △同香 のあとの 1 枚で、打ってすぐ取られた駒の種類（歩か角か）を聞いている
// あいだに ▲1八歩打 が指された。その 1 枚は先端から ▲1八歩打 △1五香 の 2 手で一意に繋がる（盤は同じで、手番と持ち駒だけが違う）。
// それを足すと手番が 1 つずれ、次の △6五歩 を ▲6五角打 △同歩 で埋めた。聞いている候補の先からなら ▲1八歩打 の 1 手で繋がる。
//
// ⚠️ **聞いている候補の先から説明が付くあいだは、先端から足さない**（候補はどれも同じ盤・同じ手番に行き着くので、どの候補の先で
// 見てもよい）。人が選べば、その先は先端から繋がる。⚠️ **説明が付かない 1 枚（聞いた 1 枚が読み違いだった）・先端からの答えのほうが
// よく合う 1 枚・続きの手が聞いている候補の触ったマスに触れる 1 枚が来たら聞くのをやめる**（比べ方は `followPendingExtends` と同じ）。
// 手や頭が被った 1 枚では決めずに聞き続ける。⚠️ **聞き続けるのは、何も隠れていない 1 枚から聞いた候補だけ**（`clear`）。
func (f *follower) followHoldDrop(p FollowProbe, board *position.Board, cost *position.CellCost, unseen *position.CellMask) (FollowAuto, bool) {
	f.smu.Lock()
	off := f.dropOffer
	if f.tree() == nil || off == nil || off.tip != mainTipID(f.tree()) {
		f.smu.Unlock()
		return FollowAuto{}, false
	}
	_, tip, err := f.tree().MainTip()
	f.smu.Unlock()
	if err != nil {
		return FollowAuto{}, false
	}
	if a, done := f.followDropRead(off, tip, board, cost, unseen); done {
		return a, true
	}
	if !off.clear {
		return FollowAuto{}, false
	}
	ds := &followDropSplit{cands: off.cands}
	if same := followDropOnly(p); same != nil && slices.EqualFunc(same.cands, off.cands, slices.Equal[[]string]) {
		// 聞いている 1 枚そのもの。いつもの道（`followDropLooks`）で聞き直す。
		return FollowAuto{}, false
	}
	if board == nil || cost == nil || unseen.Count() > 0 {
		return f.offerDrop(ds, p, unseen), true
	}
	opt := position.ConnectOptions{Unseen: unseen, DeepDepth: followDeepDepth, Cost: cost, Tolerance: position.DefaultTolerance}
	ctx, cancel := context.WithTimeout(context.Background(), followTimeout)
	defer cancel()
	best := -1.0
	var rest []string
	for _, c := range off.cands {
		// ⚠️ **続きの手が、聞いている候補の触ったマスに触れるなら、その続きは候補を裏付けていない**（候補が盤に残した跡を
		// 消して辻褄を合わせただけ。手が覆った 1 枚の ▲1二歩打 を、△1二同香 ▲1五歩打 △1五香 で説明していた）。
		touched := func(m string) bool {
			return slices.ContainsFunc(c, func(x string) bool {
				cx, cm := usiCells(x), usiCells(m)
				if cx == nil || cm == nil {
					return false
				}
				for i := range 81 {
					if cx[i/9][i%9] && cm[i/9][i%9] {
						return true
					}
				}
				return false
			})
		}
		after := followPosition(tip, c)
		if after == nil {
			continue
		}
		r, err := position.Connect(ctx, after, board, opt)
		if err != nil {
			continue
		}
		var more []string
		switch {
		case r.Stop == position.StopSame:
		case r.Stop == position.StopFound && !r.More && len(r.Solutions) > 0 && (r.Unique || followSameEnd(after, r.Solutions)):
			more = r.Solutions[0]
		default:
			continue
		}
		if slices.ContainsFunc(more, touched) {
			continue
		}
		end := followPosition(after, more)
		if end == nil {
			continue
		}
		if v := position.MatchCost(end.Board, board, opt); best < 0 || v < best {
			best, rest = v, more
		}
	}
	stop := func(why string, args ...any) (FollowAuto, bool) {
		f.smu.Lock()
		if f.dropOffer == off {
			f.dropOffer = nil
		}
		f.smu.Unlock()
		log.Follow.Info(why, append([]any{"候補", len(off.cands)}, args...)...)
		return FollowAuto{}, false
	}
	if best < 0 {
		return stop("聞いている打った駒の候補の先からは、この 1 枚を説明できません（聞くのをやめます）")
	}
	if len(p.Candidates) > 0 {
		if answered := followPosition(tip, p.Candidates[0].Moves); answered != nil {
			if theirs := position.MatchCost(answered.Board, board, opt); best > theirs {
				return stop("聞いている打った駒の候補の先より、先端からの答えのほうがよく合います（聞くのをやめます）",
					"続き", rest, "先端からの答え", p.Candidates[0].Moves, "候補の先", best, "先端から", theirs)
			}
		}
	}
	if !slices.Equal(off.held, rest) || !off.holding {
		log.Follow.Info("聞いている打った駒の候補の先から、この 1 枚を説明できます（先端からは足さずに聞き続けます）",
			"続き", rest, "候補の先", best)
	}
	a := f.offerDrop(ds, p, unseen)
	f.smu.Lock()
	if f.dropOffer != nil {
		f.dropOffer.held, f.dropOffer.holding = slices.Clone(rest), true
	}
	f.smu.Unlock()
	return a, true
}

// followDropLooks は FollowAuto の下見 p が**打つ駒の種類だけで分かれている**ときの扱い（2026-10-09）。
//
// done が真なら、この周の答えはそれで終わり（見た目を比べるよう頼んだ／人に聞いた）。偽で p2 が返れば、見た目で
// 決めた種類を盤に書き込んで下見し直したもの（以降は今までどおり。2 枚続けて同じ答えで足す）。
func (f *follower) followDropLooks(p FollowProbe, board *position.Board, cost *position.CellCost,
	unseen *position.CellMask, promo []PromoEvidence, rotated bool) (a FollowAuto, p2 *FollowProbe, done bool, err error) {
	ds := followDropOnly(p)
	if ds == nil {
		return FollowAuto{}, nil, false, nil
	}
	if followDropGone(ds) {
		// ⚠️ **打った駒がもう打ったマスに無いなら、見た目は比べない**（2026-12-10）。打ってすぐ取られた駒（▲1五歩打 △同香）の
		// マスには取った駒が写っていて、比べても打った駒の種類は分からない。盤からは二度と分からないので人に聞く。
		f.smu.Lock()
		quiet := f.dropOffer != nil && slices.EqualFunc(f.dropOffer.cands, ds.cands, slices.Equal[[]string])
		f.smu.Unlock()
		if !quiet {
			log.Follow.Info("打った駒はもう打ったマスに無いので、見た目では決められません（人に聞きます）",
				"マス", squareText(ds.to/9, ds.to%9), "候補", len(ds.cands))
		}
		return f.offerDrop(ds, p, unseen), nil, true, nil
	}
	pairs, letters, ok := f.followDropPairs(ds, rotated)
	if !ok {
		// 比べる駒が盤上に無い種類がある。見た目では決められないので人に聞く。
		return f.offerDrop(ds, p, unseen), nil, true, nil
	}
	if promo == nil {
		log.Follow.Info("打った駒の種類で分かれたので、盤上の駒と見た目を比べます", "候補", len(ds.cands), "組", len(pairs))
		return FollowAuto{Kind: FollowChoices, Reason: "打った駒を見た目で確かめます", Compare: pairs,
			Fit: p.Fit, Unseen: unseen.Count(), State: f.State()}, nil, true, nil
	}
	letter, sims, decided := followPickDrop(pairs, letters, promo)
	if !decided {
		log.Follow.Info("打った駒を見た目で決められません", "近さ", sims)
		return f.offerDrop(ds, p, unseen), nil, true, nil
	}
	f.smu.Lock()
	var black bool
	if f.tree() != nil {
		if _, tip, e := f.tree().MainTip(); e == nil {
			if pos, ok := followReplay(tip, ds.cands[0][:ds.idx]); ok {
				black = pos.Turn == position.TurnBlack
			}
		}
	}
	f.smu.Unlock()
	if !followSetDrop(board, cost, ds, letter, black) {
		return f.offerDrop(ds, p, unseen), nil, true, nil
	}
	log.Follow.Info("見た目を比べて打った駒を決めました", "マス", squareText(ds.to/9, ds.to%9), "駒", string(letter), "近さ", sims)
	np, e := f.followProbe(board, cost, unseen, cost != nil, rotated)
	if e != nil {
		return FollowAuto{}, nil, true, e
	}
	if followDropOnly(np) != nil {
		// 書き込んでもまだ分かれる（ほかのマスの読みの事情）。人に聞く。
		return f.offerDrop(ds, np, unseen), nil, true, nil
	}
	return FollowAuto{}, &np, false, nil
}

// followDropRead は**人に打った駒を聞いているあいだに来た 1 枚で、打ったマスの読みから打った駒を決める**（2026-12-10）。
// done が真なら、この周の答えは a（決めて足した）。
//
// **実機の症状**（朝日杯の中継の録画の 39 手目 ▲1八歩打）: 先手の角が盤に無いので見た目で比べる相手が無く（`followDropPairs`）、
// 歩か角かを人に聞いた。打った歩は 1八 に残っていて、聞いたあとの 1 枚はどれも 1八 を「先手の歩・確信度 1」と読んでいたが、
// 人は聞かれていることに気づかず、△6五歩 ▲6八玉 と進んでから 3 手まとめて繋ぎ直し、順番を逆に足した。
//
// 打ったマスを**指した側の成っていない駒で、候補のどれか 1 つの種類と**、確信度 `dropReadMin` 以上で `dropReadFrames` 枚続けて
// 読めたら、その候補を足す。⚠️ **推測の印を付ける**（人が選んだ手ではない。種類の読みは外れることがある）。
// ⚠️ **種類の読みは候補から選ぶためにだけ使う**（候補に無い種類と読んだら決めない —— 2026-10-09 の ▲3六香打 は 4 枚とも歩と読んだ）。
// ⚠️ **打った駒が打ったマスに居ない候補（打ってすぐ取られた）では決めない**（`followDropGone`。そのマスには取った駒が写っている）。
// 隠れたマス・違う側の駒・読みの揺れが来たら数え直す。
func (f *follower) followDropRead(off *followDropOffer, tip *position.Position, board *position.Board, cost *position.CellCost,
	unseen *position.CellMask) (FollowAuto, bool) {
	ds := followDropSplitOf(off.cands)
	if ds == nil || followDropGone(ds) {
		return FollowAuto{}, false
	}
	var pick []string
	if board != nil && cost != nil && (unseen == nil || !unseen[ds.to/9][ds.to%9]) && cost[ds.to/9][ds.to%9] >= dropReadMin {
		c, err := board.At(ds.to/9, ds.to%9)
		before, ok := followReplay(tip, ds.cands[0][:ds.idx])
		if err == nil && ok && !c.IsEmpty() && !c.Promoted() && c.Black() == (before.Turn == position.TurnBlack) {
			for _, cand := range ds.cands {
				if base, _ := sfen.ParsePieceLetter(cand[ds.idx][0]); base == c.Piece() {
					pick = cand
					break
				}
			}
		}
	}
	f.smu.Lock()
	if f.dropOffer != off {
		f.smu.Unlock()
		return FollowAuto{}, false
	}
	switch {
	case pick == nil:
		off.readMove, off.readSeen = nil, 0
	case slices.Equal(off.readMove, pick):
		off.readSeen++
	default:
		off.readMove, off.readSeen = slices.Clone(pick), 1
	}
	seen := off.readSeen
	f.smu.Unlock()
	if pick == nil || seen < dropReadFrames {
		return FollowAuto{}, false
	}
	sq := squareText(ds.to/9, ds.to%9)
	log.Follow.Info("聞いている打った駒が、後の 1 枚で読めました（聞くのをやめます）", "マス", sq, "手", pick, "枚数", seen)
	a, err := f.followTakeDrop(pick, true, "打ったマスの読み（打った駒）", fmt.Sprintf("聞いたあと %d 枚続けて %s の駒を読んだ", seen, sq))
	if err != nil {
		return FollowAuto{}, false
	}
	return a, true
}
