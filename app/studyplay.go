package app

// エンジンと対局する（2026-12-03。理由は `_docs/design-engine.md`、制約は `_docs/app-study.md`）。
//
// 解析タブの今の局面から、片側を人・片側をエンジンにして指す。**ここが持つのは対局の状態と、
// 対局中の手の足し方・終わりの判定だけ**で、**誰の手番かを見てエンジンに考えさせ、指させる繰り返しはフロント**
// （`sidepane.ts`。自動で指し継ぐと同じ。Go に持つと順番の判断が 2 か所に割れる）。
//
// 状態を Go に置くのは、**どの窓でも同じ対局を見せるため**（盤の窓・切り離した候補手／手順の窓。
// `study:changed` で `StudyState.Play` が全部の窓へ届く）。
//
//   - ⚠️ **本譜を 1 手も動かさない**（`position.Study.PlayBranch`）。対局の手は人の手もエンジンの手も
//     **実際に現れた指し手ではない**
//   - ⚠️ **終局印（`RecordEnd`）を立てない**。人の投了・詰み・千日手で対局を終えるだけ。
//     終局印は実際の対局の記録で、棋譜タブへの登録の口にもなる
//   - ⚠️ **対局は始めたときの検討に結ぶ**（`playState.study`）。根を入れ替えたら（撮った局面を採る・
//     棋譜を読む・新規対局・控えから戻す）その対局は無かったことになる —— 入れ替える経路を
//     1 つずつ見て回らなくてよいように、ポインタで突き合わせる

import (
	"fmt"

	"github.com/ShinteLab/ikkyoku/position"
)

// PlayInfo は**対局中**の状態（`StudyState.Play`。対局していなければ nil）。
type PlayInfo struct {
	// EngineID は指すエンジンの登録 ID。
	EngineID string `json:"engineId"`
	// Human は人が持つ側（1 = 先手 / 2 = 後手。`StudyState.Turn` と同じ数え方）。
	Human int `json:"human"`
	// Seconds はエンジンが 1 手に考える秒数（**必ず 1 以上**）。
	Seconds int `json:"seconds"`
}

// playState は対局 1 回ぶんの持ち物。
type playState struct {
	// study は**対局を始めたときの検討**。今の `StudyService.study` と違えば、対局はもう無い。
	study *position.Study
	info  PlayInfo
}

// playEnd は**最後に終わった対局の結果**（`StudyState.PlayResult`）。
type playEnd struct {
	study *position.Study
	text  string
}

// playLocked は**今の検討の対局**（無ければ nil）。**ロックを取った状態で呼ぶこと。**
func (s *StudyService) playLocked() *playState {
	if s.play == nil || s.study == nil || s.play.study != s.study {
		return nil
	}
	return s.play
}

// playEngineID は**対局で指しているエンジン**（対局していなければ空）。
//
// 解析を起こす側（`AnalyzeService.Start`）が**そのエンジンを解析に加え、候補手を 1 本にする**のに使う
// （本数が多いと同じ秒数でも弱くなる。⚠️ **設定は書き換えない**）。
func (s *StudyService) playEngineID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.playLocked(); p != nil {
		return p.info.EngineID
	}
	return ""
}

// playInfoLocked は `StudyState.Play` に載せる値。
func (s *StudyService) playInfoLocked() *PlayInfo {
	p := s.playLocked()
	if p == nil {
		return nil
	}
	info := p.info
	return &info
}

// playResultLocked は `StudyState.PlayResult` に載せる値（**今の検討で終わった対局のものだけ**）。
func (s *StudyService) playResultLocked() string {
	if s.playEnd.study == nil || s.playEnd.study != s.study {
		return ""
	}
	return s.playEnd.text
}

// finishPlayLocked は対局を終える（text は結果の 1 行）。**ロックを取った状態で呼ぶこと。**
func (s *StudyService) finishPlayLocked(text string) {
	s.playEnd = playEnd{study: s.study, text: text}
	s.play = nil
}

// humanTurnLocked は今の局面が人の手番か。
func (s *StudyService) humanTurnLocked(p *playState) bool {
	return int(s.study.Current().Turn) == p.info.Human
}

// StartPlay は**エンジンと対局を始める**（「エンジンと対局」のモーダル。2026-12-03）。
//
// human は人が持つ側（1 = 先手 / 2 = 後手）、seconds はエンジンが 1 手に考える秒数。
// ⚠️ **どちらが先に指すかは決めない**（今の局面の手番のまま。設計原則5 —— 手番は局面が持っている）。
// ⚠️ **エンジンが登録にあるかはここでは見ない**（設定を持っていない）。モーダルが登録から並べ、
// 居なければ指す段で理由が出る。「解析に使う」を外したエンジンでもよい（`Config.EnginesWith` が加える）。
func (s *StudyService) StartPlay(engineID string, human int, seconds int) (st StudyState, err error) {
	defer func() { s.publish(st, err) }()

	// ⚠️ **中継を追っているあいだは始めない**（`StartFollow` の逆向き）。追従の錠は検討の錠と別なので、取る前に見る。
	following := s.follow.following()

	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case following:
		return s.state(), fmt.Errorf("中継を追っているあいだはエンジンと対局できません")
	case s.study == nil:
		return s.state(), fmt.Errorf("まだ局面がありません")
	case s.playLocked() != nil:
		return s.state(), fmt.Errorf("もう対局しています")
	case engineID == "":
		return s.state(), fmt.Errorf("対局するエンジンを選んでください")
	case human != int(position.TurnBlack) && human != int(position.TurnWhite):
		return s.state(), fmt.Errorf("どちらの側を持つかが決まっていません: %d", human)
	case seconds <= 0:
		return s.state(), fmt.Errorf("エンジンの考える秒数は 1 以上で指定してください: %d", seconds)
	}
	moves, err := s.study.Legal()
	if err != nil {
		return s.state(), fmt.Errorf("この局面からは指せません: %w", err)
	}
	if len(moves) == 0 {
		return s.state(), fmt.Errorf("この局面にはもう指せる手がありません")
	}
	s.play = &playState{study: s.study, info: PlayInfo{EngineID: engineID, Human: human, Seconds: seconds}}
	s.playEnd = playEnd{}
	return s.changed(), nil
}

