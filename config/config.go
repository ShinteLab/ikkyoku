// Package config は**アプリ全体の設定**（読み書き・既定の解決・正規化）。
//
// 標準ライブラリとルートパッケージ（`ikkyoku`）の `Region` だけに依存する。
// ⚠️ **撮る層（ルートパッケージ）からは参照しない**（依存の向きは `config → ikkyoku` だけ）。
// 2026-11-13 にルートパッケージの `config.go` から移した（ルートは「画面の指定領域を画像にする層」で、
// 設定はそれとは別の関心）。⚠️ **JSON のキーは変えない**（利用者の設定ファイルが読めなくなる）。
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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

// PieceFontEntry は登録した駒フォント 1 つ。
//
// **持っているのは「元フォントのどれを使うか」だけ。** 焼いた TTF は
// 持たない（起動のたびに焼き直す。`piecefont` のパッケージコメント）。
type PieceFontEntry struct {
	// ID は一覧の中でこの登録を指す識別子。
	//
	// ⚠️ **パスを鍵にしないこと。** TTC は 1 ファイルに複数の書体が入っており
	// （`msmincho.ttc` の MS 明朝と MS P明朝）、パスだけでは指せない。
	// **CSS の family 名もこの ID から作る**（`PieceFontFamily`）。
	ID string `json:"id"`

	// Name は表示名。**空なら元フォントの名前**（`Source`）。
	//
	// ⚠️ **既定の名前を value に入れないこと**（エンジンの `Name` と同じ）。
	// 入れると、登録し直しても名前が追従しなくなる。
	Name string `json:"name,omitempty"`

	// Path / Index は元フォントの場所と、その中の書体番号。
	Path  string `json:"path"`
	Index int    `json:"index,omitempty"`

	// Source は登録したときの書体名。
	//
	// **フォントが消えた・入れ替わったときに「何だったか」が残る**ようにしてある。
	// ⚠️ **これを表示の正としないこと** —— 今そこにある書体の名前は読み直せば分かる。
	Source string `json:"source,omitempty"`
}

// DisplayName は画面に出す名前を返す。
//
// ⚠️ **「空なら元フォントの名前」の解決はここ 1 か所。**
// フロントにも呼び出し側にも書かないこと（`EngineEntry.DisplayName` と同じ）。
func (e PieceFontEntry) DisplayName() string {
	if n := strings.TrimSpace(e.Name); n != "" {
		return n
	}
	if s := strings.TrimSpace(e.Source); s != "" {
		return s
	}
	return filepath.Base(e.Path)
}

// BuiltinPieceFontName は同梱の駒フォントの表示名（`PieceFont` が空のとき）。
const BuiltinPieceFontName = "同梱（Noto Serif JP）"

// 王を玉で書くかの選択肢。
//
// ⚠️ **値は `<shogi-board>` の `gyoku` 属性に合わせてある**（SFEN の手番トークン）。
// **勝手に別の語彙にしないこと** —— そのまま属性に渡せるのが要点で、
// 変換表を挟むと片方だけ直したときに黙って食い違う。
const (
	// GyokuNone は王のまま（属性を付けない）。**既定。**
	GyokuNone = ""
	// GyokuBlack は先手だけ玉。
	GyokuBlack = "black"
	// GyokuWhite は後手だけ玉。
	GyokuWhite = "white"
	// GyokuBoth は先後とも玉。
	GyokuBoth = "both"
)

// 駒の字の色と濃さの既定。
//
// **`core/web` の `--shogi-piece-color` の既定と同じ値**（`shogi-board.js`）。
// ⚠️ **向こうが変わったらここも直すこと**（`CELL` / `MARGIN` と同じ約束）。
const (
	DefaultPieceColor   = "#1a1a1a"
	DefaultPieceOpacity = 1.0
	// MinPieceOpacity は薄くできる下限。**0 まで許さない**のは、
	// **駒が消えて盤が壊れたようにしか見えない**から（戻し方も分からなくなる）。
	MinPieceOpacity = 0.2
)

// 盤・線・駒台の色の既定（2026-10-02）。
//
// **盤と線は `core/web` の `--shogi-board-color` / `--shogi-line-color` の既定と
// 同じ値**（`shogi-board.js`）。⚠️ **向こうが変わったらここも直すこと。**
// 駒台は ikkyoku が自分で描くもの（`css/editor.css` の `.hand-zone.is-readonly`）。
const (
	DefaultBoardColor = "#f3c877"
	DefaultLineColor  = "#5a3b1a"
	DefaultStandColor = "#7a5530"
)

// ColorOr は設定の色を正規化して返す（**読めない値・空は既定**）。
func ColorOr(v, def string) string {
	if c := NormalizePieceColor(v); c != "" {
		return c
	}
	return def
}

