package app

// 中継の追従を `StudyService` から分けた型（`follower`）と、追従が手の木に触る口（`followHost`）。2026-11-13。
//
// **追従の段取りと判断は `follower` のメソッド**で、`StudyService` は `follower` を 1 つ持ち（`StudyService.follow`）、
// 公開メソッドは同じ名前のまま薄い取り次ぎとして残す。分けた理由は 2 つ —— 追従を `StudyService` を丸ごと作らずに
// 試せること（偽の `followHost` で足りる）と、追従と手の木の線をコードに引くこと（`TODO.md` 4 の ①）。
// 理由の全文は `_docs/design-follow.md` の「追従を別の型に分ける」。
//
// ⚠️ **口を広げないこと**（今は 11）。追従が手の木を書き換えるのは「足す」「分岐にする」「先端へ移る」「仕切り直す」の 4 つだけで、
// 読むのも読み取り専用の面（`followTree`）だけ。足したくなったら、それが追従の仕事かを先に疑う。
// ⚠️ **ロックは今までどおり 2 つ**（ループの状態は `follower.mu`、答えの控えと手の木は `StudyService.mu` ＝ `follower.smu`）。

import (
	"errors"

	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/position"
)

// followTree は追従が**読む**手の木（読み取り専用の面）。実体は `*position.Study`。
type followTree interface {
	Root() *position.Position
	MainLine() []string
	MainGuessTail() []int
	MainTip() (int, *position.Position, error)
	CurrentID() int
}

// tailTree は追従に見せる手の木（2026-12-09）。**本譜の最後の断片**（最後の仕切り直しから先）を、
// 根から始まる木のように見せる —— `Root` は断片の頭の局面、`MainLine` はそこからの手。
//
// ⚠️ **追従は本譜の先端から繋ぐので、最後の断片だけ見ればよい**（`Connect` も控えも差し替えも、根と手順の組で動いている）。
// 仕切り直していなければ `*position.Study` そのものと同じ答えになる。
type tailTree struct{ s *position.Study }

func (t tailTree) Root() *position.Position                  { return t.s.TailRoot() }
func (t tailTree) MainLine() []string                        { return t.s.TailLine() }
func (t tailTree) MainGuessTail() []int                      { return t.s.MainGuessTail() }
func (t tailTree) MainTip() (int, *position.Position, error) { return t.s.MainTip() }
func (t tailTree) CurrentID() int                            { return t.s.CurrentID() }

// followHost は追従が解析タブ（手の木・版・イベント・撮る側）に触る口。実体は `StudyService`。
//
// ⚠️ **`publish` 以外は `StudyService.mu`（`follower.smu`）を持って呼ぶこと。** `publish` はロックの外
// （`study:changed` の約束。`app/AGENTS.md`）。
type followHost interface {
	// hostTree は手の木（まだ局面が無ければ nil）。
	hostTree() followTree
	// hostRev は局面の版（下見と据えるのあいだに局面が変わっていないかの合鍵）。
	hostRev() int
	// hostGraft は本譜を line に据え直す。guess は後ろの何手に推測の印を付けるか（0 なら印を付けない）。
	// ⚠️ **line は最後の断片の頭（`hostTree().Root()`）からの手順**（2026-12-09。`Study.GraftTail`）。
	hostGraft(line []string, guess int) position.GraftResult
	// hostRestart は本譜の先端に仕切り直しの節点を足し、その先へ moves を据える（2026-12-09。`Study.Restart`。
	// 中継を見失ったときの「追いつく」）。⚠️ **追従が足すのは見失ったときだけ**（`followrestart.go`）。
	hostRestart(pos *position.Position, skip int, moves []string, guess int) (int, position.GraftResult, error)
	// hostBranch は節点 id から先を枝にする（推測で足した末尾を取り消す）。
	hostBranch(id int) error
	// hostGoTip は本譜の先端へ移る（組み立てられなければ何もしない）。
	hostGoTip()
	// state は今の状態（版は進めない）。changed は版を進めて今の状態を返す。publish は `study:changed` を流す。
	state() StudyState
	changed() StudyState
	publish(st StudyState, err error)
	// hostEmit は追従の様子（`follow:update`）を流す（流す先が無ければ何もしない）。
	hostEmit(u FollowUpdate)
	// hostCamera は撮る側（無ければ nil）。
	hostCamera() FollowCamera
}

