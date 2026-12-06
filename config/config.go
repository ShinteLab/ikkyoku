// Package config は**アプリ全体の設定**（読み書き・既定の解決・正規化）。
//
// 標準ライブラリとルートパッケージ（`ikkyoku`）の `Region` だけに依存する。
// ⚠️ **撮る層（ルートパッケージ）からは参照しない**（依存の向きは `config → ikkyoku` だけ）。
// 2026-11-13 にルートパッケージの `config.go` から移した（ルートは「画面の指定領域を画像にする層」で、
// 設定はそれとは別の関心）。⚠️ **JSON のキーは変えない**（利用者の設定ファイルが読めなくなる）。
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ShinteLab/ikkyoku"
)

// Config は永続化する設定（ディスプレイ番号・領域・保存先）。
// CLI のフラグが指定された場合はフラグを優先し、Config はあくまで既定値の置き場所として使う。
type Config struct {
	Display *int            `json:"display,omitempty"`
	Region  *ikkyoku.Region `json:"region,omitempty"`
	OutDir  string          `json:"outDir,omitempty"`
	Hotkey  string          `json:"hotkey,omitempty"`

	// SutemeDataDir は suteme の学習ディレクトリ(training_data_v*.bin / strip_data_v1.bin)。
	// **自分で育てた学習データ**で、認識器の 3 段の 1 段目(SutemeSource 参照)。
	//
	// 空ならこの段は無い(⚠️ suteme 既定の探索 —— カレントディレクトリ → 実行ファイルの隣 ——
	// には任せない。2026-10-04)。
	// 指定できるようにしてあるのは、**学習データが 3.5MB 級で、しかも育て続けるもの**
	// だから。実行ファイルの隣にコピーを置く運用にすると、更新のたびにコピーし直す必要が
	// あり、古いデータで認識してしまう事故が起きる。開発中は suteme のリポジトリを
	// 直接指しておけば、データを更新した結果がそのまま反映される。
	SutemeDataDir string `json:"sutemeDataDir,omitempty"`

	// SutemeModelDir はダウンロードした配布モデル(suteme の配布用の書き出し: training_data_v*.bin(.gz) /
	// strip_data_v1.bin(.gz) / export.json)を置いたディレクトリ。認識器の 3 段の 2 段目(2026-10-04)。
	//
	// **空なら既定の置き場所**(`DefaultModelDir`。%LOCALAPPDATA%\ikkyoku\model)。解決は ModelDir の 1 か所。
	// ⚠️ **exe の隣を既定にしないこと** —— Program Files には書けず、exe を置き換えるたびに
	// 一緒に動かすことになる。
	SutemeModelDir string `json:"sutemeModelDir,omitempty"`

	// SutemeSource は認識器(駒種推論器と盤の縁の帯の判定器)をどこから読むか。
	//
	// **認識器は 3 段**(2026-10-04): 1. 学習データ(SutemeDataDir) → 2. 配布モデル
	// (SutemeModelDir) → 3. 焼き込み。**基本は焼き込みで動き、置いたもの・育てたものが
	// あればそちらを使う。** 値は「どの段から見始めるか」:
	//
	//	"" / "auto" … 1 段目から(既定)
	//	"dir"       … 1 段目から(auto と同じ順。学習データを使う意思表示として残してある)
	//	"model"     … 2 段目から(学習データは見ない)
	//	"embed"     … 3 段目から(焼き込みだけ)
	//
	// **見始めた段から下へ順に見て、読めた最初の段を使う。** 置かれていない段は黙って
	// 飛ばし、**置いてあるのに読めなかった段は ⚠ に出して**下へ落とす。下に何も無ければ
	// 上の段も見る(焼き込みの無いビルドで "embed" にしていても動くように)。
	// 解決は `recognize` の `recognizerOrder` / `LoadSources`。
	// 設計原則3(段階的に劣化する)のとおり、**どれも読めなくてもアプリは動く**(盤面が読めないだけ)。
	SutemeSource string `json:"sutemeSource,omitempty"`

	// FitOnStartup は起動時に盤面を探してガイド枠を合わせるか。
	//
	// **既定は false(探さない)。** 枠の位置はユーザーが手で合わせたものなので、
	// 起動のたびに勝手に動かすのを既定の挙動にはしない。有効にすると毎回の起動で
	// 一度だけ探す(GUI の設定タブから切り替える)。
	//
	// omitempty を付けていないのは、**切ってあること自体を設定ファイルに残す**ため。
	// このファイルは手で編集する前提でもあるので、キーが消えると存在に気づけない。
	FitOnStartup bool `json:"fitOnStartup"`

	// ClickThrough はガイド枠の内側のクリックを、後ろの画面へ素通しするか。
	//
	// **枠は中継の「上」に重ねる最前面のウィンドウ**（AlwaysOnTop）なので、
	// 合わせたあとは**その下にある中継のシークバーや再生ボタンが押せない**。
	// 押すには枠をどかすしかなく、どかすと位置合わせがやり直しになる。
	// これを有効にすると、**撮る範囲の内側だけ**がマウスに対して透明になる
	// （Windows の `WS_EX_LAYERED | WS_EX_TRANSPARENT`。⚠️ **TRANSPARENT だけでは
	// 全く効かない** —— 実測で確かめた。`_cmd/ikkyoku/clickthrough_windows.go`）。
	//
	// ⚠️ **素通しにするのは「撮る範囲の内側」だけで、枠ごとではない。**
	// ツールバー（撮る・□・✕・ドラッグ移動）と縁のリサイズ領域は押せるままにする
	// —— 枠ごと素通しにすると、**この設定を切るまで枠を動かすことも撮ることも
	// できなくなる**（切る口は設定タブにしか無い）。切り替えの実装は
	// `_cmd/ikkyoku/capture_windows.go` の `watchCursor`。
	//
	// **既定は false。** 枠は「今どこを撮るか」を示す道具なので、押せると
	// 思って押したクリックが後ろへ抜けるのを既定の挙動にはしない。
	//
	// ⚠️ **Windows のみ。** 他 OS ではスタブが何もしない（設定は保存できる）。
	//
	// omitempty を付けていないのは FitOnStartup と同じ理由（切ってあること自体を残す）。
	ClickThrough bool `json:"clickThrough"`

	// FollowFirst は**中継を追っているあいだ、盤の読みを外部エンジンより優先するか**（2026-10-07）。
	//
	// **既定は false（解析を優先）。** 解析がこのアプリの本命なので、エンジンの CPU を勝手に削らない。
	// 有効にすると、**追っているあいだだけ** ikkyoku が起動した外部エンジンのプロセスの優先度を
	// 「通常以下」に下げ、81 マスの読み（エンジンと取り合うと 2 秒強が 8 秒に延びた）が先に CPU を
	// 使えるようにする。エンジンは空いた CPU では今までどおり全力で回る。止めたら「通常」に戻す。
	// ⚠️ **同梱エンジンには効かない**（ikkyoku と同じプロセスで動く）。
	// omitempty を付けないのは FitOnStartup と同じ理由（切ってあること自体を残す）。
	FollowFirst bool `json:"followFirst"`

	// FollowDebug は**中継を追うときに、デバッグ用の録画とログを残すか**（2026-10-11）。
	//
	// **既定は false（残さない）。** 録画（手を決めた 1 枚・繋がらなかった周の PNG）と追従のログ
	// （ikkyoku-follow_<日付>.log）は調べるための記録で、ふだん使うときに溜める理由が無い（1 局で 200MB を超えた）。
	// dev でも配る exe でも、この設定だけで決まる。置き場所は一時ディレクトリの ikkyoku（`log.DefaultDir`）で、
	// 録画は 1 週間・ログは 90 日（`log.KeepDays`。2 日前より前は gzip）より古いものは消す。⚠️ **切ってあっても追従の警告は本体のログに出る**。
	FollowDebug bool `json:"followDebug,omitempty"`

	// LogLevel は**ログの全体のレベル**（2026-10-11）。空は既定（dev は INFO・配る exe は NOTICE）。
	//
	// INFO は開発中に参考になるもの、NOTICE は常に残しておきたいもの（起動した版など）という線引きで、
	// 配る exe でも何かあったときに画面から細かくできるようにする。値は `LogLevelOptions` の Value。
	// ⚠️ **知らない値は既定に倒す**（`NormalizeLogLevel`）。実行ファイルの隣の ikkyoku-log.json の
	// パッケージごとの指定はそのまま効き、全体のレベルだけこちらが勝つ。
	LogLevel string `json:"logLevel,omitempty"`

	// EvalGraphDetached は評価値グラフを**別ウィンドウに切り離しているか**
	// （2026-09-08）。
	//
	// **ペインのままだと盤の大きさに効く**（`--board-size` がグラフの高さを
	// 引いている）ので、盤を好きな大きさにしたい人のために窓へ出せるようにした。
	// ⚠️ **切り離しているあいだ、メイン画面のペインは出さない**（同じ値を
	// 2 か所に描かない）。
	//
	// **起動のたびにドックへ戻さないため**に残す。⚠️ **枠の表示（残さない）とは
	// 扱いが違う** —— あちらは「撮るときだけ使う道具」だが、こちらは
	// **画面の組み方の好み**なので、次の起動でも同じ形で始まってほしい。
	//
	// omitempty を付けていないのは ClickThrough と同じ理由（切ってあること自体を残す）。
	EvalGraphDetached bool `json:"evalGraphDetached"`

	// StudyPaneDetached は**候補手の面**（警告・解析の行・エンジンのカード）を
	// 別ウィンドウに切り離しているか（2026-09-08。2026-09-12 に**手順を分けた**）。
	//
	// **盤の大きさに依存しない大きさで見たい**というのが切り離しの目的
	// （`--board-size` は右の列の幅を引いている）。⚠️ **評価値グラフとは別の設定**
	// —— 片方だけ切り離す使い方が普通なので、1 つにまとめない。
	//
	// ⚠️ **2026-09-12 に意味が狭まった。** 以前は右の列まるごとだったが、
	// **候補手と手順を別々の窓に出せる**ようにしたので、ここが持つのは
	// **候補手の面だけ**（手順は MovePaneDetached）。⚠️ **古い設定ファイルでは
	// 「右の列ごと切り離していた」が「候補手だけ切り離している」になる** ——
	// 手順はドックに残るので、**何も見えなくなることはない**（設計原則3）。
	//
	// ⚠️ **切り離しているあいだ、メイン画面の候補手の面は出さない**（同じ値を
	// 2 か所に描かない）。**起動のたびにドックへ戻さない**のも評価値グラフと同じ。
	StudyPaneDetached bool `json:"studyPaneDetached"`

	// MovePaneDetached は**手順の面**（手順の見出しの行・手順のツリー）を
	// 別ウィンドウに切り離しているか（2026-09-12）。
	//
	// ⚠️ **候補手（StudyPaneDetached）とは別の設定。1 つにまとめないこと** ——
	// 「盤と手順を並べて、候補手は大きな別窓で読む」「盤と候補手を並べて、
	// 手順だけ長い窓で辿る」のどちらも普通の使い方で、**どちらを外に出すかは
	// そのときの読み方で変わる**。
	//
	// ⚠️ **両方を切り離すと、メイン画面の右の列そのものが消える**（盤が
	// 目いっぱい広がる）。そのときも**解析を持っているのは候補手の面**なので、
	// 連続解析は向こうの窓が回す（手順の窓のボタンは持ち主へ頼むだけ）。
	MovePaneDetached bool `json:"movePaneDetached"`

	// EvalGraphAxis は評価値グラフの**縦軸**（2026-09-13）。
	//
	//	"eval"    … 評価値そのまま（センチポーン。**±3000 で頭打ち**）
	//	"scaled"  … 折れた目盛り（**±500 までで上下半分、±30000 まで畳む**）
	//	"winrate" … 先手の勝率（0〜100%）
	//
	// **どれも同じ点の別の読み方**で、記録している点は 1 つも変わらない
	// （点は評価値も勝率も持っている。`app.EvalPoint`）。
	//
	// ⚠️ **"scaled" は "eval" の代わりではない。** 素の評価値グラフは
	// **そのまま残すこと** —— 目盛りが等間隔であることに意味がある読み方
	// （傾きがそのまま点差の動き）で、畳んだ軸はそれを捨てている。
	//
	// ⚠️ **"winrate" は "scaled" の代わりでもない。** 勝率は
	// **「勝率で見たい人のための軸」**であって、0 の近くを広げるための
	// 手段として足したものではない（既定のポナンザ定数 1500 では、
	// ±500 の帯の傾きは線形とほとんど変わらない）。
	//
	// ⚠️ **知らない値は "eval" に倒す**（`NormalizeEvalAxis`）。空も同じなので、
	// **この項目を知らない設定ファイルは今までどおり評価値で開く。**
	EvalGraphAxis string `json:"evalGraphAxis,omitempty"`

	// Theme は画面の配色（2026-10-02）。
	//
	//	"dark"   … ダーク（**既定**。ライトを足す前からの配色そのまま）
	//	"light"  … ライト
	//	"system" … OS の設定に合わせる（解決するのはフロント。OS の設定は
	//	           WebView の `prefers-color-scheme` でしか読めないため）
	//
	// ⚠️ **知らない値はダークに倒す**（`NormalizeTheme`）。空も同じなので、
	// **この項目を知らない設定ファイルは今までどおりダークで開く。**
	// ⚠️ **盤と駒の色は変えない**（`<shogi-board>` が同じ色で描く。配色は盤の外だけ）。
	Theme string `json:"theme,omitempty"`

	// HideWinRateBar は解析タブの**勝率バー（評価値バー）を隠しているか**
	// （2026-09-10）。切り替えるのは**解析タブの黒地の右クリック**（盤と駒台の上では
	// 掴んだ駒を離す操作が先に居るので出さない）。
	//
	// **中継を観ながら使うので「評価値を見たくない」場面がある** ——
	// 盤の真上の帯は目に入るのを避けようが無いので、消せる口を用意した。
	// ⚠️ **解析そのものは止めない**（帯を出さないだけで、候補手も評価値も
	// 右の列には出る）。**見たくないものだけを消す**のがこの設定の役目。
	//
	// ⚠️ **「隠しているか」で持つこと**（`ShowWinRateBar` にしない）。
	// bool のゼロ値は false なので、**設定ファイルに何も書かれていない状態＝表示**
	// になる。逆にすると、古い設定ファイルで開いたときに帯が消えたまま始まる。
	//
	// ⚠️ **画面の組み方の好みなので、次の起動でも同じ形で始める**
	// （EvalGraphDetached と同じ扱い）。
	HideWinRateBar bool `json:"hideWinRateBar"`

	// HidePlayerNames は解析タブの**対局者名を隠しているか**（2026-09-10）。
	// 切り替えるのは勝率バーと同じ**解析タブの黒地の右クリック**。
	//
	// ⚠️ **勝率バーとは別の設定**（切り離しの 2 つと同じ理由）。
	// **帯だけ消して名前は残す**（誰の対局かは見ていたい）も、
	// **両方消す**（盤を大きくしたい）も、どちらも普通の使い方。
	//
	// ⚠️ **両方隠したときだけ、盤の上の 1 行そのものが消える**
	// （`--winrate-h` を返して盤が 34px 大きくなる）。片方でも出ているなら
	// 行は残るので、**盤の大きさは変わらない。**
	//
	// ⚠️ `HideWinRateBar` と同じく**「隠しているか」で持つこと。**
	HidePlayerNames bool `json:"hidePlayerNames"`

	// FlipWinRateBar は解析タブの**勝率バーの左右を入れ替えているか**（2026-10-02）。
	// 既定は**左が後手・右が先手**で、立てると**左が先手・右が後手**になる。
	// 切り替えるのは勝率バーと同じ**解析タブの黒地の右クリック**。
	//
	// ⚠️ **盤の視点（表示の反転）とは別物。** あちらはその場かぎりで、帯は動かさない
	// （帯は盤ではなく横棒なので、上下の視点と対応が無い）。こちらは
	// **横棒をどちら向きで読みたいかの好み**なので、視点に連動させない。
	// ⚠️ **入れ替わるのは帯と対局者名だけ**（名前は帯の左右に並んでいるので一緒に動く）。
	// **駒台は動かさない**（あれは盤の一部で、遠い側が左上・近い側が右下のまま）。
	//
	// ⚠️ **ゼロ値が既定になる向きで持つこと**（立っていない＝今までどおり）。
	// この項目を知らない古い設定ファイルでも、帯の向きが変わらずに始まる。
	FlipWinRateBar bool `json:"flipWinRateBar"`

	// ShowMoveComment は解析タブの**手順の下にコメント欄を出しているか**（2026-10-04）。
	// 切り替えるのは**手順の左下のボタン**。欄には今見ている手の棋譜のコメントが出る。
	//
	// ⚠️ **既定は出さない**（ゼロ値 = 出さない）。手順の列は縦の取り合いが厳しく、
	// コメントの無い棋譜（撮った局面・解析だけの検討）では欄が空のまま場所を取る。
	// ⚠️ **画面の組み方の好みなので、次の起動でも同じ形で始める**
	// （`HideWinRateBar` と同じ扱い）。
	ShowMoveComment bool `json:"showMoveComment"`

	// SkipStudyResume は**起動したときに前回の検討を開かないか**（2026-12-06）。
	// 設定タブの「起動したら前回の検討を開く」の裏返し（チェックが外れていれば立つ）。
	//
	// ⚠️ **ゼロ値が既定になる向きで持つこと**（立っていない＝今までどおり開く）。
	// この項目を知らない古い設定ファイルでも、前回の続きから始まる。
	// ⚠️ **止めるのは起動時に開くことだけ**（`StudyStore.Restore` を呼ばない）。控えは今までどおり書き、
	// 棋譜タブの「解析する」や同じ棋譜の読み込み直しで続きを開く口（`RestoreGame` / `RestoreKey`）は止めない
	// —— 控えごと止めると、積み上げた枝と評価値が次に開いたときに消える。
	// omitempty を付けないのは FitOnStartup と同じ理由（切ってあること自体を残す）。
	SkipStudyResume bool `json:"skipStudyResume"`

	// Training は訂正した局面を suteme の学習用サーバへ送る設定。
	Training TrainingConfig `json:"training"`

	// AnalyzeSeconds は解析タブの「考える秒数」。
	//
	// ⚠️ **ポインタなのは 0 に意味があるから**（`0` = 無制限）。値で持って
	// `omitempty` を付けると、**「無制限」を選んだ設定がファイルから消えて、
	// 次の起動で既定（3 秒）に戻る**。nil が「まだ選んでいない」。
	//
	// **既定値はここに書かない**（解決は `Config.ThinkSeconds`）。
	//
	// ⚠️ **連続モードのチェックとは扱いが違う**（あちらは起動のたびに入で始まる
	// その場かぎりの操作）。秒数は**待ち時間を決める値**なので、**選び直しを毎回やらせない。**
	// ⚠️ **連続解析はこれを使わない**（`BatchSeconds`。2026-10-08 に分けた）。
	AnalyzeSeconds *int `json:"analyzeSeconds,omitempty"`

	// BatchSeconds は**連続解析の 1 手の秒数**（2026-10-08）。押したときの
	// ダイアログで選び、次に押したときの初期値になる。
	//
	// ⚠️ **「考える秒数」（`AnalyzeSeconds`）とは別に持つ。** あちらは 1 局面を
	// 見続けるための値で「無制限」のことが多く、それを連続解析に使うと
	// **押すたびに秒数を選び直す**ことになっていた。
	// ⚠️ **無制限（0）は無い**（1 手目で考え続けて次へ進めない）ので、値で持って
	// **0 = まだ選んでいない**とする（ポインタにしない）。
	//
	// **既定値はここに書かない**（解決は `Config.BatchThinkSeconds`）。
	BatchSeconds int `json:"batchSeconds,omitempty"`

	// PlaySeconds は**エンジンと対局するときにエンジンが 1 手に考える秒数**（2026-12-03）。
	// 「エンジンと対局」のモーダルで選び、次に開いたときの初期値になる。
	//
	// ⚠️ **連続解析の秒数（`BatchSeconds`）とは別に持つ。** あちらは手順を通して
	// 評価値を付けるための値で、対局の相手の強さとは使い道が違う。
	// ⚠️ **無制限（0）は無い**（エンジンが指さない）ので、値で持って **0 = まだ選んでいない**。
	//
	// **既定値はここに書かない**（解決は `Config.PlayThinkSeconds`）。
	PlaySeconds int `json:"playSeconds,omitempty"`

	// KifuFollowMinutes は棋譜の自動更新で**何分ごとに取り直すか**（2026-09-26）。
	//
	// ⚠️ **画面には出していない**（設定ファイルを手で書くだけ）。自動更新の
	// アイコンの近くに分数の欄を増やさない、という判断（手順の見出しの行は
	// 既に混んでいる）。**0（未設定）と負の値は既定**（解決は
	// `Config.KifuFollowInterval` の 1 か所。**ここに既定値を書かないこと**）。
	KifuFollowMinutes int `json:"kifuFollowMinutes,omitempty"`

	// PonanzaConstant は評価値を勝率に直すときの定数（解析タブの勝率バー）。
	//
	//	勝率(先手) = 1 / (1 + exp(-評価値 / この値))
	//
	// **0 なら既定の 1500**（既定値の解決は `analyze.PonanzaConstantOr` の 1 か所。
	// **ここに既定値を書かないこと**）。設定できるようにしてあるのは、
	// **エンジンによって評価値の尺度が違う**から（⚠️ 特に自作 `engine` の PST は
	// 手作り・未調整なので、そのままでは勝率が振り切れやすい）。
	PonanzaConstant float64 `json:"ponanzaConstant,omitempty"`

	// Engines は登録した USI エンジンの一覧。
	//
	// **1 つに絞らない**（2026-08-11）。検討ツールとして実用になるかは繋ぐエンジンの
	// 棋力で決まるが、**どのエンジンが正しいかは局面によって違う**。同じ局面を
	// 複数のエンジンに読ませて評価値を並べられることが「別の選択も一つの局として
	// 辿る」という構想に効く（`Enabled` を付けたものが同時に走る）。
	//
	// **空なら同梱のエンジン 1 つ**として扱う（`EngineList`）。設定ファイルを
	// 作っていない状態でも解析できる、という既定の挙動を変えないため。
	Engines []EngineEntry `json:"engines,omitempty"`

	// Engine は**旧形式**（単一エンジン）の設定。
	//
	// ⚠️ **読み込んだ時点で Engines へ移し、この欄は捨てる**（`LoadConfig`）。
	// 次に保存したときにファイルからも消える。**新しいコードはここを読まないこと。**
	Engine *EngineConfig `json:"engine,omitempty"`

	// PieceFonts は登録した駒フォント（＝端末のフォントから焼く駒の字）の一覧。
	//
	// **同梱フォントを配れる範囲が狭いのでこうなっている**（`piecefont` の
	// パッケージコメント）。登録は端末の中の話で、**焼いたフォントは
	// ディスクにも残さないし配りもしない。**
	//
	// ⚠️ **空なら同梱の駒フォント 1 つだけ**（`PieceFontList` は空を返し、
	// 画面は「同梱」を選んでいる状態になる）。エンジンと違って
	// **「登録が無いと動かない」ということが無い**ので、既定を差し込まない。
	PieceFonts []PieceFontEntry `json:"pieceFonts,omitempty"`

	// Gyoku は王を玉で書くか。**先後を選べる**（`GyokuNone` / `Black` / `White` / `Both`）。
	//
	// **玉は王将/玉将という駒そのものの呼び分け**（上位者が王）なので、
	// 片側だけがありうる。⚠️ **左馬と扱いを揃えないこと**（あちらは盤全体）。
	//
	// ⚠️ **知らない値は「王のまま」に倒す**（`NormalizeGyoku`）。
	// `<shogi-board>` の `gyoku` 属性は「値なし・知らない値なら両方」だが、
	// **あちらは属性が付いている時点で「玉を使う」と言っている**のに対し、
	// こちらは**使うかどうかも含めて表す欄**なので既定が違う。
	Gyoku string `json:"gyoku,omitempty"`

	// HidariUma は馬を左馬（馬の左右反転。縁起物の飾り駒の字）で書くか。
	//
	// ⚠️ **先後の区別は無い**（盤全体）。左馬は**盤の見た目の選択**なので、
	// 使うと決めたら両方そうなる（`core/web/README.md`）。
	HidariUma bool `json:"hidariUma,omitempty"`

	// PieceColor は駒の字の色（`#rrggbb`）。**空なら既定**（`DefaultPieceColor`）。
	//
	// ⚠️ **既定値の解決は `PieceInk` の 1 か所。** ここに書かないこと
	// （`PonanzaConstant` / 折れ線の色と同じ）。
	PieceColor string `json:"pieceColor,omitempty"`

	// PieceOpacity は駒の字の濃さ（0〜1）。**0 なら既定**（＝1.0、そのまま）。
	//
	// **字の強いフォント（太い明朝・毛筆）は少し薄いほうが盤に映える。**
	// 端末のフォントを選べるようにした以上、書体ごとに濃さを合わせたくなる。
	//
	// ⚠️ **色と別に持つのは設定ファイルの都合**（色を変えても濃さが消えない）。
	// **画面に渡すときは 1 つの rgba にまとめる**（`PieceInk`）——
	// 別々に配ると、HTML で駒を描く側が element の `opacity` を使うことになり
	// **背景ごと透ける。**
	PieceOpacity float64 `json:"pieceOpacity,omitempty"`

	// BoardColor は盤面（木地）の色（`#rrggbb`。2026-10-02）。**空なら既定**
	// （`DefaultBoardColor`）。LineColor は盤の枠・罫線・星と、解析タブの駒台の縁の色。
	// StandColor は解析タブの駒台の色。
	//
	// **駒の字の色と同じ扱い**（好みで選ぶ見た目）。⚠️ **テーマ（`Theme`）で
	// 切り替えないこと** —— 盤の見た目は画面の配色とは別に選ぶもの。
	// ⚠️ **既定値の解決は `ColorOr` の 1 か所**（ここにもフロントにも書かない）。
	BoardColor string `json:"boardColor,omitempty"`
	LineColor  string `json:"lineColor,omitempty"`
	StandColor string `json:"standColor,omitempty"`

	// PieceFont は今使っている駒フォントの登録 ID。**空なら同梱。**
	//
	// ⚠️ **登録の中に「使う」印を持たせない**（エンジンの `Enabled` とは違う）。
	// 盤は 1 つしかなく、駒の字も同時に 1 つしか使えないので、
	// **どれを使うかは一覧の外に 1 つ持つのが正しい** ——
	// 印にすると「2 つに印が付いている」という表せてはいけない状態が作れる。
	PieceFont string `json:"pieceFont,omitempty"`

	// StudyDirPath は**検討の控え**の置き場（2026-09-16）。
	//
	// **空なら `os.UserConfigDir()/ikkyoku/studies`**（解決は `Config.StudyDir`
	// の 1 か所。**ここにもフロントにも書かないこと**）。
	//
	// ⚠️ **棚（`KifuDBPath`）とは別物。** あちらは「棋譜」の置き場で、こちらは
	// **棋譜になる前の検討**（撮った 1 局面から始めたもの）も残す場所。
	StudyDirPath string `json:"studyDirPath,omitempty"`
	// KifuDBPath は棋譜データベース（kicho の SQLite）のファイルパス。
	//
	// **空なら `os.UserConfigDir()/ikkyoku/kicho.db`**（既定値の解決は
	// `Config.KifuDB` の 1 か所。**ここにもフロントにも書かないこと**）。
	//
	// 指定できるようにしてあるのは、**kicho アプリの DB
	// （`%APPDATA%\kicho\kicho.db`）を共用したいことがある**ため。
	// kicho の UI は最終的に「テスト用のモック」になる予定で、
	// そのとき同じ棚を両方から見られると確かめやすい。
	//
	// ⚠️ **同じ DB を kicho アプリと同時に開くのは勧めない。** `store` の
	// `SetMaxOpenConns(1)` はプロセス内の直列化でしかない。プロセスをまたぐ
	// 競合には kicho 側で WAL と `busy_timeout` を入れてある（2026-09-07）ので
	// 即 `database is locked` にはならないが、**既定を分けてあるのは変えていない**
	// （共用は開発時の意図的な操作）。
	//
	// ⚠️ **kicho と ikkyoku は別バイナリなのでスキーマ版が食い違いうる。**
	// 片方だけ更新した状態で同じ DB を指すと `store.ErrSchemaTooNew` で開けない。
	//
	// ⚠️ **ここが読めなくてもアプリは動く**（設計原則3）。棋譜タブだけが
	// 理由を出して機能せず、撮った 1 局面と貼った棋譜の解析は今までどおり。
	KifuDBPath string `json:"kifuDbPath,omitempty"`
}

