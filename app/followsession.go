package app

// 中継セッション（2026-10-11。追従の作り直し。理由は `_docs/design-follow.md`）。
//
// **中継を追う 1 回（「中継を追う」を押してから止めるまで）を、Go の 1 か所が持つ。** 以前は 1 周の段取り
// （速い経路 → 違いの出るマスを読む → 81 マス → 見た目を比べる → もう一度）・回し続けるループ・見失いの数・
// 控えの有無・帯の候補を画面（`mainscreen.ts`）が持っていて、判断が Go と画面に分かれていた（観点 4）。
// 画面は「追う / 止める / 打った駒を選ぶ」を呼び、`follow:update` で来た様子を描くだけにした。
//
// **追従の状態もここが持つ**（第 2 段。2026-10-11）。解析タブ側の答えの控え（控え・差し替えの控え・聞いている候補・比べる相手の
// 局面・最後に読んだ盤）は `follower` の下半分、撮る側（マスタ・比べる相手の 1 枚・ふるい・録画）は `followcam.Camera` の
// `captureFollow`。どちらも**追い始めで作り直し、止めたときに捨てる**（`StartFollow` / `followStop` の 1 か所から）。
//
// ⚠️ **撮る側は `FollowCamera` として差し込む**（`StudyService.Camera`。実体は `ikkyoku/followcam` の `Camera`。2026-11-13 に `_cmd/ikkyoku` の `CaptureService` から移した）。
// app は Wails を知らないので、段取りは Go のテストで確かめられる（`followsession_test.go`）。

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// FollowCamera は中継セッションが使う**撮る側**（実体は `ikkyoku/followcam` の `Camera`。返す 1 枚は `followcam.Shot`）。
// 中身の約束はそれぞれの `followcam.Camera` のメソッド（`_docs/cmd-capture.md`）。
type FollowCamera interface {
	// AnchorBoard は追う盤（マスタ）を決めて、そのとき読んだ 1 枚を返す（最初の 1 周に流す）。
	AnchorBoard() (followcam.Shot, error)
	// CaptureQuiet は撮って、ふるい・速い経路・81 マスの読みのどこまで進んだかを返す。
	CaptureQuiet() (followcam.Shot, error)
	// RecognizeQuiet は直前に撮った 1 枚を 81 マスで読む（速い経路で決まらなかったとき）。
	RecognizeQuiet() (followcam.Shot, error)
	ReadCells(cells []int) ([]followcam.CellPiece, error)
	ComparePieces(pairs []followcam.CellPair) []float64
	// Judge は直前に撮った 1 枚の判定を渡す（撮る側は覚え書きを書き換えるだけ。`followcam.Verdict`）。
	Judge(v followcam.Verdict)
	SaveFollowFrame(number int, moves []string, guess bool)
	SaveFollowMiss(number int, kind string)
	// BeginFollow は撮る側の持ち物を作り直す（追い始め。追っているあいだは枠を隠させない）。
	BeginFollow()
	// EndFollow は撮る側の持ち物を丸ごと捨てる（追う盤・録画・比べる相手の 1 枚・ふるい。どの止まり方でも呼ぶ）。
	// 外部エンジンの優先度を下げていれば戻す。
	EndFollow()
}

// FollowUpdate は中継セッションの様子（イベント `follow:update`。画面はこれを描くだけ）。
//
// ⚠️ **イベントのペイロードの型は bindings に出ない**ので、変えたら `followcontrol.ts` の受け手も直すこと。
type FollowUpdate struct {
	// On は追っているか。
	On bool `json:"on"`
	// Waiting は次に来るはずの手数（棋譜の数え方。0 は局面が無い）。枠の札に「n手目待ち」と出す。
	Waiting int `json:"waiting"`
	// Status / StatusKind は枠の下の帯の状態の行（1 周ごとに変わる 1 行）と、その色（"" / "warn" / "error"）。
	Status     string `json:"status"`
	StatusKind string `json:"statusKind"`
	// Notice は帯の知らせ（たまに出すもの。止めた理由・差し替えた手・打った駒の候補）。⚠️ **nil は「知らせは変えない」**。
	Notice *FollowNotice `json:"notice,omitempty"`
}

// FollowNotice は帯の知らせ（`FollowUpdate.Notice`）。Text が空なら消す。
type FollowNotice struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
	// Fade はしばらくして消すか（人が自分で止めた「止めました」など。読めば済むもの）。
	Fade bool `json:"fade"`
	// Choices は人に選んでもらうもの（打った駒が決まらないときの候補・盤が上下逆のときの追い直し。帯にボタンで並ぶ）。
	Choices []FollowNoticeChoice `json:"choices,omitempty"`
}

