package app

// 中継を追う速い経路（`FollowCells`。変わったマスと合法手の突き合わせ）と、比べる相手（`followBase`）まわり。
// 2026-12-06 に followstudy.go から分けた。

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
	"github.com/ShinteLab/ikkyoku/recognize"
)

// followCellsDepth は速い経路で**新しく**探す手数の上限。
// 2 では足りなかった（2026-10-07。▲3三角成 △同金 ▲7七銀 が 1 枚に写った）。動かしてよいマスで枝を刈るので 3 でも軽い。
const followCellsDepth = 3

// followCellsBehind は、比べる相手の局面より本譜の先端が何手先まで進んでいても速い経路を使うか。
// これより先へ進んでいたら 81 マスを読む（探す手数が増えて遅くなる・合わない見込みが高い）。
const followCellsBehind = 2

// followBase は**速い経路の比べる相手の 1 枚が、どの局面だったか**（2026-10-07）。
//
// 比べる相手（`followcam.Camera` の `cellBase`）を入れたときの、根と本譜の手順を覚える。
// ⚠️ **本譜の先端は比べる相手より先へ進むことがある**（81 マスの読みで手を足したとき）。そのとき
// 変わったマスは「比べる相手 → 今の 1 枚」の分なので、**比べる相手の局面から突き合わせる**。
type followBase struct {
	root string
	line []string
}

// markBase は**今の本譜の先端を、比べる相手の局面として覚える**（`AtFrame` を返すときに呼ぶ）。
func (f *follower) markBase() {
	f.smu.Lock()
	defer f.smu.Unlock()
	if f.tree() == nil {
		f.base = nil
		return
	}
	f.base = &followBase{root: rootSFEN(f.tree()), line: slices.Clone(f.tree().MainLine())}
}

// baseIf は a が `AtFrame` なら比べる相手の局面を覚えて、a をそのまま返す。
func (f *follower) baseIf(a FollowAuto, err error) (FollowAuto, error) {
	if err == nil && a.AtFrame {
		f.markBase()
	}
	return a, err
}

// followFromBase は**比べる相手の局面**と、そこから本譜の先端までに足した手順、比べる相手の 1 枚の
// 色付けのマス（そこへ至った手）を返す。覚えていない・根が変わった・本譜が食い違ったなら ok は偽。
func (f *follower) followFromBase() (base *position.Position, since []string, extra *position.CellMask, ok bool) {
	f.smu.Lock()
	defer f.smu.Unlock()
	cb := f.base
	if cb == nil || f.tree() == nil || rootSFEN(f.tree()) != cb.root {
		return nil, nil, nil, false
	}
	cur := f.tree().MainLine()
	if len(cur) < len(cb.line) || !slices.Equal(cur[:len(cb.line)], cb.line) {
		return nil, nil, nil, false
	}
	base = f.tree().Root().Clone()
	for _, m := range cb.line {
		if base.ApplyMove(m) != nil {
			return nil, nil, nil, false
		}
	}
	if len(cb.line) > 0 {
		extra = usiCells(cb.line[len(cb.line)-1])
	}
	return base, slices.Clone(cur[len(cb.line):]), extra, true
}

// cellsMask は撮った画像の向きのマスの番号を、解析の向きの CellMask にする（後手目線なら回す）。
func (f *follower) cellsMask(cells []int) *position.CellMask {
	m := &position.CellMask{}
	for _, i := range cells {
		if i >= 0 && i < 81 {
			m[i/9][i%9] = true
		}
	}
	// ⚠️ **撮った向きと解析の向きを揃えること**（後手目線で採った局面は 180 度回してある）。
	if f.src.followRotated() {
		m = m.Rotate180()
	}
	return m
}

// FollowCells は**変わったマスだけで手を割り出して**追従する（速い経路。2026-10-07）。
//
// changed は**撮った画像の向き**での 81 マスの番号（行優先。`followcam.Shot.Cells`）で、比べた相手は
// 本譜の先端と合っていた 1 枚（`AtFrame` / `FrameFits`）。認識（約 0.1 秒）を回さないので、
// **指されてから手が入るまでが「止まったのを確かめる 0.25〜0.5 秒」＋数ミリ秒**になる。
//
// ⚠️ **比べる相手の局面から突き合わせること**（`followFromBase`）。81 マスの読みで手を足したあとは
// 先端のほうが先へ進んでいて、変わったマスには足し済みの手のマスも入っている（2026-10-07 に実機で
// 踏んだ。先端から突き合わせて「合う手順 0」が続いた）。足し済みの手順で始まる答えだけを採り、残りを足す。
// ⚠️ **合う手順が 1 つに決まるときだけ進む**（`position.ChangedMoves`）。成・不成、打った駒の種類、
// 手や頭が被った 1 枚など、決まらなければ何もせずに返す（`Applied` も `Pending` も `AtFrame` も偽）。
// **中継セッションはそれを見て、同じ 1 枚を 81 マスで読む**（`followcam.Camera.RecognizeQuiet` → `FollowAuto`）。
// ⚠️ **合う手順が 1 つも無いときだけは `NoMoves` を立てる**（2026-10-08）—— 中継セッションはすぐには読まず、組が変わるのを待つ。
// 残りが無ければ（今の 1 枚が先端そのもの）`AtFrame` だけを立てて返す。
// ⚠️ **1 通りに決まっても、行き先に指した側の駒が読めるまで控えも足しもしない**（2026-10-07。
// `followBackedByRead`）。read が行き先を読んでいなければ `ReadCells` に行き先を入れて返し
// （中継セッションが `followcam.Camera.ReadCells` で読んでもう一度呼ぶ）、読めて先後が違えば何もせずに返す（81 マスを読む）。
// 手が分かれたときに頼むマスは、**違いの出るマスとどの候補の行き先も合わせたもの**（中継セッションが読むのは 1 回だけ）。
// ⚠️ **成・不成で分かれたら、同じ 1 回で見た目の比べも頼む**（`Compare`。2026-10-07）。promo はその答えで、
// **読んだマスより先に使う**（`followPickByPromo`。成駒は成っていない姿に読み違えるが、見た目が変わったかは分かる）。
// 間の値や測れなかったときは、今までどおり読んだマスで選ぶ。
// ⚠️ **1 枚だけでは足さない**のは同じ（`followPending`）。次の 1 枚が変わっていなければ
// `FollowConfirm` で足す。⚠️ **比べる相手の 1 枚に至った手のマスは、見た目だけ変わってよい**（色付け）。
func (f *follower) FollowCells(changed []int, read []followcam.CellPiece, promo []PromoEvidence) (FollowAuto, error) {
	return f.followCells(changed, nil, read, promo)
}

