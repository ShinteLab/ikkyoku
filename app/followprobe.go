package app

// 撮った 1 枚から、本譜の先に繋がる手順の候補を割り出す（`followProbe`）。
// 2026-12-06 に followstudy.go から分けた。木は 1 手も触らない（据えるのは followstudy.go の `followApply`）。

import (
	"context"
	"fmt"

	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// followProbe は下見の本体。**盤と費用表をもらうだけで、どこから来たかを知らない。**
//
// ⚠️ **木を 1 手も触らない**（`study:changed` も出さない）。据えるのは `followApply`。
//
// ⚠️ **繋ぎ先は本譜の先端（`MainTip`）で、「今見ている局面」ではない。**
// ユーザーが枝の途中を読んでいるのは普通で、そこへ繋ぐと**検討の枝に中継の手が生える**。
//
// ⚠️ **局面の確定を要求しない**（`Adopt` との違い）。要るのは盤面だけで、
// **手番も駒台の先後も経路から決まる**（`position.Connect`）。
//
// ⚠️ **訂正タブを通さないこと**（2026-09-15 に実機で踏んだ）——
// 以前は 1 周ごとに `PositionService.Load` を呼んでいたので、
// **人が訂正タブで作業していると 1 秒ごとに中継の盤で上書きされた。**
//
// fromImage は**推測してよいか**（人が並べた盤を機械が推測で直す理由は無い）。
//
// unseen は**手や頭が被って見えないマス**（nil なら全部見えている。2026-10-06）。
// ⚠️ **推測するかどうか（fromImage）とは別に効かせること** —— 見えないマスは
// 「覆す」話ではなく、そもそも根拠にも減点にもしないマス（`position.CellMask`）。
func (f *follower) followProbe(board *position.Board, cost *position.CellCost, unseen *position.CellMask, fromImage, rotated bool) (FollowProbe, error) {
	if board == nil {
		return FollowProbe{}, fmt.Errorf("まだ局面がありません")
	}

	f.smu.Lock()
	if f.tree() == nil {
		f.smu.Unlock()
		return FollowProbe{}, fmt.Errorf("解析タブにまだ局面がありません（先に「この局面を解析する」で始めてください）")
	}
	tipID, from, err := f.tree().MainTip()
	if err != nil {
		f.smu.Unlock()
		return FollowProbe{}, err
	}
	rev, main, rootSfen := f.host.hostRev(), f.tree().MainLine(), rootSFEN(f.tree())
	f.smu.Unlock()

	// ⚠️ **`fromImage` が「推測してよいか」の唯一の判断。**
	opt := position.ConnectOptions{Unseen: unseen, DeepDepth: followDeepDepth}
	if fromImage {
		opt.Cost, opt.Tolerance = cost, position.DefaultTolerance
	}

	out := FollowProbe{Rev: rev, Candidates: []FollowChoice{}}

	// ⚠️ **まず「どの候補が一番よく合うか」を聞く**（2026-09-15 に順番を入れ替えた）。
	//
	// **中継は 0 手か 1 手しか進まないのが普通**で、そこは `Rank`（実測 29µs）だけで
	// 片が付く。⚠️ **以前は先に `Connect` を回しており、中盤の局面では 3 秒の
	// タイムアウトに当たったうえ、打ち切りでは推測へ進まない作りだったので
	// 追跡が無反応になった**（実機のログ: `stop=探し切れませんでした nodes=10021`）。
	//
	// ⚠️ **厳密一致が弱くなるわけではない** —— ぴったり合う候補は費用 0 で必ず
	// 1 位になる。`Connect` に残るのは**2 手以上飛んだとき**の仕事だけ。
	var ranked position.RankResult
	// arrived は「何も指していない」が 1 位なのに、駒が来たマスがあったので先を探しに行ったか。
	arrived := false
	// decided は `Rank` が 1 手で決めたが、その手のあとにも指された跡が残ったので先を探しに行ったときの答え
	// （`Connect` が繋げなければこれを返す）。
	var decided *FollowProbe
	if fromImage {
		got, rerr := position.Rank(from, board, opt)
		if rerr == nil && len(got.Candidates) > 0 {
			ranked = got
			top := got.Candidates[0]
			out.Fit = top.Fit
			for _, c := range got.Candidates {
				if len(c.Moves) > 0 {
					out.ranked = append(out.ranked, c.Moves)
				}
			}
			log.Follow.Info("候補を並べました", "tip", tipID, "moves", top.Moves,
				"fit", top.Fit, "margin", got.Margin, "cost", top.Cost, "rotated", rotated,
				"unseen", unseen.Count())

			// ⚠️ **盤として読めていないならここで終わり**（CM・解説の画面）。
			// 深く探しても意味が無いので `Connect` へ進まない。
			if !got.Readable(position.DefaultMinFit) {
				out.Kind = FollowUnreadable
				out.Reason = fmt.Sprintf("この画面は今の対局の盤面として読めません（一致 %d%%）。"+
					"盤が映っている場面で撮り直してください", int(top.Fit*100))
				return out, nil
			}
			// ⚠️ **「何も動いていない」が 1 位なら、差は問わずにそこで終わり**
			// （2026-09-15 に実機のログで気づいた）。長考中は**毎 tick これ**になる。
			//
			// **足せる手が無いのに深い探索へ進む理由が無い** —— 進んでも
			// 「隔たりが大きすぎます」が返るだけで、**1 tick まるごと無駄**。
			//
			// ⚠️ **差が小さいからといって「決められない」に落とさないこと。**
			// 動いていないのが一番よく合うなら、**手を足さないのが正解**で、
			// 迷う余地は無い（**足す側にだけ差を要求する**）。
			//
			// ⚠️ **ただし駒が来たマスがあるなら、何かは指されている**（2026-10-06 に実機で踏んだ。
			// `followArrived`）。指して 1 秒で取り返された 1 枚（▲2四歩 △同歩）は歩が 1 マス
			// ずれたようにしか見えず、1 手の候補より「何も指していない」のほうがよく合う。
			// そこで終えると 2 手先を探しに行かず、見送り続けて見失った。`Connect` へ進む。
			if len(top.Moves) == 0 {
				if !followArrived(top.Fixed, cost) {
					out.Kind, out.Reason = FollowSame, "盤面は変わっていません"
					out.KindOnly = followKindOnly(top.Fixed)
					return out, nil
				}
				arrived = true
				log.Follow.Info("何も指していないが 1 位ですが、駒が来たマスがあるので先を探します",
					"tip", tipID, "rotated", rotated)
			} else if got.Decided(position.DefaultMinFit, position.DefaultMinMargin) {
				// ⚠️ **費用 0 は推測ではない**（認識とぴったり合っている）。
				out.Kind, out.Depth, out.Guess = FollowUnique, len(top.Moves), top.Cost > 0
				out.Fixed = followFixes(top.Fixed)
				out.Candidates = []FollowChoice{{
					Moves: top.Moves,
					Text:  followText(rootSfen, main, top.Moves),
				}}
				// ⚠️ **その手のあとにも指された跡が残るなら、先を探してから決める**（2026-10-07 に実機で踏んだ）。
				// △6五桂 ▲同桂 △同歩 ▲2四歩 を 1 枚で撮ると、▲2四歩 だけで 1 位になる（7七・6四 が空いたのは
				// 空きの読みで安い）。それを採ると ▲同桂 △同歩 が落ちて局面がずれ、その先が全部繋がらなくなった。
				// ⚠️ **繋がらなければ今までどおりこの手を返す**（深く探すのは確かめのためだけ）。
				if !followArrived(top.Fixed, cost) {
					return out, nil
				}
				d := out
				decided = &d
				out = FollowProbe{Rev: rev, Candidates: []FollowChoice{}, Fit: top.Fit, ranked: d.ranked}
				log.Follow.Info("1 位の手のあとにも指された跡があるので先を探します",
					"tip", tipID, "moves", top.Moves, "rotated", rotated)
			}
		}
	}

	// **1 手では決まらなかった。** ここから先は「何手進んだのか」を探す仕事
	// （CM を挟んで飛んだとき）。⚠️ **時間がかかるのはこちらだけ。**
	ctx, cancel := context.WithTimeout(context.Background(), followTimeout)
	defer cancel()
	// ⚠️ **手や頭が被った 1 枚では、深く繋ぐのは厳密一致だけにする**（2026-10-07）。見えないマスの周りは
	// 読みが崩れていて、安いマスを見逃せる修復では偽の手順が予算に収まる（手が覆った 1 枚から
	// ▲1六香 △2六桂 ▲同飛 を繋いだ）。1 手なら `Rank` が拾い、手がどいた次の 1 枚で入る。
	copt := opt
	if unseen.Count() > 0 {
		copt.Tolerance = 0
	}
	// ⚠️ **足し済みの手があれば、比べる相手の局面から説明する**（2026-10-11。`followbase.go`）。足し済みの手で始まる
	// 答えなら、その残りが先端から足す手。途中で分かれる答えは差し替えの候補として `followRewindProbe` に回し、
	// ここでは今までどおり先端から探した答えを返す（差し替えを関門にかけるときの比べる相手になる）。
	// ⚠️ **手や頭が被った 1 枚・費用表の無い 1 枚では使わない**（差し替えを試さない 1 枚。今までどおり先端から）。
	var r position.ConnectResult
	fromBase := false
	if bpos, since, line, bok := f.followBaseFrom(); bok && fromImage && unseen.Count() == 0 {
		ans, err := followExplainFromBase(ctx, bpos, since, line, board, copt)
		if err != nil {
			return FollowProbe{}, err
		}
		out.base = &ans
		if decided != nil {
			decided.base = &ans
		}
		r, fromBase = ans.tipResult()
		log.Follow.Info("比べる相手の局面から説明しました",
			"tip", tipID, "足し済み", len(since), "stop", ans.r.Stop.String(), "depth", ans.r.Depth,
			"candidates", len(ans.r.Solutions), "続き", len(ans.rests), "差し替え", ans.rewind != nil,
			"nodes", ans.r.Nodes, "cost", ans.r.Cost)
	}
	if !fromBase {
		var err error
		if r, err = position.Connect(ctx, from, board, copt); err != nil {
			return FollowProbe{}, err
		}
	}
	// scattered は**答えが複数あり、行き着く局面が揃わない**か（`followSameEnd`）。
	scattered := r.Stop == position.StopFound && !r.Unique && !r.More && !followSameEnd(from, r.Solutions)
	log.Follow.Info("本譜の先に繋げるか下見しました",
		"tip", tipID, "stop", r.Stop.String(), "depth", r.Depth,
		"candidates", len(r.Solutions), "nodes", r.Nodes,
		"cost", r.Cost, "fixed", len(r.Fixed), "rotated", rotated, "fromBase", fromBase)

	// ⚠️ **1 手で決まっていたなら、それより深く繋がったときだけ乗り換える**（`decided`。並べきれないときは乗り換えない）。
	if decided != nil && (r.Stop != position.StopFound || r.More || scattered || r.Depth <= decided.Depth) {
		return *decided, nil
	}
	out.Depth = r.Depth
	// ⚠️ **駒が来たので探しに来ただけなら、足せる答えが出なければ元の「変わっていない」に戻すこと**
	// （`followArrived`）。読みの揺れで来たように見えただけの 1 枚を「繋がらない」にすると、
	// 「見失っています」に数えられる。⚠️ **「何手か進んだが順番が多すぎる」（`More`）も同じ** ——
	// 盤が上下逆に映っていると、片側が行って戻る手を挟んで説明が付いてしまい、これになる。
	// そのときは `Unexplained` を立てる（「盤が上下逆」を疑う合図。`looksFlipped`）。
	// ⚠️ **ただし打った駒の種類だけで分かれたなら、変わっていないことにしない**（2026-12-10。`followDropOnly`）。何かが打たれたことは
	// 決まっていて、種類を決めるのは打った駒の扱い（見た目で比べる・人に聞く）の仕事。打ってすぐ取られた駒（▲1五歩打 △同香）は
	// 盤に残らず、種類だけで分かれた答えになる。「変わっていない」に倒すと、待つあいだに次の手が指され、先端から浅い別の手順
	// （▲1八歩打 △1五香）で説明されて手番がずれた（朝日杯の中継の録画）。
	if arrived && (r.Stop != position.StopFound || r.More || (scattered && followDropSplitOf(r.Solutions) == nil)) {
		out.Kind, out.Reason, out.Unexplained = FollowSame, "盤面は変わっていません", true
		out.Depth = 0
		return out, nil
	}
	switch r.Stop {
	case position.StopSame:
		out.Kind, out.Reason = FollowSame, "盤面は変わっていません"
		return out, nil
	case position.StopBudget, position.StopTooFar, position.StopUnreachable:
		// ⚠️ **ここで行き止まりにしないこと**（2026-09-15 に実機で踏んだ）。
		// 打ち切り（`StopBudget`）でも**先に並べた候補は残っている**ので、それを出す。
		// **黙って無反応になるのが一番たちが悪い。**
		return f.fallbackFollow(ranked, r, rootSfen, main, fromImage, out), nil
	}

	// ⚠️ **並べきれないなら選ばせない。** 候補として出せない以上、決めようが無い。
	if r.More {
		out.Kind, out.More = FollowUnreachable, true
		out.Reason = fmt.Sprintf("%d手ぶん進んだようですが、順番の候補が多すぎて決められません", r.Depth)
		return out, nil
	}
	for _, moves := range r.Solutions {
		out.Candidates = append(out.Candidates, FollowChoice{
			Moves: moves,
			Text:  followText(rootSfen, main, moves),
		})
	}
	if r.Unique {
		out.Kind, out.Fixed = FollowUnique, followFixes(r.Fixed)
		return out, nil
	}
	out.Kind = FollowChoices
	out.Reason = fmt.Sprintf("%d手ぶん進んだようですが、順番が決められません", r.Depth)
	if scattered {
		out.Guess, out.Unsettled = true, true
		out.Reason = "どの手が指されたか決められません（認識が曖昧か、2 手以上進んでいます）"
	}
	return out, nil
}

// followSameEnd は `Connect` の答えが**どれも同じ局面に行き着くか**を返す（2026-10-07）。
//
// 厳密一致の答えは全部が撮った盤に行き着くので「順番だけが違う」で済むが、⚠️ **修復の答えは
// 見逃したマスが答えごとに違い、行き着く局面も別々になる**（手が覆った 1 枚で、▲6六歩 など
// 1 手の答えが 3 つ並んだ）。それを「行き先が決まっている」として追従が足すと、空想の手が入る。
// ⚠️ **組めない手順があれば揃っていない側に倒す**。
func followSameEnd(from *position.Position, sols [][]string) bool {
	end := ""
	for i, moves := range sols {
		p := from.Clone()
		for _, mv := range moves {
			if err := p.ApplyMove(mv); err != nil {
				return false
			}
		}
		// 手数は手順の長さで揃うので、比べるのは盤・手番・駒台。
		got := followEndKey(p)
		if got == "" {
			return false
		}
		if i == 0 {
			end = got
		} else if got != end {
			return false
		}
	}
	return true
}

// followKindOnly は「何も指していない」との食い違いが**駒の種類だけ**か（駒の有無と先後は全部合っている）。
//
// 速い経路の比べる相手にしてよいかの判断（`FollowAuto.AtFrame`）。⚠️ **駒の有無の食い違いがあれば偽** ——
// 「元のマスは空いたのに行き先の駒が読めていない」1 枚（まだ足していない手の名残）を相手にすると、
// その手のマスの変化が二度と見えなくなる。
func followKindOnly(fixed []position.Fix) bool {
	for _, f := range fixed {
		if f.Was.IsEmpty() || f.Now.IsEmpty() || f.Was.Black() != f.Now.Black() {
			return false
		}
	}
	return true
}

// followArrivedMinCost は「駒が来た」と言い切る、そのマスの読みの確かさ（費用表の値）の下限。
//
// 駒のマスは推論の確信度、空きのマスは被覆率から作った確かさ（`recognize.CellConfidence`。2026-10-11 から。それまでは
// 空きは一律で下限の 0.15）。
// ⚠️ **当て推量**（2026-10-06）。下げすぎると、中継の読みの揺れのたびに深い探索
// （`Connect`。打ち切りは `followTimeout`）を回すことになる。
const followArrivedMinCost = 0.5

// followArrived は「何も指していない」との食い違いに、**指された跡**があるかを返す（2026-10-06）。
//
// 跡と見なすのは 2 通り。どちらも**読みの確かなマスだけ**（`followArrivedMinCost`）:
//
//   - **駒が来た**: 読んだ盤では駒があるのに、今の局面では空きか相手の駒
//     （`position.backed` と同じく先後まで）。▲2四歩 △同歩 を 1 枚で撮ると、2四 に後手の歩が来る
//   - **同じ側の別の駒に入れ替わり、しかも空いたマスがある**: ▲2四歩 のあと △同歩 ▲同飛 を
//     1 枚で撮ると、2四 は先手の歩が先手の飛車になっただけで、残りは 2三・2八 が空いたことだけ。
//     ⚠️ **種類の変化だけでは数えない**（中継は種類を外しやすい。銀を香と読む）。
//     指された手があるなら、どこかの駒は元のマスを空けている
//
// ⚠️ **空いただけは数えない**（空きは手や影で簡単に作られる）。
// 費用表が無いときは厳密一致の側なので、ここには来ない。
func followArrived(fixed []position.Fix, cost *position.CellCost) bool {
	if cost == nil {
		return false
	}
	vacated, swapped := false, false
	for _, f := range fixed {
		// 判定は `followJudge`（読んだ駒 f.Was と、今の局面のマス f.Now。弱い駒の読みは何も言わない）。
		v := followJudge(f.Now, followObsCell(f.Was, cost[f.Rank][f.File]))
		switch {
		case f.Was.IsEmpty():
			if v.presence == followDisagree {
				vacated = true
			}
		case v.presence == followDisagree || v.side == followDisagree:
			return true
		case v.kind == followDisagree:
			swapped = true
		}
	}
	return swapped && vacated
}
