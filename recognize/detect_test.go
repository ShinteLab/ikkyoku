package recognize

import (
	"image"
	"testing"
)

// ⚠️ **盤を見つけていない値を渡したら、何も指定しないこと**（`InRegion`。読む側が今までどおり盤を探す）。
// 矩形だけの値で盤を決めると、マス割りの合わない盤を読む。
func TestInRegionWithoutBoard(t *testing.T) {
	if InRegion(BoardRegion{}) != nil {
		t.Fatal("ゼロ値なのに盤を指定しました")
	}
	if InRegion(BoardRegion{Rect: image.Rect(0, 0, 90, 90), Confidence: 1}) != nil {
		t.Fatal("矩形だけの値なのに盤を指定しました")
	}
}