// FollowNoticeChoice は帯に並べるボタン 1 つ（押されたら `ChooseFollow` に Moves が来る。Flip なら `RefollowFlipped`）。
type FollowNoticeChoice struct {
	Label string   `json:"label"`
	Moves []string `json:"moves"`
	// Flip は「目線を変えて追い直す」（2026-12-27。盤が上下逆で止めたとき）。
	Flip bool `json:"flip"`
}

const (
	// followTick は次の 1 周までの間（撮って前の 1 枚と比べるだけなら数ミリ秒なので短くする。2026-09-18）。
	// ⚠️ **0 に近づけないこと** —— 撮るのも画面の更新も只ではない。
	followTick = 250 * time.Millisecond
	// followSoon は**追いついていないとき**の間（手が増えた・控えた）。待つとそのぶん遅れが開く。⚠️ 0 にしない。
	followSoon = 50 * time.Millisecond
	// followLostLimit は「見失っています」と言い出すまでの、繋がらない周の数。
	// ⚠️ **1 周で言わないこと** —— 駒が飛んでいる途中の 1 枚は普通に繋がらない。続くことが異常。
	followLostLimit = 5
	// followStopWait は `StopFollow` が走っている 1 周の終わりを待つ上限（撮る側が固まっても画面を止めない）。
	followStopWait = 5 * time.Second
	// followOk は**読めて、追っている盤が映っている**周の状態。
	// ⚠️ **読んでいない周で出さないこと**（2026-10-10。ふるいが省いた周は盤を見ていないので前の状態を残す）。
	followOk = "正常に盤面を認識しています"
)

// follower は**中継の追従**（段取りと判断。`follower.go`）と、**中継を追う 1 回の解析タブ側の持ち物**（`StudyService.follow`）。撮る側の持ち物は `followcam.Camera` の
// `captureFollow`（`FollowCamera.BeginFollow` / `EndFollow` で作り直す・捨てる）。
//
// **守る mu が 2 つある**: ループの状態（上半分）は自分の mu、答えの控え（下半分）は `StudyService.mu`
// （控えは `FollowAuto` などが局面と一緒に読み書きするため）。⚠️ **こちらの mu を持ったまま StudyService のメソッドを呼ばないこと**。
// ⚠️ **追い始め（`StartFollow`）と止めたとき（`followStop`）に、下半分も捨てる**（`resetLocked`）。前の回の控えを次の回の
// 最初の 1 枚で足さない。
type follower struct {
	// ---- 繋ぎ先（`initFollower` が 1 度だけ入れる。追い始めでも止めたときでも変えない）----
	// host は手の木・版・イベント・撮る側への口（実体は StudyService）。smu はその mu（答えの控えと手の木を守る）。
	host followHost
	smu  *sync.Mutex
	// src は訂正タブ（撮った 1 枚の向きと費用表を作る `followFrame` / `followRotated`）。
	src *PositionService

	// ---- ループの状態（mu で守る）----
	mu sync.Mutex
	// on は追っているか。gen は回の番号（止めるたびに進める。古い回のループの結果を捨てる）。
	on  bool
	gen int
	// done は走っているループが終わったら閉じる（`StopFollow` が待つ）。
	done chan struct{}
	// lost は繋がらない周が続いた数（`followLostLimit`）。
	lost int
	// awaiting は**解析タブ側が答えを控えていて、次の 1 枚で確かめる**ところか（`FollowAuto.Pending`）。
	// ⚠️ **立っているときに「変わっていない」が来たら `FollowConfirm`**。⚠️ **読んだ周の後でしか確かめない** ——
	// 別の盤・盤が無い・動いている周を挟んだら倒す。
	awaiting bool
	// awaitingCells は控えた 1 枚の、比べる相手から変わったマス（確かめの周は測らないので、足したあと `FrameFits` に渡す）。
	// ⚠️ **落とすと、81 マスで読んだ手のあと比べる相手が替わらない**（2026-10-07 に実機で踏んだ）。
	awaitingCells []int
	// awaitingFaint は控えた 1 枚の、薄く変わったマス（`awaitingCells` と対。2026-12-26）。
	awaitingFaint []int
	// dropKey は帯に出している打った駒の候補（空なら出していない）。同じ候補を毎周出し直さない。
	dropKey string
	// flipTo は**盤が上下逆で止めたときに勧めた目線**（手前が後手か。勧めていなければ nil。`RefollowFlipped`）。
	// ⚠️ **「今の逆」ではなく行き先で持つ**（止めたあとに人が訂正タブで直していたら、押すと元の逆に戻ってしまう）。
	flipTo *bool
	// status / statusKind は最後に出した状態の行（読んでいない周は前のまま残す）。
	status, statusKind string

	// ---- 解析タブ側の答えの控え（StudyService.mu で守る）----

	// pending は追従が 1 枚目で見つけた、まだ足していない答え（`followPending`。2026-10-05）。
	pending *followPending
	// rewind は追従が 1 枚目で見つけた、推測で足した末尾の手の差し替え（`followRewind`。2026-10-08）。
	rewind *followRewind
	// dropOffer は人に聞いている、打った駒の候補（`offerDrop` / `FollowChoose`。2026-10-09）。
	dropOffer *followDropOffer
	// base は**速い経路の比べる相手の 1 枚が、どの局面だったか**（`followBase`。2026-10-07。撮る側の `cellBase` と対）。
	base *followBase
	// lastFrame は**追従が最後に 81 マスで読んだ盤**（解析の向き。2026-10-08。`CellsLookUnmoved` が使う）。
	lastFrame *position.Board
	// restart は**仕切り直しの候補**（2026-12-09。`followrestart.go`）。見失いが続いたら立て、次の 1 手で手番を決めて据える。
	restart *followRestart
}

