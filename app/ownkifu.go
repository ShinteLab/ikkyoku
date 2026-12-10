package app

// 自分で起こした棋譜（own。2026-12-08）。
//
// **新規対局と、撮った局面から中継を追って起こした手順を、終局していなくても棋譜タブに
// 入れ、続きを起こしてから保存し直せるようにする。** 制約は `_docs/app-studystore.md` の
// 「自分の棋譜」、画面との約束は `_docs/app-shelf.md` の「自分の棋譜のカード」。
//
//	新規対局 / 中継を追い始めた ─→ own の鍵（`newOwnKey`）＋ カード（`StudyService.card`）
//	入力タブのカード ─ 解析する（OpenOwn）  … 控えから続きを開く（別の棋譜を開いたあとでも）
//	                 ─ 棋譜に保存（SaveOwn）… kicho の `SaveOwn`（upsert）。終局していればカードを外す
//	                 ─ 削除（CloseOwn）     … カードを外すだけ（控えも棚の棋譜も消さない）
//	投了の行の「棋譜に登録」（SaveStudy）     … 自分で起こした検討は SaveOwn と同じ口を通る
//
// ⚠️ **カードの中身は控えから引く**（KIF を持たない）。**控えは棋譜ではない**ので、カードが
// 本文を持つと解析タブの木と食い違う。⚠️ **カードは控えの一覧ではない** —— 載るのは立てたもの
// （新規対局・中継を追い始めた）だけで、保存して終局するか人が閉じれば外れる。

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ShinteLab/core/kifu"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// OwnCard は入力タブの「自分の棋譜」のカード 1 枚（2026-12-08）。
//
// ⚠️ **本文（KIF）を持たない**（控えが本物。保存は `SaveOwn` が控えから作る）。
type OwnCard struct {
	// Key はカードの鍵（own の出どころの鍵。`OpenOwn` / `SaveOwn` / `CloseOwn` に渡す）。
	Key string `json:"key"`
	// Handicap は手合割（**平手は空**。`StudyState.Handicap` と同じ言い方）。
	Handicap string `json:"handicap"`
	// FromPosition は**撮った局面（手合割の初期局面でない局面）が根か**（KIF は盤面図で書く）。
	FromPosition bool `json:"fromPosition"`
	// Event は棋戦名（無ければ空。人がカードで書く。2026-12-10）。**カードの見出しはこれが先**。
	Event string `json:"event"`
	// Black / White は対局者名（無ければ空）。
	Black string `json:"black"`
	White string `json:"white"`
	// First は根までに指された手数（`StudyState.First` と同じ。棋譜の手数は First + Moves）。
	First int `json:"first"`
	// Moves は本譜の手数（**根から**。終局の行は数えない）。
	Moves int `json:"moves"`
	// Ended は本譜が終局で終わっているか（保存するとカードが外れる）。
	Ended bool `json:"ended"`
	// GameID は棋譜タブ（棚）の棋譜 id（**保存したことがあれば**。無ければ空）。
	GameID string `json:"gameId"`
	// SavedAt は控えた時刻（Unix 秒。今開いている検討は今の時刻）。**並びは新しい順。**
	SavedAt int64 `json:"savedAt"`
	// Current は今解析タブで開いている検討か。
	Current bool `json:"current"`
}

// ownCardOf はカードの中身を木と素性から作る。
func ownCardOf(key string, study *position.Study, game position.Game, gameID string, savedAt int64, current bool) OwnCard {
	c := OwnCard{
		Key: key, Handicap: handicapLabel(game.Handicap),
		Event: game.Event, Black: game.Black, White: game.White,
		Moves: len(study.MainLine()), GameID: gameID, SavedAt: savedAt, Current: current,
	}
	if n := study.Root().MoveNumber; n > 0 {
		c.First = n - 1
	}
	end := study.RecordEnd()
	c.Ended = end != 0 && end == mainTipID(study)
	// ⚠️ **判定は `exportKIFLocked` と同じ**（手合割の初期局面でなければ盤面図で書く局面）。
	if start, err := kifu.StartSFEN(strings.TrimSpace(game.Handicap)); err != nil || rootSFEN(study) != start {
		c.FromPosition = true
	}
	return c
}

// ---- StudyService の側（公開しない）----

// ownableLocked は**今の検討が「自分で起こした棋譜」として保存できるか**。
//
// 取得元の URL が無く、直しの表も無く（棋譜を直した検討は訂正版の口）、出どころが own か無い
// （撮った局面・新規対局）。⚠️ **棚から開いた棋譜・貼り付け・URL は対象外**（それぞれの原本がある）。
func (s *StudyService) ownableLocked() bool {
	if s.study == nil || s.sourceURL != "" || s.hasFixesLocked() {
		return false
	}
	if isOwnKey(s.sourceKey) {
		return true
	}
	return s.sourceKey == "" && s.gameID == ""
}

