package app

// 2 枚続けて同じ答えで足すための控え（`followPending`）と、比べる相手の局面から繋ぐ `followFrom`。
// 2026-12-06 に followstudy.go から分けた。

import (
	"context"
	"slices"

	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// pendingMoves は**今の先端から控えている手順**（無ければ nil）。
func (f *follower) pendingMoves() []string {
	tip := f.mainTip()
	f.smu.Lock()
	defer f.smu.Unlock()
	if f.pending == nil || f.pending.tip != tip {
		return nil
	}
	return slices.Clone(f.pending.moves)
}

// pendingStillFits は**足せる手が出なかった 1 枚が、控えた手順と矛盾しないか**を返す（2026-10-06）。
//
// 矛盾しないとは、**控えた手順を指した盤でこの 1 枚を説明しても、何も指していない盤より
// 悪くならない**こと（`position.MatchCost` で比べる）。
//
// **実機の症状**: ゲーム画面で △1五歩 の歩が、明るさが細かく揺れるたびに「読める・読めない」を
// 繰り返し（画素はほぼ同じ）、読めた 1 枚で控えても、次の読めない 1 枚で捨てていた。2 回続けて
// 読めるまで 90 秒入らなかった。読めない 1 枚は 1四 が空いて 1五 も空き —— **「何も指していない」
// とも「△1五歩」とも同じだけ食い違う**ので、控えを否定する材料になっていない。
//
// ⚠️ **手が映った 1 枚の空想の手は、今までどおり捨てられること**（`TestFollowAutoDropsTransientFrame`）。
// 手がどいた 1 枚は「何も指していない」とぴったり合い、空想の手のほうが食い違うので、ここは偽になる。
// ⚠️ **費用表が無いときは偽**（比べる根拠が無いので今までどおり捨てる）。
func (f *follower) pendingStillFits(board *position.Board, cost *position.CellCost, unseen *position.CellMask) bool {
	if board == nil || cost == nil {
		return false
	}
	f.smu.Lock()
	pend := f.pending
	if pend == nil || f.tree() == nil || pend.tip != mainTipID(f.tree()) {
		f.smu.Unlock()
		return false
	}
	_, from, err := f.tree().MainTip()
	f.smu.Unlock()
	if err != nil {
		return false
	}
	after := from.Clone()
	for _, m := range pend.moves {
		if after.ApplyMove(m) != nil {
			return false
		}
	}
	opt := position.ConnectOptions{Cost: cost, Unseen: unseen}
	return position.MatchCost(after.Board, board, opt) <= position.MatchCost(from.Board, board, opt)
}

// followPending は**1 枚目で見つけた、まだ足していない答え**（2026-10-05）。
//
// **実機の症状**: 指している手や頭が盤に映った 1 枚から、指していない手を足した
// （▲4八飛・△6一玉・△4一歩打）。どれも**その 1 枚だけ**の読み違いで、次の 1 枚では
// 消えていた。△4一歩打は撮った盤と完全に一致していたので、行き先の裏付け（`position.backed`）も
// 行き先の決まらない候補（`Unsettled`）もすり抜けた。
//
// ⚠️ **ヒントであって動作条件ではない**（設計原則1）。控えが無くても、次の周で決まるだけ。
// ⚠️ **比べるのは「本譜の先端」と「最初に足す手」**（`StudyState.Rev` ではない —— 手順を
// クリックしただけで進むので、見ているあいだ永久に確かめられなくなる）。
type followPending struct {
	tip   int
	moves []string
	// why は速い経路で決めた根拠（確かめの周で足すときにまとめの 1 行へ出す。2026-10-08）。
	why     string
	board   *position.Board
	cost    *position.CellCost
	unseen  *position.CellMask
	rotated bool
}

func (f *follower) setPending(p *followPending) {
	f.smu.Lock()
	f.pending = p
	f.smu.Unlock()
}

// takePendingPrefix は控え（今の先端からのもの）と今の答えが**頭から何手揃っているか**を返す。
// 1 手でも揃っていれば控えを取り出す（0 なら何もしない）。
//
// ⚠️ **完全一致を求めないこと**（2026-10-06）。2 枚目が 1 手先まで進んでいると
// 控え直しが続き、速い手が続くあいだ 1 手も足せなかった（`followConfirmed`）。
func (f *follower) takePendingPrefix(moves []string) int {
	tip := f.mainTip()
	f.smu.Lock()
	defer f.smu.Unlock()
	if f.pending == nil || f.pending.tip != tip {
		return 0
	}
	k := 0
	for k < len(moves) && k < len(f.pending.moves) && moves[k] == f.pending.moves[k] {
		k++
	}
	if k > 0 {
		f.pending = nil
	}
	return k
}

// followPendingExtends は、先端からの答え p が控えと頭から揃わなかった 1 枚を、**控えた手順を指した先の局面から**説明してみる
// （2026-12-09）。説明が付けば、控えた手順 + 続きを答えにした下見と、2 枚で揃った手数（控えの長さ）を返す。
//
// **実機の症状**（高槻の中継・録画で再現。61 手目）: ▲2三歩成 △同飛 の 1 枚で控えたあと、▲2四歩打 まで進んだ 1 枚が来た。
// この 3 手のあとの盤は ▲2三角打 △同飛 の 2 手のあとの盤とまったく同じで（違うのは手番と持ち駒だけ）、先端から探すと
// 浅い 2 手のほうが一意に繋がる。控えと頭が揃わないので控えを上書きし、手番が 1 つずれて、その先が盤に無い手順で埋まった。
// 控えの先からなら ▲2四歩打 の 1 手で説明が付く。
//
// ⚠️ **控えはヒントであって動作条件ではない**（設計原則1）。無ければ今までどおり。⚠️ **採るのは、この 1 枚を先端からの答えより
// 悪くなく説明できるときだけ**（`position.MatchCost`）—— 1 枚だけの読み違いの控えは、次の 1 枚が説明しないので採られない。
// ⚠️ **続きは一意か、行き着く局面が同じときだけ**（`followSameEnd`。並べきれない・揃わないなら採らない）。
// ⚠️ **手や頭が被った 1 枚・費用表の無い 1 枚では試さない**（読みの崩れた 1 枚に、控えを裏付けさせない）。
// 採った手は推測（先端からの答えと盤の上では区別が付かない）。足すのは控えた手だけで、続きは控え直して次の 1 枚で確かめる
// （`followConfirmed`。2 枚目にしか無い手は足さない）。
func (f *follower) followPendingExtends(p FollowProbe, board *position.Board, cost *position.CellCost, unseen *position.CellMask) (FollowProbe, int, bool) {
	pend := f.pendingMoves()
	if len(pend) == 0 || len(p.Candidates) == 0 || board == nil || cost == nil || unseen.Count() > 0 {
		return FollowProbe{}, 0, false
	}
	f.smu.Lock()
	if f.tree() == nil {
		f.smu.Unlock()
		return FollowProbe{}, 0, false
	}
	_, tip, err := f.tree().MainTip()
	main, rootSfen := f.tree().MainLine(), rootSFEN(f.tree())
	f.smu.Unlock()
	if err != nil {
		return FollowProbe{}, 0, false
	}
	after := followPosition(tip, pend)
	answered := followPosition(tip, p.Candidates[0].Moves)
	if after == nil || answered == nil {
		return FollowProbe{}, 0, false
	}
	opt := position.ConnectOptions{Unseen: unseen, DeepDepth: followDeepDepth, Cost: cost, Tolerance: position.DefaultTolerance}
	ctx, cancel := context.WithTimeout(context.Background(), followTimeout)
	defer cancel()
	r, err := position.Connect(ctx, after, board, opt)
	if err != nil {
		return FollowProbe{}, 0, false
	}
	var rest []string
	switch {
	case r.Stop == position.StopSame:
	case r.Stop == position.StopFound && !r.More && len(r.Solutions) > 0 && (r.Unique || followSameEnd(after, r.Solutions)):
		rest = r.Solutions[0]
	default:
		return FollowProbe{}, 0, false
	}
	end := followPosition(after, rest)
	if end == nil {
		return FollowProbe{}, 0, false
	}
	mine, theirs := position.MatchCost(end.Board, board, opt), position.MatchCost(answered.Board, board, opt)
	if mine > theirs {
		log.Follow.Info("控えの先からも説明できますが、先端からの答えのほうがよく合います（控えを捨てます）",
			"控え", pend, "続き", rest, "先端からの答え", p.Candidates[0].Moves, "控えの先", mine, "先端から", theirs)
		return FollowProbe{}, 0, false
	}
	moves := append(slices.Clone(pend), rest...)
	log.Follow.Info("控えの先からこの 1 枚を説明しました（控えた手を足します）",
		"控え", pend, "続き", rest, "先端からの答え", p.Candidates[0].Moves, "控えの先", mine, "先端から", theirs)
	np := p
	np.Kind, np.Guess, np.Fixed = FollowChoices, true, followFixes(r.Fixed)
	np.Candidates = []FollowChoice{{Moves: moves, Text: followText(rootSfen, main, moves)}}
	return np, len(pend), true
}

// mainTip は本譜の先端の節点 id（局面が無ければ -1）。
func (f *follower) mainTip() int {
	f.smu.Lock()
	defer f.smu.Unlock()
	if f.tree() == nil {
		return -1
	}
	return mainTipID(f.tree())
}

// followAddable は下見の結果が**追従が足してよい形か**と、最初に足す手を返す。
// ⚠️ **`followFrom` の繰り返しの判断と揃えること**（ずれると、控えたのに足さない／
// 控えずに足す、が起きる）。
func followAddable(p FollowProbe) ([]string, bool) {
	if len(p.Candidates) == 0 {
		return nil, false
	}
	switch {
	case p.Kind == FollowUnique:
	case p.Kind == FollowChoices && !p.More && !p.Unsettled:
	default:
		return nil, false
	}
	return p.Candidates[0].Moves, true
}

// followFrom は撮った 1 枚から**取れるだけ取って足す**（確かめが済んだあとの本体）。
func (f *follower) followFrom(board *position.Board, cost *position.CellCost, unseen *position.CellMask, rotated bool) (a FollowAuto, err error) {
	// ⚠️ **先端を見ていたなら付いていく**（`tail -f` と同じ）。
	// 戻って読んでいるなら**動かさない**（`mergeReloadLocked` と同じ約束）。
	// ⚠️ **判定は繰り返しに入る前の 1 回だけ** —— 自分で足した手で先端が動くので、
	// 中で見ると**2 手目以降は必ず「先端ではない」**になる。
	f.smu.Lock()
	atTip := f.tree() != nil && f.tree().CurrentID() == mainTipID(f.tree())
	f.smu.Unlock()

	// unexplained は 1 周目の下見が「駒が来たのに説明が付かない」だったか（`looksFlipped` を呼ぶ条件）。
	unexplained := false
	// ⚠️ **1 枚から据える答えは 1 つだけ**（2026-10-10。判断の単位は 1 枚）。2 回目の下見は、据えた先端が
	// この 1 枚とぴったり合うか（`AtFrame`）を見るためだけに回し、**そこから手を継ぎ足さない**。
	// 以前は足せる限り 12 回まで繰り返したので、`Connect` の約束（深さ 4・修復の予算・一意性）が 1 回ごとにしか
	// 効かず、空きを覆した 4 手の修復に、2五 の歩を桂に覆した 2 手の修復を継いで 6 手を取り違えた（中継で踏んだ）。
	// 何手も写った 1 枚は `Connect` が 1 回で取る（ぴったり合う手順は `followDeepDepth` まで探す）。
	for i := 0; i < 2; i++ {
		p, e := f.followProbe(board, cost, unseen, cost != nil, rotated)
		if e != nil {
			if a.Applied {
				// 途中まで足せているなら、それは成果。**捨てない。**
				break
			}
			return FollowAuto{}, e
		}
		if i == 0 {
			unexplained = p.Unexplained
		}
		if !a.Applied {
			// **1 周目の下見がこの周の「結果」**（見送った理由もここから出る）。
			a = FollowAuto{Kind: p.Kind, Reason: p.Reason, Guess: p.Guess,
				Fit: p.Fit, Fixed: p.Fixed, Mismatch: p.Mismatch, Unseen: unseen.Count()}
		}
		if len(p.Candidates) == 0 || (p.Kind != FollowUnique && p.Kind != FollowChoices) {
			// **足せる手が無い**（変わっていない／読めない／繋がらない）。
			// ⚠️ **2 手目以降なら、これが「追いつき切った」の正常な終わり方。**
			// **ぴったり「変わっていない」で終わったなら、この 1 枚は先端そのもの**（速い経路の比べる相手）。
			// ⚠️ **見えないマスがある 1 枚は相手にしないこと**（2026-10-07 に実機で踏んだ。ShogiHome の
			// ダイアログが盤の右半分に被った 1 枚が、残りのマスでぴったり合ったので相手になり、閉じたあと
			// 33〜54 マスが変わって見えて速い経路が二度と使えなくなった）。
			// ⚠️ **駒の種類の読み違いは問わない**（`KindOnly`。比べる相手に要るのは駒の有無と先後で、
			// 成った駒を少し読み違えるだけで相手になれず、速い経路が止まっていた）。
			a.AtFrame = p.Kind == FollowSame && (cost == nil || p.KindOnly) && unseen.Count() == 0
			break
		}
		if i > 0 {
			// **据えた答えでは、この 1 枚を説明しきれていない。** 残りは継ぎ足さない（推測の上に推測を積まない）。
			// この 1 枚は先端と合っていないので、速い経路の比べる相手にもしない（`AtFrame` は偽のまま）。
			log.Follow.Info("据えた答えのあとにも指された跡が残りますが、同じ 1 枚からは継ぎ足しません",
				"moves", p.Candidates[0].Moves, "kind", p.Kind)
			break
		}
		// ⚠️ **順番が決まらなくても、行き先が決まっているなら進む**
		// （2026-09-15 に実機で踏んだ）。**追従には聞く相手が居ない。**
		//
		// **実機の症状**: 1 周で繋げられないと、そのぶん遅れが開き、次の周はもっと
		// 繋がらなくなる —— **1 回の見送りが雪崩になって、そこから永久に戻らない**
		// （4 手目で止まって 90 手まで無反応）。
		//
		// ⚠️ **順番が入れ替わっても行き着く局面は同じ**（それが transposition の
		// 定義）。**解析は 1 文字も変わらない**ので、失うのは棋譜の手順の並びだけ。
		// ⚠️ **だから必ず推測の印を付けること**（`Node.Guess` → 橙の丸）——
		// **`TODO.md`「本譜のロック」が守りたいのは「嘘を実際に現れた指し手として
		// 残さない」こと**で、印が付いていればそれは守られている。
		// ⚠️ **並べきれないとき（`More`）は進まない** —— 候補として出せないなら
		// 行き先も確かめられていない。
		// ⚠️ **`Rank` の候補を並べただけのとき（`Unsettled`）も進まない**
		// （2026-10-05 に実機で踏んだ）。**候補ごとに行き先が違う**ので、上の
		// 「行き着く局面は同じ」が成り立たない。**実機の症状**: 指している手が盤を
		// 覆っている 1 枚（一致度 0.83・差 0.15 ＝ 1 マスぶんも無い）から ▲4八飛を
		// 足し、次の 1 枚でそれを打ち消す ▲2八飛を足して、本当に指された
		// ▲4五同銀を落とした。そこから先は 1 手も繋がらなくなった。
		// **次の 1 枚（手がどいたあと）で決まる**ので、見送っても雪崩にはならない。
		if p.Kind == FollowChoices {
			if p.More || p.Unsettled {
				break
			}
			a.Guess = true
		}
		moves := p.Candidates[0].Moves
		f.smu.Lock()
		ply := len(f.tree().MainLine()) + 1
		f.smu.Unlock()
		applied, aerr := f.followApply(moves, p.Rev, atTip)
		if aerr != nil {
			if a.Applied {
				break
			}
			return a, aerr
		}
		a.Applied = true
		logAdded("81 マスの読み", ply, moves, p.Candidates[0].Text, p.Guess || p.Kind == FollowChoices, followProbeWhy(p))
		a.Moves = append(a.Moves, moves...)
		a.Text = append(a.Text, p.Candidates[0].Text...)
		a.Added += applied.Added
		// ⚠️ **推測が 1 つでも混じったら印を付ける**（`Node.Guess` は手ごとに付く）。
		a.Guess = a.Guess || p.Guess
		a.Fit, a.Fixed, a.Mismatch = p.Fit, p.Fixed, p.Mismatch
		a.Note, a.State = applied.Note, applied.State
	}
	if !a.Applied {
		a.State = f.State()
		// ⚠️ **1 手も足せないときは「目線が逆かもしれない」を疑う**
		// （2026-09-15 に実機で踏んだ）。
		//
		// **実機の症状**: 後手で対局していたら 1 手目から 1 手も進まなかった。
		// ゲーム画面は**自分が手前**に出るので、後手なら**盤が上下逆に映る** ——
		// 相手（先手）が指した手は、アプリから見ると「上側＝後手が動いた」に
		// なるので、**先手のどの手でも説明できず「変わっていません」で終わる。**
		//
		// ⚠️ **平手の初期局面は上下対称なので、盤を見ても目線が逆だと分からない。**
		// **最初の 1 手が指されて初めて分かる**ので、ここが唯一の検出の機会。
		//
		// ⚠️ **黙って回さないこと**（`_docs/design-position.md` の「取り込みの向き」）——
		// 盤の向きは**局面の解釈そのもの**で、手順の並びとは重みが違う。
		// **人に言うところまで**にする。
		//
		// ⚠️ **疑うのは「駒が来たのに今の向きでは説明が付かない」1 枚だけ**（`FollowProbe.Unexplained`。
		// 2026-10-06 に見直した）。逆に映っていれば、相手の手は「来るはずのない側の駒が来た」に
		// 見えるので必ずここに入る。それ以外（変わっていない・読めない・盤が無い・手が被っている）で
		// 疑う理由は無く、以前は毎周回して 1 周に約 1 秒足していたうえ、正しく追えているのに
		// 「逆」と言って止めた。⚠️ **費用表が無いとき**は「来た」が判定できないので、今までどおり毎回見る
		// （`Rank` だけなので安い）。
		if cost == nil || unexplained {
			a.Flipped, a.FlipMove = f.looksFlipped(board, cost, unseen, a.Fit)
		}
	}
	if a.Added > 1 {
		log.Follow.Info("1 枚から追いつきました", "moves", a.Moves, "guess", a.Guess)
	}
	return a, nil
}

// followDeepDepth は**認識とぴったり合う手順と、修復の答えより厳密に安く合う手順**を探す手数の上限
// （`position.ConnectOptions.DeepDepth`。2026-10-10）。
//
// 修復の最初の答えは `position.DefaultMaxDepth`（4 手）までで探すが、それよりよく合う手順は深くても探す。
// 大盤のあいだに 6 手進んだ中継の 1 枚で、4 手の修復が通って取り違えた（ぴったり合う 6 手は 5ms で見つかる。
// 1 マス読み違えた 1 枚では修復より安い側で約 190ms。`position.BenchmarkConnectDeep`）。
// ⚠️ **当て推量**。深くしても `MaxWaste`（下界 + 2 手）で切れるので、効くのは本当に隔たりが大きい 1 枚だけ。
const followDeepDepth = 8
