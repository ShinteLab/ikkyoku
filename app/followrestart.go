package app

// 中継を見失ったときに、撮った盤から読み直す（仕切り直す。2026-12-09。`TODO.md` 4 の ①）。
//
// 追従の目的は 2 つ混ざっていた —— **最新の局面に追いつく**（解析したいのは「今」）と、**棋譜を起こす**（どう進んだかの記録）。
// 今までは棋譜を起こす仕組み（経路探索）で追いつこうとしていたので、棋譜が繋がらないと解析も止まった（設計原則3 に反する）。
// ここは**追いつく側**: 見失いが続いたら、最新の 1 枚を仕切り直しの候補にし、**次に指された 1 手で手番を決めて**
// 手の木に仕切り直しの節点（`position.Study.Restart`）を足す。前の手順は消さない（棋譜を起こす側は、あとから断片を繋ぐ）。
//
// ⚠️ **手番は局面から決まらない**（設計原則5）。決めるのは**候補の盤から 1 手で繋がる側**（直前スナップショットとの差分）で、
// 2 枚続けて同じ答えのときだけ据える（`1 枚だけの答えでは足さない` と同じ）。⚠️ **1 手より深く探さない** —— 深く探すと
// 逆の手番でも「相手が指して自分が往復した」手順で繋がる（`position.Connect` の説明）。
// ⚠️ **駒台は推測**（前の断片の先端の持ち駒と、盤上の駒の増減から）。仕切り直しの節点がその印。⚠️ **外れると評価値が大きくずれる
// ことがある**（2026-12-09 の録画で角と金が入れ替わった。**抜けた手のあいだに駒が先後を行き来すると、盤の駒の数では分からない**）。
// ⚠️ **推測の元は推測の手を外した局面**（`followRestartBase`）。
// ⚠️ **候補を立てても、元の先端から繋がる 1 枚が来たら捨てる**（見失いが読み違いの続いただけだったとき。`followOnce`）。
// 理由の全文は `_docs/design-follow.md` の「見失ったら今の盤から読み直す」。

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ShinteLab/core/sfen"
	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/legal"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// followRestart は**仕切り直しの候補**（見失った 1 枚の盤に、推測の駒台を載せたもの）。手番はまだ決まっていない。
// `follower.restart`（`StudyService.mu` で守る）。
type followRestart struct {
	// sides は手番を先手・後手にした局面（どちらかが盤として成り立たなければ 1 つ）。
	sides []followRestartSide
	// answer / try は**前の 1 枚で出た答え**（空なら無い）。次の 1 枚が同じ答えか、変わっていなければ据える。
	answer string
	try    *followRestartTry
	// misses は候補から繋がらなかった 1 枚の数（`followLostLimit` に達したら、その 1 枚で候補を取り直す）。
	misses int
}

// followRestartSide は手番を 1 つに決めた候補の局面と、抜けた手数の下限（`Study.Restart` の skip）。
type followRestartSide struct {
	pos  *position.Position
	skip int
}

// followRestartTry は候補から 1 手で繋がった答え。exact は認識をそのまま説明できたか（覆していない）。
type followRestartTry struct {
	side  followRestartSide
	moves []string
	exact bool
}

// restarting は仕切り直しの候補を持っているか。
func (f *follower) restarting() bool {
	f.smu.Lock()
	defer f.smu.Unlock()
	return f.restart != nil
}

