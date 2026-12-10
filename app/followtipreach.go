package app

// 差し替えた局面に、先端から手を足しても（手番だけ違って）行き着くか（2026-12-10。`followTipReaches`）。

import (
	"context"
	"strings"
	"time"

	"github.com/ShinteLab/ikkyoku/position"
)

// followTipReachTimeout は先端から差し替えた盤へ繋ぐ探索の時間の上限（厳密一致だけなので普通は数ミリ秒）。
const followTipReachTimeout = 300 * time.Millisecond

// followTipReaches は、**差し替えた局面 alt に、先端 tip から手を足して、手番だけ違う局面（盤も駒台も同じ）に行き着くか**を返す。
//
// **実機の症状**（朝日杯の中継の録画の 53〜57 手目）: ▲4六角打 △2四角打 ▲同角 △同銀 ▲4六角打 と進んだ。△2四角打 は
// 正しく足していたが、大盤と解説の画面のあいだに 3 手進み、戻った 1 枚は「△2四角打 を △2四銀（1三 → 2四）に差し替える」と
// 盤も駒台も同じになる（違うのは手番だけ）。速い経路は先端から 2 手までしか探さないので先端からは説明が付かないと見て、
// 正しい △2四角打 を差し替え、手番が 1 つずれた（次の △3四金 ▲6五桂 を ▲6五桂 △3四金 の順で足した）。
// 差し替えは**足し済みの推測の手が撮った盤と食い違っているとき**のためのもので、先端に手を足して同じ盤になるなら、
// 推測の手は盤と食い違っていない（`reachedFromTip` と同じ考え。あちらは手番まで同じ局面を見る）。
// 手番まで同じなら `reachedFromTip` が見ている。こちらは手番だけ違う形（盤からは手番が決まらない。設計原則 5）。
// ⚠️ **駒台まで同じであること**（盤だけだと、持ち駒の歩を打って同じ形を作れてしまう。△2五桂 の盤に ▲2六歩打 △2四歩打 ▲2五歩 △同歩
// で行き着く）。⚠️ **厳密一致だけ**（修復で合わせない）。
// ⚠️ **足す手が全部「取る手か打つ手」の手順だけ数える**（`followExchange`。駒の取り合いで盤が元の形に戻る形）。取らずに動く手を
// 挟むと、行って戻る手待ちで大抵の盤に行き着いてしまう（▲4八飛 を推測で足したあと ▲7六歩 の 1 枚が、先端から
// △5二金 ▲2八飛 △6一金 ▲7六歩 で行き着く。差し替えの [7g7f] が正しい）。
func followTipReaches(tip, alt *position.Position) bool {
	if tip == nil || alt == nil {
		return false
	}
	want := followHandsKey(alt)
	if want == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), followTipReachTimeout)
	defer cancel()
	r, err := position.Connect(ctx, tip, alt.Board, position.ConnectOptions{MaxDepth: position.DefaultMaxDepth})
	if err != nil || r.Stop != position.StopFound {
		return false
	}
	for _, sol := range r.Solutions {
		if !followExchange(tip, sol) {
			continue
		}
		if end, ok := followReplay(tip, sol); ok && end.Turn != alt.Turn && followHandsKey(end) == want {
			return true
		}
	}
	return false
}

// followExchange は from から手順 moves の**どの手も、取る手か打つ手か**を返す（指せなければ偽）。
func followExchange(from *position.Position, moves []string) bool {
	p := from.Clone()
	for _, m := range moves {
		if len(m) < 4 {
			return false
		}
		if m[1] != '*' {
			r, f := int(m[3]-'a'), 9-int(m[2]-'0')
			c, err := p.Board.At(r, f)
			if err != nil || c.IsEmpty() {
				return false
			}
		}
		if p.ApplyMove(m) != nil {
			return false
		}
	}
	return len(moves) > 0
}

// followHandsKey は局面 p の**盤と駒台**の鍵（手番と手数は除く）。組めなければ空。
func followHandsKey(p *position.Position) string {
	got, err := p.SFEN()
	if err != nil {
		return ""
	}
	f := strings.Fields(got)
	if len(f) < 3 {
		return ""
	}
	return f[0] + " " + f[2]
}
