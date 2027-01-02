package app

// 「撮った盤面を、今の本譜の先に繋ぐ」（Phase 6。2026-09-14）。
//
// 中継を追っていると、認識で分かるのは**盤面だけ**。
// そこから手順を割り出すのは `position.Connect` の仕事で、ここはその口。
//
// ⚠️ **`Adopt`（この局面を解析する）とは別物。** あちらは**根ごと入れ替える**
// （前の手順も評価値も捨てる）。こちらは**本譜の先へ足す**ので、
// **ユーザーの検討枝も評価値も残る**。
//
// ⚠️ **2 段になっているのは、順番が決められないことがあるから。**
// `followProbe` は木を 1 手も触らずに候補だけ返し、`followApply` で初めて据える。
// **自動で 1 本選ばないこと** —— 選んだ手順は「実際に現れた指し手」として棋譜に残る
// （`TODO.md`「本譜のロック」が一番避けたい壊れ方）。
//
// ⚠️ **入口は追従（`FollowAuto`）だけ。** 訂正タブから繋ぐ口は置かない（`_docs/design-follow.md`）。

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ShinteLab/core/kifu"
	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// followTimeout は経路探索に使ってよい時間。
//
// ⚠️ **追従は 1 秒ごとに回る**ので、ここが長いと**1 tick がまるごと止まる**
// （実機で 3 秒に張り付いた）。**深いところを探すのは「2 手以上飛んだとき」だけ**
// なので、**見切って候補を並べるほうが早い。**
//
// ⚠️ **上限は節点数でも掛かっている**（`position.DefaultMaxNodes`）。
// こちらは「1 節点が思ったより重かったとき」の保険。
const followTimeout = 1500 * time.Millisecond

// 繋ぎ方の種類（`FollowProbe.Kind`）。**画面の出し分けはこれ 1 つで決まる。**
const (
	// FollowSame は盤面が変わっていない（何もすることが無い）。
	FollowSame = "same"
	// FollowUnique は手順が 1 本に決まった（**そのまま据えてよい**）。
	FollowUnique = "unique"
	// FollowChoices は複数の順番があり得る（**追従は 1 本選ばない**）。
	FollowChoices = "choices"
	// FollowUnreachable は今の本譜からは繋がらない（認識の誤りか、別の対局）。
	FollowUnreachable = "unreachable"
	// FollowBudget は探し切れなかった（**到達不能とは違う**。もう一度試してよい）。
	FollowBudget = "budget"
	// FollowUnreadable は**そもそも盤として読めていない**（CM・解説の画面）。
	//
	// ⚠️ **`FollowUnreachable` と混ぜないこと。** あちらは「盤は読めているが
	// 本譜から繋がらない」で、**次にすることが違う**（直す / 撮り直す）。
	FollowUnreadable = "unreadable"
)

// FollowChoice は繋ぎ方の候補 1 本。
type FollowChoice struct {
	// Moves は手順（USI）。**`followApply` にそのまま渡す。**
	Moves []string `json:"moves"`
	// Text は日本語表記（"▲７六歩" など）。**画面に並べるのはこちら。**
	//
	// ⚠️ **フロントで組み立て直さないこと** —— 表記は `core/kifu` の仕事で、
	// "同" も "右左上引" も**そこまでの手順が分かっていないと決まらない**。
	Text []string `json:"text"`
}

// FollowFix は**認識を覆した 1 マス**（修復したときだけ出る）。
//
// ⚠️ **必ず画面に出すこと。** 黙って直すと、盤に出ている局面が「撮ったもの」なのか
// 「こちらが直したもの」なのか区別が付かなくなる。
type FollowFix struct {
	// Rank / File は盤の座標（rank 0 が一段目、file 0 が 9 筋）。
	//
	// ⚠️ **盤の上で光らせるのに要る**（`Square` は読ませる用で、位置決めには使えない）。
	Rank int `json:"rank"`
	File int `json:"file"`
	// Square は「９三」のようなマスの名前。
	Square string `json:"square"`
	// Was は認識結果（覆される前）。Now は覆した後。
	Was string `json:"was"`
	Now string `json:"now"`
}