// followBeginRestart は**見失った 1 枚（read）を仕切り直しの候補にする**。立てたら真。
//
// ⚠️ **立てないのは、盤として成り立たないとき**（玉が足りない・駒が多すぎるなど。読み違いの 1 枚）と、何かが被っているとき。
// そのときは今までどおり「見失っています」のまま、次の 1 枚で立て直す。
func (f *follower) followBeginRestart(read followcam.Shot) bool {
	board, _, unseen, _, err := f.src.followFrame(read.SFEN, read.CellConfidence, read.CellHidden)
	if err != nil || board == nil || unseen.Count() > 0 {
		return false
	}
	f.smu.Lock()
	defer f.smu.Unlock()
	if f.tree() == nil {
		return false
	}
	_, prev, err := f.tree().MainTip()
	if err != nil {
		return false
	}
	known, dropped := followRestartBase(f.tree())
	if known == nil {
		known = prev
	}
	sides := followRestartSides(prev, known, board)
	if len(sides) == 0 {
		log.Follow.Info("見失った 1 枚が盤として成り立たないので、仕切り直しません", "board", board.SFEN())
		return false
	}
	f.restart = &followRestart{sides: sides}
	log.Follow.Info("中継の手順を見失ったので、今の盤から読み直します", "board", board.SFEN(), "sides", len(sides),
		"持ち駒の元から外した推測の手", dropped)
	return true
}

// followRestartBase は**持ち駒を推測する元の局面**（2026-12-09）—— 本譜の末尾に続く推測の手（`MainGuessTail`）を外した局面。
// 戻り値の 2 つ目は外した手の数。組み立てられなければ nil。
//
// ⚠️ **推測の手を元にしない。** 見失う前の推測の手は違っていることが多く（見失ったのはそのせいのことがある）、取った・打った駒が
// 違っていると先後の持ち駒が入れ替わって見える。⚠️ **これで直るのは推測の手のせいの外れだけ** —— 2026-12-09 の録画で角と金が
// 入れ替わったのは、抜けた 23 手のあいだに角と金が先後を行き来したせいで、推測の手を外しても同じ答えだった。
// ⚠️ **手番と手数の元は先端のまま**（仕切り直しの節点は先端の子に付くので、手数は先端から数える）。
func followRestartBase(t followTree) (*position.Position, []string) {
	line := t.MainLine()
	n := len(line) - min(len(t.MainGuessTail()), len(line))
	p := t.Root()
	for _, m := range line[:n] {
		if p.ApplyMove(m) != nil {
			return nil, nil
		}
	}
	return p, line[n:]
}

// followCancelRestart は候補を捨てる（元の先端から繋がった）。
func (f *follower) followCancelRestart() {
	f.smu.Lock()
	had := f.restart != nil
	f.restart = nil
	f.smu.Unlock()
	if had {
		log.Follow.Info("元の手順から繋がったので、読み直しをやめました")
	}
}

// followRestartStep は**候補を立てているあいだの、読んだ 1 枚**（元の先端からは繋がらなかった）。戻り値は「すぐ次の 1 周へ行くか」。
func (f *follower) followRestartStep(gen int, read followcam.Shot) (bool, error) {
	cam := f.host.hostCamera()
	board, cost, unseen, _, err := f.src.followFrame(read.SFEN, read.CellConfidence, read.CellHidden)
	if err != nil {
		return false, err
	}
	f.smu.Lock()
	rs := f.restart
	f.smu.Unlock()
	if rs == nil {
		return false, nil
	}
	try, same, drop := followRestartConnect(rs, board, cost, unseen)
	if same {
		f.followPublish(gen, followRestartWaiting, "warn", nil)
		return false, nil
	}
	if drop {
		// **打つ手で 1 手進んだ**（2026-12-09）。手番はこの手では決めない（駒台は推測なので、持っていない駒を打つ手でも繋がる）。
		// ⚠️ **この 1 枚を新しい候補にして、次の手を待つ**（1 手進んだのは確かで、候補の盤のままでは次の手が 2 手先になる）。
		if f.followBeginRestart(read) {
			log.Follow.Info("読み直した盤から打つ手で進んだので、手番は次の手で決めます", "board", board.SFEN())
		}
		f.followPublish(gen, followRestartWaiting, "warn", nil)
		return false, nil
	}
	if try == nil {
		// **候補から 1 手で繋がらない**（2 手以上進んだ・候補の盤を読み違えていた）。続いたら今の 1 枚で取り直す。
		f.smu.Lock()
		if f.restart == rs {
			rs.answer, rs.try = "", nil
			rs.misses++
		}
		misses := rs.misses
		f.smu.Unlock()
		cam.SaveFollowMiss(followWaitingOf(f.State()), "restart")
		if misses >= followLostLimit && f.followBeginRestart(read) {
			f.followPublish(gen, followRestartWaiting, "warn", &FollowNotice{Text: followRestartAgain, Fade: true})
			return false, nil
		}
		f.followPublish(gen, followRestartWaiting, "warn", nil)
		return false, nil
	}
	key := followRestartKey(*try)
	f.smu.Lock()
	if f.restart != rs {
		f.smu.Unlock()
		return false, nil
	}
	if rs.answer != key {
		// **初めて出た答え。** 次の 1 枚で確かめる（1 枚だけの答えでは足さない）。
		rs.answer, rs.try = key, try
		f.smu.Unlock()
		f.followPublish(gen, "読み直した盤からの手を確かめています", "warn", nil)
		return true, nil
	}
	f.restart = nil
	f.smu.Unlock()
	return f.followRestartCommit(gen, *try)
}

