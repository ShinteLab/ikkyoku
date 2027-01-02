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
	"io"
	"strconv"
	"sync/atomic"

	"github.com/ShinteLab/core/usi/client"
	shogi "github.com/ShinteLab/engine"
	"github.com/ShinteLab/engine/search"
	"github.com/ShinteLab/ikkyoku/log"
)

// localDepth は同梱エンジンの探索深さの上限。
//
// **打ち切りは stop 側が握る**ので、ここで先に止めないこと。以前は 8 だったが、`engine` v0.6.0 で
// 速くなって 1 秒もかからずに届き、残りの時間を捨てていた（2027-01-02）。
// 127 は `engine` の `cmd/shinte-engine` と同じ（実際には届かない）。
const localDepth = 127

// Local は同一プロセスの `engine` を USI で話す相手として立ち上げる。
//
// **プロセス管理は一切要らない。** 起動・終了・タイムアウト・異常終了の処理が
// 出てくるのは Step 2（`client.Exec`）から。
func Local(ctx context.Context) (*client.Session, error) {
	// ikkyoku → engine（コマンド）
	cmdR, cmdW := io.Pipe()
	// engine → ikkyoku（応答）
	outR, outW := io.Pipe()

	u := shogi.NewUSI(outW, cmdR, &localEngine{})
	go func() {
		// Start は quit / EOF で返る。返ったらパイプを閉じて、
		// こちら側の読み取りにも EOF を伝える。
		if err := u.Start(); err != nil {
			log.Debug("同梱エンジンが終了しました", "error", err)
		}
		_ = outW.Close()
		_ = cmdR.Close()
	}()

	// 受け付ける option は候補手の本数（MultiPV）だけで、探索ごとに Analyze が送る。
	// ほかの探索の設定は localEngine が直接持つ。
	s, err := client.Open(ctx, client.Transport{
		In:  outR,
		Out: cmdW,
		Close: func() error {
			// quit は Session.Close が送っている。ここは口を閉じるだけ。
			_ = cmdW.Close()
			return outR.Close()
		},
	}, nil)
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
type localEngine struct {
	// multiPV は候補手の本数（0 と 1 は最善手だけ）。setoption はコマンドを読む goroutine、
	// 探索は別の goroutine から来るので atomic にする。
	multiPV atomic.Int32
}

const (
	multiPVOption = "MultiPV"
	multiPVMax    = 128
)

// Options は宣言する option（`usi` の応答に出る）。
func (e *localEngine) Options() []shogi.Option {
	return []shogi.Option{
		{Name: multiPVOption, Type: shogi.OptionSpin, Default: "1", Min: 1, Max: multiPVMax},
	}
}

// SetOption は候補手の本数を受け取る。次の探索から効く。数でない値と知らない名前は無視する。
func (e *localEngine) SetOption(name, value string) {
	if name != multiPVOption {
		return
	}
	if n, err := strconv.Atoi(value); err == nil {
		e.multiPV.Store(int32(max(1, min(n, multiPVMax))))
	}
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
	multiPV := int(e.multiPV.Load())
	opt := search.Options{
		Depth: localDepth, TT: true, MultiPV: multiPV,
		// 詰みを証明したら、それ以上読んでも変わらない。候補を並べるときは、残りの候補を読み続ける。
		// 答えはどちらでも stop まで出ない（`go infinite`）。
		StopAtMate: multiPV <= 1,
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