// DefaultConfigPath は既定の設定ファイルパスを返す（os.UserConfigDir()/ikkyoku/config.json）。
func DefaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("ikkyoku: 設定ディレクトリの取得に失敗しました: %w", err)
	}
	return filepath.Join(dir, "ikkyoku", "config.json"), nil
}

// LoadConfig は path から設定を読み込む。ファイルが存在しない場合はゼロ値の Config を
// エラー無しで返す（初回起動時に設定ファイルが無いのは正常な状態のため）。
func LoadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Config{}, nil
		}
		return Config{}, fmt.Errorf("ikkyoku: 設定の読み込みに失敗しました: %w", err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return Config{}, fmt.Errorf("ikkyoku: 設定の解析に失敗しました: %w", err)
	}
	// 旧形式（単一エンジン）をここで吸収する。**読み込みの入口 1 か所だけ**で行い、
	// これより上のコードは新しい形（Engines）しか知らない。
	migrateEngines(&c)
	migrateTraining(&c.Training)
	return c, nil
}

// SaveConfig は設定を path に保存する。親ディレクトリが無ければ作成する。
func SaveConfig(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("ikkyoku: 設定ディレクトリの作成に失敗しました: %w", err)
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("ikkyoku: 設定のエンコードに失敗しました: %w", err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return fmt.Errorf("ikkyoku: 設定の書き込みに失敗しました: %w", err)
	}
	return nil
}