// followRestartConfirm は**候補の答えを控えた 1 枚から、撮り直した 1 枚が変わっていない**ときに据える（`FollowConfirm` と同じ考え。
// 同じ画像を読み直しても同じ答えになる）。据える答えが無ければ done は偽。
func (f *follower) followRestartConfirm(gen int, shot followcam.Shot) (done, soon bool, err error) {
	f.smu.Lock()
	rs := f.restart
	if rs == nil {
		f.smu.Unlock()
		return false, false, nil
	}
	if shot.Skipped != "unchanged" || rs.try == nil {
		// ⚠️ **動いている周を挟んだら確かめ直す**（控えた 1 枚とは別の盤かもしれない）。
		if shot.Skipped != "unchanged" {
			rs.answer, rs.try = "", nil
		}
		f.smu.Unlock()
		f.followPublish(gen, "", "", nil)
		return true, false, nil
	}
	try := *rs.try
	f.restart = nil
	f.smu.Unlock()
	soon, err = f.followRestartCommit(gen, try)
	return true, soon, err
}

// followRestartCommit は答えを手の木に据える（仕切り直しの節点 + その先の手）。
func (f *follower) followRestartCommit(gen int, try followRestartTry) (soon bool, err error) {
	cam := f.host.hostCamera()
	var st StudyState
	defer func() { f.host.publish(st, err) }()
	f.smu.Lock()
	if f.tree() == nil {
		f.smu.Unlock()
		return false, fmt.Errorf("解析タブにまだ局面がありません")
	}
	atTip := f.tree().CurrentID() == mainTipID(f.tree())
	guess := 0
	if !try.exact {
		guess = len(try.moves)
	}
	_, g, rerr := f.host.hostRestart(try.side.pos, try.side.skip, try.moves, guess)
	if rerr != nil {
		f.smu.Unlock()
		return false, rerr
	}
	if atTip {
		f.host.hostGoTip()
	}
	st = f.host.changed()
	// ⚠️ **控えと比べる相手は前の断片のもの**なので捨てる（候補はもう据えた）。
	f.resetLocked()
	f.smu.Unlock()

	f.followResetLost()
	cam.Judge(followcam.Verdict{Found: true, AtFrame: try.exact})
	cam.SaveFollowFrame(max(followWaitingOf(st)-len(try.moves), 0), try.moves, !try.exact)
	log.Follow.Info("今の盤から読み直しました", "turn", try.side.pos.Turn.String(), "moves", try.moves,
		"exact", try.exact, "added", g.Added, "note", g.Note)
	f.followPublish(gen, followOk, "", &FollowNotice{Text: followRestartDone, Fade: true})
	return true, nil
}