// followCells は `FollowCells` の中身。faint は**薄く変わったマス**（撮った画像の向き。`followcam.Shot.Faint`。2026-12-07）で、
// ⚠️ **使うのは、打つ手で説明が付いたときと、変わったマスだけでは説明が付かないとき**（`followFaintMoves`）。
func (f *follower) followCells(changed, faint []int, read []followcam.CellPiece, promo []PromoEvidence) (FollowAuto, error) {
	// 控えた差し替えは、この 1 枚が同じ差し替えを言うまで「残しているだけ」にする（`followCellsRewind`）。
	f.holdRewind()
	mask := f.cellsMask(changed)
	rotated := f.src.followRotated()

	base, since, extra, ok := f.followFromBase()
	// fromBase は比べる相手の局面が分かっているか（見た目を比べられるのはそのときだけ。`followPromoSplit`）。
	fromBase := ok
	if !ok {
		// 比べる相手の局面を覚えていない。先端から突き合わせる。
		f.smu.Lock()
		if f.tree() == nil {
			f.smu.Unlock()
			return FollowAuto{}, fmt.Errorf("解析タブにまだ局面がありません")
		}
		_, tip, err := f.tree().MainTip()
		main := f.tree().MainLine()
		f.smu.Unlock()
		if err != nil {
			return FollowAuto{}, err
		}
		base, since = tip, nil
		if len(main) > 0 {
			extra = usiCells(main[len(main)-1])
		}
	}
	unclear := func(n int, err error) (FollowAuto, error) {
		log.Follow.Info("変わったマスでは手が決まりません（81 マスを読みます）",
			"変わったマス", mask.Count(), "足し済み", len(since), "合う手順", n, "error", err)
		return FollowAuto{Kind: FollowUnreachable, Reason: "変わったマスでは手が決まりません", State: f.State()}, nil
	}
	if len(since) > followCellsBehind {
		return unclear(0, nil)
	}
	// ⚠️ **打った駒を人に聞いているあいだは、ここでは決めない**（2026-12-10。`followHoldDrop`）。速い経路は聞いている候補を知らずに
	// 先端から探すので、盤が同じで手番だけ違う浅い別の答えを採る。81 マスを読めば、聞いている候補の先から説明を試せる。
	if f.dropAsking() {
		log.Follow.Info("打った駒を人に聞いているので、変わったマスでは決めません（81 マスを読みます）", "変わったマス", mask.Count())
		return FollowAuto{Kind: FollowUnreachable, Reason: "変わったマスでは手が決まりません", State: f.State()}, nil
	}
	// ⚠️ **空きのマスだけが変わり、打つ手でも説明が付かないなら、駒は動いていない**（2026-10-08。`followGlowOnly`）。
	// ゲーム画面で駒台の駒をつまむと、打てるマスが光る（15 マスなど）。81 マスを読むと光ったマスを歩と読み、
	// 3〜5 秒かけて繋がらないだけだった。駒を動かす手は必ず駒のあったマスを変え、打つ手は 1 手で 1 マス。
	glow, glowN := followGlowOnly(base, since, mask, extra)
	if glow && glowN > followCellsDepth {
		return f.followLooksOnly(glowN), nil
	}
	if mask.Count() > followCellsMax {
		// 多すぎて手順を割り出せない（手や頭が被った 1 枚など）。今までどおり 81 マスを読む。
		return unclear(0, nil)
	}
	sols, err := position.ChangedMoves(base, mask, extra, len(since)+followCellsDepth)
	if err != nil {
		return unclear(0, err)
	}
	// **足し済みの手順で始まる答え**だけを採り、残り（これから足す手）で数える。
	var rests [][]string
	for _, sol := range sols {
		if len(sol) < len(since) || !slices.Equal(sol[:len(since)], since) {
			continue
		}
		rest := sol[len(since):]
		if !slices.ContainsFunc(rests, func(r []string) bool { return slices.Equal(r, rest) }) {
			rests = append(rests, rest)
		}
	}
	// ⚠️ **打つ手で説明が付いたら、薄く変わったマスも動いたかもしれないとして探し直すこと**（2026-12-07。`followFaintMoves`）。
	strict := len(rests)
	rests = f.followFaintMoves(base, since, mask, extra, faint, rests)
	// noMoves は**合う手順が 1 つも無い**ときの答え。
	noMoves := func() (FollowAuto, error) {
		if glow {
			// 空きのマスだけが変わり、打つ手でも説明が付かない（光ったマスが少ないとき）。
			return f.followLooksOnly(glowN), nil
		}
		// ⚠️ **推測で足した末尾の手が違っていたなら、ここで差し替えを見る**（2026-10-09。`followCellsRewind`）。
		// 先端から先しか探さないと、待つあいだに 81 マスを読む周まで差し替えが出ない。
		if a, done, err := f.followCellsRewind(base, since, mask, extra, read, rotated); done {
			return a, err
		}
		// ⚠️ **合う手順が 1 つも無いことを添えること**（`NoMoves`。2026-10-08）。中継セッションはすぐ 81 マスを読まず、
		// 組が変わるのを待つ（駒を掴んで行き先が光っているだけの 1 枚が多い）。
		// ⚠️ **ただし駒のあったマスが 2 つ以上変わった組は待たない**（`followOccupied`）—— 駒をつまんだときに駒のあったマスで
		// 変わるのは浮いた駒の 1 マスだけ。それより多いのは、速い経路の手数（`followCellsDepth`）を超えて指された 1 枚で、
		// 待つと次の手で跡が消える（▲4三歩打 △同歩 が △4三歩 になり、手番と持ち駒の歩がずれた）。すぐその 1 枚を読む。
		a, err := unclear(0, nil)
		a.NoMoves = followOccupied(base, since, mask, extra) <= 1
		return a, err
	}
	if len(rests) == 0 {
		return noMoves()
	}
	// widened は**薄く変わったマスまで入れて、はじめて説明が付いた**か（2026-12-26。`followFaintMoves`）。
	widened := strict == 0
	if widened && slices.ContainsFunc(rests, followHasDrop) {
		// ⚠️ **打つ手はここで決めない。** 動かす手の元のマスが薄い線にも届かないと、打つ手に化ける。すぐ 81 マスを読む。
		return unclear(len(rests), nil)
	}
	// refuse は**割り出した手が読みや見た目で裏付けられなかった**ときの答え。⚠️ **薄いマスまで入れた手なら、手が無かったことに
	// 戻すこと** —— 駒をつまんで行き先が薄く光っただけの組かもしれないので、今までどおり組が変わるのを待つ。
	refuse := func(reason string) (FollowAuto, error) {
		if widened {
			return noMoves()
		}
		return FollowAuto{Kind: FollowUnreachable, Reason: reason, State: f.State()}, nil
	}
	// ⚠️ **控えた手と頭が揃う答えが 1 つも無ければ、ここでは決めない**（2026-12-09。`followPendingExtends`）。
	// 控えは前の 1 枚の答えで、この 1 枚はその先へ進んだだけかもしれない。速い経路は比べる相手の局面からしか探さないので、
	// 先端から浅く説明できる別の答えを採ってしまう（▲2三歩成 △同飛 を控えたあと ▲2四歩打 が指された 1 枚を、
	// 盤の同じになる ▲2三角打 △同飛 で説明して控えを上書きし、手番がずれた）。81 マスを読めば、控えの先から説明を試せる。
	if pend := f.pendingMoves(); len(pend) > 0 && len(since) == 0 && !slices.ContainsFunc(rests, func(r []string) bool {
		n := min(len(r), len(pend))
		return n > 0 && slices.Equal(r[:n], pend[:n])
	}) {
		log.Follow.Info("控えた手と頭が揃う答えがありません（81 マスを読んで、控えの先から説明します）", "控え", pend, "答え", rests)
		return unclear(len(rests), nil)
	}
	// why は**この手順に決めた根拠**（手を足したときのまとめの 1 行に出す。2026-10-08。`logAdded`）。
	var why []string
	if len(rests) > 1 {
		// ⚠️ **控えた手と合う候補があれば、それを採ること**（2026-10-07 に実機で踏んだ）。▲3三角成 を
		// 81 マスの読みで控えたあと △同金 が指されると、3三 は金になって成ったかどうかが盤から消え、
		// 成・不成の 2 通りが残る。控えは前の 1 枚で決めた答えなので、それと合う候補だけに絞る。
		if pend := f.pendingMoves(); len(pend) > 0 && len(since) == 0 {
			var keep [][]string
			for _, r := range rests {
				n := min(len(r), len(pend))
				if n > 0 && slices.Equal(r[:n], pend[:n]) {
					keep = append(keep, r)
				}
			}
			// ⚠️ **打った駒の種類で分かれ、違いの出るマスを読んだら、読みが控えと食い違うときは控えで絞らない**
			// （2026-12-10。`followPendingContradicted`）。控えで絞るのは、成ったかどうかの跡が盤から消えたとき
			// （上の ▲3三角成 △同金）のため。打った駒はまだ盤に居るので、止まった 1 枚の読みのほうが確か。
			if len(keep) > 0 && len(keep) < len(rests) && followPendingContradicted(base, since, rests, keep, read, rotated) {
				log.Follow.Info("打った駒の読みが控えと食い違います（81 マスを読みます）", "控え", pend, "答え", rests)
				return unclear(len(rests), nil)
			}
			if len(keep) > 0 {
				rests = keep
			}
		}
	}
	// ⚠️ **答えが複数でも、行き着く局面が同じなら 1 本目で進む**（2026-12-09。`followSameEnd`。81 マスの読みの
	// `FollowChoices` と同じ約束で、速い経路の手はいつも推測の印が付く）。取られた駒の成・不成だけが違う答え
	// （▲2三歩成 △同飛 と ▲2三歩不成 △同飛）は、盤にも見た目にも違いが残らないので決めようが無い。決めずに 81 マスへ
	// 回すと同じ 2 つが出るだけで、そのあいだに次の手が指されると、この 1 枚の答えを控えられないまま落とす
	// （高槻の中継で次の ▲2四歩打 のあとの 1 枚から ▲2三角打 △同飛 と説明され、手番がずれた）。
	if len(rests) > 1 {
		if from := followPosition(base, since); from != nil && followSameEnd(from, rests) {
			why = append(why, fmt.Sprintf("行き着く局面が同じ %d 通りから 1 本目", len(rests)))
			log.Follow.Info("変わったマスの答えは行き着く局面が同じです（1 本目で進みます）", "答え", rests)
			rests = rests[:1]
		}
	}
	if len(rests) > 1 {
		// **成・不成や打った駒の種類で分かれた**（変わったマスの組は同じ）。違いの出るマスだけを読めば決まる。
		diff := followDiffCells(base, since, rests)
		if len(read) == 0 && promo == nil {
			diffOK := len(diff) > 0 && len(diff) <= followReadMax
			// ⚠️ **成・不成で分かれたら、見た目も比べてもらう**（2026-10-07。`followPromoSplit`）。
			// 読むだけだと、成駒を成っていない姿に読み違えたとき不成に決まる（龍を「飛」と読む）。
			var pairs []followcam.CellPair
			if fromBase {
				pairs = followPromoSplit(since, rests, rotated)
			}
			if !diffOK && len(pairs) == 0 {
				return unclear(len(rests), nil)
			}
			// ⚠️ **どの候補の行き先も一緒に頼むこと**（中継セッションが読むのは 1 回だけ。下の行き先の確かめに使う）。
			// 上限（`followReadMax`）は違いの出るマスだけに掛ける —— 行き先は手数ぶんしか増えない。
			var want []int
			if diffOK {
				want = slices.Clone(diff)
			}
			for _, r := range rests {
				for _, i := range followMoveCells(base, since, r) {
					if !slices.Contains(want, i) {
						want = append(want, i)
					}
				}
			}
			slices.Sort(want)
			idx := followImageCells(want, rotated)
			log.Follow.Info("変わったマスでは手が分かれました（違いの出るマスだけ読みます）", "候補", len(rests), "読むマス", len(idx),
				"見た目を比べる組", len(pairs))
			return FollowAuto{Kind: FollowChoices, Reason: "違いの出るマスを読みます", ReadCells: idx, Compare: pairs,
				State: f.State()}, nil
		}
		// ⚠️ **見た目の証拠を、読んだマスより先に使うこと**（2026-10-07）。読んだ駒は成駒を成っていない姿に
		// 読み違えるが、見た目が変わったかは成駒を学習していなくても分かる。決まらなければ読んだマスで選ぶ。
		if len(promo) > 0 {
			rests = followPickByPromo(rests, promo, rotated)
			if len(rests) == 1 {
				why = append(why, "成・不成を見た目で決めた")
			}
		}
		if len(rests) > 1 {
			why = append(why, "違いの出るマスを読んで決めた")
			// ⚠️ **選ぶのに使うのは違いの出るマスの読みだけ**（行き先の読みまで渡すと、駒の種類まで比べる
			// `followCellFits` が、種類を読み違えた行き先で正しい手まで落とす）。
			rests = followPickByRead(base, since, rests, followReadOnly(read, diff, rotated), rotated)
		}
		if len(rests) != 1 {
			if widened {
				return noMoves()
			}
			return unclear(len(rests), nil)
		}
		log.Follow.Info("マスを読んで手を決めました", "moves", rests[0])
	}
	if len(rests) != 1 {
		return unclear(len(rests), nil)
	}
	moves := rests[0]
	if len(moves) == 0 {
		// **今の 1 枚は先端そのもの**（足し済みの手で説明が付いた）。比べる相手にしてよい。
		return f.baseIf(FollowAuto{Kind: FollowSame, Reason: "盤面は変わっていません", Fit: 1,
			AtFrame: true, State: f.State()}, nil)
	}
	// ⚠️ **行き先に指した側の駒が読めてから控える・足すこと**（2026-10-07。`followBackedByRead`）。
	// 変わったマスの組だけで決めると「駒が来た」ことを確かめないまま手を足す。確かめは控える周にも
	// 確かめの周（もう一度ここへ来たとき）にも掛かる。読むのは数マスなので数ミリ秒。
	// ⚠️ **駒が抜けたマスも一緒に読むこと**（2026-12-09。`followVacatedByRead`）。
	cells := followMoveCells(base, since, moves)
	// looks は**成らない手の、動く前と動いた先のマス**（見た目が同じ駒かを確かめる。2026-10-08。`followLookPairs`）。
	var looks []followcam.CellPair
	if fromBase {
		looks = followLookPairs(since, moves, rotated)
	}
	if !followReadCovers(read, cells, rotated) {
		idx := followImageCells(cells, rotated)
		log.Follow.Info("変わったマスで手を割り出しました（行き先を読んで確かめます）", "moves", moves, "読むマス", len(idx),
			"見た目を比べる組", len(looks))
		// ⚠️ **見た目の比べも同じ 1 回で頼むこと**（中継セッションが読むのは 1 回だけ）。
		return FollowAuto{Kind: FollowChoices, Reason: "行き先のマスを読みます", ReadCells: idx, Compare: looks,
			State: f.State()}, nil
	}
	// ⚠️ **駒が抜けたはずのマスに駒が読めたら足さない**（2026-12-09。`followVacatedByRead`）。⚠️ **見た目の証拠で覆さないこと**
	// （下の `followBackedByLooks` は行き先の話。抜けたマスに駒があるのは、次の手がもう指されている印）。
	if ok, bad, got := followVacatedByRead(base, since, moves, read, rotated); !ok {
		log.Follow.Info("駒が抜けたはずのマスに駒が読めます（次の手がもう指されています。81 マスを読みます）", "moves", moves, "マス", bad, "読んだ駒", got)
		return refuse("駒が抜けたはずのマスに駒が読めます")
	}
	if ok, bad, got := followBackedByRead(base, since, moves, read, rotated); !ok {
		// ⚠️ **読めなくても、動く前の駒と見た目が同じなら「駒が来た」証拠にする**（2026-10-08。`followBackedByLooks`）。
		// ゲーム画面は直前の手のマスを赤く塗り、その上の駒を認識器が空きと読む（suteme の TODO）。▲7九玉 の玉が空きに
		// 読まれ、相手が次を指して色付けが移るまで止まった。見た目の近さは 0.982（光ったマスとつまんだ駒は 0.499）。
		if !followBackedByLooks(base, since, moves, read, looks, promo, rotated) {
			log.Follow.Info("行き先に指した側の駒が読めません（81 マスを読みます）", "moves", moves, "マス", bad, "読んだ駒", got)
			return refuse("行き先に指した側の駒が読めません")
		}
		log.Follow.Info("行き先は読めませんが、動く前の駒と見た目が同じなので駒が来たと見なします", "moves", moves, "マス", bad)
		why = append(why, "行き先は見た目で確かめた（"+bad+"）")
	} else {
		why = append(why, "行き先を読んだ")
	}
	// ⚠️ **成らない手は、行き先の見た目が動く前の駒と同じであること**（2026-10-08。`followLooksDiffer`）。
	// ゲーム画面で銀をつまむと、浮いた銀のマスと光った行き先のマスが変わり、「銀が 1 マス動いた」と読めてしまう。
	// 行き先の読みは光ったマスを手前側の歩と読み、先後が合うので通って、つまんだだけの △5三銀 を足した。
	// 本当に動いたなら行き先には同じ見た目の駒がある（近さ 0.98 前後）。光ったマスは似ていない。
	if bad, sim, ok := followLooksDiffer(looks, promo); ok {
		log.Follow.Info("行き先の見た目が動いた駒と違います（81 マスを読みます）", "moves", moves, "組", bad, "近さ", fmt.Sprintf("%.3f", sim))
		return refuse("行き先の見た目が動いた駒と違います")
	}
	log.Follow.Info("変わったマスで手を割り出しました", "moves", moves, "足し済み", len(since))
	if sims := followLookSims(looks, promo); sims != "" {
		why = append(why, "見た目の近さ "+sims)
	}
	reason := strings.Join(why, "・")

	k := f.takePendingPrefix(moves)
	switch {
	case k == 0:
		// **初めて出た答え。** 控えて、次の 1 枚を待つ（読んだ盤は無い）。
		f.setPending(&followPending{tip: f.mainTip(), moves: moves, why: reason})
		return FollowAuto{Kind: FollowUnique, Pending: true, Reason: "確かめています", State: f.State()}, nil
	case k == len(moves):
		return f.fastApply(moves, true, "速い経路（2 枚で確かめた）", reason)
	default:
		// **2 枚目のほうが先へ進んでいる**（`followConfirmed` と同じ）。揃った頭だけ足し、残りを控え直す。
		a, err := f.fastApply(moves[:k], false, "速い経路（2 枚で確かめた・頭だけ）", reason)
		if err != nil {
			return a, err
		}
		f.setPending(&followPending{tip: f.mainTip(), moves: slices.Clone(moves[k:]), why: reason})
		a.Pending, a.Reason = true, "確かめています"
		return a, nil
	}
}

