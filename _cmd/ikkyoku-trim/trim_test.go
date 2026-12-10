package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ShinteLab/ikkyoku/recognize"
)

// ⚠️ **ディレクトリは中の動画ファイルを名前の順に並べ、書き出した動画（-trim）・動画でないもの・サブディレクトリは拾わないこと**。
// 並べたファイルは渡した順のまま（2026-10-11。録画ソフトが 1 時間を超えると分けて録るため）。
func TestExpandInputs(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"2026-10-11 10-00-00.mkv", "2026-10-11 09-00-00.mp4", "rec-trim.mp4", "memo.txt"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644)
	}
	os.Mkdir(filepath.Join(dir, "sub.mp4"), 0o755)

	got, err := expandInputs([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, "2026-10-11 09-00-00.mp4"), filepath.Join(dir, "2026-10-11 10-00-00.mkv")}
	if !slices.Equal(got, want) {
		t.Errorf("expandInputs(dir) = %v, want %v", got, want)
	}

	files := []string{filepath.Join(dir, "2026-10-11 10-00-00.mkv"), filepath.Join(dir, "2026-10-11 09-00-00.mp4")}
	if got, _ := expandInputs(files); !slices.Equal(got, files) {
		t.Errorf("並べたファイルの順が変わりました: %v", got)
	}
	if _, err := expandInputs([]string{t.TempDir()}); err == nil {
		t.Errorf("動画の無いディレクトリでエラーになりません")
	}
}

// ⚠️ **変化の前後を残し、重なる区間はまとめ、つないだ録画の外は切り、動画の境目で分けること**。
func TestBuildSegments(t *testing.T) {
	inputs := []Input{{File: "a", Duration: 10, Offset: 0}, {File: "b", Duration: 10, Offset: 10}}
	changes := []Change{{At: 5, Before: 1, After: 1}, {At: 5.5, Before: 1, After: 1}, {At: 9.5, Before: 1, After: 1}, {At: 19.9, Before: 1, After: 1}}
	segs, kept := buildSegments(inputs, changes, 0.25)
	want := []Segment{
		{File: "a", Start: 3.75, End: 6.5}, // 5 と 5.5 はまとまる
		{File: "a", Start: 8.25, End: 10},  // 9.5 は境目をまたぐ
		{File: "b", Start: 0, End: 0.5},
		{File: "b", Start: 8.65, End: 10}, // 19.9 は録画の終わりで切る
	}
	if len(segs) != len(want) {
		t.Fatalf("segments = %+v, want %+v", segs, want)
	}
	for i := range want {
		if segs[i].File != want[i].File || math.Abs(segs[i].Start-want[i].Start) > 1e-9 || math.Abs(segs[i].End-want[i].End) > 1e-9 {
			t.Errorf("segments[%d] = %+v, want %+v", i, segs[i], want[i])
		}
	}
	if math.Abs(kept-(2.75+2.25+1.35)) > 1e-9 {
		t.Errorf("kept = %v", kept)
	}
}

func TestParseProbe(t *testing.T) {
	b := []byte(`{"streams":[{"width":1920,"height":1080,"avg_frame_rate":"30000/1001","r_frame_rate":"30/1"}],
		"format":{"duration":"3600.5","start_time":"1.4"}}`)
	in, err := parseProbe("x.ts", b)
	if err != nil {
		t.Fatal(err)
	}
	if in.Width != 1920 || in.Height != 1080 || in.Duration != 3600.5 || in.StartTime != 1.4 || math.Abs(in.FrameRate-29.97) > 0.01 {
		t.Errorf("parseProbe = %+v", in)
	}
	if _, err := parseProbe("y", []byte(`{"streams":[],"format":{"duration":"1"}}`)); err == nil {
		t.Errorf("映像の無い動画でエラーになりません")
	}
}

// ⚠️ **変化ごとの前後の長さが違っても、始まりの順に並べてまとめること**（後の変化の区間が前から始まりうる。
// 対局の盤が戻ったときは前を長めに残す）。
func TestBuildSegmentsSortsSpans(t *testing.T) {
	inputs := []Input{{File: "a", Duration: 20}}
	changes := []Change{{At: 5, Before: 1, After: 1}, {At: 9, Before: 6, After: 1}}
	segs, _ := buildSegments(inputs, changes, 0.25)
	if len(segs) != 1 || math.Abs(segs[0].Start-2.75) > 1e-9 || math.Abs(segs[0].End-10) > 1e-9 {
		t.Errorf("segments = %+v, want [{a 2.75 10}]", segs)
	}
}