// FollowProbe は「繋げるか」の下見。**木は 1 手も触っていない。**
type FollowProbe struct {
	// Kind は上の 5 つのどれか。
	Kind string `json:"kind"`
	// Candidates は繋ぎ方の候補（`FollowUnique` なら 1 本、`FollowChoices` なら複数）。
	Candidates []FollowChoice `json:"candidates"`
	// More は候補が多すぎて並べきれなかったか。
	//
	// ⚠️ **立ったら選ばせないこと**（選択肢として出せない ＝ 決めようが無い）。
	More bool `json:"more"`
	// Rev は下見したときの版。**据えるときの合鍵**（`followApply`）。
	//
	// ⚠️ **下見と据えるのは別の呼び出し**なので、その間に別の窓が手を指しうる。
	// 食い違ったら断る（**違う局面の先に繋がないため**）。
	Rev int `json:"rev"`
	// Depth は繋がる手数（`FollowSame` なら 0）。
	Depth int `json:"depth"`
	// Reason は繋がらなかった理由（繋がるなら空）。**そのまま画面に出す文。**
	Reason string `json:"reason"`
	// Fixed は**認識を覆したマス**（覆していなければ空）。
	//
	// ⚠️ **空でないなら、繋いだ先の盤は「撮ったもの」ではない。**
	// **画面に出すこと**（黙って直さない）。
	Fixed []FollowFix `json:"fixed"`
	// Guess は**ぴったり一致したのではなく、候補の中で一番よく合うものを選んだ**か。
	//
	// ⚠️ **画面で言い分けること。** 「本譜の 1 手先です」と
	// 「おそらく〜です」は**確かさが違う**ので、同じ言い方にしない。
	Guess bool `json:"guess"`
	// Fit は 1 位の候補が撮った盤面をどれくらい説明できているか（0〜1）。
	Fit float64 `json:"fit"`
	// Mismatch は**本譜から説明できなかったマス**（繋がらなかったときだけ）。
	//
	// ⚠️ **これを返さないと「繋がりません」としか言えない。** どこがどう違うのかが
	// 分からなければ**人は 81 マスを端から見直すことになる**。
	// `Was` が認識結果、`Now` が**本譜から辿るとそうなるはずの駒**なので、
	// **そのまま直し方の指示になる。**
	Mismatch []FollowFix `json:"mismatch"`
	// Unsettled は**行き先が決まっていない候補**を並べたか（`fallbackFollow` と、行き着く局面が
	// 揃わない `Connect` の解。`followSameEnd`）。
	//
	// ⚠️ **`FollowChoices` には 2 つの意味がある。** `Connect` の解（行き着く局面は同じで、
	// 順番だけが決まらない）と、`Rank` の 1 手の候補（**行き着く局面がそれぞれ違う**）。
	// **追従が聞かずに進んでよいのは前者だけ**（2026-10-05 に実機で踏んだ。指している手が
	// 盤を覆っている 1 枚から、差が 1 マスぶんも無い 1 位を採って空想の手を足した）。
	// 画面には出さない。
	Unsettled bool `json:"-"`
	// Unexplained は**駒が来たマスがあるのに、今の向きでは何手先まで探しても説明が付かなかった**か
	// （`followArrived` で先を探し、繋がらずに「変わっていない」へ戻したときだけ立つ。2026-10-06）。
	// ⚠️ **「盤が上下逆」を疑うのはこのときだけ**（`looksFlipped`）。画面には出さない。
	Unexplained bool `json:"-"`
	// KindOnly は「変わっていない」のとき、**食い違いが駒の種類だけ**か（駒の有無と先後は全部合っている。2026-10-07）。
	// ⚠️ **速い経路の比べる相手にしてよいかの判断にだけ使う**（`FollowAuto.AtFrame`）。画面には出さない。
	KindOnly bool `json:"-"`
	// base は**比べる相手の局面から説明した答え**（深く探す段まで来て、足し済みの手があったときだけ。2026-10-11。
	// `followExplainFromBase`）。差し替えの候補（`rewind`）を `followRewindProbe` が関門にかける。nil なら、
	// `followRewindProbe` が要るときに自分で探す。
	base *followBaseAnswer
	// ranked は**先端から 1 手の候補**（`Rank` が並べた良い順。「何も指していない」は除く。2026-10-11）。
	// ⚠️ **差し替えの比べで先端側に数えるためのもの**（`followRewindProbe`）。`Candidates` は深い探索の答えで、
	// 「変わっていません」で終わった 1 枚では空になる —— そのとき先端に 1 手足せば合う 1 枚でも、差し替えが勝っていた。
	ranked [][]string
}

// FollowApplied は据えた結果。
type FollowApplied struct {
	// State は据えたあとの解析タブの状態。**そのまま描ける。**
	State StudyState `json:"state"`
	// Added は新しく生えた手数（既にあった手を辿っただけなら 0）。
	Added int `json:"added"`
	// Note は本譜を押しのけたときの断り（押しのけていなければ空）。
	Note string `json:"note"`
}