// PieceInk は駒の字の色を、**画面にそのまま当てられる 1 つの値**にして返す。
//
// ⚠️ **色と濃さを別々に渡さないこと。** `<shogi-board>` の中は SVG なので
// `fill-opacity` でも足りるが、**ikkyoku は HTML でも駒を描く**（駒台のチップ・
// 掴んだ駒の絵）。そちらで濃さを別に当てると element の `opacity` になり、
// **駒の背景（木地）ごと透ける。** alpha 込みの色なら両方で同じものが使える。
//
// ⚠️ **既定値の解決もここ 1 か所**（呼び出し側にもフロントにも書かない）。
func PieceInk(color string, opacity float64) string {
	r, g, b, ok := parseHexColor(color)
	if !ok {
		r, g, b, _ = parseHexColor(DefaultPieceColor)
	}
	a := NormalizePieceOpacity(opacity)
	if a >= 1 {
		// そのままの濃さなら 16 進で返す（設定ファイルにも画面にも読みやすい）。
		return fmt.Sprintf("#%02x%02x%02x", r, g, b)
	}
	return fmt.Sprintf("rgba(%d, %d, %d, %s)", r, g, b,
		strconv.FormatFloat(a, 'f', -1, 64))
}

// NormalizePieceOpacity は濃さを正規化する（**0 は「未設定」＝既定**）。
//
// ⚠️ **範囲外を弾かずに丸めること。** 設定ファイルは手で編集する前提でもあり、
// **打ち間違いで駒が消えるより、読める濃さに丸めるほうがまし**（設計原則3）。
func NormalizePieceOpacity(v float64) float64 {
	if v <= 0 {
		return DefaultPieceOpacity
	}
	if v < MinPieceOpacity {
		return MinPieceOpacity
	}
	if v > 1 {
		return 1
	}
	return v
}

