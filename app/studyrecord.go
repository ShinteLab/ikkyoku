package app

// 検討セッションの控え（2026-09-16。Step 1）。
//
// **開発中は再起動が多く、そのたびに積み上げた評価値が消えていた。**
// 中継を追いながら 100 手ぶん解析しても、落とせば全部やり直し。
//
// ⚠️ **これは棋譜ではない。** 棋譜として配る形（KIF）は `core/kifu` が決めるもので、
// **まだ木を持っていない**（ワークスペースの `TODO.md` 1）。ここが持つのは
// **ikkyoku が自分で読み直すためだけの控え**。⚠️ **交換形式にしないこと。**
//
// ⚠️ **棚（`kicho`）とは別の話。** 棚の主キーは `(source, source_id)` なので、
// **中継を撮っている最中は行が作れない**（まだ「棋譜」になっていない）。
// だから解析は**棋譜とは独立した記録**にしてあり、`GameID` は**空でよい**。

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// studyRecordVersion は控えの形の版。
//
// ⚠️ **読めない版は黙って捨てること**（復元しないだけで起動は通る。設計原則3）。
// 控えは「あると嬉しいもの」で、**無いと動かないものにしない。**
const studyRecordVersion = 1

// StudyEvalSeries はエンジン 1 つぶんの点（**木の全部**）。
//
// ⚠️ **`EvalSeries` と似ているが別物。** あちらは**今の経路の点だけ**を折れ線に
// する描画用で、こちらは**枝の点も残らず**持つ。経路で絞って控えると、
// **開き直したときに枝の評価値だけ消えている。**
//
// ⚠️ **エンジンの素性をここに写さないこと**（2026-09-16 に一度入れて外した）。
// exe のパスも名乗った名前も option も**設定（`Config.Engines`）にある**ので、
// **`EngineID` で引けば済む** —— 写すと**同じことが 2 か所に載り、片方だけ古くなる。**
// それが成り立つ条件が **ID を発行して使い回さないこと**で、
// `config.NextEngineID` がそうしてある。
type StudyEvalSeries struct {
	// EngineID は設定の登録 ID（`EngineEntry.ID`）。**素性はここから引く。**
	EngineID string `json:"engineId"`
	// Label は凡例に出ていた名前。
	//
	// ⚠️ **これだけは写す。** 登録を消したあとでも**折れ線に名前が要る**
	// （生の id が凡例に並ぶと、どの線が何なのか読めない）。設定から引けるうちは
	// そちらが勝つので、これは**引けなくなったときの控え**。
	Label  string           `json:"label,omitempty"`
	Points []StudyEvalPoint `json:"points"`
}

// StudyEvalPoint は控える 1 点。
//
// ⚠️ **手数も棋譜手数も指し手の表記も持たない**（2026-09-16 に落とした）。
// **どれも同じ控えの中の木から引ける** —— `ID` が節点を指しているので、
// 手数は節点の手数、指し手は節点の表記そのもの。写すと**同じことが 2 か所に
// 載って食い違いうる**（木は「７六歩」、点は「同歩」というような）。
//
// ⚠️ **残っている 5 つは木から引けないもの**（エンジンが出した答え）。
// `WinRate` と `Label` は**計算し直さない** —— **点は「そのとき何と出たか」の
// 記録**で、あとでポナンザ定数や書式を変えても動かさない。
type StudyEvalPoint struct {
	// ID は手順ツリーの節点（**手数も指し手もここから引く**）。
	ID      int     `json:"id"`
	CP      int     `json:"cp,omitempty"`
	Mate    int     `json:"mate,omitempty"`
	WinRate float64 `json:"winRate"`
	Label   string  `json:"label,omitempty"`
	Depth   int     `json:"depth,omitempty"`
}