// followApply は選んだ手順を**本譜の先**に据える。
//
// ⚠️ **据え方は `Graft` 1 か所**（URL の取り直しと同じ意味論）。**消さずに据える**ので、
// ユーザーの検討枝も評価値もそのまま残る。
//
// ⚠️ **`evals` を触らないこと。** `reset` も `dropAfter` も世代を進めるので、
// **走っている解析の途中経過が捨てられる**（中継を追うたびにそれが起きる）。
//
// goTo は**繋いだ先へ移るか**。⚠️ **先端を見ていたときだけ真にすること** ——
// 戻って読んでいる最中は**見ている場所を勝手に動かさない**
// （`mergeReloadLocked` と同じ約束）。
//
// ⚠️ **公開しないこと**（2026-10-07 に外した）。公開するとフロントの API になり、
// 下見を通さない手順を本譜へ足せる口が残る。
func (f *follower) followApply(moves []string, rev int, goTo bool) (a FollowApplied, err error) {
	return f.followGraft(moves, rev, goTo, true)
}

// followGraft は `followApply` の本体。guess が偽なら推測の印を付けない（人が選んだ手。`FollowChoose`）。
func (f *follower) followGraft(moves []string, rev int, goTo, guess bool) (a FollowApplied, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO）。
	defer func() { f.host.publish(a.State, err) }()
	if len(moves) == 0 {
		return FollowApplied{}, fmt.Errorf("繋ぐ手順がありません")
	}

	f.smu.Lock()
	defer f.smu.Unlock()
	if f.tree() == nil {
		return FollowApplied{}, fmt.Errorf("解析タブにまだ局面がありません")
	}
	// ⚠️ **下見のあいだに局面が変わっていたら断る。** 別の窓が手を指したかもしれず、
	// そのまま据えると**違う局面の先に繋がる**。
	if rev != f.host.hostRev() {
		return FollowApplied{}, fmt.Errorf("局面が変わりました。もう一度お試しください")
	}

	line := append(f.tree().MainLine(), moves...)
	var g position.GraftResult
	if guess {
		g = f.host.hostGraft(line, len(moves))
	} else {
		g = f.host.hostGraft(line, 0)
	}
	if g.Note != "" && g.Added == 0 {
		return FollowApplied{}, fmt.Errorf("%s", g.Note)
	}
	if goTo {
		// **先端を見ていたので付いていく。**
		f.host.hostGoTip()
	}
	a = FollowApplied{State: f.host.changed(), Added: g.Added, Note: reloadNote(g)}
	log.Follow.Info("撮った盤面を本譜の先に繋ぎました",
		"moves", len(moves), "added", g.Added, "movedAt", g.MovedAt, "goTo", goTo)
	return a, nil
}

// followText は候補の手順を日本語表記にする。
//
// ⚠️ **根から本譜を辿り直してから変換すること。** "同" は直前の手の移動先で決まるし、
// "右左上引" もそこまでの盤が要る。**候補ごとに作り直す**（`Notation` は進むので
// 使い回せない）。**読めなかったら USI のまま出す**（表記が出ないだけ。設計原則3）。
func followText(rootSfen string, main, moves []string) []string {
	out := make([]string, 0, len(moves))
	nt, err := kifu.NewNotation(rootSfen)
	if err != nil {
		nt = nil
	}
	if nt != nil {
		for _, mv := range main {
			if _, err := nt.Next(mv); err != nil {
				nt = nil
				break
			}
		}
	}
	for _, mv := range moves {
		text := mv
		if nt != nil {
			if t, err := nt.Next(mv); err == nil && t.Text != "" {
				text = t.Text
			} else if err != nil {
				nt = nil
			}
		}
		out = append(out, text)
	}
	return out
}

