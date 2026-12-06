package app

// 解析タブの手の木を動かす操作（`Play` / `PlayLine` / `AddLine` / `Branch` / `Promote` / `GoTo` / `DropFrom` / 投了）。
// 2026-12-06 に studyservice.go から分けた。どれも最後は studyservice.go の `changed` / `publish` を通る。

import "fmt"

// AddLine は候補手を枝として足した結果（解析タブの候補手の右クリック）。
type AddLine struct {
	// State は足したあとの解析タブの状態。**今見ている局面は動いていない。**
	State StudyState `json:"state"`
	// FirstID は最初に生えた節点（**0 なら 1 手も増えていない**＝全部が既にあった）。
	//
	// ⚠️ **0 を失敗として扱わないこと。** 候補が本譜と同じ手順なら 1 手も
	// 増えないのが正しい（そのときは既にある手順を辿るだけ）。
	FirstID int `json:"firstId"`
	// Added は新しく生えた手数。
	Added int `json:"added"`
	// Note は全部は足せなかった理由（足せたなら空）。**エラーではない**（設計原則3）。
	Note string `json:"note"`
}

// Play は 1 手指して局面を進める（解析タブの盤のクリック）。
//
// ⚠️ **合法手だけ。** 訂正タブ（どこへでも動かせる）とは別の面で、ここは実際の
// 対局と同じように進める。指せない手は Go 側で断る（**フロントで同じ判定を
// 書かないこと** —— 合法手の一覧は `StudyState.Legal` に出しているので、
// 画面はそれを光らせるだけでよい）。
//
// ⚠️ **戻って見ている途中で別の手を指すと、枝が生える**（2026-08-13。前の手順は
// **消えない**）。**評価値も捨てない** —— 記録は節点に紐づいているので、
// 枝を選び直せばそちらの折れ線がそのまま出る。
func (s *StudyService) Play(move string) (st StudyState, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return s.state(), fmt.Errorf("まだ局面がありません")
	}
	// ⚠️ **対局中は本譜を動かさない**（2026-12-03。`studyplay.go`）。`Play` は本譜の先端で指すと
	// 本譜を伸ばすので、対局の手は枝として足す。
	if p := s.playLocked(); p != nil {
		if err := s.playHumanLocked(p, move); err != nil {
			return s.state(), err
		}
		return s.changed(), nil
	}
	if err := s.study.Play(move); err != nil {
		return s.state(), err
	}
	return s.changed(), nil
}

// PlayLine は**エンジンが挙げた手を 1 手指す**（候補手の右クリック →「手順を指す」。
// 2026-09-14）。**自動で指し継ぐ**ときに 1 手ごとに呼ばれる。
//
// ⚠️ **`AddLine` と `Play` のどちらでも代わりにならない。** あちらは
// 「足すが進まない」「進むが誰の手か残らない」で、ここが要るのは
// **足して、進んで、誰が挙げた手かも残す**から（`position.Study.PlayLine`）。
//
// engineID は**その手を挙げたエンジン**の登録 ID（手順リストの色の丸）。
// ⚠️ **空でも指せること** —— 出所が分からなくても手そのものは正しい。
//
// head は**この手を変化の頭にするか**。⚠️ **指し継ぐ列の 1 手目だけ真にすること**
// —— 毎手立てると手順リストが 1 手ごとに 1 段ずつ下がる。
// **1 手目を頭にしてあるのは、棋譜の本譜を 1 手も動かさないため**
// （エンジンが指した手は**実際に現れた指し手ではない**。`AddLine` と同じ扱い）。
func (s *StudyService) PlayLine(engineID, move string, head bool) (st StudyState, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return s.state(), fmt.Errorf("まだ局面がありません")
	}
	if err := s.study.PlayLine(move, engineID, head); err != nil {
		return s.state(), err
	}
	return s.changed(), nil
}

