package guide

import (
	"errors"
	"image"
	"testing"

	"github.com/ShinteLab/ikkyoku"
)

// fakeFind は FindBoard に渡す撮る口と検出器の偽物。どれが何回呼ばれたかも数える。
type fakeFind struct {
	insideErr  error
	insideImg  image.Image
	display    ikkyoku.Region
	displayImg image.Image
	displayErr error
	// detect は画像ごとの答え（画像は insideImg / displayImg のどちらか）。
	answers map[image.Image]fakeDetect

	insideCalls, displayCalls, detectCalls int
}

type fakeDetect struct {
	rect image.Rectangle
	conf float64
	err  error
}

func (f *fakeFind) captureInside(ikkyoku.Region) (image.Image, error) {
	f.insideCalls++
	if f.insideErr != nil {
		return nil, f.insideErr
	}
	return f.insideImg, nil
}

func (f *fakeFind) captureDisplay(ikkyoku.Region) (ikkyoku.Region, image.Image, error) {
	f.displayCalls++
	if f.displayErr != nil {
		return ikkyoku.Region{}, nil, f.displayErr
	}
	return f.display, f.displayImg, nil
}

func (f *fakeFind) detect(img image.Image) (image.Rectangle, float64, error) {
	f.detectCalls++
	a, ok := f.answers[img]
	if !ok {
		return image.Rectangle{}, 0, errors.New("unknown image")
	}
	return a.rect, a.conf, a.err
}

func (f *fakeFind) find(region ikkyoku.Region) (image.Rectangle, float64, error) {
	return FindBoard(region, f.captureInside, f.captureDisplay, f.detect)
}

// 画像の原点が 0 でない（Capture の返す画像の Bounds）ことも含めて、オフセットの足し引きを見るための画像。
func imageAt(x, y, w, h int) image.Image {
	return image.NewRGBA(image.Rect(x, y, x+w, y+h))
}

// 枠の内側で見つけた盤を、画像の原点を引いて領域の位置を足したスクリーン座標で返すための歯止め（符号を間違えると枠が逆へ飛ぶ）。
func TestFindBoardInside(t *testing.T) {
	region := ikkyoku.Region{X: 400, Y: 900, Width: 500, Height: 450}
	inside := imageAt(5, 7, 500, 450)
	f := &fakeFind{
		insideImg: inside,
		answers: map[image.Image]fakeDetect{
			inside: {rect: image.Rect(15, 17, 15+460, 17+420), conf: 0.98},
		},
	}
	got, conf, err := f.find(region)
	if err != nil {
		t.Fatal(err)
	}
	if want := image.Rect(410, 910, 410+460, 910+420); got != want {
		t.Errorf("rect = %v, want %v", got, want)
	}
	if conf != 0.98 {
		t.Errorf("conf = %v", conf)
	}
	if f.displayCalls != 0 {
		t.Errorf("内側で見つかったのに画面全体を撮った（%d 回）", f.displayCalls)
	}
}

// 「半分の周期」の誤検出（縦横とも半分）を枠の内側では採らず、画面全体へ回すための歯止め。
func TestFindBoardInsideTooSmallFallsThrough(t *testing.T) {
	region := ikkyoku.Region{X: 400, Y: 900, Width: 600, Height: 600}
	inside := imageAt(0, 0, 600, 600)
	display := imageAt(0, 0, 2560, 1440)
	f := &fakeFind{
		insideImg:  inside,
		display:    ikkyoku.Region{X: -2560, Y: 0, Width: 2560, Height: 1440},
		displayImg: display,
		answers: map[image.Image]fakeDetect{
			inside:  {rect: image.Rect(10, 10, 10+290, 10+290), conf: 1.0},
			display: {rect: image.Rect(300, 200, 300+600, 200+600), conf: 0.9},
		},
	}
	got, conf, err := f.find(region)
	if err != nil {
		t.Fatal(err)
	}
	if f.displayCalls != 1 {
		t.Fatalf("画面全体を撮っていない（%d 回）", f.displayCalls)
	}
	if want := image.Rect(-2260, 200, -2260+600, 200+600); got != want {
		t.Errorf("rect = %v, want %v", got, want)
	}
	if conf != 0.9 {
		t.Errorf("conf = %v", conf)
	}
}

// 枠の内側を撮れなくても（エラーで終わらず）画面全体を探しに行くための歯止め。
func TestFindBoardInsideCaptureFailsFallsThrough(t *testing.T) {
	region := ikkyoku.Region{X: 0, Y: 0, Width: 500, Height: 500}
	display := imageAt(0, 0, 1920, 1080)
	f := &fakeFind{
		insideErr:  errors.New("撮れない"),
		display:    ikkyoku.Region{X: 0, Y: 0, Width: 1920, Height: 1080},
		displayImg: display,
		answers: map[image.Image]fakeDetect{
			display: {rect: image.Rect(100, 100, 600, 600), conf: 0.8},
		},
	}
	got, conf, err := f.find(region)
	if err != nil {
		t.Fatal(err)
	}
	if want := image.Rect(100, 100, 600, 600); got != want || conf != 0.8 {
		t.Errorf("got %v %v, want %v 0.8", got, conf, want)
	}
	if f.detectCalls != 1 {
		t.Errorf("撮れなかった画像を検出に回した（detect %d 回）", f.detectCalls)
	}
}

// 画面全体にも盤が無いことをエラーにせず（設計原則3）、空の矩形と検出器の信頼度を返すための歯止め。
func TestFindBoardNothingOnDisplay(t *testing.T) {
	region := ikkyoku.Region{X: 0, Y: 0, Width: 500, Height: 500}
	inside := imageAt(0, 0, 500, 500)
	display := imageAt(0, 0, 1920, 1080)
	f := &fakeFind{
		insideImg:  inside,
		display:    ikkyoku.Region{X: 0, Y: 0, Width: 1920, Height: 1080},
		displayImg: display,
		answers: map[image.Image]fakeDetect{
			inside:  {conf: 0.2, err: errors.New("見つからない")},
			display: {rect: image.Rect(1, 2, 3, 4), conf: 0.3, err: errors.New("見つからない")},
		},
	}
	got, conf, err := f.find(region)
	if err != nil {
		t.Fatalf("見つからないのにエラー: %v", err)
	}
	if !got.Empty() {
		t.Errorf("rect = %v, want empty", got)
	}
	if conf != 0.3 {
		t.Errorf("conf = %v, want 0.3（画面全体の検出の信頼度）", conf)
	}
}

// ディスプレイを撮れなかったときだけはエラーを返す（キャプチャ自体の失敗）ための歯止め。
func TestFindBoardDisplayCaptureFails(t *testing.T) {
	region := ikkyoku.Region{X: 0, Y: 0, Width: 500, Height: 500}
	f := &fakeFind{
		insideErr:  errors.New("撮れない"),
		displayErr: errors.New("ディスプレイも撮れない"),
	}
	got, conf, err := f.find(region)
	if err == nil {
		t.Fatal("エラーにならなかった")
	}
	if !got.Empty() || conf != 0 {
		t.Errorf("got %v %v, want empty 0", got, conf)
	}
}