// NormalizePieceColor は色を正規化する（**読めない値は空＝既定**）。
func NormalizePieceColor(v string) string {
	r, g, b, ok := parseHexColor(v)
	if !ok {
		return ""
	}
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

// parseHexColor は `#rrggbb` を読む（`#rgb` も受ける）。
func parseHexColor(s string) (r, g, b int, ok bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return 0, 0, 0, false
	}
	h := s[1:]
	if len(h) == 3 {
		// #rgb → #rrggbb（<input type="color"> は出さないが、手で書けてしまう）
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(v>>16) & 0xff, int(v>>8) & 0xff, int(v) & 0xff, true
}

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

// GyokuOption は「王/玉」の選択肢 1 つ（画面に出す）。
type GyokuOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// GyokuOptions は選べる書き方の一覧。
//
// ⚠️ **フロントにこの表を書かないこと**（`EngineColors` と同じ）。
// 値と文言を 2 か所に持つと、増やしたときに片方だけ古くなる。
var GyokuOptions = []GyokuOption{
	{Value: GyokuNone, Label: "どちらも王"},
	{Value: GyokuWhite, Label: "後手だけ玉"},
	{Value: GyokuBlack, Label: "先手だけ玉"},
	{Value: GyokuBoth, Label: "どちらも玉"},
}

// NormalizeGyoku は設定の値を正規化する（**知らない値は「王のまま」**）。
//
// ⚠️ **`<shogi-board>` の属性とは既定が違う**（あちらは知らない値なら両方）。
// 属性は付いている時点で「玉を使う」と言っているが、こちらは**使うかどうかも
// 含めて表す欄**なので、読めない値を「玉を使う」に倒すと、
// **設定ファイルの打ち間違いで盤の字が勝手に変わる。**
func NormalizeGyoku(v string) string {
	switch v {
	case GyokuBlack, GyokuWhite, GyokuBoth:
		return v
	default:
		return GyokuNone
	}
}

// GyokuFor は片側について、その駒を玉で書くかを返す。
//
// ⚠️ **この判定を呼び出し側に書かないこと。** 盤（`<shogi-board>` の属性）と
// ikkyoku が自分で描く駒（駒台・掴んだ駒の絵）で**別々に書くと食い違う**
// —— しかも「盤は玉なのに掴むと王」という、見ないと分からない壊れ方をする。
func GyokuFor(v string, black bool) bool {
	switch NormalizeGyoku(v) {
	case GyokuBoth:
		return true
	case GyokuBlack:
		return black
	case GyokuWhite:
		return !black
	default:
		return false
	}
}

// PieceFontFamily は登録 1 つ分の CSS の family 名を返す。
//
// ⚠️ **登録ごとに違う名前であること。** 同じ名前で複数登録すると、どれが当たるかが
// ブラウザ任せになって切り替えが効かなくなる（`core/web/README.md`）。
// ⚠️ **同梱の `ShogiSFEN` とも必ず違うこと** —— 同名で上書き登録すると、
// **同梱に戻せなくなる。**
func PieceFontFamily(id string) string { return "ShogiUser-" + id }

// PieceFontList は登録済みの駒フォント一覧を返す。
//
// ⚠️ **エンジンと違って、空のときに既定を差し込まない。**
// あちらは「登録が無いと解析できない」ので同梱を 1 つ返すが、駒の字は
// **登録が無くても同梱で描ける**（`PieceFont` が空 ＝ 同梱）。
func (c Config) PieceFontList() []PieceFontEntry {
	out := make([]PieceFontEntry, len(c.PieceFonts))
	copy(out, c.PieceFonts)
	return out
}

// CurrentPieceFont は今使っている登録を返す（同梱なら ok=false）。
//
// ⚠️ **消えた登録を指したままでも同梱に落ちるだけにすること**（エラーにしない）。
// 設定ファイルは手で編集する前提でもあるので、**指し先が無いだけで盤が
// 描けなくなるのは行き過ぎ。**
func (c Config) CurrentPieceFont() (PieceFontEntry, bool) {
	if c.PieceFont == "" {
		return PieceFontEntry{}, false
	}
	for _, e := range c.PieceFonts {
		if e.ID == c.PieceFont {
			return e, true
		}
	}
	return PieceFontEntry{}, false
}

// NextPieceFontID は既存の一覧とぶつからない ID を作る。
func NextPieceFontID(fonts []PieceFontEntry) string {
	used := make(map[string]bool, len(fonts))
	for _, f := range fonts {
		used[f.ID] = true
	}
	for i := 1; ; i++ {
		id := fmt.Sprintf("font-%d", i)
		if !used[id] {
			return id
		}
	}
}

// EngineEntry は登録した USI エンジン 1 つ。
//
// **繋ぎ先は「USI を話すプロセス」なら何でもよい**（やねうら王・水匠・prokishi.exe）。
// 検討ツールとして実用になるかは繋ぐエンジンの棋力で決まるので、そこを差し替え
// られるようにしてある（`_docs/design-engine.md` の Phase 4）。
type EngineEntry struct {
	// ID は一覧の中でこのエンジンを指す識別子。**設定ファイルの中だけで通じればよい。**
	//
	// パスを鍵にしないのは、**同じ実行ファイルを別の option で 2 つ登録する**のが
	// 正当な使い方だから（置換表やスレッド数を変えて比べる）。
	ID string `json:"id"`

	// Name は画面に出す名前。空ならパスのファイル名（同梱なら「同梱エンジン」）。
	//
	// ⚠️ **エンジンが `id name` で名乗る名前とは別物。** あちらは繋いで初めて分かるので、
	// 繋いでいないあいだの表示と、同じ exe を 2 つ登録したときの区別にこちらが要る。
	Name string `json:"name,omitempty"`
	// EngineName はエンジンが `id name` で名乗った名前（繋いで初めて分かる）。
	//
	// **`Name` を付けていないときの既定の表示名がこれ**（`DisplayName`）。
	// exe のファイル名（`YaneuraOu_NNUE-tournament-clang++-avx2.exe`）より、
	// エンジン自身の名乗りのほうが読める。
	//
	// ⚠️ **`Name` を上書きしないこと。** 人が付けた名前は「そう呼びたくて
	// 付けたもの」で、**同じ exe を option 違いで 2 つ登録したときの区別**でもある
	// （名乗りは同じになるので、これで潰すと見分けが付かなくなる）。
	//
	// ⚠️ **控えるのは繋いだとき**（`AnalyzeService` が `CheckEngine` と解析の
	// 完了で書く）。**保存の操作では繋がない**という線引きは変えていない。
	//
	// ⚠️ **実行ファイルを差し替えたら捨てること**（別のエンジンの名乗りなので、
	// 残すと**違うエンジンの名前を出す**。`OptionSpecs` と同じ扱い）。
	EngineName string `json:"engineName,omitempty"`

	// Path は USI エンジンの実行ファイル。
	//
	// **空なら同梱のエンジンを使う。** 「外部エンジンを使うかどうか」の真偽値は
	// 別に持たない —— 2 つ持つと、パスが入っているのに無効、という食い違いが起きる。
	Path string `json:"path,omitempty"`

	// Options は接続時に `setoption` で送る値（option 名 → 値）。
	//
	// **画面から編集できる**（2026-08-15。設定タブのエンジンの行）。入力欄の形は
	// `OptionSpecs` に控えた宣言（型・既定値・範囲・選択肢）から組み立てる。
	// ⚠️ **設定ファイルを手で編集する経路も残す** —— 宣言に無い option を受け付ける
	// エンジンがあるので、**画面から選べる範囲と、受け付ける範囲は別物**
	// （折れ線の色と同じ扱い）。
	//
	// 例: `{"USI_Hash": "1024", "Threads": "4", "EvalDir": "eval"}`
	//
	// ⚠️ **既定値と同じ値は書き残さない**（`SettingsService.SetEngineOption` が消す）。
	// エンジンが宣言した option には、ここに書いていなくても既定値が送られる
	// （`core/usi/client.plannedOptions`）ので、**書き残すと「エンジンの既定に従う」
	// という指定ができなくなる**（バージョンが上がって既定が変わっても古い値で固まる）。
	//
	// ⚠️ **`isready` の前に送られる**（置換表の確保や評価関数の読み込みに間に合わせるため。
	// `core/usi/client.Open` の注記）。探索ごとに変えるもの（MultiPV）はここではない。
	Options map[string]string `json:"options,omitempty"`

	// OptionSpecs はエンジンが `usi` の応答で宣言した option（宣言順の控え）。
	//
	// **「接続を確認」で繋いだときに書き込む**（`AnalyzeService.CheckEngine`）。
	// ⚠️ **控えておくのが要点** —— 宣言はエンジンに繋がないと分からないので、
	// これが無いと**設定タブを開くたびにエンジンを起こす**ことになる
	// （NNUE の読み込みで数秒かかるものがある）。
	//
	// ⚠️ **これは「今の値」ではない**（値は `Options`）。宣言そのものなので、
	// **入力欄の作り方（型・範囲・選択肢）と、既定値に戻す先**がここから決まる。
	//
	// ⚠️ **実行ファイルを差し替えたら捨てる**（別のエンジンの宣言なので）。
	// **`Options` のほうは捨てない** —— 置き場所を移しただけのことがあるうえ、
	// 人が書いた値を黙って消さない（宣言に無い値は画面でもそう出す）。
	OptionSpecs []EngineOption `json:"optionSpecs,omitempty"`

	// Enabled は解析のときに使うか。**外した登録は消さずに残る**
	// （エンジンを入れ替えて比べる作業では、外したものをまた戻すことが多い）。
	//
	// omitempty を付けないのは、**外してあること自体を設定ファイルに残す**ため。
	Enabled bool `json:"enabled"`

	// Mate は**詰み探索に使うか**（`go mate` で解かせる相手。2026-09-12）。
	//
	// ⚠️ **`Enabled`（解析に使う）とは独立した軸。** 両方入れれば両方に使うし、
	// 詰将棋だけ入れれば詰み探索にだけ使う。**片方がもう片方を外さないこと** ——
	// **チェックを入れたのに使われない**のは、画面から理由が読めない
	// （2026-09-12 に一度そうして直した）。
	//
	// ⚠️ **詰将棋エンジンは通常の `go` に答えないことがある**
	// （KomoringHeights は `bestmove resign` を返す。実測）。**それでも決めるのは人**で、
	// こちらは**そうなりうることを画面で説明するだけ**にする。
	//
	// ⚠️ **通常のエンジンを詰将棋用にしても解けない** —— やねうら王系は
	// **攻方の玉が無いと `go mate` にも答えない**（実測）。詰将棋エンジンは
	// 攻方の玉が無い局面を前提にしているものを選ぶこと（KomoringHeights など）。
	Mate bool `json:"mate,omitempty"`

	// Color は評価値グラフの折れ線の色（`#rrggbb`）。
	//
	// **エンジンが色を持つ**（2026-08-14。以前は「一覧の何番目か」で決まっていた）。
	// 複数のエンジンを並べて読むのがこの一覧の目的なので、**どの線がどのエンジンか**は
	// 見た目で覚えるもの。並べ替えたり 1 つ外したりするたびに色が入れ替わると、
	// **前に見ていた線と同じ色が別のエンジンを指す**ことになる。
	//
	// **空なら登録順の既定色**（`DefaultEngineColor`）。⚠️ **既定の解決を
	// 呼び出し側に書かないこと**（`DisplayName` と同じ）。
	Color string `json:"color,omitempty"`
}

// EngineOption はエンジンが `usi` の応答で宣言した option 1 つ。
//
// **`core/usi.Option` を写したもの。** ⚠️ **あちらを直接 config に埋めない** ——
// これは**設定ファイルに書き出す形**（JSON のキーが決まる）で、プロトコルの
// 語彙とは寿命が違う。写す場所は `_cmd/ikkyoku` の 1 か所だけ。
type EngineOption struct {
	// Name は option 名。**空白を含みうる**（"Book File" など）。
	Name string `json:"name"`
	// Type は "check" / "spin" / "combo" / "button" / "string" / "filename"。
	//
	// ⚠️ **button は値を持たない**（送ること自体が「押した」という動作）。
	// 設定できる対象ではないので、値を書き込まないこと。
	Type string `json:"type"`
	// Default はエンジンが宣言した既定値。**「値を消したときに戻る先」。**
	Default string `json:"default,omitempty"`
	// Min / Max は spin の範囲（Has* が false なら宣言が無かった）。
	Min    int  `json:"min,omitempty"`
	Max    int  `json:"max,omitempty"`
	HasMin bool `json:"hasMin,omitempty"`
	HasMax bool `json:"hasMax,omitempty"`
	// Vars は combo の選択肢。
	Vars []string `json:"vars,omitempty"`
}

// IsButton は押すだけの option か（値を持たない）。
func (o EngineOption) IsButton() bool { return o.Type == "button" }

// OptionSpec は宣言を名前で 1 つ引く。
func (e EngineEntry) OptionSpec(name string) (EngineOption, bool) {
	for _, o := range e.OptionSpecs {
		if o.Name == name {
			return o, true
		}
	}
	return EngineOption{}, false
}

// OptionValue は option の今の値と、それを人が決めたかを返す。
//
// **設定に無ければ宣言された既定値**（＝エンジンに送られるのもその値。
// `core/usi/client.plannedOptions` が宣言に既定値を送るため）。
// ⚠️ **「空なら既定」の解決を呼び出し側に書かないこと**（`DisplayName` と同じ）。
func (e EngineEntry) OptionValue(o EngineOption) (value string, custom bool) {
	if v, ok := e.Options[o.Name]; ok {
		return v, true
	}
	return o.Default, false
}

// 認識器の読み込み元（`Config.SutemeSource`）。**文字列を直に書かないこと** ——
// 設定ファイル・Go・フロントの 3 か所に散ると綴りの食い違いに気づけない。
const (
	// SutemeSourceAuto は 3 段を上から順に見る（既定）。
	SutemeSourceAuto = "auto"
	// SutemeSourceDir は学習データ（`SutemeDataDir`）から見始める。
	SutemeSourceDir = "dir"
	// SutemeSourceModel は配布モデル（`SutemeModelDir`）から見始める（2026-10-04）。
	SutemeSourceModel = "model"
	// SutemeSourceEmbed は焼き込んだものから見始める。
	SutemeSourceEmbed = "embed"
)

// SutemeSourceOr は認識器の読み込み元を正規化して返す。
//
// **空・未知の値は auto** として扱う（設定ファイルは手で編集する前提なので、
// 綴り間違いでアプリが認識できなくなるより既定へ倒す）。
// ⚠️ **これが「どの段が在るか」までは見ない。** 実際にどこから読むかの解決は
// `recognize` の `LoadSources` の仕事。
func (c Config) SutemeSourceOr() string {
	switch c.SutemeSource {
	case SutemeSourceDir, SutemeSourceModel, SutemeSourceEmbed:
		return c.SutemeSource
	default:
		return SutemeSourceAuto
	}
}

// DefaultModelDir はダウンロードした配布モデルの既定の置き場所を返す
// （Windows では %LOCALAPPDATA%\ikkyoku\model。2026-10-04）。
//
// ⚠️ **設定（os.UserConfigDir = %APPDATA%）ではなく %LOCALAPPDATA% に置く** —— 10MB 級の
// データで、移動プロファイルに乗せるものではない。⚠️ **exe の隣にしない**（書けない場所に
// 置かれることがあり、exe を置き換えるたびに一緒に動かすことになる）。
func DefaultModelDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ikkyoku", "model"), nil
}