const (
	// followRestartWaiting は候補を立てて、次の手を待っている周の状態。
	// ⚠️ **「見失った」ことを先に言う**（見失いが続いた状態には変わりない。読み直しはその手当て）。
	followRestartWaiting = "中継の手順を見失ったので、今の盤から読み直しています（次の手で手番を決めます）"
	// followRestartAgain は候補から繋がらない 1 枚が続いたので、新しい 1 枚で取り直したときの知らせ。
	followRestartAgain = "読み直した盤から繋がらないので、今の盤で読み直します"
	// followRestartDone は仕切り直しを据えたときの知らせ。⚠️ **黙って据えない**（手順に「途切れた」所ができる）。
	followRestartDone = "中継の手順を見失ったので、今の盤から読み直しました（持ち駒は推測です）"
)

// followRestartKey は答えを比べる鍵（手番と手順）。
func followRestartKey(t followRestartTry) string {
	return t.side.pos.Turn.String() + ":" + strings.Join(t.moves, ",")
}

// followRestartConnect は**候補の盤から 1 手で繋がる側**を探す。same は候補の盤から変わっていない（待つ）。
// 繋がる側が 1 つに決まらなければ nil。
//
// ⚠️ **まず厳密に**（認識をそのまま説明できる 1 手）、無ければ覆して（修復）。どちらでも、繋がる側が 2 つなら決めない。
//
// ⚠️ **打つ手では手番を決めない**（2026-12-09。drop が真）。駒台は推測で、先後が入れ替わっていることがある ——
// そのとき**持っていない駒を打つ手で次の盤が説明できてしまい、手番が逆に決まる**（録画で実際に起きた。後手番を先手番にした）。
// 盤の上の駒を動かす手なら、駒台の推測に関わらず手番が決まる。⚠️ **厳密に打つ手で繋がったら修復へ進まない**
// （覆して動かす手を作ると、打った 1 手を別の手と読み違える）。修復で出た打つ手は数えない。
func followRestartConnect(rs *followRestart, board *position.Board, cost *position.CellCost, unseen *position.CellMask) (try *followRestartTry, same, drop bool) {
	connect := func(repair bool) ([]followRestartTry, bool, bool) {
		var hits []followRestartTry
		dropped := false
		for _, side := range rs.sides {
			opt := position.ConnectOptions{MaxDepth: 1, DeepDepth: 1, MaxWaste: -1, Unseen: unseen}
			if repair {
				opt.Cost, opt.Tolerance = cost, position.DefaultTolerance
			}
			ctx, cancel := context.WithTimeout(context.Background(), followTimeout)
			r, err := position.Connect(ctx, side.pos, board, opt)
			cancel()
			if err != nil {
				continue
			}
			if r.Stop == position.StopSame {
				return nil, true, false
			}
			if len(r.Moves) == 0 {
				continue
			}
			if slices.ContainsFunc(r.Moves, followIsDrop) {
				dropped = true
				continue
			}
			hits = append(hits, followRestartTry{side: side, moves: r.Moves, exact: !repair})
		}
		return hits, false, dropped
	}
	hits, same, drop := connect(false)
	if same {
		return nil, true, false
	}
	if drop {
		return nil, false, true
	}
	if len(hits) == 0 && cost != nil {
		hits, _, _ = connect(true)
	}
	if len(hits) != 1 {
		return nil, false, false
	}
	return &hits[0], false, false
}

// followIsDrop は USI の手が打つ手か（`P*5e` など）。
func followIsDrop(m string) bool { return strings.Contains(m, "*") }