// StudyRecord は検討セッション 1 つぶんの控え。
type StudyRecord struct {
	Version int `json:"version"`
	// ID はこの検討の id（**自前で振る**。棚の id とは無関係）。
	//
	// ⚠️ **同一性を棋譜から借りないこと。** 棚の主キーは `(source, source_id)` で、
	// **中継を撮っている最中は決まらない** —— そこに合わせると、
	// 「棋譜になる前は残せない」という行き止まりに入る。
	ID string `json:"id"`
	// GameID は棚（`kicho`）の棋譜 id。**空でよい。**
	//
	// **これがあると、次に同じ棋譜を棚から開いたときに前の検討が戻る**
	// （2026-09-16。Step 2）。⚠️ **空が普通**（撮った 1 局面・貼り付け・
	// URL から取っただけ）—— **棚に入っているのが特別**という向きで扱うこと。
	GameID string `json:"gameId,omitempty"`
	// SavedAt は控えた時刻（Unix 秒）。**復元するのは一番新しいもの。**
	SavedAt int64 `json:"savedAt"`
	// Study は木そのもの（節点の id ごと）。
	Study position.StudySnapshot `json:"study"`
	// Game は対局の素性（対局者・棋戦）。
	//
	// ⚠️ **指し手は落とすこと**（`Moves` は空で控える）。**木のほうが本物**で、
	// 両方持つと**どちらが本当か分からなくなる**うえ、同じ手順を 2 回持つ。
	// 読んでいるのはヘッダ（対局者・手合割）だけ。
	Game position.Game `json:"game"`
	// SourceURL は棋譜の取得元（**URL から読んだときだけ**）。
	SourceURL string `json:"sourceUrl,omitempty"`
	// SourceKey は**出どころの鍵**（2026-09-26。`studykey.go`）。
	//
	// **棚に入っていない検討を同じ棋譜に結び直す手掛かり**（中継カードの
	// 開き直し・保存、貼り付けの登録）。⚠️ **空が普通**（撮った局面）。新規対局と中継を追った手順は
	// 自分の棋譜の鍵（own。2026-12-08。`newOwnKey`）。
	SourceKey string `json:"sourceKey,omitempty"`
	// Card は**入力タブに「自分の棋譜」のカードを出すか**（2026-12-08。`ownkifu.go`）。
	// ⚠️ **立っている控えは `prune` で消さない**（何日もかけて起こす棋譜が上限で消えないように）。
	Card bool `json:"card,omitempty"`
	// Evals は評価値の点（木の全部）。**どのエンジンだったかは `EngineID` で引く。**
	Evals []StudyEvalSeries `json:"evals"`

	// Original は原本の本文（2026-11-19。棋譜・URL・棚から読んだときだけ）。**開き直したときに直しの表を当て直し、
	// ⚠ の行を出すため**（再起動で取り直さなくても直せるように）。⚠️ **交換形式ではない**（読み直すための控え）。
	Original string `json:"original,omitempty"`
	// Fixes は直しの表（⚠️ 手数は原本の手数）。Dismissed は人が外した ikkyoku の指摘。
	Fixes     []position.KifuFix `json:"fixes,omitempty"`
	Dismissed []DismissedFlag    `json:"dismissed,omitempty"`
	// Registered は訂正版を登録したときの本譜の要約（同じ本譜で 2 度登録しない）。
	Registered string `json:"registered,omitempty"`
}

// newSessionID は検討の id を作る。
//
// **日時を頭に置く**のは、控えのファイル名がそのまま並ぶようにするため
// （復元は「一番新しいもの」で、開発中はディレクトリを直接覗く）。
//
// ⚠️ **後ろは時刻から作らないこと**（2026-09-16 にテストが落ちて気づいた）。
// ナノ秒を刻んでも、**続けて根を入れ替えれば同じ値になる**（Windows の時計は
// そこまで細かくない）。同じ id になると**前の検討の控えがそのまま上書きされる**
// ので、ここは乱数で分ける。⚠️ **乱数が取れなくても id を返すこと**
// （控えが作れないより、まず動くほうが大事。設計原則3）。
func newSessionID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%s-%09d", time.Now().Format("20060102-150405"), time.Now().Nanosecond())
	}
	return fmt.Sprintf("%s-%s", time.Now().Format("20060102-150405"), hex.EncodeToString(b[:]))
}