// ModelDir は配布モデルの置き場所を返す（空なら DefaultModelDir）。
// **既定の解決はここ 1 か所**（呼び出し側にもフロントにも書かない）。
func (c Config) ModelDir() (string, error) {
	if c.SutemeModelDir != "" {
		return c.SutemeModelDir, nil
	}
	return DefaultModelDir()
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

// MultiPVOption は候補手の本数を決める USI option の名前。
//
// **将棋 UI と USI の共通の語彙**（エンジン側もこの名前で宣言する）。
const MultiPVOption = "MultiPV"

// DefaultMultiPV は候補手の本数の既定（**エンジンの宣言より優先する**）。
//
// ⚠️ **1 に戻さないこと**（2026-08-12 に 1 から 3 へ変えた）。「次善手を選んだら
// どう転ぶか」を辿るのが構想の中心なので、**最善手だけが出ている状態を既定にしない。**
// エンジンの宣言はたいてい 1 だが、**このアプリの既定はこちら**。
const DefaultMultiPV = 3

// MultiPV は候補手の本数を返す（設定に無ければ `DefaultMultiPV`）。
//
// ⚠️ **置き場所は `Options` の中**（`setoption name MultiPV`）。別の欄を作らないのは、
// **エンジンが宣言している option そのもの**だから —— 2 か所に持つと、設定タブで
// 書いた値と解析タブで選んだ値が食い違う。
//
// ⚠️ **これは探索ごとに送る option。** `isready` の前にしか効かないものと違って
// **繋ぎ直しが要らない**ので、`AnalyzeService.engineKey`（接続の指紋）からは
// 外してある。**指紋に入れると、本数を変えるたびにエンジンを起こし直すことになる。**
func (e EngineEntry) MultiPV() int {
	v, ok := e.Options[MultiPVOption]
	if !ok {
		return DefaultMultiPV
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 1 {
		// 手で書き換えて壊れている。**既定に倒す**（解析できなくしない）。
		return DefaultMultiPV
	}
	return n
}

// EngineConfig は**旧形式**の単一エンジン設定（`Config.Engine`）。
//
// ⚠️ **移行のためだけに残してある。** 今の設定は `Config.Engines`。
type EngineConfig struct {
	Path    string            `json:"path,omitempty"`
	Options map[string]string `json:"options,omitempty"`
}

// BuiltinEngineName は同梱エンジンの表示名（パスが空のエントリ）。
const BuiltinEngineName = "同梱エンジン"

// EngineColorOption は選べる折れ線の色 1 つ（画面の色見本）。
type EngineColorOption struct {
	// Value は `#rrggbb`（設定ファイルにもこの形で入る）。
	Value string `json:"value"`
	// Label は色の名前（画面に出す）。
	Label string `json:"label"`
}

// EngineColors は選べる色の一覧。**暗い地（#1b1d23）の上で読めるものだけ。**
//
// ⚠️ **評価値の色（青＝先手 `#6ad3ff` / 橙＝後手 `#ffc46b`）を先頭に置かないこと。**
// 折れ線の色は「どのエンジンか」であって形勢ではないので、形勢の色と紛れる並びにしない。
//
// ⚠️ **設定ファイルはこの一覧の外の色も受け付ける**（手で編集する前提。`#rrggbb` なら通る）。
// ここにあるのは**画面から選べるもの**で、色そのものの制限ではない。
var EngineColors = []EngineColorOption{
	{Value: "#7ddc8a", Label: "緑"},
	{Value: "#e0a3ff", Label: "紫"},
	{Value: "#ffd166", Label: "黄"},
	{Value: "#8ecae6", Label: "青"},
	{Value: "#ff8fa3", Label: "桃"},
	{Value: "#f2a25c", Label: "橙"},
	{Value: "#6fd3c7", Label: "青緑"},
	{Value: "#b8c0d0", Label: "灰"},
}

// DefaultEngineColor は登録順 i のエンジンの既定色を返す（一覧を超えたら回す）。
func DefaultEngineColor(i int) string {
	if i < 0 {
		i = 0
	}
	return EngineColors[i%len(EngineColors)].Value
}

// DisplayColor は画面に出す色を返す（Color が空なら登録順の既定色）。
//
// i は**一覧の中での位置**。⚠️ **「解析に使う」を外した登録も数に入れること** ——
// 詰めて数えると、チェックを外した瞬間に他のエンジンの既定色が入れ替わる。
func (e EngineEntry) DisplayColor(i int) string {
	if e.Color != "" {
		return e.Color
	}
	return DefaultEngineColor(i)
}

// DisplayName は画面に出す名前を返す。
//
// 人が付けた名前 → **エンジンが名乗った名前** → exe のファイル名 → 「同梱エンジン」。
//
// ⚠️ **名乗りを人が付けた名前より前に出さないこと。** 同じ exe を option 違いで
// 2 つ登録すると名乗りは同じになるので、**見分けが付くのは人が付けた名前だけ**。
//
// ⚠️ **「空なら既定」の解決をここ以外に書かないこと**（`ThinkSeconds` /
// 折れ線の色と同じ約束。2 か所に持つと既定を変えたときに食い違う）。
func (e EngineEntry) DisplayName() string {
	if e.Name != "" {
		return e.Name
	}
	if e.EngineName != "" {
		return e.EngineName
	}
	if e.Path == "" {
		return BuiltinEngineName
	}
	return filepath.Base(e.Path)
}

// EngineList は登録済みのエンジン一覧を返す。
//
// ⚠️ **空なら同梱エンジン 1 つを返す。** 設定ファイルを作っていない状態でも
// 解析できる、という既定の挙動をここで担保している。**呼び出し側が
// 「空だったら同梱」を書かないこと**（2 か所に散る）。
func (c Config) EngineList() []EngineEntry {
	if len(c.Engines) == 0 {
		return []EngineEntry{{ID: DefaultEngineID, Enabled: true}}
	}
	out := make([]EngineEntry, len(c.Engines))
	copy(out, c.Engines)
	return out
}

// EnabledEngines は解析に使うエンジンだけを返す（順番は登録順）。
//
// ⚠️ **「詰将棋」の印は見ない**（2026-09-12 にそう直した）。**2 つは独立した軸**で、
// 「解析に使う」に入っていれば**詰将棋エンジンでも解析に使う** ——
// 詰将棋エンジンが通常の `go` にどう答えるかは**繋いでみないと分からない**し、
// **どう使うかを決めるのは人**。こちらが勝手に外すと、**チェックを入れたのに
// 使われない**という、画面から理由の読めない状態になる。
func (c Config) EnabledEngines() []EngineEntry {
	var out []EngineEntry
	for _, e := range c.EngineList() {
		if e.Enabled {
			out = append(out, e)
		}
	}
	return out
}

// MateEngine は詰み探索に使うエンジンを返す（**登録順で最初の 1 つ**）。
//
// ⚠️ **見るのは「詰将棋」の印だけ**（`Enabled` は見ない。2026-09-12）。
// **2 つは独立した軸**で、「詰将棋にだけ使う」（解析には使わない）が
// 一番ありふれた形になる。
//
// ⚠️ **無ければ ok=false。** 詰将棋エンジンは同梱していないので、
// **入れていない環境が普通**。呼び出し側は「入れてください」と言うだけにして、
// **通常の解析を巻き込まないこと**（設計原則3）。
func (c Config) MateEngine() (EngineEntry, bool) {
	for _, e := range c.EngineList() {
		if e.Mate {
			return e, true
		}
	}
	return EngineEntry{}, false
}

// DefaultEngineID は同梱エンジンを既定で登録したときの ID。
const DefaultEngineID = "builtin"

// NextEngineID はエンジンの ID を**発行する**。
//
// ⚠️ **空いた番号を使い回さないこと**（2026-09-16 に直した）。以前は
// `engine-1` から順に空きを探していたので、**`engine-2` を消して別のエンジンを
// 足すとまた `engine-2` になった**。設定ファイルの中だけで通じればよかった頃は
// それでよかったが、**検討の控えが評価値をこの ID で指すようになった**ので
// （`app/studyrecord.go`）、使い回すと**前のエンジンの評価値が別のエンジンの
// ものとして読まれる**。
//
// ⚠️ **人が読む名前をここに混ぜないこと。** 表示は `DisplayName`（人が付けた
// 名前 → エンジンの名乗り → パス）の担当で、ID は**指すためだけのもの**。
//
// 一覧を受けるのは**万一ぶつかったときに振り直す**ため（乱数が取れない環境で
// 時刻に落ちるので、そこだけ重なりうる）。
func NextEngineID(engines []EngineEntry) string {
	used := make(map[string]bool, len(engines))
	for _, e := range engines {
		used[e.ID] = true
	}
	for {
		id := issueEngineID()
		if !used[id] {
			return id
		}
	}
}

// issueEngineID は使い回されない ID を 1 つ作る。
//
// ⚠️ **乱数が取れなくても ID を返すこと**（登録できないより、まず動くほう。
// 設計原則3）。落ちる先が時刻なので、そこだけは重なりうる —— 呼ぶ側
// （`NextEngineID`）が一覧と突き合わせる。
func issueEngineID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("engine-%d", time.Now().UnixNano())
	}
	return "engine-" + hex.EncodeToString(b[:])
}

