package app

// 起動はできたが足りないものを ⚠ の一覧（IssueService）へ載せる口（鍵・認識器・棋譜データベース・ログ・異常終了・メイン画面の保険）。
// 2026-12-06 に _cmd/ikkyoku/issues.go と main.go から移した。

import (
	"fmt"
	"strings"
	"time"

	"github.com/ShinteLab/ikkyoku/config"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/recognize"
)

// 起動はできたが足りないもの・できないことを `app.IssueService` へ載せる（2026-10-04）。
// メイン画面のツールバーの ⚠ が一覧にする。
//
// ⚠️ **ここに足すのは「操作する前から分かっていて、操作しないと気づけないもの」だけ。**
// その場で失敗を返せる操作（エンジンの起動・棋譜の取得）は、その場で出ている。
// ⚠️ **ホットキーの登録失敗は載せない**（2026-08-10 の決定。案内していない操作なので、
// 失敗を伝えても何をすればよいか分からない。mainscreen.ts の末尾）。
//
// ⚠️ **文言に「棚」と書かないこと**（画面の語彙は「棋譜」。frontend/src/AGENTS.md の 13）。
//
// ⚠️ **どれも Service のメソッドにしない**（パッケージの関数にしてある）。`IssueService` は
// Wails に登録する Service なので、公開メソッドはそのままフロントの API になる。

// 問題の鍵。**同じ問題は同じ鍵で上書き・取り消す**（直ったら ⚠ から消えるように）。
const (
	issueConfig     = "config"
	issueLog        = "log"
	issueCrash      = "crash"
	issueRecognizer = "recognizer"
	issueStrip      = "recognizer-strip"
	issueKifuDB     = "kifudb"
	issueStudyStore = "studystore"
	issueMainWindow = "main-window"
)

// recognizerEffect は認識器が無いときに何ができないか。
const recognizerEffect = "撮った画像から盤面を読めません（撮ること・棋譜の読み込み・解析はできます）"

// recognizerModeLabel は段の呼び名（画面に出す）。
func recognizerModeLabel(mode string) string {
	switch mode {
	case config.SutemeSourceDir:
		return "学習データ"
	case config.SutemeSourceModel:
		return "配布モデル"
	case config.SutemeSourceEmbed:
		return "焼き込み"
	}
	return mode
}

// NewStartupIssues は ⚠ の一覧を作り、ログの準備と前回の異常終了の問題を載せる。
// 起動はできたが足りないもの・できないこと（2026-10-04）。メイン画面のツールバーの ⚠ が
// 一覧にする。**どれも起動は止めない**（設計原則3）。載せ方はこのファイル。
func NewStartupIssues(logErr error) *IssueService {
	issues := NewIssueService()
	issues.SetLogDir(log.Dir())
	if logErr != nil {
		effect := ""
		if log.Dir() == "" {
			effect = "問題が起きても記録が残りません"
		}
		issues.Set(Issue{
			Key: issueLog, Level: IssueWarn,
			Title: "ログの準備で問題がありました", Effect: effect, Detail: logErr.Error(),
		})
	}
	// 異常終了の記録（log/crash.go）。前回のものが残っていれば ⚠ に出す。
	if prev, err := log.CatchCrash(); err != nil {
		log.Warn("異常終了の記録を用意できませんでした", "error", err)
	} else if prev != "" {
		log.Warn("前回は異常終了していました", "record", prev)
		issues.Set(Issue{
			Key: issueCrash, Level: IssueWarn,
			Title: "前回は異常終了しました", Detail: prev,
		})
	}
	return issues
}

// SyncRecognizerIssue は認識器の読み込み結果を ⚠ に合わせる（読み直すたびに呼ぶ）。
//
// 認識器は 3 段（学習データ → 配布モデル → 焼き込み。2026-10-04）で、出すのは 3 つ:
//
//   - **どの段も読めない** … 赤。盤面が読めない
//   - **置いてあるのに使えなかった段がある**（Skipped）… 黄。下の段で動いている
//   - **盤の縁の判定データが無い** … 黄。盤の位置が 1 マス滑ることがある
func SyncRecognizerIssue(issues *IssueService, st recognize.RecognizerStatus) {
	switch {
	case !st.Ready:
		issues.Set(Issue{
			Key: issueRecognizer, Level: IssueError,
			Title: "認識器がありません", Effect: recognizerEffect,
			Detail: strings.Join(append([]string{st.Error}, st.Skipped...), "\n"),
		})
	case len(st.Skipped) > 0:
		issues.Set(Issue{
			Key: issueRecognizer, Level: IssueWarn,
			Title:  "指定した認識器を使えないので、" + recognizerModeLabel(st.Mode) + "で動いています",
			Detail: strings.Join(st.Skipped, "\n"),
		})
	default:
		issues.Clear(issueRecognizer)
	}

	if st.Ready && st.StripError != "" {
		issues.Set(Issue{
			Key: issueStrip, Level: IssueWarn,
			Title:  "盤の縁の判定データを読み込めません",
			Effect: "盤の位置が 1 マス滑ったまま認識することがあります",
			Detail: st.StripError,
		})
	} else {
		issues.Clear(issueStrip)
	}
}

// SyncKifuDBIssue は棋譜データベースを開けたかを ⚠ に合わせる（開き直すたびに呼ぶ）。
func SyncKifuDBIssue(issues *IssueService, st KifuDBStatus) {
	if st.Ready || st.Error == "" {
		issues.Clear(issueKifuDB)
		return
	}
	detail := st.Error
	if st.Path != "" {
		detail = st.Path + "\n" + st.Error
	}
	issues.Set(Issue{
		Key: issueKifuDB, Level: IssueError,
		Title:  "棋譜データベースを開けません",
		Effect: "棋譜タブに保存・一覧できません（棋譜の読み込みと解析はできます）",
		Detail: detail,
	})
}

// ReportMainWindowStuck は、枠の準備が来ないのでメイン画面だけを出したことを ⚠ に載せる
// （`_cmd/ikkyoku` の watchMainReveal が待ち時間 after のあとに呼ぶ。2026-10-04。revealIfStuck）。
func ReportMainWindowStuck(issues *IssueService, after time.Duration) {
	issues.Set(Issue{
		Key: issueMainWindow, Level: IssueError,
		Title:  "ガイド枠の画面を用意できませんでした",
		Effect: "撮れないことがあります",
		Detail: fmt.Sprintf("起動から %v たっても枠の画面の準備が終わらなかったため、メイン画面だけを出しました", after),
	})
}