// AddLine は解析の候補手（読み筋）を**枝として木に足す**（候補手の右クリック）。
//
// ⚠️ **押しても指さない**（＝今見ている局面は動かない）。動くと走っている解析が
// 別の局面のものになり、**候補を続けて足せない**。
//
// ⚠️ **候補の頭が本譜と同じなら枝を増やさず、食い違うところで枝にする**
// （判断は `position.Study.AddLine`。**フロントで突き合わせないこと**）。
//
// engineID は**その読み筋を出したエンジン**の登録 ID。手順リストで
// **誰が言った手なのか**を色で出すのに使う（`Node.Sources`）。
// ⚠️ **空でも足せること** —— 出所が分からない読み筋でも、手順に足す価値は変わらない。
func (s *StudyService) AddLine(engineID string, moves []string) (line AddLine, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(line.State, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return AddLine{State: s.state()}, fmt.Errorf("まだ局面がありません")
	}
	if len(moves) == 0 {
		return AddLine{State: s.state()}, fmt.Errorf("読み筋がありません")
	}
	first, added, note := s.study.AddLine(moves, engineID)
	// ⚠️ **詰将棋では読み筋が本線**（2026-09-12）。詰将棋に「本譜」は無く、
	// **足した手順そのものが答え**なので、1 段下げて畳んだ形で置くと読みづらい。
	//
	// ⚠️ **エラーは握る。** `Promote` は**もう本線があるなら断る**ので、
	// 2 本目以降（＝余詰）は枝のまま残る —— **それが正しい姿**
	// （先に足したほうを黙って押しのけない）。
	if first != 0 && s.study.Root().MateProblem {
		_ = s.study.Promote(first)
	}
	return AddLine{State: s.changed(), FirstID: first, Added: added, Note: note}, nil
}

// Branch はその手から先を**本譜ではなく変化にする**（手順リストの右クリック →
// 「分岐にする」。2026-08-14）。
//
// **本譜の先端から試しに指した手を、エンジンの読み筋と同じ扱いに落とす操作。**
// 手順リストでは 1 段下がって**前の手にぶら下がり**、畳めるようになる。
//
// ⚠️ **手順は 1 手も消えない**（`DropFrom` と混同しないこと）。**見ている局面も
// 動かない** —— 見え方が変わるだけなので、盤まで動くと何が起きたのか分からない。
//
// ⚠️ **評価値も捨てない。** 節点はそのまま（id も変わらない）で、
// **本譜かどうかが変わるだけ**。
func (s *StudyService) Branch(id int) (st StudyState, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return s.state(), fmt.Errorf("まだ局面がありません")
	}
	if err := s.study.Branch(id); err != nil {
		return s.state(), err
	}
	return s.changed(), nil
}

// Promote はその手を**分かれ道の続き（本線）に選ぶ**（手順リストの右クリック →
// 「本線にする」。2026-08-18）。**`Branch` の裏返し。**
//
// エンジンの読み筋を 2 本足すと**どちらも同格の候補**として並ぶ（続きが決まって
// いない状態）。そこから「この続きを辿る」と決めるのがこれで、選んだ手は
// **同じ深さで続く 1 本**になり、残りは枝として 1 段下がる。
//
// ⚠️ **手順は 1 手も消えない。見ている局面も動かない**（`Branch` と同じ）。
// **評価値も捨てない** —— 節点はそのままで、どれを続きとするかが変わるだけ。
//
// ⚠️ **続きが既に決まっているなら断る**（`position.Study.Promote`）。
// 選び直すときは**先に「分岐にする」で外す。**
func (s *StudyService) Promote(id int) (st StudyState, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return s.state(), fmt.Errorf("まだ局面がありません")
	}
	if err := s.study.Promote(id); err != nil {
		return s.state(), err
	}
	return s.changed(), nil
}

