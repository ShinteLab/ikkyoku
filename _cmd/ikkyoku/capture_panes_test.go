package main

import (
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// 切り離した窓の出し入れの判断。macOS の `IsVisible()` は画面に見えているかを返すので、
// 覆われた窓も隠し、出したばかりの窓をもう一度出さない。
func TestPaneStep(t *testing.T) {
	for _, c := range []struct {
		name                           string
		want, visible, shown, onScreen bool
		show, hide                     bool
	}{
		{"Windows: 出す", true, false, false, false, true, false},
		{"Windows: もう出ている", true, true, true, false, false, false},
		{"Windows: 隠す", false, true, true, false, false, true},
		{"Windows: もう隠れている", false, false, false, false, false, false},
		{"macOS: 出す", true, false, false, true, true, false},
		{"macOS: 出したが覆われている", true, false, true, true, false, false},
		{"macOS: 覆われた窓を隠す", false, false, true, true, false, true},
		{"macOS: Dock から出された窓を隠す", false, true, false, true, false, true},
	} {
		show, hide := paneStep(c.want, c.visible, c.shown, c.onScreen)
		if show != c.show || hide != c.hide {
			t.Errorf("%s: show=%v hide=%v, want show=%v hide=%v", c.name, show, hide, c.show, c.hide)
		}
	}
}

// 「切り離す」は設定のロックを持ったまま窓を出す。出せずにドックへ戻す口も同じロックを取るので、
// 直に呼ぶと止まる。
func TestPaneShowFailedDoesNotDeadlock(t *testing.T) {
	var settings sync.Mutex
	docked := make(chan string, 1)
	s := &CaptureService{
		// 実体の無い窓は大きさが 0 なので、小さすぎる窓としてドックへ戻る。
		wins:           &appWindows{graph: &application.WebviewWindow{}},
		studyTabActive: true,
	}
	s.onPaneShowFailed = func(kind string) {
		settings.Lock()
		defer settings.Unlock()
		docked <- kind
	}
	go func() {
		settings.Lock()
		defer settings.Unlock()
		s.applyEvalGraphDetached(true)
	}()
	select {
	case kind := <-docked:
		if kind != "graph" {
			t.Errorf("戻した窓 = %q, want graph", kind)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ドックへ戻す処理が止まりました")
	}
}