// migrateEngines は旧形式（`engine`）の設定を `engines` へ移す。
//
// **読み込みの一度きり。** 移したら旧欄は捨てるので、次に保存した時点で
// ファイルからも消える。`engines` が既にあれば旧欄は無視する（手で両方書いた
// ときに、新しいほうを正とする）。
func migrateEngines(c *Config) {
	old := c.Engine
	c.Engine = nil
	if old == nil || len(c.Engines) > 0 {
		return
	}
	if old.Path == "" && len(old.Options) == 0 {
		return
	}
	c.Engines = []EngineEntry{{
		ID:      NextEngineID(nil),
		Path:    old.Path,
		Options: old.Options,
		Enabled: true,
	}}
}

// migrateTraining は旧形式（`host` / `port`）の接続先を `url` へ移す。
//
// **読み込みの一度きり**（`migrateEngines` と同じ）。旧欄は空にするので、次に保存した時点で
// ファイルからも消える。`url` が既にあれば旧欄は捨てる（新しいほうを正とする）。
// 旧形式の読み方をそのまま写す —— host に scheme があればそれが宛先（port は使われていなかった）、
// 無ければ `http://host:port`（空の host は 127.0.0.1、0 の port は 8080）。
func migrateTraining(t *TrainingConfig) {
	host, port := strings.TrimSpace(t.Host), t.Port
	t.Host, t.Port = "", 0
	if t.URL != "" || (host == "" && port <= 0) {
		return
	}
	if strings.Contains(host, "://") {
		t.URL = host
		return
	}
	if host == "" {
		host = "127.0.0.1"
	}
	if port <= 0 {
		port = 8080
	}
	t.URL = "http://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
}