// Resign は**手番の側が投了する**（駒台のそばの「投了」。2026-10-09）。
//
// **終局した検討だけが棋譜タブに入れられる**（`KifuService.SaveStudy`）。対局の
// 途中で誤って登録する事故を防ぐため、登録の口は投了の行にしか無い。
//
// ⚠️ **本譜の先端でしか投了させない**（`position.Study.CanResign`）。
// ⚠️ **URL から読んだ棋譜では断る** —— 終局は取得元が決める（自動更新で載る）。
// ⚠️ **中継を追っているあいだはフロントが押させない**（追従の状態は Go 側に無い）。
func (s *StudyService) Resign() (st StudyState, err error) {
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return s.state(), fmt.Errorf("まだ局面がありません")
	}
	// ⚠️ **対局中の投了は対局を終えるだけ**（2026-12-03）。終局印を立てると、空想の手順が
	// 実際の対局の終わりとして残り、棋譜タブへの登録の口にもなる。
	if p := s.playLocked(); p != nil {
		if err := s.resignPlayLocked(p); err != nil {
			return s.state(), err
		}
		return s.changed(), nil
	}
	if s.sourceURL != "" {
		return s.state(), fmt.Errorf("URL から読んだ棋譜の終局は取得元が決めます")
	}
	if err := s.study.Resign(); err != nil {
		return s.state(), err
	}
	return s.changed(), nil
}

// Unresign は**自分で投了したのを取り消す**（投了の行の右クリック。2026-10-09）。
//
// ⚠️ **棋譜に書いてあった終局は取り消さない**（記録なので）。
// ⚠️ **棋譜タブに登録したあとは取り消さない** —— 登録した棋譜は投了で終わっているので、
// 検討の側だけ終局を外すと食い違う。
func (s *StudyService) Unresign() (st StudyState, err error) {
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return s.state(), fmt.Errorf("まだ局面がありません")
	}
	if s.gameID != "" {
		return s.state(), fmt.Errorf("棋譜タブに登録済みなので投了を取り消せません")
	}
	if err := s.study.Unresign(); err != nil {
		return s.state(), err
	}
	return s.changed(), nil
}

// endedOnMainLocked は**本譜が終局で終わっているか**（登録できるかの判断と、KIF に投了の行を書くかの判断）。
//
// ⚠️ **終局の手が本譜の先端であること** —— 「分岐にする」で終局の手より前を本譜から
// 外すと、終局は変化の上に残る。そのまま登録すると投了の無い（「未」の）棋譜になる。
func (s *StudyService) endedOnMainLocked() bool {
	end := s.study.RecordEnd()
	return end != 0 && end == mainTipID(s.study)
}

// DropFrom はその手**とその先（子孫の枝も全部）**を消す（**手順リストの右クリック**）。
//
// ⚠️ **「1手戻す」は無くなった**（2026-08-13）。**消す量を手そのもので指す**形に
// してある —— `Undo` は「今どこを見ているか」に依存していたので、戻って見ている
// 最中に押すと何が消えるのか分かりにくかった。今は**押した手から下**で、
// 画面の見た目とそのまま一致する。
//
// **枝も本譜も同じように消せる**（本譜は URL から取り直せる）。
// **見るだけなら GoTo。混同しないこと**（あちらは何も消さない）。
//
// ⚠️ **引数は節点の id で、手数ではない**（枝があると同じ手数が何個もある）。
func (s *StudyService) DropFrom(id int) (st StudyState, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return s.state(), fmt.Errorf("まだ局面がありません")
	}
	gone, err := s.study.DropFrom(id)
	if err != nil {
		return s.state(), err
	}
	// **消えた節点の評価値も消す**（`GoTo` との違いがここにも出る。
	// あちらは何も消さないので、評価値もそのまま残る）。
	s.evals.drop(gone)
	return s.changed(), nil
}

// GoTo はその節点の局面を見る（0 なら根）。**手順は消さない。**
//
// ⚠️ **引数は節点の id で、手数ではない。**
func (s *StudyService) GoTo(id int) (st StudyState, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return s.state(), fmt.Errorf("まだ局面がありません")
	}
	if err := s.study.GoTo(id); err != nil {
		return s.state(), err
	}
	return s.changed(), nil
}
