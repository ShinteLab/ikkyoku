package position

// 千日手（同じ局面が 4 回）で対局を終わらせる（2026-10-09）。
//
// **ルールから決まる終局**なので、人の投了と違って推測ではない。本譜を根から辿り、
// **盤・持ち駒・手番が同じ局面が 4 回目に現れた手**で対局が終わる。
//
//   - 4 回のあいだ**一方が王手をかけ続けていた**なら、王手をかけた側の反則負け
//     （連続王手の千日手）。KIF の行は**手番の側から見た結果**なので、4 回目を作った
//     手を誰が指したかで「反則勝ち」（手番の側＝かけられた側の勝ち）と
//     「反則負け」（手番の側＝かけ続けた側の負け）に分かれる
//   - 両方が王手をかけ続けていた（逃げる手がそのまま王手になる応酬）なら、
//     **どちらかに決められないので普通の千日手**として扱う
//
// ⚠️ **数えるのは根から後だけ**（設計原則1）。撮った中盤の局面が根なら、それより前の
// 繰り返しは分からない —— **少なく数えるだけで、誤って千日手にはしない。**
// ⚠️ **本譜だけを見る**（終局は本譜に 1 つ。枝の千日手には印を付けない）。
// ⚠️ **指せる手を減らさない** —— 4 回目を作る手も合法手（`legal.Moves` は履歴を知らない）。
// ルールでも「指せない手」ではなく、指した時点で対局が終わる。

import (
	"strings"

	"github.com/ShinteLab/ikkyoku/legal"
)

const (
	markRepetition = "千日手"
	markIllegalWin = "反則勝ち"
	markIllegalLos = "反則負け"
)

// settleRepetition は本譜を根から辿り、**同じ局面が 4 回目に現れた手**で対局を終わらせる。
//
// ⚠️ **既に終局しているなら何もしない**（棋譜の終局・人の投了を上書きしない）。
// ⚠️ **呼ぶのは本譜が伸びうる操作の後だけ**（`Play` / `PlayLine` / `Graft` / `Promote` と
// `FromKIF` の最後）。本譜を丸ごと辿るので、`FromKIF` の 1 手ごとに呼ぶと手数の 2 乗になる。
func (s *Study) settleRepetition() {
	if s.end != 0 {
		return
	}
	var pos *Position
	var sfens []string
	var seen map[string][]int
	// begin は数え始める（根と、仕切り直しの節点。2026-12-09）。⚠️ **仕切り直しより前の局面とは比べない**
	// —— 手順で繋がっていないので、同じ局面が何回現れたかは数えられない（少なく数えるだけ）。
	begin := func(p *Position) bool {
		pos = p.Clone()
		first, err := pos.SFEN()
		if err != nil {
			return false
		}
		sfens = []string{first}
		seen = map[string][]int{repetitionKey(first): {0}}
		return true
	}
	if !begin(s.root) {
		return
	}
	for n := s.mainNext(s.top); n != nil; n = s.mainNext(n) {
		if n.reset != nil {
			if !begin(n.reset) {
				return
			}
			continue
		}
		if err := pos.ApplyMove(n.usi); err != nil {
			return
		}
		cur, err := pos.SFEN()
		if err != nil {
			return
		}
		sfens = append(sfens, cur)
		k := repetitionKey(cur)
		seen[k] = append(seen[k], len(sfens)-1)
		if at := seen[k]; len(at) >= 4 {
			mark, note := repetitionResult(sfens, at[0], len(sfens)-1)
			s.end, s.endMark, s.endHand, s.endNote = n.id, mark, false, note
			return
		}
	}
}

// repetitionKey は**同じ局面かを比べる鍵**（盤・手番・持ち駒。手数は落とす）。
func repetitionKey(sfenStr string) string {
	f := strings.Fields(sfenStr)
	if len(f) > 3 {
		f = f[:3]
	}
	return strings.Join(f, " ")
}

// repetitionResult は 1 回目（from）から 4 回目（to）までの手を見て、終局の種別と説明を返す。
func repetitionResult(sfens []string, from, to int) (mark, note string) {
	checker := repetitionChecker(sfens, from, to)
	if checker == "" {
		return markRepetition, repetitionPlain
	}
	note = perpetualNote(checker)
	if turnOf(sfens[to]) == checker {
		return markIllegalLos, note
	}
	return markIllegalWin, note
}