// openOwnCard は**自分で起こした検討なら own の鍵を振ってカードを立てる**（中継を追い始めたとき）。
// 既に立っていれば何もしない。⚠️ **ロックの外で publish する。**
func (s *StudyService) openOwnCard() {
	s.mu.Lock()
	if !s.ownableLocked() || (s.card && isOwnKey(s.sourceKey)) {
		s.mu.Unlock()
		return
	}
	if !isOwnKey(s.sourceKey) {
		s.sourceKey = newOwnKey()
	}
	s.card = true
	key := s.sourceKey
	st := s.changed()
	s.mu.Unlock()
	s.publish(st, nil)
	log.Info("自分の棋譜のカードを作りました", "key", key)
}

// ownKeyForSave は投了の行の登録が**自分の棋譜として保存する検討なら鍵を返す**（そうでなければ空）。
// 鍵が無ければここで振る（撮った局面から起こした棋譜。カードは立てない）。
func (s *StudyService) ownKeyForSave() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ownableLocked() {
		return ""
	}
	if !isOwnKey(s.sourceKey) {
		// ⚠️ **ここでは `changed()` を通さない** —— 保存のあとの `applyOwn` が通す。
		s.sourceKey = newOwnKey()
	}
	return s.sourceKey
}

// ownCardNow は今の検討のカード（own の鍵でなければ key は空、カードが立っていなければ ok は偽）。
func (s *StudyService) ownCardNow() (card OwnCard, key string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil || !isOwnKey(s.sourceKey) {
		return OwnCard{}, "", false
	}
	if !s.card {
		return OwnCard{}, s.sourceKey, false
	}
	return ownCardOf(s.sourceKey, s.study, s.game, s.gameID, time.Now().Unix(), true), s.sourceKey, true
}

// ownExport は**今の検討が key なら**本譜を KIF にする（current が偽なら今の検討ではない）。
func (s *StudyService) ownExport(key string) (text string, ended, current bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil || s.sourceKey != key {
		return "", false, false, nil
	}
	text, err = s.exportKIFLocked()
	return text, s.endedOnMainLocked(), true, err
}

// ownState は**今の検討が key なら**その状態を返す。
func (s *StudyService) ownState(key string) (StudyState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.study == nil || s.sourceKey != key {
		return StudyState{}, false
	}
	return s.state(), true
}

// applyOwn は**今の検討が key なら** fn で書き換えて知らせる（違えば false。控えのファイルの側は
// `StudyStore.updateOwn`）。⚠️ **ロックの外で publish する。**
func (s *StudyService) applyOwn(key string, fn func()) bool {
	s.mu.Lock()
	if s.study == nil || s.sourceKey != key {
		s.mu.Unlock()
		return false
	}
	fn()
	st := s.changed()
	s.mu.Unlock()
	s.publish(st, nil)
	return true
}

// exportRecordKIF は**控えから**本譜を KIF にする（今開いていない自分の棋譜を保存するとき）。
//
// ⚠️ **KIF の組み立てを別に書かない** —— 一時的な検討に入れて `exportKIFLocked` を通す
// （今の検討を保存するときと同じ規則：盤面図・終局の行・消費時間）。
func exportRecordKIF(rec StudyRecord) (text string, ended bool, err error) {
	study, err := parseSession(rec)
	if err != nil {
		return "", false, err
	}
	tmp := &StudyService{study: study, game: rec.Game}
	tmp.mu.Lock()
	defer tmp.mu.Unlock()
	text, err = tmp.exportKIFLocked()
	return text, tmp.endedOnMainLocked(), err
}

// ---- StudyStore の側 ----

// cardFiles はカードが立っている控えのファイル名（`prune` が消さないもの）。
func (t *StudyStore) cardFiles() map[string]bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.index()
	out := map[string]bool{}
	for key, on := range t.cards {
		if name := t.keys[key]; on && name != "" {
			out[name] = true
		}
	}
	return out
}

// readRecord は控えを 1 つ読む。
func (t *StudyStore) readRecord(name string) (StudyRecord, error) {
	var rec StudyRecord
	body, err := os.ReadFile(filepath.Join(t.dir, name))
	if err != nil {
		return rec, err
	}
	err = json.Unmarshal(body, &rec)
	return rec, err
}