// resetLocked は答えの控えを捨てる（`StudyService.mu` を持って呼ぶ）。
func (fs *follower) resetLocked() {
	fs.pending, fs.rewind, fs.dropOffer, fs.base, fs.lastFrame, fs.restart = nil, nil, nil, nil, nil, nil
}

// StartFollow は `StudyService.StartFollow` の中身（約束はあちらの説明。フロントの補完に出るのはあちら）。
func (f *follower) StartFollow() error {
	cam := f.host.hostCamera()
	if cam == nil {
		return errors.New("撮る側が無いので中継を追えません")
	}
	fs := f
	fs.mu.Lock()
	if fs.on {
		fs.mu.Unlock()
		return nil
	}
	fs.on = true
	fs.gen++
	gen := fs.gen
	fs.done = make(chan struct{})
	done := fs.done
	fs.lost, fs.awaiting, fs.awaitingCells, fs.awaitingFaint, fs.dropKey = 0, false, nil, nil, ""
	fs.status, fs.statusKind = "", ""
	fs.flipTo = nil // 前の回の勧めは、追い始めたら無効
	fs.mu.Unlock()

	f.smu.Lock()
	fs.resetLocked()
	f.smu.Unlock()
	cam.BeginFollow()
	log.Follow.Info("中継の追跡を始めました")
	f.followPublish(gen, "追う盤を決めています…", "", &FollowNotice{})
	go f.followLoop(gen, done)
	return nil
}

// RefollowFlipped は `StudyService.RefollowFlipped` の中身（約束はあちらの説明。フロントの補完に出るのはあちら）。
func (f *follower) RefollowFlipped() (EditState, error) {
	f.mu.Lock()
	to := f.flipTo
	f.mu.Unlock()
	if to == nil {
		return f.src.State(), errors.New("追い直す目線が決まっていません。「中継を追う」から始めてください")
	}
	// ⚠️ **追い始める前に変えること**（始めた瞬間から 1 枚目を読む）。
	before := f.src.followRotated()
	st, err := f.src.SetViewpoint(*to)
	if err != nil {
		return st, err
	}
	if err := f.StartFollow(); err != nil {
		st, _ = f.src.SetViewpoint(before) // 始められなかったら目線も戻す
		return st, err
	}
	log.Follow.Info("目線を変えて追い直します", "手前が後手", *to)
	return st, nil
}

// StopFollow は `StudyService.StopFollow` の中身（約束はあちらの説明。フロントの補完に出るのはあちら）。
func (f *follower) StopFollow() {
	done := f.followStop(-1, "中継の追跡を止めました", "")
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(followStopWait):
		log.Follow.Warn("走っている 1 周が終わらないまま止めました")
	}
}

// ChooseFollow は `StudyService.ChooseFollow` の中身（約束はあちらの説明。フロントの補完に出るのはあちら）。
func (f *follower) ChooseFollow(moves []string) {
	fs := f
	fs.mu.Lock()
	on, gen := fs.on, fs.gen
	if on {
		fs.dropKey = ""
	}
	fs.mu.Unlock()
	if !on || len(moves) == 0 {
		return
	}
	if _, err := f.FollowChoose(moves); err != nil {
		f.followPublish(gen, "", "", &FollowNotice{Text: err.Error(), Kind: "warn", Fade: true})
		return
	}
	f.followPublish(gen, followOk, "", &FollowNotice{})
}

