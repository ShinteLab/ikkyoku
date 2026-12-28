package main

import (
	"bufio"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/ShinteLab/ikkyoku"
	"github.com/ShinteLab/ikkyoku/recognize"
)

// defaultCell は「そのマスが変わった」と見なす、マスの内側で明るさが変わった画素の割合の既定（`ikkyoku.CellDiff`）。
//
// アプリの追従の速い経路（`followcam` の `cellChanged`）と同じ値。録画の実測（2026-10-06）で、指した手のマスは最小 0.72、
// ほかのマスは最大 0.077 だった。⚠️ **迷ったら敏感な側に倒すこと** —— 余分に拾っても詰めた動画が数秒長くなるだけだが、
// 見落とした変化は詰めた動画から消えて戻らない。JSON の `quiet`（変化と見なさなかったコマの分布）を見て詰める。
const defaultCell = 0.3

// defaultSettle は、盤の上の動きが止まってから何秒そのままなら「落ち着いた」と見なすかの既定。
//
// ⚠️ **1 つ前のコマとの差を変化にしないこと**（2026-12-07。実機の録画で踏んだ）。実物の盤を上から撮った中継では、
// 手・袖・影・照明の揺れで、盤の中は指していないあいだもほぼ毎コマ変わる（35 分の録画で 8,500 コマ中 4,745 コマが
// 「変化」になり、何も詰まらなかった）。変化は「落ち着いた盤から、マスの中身が変わったまま落ち着いた」ときだけにする。
const defaultSettle = time.Second

// defaultScene は「画面が切り替わったかもしれない」と見なす割合の既定（画面全体か、対局の盤の矩形の中）。
// 越えたら盤を探し直して、対局の盤がまだ映っているかを確かめる。画面全体には持ち時間の表示や字幕があるので、
// 小さな変化では確かめない。⚠️ **当て推量**（2026-10-11）。
const defaultScene = 0.3

// redetectEvery は、対局の盤が映っていないあいだ（と、まだ見つけていないあいだ）何秒ごとに盤を探すか。
const redetectEvery = 2.0

// agreeCells は、続けて見つけた 2 つの盤を「同じ位置」と見なす、各辺のずれの上限（マスの何個ぶんか）。
//
// ⚠️ **1 回見つけただけで対局の盤を決めないこと**（2026-12-10。実物の盤を撮った録画で踏んだ）。手が盤に掛かったコマでは、
// 盤の検出が手に引きずられてずれた矩形を返す。ずれたまま決めると、マスの区切りが隣のマスに掛かって指し手を読み違え、
// ずれが大きいと後で正しい位置に見つけた盤を「別の盤」と見なして、以後が「映らなくなった」のまま戻らない。
// 手は動くので、`redetectEvery` あけて 2 回続けて同じ位置に見つかれば、手は掛かっていないと見なす。
// `recognize.Signature.Matches`（マス 0.8 個ぶん）は「同じ盤か」を見分けるもので、マスの区切りが合うかには緩すぎる。
const agreeCells = 0.2

// sameLook は、同じ大きさ・位置に見つけた盤を対局の盤と見なす、色の分布の隔たり（`colorGap`）の上限。
//
// ⚠️ **位置と大きさだけで対局の盤と見なさないこと**（2026-12-10。朝日杯の録画で踏んだ）。大盤の寄りが対局の盤とほぼ同じ
// 矩形に映る中継があり、`recognize.Signature.Matches` だけでは大盤が「対局の盤が戻った」になって、解説の大盤がまるごと
// 残った。⚠️ 比べる相手は**最後に映っていた対局の盤**（`gameBoard.seen`。照明のゆっくりした変化に付いていく）。
// ikkyoku の追従が地色で落とさないのは、対局ごとに背景と照明が変わるからで、1 本の録画の中で比べる trim には当てはまらない。
const sameLook = 0.5

// 変化の理由（`Change.Why`）。
const (
	whyBoard  = "盤"
	whyHidden = "対局の盤が映らなくなった"
	whyBack   = "対局の盤が戻った"
)

