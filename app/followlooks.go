package app

// 動いていない駒の見た目で、追っている盤かを確かめる（2026-12-10。`followLooksOther`）。
//
// **実機の症状**（朝日杯の中継の録画 `asahi-1-trim-1.mp4` の 6 分前後）: スタジオの大盤（解説用。平たい白い駒）に
// カメラが寄り、画面に占める大きさと位置が対局の盤（木の駒の盤面の絵）とほぼ同じになった。`recognize.Signature` の
// 大きさと位置の比べを通り、解説者が並べた変化（▲2五桂 △同桂 ▲同飛 △2四歩 ▲2六飛）を本譜に足した。
// 大盤は**将棋の局面としては矛盾しない**（今の局面から並べ始める）ので、盤面の読みだけでは弾けない。
//
// **画像の証拠**: 同じ盤の絵なら、比べる相手の 1 枚から**動いていない駒は見た目もほとんど変わらない**
// （`ikkyoku.PieceSimilarity` は明るさを正規化した相互相関なので、露出の揺れにも強い）。大盤は駒の絵がまるごと違い、
// 盤の位置もずれるので、局面では動いていない駒のマスまで軒並み似ていない。比べる相手が何手前でも、動いていない駒は
// 変わらないので数えられる。
//
// ⚠️ **速い経路の変わったマス（`Shot.Cells`）では決めない**（再生で、大盤の 1 枚でも動いていない駒の半分ほどしか
// 「変わった」に入らなかった。あちらは手を見つけるための粗いふるい）。
// ⚠️ **ヒントであって動作条件ではない**（設計原則1）。比べる相手の 1 枚が無い・測れない 1 枚では見ない（通す）。
// ⚠️ **数えるのは、比べる相手の局面と今読んだ盤で同じ駒が同じマスに居ると読めたマスだけ**（手や頭が被ったマス・読み違えた
// マスは入らない）。⚠️ **直前の手の色付けのマス（extra）は数えない**（ゲーム画面は駒が動かなくても色が変わる）。

import (
	"fmt"

	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/position"
)

const (
	// lookSameMin は、動いていない駒が「同じ見た目」と言える近さの下限（`ikkyoku.PieceSimilarity`）。
	// 同じ盤の絵の同じ駒は 0.95 前後（動画の圧縮の揺れだけ）。成・不成の比べで、動いた同じ駒が 0.92〜0.99。
	lookSameMin = 0.70
	// lookOtherMin は「別の盤」と見なすのに要る、似ていない動いていない駒の数（下限）。
	lookOtherMin = 6
	// lookOtherShare は「別の盤」と見なす、測れた動いていない駒のうち似ていない割合（以上）。
	lookOtherShare = 0.5
)

// followLooksOther は、81 マスで読んだ 1 枚 shot が**比べる相手の 1 枚と同じ盤の絵に見えない**なら、理由を返す
// （見えるなら空）。動いていない駒の見た目を比べる相手の 1 枚と比べる（`FollowCamera.ComparePieces`）。
func (f *follower) followLooksOther(shot followcam.Shot) string {
	if shot.Cells == nil || shot.SFEN == "" {
		return "" // 比べる相手の 1 枚が無い（変わったマスを測っていない）
	}
	cam := f.host.hostCamera()
	if cam == nil {
		return ""
	}
	board, _, unseen, _, err := f.src.followFrame(shot.SFEN, shot.CellConfidence, shot.CellHidden)
	if err != nil || board == nil {
		return ""
	}
	base, _, extra, ok := f.followFromBase()
	if !ok || base == nil || base.Board == nil {
		return ""
	}
	cells := followLookCells(base.Board, board, extra, unseen)
	if len(cells) < lookOtherMin {
		return ""
	}
	rotated := f.src.followRotated()
	pairs := make([]followcam.CellPair, 0, len(cells))
	for _, i := range cells {
		if rotated {
			i = 80 - i // 解析の向き → 撮った画像の向き
		}
		pairs = append(pairs, followcam.CellPair{From: i, To: i})
	}
	n, low := followLookLow(cam.ComparePieces(pairs))
	if low >= lookOtherMin && float64(low) >= lookOtherShare*float64(n) {
		return fmt.Sprintf("動いていない駒の見た目が違います（%d マスのうち %d マス）", n, low)
	}
	return ""
}

// followLookCells は、比べる相手の盤 base と今読んだ盤 got で**同じ駒が同じマスに居るマス**（解析の向きの番号）を返す。
// extra（色付け）と unseen（被って見えない）は入れない。
func followLookCells(base, got *position.Board, extra, unseen *position.CellMask) []int {
	var out []int
	for r := 0; r < 9; r++ {
		for fl := 0; fl < 9; fl++ {
			if (extra != nil && extra[r][fl]) || (unseen != nil && unseen[r][fl]) {
				continue
			}
			was, err1 := base.At(r, fl)
			now, err2 := got.At(r, fl)
			if err1 != nil || err2 != nil || was.IsEmpty() || was != now {
				continue
			}
			out = append(out, r*9+fl)
		}
	}
	return out
}

// followLookLow は近さ sims のうち、測れた数 n と、そのうち `lookSameMin` に届かない数 low を返す（測れない -1 は数えない）。
func followLookLow(sims []float64) (n, low int) {
	for _, v := range sims {
		if v <= -1 {
			continue
		}
		n++
		if v < lookSameMin {
			low++
		}
	}
	return n, low
}
