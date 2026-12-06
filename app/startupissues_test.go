package app

// 起動時の ⚠ の載せ方（startupissues.go）のテスト。2026-12-06 に _cmd/ikkyoku/fatal_test.go から移した。

import (
	"strings"
	"testing"

	"github.com/ShinteLab/ikkyoku/config"
	"github.com/ShinteLab/ikkyoku/recognize"
)

// 認識器の ⚠ の歯止め。**直ったら消えること**（設定タブで指し直したあと ⚠ が残ると、
// ほかの問題が増えても気づかれない）と、**帯の判定データは別の問題として出すこと**
// （駒種は読めているのに「認識器が無い」と出すと、直す場所を間違える）。
// 3 段（2026-10-04）になってからは、**下の段で動いているときは黄色**（盤面は読める）。
func TestSyncRecognizerIssue(t *testing.T) {
	issues := NewIssueService()
	level := func(key string) string {
		for _, is := range issues.Report().Issues {
			if is.Key == key {
				return is.Level
			}
		}
		return ""
	}

	// どの段も読めない: 赤。判定データの ⚠ は出さない（認識器が無いのが先）。
	SyncRecognizerIssue(issues, recognize.RecognizerStatus{Error: "none", StripError: "x"})
	if level(issueRecognizer) != IssueError || level(issueStrip) != "" {
		t.Fatalf("一覧 = %+v", issues.Report().Issues)
	}

	// 学習データが読めず配布モデルで動いている: 黄。判定データが無ければそれも黄。
	SyncRecognizerIssue(issues, recognize.RecognizerStatus{
		Ready: true, Mode: config.SutemeSourceModel,
		Skipped: []string{"学習データ（D:/x）を読めません"}, StripError: "no strip",
	})
	if level(issueRecognizer) != IssueWarn || level(issueStrip) != IssueWarn {
		t.Fatalf("一覧 = %+v", issues.Report().Issues)
	}
	if !strings.Contains(issues.Report().Issues[0].Title, "配布モデル") {
		t.Fatalf("どの段で動いているかが出ていない: %q", issues.Report().Issues[0].Title)
	}

	// 直った: 消える。
	SyncRecognizerIssue(issues, recognize.RecognizerStatus{Ready: true, Mode: config.SutemeSourceEmbed, StripSamples: 10})
	if n := len(issues.Report().Issues); n != 0 {
		t.Fatalf("直ったのに残っている: %+v", issues.Report().Issues)
	}
}

// 棋譜データベースの ⚠ も、開き直せたら消えること。
func TestSyncKifuDBIssue(t *testing.T) {
	issues := NewIssueService()
	SyncKifuDBIssue(issues, KifuDBStatus{Path: `C:\x.db`, Error: "locked"})
	r := issues.Report()
	if len(r.Issues) != 1 || r.Issues[0].Key != issueKifuDB || !strings.Contains(r.Issues[0].Detail, `C:\x.db`) {
		t.Fatalf("一覧 = %+v", r.Issues)
	}
	SyncKifuDBIssue(issues, KifuDBStatus{Path: `C:\x.db`, Ready: true})
	if n := len(issues.Report().Issues); n != 0 {
		t.Fatalf("開けたのに残っている: %d", n)
	}
}