// ⚠️ **区間の時刻に動画の最初の時刻を足し、大きさの違う動画は最初の動画に合わせてつなぐこと**。
func TestCutArgs(t *testing.T) {
	p := Plan{
		Inputs: []Input{
			{File: "a.mp4", Width: 1920, Height: 1080, FrameRate: 30},
			{File: "skip.mp4", Width: 1920, Height: 1080, FrameRate: 30},
			{File: "b.ts", Width: 1280, Height: 720, FrameRate: 60, StartTime: 1.5},
		},
		Segments: []Segment{{File: "a.mp4", Start: 1, End: 2}, {File: "a.mp4", Start: 5, End: 6}, {File: "b.ts", Start: 0, End: 3}},
	}
	script, args, err := cutArgs(p, "out.mp4", 12)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []string{
		"[0:v]select='between(t,1.000,2.000)+between(t,5.000,6.000)',setpts=N/(30)/TB[v0]",
		"[1:v]select='between(t,1.500,4.500)',setpts=N/(60)/TB,scale=1920:1080,setsar=1[v1]",
		"[v0][v1]concat=n=2:v=1:a=0[out]",
	} {
		if !strings.Contains(script, e) {
			t.Errorf("フィルタに %q がありません:\n%s", e, script)
		}
	}
	if slices.Contains(args, "skip.mp4") {
		t.Errorf("区間の無い動画を読んでいます: %v", args)
	}
	if args[len(args)-1] != "out.mp4" {
		t.Errorf("最後が書き出す先ではありません: %v", args)
	}
}

// ⚠️ **分けて録った 2 本を 1 本の続いた録画として詰め、変化の前後だけの 1 本を書き出すこと**（ffmpeg が無ければ飛ばす）。
//
// 1 本目は 3 秒で黒い四角が出る。2 本目は最初から黒い四角があり（境目で盤は変わらない）、2 秒で白い四角が出る。
// つないだ録画の 3 秒と 8 秒が変化で、前後 1 秒ずつ残す。
func TestTrimEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg がありません")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe がありません")
	}
	dir := t.TempDir()
	box := "drawbox=x=40:y=40:w=60:h=60:color=black:t=fill"
	make := func(name, vf string) {
		cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=c=gray:s=320x240:r=10:d=6",
			"-vf", vf, "-c:v", "libx264", "-pix_fmt", "yuv420p", filepath.Join(dir, name))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v\n%s", err, out)
		}
	}
	make("2026-10-11 09-00-00.mp4", box+":enable='gte(t,3)'")
	make("2026-10-11 10-00-00.mp4", box+",drawbox=x=200:y=120:w=60:h=60:color=white:t=fill:enable='gte(t,2)'")

	// 盤の縁の判定器は読まない（手元の ikkyoku の設定に左右されないように。盤は -region で渡す）。
	defer func(f func(options)) { loadRecognizer = f }(loadRecognizer)
	loadRecognizer = func(options) {}
	out := filepath.Join(t.TempDir(), "trim.mp4")
	if err := run([]string{"-region", "0,0,320,240", "-before", "1s", "-after", "1s", "-o", out, dir}); err != nil {
		t.Fatalf("run: %v", err)
	}
	p, err := readPlan(strings.TrimSuffix(out, ".mp4") + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var at []float64
	for _, c := range p.Changes {
		at = append(at, c.At)
	}
	if len(at) != 2 || math.Abs(at[0]-3) > 0.3 || math.Abs(at[1]-8) > 0.3 {
		t.Fatalf("変化 = %v, want [3 8] 付近", at)
	}
	if len(p.Segments) != 2 || p.Segments[0].File == p.Segments[1].File {
		t.Errorf("2 本それぞれから 1 区間ずつのはず: %+v", p.Segments)
	}
	// -region でも、最初のコマを対局の盤の画像にして残す（指定した位置が合っているかの確かめ）。
	if _, err := os.Stat(strings.TrimSuffix(out, ".mp4") + "-board.png"); err != nil {
		t.Errorf("-region の対局の盤の画像がありません: %v", err)
	}
	in, err := probe("ffprobe", out)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(in.Duration-p.Kept) > 0.5 {
		t.Errorf("書き出した長さ %.2f 秒が、残す長さ %.2f 秒と違います", in.Duration, p.Kept)
	}
}