const repetitionPlain = "同じ局面が 4 回現れました（千日手）"

// perpetualNote は連続王手の千日手の説明（checker は王手をかけ続けた側）。
func perpetualNote(checker string) string {
	sym := "▲"
	if checker == "w" {
		sym = "△"
	}
	return "連続王手の千日手（" + sym + "の反則負け）"
}

// repetitionChecker は 1 回目（from）から 4 回目（to）までのあいだ**一方だけが王手をかけ続けていたら**その側
// （"b" / "w"）を返す。普通の千日手・両方がかけ続けた・王手か分からないなら空。
//
// sfens[j] は j 手目を指したあとの局面。j 手目を指したのは sfens[j] の手番の**反対側**で、
// その局面で手番の側が王手されていれば、j 手目は王手だった。
func repetitionChecker(sfens []string, from, to int) string {
	blackAll, whiteAll := true, true
	for j := from + 1; j <= to; j++ {
		check, err := legal.InCheck(sfens[j])
		if err != nil {
			// 王手かどうか分からないなら、反則と決めつけない。
			return ""
		}
		if turnOf(sfens[j]) == "w" { // 指したのは先手
			blackAll = blackAll && check
		} else {
			whiteAll = whiteAll && check
		}
	}
	if blackAll == whiteAll {
		// どちらも王手をかけ続けていない（普通の千日手）か、両方がかけ続けた（決められない）。
		return ""
	}
	if whiteAll {
		return "w"
	}
	return "b"
}

// Repetition は千日手の判定の結果（`RepetitionHere`）。
type Repetition struct {
	// Checker は**連続王手をかけ続けた側**（"b" / "w"）。**その側の反則負け**。普通の千日手なら空。
	Checker string
	// Note は人が読む説明（「同じ局面が 4 回現れました（千日手）」など）。
	Note string
}

// RepetitionHere は**根から今の局面までの手順**で、今の局面が同じ局面の 4 回目以降かを見る
// （エンジンと対局。2026-12-03）。
//
// ⚠️ **本譜ではなく今の経路を辿る**（`settleRepetition` は本譜だけ）。対局の手は枝に入るので。
// ⚠️ **積み上げで数えない** —— 対局中に手順を戻して（待った）別の手を指すと、
// 戻ったぶんの局面まで数えてしまう。毎回、今の経路から数え直す。
// ⚠️ **終局印は立てない**（判定するだけ。対局は実際の記録ではない）。
// ⚠️ **数えるのは根から後だけ**（設計原則1。少なく数えるだけで、誤って千日手にはしない）。
func (s *Study) RepetitionHere() (Repetition, bool) {
	path := []*treeNode{}
	// ⚠️ **仕切り直しの節点で止まる**（2026-12-09。そこより前とは手順で繋がっていない）。
	for n := s.cur; n != s.top && n != nil && n.reset == nil; n = n.parent {
		path = append(path, n)
	}
	pos := s.segRoot(s.cur).Clone()
	first, err := pos.SFEN()
	if err != nil {
		return Repetition{}, false
	}
	sfens := []string{first}
	for i := len(path) - 1; i >= 0; i-- {
		if err := pos.ApplyMove(path[i].usi); err != nil {
			return Repetition{}, false
		}
		cur, err := pos.SFEN()
		if err != nil {
			return Repetition{}, false
		}
		sfens = append(sfens, cur)
	}
	last := len(sfens) - 1
	k := repetitionKey(sfens[last])
	at := []int{}
	for i, sf := range sfens {
		if repetitionKey(sf) == k {
			at = append(at, i)
		}
	}
	if len(at) < 4 {
		return Repetition{}, false
	}
	checker := repetitionChecker(sfens, at[len(at)-4], last)
	if checker == "" {
		return Repetition{Note: repetitionPlain}, true
	}
	return Repetition{Checker: checker, Note: perpetualNote(checker)}, true
}

// turnOf は SFEN の手番の欄（"b" / "w"）。
func turnOf(sfenStr string) string {
	f := strings.Fields(sfenStr)
	if len(f) < 2 {
		return "b"
	}
	return f[1]
}