// scan は動画を順に流し読みして、変化と見なしたコマを集め、残す区間を組む（1 段目）。
//
// **対局の盤は `-region`、無ければ最初に 2 回続けて同じ位置に見つけた盤**（2026-10-11。2 回続けては 2026-12-10。どちらもユーザーの判断。`agreeCells`）。⚠️ **それ以外の盤（大盤など）は測らない**
// —— 詰めた動画で大事なのは対局の盤面の流れで、大盤の解説の動きは要らない。対局の盤が映らなくなった瞬間と戻った瞬間だけを
// 残す（戻ったときは、映っていないあいだに指された手で盤が変わっているので、戻ったあとを `after` ぶん残す）。
// ⚠️ **最初に見つけた盤を対局の盤にするので、録画の頭が大盤だと誤る**（`-region` で渡す。決めた盤は画像に切り出して残す）。
//
// ⚠️ **持つのは 1 つ前のコマと今のコマと、盤の部分の写し 2 枚だけ**（動画を丸ごと展開しない）。
// ⚠️ **1 つ前のコマとの比べは動画の境目をまたいで続ける**（分けて録ったあいだに盤が変わっていれば、それも変化）。
func scan(o options, inputs []Input) (Plan, error) {
	if o.stderr == nil {
		o.stderr = io.Discard
	}
	p := Plan{Inputs: inputs, Before: o.before.Seconds(), After: o.after.Seconds(), FPS: o.fps,
		Cell: o.cell, Settle: o.settle.Seconds(), Scene: o.scene, Switch: o.switchKeep.Seconds(), Quiet: newHistogram()}
	step := 1 / o.fps
	sw := o.switchKeep.Seconds()
	var prev *image.RGBA
	// g は対局の盤（見つけるまで空）。visible は今それが映っているか。
	g := gameBoard{detect: o.detect, scene: o.scene}
	game := &g.sig
	visible := false
	// candidate は対局の盤を決める前に、前に探したときに見つけた盤（無ければ空。`agreeCells`）。
	var candidate recognize.Signature
	// w は対局の盤のマスの見張り。pending は変わり始めて、まだ落ち着いていない変化（無ければ nil）。
	w := newBoardWatch(o.cell, int(math.Ceil(o.settle.Seconds()*o.fps)))
	var pending *Change
	// flush は変わり始めていた変化を、at（つないだ録画の中の秒）まで残すものとして記録する。
	flush := func(at float64) {
		if pending == nil {
			return
		}
		pending.After = at - pending.At + p.After
		p.Changes = append(p.Changes, *pending)
		pending = nil
	}
	if !o.fixed.Empty() && len(inputs) > 0 {
		*game = recognize.Signature{Frame: image.Rect(0, 0, inputs[0].Width, inputs[0].Height), Board: o.fixed}
		w.setBoard(o.fixed)
		visible = true
		p.Boards = append(p.Boards, BoardNote{File: inputs[0].File, Rect: o.fixed, How: "region"})
	}
	// pendingRegion は -region の対局の盤を、最初のコマで画像にして知らせるか。
	pendingRegion := !o.fixed.Empty()
	// 進み具合（全体のコマ数は、各動画の長さ × 1 秒あたりに見るコマ数の合計）。
	totalFrames := 0.0
	for _, in := range inputs {
		totalFrames += math.Ceil(in.Duration * o.fps)
	}
	done := 0.0
	prog := newProgress(o.stderr, "1 段目（変化を探す）", totalFrames, func() string {
		return fmt.Sprintf("（%d / %d コマ・変化 %d 回）", int(done), int(totalFrames), len(p.Changes))
	})
	o.progress = prog
	for _, in := range inputs {
		frame := image.Rect(0, 0, in.Width, in.Height)
		// ⚠️ **画面の大きさが違う動画に変わったら、対局の盤を大きさの比で引き伸ばす**（探し直すと大盤を拾いうる）。
		if !game.Board.Empty() && !game.Frame.Eq(frame) {
			*game = recognize.Signature{Frame: frame, Board: scaleRect(game.Board, game.Frame, frame)}
			g.seen = nil // 前の大きさの画面の盤は比べられない
			w.setBoard(game.Board)
			p.Boards = append(p.Boards, BoardNote{File: in.File, Rect: game.Board, How: "scaled"})
		}
		lastTry := -redetectEvery
		prog.logf("%s を読みます（%dx%d・%s）\n", in.File, in.Width, in.Height, seconds(in.Duration))
		err := decodeFrames(o.ffmpeg, in, o.fps, func(cur *image.RGBA, t float64) error {
			defer func() {
				prev = cur // ⚠️ バッファは decodeFrames が入れ替えて使い回す
				if visible {
					g.remember(cur)
				}
				done++
				prog.set(done)
			}()
			if pendingRegion {
				pendingRegion = false
				reportBoard(o, cur, game.Board)
			}
			at := in.Offset + t
			add := func(c Change, before, after float64) {
				c.File, c.Time, c.At, c.Before, c.After = in.File, t, at, before, after
				p.Changes = append(p.Changes, c)
			}
			// まだ対局の盤を決めていない: 2 回続けて同じ位置に見つけたらそれにする（それまでは何も残さない）。
			if game.Board.Empty() {
				if t-lastTry < redetectEvery {
					return nil
				}
				lastTry = t
				r, err := o.detect(cur)
				if err != nil {
					candidate = recognize.Signature{} // ⚠️ 続けて見つけたときだけ決める
					return nil
				}
				found := recognize.Signature{Frame: frame, Board: r.Rect}
				if !sameSpot(candidate, found) {
					if !candidate.Board.Empty() {
						prog.logf("  %s: 盤の位置が前に見つけたときと違うので、まだ決めません %v → %v\n", seconds(t), candidate.Board, r.Rect)
					}
					candidate = found
					return nil
				}
				// 決めるのは後のほう（今のコマ。手が掛かっていないと見なしたコマから比べ始める）。
				*game, visible = found, true
				w.setBoard(r.Rect)
				w.reset(cur)
				p.Boards = append(p.Boards, BoardNote{File: in.File, Time: t, Rect: r.Rect, Confidence: r.Confidence, How: "detect"})
				prog.logf("  %s: 対局の盤を決めました %v（信頼度 %.2f）\n", seconds(t), r.Rect, r.Confidence)
				reportBoard(o, cur, r.Rect)
				return nil
			}
			// 対局の盤が映っていない: 探して、戻ったら残す。
			if !visible {
				if t-lastTry < redetectEvery {
					return nil
				}
				lastTry = t
				if g.shows(cur) {
					visible = true
					w.reset(cur) // 戻った盤から比べ直す（映っていないあいだに指された手は、この変化が残す）
					// 戻ったのは前に探したときより後なので、前は探す間隔ぶん余分に残す。
					add(Change{Board: -1, Scene: -1, Why: whyBack}, sw+redetectEvery, p.After)
				}
				return nil
			}
			if prev == nil {
				w.reset(cur)
				return nil
			}
			c := Change{Board: -1, Scene: -1}
			s, ok := ikkyoku.FrameDiff(prev, cur, frame)
			if ok {
				c.Scene = s
			}
			if d, ok := ikkyoku.FrameDiff(prev, cur, game.Board); ok {
				c.Board = d
			}
			// 大きく変わったら（比べられないときも）、対局の盤がまだ映っているかを確かめる。
			if !ok || c.Scene >= o.scene || c.Board >= o.scene {
				if !g.shows(cur) {
					visible, lastTry = false, t
					flush(at) // 変わり始めていたなら、それも残す
					c.Why = whyHidden
					add(c, sw, sw)
					return nil
				}
			}
			// マスごとに、落ち着いた盤と比べる（1 つ前のコマとの差は「まだ動いているか」にだけ使う）。
			c.Why = whyBoard
			switch w.step(prev, cur) {
			case watchLost:
				// ⚠️ **比べられないときは変化に倒す**（大きさの違う動画に変わった）。
				flush(at)
				add(c, p.Before, p.After)
			case watchQuiet:
				// 落ち着いた盤に戻った（手が掛かって離れただけ）。変わり始めたことは忘れる。
				pending = nil
				p.Quiet.add(w.largest)
			case watchStart:
				c.File, c.Time, c.At, c.Before = in.File, t, at, p.Before
				pending = &c
			case watchSettled:
				if pending == nil {
					c.File, c.Time, c.At, c.Before = in.File, t, at, p.Before
					pending = &c
				}
				pending.Cells, pending.Settled = w.changed, at
				flush(at)
			}
			return nil
		})
		if err != nil {
			prog.breakLine()
			return Plan{}, err
		}
	}
	// 変わり始めたまま録画が終わった: 見落とすより残す。
	if n := len(inputs); n > 0 {
		flush(inputs[n-1].Offset + inputs[n-1].Duration)
	}
	prog.finish()
	if game.Board.Empty() {
		fmt.Fprintln(o.stderr, "⚠ 盤が一度も見つかりませんでした（-region で盤の位置を渡してください）")
	}
	p.Segments, p.Kept = buildSegments(inputs, p.Changes, step)
	last := inputs[len(inputs)-1]
	p.Total = last.Offset + last.Duration
	return p, nil
}