// TrainingConfig は訂正済みの局面を suteme に登録するための接続設定。
//
// **既定は無効。** 訂正結果の還元は 2026-08-07 に決めた方針だが、
// **自動では送らない**（人間が直したのは 1 マスで残り 80 マスは推論結果のまま、
// という「自分の出力を正解として食う」形になるため）。設定で有効にしたうえで、
// 局面ごとにボタンを押したときだけ送る。
type TrainingConfig struct {
	// Enabled は「訂正盤面を suteme に登録する」を使うか。
	// **これは送信ボタンを出すかどうかであって、自動送信のスイッチではない。**
	//
	// omitempty を付けないのは FitOnStartup と同じ理由（切ってあること自体を残す）。
	Enabled bool `json:"enabled"`
	// URL は suteme の学習用サーバの場所（2026-11-08。`http://127.0.0.1:8080` や、
	// `-base /st` で載せたなら `http://host:8080/st`）。空なら既定（`training.DefaultURL`）。
	// **書いたとおりに残す**（読み方と既定の解決は `training.ParseURL` の 1 か所）。
	URL string `json:"url,omitempty"`
	// Host / Port は**旧形式**（2026-11-08 までホストとポートを別の欄で持っていた）。
	// ⚠️ **移行のためだけに残してある**（`migrateTraining` が URL へ移して空にする）。
	// これより上のコードは URL しか見ない。
	Host string `json:"host,omitempty"`
	Port int    `json:"port,omitempty"`
	// Token は Bearer トークン。**同じマシンで動かすなら不要**
	// （suteme はループバックからのアクセスを認証免除にしている）。
	// 別のマシンへ送るときだけ、suteme の APIタブで発行したものを入れる。
	Token string `json:"token,omitempty"`
}