// colorBox は、img の中で色 (r, g, b) に近い画素を囲む矩形（無ければ空）。
func colorBox(img image.Image, want [3]uint8) image.Rectangle {
	var box image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			c := [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(bl >> 8)}
			near := true
			for i := range c {
				if d := int(c[i]) - int(want[i]); d > 60 || d < -60 {
					near = false
				}
			}
			if near {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

// boxDetector は「青い四角を対局の盤、赤い四角を大盤」と見なす盤の検出（テスト用）。青が無ければ赤を返す。
func boxDetector(img image.Image) (recognize.BoardRegion, error) {
	if r := colorBox(img, [3]uint8{0, 0, 255}); !r.Empty() {
		return recognize.BoardRegion{Rect: r, Confidence: 1}, nil
	}
	if r := colorBox(img, [3]uint8{255, 0, 0}); !r.Empty() {
		return recognize.BoardRegion{Rect: r, Confidence: 1}, nil
	}
	return recognize.BoardRegion{}, errors.New("盤がありません")
}

// ⚠️ **最初に見つけた盤を対局の盤にし、大盤が映っているあいだの駒の動きは残さないこと**（2026-10-11。ユーザーの判断）。
// 対局の盤が映らなくなった瞬間と戻った瞬間だけを残し、戻ったあとの対局の盤の変化は今までどおり残す（ffmpeg が無ければ飛ばす）。
//
// 青い四角（対局の盤）が 0〜4 秒と 8 秒から、赤い四角（大盤）が 4〜8 秒。大盤の上では 5 秒と 6 秒に駒が動き、
// 対局の盤には大盤のあいだに 1 つ（戻ったときに見える）、10 秒にもう 1 つ駒が来る。
func TestScanKeepsOnlyGameBoard(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg がありません")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe がありません")
	}
	file := filepath.Join(t.TempDir(), "rec.mp4")
	vf := strings.Join([]string{
		"drawbox=x=20:y=20:w=120:h=120:color=blue:t=fill:enable='lt(t,4)+gte(t,8)'",
		"drawbox=x=150:y=50:w=150:h=150:color=red:t=fill:enable='gte(t,4)*lt(t,8)'",
		"drawbox=x=170:y=70:w=20:h=20:color=black:t=fill:enable='gte(t,5)*lt(t,8)'",
		"drawbox=x=230:y=120:w=20:h=20:color=black:t=fill:enable='gte(t,6)*lt(t,8)'",
		"drawbox=x=40:y=40:w=20:h=20:color=black:t=fill:enable='gte(t,8)'",
		"drawbox=x=90:y=90:w=20:h=20:color=white:t=fill:enable='gte(t,10)'",
	}, ",")
	cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=c=gray:s=320x240:r=10:d=12",
		"-vf", vf, "-c:v", "libx264", "-pix_fmt", "yuv420p", file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	inputs, err := probeAll("ffprobe", []string{file})
	if err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	boardImage := filepath.Join(t.TempDir(), "rec-trim-board.png")
	o := options{fps: 4, cell: defaultCell, settle: defaultSettle, scene: defaultScene, before: time.Second, after: time.Second,
		switchKeep: time.Second, ffmpeg: "ffmpeg", detect: boxDetector, boardImage: boardImage, stdout: &stdout}
	p, err := scan(o, inputs)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range p.Changes {
		got = append(got, fmt.Sprintf("%.2f %s", c.At, c.Why))
	}
	want := []string{"4.00 " + whyHidden, "8.00 " + whyBack, "10.00 " + whyBoard}
	if !slices.Equal(got, want) {
		t.Errorf("変化 = %q, want %q", got, want)
	}
	if len(p.Boards) != 1 || p.Boards[0].Rect.Dx() < 110 || p.Boards[0].Rect.Dx() > 130 {
		t.Errorf("対局の盤は最初に見つけた青い四角のはず: %+v", p.Boards)
	}

	// ⚠️ **対局の盤を決めたら、そのコマ全体を赤い枠付きの画像にして残し、場所を標準出力に出すこと**（2026-10-11。
	// 処理を待って詰めた動画を見たら全然違う盤だった、を避けるため、人が始まってすぐに確かめる）。
	if !strings.Contains(stdout.String(), "対局の盤: ") || !strings.Contains(stdout.String(), filepath.Base(boardImage)) {
		t.Errorf("標準出力に対局の盤の画像の場所が出ていません: %q", stdout.String())
	}
	f, err := os.Open(boardImage)
	if err != nil {
		t.Fatalf("対局の盤の画像がありません: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 240 {
		t.Errorf("コマ全体ではありません: %v", img.Bounds())
	}
	r := p.Boards[0].Rect
	if c := color.RGBAModel.Convert(img.At(r.Min.X-2, r.Min.Y-2)).(color.RGBA); c.R != 255 || c.G != 0 || c.B != 0 {
		t.Errorf("選んだ盤のまわりが赤い枠ではありません: %v", c)
	}
}

// ⚠️ **1 回見つけただけで対局の盤を決めず、2 回続けて同じ位置に見つけたら決めること**（2026-12-10。ユーザーの判断）。
// 手が盤に掛かったコマでは、盤の検出が手に引きずられてずれた矩形を返す。ずれたまま決めると、マスの区切りが合わず、
// 後で正しい位置に見つけた盤を「別の盤」と見なしうる（ffmpeg が無ければ飛ばす）。
//
// 青い四角（対局の盤）が 0〜1 秒だけ右下にずれて見える（手に引きずられた検出の代わり）。探すのは 0・2・4 秒で、
// 0 秒のずれた盤と 2 秒の盤は位置が違うので決めず、2 秒と 4 秒が揃ったところで 4 秒の盤に決める。
func TestScanWaitsForSteadyBoard(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg がありません")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe がありません")
	}
	file := filepath.Join(t.TempDir(), "rec.mp4")
	vf := strings.Join([]string{
		"drawbox=x=50:y=40:w=120:h=120:color=blue:t=fill:enable='lt(t,1)'",
		"drawbox=x=20:y=20:w=120:h=120:color=blue:t=fill:enable='gte(t,1)'",
	}, ",")
	cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=c=gray:s=320x240:r=10:d=6",
		"-vf", vf, "-c:v", "libx264", "-pix_fmt", "yuv420p", file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	inputs, err := probeAll("ffprobe", []string{file})
	if err != nil {
		t.Fatal(err)
	}
	o := options{fps: 4, cell: defaultCell, settle: defaultSettle, scene: defaultScene, before: time.Second, after: time.Second,
		switchKeep: time.Second, ffmpeg: "ffmpeg", detect: boxDetector, stdout: &bytes.Buffer{}}
	p, err := scan(o, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Boards) != 1 {
		t.Fatalf("対局の盤を 1 回だけ決めるはず: %+v", p.Boards)
	}
	b := p.Boards[0]
	if b.Time != 4 || !sameSpot(recognize.Signature{Frame: image.Rect(0, 0, 320, 240), Board: image.Rect(20, 20, 140, 140)},
		recognize.Signature{Frame: image.Rect(0, 0, 320, 240), Board: b.Rect}) {
		t.Errorf("4 秒に、ずれていない盤に決めるはず: %+v", b)
	}
}

