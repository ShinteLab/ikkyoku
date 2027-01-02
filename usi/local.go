// Package usi は同梱の `engine` を USI で話す相手として立ち上げる（同梱エンジンの口）。
//
// 外部エンジン（Step 2）が入った今も、**エンジンのパスが空のときはここを通る**。
// ⚠️ **今は残す。いつか消す** —— 消せる条件（`engine` の exe を一緒に配る・その exe にだけ
// 攻方の玉が無い局面を渡せる見分け方）は `usi/AGENTS.md`。
//
// USI クライアントの本体は **`core/usi/client`** にある（セッション管理・`os/exec` での
// エンジン起動）。ここに残っているのは「同一プロセスの `engine` を `io.Pipe` で繋ぐ」
// 部分だけで、**これは core には置けない**（`core → engine` の依存になってしまう。
// 依存の向きは `engine → core`）。
//
//	Step 1  ikkyoku ──io.Pipe──> engine.NewUSI(...).Start()   ※同一プロセス（ここ。パスが空のとき）
//	Step 2  ikkyoku ──os/exec──> 外部エンジン .exe            ※client.Exec
//	Step 3  ikkyoku ──os/exec──> prokishi.exe                 ※設定でパスを変えるだけ
//
// **解析のための `ikkyoku → engine` の Go 依存はこのパッケージだけ**（合法手生成の `legal/` は別）。
// 消せば `engine/search` への依存も切れ、`engine` は「USI を話す exe」として繋がる相手の
// 1 つになる（engine/TODO.md）。
package usi

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/ShinteLab/core/usi/client"
	shogi "github.com/ShinteLab/engine"
	"github.com/ShinteLab/engine/search"
	"github.com/ShinteLab/ikkyoku/log"
)

// localDepth は同梱エンジンの探索深さの上限（`DepthLimit` が 0 = 上限なしのとき）。
//
// **打ち切りは stop 側が握る**ので、ここで先に止めないこと。以前は 8 だったが、`engine` v0.6.0 で
// 速くなって 1 秒もかからずに届き、残りの時間を捨てていた（2027-01-02）。
// 127 は `engine` の `cmd/shinte-engine` と同じ（実際には届かない）。
const localDepth = 127

// Local は同一プロセスの `engine` を USI で話す相手として立ち上げる。
//
// **プロセス管理は一切要らない。** 起動・終了・タイムアウト・異常終了の処理が
// 出てくるのは Step 2（`client.Exec`）から。
//
// options は接続時に送る `setoption`（外部エンジンと同じで、`isready` の前に送る）。
func Local(ctx context.Context, options map[string]string) (*client.Session, error) {
	// ikkyoku → engine（コマンド）
	cmdR, cmdW := io.Pipe()
	// engine → ikkyoku（応答）
	outR, outW := io.Pipe()

	u := shogi.NewUSI(outW, cmdR, newLocalEngine())
	go func() {
		// Start は quit / EOF で返る。返ったらパイプを閉じて、
		// こちら側の読み取りにも EOF を伝える。
		if err := u.Start(); err != nil {
			log.Debug("同梱エンジンが終了しました", "error", err)
		}
		_ = outW.Close()
		_ = cmdR.Close()
	}()

	// 受け付ける option は `localEngine.Options`。候補手の本数（MultiPV）は探索ごとにも Analyze が送る。
	s, err := client.Open(ctx, client.Transport{
		In:  outR,
		Out: cmdW,
		Close: func() error {
			// quit は Session.Close が送っている。ここは口を閉じるだけ。
			_ = cmdW.Close()
			return outR.Close()
		},
	}, options)
	if err != nil {
		_ = cmdW.Close()
		_ = outR.Close()
		return nil, err
	}
	return s, nil
}

// localEngine は `engine` の探索を USI の口に繋ぐだけの実装。
//
// **`engine/_samples` を import しない。** あちらは `_` 始まりのサンプルで、
// 深さ 4 固定・オプション無し。ここは検討用途の設定を自分で持ちたいので、
// 自前で持つほうが素直。
//
// 設定（setoption・usinewgame）はコマンドを読む goroutine から、探索は別の goroutine から来る。
// **共有する値は mu で守り、探索は始めに写しを取って使う**（`begin`。探索中に設定が来ても混ざらない）。
// 探索どうしは `engine` の USI の層が重ならないようにしている。
type localEngine struct {
	mu      sync.Mutex
	set     localSettings
	newGame bool // usinewgame を受けたが、まだ置換表を消していない

	// table は置換表。探索をまたいで使い回す（中身は usinewgame ごとに消す）。⚠️ **触るのは探索の goroutine だけ。**
	table   *search.Table
	tableMB int
}

// localSettings は setoption で変わる値。
type localSettings struct {
	hashMB     int // 置換表の大きさ（MB）
	depthLimit int // 読む深さの上限（0 なら上限なし）
	multiPV    int // 候補手の本数
}