// followFaintMoves は、変わったマスの組と合う答え rests に**打つ手が入っているか、答えが 1 つも無ければ**、薄く変わったマス
// faint（撮った画像の向き）も「動いたかもしれない」として割り出し直し、増えた答えを足して返す（2026-12-07）。
// どちらでもなければ rests をそのまま返す。
//
// **実機の症状**（実物の盤を上から撮った中継。高槻）: 歩を 1 マス突いた手で、行き先の変わり方が 0.40、元のマスが 0.29〜0.31 と
// 「変わった」の線（0.3）をまたいで揺れた。元のマスが線を下回った 1 枚では行き先だけが変わったように見え、その筋には歩が居るので
// 歩は打てず、合うのは持ち駒の角を打つ手だけ —— ▲1六歩 を ▲1六角打 と読み、行き先を「歩」と読んでいても（先後までしか見ない）
// そのまま足した。打つ手は 1 マスしか変えないので、動かす手の元のマスを取りこぼすと打つ手に化ける。
//
// ⚠️ **答えを差し替えずに並べること**（打つ手も残す）。どちらかは今までどおり違いの出るマスを読んで選ぶ（`followPickByRead`）——
// 元のマスが空きに読め、行き先がその駒に読めれば動かす手、元のマスに駒が残っていれば打つ手。種類の読みは候補から選ぶためにだけ使う。
// ⚠️ **動かす手だけで説明が付いているなら使わない**（揺れのマスで答えを増やすと、81 マスを読む周が増えるだけ）。
//
// **答えが 1 つも無いときにも使う**のは 2026-12-26 から。駒と盤の色が近い中継（2026-12-24）で、動いた 2 マスの片方だけが
// 「変わった」の線を越え（△同金 の 4五 0.58 と 4四 0.22）、「説明できる手が無い」と待つ上限（約 2 秒）まで待っていた。
func (f *follower) followFaintMoves(base *position.Position, since []string, mask, extra *position.CellMask, faint []int, rests [][]string) [][]string {
	if len(faint) == 0 || (len(rests) > 0 && !slices.ContainsFunc(rests, followHasDrop)) {
		return rests
	}
	wide, wextra := followWiden(mask, extra, f.cellsMask(faint))
	if wide.Count() > followCellsMax {
		return rests
	}
	sols, err := position.ChangedMoves(base, wide, wextra, len(since)+followCellsDepth)
	if err != nil {
		return rests
	}
	out := slices.Clone(rests)
	for _, sol := range sols {
		if len(sol) < len(since) || !slices.Equal(sol[:len(since)], since) {
			continue
		}
		rest := sol[len(since):]
		if !slices.ContainsFunc(out, func(r []string) bool { return slices.Equal(r, rest) }) {
			out = append(out, rest)
		}
	}
	if len(rests) == 0 && len(out) > 0 {
		log.Follow.Info("薄く変わったマスも動いたと見れば説明が付きます（行き先を読んで確かめます）", "答え", out, "薄いマス", len(faint))
	} else if len(out) > len(rests) {
		log.Follow.Info("打つ手で説明が付きましたが、薄く変わったマスも動いたなら別の手もあります（違いの出るマスを読みます）",
			"打つ手を含む答え", rests, "答え", out, "薄いマス", len(faint))
	}
	return out
}