// ⚠️ **続けて見つけた 2 つの盤は、各辺のずれがマス `agreeCells` 個ぶん以内のときだけ同じ位置と見なすこと**。
func TestSameSpot(t *testing.T) {
	frame := image.Rect(0, 0, 1000, 600)
	sig := func(r image.Rectangle) recognize.Signature { return recognize.Signature{Frame: frame, Board: r} }
	board := image.Rect(100, 50, 550, 500) // マス 50px → 10px まで
	cases := []struct {
		name string
		a, b recognize.Signature
		want bool
	}{
		{"同じ", sig(board), sig(board), true},
		{"数画素の揺れ", sig(board), sig(board.Add(image.Pt(3, -4))), true},
		{"手に引きずられて 1 辺が伸びた", sig(board), sig(image.Rect(100, 50, 550, 530)), false},
		{"半マスずれた", sig(board), sig(board.Add(image.Pt(25, 0))), false},
		{"前が無い", recognize.Signature{}, sig(board), false},
		{"画面の大きさが違う", sig(board), recognize.Signature{Frame: image.Rect(0, 0, 1920, 1080), Board: board}, false},
	}
	for _, c := range cases {
		if got := sameSpot(c.a, c.b); got != c.want {
			t.Errorf("%s: sameSpot = %v, want %v", c.name, got, c.want)
		}
	}
}