// option の名前・既定値・範囲は `engine` の `cmd/shinte-engine` に合わせる。
//
// ⚠️ **Threads は足さない**（Lazy SMP を使わない。`usi/AGENTS.md` の制約）。
const (
	multiPVOption    = "MultiPV"
	hashOption       = "USI_Hash"
	depthLimitOption = "DepthLimit"
)

var (
	_ shogi.ContextEngine  = (*localEngine)(nil)
	_ shogi.OptionEngine   = (*localEngine)(nil)
	_ shogi.OptionDeclarer = (*localEngine)(nil)
	_ shogi.NewGameEngine  = (*localEngine)(nil)
)

func newLocalEngine() *localEngine {
	return &localEngine{set: localSettings{hashMB: 16, multiPV: 1}}
}

// Options は宣言する option（`usi` の応答に出る）。
func (e *localEngine) Options() []shogi.Option {
	def := newLocalEngine().set
	spin := func(name string, def, lo, hi int) shogi.Option {
		return shogi.Option{Name: name, Type: shogi.OptionSpin, Default: strconv.Itoa(def), Min: lo, Max: hi}
	}
	return []shogi.Option{
		spin(hashOption, def.hashMB, 1, 1024),
		spin(depthLimitOption, def.depthLimit, 0, localDepth),
		spin(multiPVOption, def.multiPV, 1, 128),
	}
}

// SetOption は設定を受け取る。次の探索から効く。
// 範囲の外の値は端に丸め、数でない値と知らない名前は無視する。
func (e *localEngine) SetOption(name, value string) {
	for _, o := range e.Options() {
		if o.Name != name {
			continue
		}
		// 桁があふれた値は Atoi が int の端にするので、そのまま丸められる。
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			log.Warn("同梱エンジンの設定が数ではないので無視します", "name", name, "value", value)
			return
		}
		if v := max(o.Min, min(n, o.Max)); v != n {
			log.Warn("同梱エンジンの設定を範囲に収めます", "name", name, "value", value, "use", v)
			n = v
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		switch name {
		case hashOption:
			e.set.hashMB = n
		case depthLimitOption:
			e.set.depthLimit = n
		case multiPVOption:
			e.set.multiPV = n
		}
		return
	}
}

// NewGame は次の探索の前に置換表を消すように頼む（usinewgame）。探索中にも来るので、ここでは消さない。
func (e *localEngine) NewGame() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.newGame = true
}

// begin は探索の始めに呼び、その探索で使う設定の写しと置換表を返す。
func (e *localEngine) begin() (localSettings, *search.Table) {
	e.mu.Lock()
	set, newGame := e.set, e.newGame
	e.newGame = false
	e.mu.Unlock()

	switch {
	case e.table == nil || e.tableMB != set.hashMB:
		// 新旧の表が同時にメモリに載らないよう、古い表を先に手放す。
		e.table = nil
		e.table = search.NewTable(set.hashMB)
		e.tableMB = set.hashMB
	case newGame:
		e.table.Clear()
	}
	return set, e.table
}

func (e *localEngine) GetName() string    { return "ikkyoku (engine 同梱)" }
func (e *localEngine) GetVersion() string { return "0.0.0" }
func (e *localEngine) GetAuthor() string  { return "ShinteLab" }

func (e *localEngine) GetBest(b *shogi.Board) (*shogi.Action, error) {
	return e.GetBestContext(context.Background(), b, nil)
}

// GetBestContext は ContextEngine の実装。**これがあるから stop が効く**
// （usi.go の go ハンドラがこちらを優先し、ctx のキャンセルで探索を畳む）。
func (e *localEngine) GetBestContext(ctx context.Context, b *shogi.Board, info func(shogi.Info)) (*shogi.Action, error) {
	set, table := e.begin()
	depth := localDepth
	if set.depthLimit > 0 {
		depth = min(depth, set.depthLimit)
	}
	opt := search.Options{
		Depth: depth, Table: table, MultiPV: set.multiPV,
		// 詰みを証明したら、それ以上読んでも変わらない。候補を並べるときは、残りの候補を読み続ける。
		// 答えはどちらでも stop まで出ない（`go infinite`）。
		StopAtMate: set.multiPV <= 1,
	}
	if info != nil {
		opt.Info = func(si search.Info) {
			info(shogi.Info{
				Depth: si.Depth, SelDepth: si.SelDepth, ScoreCP: si.ScoreCP, Mate: si.Mate,
				Nodes: si.Nodes, HashFull: si.HashFull, PV: si.PV, MultiPV: si.MultiPV,
			})
		}
	}
	// ⚠️ **Lazy SMP（Parallel）は使わない。** 想定外の局面で worker の goroutine が
	// panic するとアプリごと落ちる（recover は同じ goroutine でしか効かない）。
	// 速さより「撮った 1 枚で落ちないこと」（設計原則3）。
	res, err := search.BestContext(ctx, b, opt)
	if err != nil {
		if err == search.ErrNoMoves {
			// 合法手が無い＝詰んでいる。USI では投了。
			return shogi.ResignAction(), nil
		}
		return nil, err
	}
	return res.Action, nil
}