// followRestartSides は**見失った 1 枚の盤から、仕切り直しの候補の局面を作る**（手番を先手・後手にした 2 つ）。
// prev は前の断片の先端（手番と手数の元）、known は駒台の推測の元（`followRestartBase`。推測の手を外した局面）。
// 盤として成り立たない側は入れない。
//
// 手数は、手番が prev と違えば 1 手、同じなら 2 手抜けたとみなす（抜けた手数の下限。偶奇は手番と合う）。
func followRestartSides(prev, known *position.Position, board *position.Board) []followRestartSide {
	black, white := followRestartHands(known, board)
	out := []followRestartSide{}
	for _, turn := range []position.Turn{position.TurnBlack, position.TurnWhite} {
		p := position.New(board.Clone())
		// ⚠️ **駒台は推測を書いたとおりに持つ**（盤から逆算しない。駒落ちの「盤にも駒台にも無い駒」も崩さない）。
		p.HandsFixed = true
		for base, n := range black {
			_ = p.SetHand(base, true, n)
		}
		for base, n := range white {
			_ = p.SetHand(base, false, n)
		}
		p.Turn = turn
		// ⚠️ **局面として成り立たない 1 枚では立てない**（2026-12-09。`Warnings`: 玉の数・駒台まで数えた枚数の上限・二歩など）。
		// `legal.Moves` は玉が 2 枚・角が 3 枚の盤も通す —— 録画で、読み違えた 1 枚（先手の玉が 2 枚）を候補にした。
		// 詰将棋（攻方の玉が無い）は前の局面の属性を引き継いで通す。
		p.MateProblem = prev.MateProblem
		if len(p.Warnings()) > 0 {
			continue
		}
		skip := 1
		if turn == prev.Turn {
			skip = 2
		}
		if prev.MoveNumber > 0 {
			p.MoveNumber = prev.MoveNumber + skip
		}
		s, err := p.SFEN()
		if err != nil {
			continue
		}
		if _, err := legal.Moves(s); err != nil {
			continue
		}
		out = append(out, followRestartSide{pos: p, skip: skip})
	}
	return out
}

// followRestartHands は**仕切り直しの候補の駒台を推測する**（駒の種類ごと。成駒は元の駒で数える）。
//
// 盤の上で先手の駒が減ったぶんは後手が取った（後手の駒台へ）、増えたぶんは先手が打った（先手の駒台から）とみなす。
// 後手も同じ。⚠️ **合計は駒数保存則と合う**（前の断片の先端の持ち駒 + 盤の上で減ったぶん）。読み違いで合わないときは
// 0 で止め、多いほうから削る。⚠️ **あいだに打って取られた駒は分からない**（先後が入れ替わって見える。駒の種類ごとの合計は合う）。
// 例: 後手が打った角を先手が取り、先手が自分の角を打った —— 盤の上では「先手の角が 1 枚増えた」で、先手が持ち駒の角を打ったように見える。
func followRestartHands(prev *position.Position, board *position.Board) (black, white map[int]int) {
	pb, pw := followBoardCounts(prev.Board)
	nb, nw := followBoardCounts(board)
	hb, hw := prev.Hands()
	black, white = map[int]int{}, map[int]int{}
	for _, base := range sfen.HandOrder {
		dB, dW := nb[base]-pb[base], nw[base]-pw[base]
		b := hb[base] - max(dB, 0) + max(-dW, 0)
		w := hw[base] - max(dW, 0) + max(-dB, 0)
		b, w = max(b, 0), max(w, 0)
		total := max(hb[base]+hw[base]+pb[base]+pw[base]-nb[base]-nw[base], 0)
		for b+w > total {
			if b >= w {
				b--
			} else {
				w--
			}
		}
		if b > 0 {
			black[base] = b
		}
		if w > 0 {
			white[base] = w
		}
	}
	return black, white
}

// followBoardCounts は盤の上の駒を先後・種類ごとに数える（成駒は元の駒で数える。玉は数えない）。
func followBoardCounts(b *position.Board) (black, white map[int]int) {
	black, white = map[int]int{}, map[int]int{}
	for r := range 9 {
		for c := range 9 {
			cell, err := b.At(r, c)
			if err != nil || cell.IsEmpty() || cell.Piece() == sfen.King {
				continue
			}
			if cell.Black() {
				black[cell.Piece()]++
			} else {
				white[cell.Piece()]++
			}
		}
	}
	return black, white
}