// ⚠️ **盤が見つからないコマでは、最後に対局の盤が映っていたときの盤の部分と見比べること**（盤の検出が苦手な画面で、
// 一度「映っていない」になったら二度と戻らない、を防ぐ）。
func TestGameBoardShowsWithoutDetection(t *testing.T) {
	board := image.Rect(10, 10, 110, 110)
	noBoard := func(image.Image) (recognize.BoardRegion, error) { return recognize.BoardRegion{}, errors.New("無い") }
	g := gameBoard{detect: noBoard, scene: defaultScene, sig: recognize.Signature{Frame: image.Rect(0, 0, 200, 200), Board: board}}
	paint := func(c color.RGBA, r image.Rectangle) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 200, 200))
		draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{128, 128, 128, 255}}, image.Point{}, draw.Src)
		draw.Draw(img, r, &image.Uniform{c}, image.Point{}, draw.Src)
		return img
	}
	shown := paint(color.RGBA{200, 180, 120, 255}, board)
	if g.shows(shown) {
		t.Errorf("まだ一度も映っていないのに、映っていると言いました")
	}
	g.remember(shown)
	if !g.shows(paint(color.RGBA{200, 180, 120, 255}, board)) {
		t.Errorf("同じ盤の部分なのに、映っていないと言いました")
	}
	if g.shows(paint(color.RGBA{20, 20, 20, 255}, board)) {
		t.Errorf("盤の部分が丸ごと変わったのに、映っていると言いました")
	}
}

// ⚠️ **1 つ前のコマとの差を変化にせず、「落ち着いた盤から、マスの中身が変わったまま落ち着いた」ときだけを変化にすること**
// （2026-12-07。実物の盤を撮った中継では、手・袖・影・照明でほぼ毎コマ変わり、何も詰まらなかった）。
//
// 盤（90×90・マス 10px）の上で、手が掛かって離れる・盤全体が明るくなる、では変化にならず、駒が動いて落ち着いたら
// 動いたマスだけを変化にする（時刻は変わり始めたコマ）。
// ⚠️ **同じ大きさ・位置に見つかった盤でも、色の分布が違えば対局の盤ではない**（2026-12-10。朝日杯の録画で踏んだ）。
// 大盤の寄りが対局の盤とほぼ同じ矩形に映り、位置と大きさだけで見分けていたので「対局の盤が戻った」になり、
// 解説の大盤がまるごと残って、解説者が動かした駒まで変化として拾った。駒が動いただけ（映っていないあいだに指された）
// なら同じ盤のまま。
func TestGameBoardTellsBigBoardBySight(t *testing.T) {
	board := image.Rect(10, 10, 110, 110)
	found := func(image.Image) (recognize.BoardRegion, error) {
		return recognize.BoardRegion{Rect: board, Confidence: 1}, nil
	}
	g := gameBoard{detect: found, scene: defaultScene, sig: recognize.Signature{Frame: image.Rect(0, 0, 200, 200), Board: board}}
	paint := func(ground, piece color.RGBA, pieces ...image.Rectangle) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 200, 200))
		draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{128, 128, 128, 255}}, image.Point{}, draw.Src)
		draw.Draw(img, board, &image.Uniform{ground}, image.Point{}, draw.Src)
		for _, p := range pieces {
			draw.Draw(img, p, &image.Uniform{piece}, image.Point{}, draw.Src)
		}
		return img
	}
	wood, ink := color.RGBA{200, 150, 80, 255}, color.RGBA{40, 30, 20, 255}
	pale, navy := color.RGBA{245, 225, 200, 255}, color.RGBA{30, 40, 120, 255}
	a, b, c := image.Rect(20, 20, 30, 30), image.Rect(60, 60, 70, 70), image.Rect(90, 30, 100, 40)
	if !g.shows(paint(wood, ink, a, b)) {
		t.Fatalf("比べる相手が無いあいだは、位置と大きさが同じなら映っているはず")
	}
	g.remember(paint(wood, ink, a, b))
	if !g.shows(paint(wood, ink, a, c)) {
		t.Errorf("駒が動いただけなのに、映っていないと言いました")
	}
	if g.shows(paint(pale, navy, a, b)) {
		t.Errorf("同じ位置でも色の違う盤（大盤）なのに、映っていると言いました")
	}
}