// newSessionLocked は**別の対局が始まったこと**にする（根を入れ替えたとき）。
//
// ⚠️ **`evals.reset()` と必ず一緒に呼ぶこと。** 評価値を捨てるのは
// 「別の対局の話になった」ときだけなので、**片方だけ動かすと控えが混ざる**
// （前の対局の id に新しい木が書き戻る）。
func (s *StudyService) newSessionLocked() {
	s.evals.reset()
	s.session = newSessionID()
	// 棚で人が直した対局者名も捨てる（別の対局の話。読み直すのは `refreshFlags`）。
	s.shelfBlack, s.shelfWhite = "", ""
	// ⚠️ **自分の棋譜のカードも落とす**（2026-12-08）。別の対局の話になったので、立てるのは
	// 呼び出し側（新規対局）が入れ替えたあとで。
	s.card = false
	// ⚠️ **原本と直しの表も捨てる**（2026-11-19。残っていると別の棋譜に当たる）。
	s.fix = kifuFixState{}
}

// sessionRecord は今の検討を控えにする（**まだ採っていなければ false**）。
//
// ⚠️ **公開しない。** 控えの出し入れはフロントの操作ではない。
func (s *StudyService) sessionRecord() (StudyRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil {
		return StudyRecord{}, false
	}
	snap, err := s.study.Snapshot()
	if err != nil {
		// 根が組み上がらない検討は存在しないはず（`Adopt` が断る）。
		log.Warn("検討を控えられませんでした", "error", err)
		return StudyRecord{}, false
	}
	if s.session == "" {
		s.session = newSessionID()
	}
	game := s.game
	// ⚠️ **指し手は落とす**（木が本物。両方持つと必ず割れる）。
	game.Moves = nil
	return StudyRecord{
		Version:   studyRecordVersion,
		ID:        s.session,
		SavedAt:   time.Now().Unix(),
		Study:     snap,
		GameID:    s.gameID,
		Game:      game,
		SourceURL: s.sourceURL,
		SourceKey: s.sourceKey,
		Card:      s.card,
		Evals:     s.evals.all(),

		Original:   s.fix.text,
		Fixes:      append([]position.KifuFix(nil), s.fix.fixes...),
		Dismissed:  append([]DismissedFlag(nil), s.fix.dismissed...),
		Registered: s.fix.registered,
	}, true
}

// restoreSession は控えから検討を戻す（**起動時に 1 回だけ**）。
//
// ⚠️ **既に検討が始まっていたら何もしない。** 起動直後に呼ぶ前提で、
// **人が始めた検討を控えで上書きしない**（それは黙って作業を捨てるのと同じ）。
func (s *StudyService) restoreSession(rec StudyRecord) error {
	study, err := parseSession(rec)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.study != nil {
		s.mu.Unlock()
		return fmt.Errorf("ikkyoku/app: 既に検討が始まっています")
	}
	s.applySessionLocked(rec, study)
	s.mu.Unlock()
	// 棚の棋譜なら指摘を読んでおく（手順リストの ⚑。2026-11-19）。⚠️ **ロックの外で**（棚を読む）。
	s.refreshFlags()
	return nil
}

// adoptSession は控えを**今の検討と入れ替える**（棚から開いたとき）。
//
// ⚠️ **人が「この棋譜を解析する」と言ったのだから入れ替えるのが正しい** ——
// `restoreSession` の門番（既に検討が始まっていたら何もしない）はここには要らない。
// ⚠️ **今の検討は控えに残る**（1 セッション 1 ファイル）ので、消えるわけではない。
// ⚠️ **呼ぶ前に控えを書かせること**（`saveNow`）—— 間引きの幅（3 秒）のあいだに
// 入れ替えると、**直前までの手と評価値が前のセッションから落ちる**。
func (s *StudyService) adoptSession(rec StudyRecord) (StudyState, error) {
	study, err := parseSession(rec)
	if err != nil {
		return s.State(), err
	}
	s.saveNow()
	s.mu.Lock()
	s.applySessionLocked(rec, study)
	s.mu.Unlock()
	// 棚の棋譜なら指摘と人が直した対局者名を読んでおく（2026-12-08。⚠️ **ロックの外で**。棚を読む）。
	s.refreshFlags()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed(), nil
}