// reportBoard は対局の盤を決めたコマを、選んだ矩形を赤い枠で囲んだ画像にして残し、**その場所を標準出力に出す**（2026-10-11）。
//
// 処理を待って詰めた動画を見たら全然違う盤だった、を避けるため。人は処理が始まってすぐにこの画像を見て、対局の盤を
// 選べているかを確かめる（問い合わせはしない。違っていたら止めて `-region` で渡し直す）。⚠️ **コマ全体を残す**
// （盤の部分だけだと、画面のどの盤を選んだのかが分からない）。残せなくても処理は止めない。
func reportBoard(o options, img *image.RGBA, rect image.Rectangle) {
	if o.boardImage == "" {
		return
	}
	out := image.NewRGBA(img.Bounds())
	copy(out.Pix, img.Pix)
	outline(out, rect, 4, color.RGBA{255, 0, 0, 255})
	if err := savePNG(o.boardImage, out); err != nil {
		o.progress.logf("  ⚠ 対局の盤の画像を残せません: %v\n", err)
		return
	}
	path := o.boardImage
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	// 進み具合の行（標準エラー）の途中に出ると読めないので、先に改行させる。
	o.progress.breakLine()
	fmt.Fprintf(o.stdout, "対局の盤: %s\n", path)
}

// outline は img の rect のまわりに太さ w の枠を描く（はみ出した部分は描かない）。
func outline(img *image.RGBA, rect image.Rectangle, w int, c color.RGBA) {
	outer := rect.Inset(-w).Intersect(img.Bounds())
	for y := outer.Min.Y; y < outer.Max.Y; y++ {
		for x := outer.Min.X; x < outer.Max.X; x++ {
			if !image.Pt(x, y).In(rect) {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

// gameBoard は対局の盤と、それが映っているかの見分け方。
type gameBoard struct {
	detect detector
	scene  float64
	sig    recognize.Signature
	// seen は最後に対局の盤が映っていたコマの、盤の矩形の部分の写し（盤を探せないときの比べる相手）。
	seen *image.RGBA
}

// shows は、今のコマに対局の盤が映っているかを返す。
//
//   - 盤が見つかれば、対局の盤と同じ大きさ・位置か（ikkyoku の追従と同じ `recognize.Signature.Matches`）。
//     **違う盤（大盤など）なら映っていない**。⚠️ **同じ大きさ・位置でも、最後に映っていたときの盤の部分と色の分布が
//     違えば映っていない**（`looksSame`。大盤の寄りが対局の盤とほぼ同じ矩形に映る中継がある）
//   - ⚠️ **盤が見つからなければ、最後に映っていたときの盤の部分と見比べる**（`seen`）。盤の検出が苦手な画面
//     （だから `-region` を渡した）で、一度「映っていない」になったら二度と戻らない、を防ぐ。見比べて大きく違わなければ映っている
func (g *gameBoard) shows(img *image.RGBA) bool {
	if r, err := g.detect(img); err == nil {
		same, _ := g.sig.Matches(recognize.Signature{Frame: img.Bounds(), Board: r.Rect})
		return same && g.looksSame(img)
	}
	if g.seen == nil {
		return false
	}
	cur, ok := img.SubImage(g.sig.Board).(*image.RGBA)
	if !ok {
		return false
	}
	d, ok := ikkyoku.FrameDiff(g.seen, cur, g.sig.Board)
	return ok && d < g.scene
}

// looksSame は、今のコマの対局の盤の矩形の部分が、最後に映っていたときの盤の部分（`seen`）と同じ見た目かを返す
// （色の分布の隔たりが `sameLook` 未満。`colorGap`）。比べる相手が無ければ true（位置と大きさだけで決める）。
func (g *gameBoard) looksSame(img *image.RGBA) bool {
	if g.seen == nil {
		return true
	}
	gap, ok := colorGap(g.seen, img, g.sig.Board)
	return !ok || gap < sameLook
}

// remember は対局の盤が映っているコマの、盤の矩形の部分を写して持つ（バッファは使い回す）。
func (g *gameBoard) remember(img *image.RGBA) {
	copyRect(&g.seen, img, g.sig.Board)
}

// copyRect は img の rect の部分を *dst へ写す（*dst の矩形が違えば作り直し、同じならバッファを使い回す）。
// rect が画面の外なら何もしない。
func copyRect(dst **image.RGBA, img *image.RGBA, rect image.Rectangle) {
	r := rect.Intersect(img.Bounds())
	if r.Empty() {
		return
	}
	if *dst == nil || !(*dst).Rect.Eq(r) {
		*dst = image.NewRGBA(r)
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		src := img.Pix[img.PixOffset(r.Min.X, y):img.PixOffset(r.Max.X, y)]
		copy((*dst).Pix[(*dst).PixOffset(r.Min.X, y):], src)
	}
}

// boardWatch は対局の盤のマスを見張り、**「落ち着いた盤から、マスの中身が変わったまま落ち着いた」**ときを見つける（2026-12-07）。
//
// ⚠️ **1 つ前のコマとの差を変化にしないこと**（`defaultSettle`。実物の盤を撮った中継では、手・袖・影でほぼ毎コマ変わる）。
// 持つのは**落ち着いた盤の写し 1 枚**（`ref`）だけで、今のコマをそれと**マスごとに**比べる（`ikkyoku.CellDiff`。露出の揺れを
// 打ち消し、マスの縁は見ない）。1 つ前のコマとの比べは「まだ動いているか」にだけ使う。
//   - 落ち着いた盤と違うマスが出たら「変わり始めた」（`watchStart`）。変化の時刻はここ（手が盤に掛かった瞬間）
//   - 違うマスがあるまま、どのマスも need コマ続けて動かなかったら「落ち着いた」（`watchSettled`）。写しを今のコマにする
//   - 違うマスが無くなったら（手が掛かって離れただけ）、変わり始めたことは忘れる（`watchQuiet`）
//
// ⚠️ **違うマスが無いまま落ち着いているあいだは、写しを今のコマに替え続ける**（照明のゆっくりした変化に付いていく）。
type boardWatch struct {
	cell  float64
	need  int
	board image.Rectangle
	cells []image.Rectangle
	ref   *image.RGBA
	// still はどのマスも動かなかったコマが何コマ続いているか。differs は今、落ち着いた盤と違うマスがあるか。
	still   int
	differs bool
	// changed は直近の step で落ち着いた盤と違ったマス（画面の左上から行ごとに 0〜80）。
	// largest は直近の step で、落ち着いた盤と比べたマスの割合の最大（`quiet` の材料）。
	changed []int
	largest float64
}

// watchEvent は boardWatch.step の答え。
type watchEvent int

const (
	// watchQuiet は落ち着いた盤と同じ。
	watchQuiet watchEvent = iota
	// watchMoving は落ち着いた盤と違うマスがあり、まだ動いている（変わり始めたのは前のコマ）。
	watchMoving
	// watchStart はこのコマで、落ち着いた盤と違うマスが出た。
	watchStart
	// watchSettled は違うマスがあるまま落ち着いた（変化。changed がそのマス）。
	watchSettled
	// watchLost は比べられなかった（大きさの違う動画に変わった・写しが無い）。写しは今のコマに替えた。
	watchLost
)

// newBoardWatch は、マスの割合 cell 以上を「変わった」、need コマ（1 以上）動かなければ「落ち着いた」と見なす見張りを作る。
func newBoardWatch(cell float64, need int) *boardWatch {
	return &boardWatch{cell: cell, need: max(need, 1)}
}

// setBoard は見張る盤を決める（9×9 に等分してマスにする）。写しは捨てる（次の step は watchLost）。
func (w *boardWatch) setBoard(board image.Rectangle) {
	w.board, w.ref = board, nil
	w.cells = w.cells[:0]
	for r := range 9 {
		for c := range 9 {
			w.cells = append(w.cells, image.Rect(
				board.Min.X+board.Dx()*c/9, board.Min.Y+board.Dy()*r/9,
				board.Min.X+board.Dx()*(c+1)/9, board.Min.Y+board.Dy()*(r+1)/9))
		}
	}
}

// reset は今のコマを落ち着いた盤にする（盤を決めた・戻ったとき）。
func (w *boardWatch) reset(cur *image.RGBA) {
	copyRect(&w.ref, cur, w.board)
	w.still, w.differs = 0, false
}

// step は 1 つ前のコマ prev と今のコマ cur を見て、どうなったかを返す。
func (w *boardWatch) step(prev, cur *image.RGBA) watchEvent {
	w.changed, w.largest = nil, 0
	lost := func() watchEvent {
		w.reset(cur)
		return watchLost
	}
	if w.ref == nil || !prev.Bounds().Eq(cur.Bounds()) {
		return lost()
	}
	a, b := prev.SubImage(w.board), cur.SubImage(w.board)
	moved, ok := ikkyoku.CellDiff(a, b, w.cells, w.board)
	if !ok {
		return lost()
	}
	diff, ok := ikkyoku.CellDiff(w.ref, b, w.cells, w.board)
	if !ok {
		return lost()
	}
	if slices.ContainsFunc(moved, func(v float64) bool { return v >= w.cell }) {
		w.still = 0
	} else {
		w.still++
	}
	for i, v := range diff {
		w.largest = max(w.largest, v)
		if v >= w.cell {
			w.changed = append(w.changed, i)
		}
	}
	settled := w.still >= w.need
	if len(w.changed) == 0 {
		w.differs = false
		if settled {
			copyRect(&w.ref, cur, w.board)
		}
		return watchQuiet
	}
	if settled {
		copyRect(&w.ref, cur, w.board)
		w.differs = false
		return watchSettled
	}
	if w.differs {
		return watchMoving
	}
	w.differs = true
	return watchStart
}

// colorGap は 2 枚の画像の rect の中の**色の分布の隔たり**（0〜1）を返す。RGB を各 8 段に分けた 512 区分の
// ヒストグラム（2 画素おきに数える）の、重ならない割合（1 − 各区分の小さいほうの和）。ok が false なのは、
// rect がどちらかの画像の外で比べられなかったとき。
//
// 駒の位置を見ないので、映っていないあいだに何手か指されて駒が動いても隔たりはほとんど変わらない。駒と盤の色が
// 違う盤（大盤）は大きく隔たる。
func colorGap(a, b *image.RGBA, rect image.Rectangle) (float64, bool) {
	if !rect.In(a.Bounds()) || !rect.In(b.Bounds()) || rect.Empty() {
		return 0, false
	}
	var ha, hb [512]int
	n := 0
	for y := rect.Min.Y; y < rect.Max.Y; y += 2 {
		for x := rect.Min.X; x < rect.Max.X; x += 2 {
			ha[colorBin(a, x, y)]++
			hb[colorBin(b, x, y)]++
			n++
		}
	}
	common := 0
	for i := range ha {
		common += min(ha[i], hb[i])
	}
	return 1 - float64(common)/float64(n), true
}

// colorBin は (x, y) の画素の色の区分（RGB の上位 3 ビットずつ）。
func colorBin(img *image.RGBA, x, y int) int {
	p := img.Pix[img.PixOffset(x, y):]
	return int(p[0]>>5)<<6 | int(p[1]>>5)<<3 | int(p[2]>>5)
}

// sameSpot は、続けて見つけた 2 つの盤が同じ画面の大きさで、各辺のずれがマス `agreeCells` 個ぶん以内かを返す
// （a が空なら false）。マスの大きさは a の盤の短い辺の 9 分の 1。
func sameSpot(a, b recognize.Signature) bool {
	if a.Board.Empty() || b.Board.Empty() || !a.Frame.Eq(b.Frame) {
		return false
	}
	tol := float64(min(a.Board.Dx(), a.Board.Dy())) / 9 * agreeCells
	for _, d := range []int{
		a.Board.Min.X - b.Board.Min.X, a.Board.Min.Y - b.Board.Min.Y,
		a.Board.Max.X - b.Board.Max.X, a.Board.Max.Y - b.Board.Max.Y,
	} {
		if math.Abs(float64(d)) > tol {
			return false
		}
	}
	return true
}

// detector は盤を探す関数（既定は `recognize.DetectRegion`。テストで差し替える）。
type detector func(img image.Image) (recognize.BoardRegion, error)

// scaleRect は from の大きさの画面での矩形 r を、to の大きさの画面へ比で写す。
func scaleRect(r, from, to image.Rectangle) image.Rectangle {
	if from.Dx() <= 0 || from.Dy() <= 0 {
		return r
	}
	sx := float64(to.Dx()) / float64(from.Dx())
	sy := float64(to.Dy()) / float64(from.Dy())
	return image.Rect(int(float64(r.Min.X)*sx), int(float64(r.Min.Y)*sy), int(float64(r.Max.X)*sx), int(float64(r.Max.Y)*sy))
}

// decodeFrames は ffmpeg に動画をデコードさせ、1 秒 fps コマの RGBA を順に fn へ渡す（t はその動画の中の秒）。
//
// ⚠️ **バッファは 2 つだけ使い回す**（fn には呼ぶたびに入れ替えて渡すので、fn が 1 つ前のコマを持っていても壊れない）。
func decodeFrames(ffmpeg string, in Input, fps float64, fn func(img *image.RGBA, t float64) error) error {
	cmd := exec.Command(ffmpeg, "-v", "error", "-nostdin", "-i", in.File, "-map", "0:v:0",
		"-vf", "fps="+strconv.FormatFloat(fps, 'f', -1, 64), "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("ffmpeg を起動できません（ffmpeg はありますか）: %w", err)
	}
	r := bufio.NewReaderSize(out, 1<<20)
	size := in.Width * in.Height * 4
	bufs := [2]*image.RGBA{
		{Pix: make([]byte, size), Stride: in.Width * 4, Rect: image.Rect(0, 0, in.Width, in.Height)},
		{Pix: make([]byte, size), Stride: in.Width * 4, Rect: image.Rect(0, 0, in.Width, in.Height)},
	}
	var ferr error
	for k := 0; ; k++ {
		img := bufs[k%2]
		if _, err := io.ReadFull(r, img.Pix); err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				ferr = err
			}
			break
		}
		if ferr = fn(img, float64(k)/fps); ferr != nil {
			break
		}
	}
	if ferr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return ferr
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%s を ffmpeg で読めません: %w", in.File, err)
	}
	return nil
}