// StopPlay は**対局をやめる**（「対局を中止」・Esc・エンジンが手を返さなかったとき）。
//
// reason は結果の 1 行（空なら「対局を中止しました」）。⚠️ **指した手は枝として残す**（消さない）・
// ⚠️ **見ている局面は動かさない**（今の局面のまま）。対局していなければ何もしない。
func (s *StudyService) StopPlay(reason string) (st StudyState, err error) {
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.playLocked() == nil {
		return s.state(), nil
	}
	if reason == "" {
		reason = "対局を中止しました"
	}
	s.finishPlayLocked(reason)
	return s.changed(), nil
}

// PlayEngine は**対局しているエンジンの手を指す**（フロントが解析の `bestmove` をそのまま渡す）。
//
// "resign" は投了、"win" は入玉宣言（どちらも USI の `bestmove` の値）。
// ⚠️ **人の手番なら断る**（待ったで手番が入れ替わったあとに古い答えが届いても指さない）。
func (s *StudyService) PlayEngine(move string) (st StudyState, err error) {
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.playLocked()
	if p == nil {
		return s.state(), fmt.Errorf("対局していません")
	}
	if s.humanTurnLocked(p) {
		return s.state(), fmt.Errorf("あなたの手番です")
	}
	switch move {
	case "":
		return s.state(), fmt.Errorf("エンジンが手を返しませんでした")
	case "resign":
		s.finishPlayLocked("エンジンが投了しました（あなたの勝ち）")
		return s.changed(), nil
	case "win":
		s.finishPlayLocked("エンジンが入玉を宣言しました（エンジンの勝ち）")
		return s.changed(), nil
	}
	if err := s.study.PlayBranch(move, p.info.EngineID); err != nil {
		return s.state(), err
	}
	s.judgePlayLocked(p)
	return s.changed(), nil
}

// playHumanLocked は**対局中に人が盤で指した手**（`Play` から来る）。**ロックを取った状態で呼ぶこと。**
//
// ⚠️ **エンジンの手番なら断る**（盤を止めるのはフロントだが、すれ違いで届いても指さない）。
func (s *StudyService) playHumanLocked(p *playState, move string) error {
	if !s.humanTurnLocked(p) {
		return fmt.Errorf("エンジンの手番です")
	}
	if err := s.study.PlayBranch(move, ""); err != nil {
		return err
	}
	s.judgePlayLocked(p)
	return nil
}

// resignPlayLocked は**対局中に人が投了する**（駒台のそばの「投了」。`Resign` から来る）。
func (s *StudyService) resignPlayLocked(p *playState) error {
	if !s.humanTurnLocked(p) {
		return fmt.Errorf("投了できるのは自分の手番だけです")
	}
	s.finishPlayLocked("投了しました（エンジンの勝ち）")
	return nil
}

// judgePlayLocked は**指したあとに対局が終わったか**を見る（詰み・千日手）。
//
// ⚠️ **ルールで決まるものだけ**（推測しない）。⚠️ **終局印は立てない**（対局を終えるだけ）。
func (s *StudyService) judgePlayLocked(p *playState) {
	human := s.humanTurnLocked(p)
	if rep, ok := s.study.RepetitionHere(); ok {
		if rep.Checker == "" {
			s.finishPlayLocked(rep.Note)
			return
		}
		// 連続王手をかけ続けた側の反則負け。
		who := "エンジンの勝ち"
		if rep.Checker != humanSide(p) {
			who = "あなたの勝ち"
		}
		s.finishPlayLocked(rep.Note + "（" + who + "）")
		return
	}
	moves, err := s.study.Legal()
	if err != nil || len(moves) > 0 {
		// 合法手が出せないとき（玉の欠けた局面など）は終わりと決めつけない。
		return
	}
	if human {
		s.finishPlayLocked("詰みました（エンジンの勝ち）")
		return
	}
	s.finishPlayLocked("詰ませました（あなたの勝ち）")
}

// canResignLocked は `StudyState.CanResign`（対局中は自分の手番か。それ以外は本譜の先端か）。
func (s *StudyService) canResignLocked() bool {
	if p := s.playLocked(); p != nil {
		return s.humanTurnLocked(p)
	}
	return s.sourceURL == "" && s.study.CanResign()
}

// humanSide は人の側を SFEN の手番の字で返す（"b" / "w"。`position.Repetition.Checker` と比べる）。
func humanSide(p *playState) string {
	if p.info.Human == int(position.TurnWhite) {
		return "w"
	}
	return "b"
}