// parseSession は控えを読めるかどうかまで見る（**まだ何も入れ替えない**）。
//
// ⚠️ **組み立てが通ってから入れ替えること** —— 途中で落ちると、
// **前の検討も新しい検討も無い状態**になる（`ReloadKifu` と同じ作法）。
func parseSession(rec StudyRecord) (*position.Study, error) {
	if rec.Version != studyRecordVersion {
		return nil, fmt.Errorf("ikkyoku/app: 控えの版が違います: %d", rec.Version)
	}
	return position.RestoreStudy(rec.Study)
}

// applySessionLocked は控えの中身を入れる。**ロックを取った状態で呼ぶこと。**
func (s *StudyService) applySessionLocked(rec StudyRecord, study *position.Study) {
	s.study = study
	s.game = rec.Game
	s.sourceURL = rec.SourceURL
	s.sourceKey = rec.SourceKey
	s.card = rec.Card
	// ⚠️ **自動更新は控えから戻さない**（その場かぎり。開き直すたびに外へ取りに
	// 行き始めると、中継を追っていない日でも通信が走る）。
	s.kifuFollow = false
	s.gameID = rec.GameID
	s.session = rec.ID
	// **原本と直しの表**（2026-11-19）。⚠️ **木は控えのまま**（据え直すのは棋譜を読み直したとき）。
	// 原本が読めなくても検討は戻す（直せなくなるだけ。設計原則3）。
	s.fix = kifuFixState{text: rec.Original, fixes: append([]position.KifuFix(nil), rec.Fixes...),
		dismissed: append([]DismissedFlag(nil), rec.Dismissed...), registered: rec.Registered}
	if rec.Original != "" {
		if o, err := position.ReadOriginal(rec.Original); err == nil {
			if _, _, b, err := o.Build(s.fix.fixes); err == nil {
				s.fix.original = o
				s.fix.built = b
			}
		}
	}
	// ⚠️ **点の手数と指し手は木から引き直す**（控えには入っていない）。
	// **木に無い節点の点は捨てる** —— 描く先が無いので持っていても意味が無い。
	nodes := map[int]position.Node{}
	for _, n := range study.Nodes() {
		nodes[n.ID] = n
	}
	base := 0
	if n := study.Root().MoveNumber; n > 0 {
		base = n - 1
	}
	s.evals.load(rec.Evals, func(id int) (int, int, string, bool) {
		if id == 0 {
			return 0, base, "", true
		}
		n, ok := nodes[id]
		if !ok {
			return 0, 0, "", false
		}
		text := n.Text
		if text == "" {
			text = n.USI
		}
		return n.Number, base + n.Number, text, true
	})
	// ⚠️ **`rev` は進める**（別ウィンドウが描き直せるように）。
	// ⚠️ **ここで `study:changed` は出さない** —— 起動時には聞いている窓が無く、
	// 棚から開くときは呼び出し側（`adoptSession`）が `changed()` を通す。
	s.rev++
}

// saveNow は控えを今すぐ書かせる（`StudyStore` が入れる）。
//
// ⚠️ **ロックを取る前に呼ぶこと**（向こうが `sessionRecord` でロックを取る）。
// ⚠️ **nil でも動くこと**（設計原則3）。
func (s *StudyService) saveNow() {
	s.mu.Lock()
	f := s.save
	s.mu.Unlock()
	if f != nil {
		f()
	}
}