// followWiden は薄く変わったマス faint を「動いたかもしれない」マスとして足した組（変わったマス・見た目だけ変わってよいマス）を返す。
func followWiden(mask, extra, faint *position.CellMask) (wide, wextra *position.CellMask) {
	wide, wextra = &position.CellMask{}, &position.CellMask{}
	for r := 0; r < 9; r++ {
		for c := 0; c < 9; c++ {
			wide[r][c] = mask[r][c] || faint[r][c]
			wextra[r][c] = faint[r][c] || (extra != nil && extra[r][c])
		}
	}
	return wide, wextra
}

// followRefuseStill は、控えた手で**駒が来たはずのマスが、比べる相手の 1 枚から変わっていない**なら控えを捨てて真を返す
// （2026-12-26）。still は変わっていないと言い切れるマス（撮った画像の向き。`followcam.Shot.Still`）。
//
// **きっかけ**（高槻の録画）: 静止した盤を保険の 1 枚で読み、空きの 1三 を金と読み違えて △1三金打 を控えた。控えは次の手が指されるまで
// 残り、△2九飛成 の 1 枚で「控えの先からも説明が付く」（`followPendingExtends`）と採られて、手番のずれた手順が続いた。
// 読みは 1 枚の中では疑えないが、**駒が来たなら絵は必ず変わる**。
//
// ⚠️ **比べる相手の局面と中身が同じマスは見ないこと**（▲6八角成 △同金 のように、取り合って元と同じ駒に戻ったマスは変わらない）。
// ⚠️ **比べる相手の局面が分からなければ捨てない**（今までどおり次の 1 枚で確かめる）。
func (f *follower) followRefuseStill(still []int) bool {
	moves := f.pendingMoves()
	base, since, _, ok := f.followFromBase()
	if len(moves) == 0 || len(still) == 0 || !ok {
		return false
	}
	final := followBoard(base, since, moves)
	if final == nil {
		return false
	}
	mask := f.cellsMask(still)
	for _, i := range followArrivals(base, since, moves) {
		was, err1 := base.Board.At(i/9, i%9)
		now, err2 := final.At(i/9, i%9)
		if err1 != nil || err2 != nil || was == now || !mask[i/9][i%9] {
			continue
		}
		log.Follow.Info("駒が来たはずのマスが、先端と合っていた 1 枚から変わっていません（読み違いと見て控えません）",
			"moves", moves, "マス", followCellName(i))
		f.setPending(nil)
		return true
	}
	return false
}