// tree は手の木（まだ局面が無ければ nil）。`smu` を持って呼ぶこと。
func (f *follower) tree() followTree { return f.host.hostTree() }

// State は今の状態（`StudyService.State` と同じ。`smu` を持たずに呼ぶ）。
func (f *follower) State() StudyState {
	f.smu.Lock()
	defer f.smu.Unlock()
	return f.host.state()
}

// initFollower は追従の持ち物を StudyService に繋ぐ（`NewStudyService` から 1 度だけ）。
func (s *StudyService) initFollower() {
	s.follow.host = s
	s.follow.smu = &s.mu
	s.follow.src = s.src
}

var _ followHost = (*StudyService)(nil)

func (s *StudyService) hostTree() followTree {
	// ⚠️ **nil のポインタを interface に入れないこと**（`tree() == nil` が偽になる）。
	if s.study == nil {
		return nil
	}
	return tailTree{s.study}
}

func (s *StudyService) hostRev() int { return s.rev }

func (s *StudyService) hostGraft(line []string, guess int) position.GraftResult {
	return s.study.GraftTail(line, guess)
}

func (s *StudyService) hostRestart(pos *position.Position, skip int, moves []string, guess int) (int, position.GraftResult, error) {
	return s.study.Restart(pos, skip, moves, guess)
}

func (s *StudyService) hostBranch(id int) error { return s.study.Branch(id) }

func (s *StudyService) hostGoTip() {
	if id, _, err := s.study.MainTip(); err == nil {
		_ = s.study.GoTo(id)
	}
}

func (s *StudyService) hostEmit(u FollowUpdate) {
	if s.Emit != nil {
		s.Emit("follow:update", u)
	}
}

func (s *StudyService) hostCamera() FollowCamera { return s.Camera }

// ---- StudyService の公開メソッド（フロントと撮る側の口。名前とシグネチャを変えないこと）----
//
// ⚠️ **中身を書かないこと**（取り次ぐだけ。段取りと判断は follower）。⚠️ **`//wails:ignore` を落とさないこと**（付いていないものは
// bindings に出てフロントの API になる）。

// StartFollow は**中継を追い始める**（「中継を追う」・枠のボタン・訂正タブの「そのまま追跡」）。追っていれば何もしない。
//
// 押した瞬間の盤を追う盤として覚え（訂正してから追うなら訂正した 1 枚。撮る側の `AnchorBoard`）、そのとき読んだ 1 枚を
// 最初の 1 周として流す（捨てると速い経路の比べる相手が決まるまで 81 マスの読みを待つ。2026-10-07）。決まらなければ
// 理由を帯に出して止まる。⚠️ **戻るのは始めたところまで**（追う盤を決めるのはループの中）。
//
// ⚠️ **エンジンと対局しているあいだは始めない**（2026-12-03。追っているあいだは盤で駒を動かせない決まりで、
// 対局の手は盤で指す。追従が足すのは本譜の先端なので、対局の枝とも取り合う）。
func (s *StudyService) StartFollow() error {
	if s.playEngineID() != "" {
		return errors.New("エンジンと対局しているあいだは中継を追えません")
	}
	if err := s.follow.StartFollow(); err != nil {
		return err
	}
	// **自分で起こした検討なら、入力タブに自分の棋譜のカードを出す**（2026-12-08。`ownkifu.go`）。
	// 中継を追って起こした手順も、途中で保存し直せるように。⚠️ **始められてから**（始まらなければ出さない）。
	s.openOwnCard()
	return nil
}

