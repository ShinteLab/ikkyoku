package main

import "strings"

// ビルドのときに `_cmd/build.go ldflags` が -ldflags -X で埋め込む（`build/<OS>/Taskfile.yml` の
// `BUILD_INFO`）。配るビルド（`build.go deploy`）では buildVersion と buildLabel は空。
var (
	buildVersion string // 次の版。空なら `version` ファイルの版
	buildLabel   string // 版の後ろに + で付ける印（DEV / Local）
	buildCommit  string // ビルドしたコミット。起動ログにだけ出す（`wails3 dev` では空）
)

// displayVersion は起動ログと設定タブに出す版。
//
// 配るビルドは `version` ファイルの値そのまま。**`wails3 dev` は `次の版+DEV`、試し入れ
// （`build.go install`）は `次の版+Local`**（0.2.3 → 0.2.4+DEV）。`version` は**最後に配った版**に
// なっているので、そのまま名乗ると、配った exe と手元のコードのどちらのログか見分けが付かない。
//
// ⚠️ **次の版を実行中に決めないこと**（タグを見ないと決まらないが、入れた exe はリポジトリの外で動く）。
// ⚠️ **`version` ファイルは書き換えないこと**（表示だけの話。唯一の正は `_cmd/build.go` が扱う）。
func displayVersion() string {
	v := strings.TrimSpace(version)
	if buildVersion != "" {
		v = buildVersion
	}
	if buildLabel != "" {
		v += "+" + buildLabel
	}
	return v
}