// FollowHideRefused は**追っているあいだに枠を隠そうとして断った**ことを帯に出す（2026-10-10。撮る側の `HideFrame` から）。
// 打った駒の候補を出していたら、この文で消えるので次の 1 周で出し直させる。
func (f *follower) FollowHideRefused(message string) {
	fs := f
	fs.mu.Lock()
	on, gen := fs.on, fs.gen
	fs.dropKey = ""
	fs.mu.Unlock()
	if on {
		f.followPublish(gen, "", "", &FollowNotice{Text: message, Kind: "error", Fade: true})
	}
}

// followStop は追跡を止める。gen が -1 なら今の回を、そうでなければその回だけを止める（古い回のループは何もしない）。
// 止めたら走っているループの終わりを知らせる口を返す（止めていなければ nil）。
//
// ⚠️ **どの止まり方でも撮る側の持ち物を捨てること**（`EndFollow`。2026-10-10。止まり方によって忘れ損ねると、
// 外部エンジンの優先度が下がったまま残り、次に追ったときの録画が前の回のディレクトリに混ざった）。
// kind が空なら**人が自分で止めた**ときで、読めば済むのでしばらくして消す。
// choices は止めた知らせに並べるボタン（盤が上下逆のときの追い直し）。
func (f *follower) followStop(gen int, message, kind string, choices ...FollowNoticeChoice) <-chan struct{} {
	fs := f
	fs.mu.Lock()
	if !fs.on || (gen >= 0 && gen != fs.gen) {
		fs.mu.Unlock()
		return nil
	}
	fs.on = false
	fs.gen++
	done := fs.done
	fs.awaiting, fs.awaitingCells, fs.awaitingFaint, fs.dropKey = false, nil, nil, ""
	fs.status, fs.statusKind = "", ""
	fs.mu.Unlock()

	f.smu.Lock()
	fs.resetLocked()
	f.smu.Unlock()
	if cam := f.host.hostCamera(); cam != nil {
		cam.EndFollow()
	}
	log.Follow.Info("中継の追跡を止めました", "理由", message)
	f.followEmit(FollowUpdate{On: false, Waiting: followWaitingOf(f.State()),
		Notice: &FollowNotice{Text: message, Kind: kind, Fade: kind == "", Choices: choices}})
	return done
}

// following は中継を追っているか（エンジンとの対局と同時に走らせないため。`StartPlay`）。
func (f *follower) following() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.on
}

// followAlive は回 gen がまだ続いているか。
func (f *follower) followAlive(gen int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.on && f.gen == gen
}

// followLoop は回 gen を止まるまで 1 周ずつ回す。⚠️ **1 周ずつ順番に回すこと**（間隔で撮ると、前の 1 枚を読んでいる最中に
// 次が積み上がる）。⚠️ **1 周の中でエラーが出たら止めて理由を出す**（設計原則3 は「落ちない」であって「黙る」ではない）。
func (f *follower) followLoop(gen int, done chan struct{}) {
	defer close(done)
	defer func() {
		if r := recover(); r != nil {
			log.Follow.Error("中継の追跡の 1 周で落ちました", "panic", r)
			f.followStop(gen, fmt.Sprintf("中継の追跡が止まりました（%v）", r), "error")
		}
	}()
	first, err := f.host.hostCamera().AnchorBoard()
	if err != nil {
		f.followStop(gen, err.Error(), "error")
		return
	}
	given := &first
	for f.followAlive(gen) {
		soon, err := f.followOnce(gen, given)
		given = nil
		if err != nil {
			f.followStop(gen, err.Error(), "error")
			return
		}
		wait := followTick
		if soon {
			wait = followSoon
		}
		time.Sleep(wait)
	}
}