// followHasDrop は手順 moves に打つ手が入っているか。
func followHasDrop(moves []string) bool {
	return slices.ContainsFunc(moves, func(m string) bool { return len(m) >= 2 && m[1] == '*' })
}

// followReadMax は「違いの出るマスだけ読む」で読むマスの上限（多ければ 81 マスを読む）。
const followReadMax = 4

// followCellsMax は速い経路で手順を割り出す、変わったマスの数の上限（撮る側の `cellFastMax` と同じ値にすること）。
// 多い組でも、空きのマスだけが変わったなら「動いていない」と言える（`followGlowOnly`）ので、撮る側は組を全部渡してくる。
const followCellsMax = 8

// followGlowOnly は、変わったマス mask のうち色付けのマス（extra）を除いたものが、**比べる相手の局面でも先端でも
// 全部空き**かを返す（2026-10-08）。n はそのマスの数（0 なら偽）。
//
// ⚠️ **局面だけで決めること**（画像の色を見ない —— 光り方はゲームごとに違う）。駒を動かす手は必ず駒のあったマスを
// 変え、取る手は駒のあるマスへ行く。空きのマスだけが変わるのは打つ手だけで、1 手で 1 マスしか変えない。
// ⚠️ **足し済みの手（since）で駒が来た・去ったマスは空きにならない**ので、ここで偽になる（今までどおり割り出す）。
func followGlowOnly(base *position.Position, since []string, mask, extra *position.CellMask) (bool, int) {
	tip := followBoard(base, since, nil)
	if tip == nil {
		return false, 0
	}
	n := 0
	for r := 0; r < 9; r++ {
		for f := 0; f < 9; f++ {
			if !mask[r][f] || (extra != nil && extra[r][f]) {
				continue
			}
			was, err1 := base.Board.At(r, f)
			now, err2 := tip.At(r, f)
			if err1 != nil || err2 != nil || !was.IsEmpty() || !now.IsEmpty() {
				return false, 0
			}
			n++
		}
	}
	return n > 0, n
}

// CellsLookUnmoved は、**直前に 81 マスで読んだ 1 枚（`FollowAuto`）で、変わったマス cells に「本譜の先端では駒が
// あるのに空きと読めたマス」が無いか**を返す（2026-10-08）。cells は撮った画像の向きの番号（`followcam.Shot.Cells`）。
//
// 中継セッションは 81 マスの読みが「何も指していない」だったとき、これが真なら `followcam.Camera.CellsUnmoved` でその組を
// 覚えさせる（続くあいだ読み直さない）。⚠️ **駒が空いて見えるマスがあれば偽** —— 駒が動いた跡かもしれない。
// ゲーム画面で ▲7八金 の金が直前の手の赤い色付けで空きと読まれ、6九 が空いたのも安く数えられて「何も指していない」に
// なった。その組を覚えたせいで 10 秒ごとの保険でしか見なくなり、▲7八金 が入るまで 1 分かかった。
// 駒をつまんで行き先が光っている 1 枚では、浮いた駒はそのマスに読め、光ったマスは空きのマスなので真になる。
func (f *follower) CellsLookUnmoved(cells []int) bool {
	mask := f.cellsMask(cells)
	f.smu.Lock()
	frame := f.lastFrame
	var tip *position.Position
	if f.tree() != nil {
		_, tip, _ = f.tree().MainTip()
	}
	f.smu.Unlock()
	if frame == nil || tip == nil || mask.Count() == 0 {
		return false
	}
	for r := 0; r < 9; r++ {
		for f := 0; f < 9; f++ {
			if !mask[r][f] {
				continue
			}
			want, err1 := tip.Board.At(r, f)
			got, err2 := frame.At(r, f)
			if err1 != nil || err2 != nil || (!want.IsEmpty() && got.IsEmpty()) {
				return false
			}
		}
	}
	return true
}

// followOccupied は、変わったマス mask のうち色付けのマス（extra）を除いて、**比べる相手の局面か先端で駒があるマス**の数を返す
// （2026-10-08。`NoMoves` を立てるか）。駒をつまんだ 1 枚では浮いた駒の 1 マスだけになる。
func followOccupied(base *position.Position, since []string, mask, extra *position.CellMask) int {
	tip := followBoard(base, since, nil)
	n := 0
	for r := 0; r < 9; r++ {
		for f := 0; f < 9; f++ {
			if !mask[r][f] || (extra != nil && extra[r][f]) {
				continue
			}
			was, _ := base.Board.At(r, f)
			now := was
			if tip != nil {
				now, _ = tip.At(r, f)
			}
			if !was.IsEmpty() || !now.IsEmpty() {
				n++
			}
		}
	}
	return n
}