// ownRecords はカードが立っている自分の棋譜の控えを読む（読めないものは飛ばす）。
func (t *StudyStore) ownRecords() []StudyRecord {
	t.mu.Lock()
	t.index()
	var names []string
	for key, on := range t.cards {
		if name := t.keys[key]; on && name != "" && isOwnKey(key) {
			names = append(names, name)
		}
	}
	t.mu.Unlock()
	out := make([]StudyRecord, 0, len(names))
	for _, n := range names {
		rec, err := t.readRecord(n)
		if err != nil {
			log.Warn("自分の棋譜の控えが読めませんでした", "name", n, "error", err)
			continue
		}
		out = append(out, rec)
	}
	return out
}

// ownRecord は鍵の控えを読む（無ければ false）。
func (t *StudyStore) ownRecord(key string) (StudyRecord, bool) {
	t.mu.Lock()
	t.index()
	name := t.keys[key]
	t.mu.Unlock()
	if name == "" {
		return StudyRecord{}, false
	}
	rec, err := t.readRecord(name)
	if err != nil {
		log.Warn("自分の棋譜の控えが読めませんでした", "name", name, "error", err)
		return StudyRecord{}, false
	}
	return rec, true
}

// updateOwn は**今開いていない**自分の棋譜の控えを書き直す（カードを外す・棚の id を結ぶ）。
//
// ⚠️ **今開いている検討のファイルは書き直さない**（`LinkGame` と同じ。次の自動保存と
// 上書きし合う）。今の検討は `StudyService.applyOwn` の担当。
func (t *StudyStore) updateOwn(key string, fn func(*StudyRecord)) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.index()
	name := t.keys[key]
	if name == "" {
		return errors.New("この棋譜の控えが見つかりません")
	}
	rec, err := t.readRecord(name)
	if err != nil {
		return fmt.Errorf("この棋譜の控えが読めません: %w", err)
	}
	if rec.ID == t.svc.currentSession() {
		return errors.New("今開いている検討です")
	}
	fn(&rec)
	out, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := t.write(rec.ID, out); err != nil {
		return fmt.Errorf("控えを書き直せませんでした: %w", err)
	}
	t.cards[key] = rec.Card
	if rec.GameID != "" {
		t.games[rec.GameID] = name
	}
	return nil
}

// ---- KifuService の公開メソッド（フロントの API）----

// OwnCards は入力タブの「自分の棋譜」のカードを**新しい順**に返す（2026-12-08）。
//
// 今の検討は生の状態から、それ以外は控えから作る。⚠️ **棚が開けていなくても返す**
// （カードは控えの持ち物。棚が要るのは保存だけ。設計原則3）。
func (s *KifuService) OwnCards() ([]OwnCard, error) {
	cards := []OwnCard{}
	cur, curKey, ok := s.study.ownCardNow()
	if ok {
		cards = append(cards, cur)
	}
	if s.Store != nil {
		for _, rec := range s.Store.ownRecords() {
			// ⚠️ **今の検討は生の状態が勝つ**（控えは 3 秒ぶん古いうえ、閉じたばかりのカードが残っている）。
			if rec.SourceKey == curKey {
				continue
			}
			study, err := parseSession(rec)
			if err != nil {
				log.Warn("自分の棋譜の控えが読めませんでした", "key", rec.SourceKey, "error", err)
				continue
			}
			cards = append(cards, ownCardOf(rec.SourceKey, study, rec.Game, rec.GameID, rec.SavedAt, false))
		}
	}
	sort.SliceStable(cards, func(i, j int) bool { return cards[i].SavedAt > cards[j].SavedAt })
	return cards, nil
}

// OpenOwn は自分の棋譜のカードの「解析する」（2026-12-08）。**控えから続きを開く**（枝も評価値も戻る）。
//
// 今開いている検討なら入れ替えずにそのまま返す。
func (s *KifuService) OpenOwn(key string) (KifuLoad, error) {
	if !isOwnKey(key) {
		return KifuLoad{State: s.study.State()}, errors.New("自分の棋譜の鍵ではありません")
	}
	if st, ok := s.study.ownState(key); ok {
		return KifuLoad{State: st, Summary: "解析タブで開いている棋譜です"}, nil
	}
	if s.Store == nil {
		return KifuLoad{State: s.study.State()}, errors.New("検討の控えが使えないので開けません")
	}
	st, ok := s.Store.RestoreKey(key)
	if !ok {
		return KifuLoad{State: s.study.State()}, errors.New("この棋譜の控えが見つかりませんでした")
	}
	// ⚠️ **別の窓にも知らせる**（`RestoreKey` は知らせない）。
	s.study.publish(st, nil)
	return KifuLoad{State: st, Summary: "自分の棋譜の続きを開きました"}, nil
}