// RefollowFlipped は**目線を変えて追い直す**（2026-12-27。盤が上下逆で止めた知らせのボタン）。戻り値は目線を変えた訂正タブの状態。
//
// ⚠️ **人が押したときだけ呼ぶこと**（盤の向きは局面の解釈そのもの。気づくのは機械、決めるのは人）。
// ⚠️ **手の木は作り直さない** —— 「上下逆」と言うのは、撮った盤を回すと**今の本譜の先端から 1 手で繋がる**とき
// （`looksFlipped`）なので、手順は正しい向きで、違っているのは撮った画像の目線だけ。手順も評価値もそのまま残る。
// ⚠️ **勧めていなければ断る**（追い始めたら勧めは消える）。始められなければ目線も元に戻す。
func (s *StudyService) RefollowFlipped() (EditState, error) {
	if s.playEngineID() != "" {
		return s.src.State(), errors.New("エンジンと対局しているあいだは中継を追えません")
	}
	st, err := s.follow.RefollowFlipped()
	if err != nil {
		return st, err
	}
	s.openOwnCard() // `StartFollow` と同じ
	return st, nil
}

// StopFollow は**人が中継の追跡を止める**（「追跡を止める」・枠のボタン・追従を壊す操作の確認で「はい」）。
//
// ⚠️ **走っている 1 周が終わるまで待ってから返す**（`followStopWait` まで）。画面はこれを待ってから根を入れ替える操作を
// 通す —— 待たないと、走っている 1 周が入れ替えた局面へ手を足す（`followguard.ts`）。
func (s *StudyService) StopFollow() { s.follow.StopFollow() }

// ChooseFollow は**帯に並べた打った駒の候補から、人が選んだ手を足す**（2026-10-09。`FollowChoose`）。
// ⚠️ **選べなくなっていたら理由を帯に出すだけ**（追跡は止めない。次の 1 枚でまた聞く）。
func (s *StudyService) ChooseFollow(moves []string) { s.follow.ChooseFollow(moves) }

// FollowChoose は `follower.FollowChoose` の取り次ぎ（中身と約束はあちら）。
//
//wails:ignore
func (s *StudyService) FollowChoose(moves []string) (FollowAuto, error) {
	return s.follow.FollowChoose(moves)
}

// FollowHideRefused は `follower.FollowHideRefused` の取り次ぎ（中身と約束はあちら）。
//
//wails:ignore
func (s *StudyService) FollowHideRefused(message string) { s.follow.FollowHideRefused(message) }

// FollowAuto は `follower.FollowAuto` の取り次ぎ（中身と約束はあちら）。
//
//wails:ignore
func (s *StudyService) FollowAuto(boardSFEN string, cellConfidence []float64, cellHidden []bool, promo []PromoEvidence) (FollowAuto, error) {
	return s.follow.FollowAuto(boardSFEN, cellConfidence, cellHidden, promo)
}

// FollowConfirm は `follower.FollowConfirm` の取り次ぎ（中身と約束はあちら）。
//
//wails:ignore
func (s *StudyService) FollowConfirm() (FollowAuto, error) { return s.follow.FollowConfirm() }

// FollowCells は `follower.FollowCells` の取り次ぎ（中身と約束はあちら）。
//
//wails:ignore
func (s *StudyService) FollowCells(changed []int, read []followcam.CellPiece, promo []PromoEvidence) (FollowAuto, error) {
	return s.follow.FollowCells(changed, read, promo)
}

// CellsLookUnmoved は `follower.CellsLookUnmoved` の取り次ぎ（中身と約束はあちら）。
//
//wails:ignore
func (s *StudyService) CellsLookUnmoved(cells []int) bool { return s.follow.CellsLookUnmoved(cells) }

// FrameFits は `follower.FrameFits` の取り次ぎ（中身と約束はあちら）。
//
//wails:ignore
func (s *StudyService) FrameFits(cells []int) bool { return s.follow.FrameFits(cells) }
