package app

// URL から読んだ棋譜を取り直す（`ReloadKifu` / `FollowKifu` / `SetKifuFollow`）。
// 2026-12-06 に studyservice.go から分けた。⚠️ 食い違ったところから先だけを差し替える判断は `mergeReloadLocked` の 1 か所。

import (
	"context"
	"fmt"

	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// ReloadKifu は取得元の URL から棋譜を取り直して、**URL の側を正**にする
// （解析タブの手順の見出しの「再読み込み」。2026-08-13）。
//
// 中継の .kif は 1 手進むたびに書き換わるので、**同じ URL をもう一度読んで
// 手順を最新にする**のがこの口。⚠️ **入力タブから読み直させないこと** ——
// あちらを通ると `LoadKifu` が根ごと入れ替えるので、**評価値が全部消える。**
//
// # 何を残して何を捨てるか
//
// **食い違ったところから先だけを差し替える。**
//
//	根が違う                … 別の対局なので全部捨てる（`LoadKifu` と同じ）
//	手順の頭が一致している    … 一致している範囲の**解析結果はそのまま残す**
//	途中から食い違う          … **その先は捨てて URL のものにする**（URL が正）
//
// ⚠️ **「捨てる」で済んでいるのは分岐ツリーがまだ無いから。** 木が入ったら、
// ここは**捨てるのではなく別の枝として残す**ことになる（`TODO.md` の「本譜のロック」。
// 本譜は URL が更新し続け、分岐は手入力、という使い方が一番よくある）。
// **そのときに直す場所はここ 1 か所**にしてある。
//
// ⚠️ **食い違いが無ければ `dropAfter` を呼ばないこと。** あれは世代（epoch）を
// 進めるので、**走っている解析の途中経過が捨てられる**（1 手進むたびに
// 再読み込みする使い方では、毎回それが起きる）。
func (s *StudyService) ReloadKifu() (KifuLoad, error) {
	return s.reloadKifu(false)
}

// FollowKifu は**自動更新の 1 回ぶん**（2026-09-26）。取り直しは `ReloadKifu` と
// 同じで、違うのは**本譜の先端を見ていたなら、伸びた先の先端へ付いていく**ことだけ
// （`tail -f` と同じ。中継を画像で追う `FollowAuto` と同じ約束）。
//
// ⚠️ **先端を見ていないなら動かさない。** 戻って検討している最中に飛ばされると、
// **中継が進むたびに読んでいた枝から引き剥がされる**（`TODO.md`「本譜のロック」の
// 「今見ている場所を勝手に動かさない」）。
//
// ⚠️ **`advance` を偽にして呼ぶのは連続解析が走っているとき**（フロントが決める）。
// あちらが局面を 1 手ずつ動かしているので、横から動かすと**解析を打ち切り合う**。
// 取り直すだけなら見ている位置は動かないので、手順は伸ばしておく。
//
// ⚠️ **終局まで載ったら自動更新を切る**（投了のあとは伸びない。サーバを叩き続けない）。
func (s *StudyService) FollowKifu(advance bool) (KifuLoad, error) {
	return s.reloadKifu(advance)
}

// SetKifuFollow は自動更新の入切（2026-09-26。手順の見出しの自動更新のアイコン）。
//
// ⚠️ **ここは入切を覚えるだけで、取りに行かない。** 刻むのはフロント
// （`FollowKifu` を呼ぶ）。⚠️ **URL から読んでいない局面では入れられない**
// （取り直す先が無い）。
func (s *StudyService) SetKifuFollow(on bool) (st StudyState, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO）。
	// **切り離した窓のアイコンもこれで揃う。**
	defer func() { s.publish(st, err) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if on && (s.study == nil || s.sourceURL == "") {
		return s.state(), fmt.Errorf("この局面は URL から読み込んだものではないので、自動更新できません")
	}
	if s.kifuFollow == on {
		return s.state(), nil
	}
	s.kifuFollow = on
	log.Info("棋譜の自動更新", "on", on, "url", s.sourceURL)
	// ⚠️ **`changed` ではなく版だけ進める** —— 控え（`markDirty`）に書く中身は
	// 何も変わっていない。版を進めないと、`study:changed` を受けた窓が
	// 「既に描いた版」として捨てる。
	s.rev++
	return s.state(), nil
}

// reloadKifu は `ReloadKifu` と `FollowKifu` の本体。
func (s *StudyService) reloadKifu(advance bool) (load KifuLoad, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(load.State, err) }()

	s.mu.Lock()
	url := s.sourceURL
	s.mu.Unlock()
	if url == "" {
		return KifuLoad{State: s.State()},
			fmt.Errorf("この局面は URL から読み込んだものではないので、取り直せません")
	}

	// ⚠️ **据え直しでも根が違えば別のセッションになる**（`mergeReloadLocked`）ので、
	// ここでも先に書かせること。
	s.saveNow()

	ctx, cancel := context.WithTimeout(context.Background(), kifuFetchTimeout)
	defer cancel()
	got, err := fetchKIF(ctx, url)
	if err != nil {
		return KifuLoad{State: s.State()}, err
	}
	// ⚠️ **取れなかった / 読めなかったときは今の手順を壊さないこと。**
	// 組み立てが通ってから初めて入れ替える。⚠️ **直しの表を当ててから据え直す**（2026-11-19。当てないと
	// 盤に当たる誤記の直しが枝へ押し戻される）。
	s.mu.Lock()
	fixes := append([]position.KifuFix(nil), s.fix.fixes...)
	s.mu.Unlock()
	o, study, k, b, err := readOriginal(got.Text, fixes)
	if err != nil {
		return KifuLoad{State: s.State()}, err
	}
	// ⚠️ **返す状態もこちらで描き直したものにする**（この defer は publish より先に走る）。
	defer func() {
		if err == nil {
			load.State = s.afterKifuRead()
		}
	}()

	s.mu.Lock()
	// ⚠️ **取りに行っているあいだに別の局面へ入れ替わっていたら据えないこと**
	// （2026-09-26）。取得は数秒かかり、**自動更新は人が見ていないところで
	// 走る** —— 撮った局面を採った直後に古い取得が返ってくると、根が違うので
	// `mergeReloadLocked` が**木ごと入れ替えて、採った局面を消す。**
	if s.sourceURL != url {
		st := s.state()
		s.mu.Unlock()
		return KifuLoad{State: st},
			fmt.Errorf("取り直しているあいだに別の局面に入れ替わったので、取り直した棋譜は使いませんでした")
	}
	// **先端を見ていたか**は据え直す前に見る（据え直すと先端が動く）。
	// ⚠️ **取りに行く前ではなく、ここで見ること** —— 取っているあいだに
	// 人が手順を押していたら、そちらが今の意思。
	atTip := s.study != nil && s.study.CurrentID() == mainTipID(s.study)
	graft := s.mergeReloadLocked(study)
	s.game = k.Game
	s.fix.original, s.fix.text = o, got.Text
	dropped := s.takeBuiltLocked(b)
	key := s.sourceKey
	followed := false
	if advance && s.kifuFollow && atTip && graft.Added > 0 {
		if id, _, e := s.study.MainTip(); e == nil && s.study.GoTo(id) == nil {
			followed = true
		}
	}
	stopped := false
	if s.kifuFollow && s.study.RecordEnd() != 0 {
		// **終局まで載った。** これ以上伸びないので追うのをやめる。
		s.kifuFollow = false
		stopped = true
	}
	st := s.changed()
	s.mu.Unlock()

	summary := kifuSummary(k) + fmt.Sprintf("（%s）", got.Encoding)
	note := k.Note
	var stopNote string
	if stopped {
		stopNote = "終局まで載ったので自動更新を止めました"
	}
	for _, msg := range []string{graft.Note, reloadNote(graft), dropped, stopNote} {
		if msg == "" {
			continue
		}
		if note == "" {
			note = msg
		} else {
			note += "／" + msg
		}
	}
	log.Info("棋譜を取り直しました", "url", got.URL, "moves", k.Loaded,
		"kept", graft.Kept, "added", graft.Added, "movedAt", graft.MovedAt,
		"auto", advance, "followed", followed)
	// 入力タブのカードにも知らせる（2026-11-18）。**本譜が変わったときだけ**（伸びた・差し替わった・終局した）。
	if graft.Added > 0 || graft.MovedAt > 0 || stopped {
		s.emitKifuReloaded(key, k.Loaded)
	}
	return KifuLoad{State: st, Summary: summary, Note: note,
		Added: graft.Added, Followed: followed}, nil
}

// KifuReloadedEvent は解析タブが URL から棋譜を取り直して本譜が変わったことを知らせるイベントの名前
// （2026-11-18。中身は `KifuReloaded`）。
//
// **入力タブのカードを解析タブに付いていかせるため**（40 手で解析を始めて自動更新で 60 手まで
// 進んでも、カードが 40 手のままにならないように）。受けたカードは自分で取り直す（`KifuService.Refresh`）。
// ⚠️ **取り直した本文をここで渡さないこと** —— カードの中身は取得元ごとに kicho が組み立てる
// （読売は KIF を組み立てる）ので、解析タブが読んだ本文とは作りが違いうる。カードは自分の口で取る。
const KifuReloadedEvent = "kifu:reloaded"

// KifuReloaded は `kifu:reloaded` の中身。⚠️ **bindings には出ない**（フロントで形を手書きしている。
// json タグを変えたら `fetchcards.ts` も直すこと）。
type KifuReloaded struct {
	// Source / SourceID はカードの鍵（kicho の取得元と棋譜 ID）。
	Source   string `json:"source"`
	SourceID string `json:"sourceId"`
	// Moves は取り直した棋譜の手数（ログと画面の参考。カードは自分で取り直した値を出す）。
	Moves int `json:"moves"`
}

// emitKifuReloaded は `kifu:reloaded` を出す。⚠️ **ロックの外で呼ぶこと**（先はフロント）。
// 取得元の鍵が無い（貼り付けた棋譜など）なら何もしない。
func (s *StudyService) emitKifuReloaded(key string, moves int) {
	source, sourceID, ok := splitSourceKey(key)
	if !ok || s.Emit == nil {
		return
	}
	s.Emit(KifuReloadedEvent, KifuReloaded{Source: source, SourceID: sourceID, Moves: moves})
}

// graftKifu は手元の KIF を**今の木に据え直す**（棚から前の検討を開いたとき）。
//
// ⚠️ **`ReloadKifu` との違いは取りに行かないことだけ。** 棚の行には KIF 本文が
// あるので、URL を叩く理由が無い。据え直しの規約（枝を捨てない・見ている位置を
// 動かさない・本譜が入れ替わったら断る）は**あちらと同じものを通す**。
//
// ⚠️ **公開しない** —— フロントから任意の KIF を今の木に混ぜられると、
// 「今の手順がどこから来たか」が追えなくなる。
func (s *StudyService) graftKifu(text string) (load KifuLoad, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO）。
	defer func() { s.publish(load.State, err) }()

	// ⚠️ **据え直しでも根が違えば別のセッションになる**（`mergeReloadLocked`）。
	s.saveNow()

	// ⚠️ **読めなかったときは今の手順を壊さないこと**（`ReloadKifu` と同じ）。
	// ⚠️ **直しの表を当ててから据え直す**（控えから戻した表。2026-11-19）。
	s.mu.Lock()
	fixes := append([]position.KifuFix(nil), s.fix.fixes...)
	s.mu.Unlock()
	o, study, k, b, err := readOriginal(text, fixes)
	if err != nil {
		return KifuLoad{State: s.State()}, err
	}
	// ⚠️ **返す状態もこちらで描き直したものにする**（この defer は publish より先に走る）。
	defer func() {
		if err == nil {
			load.State = s.afterKifuRead()
		}
	}()

	s.mu.Lock()
	graft := s.mergeReloadLocked(study)
	s.game = k.Game
	s.fix.original, s.fix.text = o, text
	dropped := s.takeBuiltLocked(b)
	st := s.changed()
	s.mu.Unlock()

	note := k.Note
	for _, msg := range []string{graft.Note, reloadNote(graft), dropped} {
		if msg == "" {
			continue
		}
		if note == "" {
			note = msg
		} else {
			note += "／" + msg
		}
	}
	log.Info("前の検討に棋譜を据え直しました",
		"moves", k.Loaded, "kept", graft.Kept, "added", graft.Added, "movedAt", graft.MovedAt)
	return KifuLoad{State: st, Summary: kifuSummary(k), Note: note}, nil
}

// reloadNote は取り直しで**本譜が入れ替わった**ことの断り（入れ替わっていなければ空）。
//
// **黙って据え替えない。** 自分で指していた手が本譜から外れるので、どこからかを出す。
//
// ⚠️ **手が増えただけのときは何も言わない。** 中継が進めば毎回増えるので、
// 毎回断ると読み飛ばされる（**本当に読んでほしいのは押しのけたとき**）。
func reloadNote(g position.GraftResult) string {
	if g.MovedAt == 0 {
		return ""
	}
	return fmt.Sprintf("%d手目から棋譜のものにしました（それまでの手順は枝として残ります）",
		g.MovedAt)
}

// mergeReloadLocked は取り直した棋譜を**今の木に据え直す**（`position.Study.Graft`）。
//
// ⚠️ **木ごと入れ替えないこと**（2026-08-13。枝が入るまではそうしていた）。
// 入れ替えると**ユーザーが足した検討が中継の 1 手ごとに消える** ——
// `TODO.md`「本譜のロック」の「本譜は URL が更新し続け、分岐は手入力」が
// 一番よくある使い方なので、ここが消すと使い物にならない。
//
// **ロックを取った状態で呼ぶこと。**
func (s *StudyService) mergeReloadLocked(next *position.Study) position.GraftResult {
	// ⚠️ **組み上がらなかった側は「違う」に倒す**（両方空を一致と読まないこと）。
	if s.study == nil || rootSFEN(s.study) == "" || rootSFEN(s.study) != rootSFEN(next) {
		// **別の対局**（あるいは初回）。木ごと入れ替えて折れ線も捨てる。
		s.study = next
		s.newSessionLocked()
		return position.GraftResult{}
	}
	// **見ている位置は動かさない**（2026-08-19。以前は「最後の手を見ていたなら
	// 伸びた先の最後まで進める」だった）。⚠️ **戻さないこと** —— あの判定は
	// **深さ**（`Ply() >= len(MainLine())`）でしか「最後の手か」を見ておらず、
	// **枝は本譜より深くなり得る**ので、**枝を見ている最中に取り直すと本譜の
	// 終わりへ飛ばされていた**（実測で踏んだ）。据え直しでは節点が 1 つも
	// 消えないので、**取り直す前に選んでいた手はそのまま生きている。**
	//
	// ⚠️ **そのぶん中継を追うときは、取り直したあと自分で最終手へ移ること**
	// （十字キーの下か手順リスト）。**「今の局面が見たい」を勝手に決めない**
	// ——どこを見ているかはユーザーが選んだ状態で、取り直しはあくまで
	// **URL の側を正にする**操作。
	got := s.study.Graft(next.MainLine())
	// **消費時間とコメントも棋譜の側から写す**（2026-10-04）。`Graft` は手しか
	// 受け取らないので、写さないと**自動更新で増えた手だけ時間が出ない。**
	s.study.TakeNotes(next)
	// **終局まで載ったなら、そこが対局の終わり**（2026-09-16）。
	//
	// ⚠️ **据え直した側の id は使えない**（別の木の番号）。本譜の先端が
	// そのまま対局の終わりなので、こちらの木で引き直す。
	// ⚠️ **終わっていなければ触らないこと** —— 中継は 1 手進むたびにここを
	// 通るので、**毎回 0 に戻すと投了図以下の印が出たり消えたりする。**
	if next.RecordEnd() != 0 {
		if id, _, err := s.study.MainTip(); err == nil {
			s.study.SetRecordEnd(id, next.RecordEndMark())
		}
	}
	return got
}