// SaveOwn は自分の棋譜を棋譜タブ（棚）に入れる・入れ直す（2026-12-08。カードの「棋譜に保存」と
// 投了の行の「棋譜に登録」）。
//
// ⚠️ **終局していなくても保存できる**（中継は終局まで追わないのが普通で、投了を押すと勝敗を
// でっち上げることになる）。**同じ鍵なら保存し直しても棚は 1 件のまま**（kicho の `SaveOwn`）。
// 今の検討なら生の状態から、そうでなければ控えから KIF を作る（⚠️ **解析タブは触らない**）。
// 保存したら棚の id を結び、**終局していればカードを外す**（もう起こし足すものが無い）。
func (s *KifuService) SaveOwn(key string) (GameSummary, error) {
	id, ok := ownIDOf(key)
	if !ok {
		return GameSummary{}, errors.New("自分の棋譜の鍵ではありません")
	}
	text, ended, current, err := s.study.ownExport(key)
	if err != nil {
		return GameSummary{}, err
	}
	if !current {
		if s.Store == nil {
			return GameSummary{}, errors.New("検討の控えが使えないので保存できません")
		}
		rec, found := s.Store.ownRecord(key)
		if !found {
			return GameSummary{}, errors.New("この棋譜の控えが見つかりませんでした")
		}
		if text, ended, err = exportRecordKIF(rec); err != nil {
			return GameSummary{}, err
		}
	}
	lib, err := s.library()
	if err != nil {
		return GameSummary{}, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()
	rec, err := lib.SaveOwn(ctx, id, text)
	if err != nil {
		return GameSummary{}, describeKifuError(err)
	}
	link := func(gameID *string, card *bool) {
		*gameID = rec.ID
		if ended {
			*card = false
		}
	}
	if s.study.applyOwn(key, func() { link(&s.study.gameID, &s.study.card) }) {
		// ⚠️ **すぐ書かせる** —— 書かないと索引に載らず、直後に棋譜タブから開いても続きが出ない。
		s.study.saveNow()
	} else if s.Store != nil {
		if err := s.Store.updateOwn(key, func(r *StudyRecord) { link(&r.GameID, &r.Card) }); err != nil {
			// ⚠️ **結べなくても保存は成功のまま**（設計原則3）。
			log.Warn("自分の棋譜の控えに棋譜タブの棋譜を結べませんでした", "key", key, "error", err)
		}
	}
	log.Info("自分の棋譜を棋譜タブに保存しました", "id", rec.ID, "moves", rec.Moves, "ended", ended)
	return toSummary(rec), nil
}

// OwnInfo は自分の棋譜のカードで人が書く欄（2026-12-10。`SetOwnInfo`）。
//
// ⚠️ **全部の欄をまとめて書く口**（空の欄は「無し」に戻る）。画面は触らない欄も今の値を入れて渡すこと。
type OwnInfo struct {
	Event string `json:"event"`
	Black string `json:"black"`
	White string `json:"white"`
}

// SetOwnInfo は自分の棋譜のカードの棋戦名・対局者名を書く（2026-12-10）。
//
// **撮った局面から起こした棋譜は名前が無く、カードが並ぶと見分けがつかない**ので、人が書く。
// 書くのは検討の素性（`position.Game`。KIF の見出し）で、**次に「棋譜に保存」したときに
// 棋譜タブにも入る**（保存し直すまで棋譜タブの行は変わらない）。前後の空白は落とす。
// 今の検討なら生の状態を、そうでなければ控えを書き直す（⚠️ **解析タブは触らない**）。
func (s *KifuService) SetOwnInfo(key string, info OwnInfo) error {
	if !isOwnKey(key) {
		return errors.New("自分の棋譜の鍵ではありません")
	}
	set := func(g *position.Game) {
		g.Event = strings.TrimSpace(info.Event)
		g.Black = strings.TrimSpace(info.Black)
		g.White = strings.TrimSpace(info.White)
	}
	if s.study.applyOwn(key, func() { set(&s.study.game) }) {
		s.study.saveNow()
		return nil
	}
	if s.Store == nil {
		return errors.New("検討の控えが使えないので書けません")
	}
	return s.Store.updateOwn(key, func(r *StudyRecord) { set(&r.Game) })
}

// CloseOwn は自分の棋譜のカードの「削除」（2026-12-08）。
//
// ⚠️ **外すのはカードだけ。控えも棚の棋譜も消さない**（保存していれば棋譜タブの「解析する」で
// 続きが開く）。
func (s *KifuService) CloseOwn(key string) error {
	if !isOwnKey(key) {
		return errors.New("自分の棋譜の鍵ではありません")
	}
	if s.study.applyOwn(key, func() { s.study.card = false }) {
		s.study.saveNow()
		return nil
	}
	if s.Store == nil {
		return errors.New("検討の控えが使えないので閉じられません")
	}
	return s.Store.updateOwn(key, func(r *StudyRecord) { r.Card = false })
}