// followLooksOnly は「変わったのは空きのマスだけで、駒は動いていない」と返す（`LooksOnly`）。
// ⚠️ **手は足さず、控えず、`AtFrame` も立てない**（光ったマスを比べる相手にしない）。
func (f *follower) followLooksOnly(n int) FollowAuto {
	log.Follow.Info("変わったのは空きのマスだけです（駒は動いていません。81 マスは読みません）", "マス", n)
	return FollowAuto{Kind: FollowSame, Reason: "駒は動いていません", LooksOnly: true, State: f.State()}
}

// followImageCells は解析の向きのマスの番号を、撮った画像の向きの番号にする（後手目線なら回す）。
func followImageCells(cells []int, rotated bool) []int {
	out := make([]int, 0, len(cells))
	for _, i := range cells {
		if rotated {
			i = 80 - i // 解析の向き → 撮った画像の向き
		}
		out = append(out, i)
	}
	return out
}

// followReadAt は read のうち、解析の向きのマス i を読んだものを返す。
func followReadAt(read []followcam.CellPiece, i int, rotated bool) (followcam.CellPiece, bool) {
	if rotated {
		i = 80 - i // 解析の向き → 撮った画像の向き
	}
	for _, cp := range read {
		if cp.Cell == i {
			return cp, true
		}
	}
	return followcam.CellPiece{}, false
}

// followReadOnly は read のうち、解析の向きのマス cells を読んだものだけを返す。
func followReadOnly(read []followcam.CellPiece, cells []int, rotated bool) []followcam.CellPiece {
	var out []followcam.CellPiece
	for _, i := range cells {
		if cp, ok := followReadAt(read, i, rotated); ok {
			out = append(out, cp)
		}
	}
	return out
}

// followReadCovers は read が解析の向きのマス cells をすべて読んでいるか。
func followReadCovers(read []followcam.CellPiece, cells []int, rotated bool) bool {
	for _, i := range cells {
		if _, ok := followReadAt(read, i, rotated); !ok {
			return false
		}
	}
	return true
}

