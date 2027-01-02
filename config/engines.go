package config

// 解析エンジンの登録（`EngineEntry`・option・表示名と色・MultiPV・ID の振り方・旧形式からの移し替え）。
// 2026-12-06 に config.go から分けた。⚠️ ID は使い回さない（評価値が別のエンジンのものとして読まれる）。

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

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

	// Disabled は**登録は残すが、どこでも使わない**か（画面の「無効」。2027-01-02）。
	//
	// 解析・詰み探索・対局の相手のどれにも出さない。対局の相手は `Enabled` を外した登録からも選べるので、
	// `Enabled` と `Mate` を外すだけでは「どこでも使わない」にならない。
	//
	// ⚠️ **`Enabled` / `Mate` は書き換えない**（戻したときに元の使い方へ戻る）。画面では 2 つのチェックを
	// 押せなくして見せる（チェックが入っているのに使われない理由が読めるように）。
	// ⚠️ **判断は `EnginesWith` / `MateEngine` と、対局のモーダルの一覧**。「接続を確認」は無効でもできる。
	Disabled bool `json:"disabled,omitempty"`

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
	return c.EnginesWith("")
}

// EnginesWith は「解析に使う」エンジンに、**対局の相手**（playID）を足して返す（順番は登録順。2027-01-02）。
//
// ⚠️ **普段出したいエンジンと、対局したいエンジンは別**（`_docs/design-engine.md` の「エンジンと対局する」）。
// 対局の相手は「解析に使う」を外していても、**対局しているあいだだけ**加わる。
// playID が空（対局していない）なら「解析に使う」ものだけ。登録に無い ID は無視する。
// ⚠️ **「無効」はどちらでも出さない**（`EngineEntry.Disabled`）。
func (c Config) EnginesWith(playID string) []EngineEntry {
	var out []EngineEntry
	for _, e := range c.EngineList() {
		if !e.Disabled && (e.Enabled || (playID != "" && e.ID == playID)) {
			out = append(out, e)
		}
	}
	return out
}

// MateEngine は詰み探索に使うエンジンを返す（**登録順で最初の 1 つ**）。
//
// ⚠️ **見るのは「詰将棋」の印だけ**（`Enabled` は見ない。2026-09-12）。「無効」は飛ばして次を使う。
// **2 つは独立した軸**で、「詰将棋にだけ使う」（解析には使わない）が
// 一番ありふれた形になる。
//
// ⚠️ **無ければ ok=false。** 詰将棋エンジンは同梱していないので、
// **入れていない環境が普通**。呼び出し側は「入れてください」と言うだけにして、
// **通常の解析を巻き込まないこと**（設計原則3）。
func (c Config) MateEngine() (EngineEntry, bool) {
	for _, e := range c.EngineList() {
		if e.Mate && !e.Disabled {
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