// followOnce は 1 周ぶん。戻り値は「すぐ次の 1 周へ行くか」（手が増えた・控えた）。given は既に撮って読んだ 1 枚（最初の 1 周）。
func (f *follower) followOnce(gen int, given *followcam.Shot) (bool, error) {
	cam := f.host.hostCamera()
	var shot followcam.Shot
	if given != nil {
		shot = *given
	} else {
		var err error
		if shot, err = cam.CaptureQuiet(); err != nil {
			return false, err
		}
	}
	if !f.followAlive(gen) {
		return false, nil
	}
	fs := f
	// cells は**この周の 1 枚の、比べる相手から変わったマス**（測っていなければ nil）。
	cells, faint := shot.Cells, shot.Faint
	// read は**この周に 81 マスで読んだ 1 枚**（読んでいなければ nil）。見失いが続いたら仕切り直しの候補にする（2026-12-09）。
	var read *followcam.Shot
	var got FollowAuto
	switch {
	case shot.Skipped != "" && f.restarting():
		// **仕切り直しの候補を立てているあいだ**（2026-12-09）。変わっていなければ、候補の答えを確かめたことになる。
		_, soon, err := f.followRestartConfirm(gen, shot)
		return soon, err
	case shot.Skipped != "":
		// ⚠️ **読まなかった周は見送りとして数えない**（長考中はほとんどこれ）。
		fs.mu.Lock()
		pend := fs.awaiting
		if shot.Skipped != "unchanged" || !pend {
			fs.awaiting = false
		}
		pendCells, pendFaint := fs.awaitingCells, fs.awaitingFaint
		fs.mu.Unlock()
		if shot.Skipped != "unchanged" || !pend {
			f.followPublish(gen, "", "", nil) // 読んでいないので前の状態のまま
			return false, nil
		}
		// **控えた 1 枚から変わっていない** ＝ 確かめが済んだ。読み直さずに足す。
		var err error
		if got, err = f.FollowConfirm(); err != nil {
			return false, err
		}
		// 変わっていないので、変わったマスも控えた 1 枚と同じ。
		cells, faint = pendCells, pendFaint
	case shot.Fast:
		// **速い経路**（2026-10-07）。⚠️ **「盤が映っていない」と取り違えないこと**（SFEN が空なのは読んでいないから）。
		fast, err := f.followCells(shot.Cells, shot.Faint, nil, nil)
		if err != nil {
			return false, err
		}
		if !fast.Applied && !fast.Pending && !fast.AtFrame && (len(fast.ReadCells) > 0 || len(fast.Compare) > 0) {
			// 成・不成や打った駒の種類で分かれた・行き先を確かめる。**頼まれたマスだけ読み、成・不成は見た目を比べて**
			// もう一度（81 マスは読まない）。⚠️ **1 回だけ**（決まらなければ下で 81 マスを読む）。
			var read []followcam.CellPiece
			if len(fast.ReadCells) > 0 {
				if read, err = cam.ReadCells(fast.ReadCells); err != nil {
					return false, err
				}
			}
			var promo []PromoEvidence
			if len(fast.Compare) > 0 {
				promo = f.followEvidence(fast.Compare)
			}
			if fast, err = f.followCells(shot.Cells, shot.Faint, read, promo); err != nil {
				return false, err
			}
		}
		if fast.LooksOnly {
			// **変わったのは空きのマスだけで、駒は動いていない**（2026-10-08）。⚠️ **81 マスを読まない**・見送りに数えない。
			cam.Judge(followcam.Verdict{Unmoved: true})
			f.followSetPending(false, nil, nil)
			f.followPublish(gen, followOk, "", nil)
			return false, nil
		}
		if fast.NoMoves {
			// **変わったマスを説明できる手順が 1 つも無い**（2026-10-08）。⚠️ **すぐ 81 マスを読まない**（組が変わるのを待つ）・
			// 見送りに数えない・⚠️ **控えは捨てる**（説明の付かない盤のまま、変わっていない次の 1 枚で控えた手を足さない）。
			cam.Judge(followcam.Verdict{Unclear: true})
			f.followSetPending(false, nil, nil)
			f.followPublish(gen, "", "", nil)
			return false, nil
		}
		if fast.Applied || fast.Pending || fast.AtFrame {
			got = fast
			break
		}
		// 手が決まらなかった（成・不成・打った駒・手が被った 1 枚など）。**同じ 1 枚を 81 マスで読む。**
		again, err := cam.RecognizeQuiet()
		if err != nil {
			return false, err
		}
		r, ok, err := f.followRead(gen, again)
		if err != nil || !ok {
			f.followSetPending(false, nil, nil)
			return false, err
		}
		got, read = r, &again
	default:
		r, ok, err := f.followRead(gen, shot)
		if err != nil || !ok {
			f.followSetPending(false, nil, nil)
			return false, err
		}
		got, read = r, &shot
	}
	if f.restarting() {
		// **仕切り直しの候補を立てているあいだ**（2026-12-09）。⚠️ **元の先端から繋がる 1 枚が来たら候補を捨てる**
		// （見失いが読み違いの続いただけだった）。繋がらず、盤がはっきり読めた 1 枚は候補の側で見る。
		switch {
		case got.Applied || got.Pending || got.AtFrame:
			f.followCancelRestart()
		case read != nil && got.Unseen == 0 && !got.Flipped && len(got.DropChoices) == 0 && got.Kind != FollowUnreadable:
			f.followSetPending(false, nil, nil)
			return f.followRestartStep(gen, *read)
		}
	}
	if read != nil && got.Pending && !got.Applied && len(cells) == 0 && len(faint) == 0 && f.followRefuseStill(read.Still) {
		// **どのマスも変わっていない 1 枚から出た手**で、駒が来たはずのマスの絵が変わっていない（2026-12-26）。読み違いなので控えない。
		got = FollowAuto{Kind: FollowSame, Reason: "駒が来たはずのマスが変わっていません", Fit: got.Fit, State: got.State}
	}
	if got.Pending {
		f.followSetPending(true, cells, faint)
	} else {
		f.followSetPending(false, nil, nil)
	}
	// 撮る側へ返す判定（`Judge`。撮る側の覚え書きを書き換えるのは周の終わりの 1 回だけ）。
	var verdict followcam.Verdict
	if got.Kind == FollowSame && !got.AtFrame && len(cells) > 0 {
		// **81 マスを読んだら何も指していなかったのに、変わったマスがある**（駒を掴んで行き先が光っている。2026-10-08）。
		// その組を覚えさせる。⚠️ **駒が空いて見えるマスがあれば覚えさせない**（`CellsLookUnmoved`）。
		verdict.Unmoved = f.CellsLookUnmoved(cells)
	} else if got.Pending || got.Applied {
		// **手が見つかった**。「動いていない」と覚えた組なら忘れさせる。
		verdict.Found = true
	}
	// ⚠️ **先端と合った 1 枚だけを、速い経路の比べる相手にする**。81 マスの読みでぴったり合った（`AtFrame`）か、
	// 比べる相手から変わったマスが足した手で説明できた（`FrameFits`。測った 1 枚なら空でも）とき。
	// ⚠️ **控えているあいだは替えない**（先端とこの 1 枚が食い違っている）。
	atFrame := got.AtFrame
	if !atFrame && !got.Pending && cells != nil {
		atFrame = f.frameFits(cells, faint)
	}
	verdict.AtFrame = atFrame
	cam.Judge(verdict)
	// ⚠️ **足したうえで残りを控えた周（`Applied` かつ `Pending`）は足した側として出す**（2026-10-06）。
	if got.Pending && !got.Applied {
		// ⚠️ **見送りとして数えない**（足せる手は見つかっている）。間を置かずに次の 1 枚で確かめる。
		f.followPublish(gen, "手を確かめています", "", nil)
		return true, nil
	}
	return f.followAfter(gen, got, read), nil
}