// unreachableReason は「繋がらない」を**どこが説明できないか**まで含めて言う。
//
// ⚠️ **「繋がりません」だけで済ませないこと。** それでは人はどこを直せばよいか
// 分からず、**81 マスを端から見直すことになる**（実機でそうなった）。
func unreachableReason(miss []FollowFix, depth int) string {
	if len(miss) == 0 {
		return "今の本譜からは繋がりません（認識の誤りか、別の対局かもしれません）"
	}
	// **多いときは全部並べない**（読めなくなるので、頭の 3 つと件数）。
	const show = 3
	parts := make([]string, 0, show)
	for i, m := range miss {
		if i == show {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %s→%s", m.Square, m.Was, m.Now))
	}
	more := ""
	if len(miss) > show {
		more = fmt.Sprintf(" ほか%dマス", len(miss)-show)
	}
	at := "本譜の先端"
	if depth > 0 {
		at = fmt.Sprintf("本譜の%d手先", depth)
	}
	return fmt.Sprintf("今の本譜からは繋がりません。%sと%dマス食い違っています（%s%s）。"+
		"「→」の右が本譜から辿ったときの駒です",
		at, len(miss), strings.Join(parts, "、"), more)
}

// followFixes は覆したマスを画面に出せる形にする。
//
// ⚠️ **マスの名前を作っているだけで、棋譜の表記ではない**（指し手の表記は
// `core/kifu` の仕事。**そちらをここに書き写さないこと**）。
func followFixes(in []position.Fix) []FollowFix {
	out := make([]FollowFix, 0, len(in))
	for _, f := range in {
		out = append(out, FollowFix{
			Rank:   f.Rank,
			File:   f.File,
			Square: squareText(f.Rank, f.File),
			Was:    f.Was.Name(),
			Now:    f.Now.Name(),
		})
	}
	return out
}

// squareText は盤の座標を「９三」にする（file 0 が 9 筋、rank 0 が一段目）。
func squareText(rank, file int) string {
	files := [...]string{"９", "８", "７", "６", "５", "４", "３", "２", "１"}
	ranks := [...]string{"一", "二", "三", "四", "五", "六", "七", "八", "九"}
	if rank < 0 || rank > 8 || file < 0 || file > 8 {
		return "?"
	}
	return files[file] + ranks[rank]
}

// fallbackFollow は `Connect` が決められなかったときの出口。
//
// ⚠️ **黙って無反応にしないこと**（2026-09-15 に実機で踏んだ）。打ち切りでも
// **先に並べた候補は残っている**ので、それを出す。「何も起きない」が一番たちが悪い。
func (f *follower) fallbackFollow(ranked position.RankResult, r position.ConnectResult,
	rootSfen string, main []string, fromImage bool, out FollowProbe) FollowProbe {
	// 人が並べた盤（手合割・詰将棋）は推測しない。食い違いだけ出す。
	if !fromImage || len(ranked.Candidates) == 0 {
		out.Kind = FollowUnreachable
		out.Mismatch = followFixes(r.Near)
		out.Reason = unreachableReason(out.Mismatch, r.NearDepth)
		return out
	}
	out.Guess, out.Unsettled = true, true
	out.Mismatch = followFixes(ranked.Candidates[0].Fixed)
	for _, c := range ranked.Candidates {
		if len(c.Moves) == 0 {
			continue // 「何もしない」は繋ぐ選択肢ではない
		}
		out.Candidates = append(out.Candidates, FollowChoice{
			Moves: c.Moves,
			Text:  followText(rootSfen, main, c.Moves),
		})
	}
	if len(out.Candidates) == 0 {
		out.Kind = FollowUnreachable
		out.Reason = "今の本譜からは繋がりません"
		return out
	}
	out.Kind = FollowChoices
	out.Reason = "どの手が指されたか決められません（認識が曖昧か、2 手以上進んでいます）"
	return out
}

// FollowAuto は**下見して、繋がるなら人に聞かずに繋ぐ**（中継の追従。2026-09-15）。
//
// ⚠️ **ここが「録画」の 1 手ぶん。** 訂正タブを挟むかどうかを**こちらが決めない**
// のが要点で、**おかしくてもとにかく進む**（判断するのは人で、そのために
// 戻れるようにしてある）。
//
// ⚠️ **進めないのは「情報が無いとき」だけ。** 盤が映っていない（CM・解説）・
// 盤面が変わっていない・どの手か決められない —— どれも**正しさの判断ではなく、
// 足せる手が無いという事実**。⚠️ **ここに「怪しいから止める」を足さないこと。**
//
// ⚠️ **見ている場所は「先端を見ていたときだけ」動かす。** 戻って検討している
// 最中に飛ばされると、**中継が進むたびに読んでいた枝から引き剥がされる**。
//
// ⚠️ **1 枚から取れるだけ取ること**（2026-09-15 に実機で踏んだ）。その日は**認識 1 枚に
// 2.1 秒かかり**、**1 周 1 手では 3 秒に 1 手しか進めなかった** ——
// ゲーム画面はそれより速く進むので、**遅れが一方的に開いて 4 手を超えた時点で
// 永久に復帰できなくなった**（実機で 4 手目以降 90 手まで無反応）。
//
// **撮った 1 枚には「何手ぶんも先」が写っている。** それを 1 手だけ取り出して
// 残りを捨て、また撮り直して読むのは無駄でしかない。
// ⚠️ **1 手ごとの判断の厳しさは変えていない** —— 同じ `followProbe` を
// 同じ盤に対して繰り返すだけで、**決められなくなった時点で止まる**。
//
// ⚠️ **1 枚だけでは足さない**（2026-10-05。`followPending`）。足せる手が見つかったら
// 控えておき、**次の 1 枚が同じ答えを出したとき**（`FollowAuto`）か、**次の 1 枚が
// 変わっていなかったとき**（`FollowConfirm`）に初めて足す。次の 1 枚が**先へ進んでいたら、
// 2 枚で揃った頭の手だけ足して残りを控え直す**（2026-10-06。`followConfirmed`）。
//
// cellHidden は**手や頭が被って見えないマス**（suteme の `CellDebug.Hidden`。81 個・行優先。2026-10-06）。
// 見えないマスは根拠にも減点にもせず、行き先が見えない手は足さずに待つ（`position.CellMask`）。
// ⚠️ **無くても動くこと**（nil・数が合わない → 全部見えていることにする。今までどおり）。
//
// promo は**成・不成の見た目の証拠**（2026-10-07。`PromoEvidence`）。nil で呼ばれ、足そうとしている手に
// 成りも不成も指せる手があれば、何も動かさずに `Compare` を返す（中継セッションが `followcam.Camera.ComparePieces` で
// 測って、同じ盤と証拠でもう一度呼ぶ）。⚠️ **nil でない（空でも）ときは、もう頼まない**（今までどおり決める）。
func (f *follower) FollowAuto(boardSFEN string, cellConfidence []float64, cellHidden []bool, promo []PromoEvidence) (FollowAuto, error) {
	// ⚠️ **訂正タブを通さないこと**（2026-09-15 に実機で踏んだ）。
	// 以前は呼び出し側が毎周 `PositionService.Load` を呼んでいたので、
	// **人が訂正タブで作業していると 1 秒ごとに中継の盤で上書きされた**
	// （学習データを登録しようとして消えた）。**訂正タブは人の作業場。**
	board, cost, unseen, rotated, e := f.src.followFrame(boardSFEN, cellConfidence, cellHidden)
	if e != nil {
		return FollowAuto{}, e
	}
	// ⚠️ **成・不成の見た目の証拠は、下見の前に盤へ書き込むこと**（2026-10-07。`followApplyPromo`）。
	// 下見・控え・確かめが同じ盤を見るので、2 枚目でも同じ答えになる。
	f.followApplyPromo(board, cost, promo, rotated)
	f.smu.Lock()
	f.lastFrame = board
	f.smu.Unlock()
	// ⚠️ **修復してよいのは費用表があるときだけ**。
	// 確信度が無ければ**どのマスを覆してよいかの根拠が無い**ので、厳密一致に倒す。
	p, e := f.followProbe(board, cost, unseen, cost != nil, rotated)
	if e != nil {
		return FollowAuto{}, e
	}
	// ⚠️ **打った駒を人に聞いているあいだは、聞いている候補の先から説明が付く限り先端から足さない**（2026-12-10。`followHoldDrop`）。
	// 先端からは、盤が同じで手番だけ違う浅い別の手順で説明が付いてしまう（▲1五歩打 △同香 ▲1八歩打 と ▲1八歩打 △1五香）。
	if a, done := f.followHoldDrop(p, board, cost, unseen); done {
		return a, nil
	}
	moves, ok := followAddable(p)
	if ok && promo == nil {
		// ⚠️ **成りも不成も指せる手があれば、決める前に見た目を比べてもらう**（2026-10-07）。
		// 成駒は学習データに入らないのが普通で、龍を「飛」と読み違えるので、読んだ盤だけで決めると
		// 不成になる（ゲーム画面で ▲2三飛成 を 2f2c、△8七飛成 を 8f8g と記録した）。
		// ⚠️ **ここでは何も動かさない**（控えも足しもしない）。証拠を添えてもう一度呼ばれてから決める。
		// 証拠が空（測れなかった）でも nil でなければ、もう頼まずに今までどおり決める。
		if base, since, _, bok := f.followFromBase(); bok {
			if pairs := followPromoPairs(base, since, moves, rotated); len(pairs) > 0 {
				log.Follow.Info("成りも不成も指せる手があるので、見た目を比べます", "moves", moves, "組", len(pairs))
				return FollowAuto{Kind: FollowChoices, Reason: "成・不成を見た目で確かめます", Compare: pairs,
					Fit: p.Fit, Unseen: unseen.Count(), State: f.State()}, nil
			}
		}
	}
	if !ok && promo == nil {
		// ⚠️ **成る手と成らない手だけで分かれて決まらないときも、見た目を比べてもらう**（2026-10-08。`followPromoOnly`）。
		// ゲーム画面の ▲6四銀成 で、行き先を成銀とも銀とも読めず 2 通りのまま、4 秒ごとに 81 マスを読み直して 110 秒かかった。
		if pm := followPromoOnly(p); pm != nil {
			if base, since, _, bok := f.followFromBase(); bok {
				if pairs := followPromoPairs(base, since, pm, rotated); len(pairs) > 0 {
					log.Follow.Info("成りと不成で分かれたので、見た目を比べます", "moves", pm, "組", len(pairs))
					return FollowAuto{Kind: FollowChoices, Reason: "成・不成を見た目で確かめます", Compare: pairs,
						Fit: p.Fit, Unseen: unseen.Count(), State: f.State()}, nil
				}
			}
		}
	}
	// ⚠️ **打つ駒の種類だけで分かれたら、盤上の駒と見た目を比べ、それでも決まらなければ人に聞く**（2026-10-09。
	// `followDropLooks`）。決まらないまま 1 本選ばない —— 打った駒の誤りはその駒が動くまで盤に表れない。
	if !ok {
		a, np, done, err := f.followDropLooks(p, board, cost, unseen, promo, rotated)
		if done || err != nil {
			return a, err
		}
		if np != nil {
			p = *np
			moves, ok = followAddable(p)
		}
	}
	// ⚠️ **推測で足した末尾の手を差し替えるかを先に見る**（2026-10-08。`followRewindCheck`）。
	// 先端がずれたままでは、ここから先の 1 枚はどれも繋がらない。
	if a, done, err := f.followRewindCheck(board, cost, unseen, p); done {
		return a, err
	}
	if !ok {
		// ⚠️ **控えと矛盾しない 1 枚なら、控えは捨てない**（2026-10-06 に実機で踏んだ。`pendingStillFits`）。
		if f.pendingStillFits(board, cost, unseen) {
			return FollowAuto{Kind: p.Kind, Pending: true, Reason: "確かめています",
				Fit: p.Fit, Unseen: unseen.Count(), State: f.State()}, nil
		}
		// **足せる手が無い 1 枚が来たら、控えは捨てる**（手が映った 1 枚の答えは
		// 次の 1 枚で消えるのが普通で、それがこの形）。
		f.setPending(nil)
		return f.baseIf(f.followFrom(board, cost, unseen, rotated))
	}
	k := f.takePendingPrefix(moves)
	if k == 0 {
		// ⚠️ **控えと揃わなくても、控えの先から説明が付くなら控えを採る**（2026-12-09。`followPendingExtends`）。
		// 先端からは盤の同じになる浅い別の手順で説明が付いてしまう 1 枚がある（▲2三歩成 △同飛 ▲2四歩打 と ▲2三角打 △同飛）。
		if np, n, ok := f.followPendingExtends(p, board, cost, unseen); ok {
			f.setPending(nil)
			return f.followConfirmed(np, n, board, cost, unseen, rotated)
		}
		// **初めて出た答え。** 控えて、次の 1 枚を待つ。
		f.setPending(&followPending{tip: f.mainTip(), moves: moves, board: board, cost: cost,
			unseen: unseen, rotated: rotated})
		return FollowAuto{Kind: p.Kind, Pending: true, Reason: "確かめています",
			Guess: p.Guess, Fit: p.Fit, Unseen: unseen.Count(), State: f.State()}, nil
	}
	if k == len(moves) {
		// **2 枚続けて同じ答え**（控えのほうが長ければ、その先は 2 枚目で消えた）。
		// ここから先は今までどおり（1 枚から取れるだけ取る）。
		return f.baseIf(f.followFrom(board, cost, unseen, rotated))
	}
	// **2 枚目のほうが先へ進んでいる**（2026-10-06）。2 枚で揃った頭の k 手だけ足し、
	// 残りは控え直して次の 1 枚で確かめる。
	return f.followConfirmed(p, k, board, cost, unseen, rotated)
}

// followConfirmed は**2 枚で揃った頭の k 手だけ**足し、残りを控え直す（2026-10-06）。
//
// **実機の症状**: 5 秒おきの指し手が 2〜3 手続くと見失った。同じ答えを 2 枚に求めると、
// **読み始めから次の 1 枚まで（約 2.75 秒）盤が止まっている**必要があり、そのあいだに
// 次の手（指す手が盤に入るのも含む）が来ると、2 枚目は「1 手先まで進んだ答え」になって
// 控え直しになる。速い手が続くと 1 手も足せないまま遅れが `Connect` の 4 手を超えた。
//
// ⚠️ **足すのは 2 枚が揃って言っている手だけ**（1 枚だけの読み違いを足さない、は崩さない）。
// 2 枚目にしか無い手は控え直すので、それも次の 1 枚で確かめてから入る。
func (f *follower) followConfirmed(p FollowProbe, k int, board *position.Board, cost *position.CellCost, unseen *position.CellMask, rotated bool) (FollowAuto, error) {
	f.smu.Lock()
	atTip := f.tree() != nil && f.tree().CurrentID() == mainTipID(f.tree())
	f.smu.Unlock()

	top := p.Candidates[0]
	applied, err := f.followApply(top.Moves[:k], p.Rev, atTip)
	if err != nil {
		return FollowAuto{}, err
	}
	// 続きが無ければ（控えの先がこの 1 枚そのもの。`followPendingExtends`）控え直さない。
	rest := len(top.Moves) > k
	if rest {
		f.setPending(&followPending{tip: f.mainTip(), moves: slices.Clone(top.Moves[k:]), board: board,
			cost: cost, unseen: unseen, rotated: rotated})
	}
	a := FollowAuto{Kind: p.Kind, Applied: true, Pending: rest, Reason: "確かめています",
		Moves: slices.Clone(top.Moves[:k]), Added: applied.Added,
		// ⚠️ **順番が決まらずに選んだ手は推測**（`followFrom` と同じ判断）。
		Guess: p.Guess || p.Kind == FollowChoices,
		Fit:   p.Fit, Fixed: p.Fixed, Mismatch: p.Mismatch, Unseen: unseen.Count(),
		Note: applied.Note, State: applied.State}
	if len(top.Text) >= k {
		a.Text = slices.Clone(top.Text[:k])
	}
	log.Follow.Info("2 枚で揃った手だけ足し、残りを確かめます", "added", a.Moves, "pending", top.Moves[k:])
	return a, nil
}

// FollowConfirm は**控えた答えを、撮り直した 1 枚が変わっていなかったことで確かめて**足す（2026-10-05）。
//
// 呼ぶのは中継セッション（`app` の `followsession.go`）で、`CaptureQuiet` が「変わっていない」（`unchanged`）を返したとき。
// ⚠️ **ふるいの「変わっていない」は、控えた 1 枚から何も変わっていないこと**（間に
// 変化があれば、静止したところで読み直しになる）なので、**同じ画像を読み直したのと同じ**
// （認識は同じ画像に同じ答えを返す）。読み直さないぶん、確かめは 1 周（約 0.25 秒）で済む。
//
// 控えが無ければ何もしない（`FollowSame`）。⚠️ **本譜の先端が控えたときから動いていたら捨てる**
// （手で指した・戻したなど。違う局面の先に繋がないため）。
func (f *follower) FollowConfirm() (FollowAuto, error) {
	// **控えた差し替え**（`followRewindCheck`）なら、そちらを据える（2 枚目で確かめた）。
	if rw := f.takeRewind(); rw != nil {
		return f.followRewindApply(rw)
	}
	f.smu.Lock()
	pend := f.pending
	f.pending = nil
	f.smu.Unlock()
	if pend == nil || pend.tip != f.mainTip() {
		return FollowAuto{Kind: FollowSame, Reason: "盤面は変わっていません", State: f.State()}, nil
	}
	if pend.board == nil {
		// **速い経路で控えた手**（`FollowCells`）。読んだ盤は無いので、手順をそのまま足す。
		return f.fastApply(pend.moves, true, "速い経路（次の 1 枚が変わらず確かめた）", pend.why)
	}
	return f.baseIf(f.followFrom(pend.board, pend.cost, pend.unseen, pend.rotated))
}

// FollowAuto は 1 手ぶんの追従の結果。
type FollowAuto struct {
	// Applied は手を足したか（**偽でも失敗ではない** —— 足せる手が無かっただけ）。
	Applied bool `json:"applied"`
	// Moves / Text は足した手（USI と日本語表記）。
	Moves []string `json:"moves"`
	Text  []string `json:"text"`
	// Added は新しく生えた手数。
	Added int `json:"added"`
	// Kind は下見の結果（`FollowUnique` 以外なら足していない）。
	Kind string `json:"kind"`
	// Guess は推測で選んだか。⚠️ **手順にも印が付く**（`Node.Guess`）。
	Guess bool `json:"guess"`
	// Fit は盤面の一致度（0〜1）。
	Fit float64 `json:"fit"`
	// Fixed は認識を覆したマス。Mismatch は説明できなかったマス。
	Fixed    []FollowFix `json:"fixed"`
	Mismatch []FollowFix `json:"mismatch"`
	// Reason は足せなかった理由（足したなら空）。
	Reason string `json:"reason"`
	// Note は本譜を押しのけたときの断り。
	Note string `json:"note"`
	// Rewound は**推測で足した末尾の手を差し替えた**か（2026-10-08。`followRewindApply`）。真なら Note に
	// 何を何に差し替えたかが入る（中継セッションは帯に出す）。Moves / Text は新しく本譜に入った手（取り消しだけなら空）。
	Rewound bool `json:"rewound"`
	// State は結果の解析タブの状態。**そのまま描ける。**
	State StudyState `json:"state"`
	// Flipped は**盤が上下逆に映っている疑い**（2026-09-15）。
	//
	// ⚠️ **これが立っても勝手に回さない。** 画面に出して人に決めてもらう
	// （知らせの「目線を変えて追い直す」。`RefollowFlipped`）。**盤の向きは局面の解釈そのもの**なので、
	// 黙って変えると何が起きたのか分からなくなる。
	Flipped bool `json:"flipped"`
	// FlipMove は「逆向きなら繋がる」と判断した根拠の手（日本語表記）。
	//
	// ⚠️ **根拠を出すこと** —— 「目線が逆かも」とだけ言われても確かめようが無い。
	FlipMove string `json:"flipMove"`
	// Pending は**足せる手を見つけたが、まだ足していない**か（2026-10-05。`followPending`）。
	// 次の 1 枚で確かめる。⚠️ **見送り（繋がらない）として数えないこと**。
	Pending bool `json:"pending"`
	// Unseen は**この 1 枚で見えなかったマスの数**（手や頭が被った。2026-10-06）。
	//
	// 足せなかった周の理由を言い分けるのに使う（「変わっていません」と「何かが被っている」は
	// 次にすることが同じ —— 待つ —— でも、**出す言葉は違う**）。⚠️ **足したかどうかの
	// 判断には使わないこと**（それは `position` がマスごとにやっている）。
	Unseen int `json:"unseen"`
	// AtFrame は**本譜の先端が、この 1 枚とぴったり合っているか**（2026-10-07）。
	// 真なら、この 1 枚を**速い経路の比べる相手**にしてよい（中継セッションが `followcam.Camera.SetCellBase` を呼ぶ）。
	// ⚠️ **ぴったり（一致度 1）のときだけ立てること。** 行き先の駒が読めていないだけの 1 枚
	// （一致度 0.9965）を比べる相手にすると、その手のマスの変化が二度と見えなくなる。
	AtFrame bool `json:"atFrame"`
	// ReadCells は**速い経路で、読めば決まる・確かめられるマス**（撮った画像の向きの番号。2026-10-07）。
	// 手が分かれたときの違いの出るマスと、決まった手順の行き先（指した側の駒が来たかを確かめる）。
	// 空でなければ中継セッションは `followcam.Camera.ReadCells` で読み、結果を添えて `FollowCells` をもう一度呼ぶ。
	ReadCells []int `json:"readCells"`
	// Compare は**成・不成を見た目で確かめたい手の、動く前と動いた先のマス**（撮った画像の向き。2026-10-07。
	// `followPromoPairs`）。空でなければ中継セッションは `followcam.Camera.ComparePieces` で測り、結果を
	// `PromoEvidence` にして同じ 1 枚でもう一度呼ぶ（`FollowAuto` / `FollowCells`）。⚠️ **これを返した周は
	// 局面も控えも 1 つも動かしていない**（もう一度呼ばれて初めて決める）。
	Compare []followcam.CellPair `json:"compare"`
	// NoMoves は**速い経路で、変わったマスを説明できる手順が 1 つも無かった**か（2026-10-08）。
	// ゲーム画面で駒を掴むと、その駒が浮いて行き先が光り、考えているあいだ同じ組が続く。そこで 81 マスを
	// 読むと 1 周が 1〜5 秒塞がり、そのあいだに指した手と相手の応手がまとめて遅れた（1 組 10 秒前後）。
	// 真なら中継セッションはすぐ 81 マスを読まず、`followcam.Camera.CellsUnclear` で組が変わるのを待たせる
	// （ふるいが待つ上限で読む）。⚠️ **成・不成や打った駒で決まらなかった周には立てない**（手はある。すぐ読む）。
	NoMoves bool `json:"noMoves"`
	// LooksOnly は**速い経路で、変わったのは空きのマスだけで、駒は動いていない**か（2026-10-08。`followGlowOnly`）。
	// 駒台の駒をつまんで、打てるマスが光っている 1 枚。真なら中継セッションは 81 マスを読まず、`followcam.Camera.CellsUnmoved` で
	// その組を覚えさせる（ふるいは同じ組を「変わっていない」に数え、保険の 1 枚は残る）。
	LooksOnly bool `json:"looksOnly"`
	// DropChoices は**打った駒の種類が決まらず、人に聞く候補**（2026-10-09。`offerDrop`）。空でなければ中継セッションは枠の下の帯に
	// 並べ、選ばれたら `StudyService.FollowChoose` に `Moves` を渡す。
	DropChoices []FollowChoice `json:"dropChoices,omitempty"`
}