// DefaultStudyDir は既定の**検討の控え**の置き場を返す
// （os.UserConfigDir()/ikkyoku/studies）。
//
// ⚠️ **棚（`kicho.db`）とは別。** 棚は「棋譜」の置き場で、こちらは
// **棋譜になる前の検討**も含めて丸ごと残す場所（`app/studyrecord.go`）。
// **同じ入れ物にしないこと** —— 棚の主キーは `(source, source_id)` なので、
// 中継を撮っている最中の検討は行が作れない。
func DefaultStudyDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("ikkyoku: 設定ディレクトリの取得に失敗しました: %w", err)
	}
	return filepath.Join(dir, "ikkyoku", "studies"), nil
}

// StudyDir は実際に使う控えの置き場を返す。
//
// ⚠️ **「空なら既定」の解決はここ 1 か所**（`KifuDB` と同じ約束）。
func (c Config) StudyDir() (string, error) {
	if p := strings.TrimSpace(c.StudyDirPath); p != "" {
		return p, nil
	}
	return DefaultStudyDir()
}

// DefaultKifuDBPath は既定の棋譜データベースのパスを返す
// （os.UserConfigDir()/ikkyoku/kicho.db）。
//
// ⚠️ **kicho アプリの既定（os.UserConfigDir()/kicho/kicho.db）とは別**にしてある。
// 同じ SQLite ファイルを 2 つのプロセスから書くと `database is locked` に
// なりうるので、**共用はユーザーが設定で指定したときだけ**にする。
func DefaultKifuDBPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("ikkyoku: 設定ディレクトリの取得に失敗しました: %w", err)
	}
	return filepath.Join(dir, "ikkyoku", "kicho.db"), nil
}

// KifuDB は実際に開く棋譜データベースのパスを返す。
//
// ⚠️ **「空なら既定」の解決はここ 1 か所。** 呼び出し側にもフロントにも
// 書かないこと（`ThinkSeconds` / `DisplayName` / 折れ線の色と同じ約束）。
func (c Config) KifuDB() (string, error) {
	if p := strings.TrimSpace(c.KifuDBPath); p != "" {
		return p, nil
	}
	return DefaultKifuDBPath()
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