// followSetPending は控えの有無と、控えた 1 枚の変わったマスを覚える。
func (f *follower) followSetPending(on bool, cells, faint []int) {
	f.mu.Lock()
	f.awaiting, f.awaitingCells, f.awaitingFaint = on, cells, faint
	f.mu.Unlock()
}

// followRead は**読んだ 1 枚**を追従に渡す（別の盤・盤が無いなら見送って ok は偽）。
func (f *follower) followRead(gen int, shot followcam.Shot) (FollowAuto, bool, error) {
	cam := f.host.hostCamera()
	waiting := followWaitingOf(f.State())
	// ⚠️ **別の盤を先に見ること**（2026-09-18）。盤の有無のふるいで落ちた周は読んでいないので SFEN が空で、
	// 順番が逆だと大盤が映っているのに「盤が映っていません」と出る。⚠️ **止めないこと**（大盤はすぐ本物へ戻る）。
	if shot.OffBoard {
		cam.SaveFollowMiss(waiting, "offboard")
		f.followPublish(gen, fmt.Sprintf("別の盤が映っています（%s）", shot.OffBoardReason), "", nil)
		return FollowAuto{}, false, nil
	}
	if shot.SFEN == "" {
		cam.SaveFollowMiss(waiting, "noboard")
		f.followPublish(gen, "盤が映っていません", "", nil)
		return FollowAuto{}, false, nil
	}
	// ⚠️ **大きさと位置が同じでも、動いていない駒の見た目が変わっていれば別の盤**（2026-12-10。`followLooksOther`）。
	// 大盤に寄ったカメラは、大きさと位置の比べ（`recognize.Signature`）を通る。
	if why := f.followLooksOther(shot); why != "" {
		log.Follow.Info("別の盤と判断しました（見た目）", "reason", why)
		cam.SaveFollowMiss(waiting, "offboard")
		f.followPublish(gen, fmt.Sprintf("別の盤が映っています（%s）", why), "", nil)
		return FollowAuto{}, false, nil
	}
	// ⚠️ **訂正タブへ流さないこと**（2026-09-15 に実機で踏んだ。人が訂正タブで作業していると上書きされた）。
	if !f.followAlive(gen) {
		return FollowAuto{}, false, nil
	}
	got, err := f.FollowAuto(shot.SFEN, shot.CellConfidence, shot.CellHidden, nil)
	if err != nil {
		return got, false, err
	}
	// ⚠️ **成りも不成も指せる手なら、動く前と後の見た目を比べて同じ 1 枚でもう一度**（2026-10-07）。
	// ⚠️ **2 回目は証拠が空でも渡す**（nil だとまた頼まれる）。
	if len(got.Compare) > 0 {
		got, err = f.FollowAuto(shot.SFEN, shot.CellConfidence, shot.CellHidden, f.followEvidence(got.Compare))
		if err != nil {
			return got, false, err
		}
	}
	return got, true, nil
}

