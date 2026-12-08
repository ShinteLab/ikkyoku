package guide

import (
	"os"
	"path/filepath"
	"testing"
)

func writeWindowStateFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app-window.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// 古い app-window.json（graph / side / moves が無い）を読んでも、大きさ 0 の窓を出さないための歯止め。
func TestLoadWindowStateMissingWindows(t *testing.T) {
	path := writeWindowStateFile(t, `{
  "frame": {"x": 10, "y": 20, "width": 500, "height": 400},
  "main": {"x": 30, "y": 40, "width": 800, "height": 600}
}`)
	got := loadWindowStateFrom(path)
	def := DefaultWindowState()
	if want := (Window{X: 10, Y: 20, Width: 500, Height: 400}); got.Frame != want {
		t.Errorf("Frame = %+v, want %+v", got.Frame, want)
	}
	if want := (Window{X: 30, Y: 40, Width: 800, Height: 600}); got.Main != want {
		t.Errorf("Main = %+v, want %+v", got.Main, want)
	}
	if got.Graph != def.Graph {
		t.Errorf("Graph = %+v, want %+v", got.Graph, def.Graph)
	}
	if got.Side != def.Side {
		t.Errorf("Side = %+v, want %+v", got.Side, def.Side)
	}
	if got.Moves != def.Moves {
		t.Errorf("Moves = %+v, want %+v", got.Moves, def.Moves)
	}
}

// 幅か高さが 0 以下の窓だけを既定に倒し、ほかの窓の保存値は消さないための歯止め。
func TestLoadWindowStateNonPositiveSize(t *testing.T) {
	path := writeWindowStateFile(t, `{
  "frame": {"x": 1, "y": 2, "width": 0, "height": 400},
  "main": {"x": 3, "y": 4, "width": 800, "height": -1},
  "side": {"x": 5, "y": 6, "width": 300, "height": 500},
  "moves": {"x": 7, "y": 8, "width": -5, "height": 0},
  "graph": {"x": 9, "y": 10, "width": 700, "height": 0}
}`)
	got := loadWindowStateFrom(path)
	def := DefaultWindowState()
	if got.Frame != def.Frame {
		t.Errorf("Frame = %+v, want %+v", got.Frame, def.Frame)
	}
	if got.Main != def.Main {
		t.Errorf("Main = %+v, want %+v", got.Main, def.Main)
	}
	if want := (Window{X: 5, Y: 6, Width: 300, Height: 500}); got.Side != want {
		t.Errorf("Side = %+v, want %+v", got.Side, want)
	}
	if got.Moves != def.Moves {
		t.Errorf("Moves = %+v, want %+v", got.Moves, def.Moves)
	}
	if got.Graph != def.Graph {
		t.Errorf("Graph = %+v, want %+v", got.Graph, def.Graph)
	}
}

// 最小化の仮の矩形（-32000 に 160×28）が記録されても、次の起動でタイトルバーだけの窓を出さないための歯止め。
// ⚠️ **枠は 0 以下しか見ない**（保存する高さは帯のぶんを引いてあり、下限を割りうる。倒すと中継に合わせた位置を失う）。
func TestLoadWindowStateBelowMin(t *testing.T) {
	path := writeWindowStateFile(t, `{
  "frame": {"x": 1, "y": 2, "width": 160, "height": 28},
  "main": {"x": -32000, "y": -32000, "width": 160, "height": 28},
  "side": {"x": 5, "y": 6, "width": 300, "height": 240},
  "moves": {"x": 7, "y": 8, "width": 259, "height": 700},
  "graph": {"x": -32000, "y": -32000, "width": 160, "height": 28}
}`)
	got := loadWindowStateFrom(path)
	def := DefaultWindowState()
	if want := (Window{X: 1, Y: 2, Width: 160, Height: 28}); got.Frame != want {
		t.Errorf("Frame = %+v, want %+v", got.Frame, want)
	}
	if got.Main != def.Main {
		t.Errorf("Main = %+v, want %+v", got.Main, def.Main)
	}
	if got.Graph != def.Graph {
		t.Errorf("Graph = %+v, want %+v", got.Graph, def.Graph)
	}
	if want := (Window{X: 5, Y: 6, Width: 300, Height: 240}); got.Side != want {
		t.Errorf("Side = %+v, want %+v（下限ちょうどは残す）", got.Side, want)
	}
	if got.Moves != def.Moves {
		t.Errorf("Moves = %+v, want %+v", got.Moves, def.Moves)
	}
}

// 壊れたファイル・無いファイルで起動できなくならない（既定値で開く）ための歯止め。
func TestLoadWindowStateBroken(t *testing.T) {
	def := DefaultWindowState()
	if got := loadWindowStateFrom(writeWindowStateFile(t, `{"frame": `)); got != def {
		t.Errorf("壊れた JSON: got %+v, want %+v", got, def)
	}
	if got := loadWindowStateFrom(filepath.Join(t.TempDir(), "none.json")); got != def {
		t.Errorf("無いファイル: got %+v, want %+v", got, def)
	}
}

