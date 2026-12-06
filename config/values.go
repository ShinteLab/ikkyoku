package config

// 選択肢の正規化（評価値の軸・ログの細かさ・テーマ）と、秒数・棋譜の自動更新の間隔の既定の解決。
// 2026-12-06 に config.go から分けた。知らない値は読める値に丸めて安全側に倒す。

import "strings"

// 評価値グラフの縦軸（`Config.EvalGraphAxis`）。
//
// ⚠️ **この値はフロントの `EvalMode` と同じ綴りにすること**
// （`evalgraph.ts`）。設定に入る文字列なので、片方だけ変えると
// **保存された軸が読めなくなって既定に戻る。**
const (
	// EvalAxisEval は評価値そのまま（既定）。
	EvalAxisEval = "eval"
	// EvalAxisScaled は折れた目盛り（0 の近くを広げ、詰みまで畳む）。
	EvalAxisScaled = "scaled"
	// EvalAxisWinRate は勝率。
	EvalAxisWinRate = "winrate"
)

// NormalizeEvalAxis は縦軸の指定を**知っている値に倒す**（既定は評価値）。
//
// ⚠️ **倒す先を勝率や折れた目盛りにしないこと。** 打ち間違いや将来の版で
// 書かれた値を読んだときに**縦軸が勝手に変わって見える**（折れ線の形そのものが
// 変わるので、壊れたように読める）。**素の評価値が一番「何も足していない」軸。**
func NormalizeEvalAxis(v string) string {
	switch v {
	case EvalAxisScaled, EvalAxisWinRate:
		return v
	default:
		return EvalAxisEval
	}
}

// LogLevelOption はログの細かさの選択肢 1 つ（`Config.LogLevel`）。
type LogLevelOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// LogLevelOptions は選べるログの細かさ（2026-10-11）。Value は log のレベルの名前で、空は既定。
//
// ⚠️ **フロントにこの表を書かないこと**（`ThemeOptions` と同じ）。
var LogLevelOptions = []LogLevelOption{
	{Value: "", Label: "既定"},
	{Value: "TRACE", Label: "TRACE"},
	{Value: "DEBUG", Label: "DEBUG"},
	{Value: "INFO", Label: "INFO"},
	{Value: "NOTICE", Label: "NOTICE"},
	{Value: "WARN", Label: "WARN"},
	{Value: "ERROR", Label: "ERROR"},
}

// NormalizeLogLevel はログの細かさの指定を**知っている値に倒す**（大文字にそろえ、知らない値は既定 = 空）。
func NormalizeLogLevel(v string) string {
	v = strings.ToUpper(strings.TrimSpace(v))
	for _, o := range LogLevelOptions {
		if o.Value == v {
			return v
		}
	}
	return ""
}

// 画面の配色（`Config.Theme`）。
//
// ⚠️ **"dark" / "light" はフロントの `<html data-theme>` と同じ綴りにすること**
// （`theme.ts`・`css/base.css`）。設定に入る文字列なので、片方だけ変えると
// **保存された配色が読めなくなって既定に戻る。**
const (
	// ThemeDark はダーク（既定）。
	ThemeDark = "dark"
	// ThemeLight はライト。
	ThemeLight = "light"
	// ThemeSystem は OS の設定に合わせる。
	ThemeSystem = "system"
)

// ThemeOption は配色の選択肢 1 つ（画面に出す）。
type ThemeOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ThemeOptions は選べる配色の一覧。
//
// ⚠️ **フロントにこの表を書かないこと**（`GyokuOptions` と同じ）。
var ThemeOptions = []ThemeOption{
	{Value: ThemeDark, Label: "ダーク"},
	{Value: ThemeLight, Label: "ライト"},
	{Value: ThemeSystem, Label: "OS の設定に合わせる"},
}

// NormalizeTheme は配色の指定を**知っている値に倒す**（既定はダーク）。
//
// ⚠️ **倒す先をライトや "system" にしないこと。** 打ち間違いや将来の版で
// 書かれた値を読んだときに**画面の色が勝手に変わる**。ダークは
// ライトを足す前からの配色で、**何も選んでいない人が見ていた画面**。
func NormalizeTheme(v string) string {
	switch v {
	case ThemeLight, ThemeSystem:
		return v
	default:
		return ThemeDark
	}
}

// DefaultAnalyzeSeconds は「考える秒数」の既定（解析タブ）。
//
// ⚠️ **短すぎず、待たされすぎない線。** 連続解析では「手数 × 秒数」がそのまま
// 所要時間になるので（150 手なら 3 秒で 7 分半）、既定を伸ばすと**通しで解析する
// のが現実的でなくなる**。
const DefaultAnalyzeSeconds = 3

// ThinkSeconds は「考える秒数」を返す（**0 は無制限**）。
//
// ⚠️ **「未設定なら既定」の解決はここ 1 か所。** 呼び出し側にもフロントにも
// 書かないこと（既定を変えたときに食い違う。`DisplayName` / 折れ線の色と同じ）。
func (c Config) ThinkSeconds() int {
	if c.AnalyzeSeconds == nil {
		return DefaultAnalyzeSeconds
	}
	if *c.AnalyzeSeconds < 0 {
		// 手で書き換えて壊れている。**無制限として扱う**（解析できなくしない）。
		return 0
	}
	return *c.AnalyzeSeconds
}

// BatchThinkSeconds は連続解析の 1 手の秒数を返す（**必ず 1 以上**。無制限は無い）。
//
// まだ選んでいなければ「考える秒数」を引き継ぐ（それまで連続解析はそちらで回っていた
// ので、上げた直後に秒数が変わらないように）。それも無制限なら既定。
// ⚠️ **「未設定なら既定」の解決はここ 1 か所**（`ThinkSeconds` と同じ約束）。
func (c Config) BatchThinkSeconds() int {
	if c.BatchSeconds > 0 {
		return c.BatchSeconds
	}
	if s := c.ThinkSeconds(); s > 0 {
		return s
	}
	return DefaultAnalyzeSeconds
}

// PlayThinkSeconds はエンジンと対局するときの 1 手の秒数を返す（**必ず 1 以上**。無制限は無い）。
//
// まだ選んでいなければ連続解析の秒数を引き継ぐ（どちらも「1 手に何秒」の値で、
// 無制限が無いのも同じ）。⚠️ **「未設定なら既定」の解決はここ 1 か所**。
func (c Config) PlayThinkSeconds() int {
	if c.PlaySeconds > 0 {
		return c.PlaySeconds
	}
	return c.BatchThinkSeconds()
}

// DefaultKifuFollowMinutes は棋譜の自動更新の間隔の既定（分）。
//
// ⚠️ **短くしないこと。** 相手は将棋連盟などの中継サーバで、こちらは 1 人の
// 観戦者。1 手に数分かかる対局が普通なので、数分おきで追いつける
// （2026-09-26 に 30 秒から 5 分へ）。
const DefaultKifuFollowMinutes = 5

// KifuFollowInterval は棋譜の自動更新の間隔（分）を返す。
//
// ⚠️ **「未設定なら既定」の解決はここ 1 か所。** フロントに書かないこと。
func (c Config) KifuFollowInterval() int {
	if c.KifuFollowMinutes <= 0 {
		return DefaultKifuFollowMinutes
	}
	return c.KifuFollowMinutes
}