// followEvidence は**動く前と後の駒の見た目を測って**成・不成の証拠にする（2026-10-07）。⚠️ **nil を返さない**（空でも渡す）。
// ⚠️ **捨てるのは測れなかった組（ちょうど -1）だけ**（似ていない駒どうしは近さが負になりうる）。
// ⚠️ **`Same` を落とさないこと**（打った駒と盤上の駒の比べ。2026-10-09）。
func (f *follower) followEvidence(pairs []followcam.CellPair) []PromoEvidence {
	sims := f.host.hostCamera().ComparePieces(pairs)
	out := []PromoEvidence{}
	for i, p := range pairs {
		sim := -1.0
		if i < len(sims) {
			sim = sims[i]
		}
		if sim > -1 {
			out = append(out, PromoEvidence{From: p.From, To: p.To, Sim: sim, Same: p.Same})
		}
	}
	return out
}

// followAfter は追従の結果（足した・足せなかった）を帯と録画に出す。戻り値は「すぐ次の 1 周へ行くか」。
// read はこの周に 81 マスで読んだ 1 枚（読んでいなければ nil）。見失いが続いたら仕切り直しの候補にする。
func (f *follower) followAfter(gen int, got FollowAuto, read *followcam.Shot) bool {
	cam := f.host.hostCamera()
	fs := f
	waiting := followWaitingOf(f.State())
	if got.Applied {
		// ⚠️ **「足しました」をどこにも書かないこと**（足した手は手順に出る）。
		fs.mu.Lock()
		hadDrop := fs.dropKey != ""
		fs.dropKey = ""
		fs.lost = 0
		fs.mu.Unlock()
		var notice *FollowNotice
		if hadDrop {
			notice = &FollowNotice{} // 打った駒の候補を出していたら片付ける（別の 1 枚で決まった）
		}
		// **推測で足した末尾の手を差し替えた**ときは、何を何にしたかを帯に出す。⚠️ **黙って差し替えないこと**。
		if got.Rewound && got.Note != "" {
			notice = &FollowNotice{Text: got.Note, Fade: true}
		}
		// ⚠️ **手を決めた 1 枚だけを残す**（デバッグ用の録画）。手数は足したあとの「次の手数」から逆算する。
		cam.SaveFollowFrame(max(waiting-len(got.Moves), 0), got.Moves, got.Guess)
		f.followPublish(gen, followOk, "", notice)
		return true
	}
	// ⚠️ **盤が上下逆なら、それを言うのが先**（2026-09-15）。⚠️ **勝手に回さないこと**（盤の向きは局面の解釈そのもの）。
	// 直すのは人が押す「目線を変えて追い直す」の 1 つ（2026-12-27。`RefollowFlipped`）。
	if got.Flipped {
		to := !f.src.followRotated()
		fs.mu.Lock()
		fs.flipTo = &to
		fs.mu.Unlock()
		f.followStop(gen, fmt.Sprintf("盤が上下逆に映っているようです（逆向きなら %s で繋がります）", got.FlipMove), "warn",
			FollowNoticeChoice{Label: "目線を変えて追い直す", Moves: []string{}, Flip: true})
		return false
	}
	// ⚠️ **何かが盤に被っている周も迷子ではない**（2026-10-06）。待つだけで「見失っています」に数えない。
	// ⚠️ **「変わっていません」と言わないこと** —— 次にすることは同じ（待つ）でも理由が違う。
	if got.Unseen > 0 {
		cam.SaveFollowMiss(waiting, "covered")
		f.followResetLost()
		f.followPublish(gen, fmt.Sprintf("盤に何か被っています（%d マス）", got.Unseen), "", nil)
		return false
	}
	// ⚠️ **「変わっていない」は迷子ではない**（長考中は毎周これ）。⚠️ **ここも残すこと**（認識が外して『変わっていない』に
	// 見えているときも同じ顔をする。残すのは変わり目だけ。撮る側が間引く）。
	if got.Kind == FollowSame || got.Kind == FollowUnreadable {
		cam.SaveFollowMiss(waiting, got.Kind)
		f.followResetLost()
		status := followOk
		if got.Kind == FollowUnreadable {
			status = "盤面として読めません"
		}
		f.followPublish(gen, status, "", nil)
		return false
	}
	// **打った駒の種類が決まらない**（2026-10-09）。帯に候補を並べて人に選んでもらう。⚠️ **見失いに数えない**・
	// ⚠️ **同じ候補を毎周出し直さない**（帯が伸び縮みする）。
	if len(got.DropChoices) > 0 {
		keys := make([]string, 0, len(got.DropChoices))
		choices := make([]FollowNoticeChoice, 0, len(got.DropChoices))
		for _, c := range got.DropChoices {
			keys = append(keys, strings.Join(c.Moves, ","))
			label := strings.Join(c.Text, " ")
			if label == "" {
				label = strings.Join(c.Moves, " ")
			}
			choices = append(choices, FollowNoticeChoice{Label: label, Moves: c.Moves})
		}
		key := strings.Join(keys, "|")
		fs.mu.Lock()
		fresh := key != fs.dropKey
		fs.dropKey = key
		fs.lost = 0
		fs.mu.Unlock()
		var notice *FollowNotice
		if fresh {
			cam.SaveFollowMiss(waiting, "drop")
			notice = &FollowNotice{Text: "打った駒の候補", Choices: choices}
		}
		f.followPublish(gen, "打った駒が決まりません", "warn", notice)
		return false
	}
	fs.mu.Lock()
	hadDrop := fs.dropKey != ""
	fs.dropKey = ""
	fs.lost++
	lost := fs.lost
	fs.mu.Unlock()
	var notice *FollowNotice
	if hadDrop {
		notice = &FollowNotice{} // 候補が出なくなった（別の 1 枚で決まった・盤が変わった）
	}
	// ⚠️ **繋げなかった周の画像を残す**（上限つき。採用した画像だけでは止まった原因が分からない）。
	kind := got.Kind
	if kind == "" {
		kind = "miss"
	}
	cam.SaveFollowMiss(waiting, kind)
	if lost >= followLostLimit {
		// ⚠️ **見失いが続いたら、今の盤から読み直す**（2026-12-09。`followrestart.go`）。棋譜が繋がらなくても、今の局面は解析できる
		// （設計原則3）。手番は次の 1 手で決めるので、ここでは候補を立てるだけ。
		if read != nil && !f.restarting() && f.followBeginRestart(*read) {
			f.followPublish(gen, followRestartWaiting, "warn", notice)
			return false
		}
		reason := got.Reason
		if reason == "" {
			reason = got.Kind
		}
		f.followPublish(gen, fmt.Sprintf("中継の手順を見失っています（%s）", reason), "warn", notice)
		return false
	}
	f.followPublish(gen, followOk, "", notice)
	return false
}