// 保存したものがそのまま読み戻せる（JSON のキーと形が変わっていない）ための歯止め。
func TestSaveLoadWindowStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ikkyoku", "app-window.json")
	st := WindowState{
		Frame: Window{X: -1920, Y: 100, Width: 480, Height: 420},
		Main:  Window{X: 10, Y: 20, Width: 720, Height: 520},
		Side:  Window{X: 30, Y: 40, Width: 420, Height: 720},
		Moves: Window{X: 50, Y: 60, Width: 400, Height: 700},
		Graph: Window{X: 70, Y: 80, Width: 720, Height: 260},
	}
	if err := saveWindowStateTo(path, st); err != nil {
		t.Fatal(err)
	}
	if got := loadWindowStateFrom(path); got != st {
		t.Errorf("got %+v, want %+v", got, st)
	}
}

// 利用者の手元にある app-window.json が読めなくならない（キー名 frame / main / side / moves / graph と x / y / width / height）ための歯止め。
func TestWindowStateJSONKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app-window.json")
	st := DefaultWindowState()
	if err := saveWindowStateTo(path, st); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "frame": {
    "x": -32000,
    "y": -32000,
    "width": 480,
    "height": 420
  },
  "main": {
    "x": -32000,
    "y": -32000,
    "width": 720,
    "height": 520
  },
  "side": {
    "x": -32000,
    "y": -32000,
    "width": 420,
    "height": 720
  },
  "moves": {
    "x": -32000,
    "y": -32000,
    "width": 420,
    "height": 720
  },
  "graph": {
    "x": -32000,
    "y": -32000,
    "width": 720,
    "height": 260
  }
}`
	if string(b) != want {
		t.Errorf("保存形式が変わった:\n%s", b)
	}
}

// 保存値が異常（0 以下・極端に大きい）でも、極端なサイズの窓で開かないための歯止め。
func TestSafeFallback(t *testing.T) {
	tests := []struct {
		name         string
		state        Window
		wantW, wantH int
	}{
		{"そのまま", Window{Width: 500, Height: 300}, 500, 300},
		{"0 は既定", Window{Width: 0, Height: 0}, 111, 222},
		{"負は既定", Window{Width: -1, Height: -1}, 111, 222},
		{"上限ちょうどは採る", Window{Width: maxReasonableSize, Height: maxReasonableSize}, maxReasonableSize, maxReasonableSize},
		{"上限を超えたら既定", Window{Width: maxReasonableSize + 1, Height: 300}, 111, 300},
		{"片方だけ既定", Window{Width: 500, Height: maxReasonableSize + 1}, 500, 222},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, h := SafeFallback(tt.state, 111, 222)
			if w != tt.wantW || h != tt.wantH {
				t.Errorf("got %dx%d, want %dx%d", w, h, tt.wantW, tt.wantH)
			}
		})
	}
}

// 小さく出た評価値グラフの窓をドックへ戻す判定。⚠️ **下限（Min）に張り付いた窓を拾うこと**
// —— OS が下限より小さくさせないので、縮んだ窓はたいてい下限ちょうどで出てくる。
// 既定の大きさで出た窓をドックへ戻さないことも見ている（切り離せなくなる）。
func TestGraphTooSmall(t *testing.T) {
	tests := []struct {
		name string
		w, h int
		want bool
	}{
		{"既定は小さくない", DefaultGraphWidth, DefaultGraphHeight, false},
		{"境目ちょうどは小さくない", SmallGraphWidth, SmallGraphHeight, false},
		{"下限に張り付いた窓は小さい", MinGraphWidth, MinGraphHeight, true},
		{"幅だけ足りない", SmallGraphWidth - 1, DefaultGraphHeight, true},
		{"高さだけ足りない", DefaultGraphWidth, SmallGraphHeight - 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := GraphTooSmall(tt.w, tt.h); got != tt.want {
				t.Errorf("GraphTooSmall(%d, %d) = %v, want %v", tt.w, tt.h, got, tt.want)
			}
		})
	}
}

// 保存位置が今の画面の外（外したモニタ・解像度の変更）でも、窓が画面の外へ飛ばないための歯止め。
func TestClampToArea(t *testing.T) {
	area := Window{X: 100, Y: 50, Width: 1000, Height: 800}
	tests := []struct {
		name       string
		state      Window
		x, y, w, h int
	}{
		{"中にあれば動かさない", Window{X: 200, Y: 100, Width: 400, Height: 300}, 200, 100, 400, 300},
		{"左上へはみ出す", Window{X: -500, Y: -10, Width: 400, Height: 300}, 100, 50, 400, 300},
		{"右下へはみ出す", Window{X: 900, Y: 700, Width: 400, Height: 300}, 700, 550, 400, 300},
		{"作業領域より大きい", Window{X: 0, Y: 0, Width: 1500, Height: 1200}, 100, 50, 1000, 800},
		{"大きくて右下にずれている", Window{X: 600, Y: 600, Width: 1500, Height: 1200}, 100, 50, 1000, 800},
		{"大きさが異常なら既定で収める", Window{X: 1000, Y: 800, Width: 0, Height: 9999}, 700, 450, 400, 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x, y, w, h := ClampToArea(tt.state, 400, 400, area)
			if x != tt.x || y != tt.y || w != tt.w || h != tt.h {
				t.Errorf("got (%d,%d %dx%d), want (%d,%d %dx%d)", x, y, w, h, tt.x, tt.y, tt.w, tt.h)
			}
			if x < area.X || y < area.Y || x+w > area.X+area.Width || y+h > area.Y+area.Height {
				t.Errorf("作業領域の外: (%d,%d %dx%d)", x, y, w, h)
			}
		})
	}
}