func TestBoardWatchSettles(t *testing.T) {
	board := image.Rect(10, 10, 100, 100)
	cell := func(i int) image.Rectangle { // 0〜80
		x, y := board.Min.X+i%9*10, board.Min.Y+i/9*10
		return image.Rect(x, y, x+10, y+10)
	}
	// frame は盤の地の明るさ base に、駒（地より 100 暗い）を置いたマスと、手（白）が掛かったマスを描いたコマ。
	frame := func(base uint8, pieces, hand []int) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 120, 120))
		draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{base, base, base, 255}}, image.Point{}, draw.Src)
		for _, i := range pieces {
			d := base - 100 // 照明は駒にも同じだけ当たる
			draw.Draw(img, cell(i).Inset(2), &image.Uniform{color.RGBA{d, d, d, 255}}, image.Point{}, draw.Src)
		}
		for _, i := range hand {
			draw.Draw(img, cell(i), &image.Uniform{color.RGBA{255, 255, 255, 255}}, image.Point{}, draw.Src)
		}
		return img
	}
	w := newBoardWatch(defaultCell, 2)
	w.setBoard(board)
	start := []int{60, 61}
	frames := []struct {
		img  *image.RGBA
		want watchEvent
	}{
		{frame(150, start, nil), watchQuiet},
		{frame(150, start, []int{50, 51}), watchStart}, // 手が盤に掛かる
		{frame(150, start, []int{40, 41}), watchMoving},
		{frame(150, start, nil), watchQuiet}, // 何も動かさずに離れた
		{frame(150, start, nil), watchQuiet},
		{frame(175, start, nil), watchQuiet}, // 照明で盤全体が明るくなった（露出の揺れは打ち消す）
		{frame(175, start, nil), watchQuiet},
		{frame(175, start, []int{60}), watchStart}, // 手が駒を掴む
		{frame(175, []int{51, 61}, []int{51}), watchMoving},
		{frame(175, []int{51, 61}, nil), watchMoving},  // 手が離れた（このコマはまだ動いている）
		{frame(175, []int{51, 61}, nil), watchMoving},  // 止まって 1 コマ
		{frame(175, []int{51, 61}, nil), watchSettled}, // 止まって 2 コマ
		{frame(175, []int{51, 61}, nil), watchQuiet},   // 落ち着いた盤はもう今の盤
	}
	prev := frame(150, start, nil)
	w.reset(prev)
	for i, f := range frames {
		got := w.step(prev, f.img)
		if got != f.want {
			t.Fatalf("%d コマ目 = %d, want %d（違ったマス %v）", i, got, f.want, w.changed)
		}
		if got == watchSettled && !slices.Equal(w.changed, []int{51, 60}) {
			t.Errorf("変わったマス = %v, want [51 60]", w.changed)
		}
		prev = f.img
	}
	// ⚠️ **比べられないときは変化に倒す**（大きさの違う動画に変わった）。
	if got := w.step(prev, image.NewRGBA(image.Rect(0, 0, 200, 200))); got != watchLost {
		t.Errorf("大きさが違うコマ = %d, want watchLost", got)
	}
}

// ⚠️ **進み具合は同じ行を書き換え、ほかの表示の前と最後に改行すること**（2026-10-11。長い録画で黙っていると、止まっているのか
// 分からない）。割合は 100% を超えない（全体のコマ数は長さからの見積もりなので、実際のコマ数が少し多いことがある）。
func TestProgress(t *testing.T) {
	var buf bytes.Buffer
	done := 0.0
	p := newProgress(&buf, "1 段目", 200, func() string { return fmt.Sprintf("（%d コマ）", int(done)) })
	done = 50
	p.set(done)
	p.logf("盤を決めました\n")
	done = 250
	p.set(done)
	p.finish()
	out := buf.String()
	for _, e := range []string{"\r1 段目  25.0%（50 コマ）\n盤を決めました\n", "\r1 段目 100.0%"} {
		if !strings.Contains(out, e) {
			t.Errorf("進み具合に %q がありません: %q", e, out)
		}
	}
	if !strings.HasSuffix(out, "\n") || strings.Contains(out, "125.0%") {
		t.Errorf("最後に改行していないか、100%% を超えました: %q", out)
	}
}

// ffmpeg の -progress の行から、書き出した時刻を読むこと（N/A や別の行は読まない）。
func TestProgressSeconds(t *testing.T) {
	for line, want := range map[string]float64{"out_time_us=1500000": 1.5, "out_time_ms=2000000": 2} {
		if got, ok := progressSeconds(line); !ok || got != want {
			t.Errorf("progressSeconds(%q) = %v, %v", line, got, ok)
		}
	}
	for _, line := range []string{"out_time_us=N/A", "frame=10", "progress=end"} {
		if _, ok := progressSeconds(line); ok {
			t.Errorf("progressSeconds(%q) を読みました", line)
		}
	}
}