// followResetLost は見失いの数を 0 に戻す。
func (f *follower) followResetLost() {
	f.mu.Lock()
	f.lost = 0
	f.mu.Unlock()
}

// followPublish は回 gen の様子を画面へ流す（`follow:update`）。status が空なら最後の状態の行のまま（読んでいない周）。
// notice が nil なら知らせは変えない。⚠️ **止めた回からは流さない**（古いループの結果が止めた画面を書き換えない）。
func (f *follower) followPublish(gen int, status, kind string, notice *FollowNotice) {
	fs := f
	fs.mu.Lock()
	if !fs.on || fs.gen != gen {
		fs.mu.Unlock()
		return
	}
	if status != "" {
		fs.status, fs.statusKind = status, kind
	}
	u := FollowUpdate{On: true, Status: fs.status, StatusKind: fs.statusKind, Notice: notice}
	fs.mu.Unlock()
	u.Waiting = followWaitingOf(f.State())
	f.followEmit(u)
}

// followEmit は `follow:update` を流す（`Emit` が無ければ何もしない。設計原則3）。
func (f *follower) followEmit(u FollowUpdate) {
	f.host.hostEmit(u)
}

// followWaitingOf は本譜の先端から**次に来るはずの手数**（棋譜の数え方）を割り出す。局面が無ければ 0。
//
// ⚠️ **今見ている局面の手数を使わないこと**（枝を読んでいると本譜の先端とずれる）。⚠️ **`First` を足すこと**
// （`Node.Number` は根からの手数）。
func followWaitingOf(st StudyState) int {
	if !st.Loaded {
		return 0
	}
	n := 0
	for _, node := range st.Nodes {
		if node.ID == st.MainTip {
			n = node.Number
			break
		}
	}
	return st.First + n + 1
}