// followArrivals は**手順 moves で駒が来たマス**（解析の向きの 81 マスの番号。昇順）を返す（2026-10-07）。
//
// どれかの手の行き先で、base から since と moves を指し終えた盤に駒が載っているマス。
// `position.backed` の見るマス（指したあとの盤で駒があり、指す前の盤と中身が違うマス）は必ずここに
// 含まれる —— 駒が新しく現れるのは行き先だけなので。⚠️ **中身の差だけで拾わないこと**: 取って
// 同じ種類の駒で取り返す手順（▲同金 の金が元から居た金と同じ）は行き先の中身が指す前と同じになり、
// 確かめるマスが 1 つも残らない（2026-10-07 の幻の手 [8f8g 7h8g] も、8g に元から 7h と同じ種類の
// 先手の駒が居ればこの形になる）。指し終えた盤で空いている行き先（来てまた動いた）は見ない（来た跡が残らない）。
func followArrivals(base *position.Position, since, moves []string) []int {
	final := followBoard(base, since, moves)
	if final == nil {
		return nil
	}
	var out []int
	for _, mv := range moves {
		if len(mv) < 4 || mv[2] < '1' || mv[2] > '9' || mv[3] < 'a' || mv[3] > 'i' {
			continue
		}
		r, f := int(mv[3]-'a'), 9-int(mv[2]-'0')
		if c, err := final.At(r, f); err != nil || c.IsEmpty() {
			continue
		}
		if i := r*9 + f; !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	slices.Sort(out)
	return out
}

// followDepartures は**手順 moves で駒が抜けて、指し終えた盤で空いているマス**（解析の向きの 81 マスの番号。昇順）を返す（2026-12-09）。
// 打つ手には無い。抜けてまた駒が来たマス（取り返された・別の駒が入った）は見ない（指し終えた盤で空いていない）。
func followDepartures(base *position.Position, since, moves []string) []int {
	final := followBoard(base, since, moves)
	if final == nil {
		return nil
	}
	var out []int
	for _, mv := range moves {
		if len(mv) < 4 || mv[0] < '1' || mv[0] > '9' || mv[1] < 'a' || mv[1] > 'i' {
			continue // 打つ手
		}
		r, f := int(mv[1]-'a'), 9-int(mv[0]-'0')
		if c, err := final.At(r, f); err != nil || !c.IsEmpty() {
			continue
		}
		if i := r*9 + f; !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	slices.Sort(out)
	return out
}

// followMoveCells は速い経路で読むマス —— 行き先（`followArrivals`）と駒が抜けたマス（`followDepartures`）。昇順。
func followMoveCells(base *position.Position, since, moves []string) []int {
	out := followArrivals(base, since, moves)
	for _, i := range followDepartures(base, since, moves) {
		if !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	slices.Sort(out)
	return out
}

// followVacatedByRead は**手順 moves で駒が抜けたマス（`followDepartures`）に、駒が読めていないか**を返す（2026-12-09）。
// 偽なら、駒が読めたマス（「６二」）と読んだ駒（"駒/向き"）を添える。
//
// **実機の症状**（2026-12-09。ゲーム画面の CPU 対局）: △5三同銀（6二→5三）のすぐあとに CPU が ▲6二銀打 を指し、撮った 1 枚に
// 2 手とも写っていた。変わったマスは 6二 と 5三 だけで、速い経路は △5三同銀 と割り出し、行き先の 5三 だけを読んで足した ——
// 6二 には先手の銀が居た。その 1 枚が比べる相手になり、以後どのマスも変わらないので、▲6二銀打 はふるいの保険の読み（40 周に 1 回）まで
// 見えず、足すまで 23 秒かかった。**抜けたマスに入るのは次の手**（打つ手なら変わったマスは増えない）なので、空いていることも読んで確かめる。
//
// ⚠️ **食い違いにするのは駒と読めたときだけ**（`followJudge` の駒の有無。弱い駒の読み・読めない "?" は何も言わない）。
// 外れたら 81 マスを読むだけ（遅くなるが間違えない）。
func followVacatedByRead(base *position.Position, since, moves []string, read []followcam.CellPiece, rotated bool) (ok bool, bad, got string) {
	for _, i := range followDepartures(base, since, moves) {
		if followJudge(position.Cell{}, followObsRead(read, i, rotated)).presence == followDisagree {
			cp, _ := followReadAt(read, i, rotated)
			return false, squareText(i/9, i%9), cp.Piece + "/" + cp.Side
		}
	}
	return true, "", ""
}

// followBackedByRead は**手順 moves の行き先（`followArrivals`）に、指した側の駒が読めているか**を返す
// （2026-10-07）。偽なら、確かめられなかったマス（「８七」）と読んだ駒（"駒/向き"）を添える。
//
// **実機の症状**（2026-10-07。ゲーム画面の 47 手目）: 変わったマスは 8f・8g・7h（解析の向き）で、
// 実際は後手の飛車が 8f→8g と成った（8g に後手の龍）だけ。7h は先手の駒が別の先手の駒に見えただけだった。
// 速い経路は変わったマスの組だけで [8f8g 7h8g]（8g で先手が取り返す）を 1 通りと割り出して足した
// —— 画像の 8g には後手の龍がはっきり居た。直前の 81 マスの読みは [8f8g] だけだった。
// 81 マスの読みは「行き先に指した側の駒が読めていない手は採らない」（`position.backed`）を守って
// いたが、速い経路は行き先を 1 マスも読んでいなかった。
//
// ⚠️ **見るのは先後まで**（`position.backed` と同じ。駒の種類は認識が一番外すところで、求めると
// 正しい手まで落ちる）。⚠️ **空きと、向きも読めない "?"（切り出せない）は偽**（手が被っているなど。
// 81 マスを読む）。⚠️ **種類が読めない "?" でも、向きが読めていれば見る**（成駒は種類が読めないのが
// 普通。向きまで捨てると、成る手が毎回 81 マスの読みに落ちる）。
// read は撮った画像の向き（手前側が大文字・`Side` が up）なので、後手目線なら先後を入れ替えて比べる。
func followBackedByRead(base *position.Position, since, moves []string, read []followcam.CellPiece, rotated bool) (ok bool, bad, got string) {
	final := followBoard(base, since, moves)
	if final == nil {
		return false, "", ""
	}
	for _, i := range followArrivals(base, since, moves) {
		c, err := final.At(i/9, i%9)
		if err != nil {
			return false, squareText(i/9, i%9), ""
		}
		// 判定は `followJudge`（先後が読めて合うこと。撮った画像の手前側は、後手目線なら後手）。
		if followJudge(c, followObsRead(read, i, rotated)).side != followAgree {
			cp, _ := followReadAt(read, i, rotated)
			return false, squareText(i/9, i%9), cp.Piece + "/" + cp.Side
		}
	}
	return true, "", ""
}

// cellPieceUp は読んだ駒が**撮った画像の手前向きか**を返す。readable が偽なら向きが読めていない
// （空き・切り出せなかった "?"）。向き（`Side`）があればそれを、無ければ駒の字の大小で決める。
func cellPieceUp(cp followcam.CellPiece) (up, readable bool) {
	switch {
	case cp.Piece == "":
		return false, false
	case cp.Side == recognize.SideUp:
		return true, true
	case cp.Side == recognize.SideDown:
		return false, true
	case cp.Piece == "?":
		return false, false
	}
	l := strings.TrimPrefix(cp.Piece, "+")
	return l != "" && l == strings.ToUpper(l), true
}

// followBoard は base から since と rest を指した盤を返す（指せなければ nil）。
func followBoard(base *position.Position, since, rest []string) *position.Board {
	p := followPosition(base, append(slices.Clone(since), rest...))
	if p == nil {
		return nil
	}
	return p.Board
}

// followPosition は base から moves を指した局面を返す（組めなければ nil）。base は変えない。
func followPosition(base *position.Position, moves []string) *position.Position {
	p := base.Clone()
	for _, m := range moves {
		if p.ApplyMove(m) != nil {
			return nil
		}
	}
	return p
}

// followDiffCells は候補ごとに**行き着く盤が違うマス**（解析の向きの 81 マスの番号）を返す。
func followDiffCells(base *position.Position, since []string, rests [][]string) []int {
	boards := make([]*position.Board, 0, len(rests))
	for _, r := range rests {
		b := followBoard(base, since, r)
		if b == nil {
			return nil
		}
		boards = append(boards, b)
	}
	var out []int
	for i := 0; i < 81; i++ {
		first, _ := boards[0].At(i/9, i%9)
		for _, b := range boards[1:] {
			if c, _ := b.At(i/9, i%9); c != first {
				out = append(out, i)
				break
			}
		}
	}
	return out
}

// followPickByRead は**読んだマスと合う候補だけ**を残す（2026-10-07）。
//
// 1 マスごとの合い方（`followCellFits`）:
//
//   - **成っていない駒の候補**: 読んだ駒がその駒そのもの（種類が同じ・成っていない）なら合う
//   - **成駒の候補**: 読んだ駒が**その駒の成っていない姿でなければ**合う（読めない "?" も合う）
//
// ⚠️ **成駒を読めることを前提にしないこと**（2026-10-07。ユーザーの判断）。実際の中継では成駒は
// 滅多に出ないので学習データに入らず、読めないのが普通。**どの駒が動いたかは局面から分かる**ので、
// 行き先が「その駒の成っていない姿」と読めなければ成っている、で決める。⚠️ **将棋の見込み
// （角・飛・歩はほぼ成る、など）は使わない**（ユーザーの判断。証拠だけで決める）。
// ⚠️ **行き先が空きに読めたら、どの候補とも合わない**（手が被っているなど別の事情。81 マスを読む）。
// ⚠️ **比べるのは駒の種類と成りだけ**（先後は候補どうしで同じ —— 指した側の駒）。向きの読み違いで落とさない。
func followPickByRead(base *position.Position, since []string, rests [][]string, read []followcam.CellPiece, rotated bool) [][]string {
	var out [][]string
	for _, r := range rests {
		b := followBoard(base, since, r)
		if b == nil {
			continue
		}
		ok, used := true, false
		for _, cp := range read {
			if cp.Cell < 0 || cp.Cell >= 81 {
				continue
			}
			i := cp.Cell
			if rotated {
				i = 80 - i // 撮った画像の向き → 解析の向き
			}
			c, err := b.At(i/9, i%9)
			if err != nil || !followCellFits(c, cp.Piece) {
				ok = false
				break
			}
			used = true
		}
		if ok && used {
			out = append(out, r)
		}
	}
	return out
}

// followPendingContradicted は、**打った駒の種類だけで分かれた答え rests を控えで keep に絞ろうとしたとき、
// 違いの出るマスの読みが keep のどれとも合わない**かを返す（2026-12-10）。
//
// **実機の症状**（朝日の中継の録画）: ▲1八歩打 を指している途中の 1 枚を 81 マスで読み、1八 を角と読んで
// ▲1八角打 を控えた。次の止まった 1 枚では速い経路が 1八 を歩と読んだのに、答えの「▲1八歩打 / ▲1八角打」を
// 控えで角打に絞ってから行き先を確かめたので（先後しか見ない）、角打で足した。
//
// ⚠️ **打った駒の種類で分かれたときだけ**（成・不成の分かれは見た目で決める。成駒は読み違えるのが普通 —— `followPickByRead`）。
// ⚠️ **違いの出るマスを読んでいなければ偽**（まだ証拠が無い。行き先を読む周で、もう一度ここを通る）。
// ⚠️ **読みがどの答えとも合わなければ偽**（手が被ったなど別の事情。今までどおり控えで絞る）。
func followPendingContradicted(base *position.Position, since []string, rests, keep [][]string, read []followcam.CellPiece, rotated bool) bool {
	if followDropSplitOf(rests) == nil {
		return false
	}
	diff := followDiffCells(base, since, rests)
	if len(diff) == 0 || !followReadCovers(read, diff, rotated) {
		return false
	}
	picked := followPickByRead(base, since, rests, followReadOnly(read, diff, rotated), rotated)
	if len(picked) == 0 {
		return false
	}
	return !slices.ContainsFunc(picked, func(r []string) bool {
		return slices.ContainsFunc(keep, func(k []string) bool { return slices.Equal(k, r) })
	})
}

// followCellFits は候補の盤のマス c が、読んだ駒 piece（撮った画像の向きの SFEN。空は ""、読めない "?"）と合うか。
//
// 判定は `followJudge`。合うとは、駒の有無が合い、**成っていない駒の候補なら種類が合う**こと・**成駒の候補なら種類が
// 食い違わない**こと（成っていない姿と読めなければ合う。成駒と読めた・別の駒・読めない "?" は合う）。
func followCellFits(c position.Cell, piece string) bool {
	v := followJudge(c, followObsPiece(piece))
	switch {
	case v.presence != followAgree:
		return false
	case c.IsEmpty():
		return true
	case c.Promoted():
		return v.kind != followDisagree
	}
	return v.kind == followAgree
}

// FrameFits は**比べる相手の 1 枚から今の 1 枚までに変わったマスが、その間に本譜へ足した手で
// ぴったり説明できるか**を返す（2026-10-07）。説明できれば今の 1 枚は先端と合っているので、
// 比べる相手の局面を覚え直して真を返す（中継セッションは `followcam.Camera.SetCellBase` を呼ぶ）。
//
// ⚠️ **81 マスの読みの一致度には頼らない。** ゲーム画面は色付けのマスの読み違いなどで一致度 1 に
// なりにくく、それだけを条件にしていたら比べる相手が古いまま残り、速い経路がほとんど効かなかった
// （2026-10-07 に実機で踏んだ。変わったマスが 10 → 34 と増え続けた）。**画素の変化と、足した手の
// 動かすマスが合うか**で確かめる（`position.ChangedFits`）。
// cells は撮った画像の向きのマスの番号（`followcam.Shot.Cells`）。
func (f *follower) FrameFits(cells []int) bool { return f.frameFits(cells, nil) }

// frameFits は `FrameFits` の中身。faint は薄く変わったマス（`followcam.Shot.Faint`。2026-12-26）で、**足した手が動かしていれば
// 変わったマスに数え、動かしていなければ見ない**（駒と盤の色が近い中継では、動いたマスが「変わった」の線に届かない。落とすと
// 比べる相手が古いまま残る）。
func (f *follower) frameFits(cells, faint []int) bool {
	base, since, extra, ok := f.followFromBase()
	if !ok {
		return false
	}
	mask := f.cellsMask(cells)
	if len(since) == 0 {
		// 何も足していない。何も変わっていなければ（露出の揺れだけ）合っている。
		// ⚠️ **薄く変わったマスがあれば合っていると言わない**（読めなかった手を、比べる相手の絵に取り込んでしまう）。
		return mask.Count() == 0 && len(faint) == 0
	}
	to := base.Clone()
	for _, m := range since {
		if to.ApplyMove(m) != nil {
			return false
		}
	}
	if len(faint) > 0 {
		mask, extra = followWiden(mask, extra, f.cellsMask(faint))
	}
	if !position.ChangedFits(base.Board, to.Board, mask, extra) {
		return false
	}
	f.markBase()
	log.Follow.Info("比べる相手を今の 1 枚に替えました（足した手で変わったマスの説明が付いた）", "足した手", len(since))
	return true
}

// fastApply は速い経路で決まった手順を本譜の先に足す。atFrame は「これでこの 1 枚とぴったり合う」か。
func (f *follower) fastApply(moves []string, atFrame bool, route, why string) (FollowAuto, error) {
	f.smu.Lock()
	if f.tree() == nil {
		f.smu.Unlock()
		return FollowAuto{}, fmt.Errorf("解析タブにまだ局面がありません")
	}
	atTip := f.tree().CurrentID() == mainTipID(f.tree())
	rev, main, rootSfen := f.host.hostRev(), f.tree().MainLine(), rootSFEN(f.tree())
	f.smu.Unlock()

	text := followText(rootSfen, main, moves)
	applied, err := f.followApply(moves, rev, atTip)
	if err != nil {
		return FollowAuto{}, err
	}
	logAdded(route, len(main)+1, moves, text, true, why)
	return f.baseIf(FollowAuto{Kind: FollowUnique, Applied: true, Moves: slices.Clone(moves), Text: text,
		Added: applied.Added, Guess: true, Fit: 1, Note: applied.Note, State: applied.State,
		AtFrame: atFrame}, nil)
}

// logAdded は**追従が手を足したことを 1 行で残す**（2026-10-08。デバッグ用のまとめ）。
//
// 「▲7九玉 がおかしい」と言われたとき、どの経路で・何を根拠に足したかを、この 1 行で引けるようにする
// （それまでは前後 100 行を読んで組み立てていた）。録画の名前は撮る側が直後に「録画を残しました」で出す。
// ⚠️ **棋譜のコメントには書かない**（KIF に書き出され、棚にも残る。人の検討と混ざる）。
// route は経路（速い経路・81 マスの読み）、startPly は 1 手目の手数、why は根拠（無ければ空）。
func logAdded(route string, startPly int, moves, text []string, guess bool, why string) {
	log.Follow.Info("手を足しました（追跡）", "手数", startPly, "手", strings.Join(text, " "), "usi", strings.Join(moves, " "),
		"経路", route, "根拠", why, "推測", guess)
}

// followProbeWhy は 81 マスの読みの下見 p から、手を足した根拠を短く組み立てる（`logAdded`）。
func followProbeWhy(p FollowProbe) string {
	why := []string{fmt.Sprintf("一致度 %.3f", p.Fit)}
	switch {
	case p.Kind == FollowChoices:
		why = append(why, fmt.Sprintf("順番の決まらない %d 通りから 1 本目", len(p.Candidates)))
	case p.Guess:
		why = append(why, "候補の 1 位")
	default:
		why = append(why, "1 通りに繋がった")
	}
	if len(p.Fixed) > 0 {
		fixed := make([]string, 0, len(p.Fixed))
		for _, f := range p.Fixed {
			fixed = append(fixed, f.Square+"("+f.Was+"→"+f.Now+")")
		}
		why = append(why, "覆したマス "+strings.Join(fixed, ","))
	}
	return strings.Join(why, "・")
}

// followLookSims は成らない手の見た目の近さを「7f>7e=0.977」の形で並べる（撮った画像の向き。測れた組だけ）。
func followLookSims(looks []followcam.CellPair, promo []PromoEvidence) string {
	var out []string
	for _, l := range looks {
		for _, e := range promo {
			if e.From == l.From && e.To == l.To {
				out = append(out, fmt.Sprintf("%s>%s=%.3f", followCellName(l.From), followCellName(l.To), e.Sim))
			}
		}
	}
	return strings.Join(out, ",")
}

// followCellName は 81 マスの番号を USI のマス（"7g"）にする（ログ用）。
func followCellName(i int) string {
	if i < 0 || i > 80 {
		return "?"
	}
	return string([]byte{byte('9' - i%9), byte('a' + i/9)})
}

// usiCells は USI の手が動かすマス（元と行き先。打つ手は行き先だけ）。読めなければ nil。
func usiCells(mv string) *position.CellMask {
	sq := func(s string) (int, int, bool) {
		if len(s) != 2 || s[0] < '1' || s[0] > '9' || s[1] < 'a' || s[1] > 'i' {
			return 0, 0, false
		}
		return int(s[1] - 'a'), 9 - int(s[0]-'0'), true
	}
	if len(mv) < 4 {
		return nil
	}
	m := &position.CellMask{}
	if mv[1] != '*' {
		r, f, ok := sq(mv[0:2])
		if !ok {
			return nil
		}
		m[r][f] = true
	}
	r, f, ok := sq(mv[2:4])
	if !ok {
		return nil
	}
	m[r][f] = true
	return m
}
