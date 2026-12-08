package app

// 検討の控えをディスクに置く側（2026-09-16。Step 1）。
//
// **1 セッション 1 ファイル**（`<検討の id>.json`）。⚠️ **一覧 UI も管理機能も
// 作らない** —— 索引は棋譜タブ（棚）が持つ予定で、ここは
// **「前回の続きを戻す」**のためだけの置き場（`_docs/design-position.md`「永続化は前提にしない」）。
//
// ⚠️ **控えはおまけ。** 書けなくても読めなくても**解析は今までどおり動く**
// （設計原則3）。**エラーで起動を止めないこと。**

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ShinteLab/ikkyoku/log"
)

// studyStoreDebounce は控えを書くまでの間（**間引き**）。
//
// ⚠️ **1 回ごとに書かないこと。** `analyze:info` は**深さが進むたびに、しかも
// エンジンの数だけ**届くので、そのまま書くと 1 手のあいだに何十回も書く。
// ⚠️ **長くしすぎないこと** —— ここが「落ちたら失う幅」そのもの。
const studyStoreDebounce = 3 * time.Second

// studyStoreKeep は残す控えの数（古いものから消す）。
//
// ⚠️ **管理機能ではなく、溜まりすぎないための上限。** 撮って解析するたびに
// 1 ファイル増えるので、上限が無いと開発中だけで数千になる。
const studyStoreKeep = 200

// StudyStore は検討の控えの読み書き。
//
// ⚠️ **`StudyService` の公開メソッドを増やさないために別の型にしてある。**
// Service の公開メソッドは**そのままフロントの API**（bindings）になるので、
// 控えの出し入れのような**フロントが呼ばないもの**を生やせない。
type StudyStore struct {
	dir string
	svc *StudyService

	wake   chan struct{}
	done   chan struct{}
	closed chan struct{}
	once   sync.Once

	// last は最後に書いた中身（**控えた時刻を除いたもの**）。
	//
	// ⚠️ **時刻を含めて比べないこと** —— 毎回違う値になるので、
	// **何も変わっていなくても書き続ける**ことになる。
	last []byte

	// mu は索引を守る（**`StudyService` のロックとは別物**）。
	mu sync.Mutex
	// games は棚の棋譜 id → 一番新しい控えのファイル名（2026-09-16。Step 2）。
	//
	// **棋譜タブの「解析する」で前の検討を開くときに引く。**
	// ⚠️ **棚に入っていない検討は載らない**（`GameID` が空）。**それが普通**で、
	// 棚に入っているほうが特別。
	games map[string]string
	// keys は出どころの鍵 → 一番新しい控えのファイル名（2026-09-26。`studykey.go`）。
	//
	// **棚に入っていない検討を引くための索引**（中継カードの開き直し・保存、
	// 貼り付けの登録）。⚠️ **撮った局面は載らない**（鍵が無い）。新規対局と中継を追った手順は
	// 自分の棋譜の鍵（own。2026-12-08）で載る。
	keys map[string]string
	// cards は出どころの鍵 → **その鍵の一番新しい控えにカードが立っているか**（2026-12-08。`ownkifu.go`）。
	//
	// 入力タブの「自分の棋譜」のカードを並べる索引。⚠️ **控えの一覧 UI ではない** —— 載るのは
	// 新規対局と中継を追って起こした手順のうち、保存して終局するか人が閉じるまでのものだけ。
	cards map[string]bool
	// indexed は索引を組んだか（**一度だけ全部読む**）。
	indexed bool
}

// NewStudyStore は控えの置き場を用意する（**ディレクトリはまだ作らない**）。
func NewStudyStore(dir string, svc *StudyService) *StudyStore {
	return &StudyStore{
		dir:    dir,
		svc:    svc,
		wake:   make(chan struct{}, 1),
		done:   make(chan struct{}),
		closed: make(chan struct{}),
	}
}

// Start は自動保存を始める（`StudyService` に 2 つの口を差す）。
//
// ⚠️ **`Restore` のあとに呼ぶこと。** 先に始めると、**復元する前の空の状態を
// 控えに書いてしまう**（そのまま前回の控えが消える、ではないが余計な 1 本が増える）。
func (t *StudyStore) Start() {
	t.svc.mu.Lock()
	t.svc.dirty = t.mark
	// ⚠️ **今すぐ書かせる口も差すこと。** セッションを入れ替える前にこれを
	// 通さないと、**間引きの幅（3 秒）のぶんが前のセッションから落ちる。**
	t.svc.save = t.flush
	// 出どころの鍵が同じ控えを開く口（2026-09-26）。
	t.svc.resume = t.RestoreKey
	t.svc.mu.Unlock()
	go t.loop()
}

// mark は「書き直す必要がある」を受ける口。
//
// ⚠️ **待たないこと**（`StudyService` のロックを持ったまま呼ばれる）。
// 詰まっているなら既に知らせは立っているので、落としてよい。
func (t *StudyStore) mark() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// Close は**最後にもう 1 回書いて**終わる。
//
// ⚠️ **ここで書かないと、最後の数秒が落ちる**（間引いている幅のぶん）。
func (t *StudyStore) Close() error {
	t.once.Do(func() {
		close(t.done)
		<-t.closed
		t.markClosedEmpty()
	})
	return nil
}

// studyStoreClosedEmpty は「**解析タブが空のまま終わった**」の印のファイル名（2026-12-06）。
// ⚠️ **`.json` にしないこと**（`list` が控えとして数える）。
const studyStoreClosedEmpty = "closed-empty"

// markClosedEmpty は終わるときに、解析タブが空なら印を置き、局面があれば印を消す（2026-12-06）。
//
// **「解析を閉じる」（`StudyService.Clear`）で空にして終えたら、次の起動で前の検討を開かない**ため。
// 空にしても控えは消さない（その棋譜を開き直せば続きが出る）ので、印が無いと `Restore` が
// **一番新しい控え＝閉じたはずの検討**をまた開く。
// ⚠️ **控えを消して代わりにしないこと**（開き直しで続きが出なくなる）。
// ⚠️ **置けなくても止めない**（設計原則3。次の起動で前の検討が開くだけ）。
func (t *StudyStore) markClosedEmpty() {
	path := filepath.Join(t.dir, studyStoreClosedEmpty)
	if _, ok := t.svc.sessionRecord(); ok {
		t.clearClosedEmpty()
		return
	}
	// 控えの置き場がまだ無いなら、戻すものも無い（作らない）。
	if _, err := os.Stat(t.dir); err != nil {
		return
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		log.Warn("解析タブを閉じたことを控えられませんでした", "path", path, "error", err)
	}
}

// clearClosedEmpty は「空のまま終わった」の印を消す（無ければ何もしない）。
func (t *StudyStore) clearClosedEmpty() {
	path := filepath.Join(t.dir, studyStoreClosedEmpty)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		log.Warn("解析タブを閉じた印を消せませんでした", "path", path, "error", err)
	}
}

func (t *StudyStore) loop() {
	defer close(t.closed)
	for {
		select {
		case <-t.done:
			t.flush()
			return
		case <-t.wake:
			timer := time.NewTimer(studyStoreDebounce)
			select {
			case <-timer.C:
			case <-t.done:
				timer.Stop()
				t.flush()
				return
			}
			// ⚠️ **待っているあいだに来た知らせはここで落とす**（これから書く
			// ぶんに含まれる）。**書いている最中に来たものは残る**ので、
			// 次の周でもう 1 回書かれる。
			select {
			case <-t.wake:
			default:
			}
			t.flush()
		}
	}
}

// flush は今の検討を 1 ファイルに書く（**変わっていなければ書かない**）。
func (t *StudyStore) flush() {
	rec, ok := t.svc.sessionRecord()
	if !ok {
		return
	}
	// ⚠️ **時刻を抜いて比べること**（毎回違う値なので、含めると必ず「変わった」）。
	rec.SavedAt = 0
	body, err := json.Marshal(rec)
	if err != nil {
		log.Warn("検討の控えを組み立てられませんでした", "error", err)
		return
	}
	if string(body) == string(t.last) {
		return
	}
	rec.SavedAt = time.Now().Unix()
	out, err := json.Marshal(rec)
	if err != nil {
		log.Warn("検討の控えを組み立てられませんでした", "error", err)
		return
	}
	if err := t.write(rec.ID, out); err != nil {
		// ⚠️ **止めないこと**（設計原則3）。控えが書けなくても解析は続く。
		log.Warn("検討を控えられませんでした", "id", rec.ID, "dir", t.dir, "error", err)
		return
	}
	t.last = body
	// ⚠️ **書けたら「空のまま終わった」の印を消す**（2026-12-06）。終わるときにも見るが、
	// 落ちて `Close` が走らなかったときに、閉じたあとで開いた検討まで戻らなくなる。
	t.clearClosedEmpty()
	t.remember(rec.GameID, rec.SourceKey, rec.ID, rec.Card)
	t.prune()
}

// write は差し替えで書く（**途中で落ちても壊れた JSON が残らない**）。
func (t *StudyStore) write(id string, body []byte) error {
	if err := os.MkdirAll(t.dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(t.dir, id+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Restore は**一番新しい控え**を戻す（戻せたなら true）。
//
// **解析タブを閉じて終えていたら戻さない**（2026-12-06。`markClosedEmpty` の印）。
//
// ⚠️ **棚の棋譜から開く側は `RestoreGame`**（あちらは今の検討と入れ替える）。
//
// ⚠️ **1 つしか試さない。** 読めなかったときに古いものへ遡ると、
// **何日も前の検討が黙って開く**ことになる（何が起きたのか画面から読めない）。
// ⚠️ **戻せなくても起動は通ること**（設計原則3）。
func (t *StudyStore) Restore() (bool, error) {
	// ⚠️ **解析タブを閉じて（空のまま）終えていたら戻さない**（2026-12-06。`markClosedEmpty`）。
	if _, err := os.Stat(filepath.Join(t.dir, studyStoreClosedEmpty)); err == nil {
		log.Info("前回は解析タブを閉じて終えたので、前の検討を開きません", "dir", t.dir)
		return false, nil
	}
	names, err := t.list()
	if err != nil || len(names) == 0 {
		return false, err
	}
	path := filepath.Join(t.dir, names[len(names)-1])
	body, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	var rec StudyRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		return false, fmt.Errorf("ikkyoku/app: 控えが読めません（%s）: %w", path, err)
	}
	if err := t.svc.restoreSession(rec); err != nil {
		return false, err
	}
	// ⚠️ **戻した中身を `last` に入れること。** 入れないと、**復元した直後に
	// 同じ内容をもう 1 回書く**（変わっていないのに書く）。
	rec.SavedAt = 0
	if b, err := json.Marshal(rec); err == nil {
		t.last = b
	}
	log.Info("前回の検討を戻しました", "id", rec.ID, "path", path)
	return true, nil
}

// list は控えのファイル名を**古い順**に返す。
//
// ⚠️ **名前で並べてよい。** 検討の id は日時が頭に付いている（`newSessionID`）。
func (t *StudyStore) list() ([]string, error) {
	entries, err := os.ReadDir(t.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	names := []string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

// prune は古い控えを消す（**上限を超えたぶんだけ**）。
func (t *StudyStore) prune() {
	names, err := t.list()
	if err != nil || len(names) <= studyStoreKeep {
		return
	}
	// ⚠️ **自分の棋譜のカードが立っている控えは消さない**（2026-12-08）。何日もかけて起こす棋譜が、
	// そのあいだに撮って解析した局面で上限から押し出されて消えないように。カードは保存して
	// 終局するか人が閉じれば外れるので、溜まり続けはしない。
	keep := t.cardFiles()
	for _, n := range names[:len(names)-studyStoreKeep] {
		if keep[n] {
			continue
		}
		if err := os.Remove(filepath.Join(t.dir, n)); err != nil {
			log.Warn("古い控えを消せませんでした", "name", n, "error", err)
		}
	}
}

// ---- 棚の棋譜と結ぶ（2026-09-16。Step 2）--------------------------------
//
// **棋譜タブから開いた棋譜には `GameID` が付く**ので、次に同じ棋譜を開いたときに
// 前の検討（枝も評価値も）がそのまま戻る。
//
// ⚠️ **検討の一覧 UI は作らない。** 索引は**棋譜タブ（棚）が既に持っている** ——
// ここが答えるのは「この棋譜に控えがあるか」「あるならどれか」だけ。

// index は控えを一度だけ全部読んで、棚の棋譜 id ごとに**一番新しいもの**を覚える。
//
// ⚠️ **一度だけにすること**（以後は書いたときに足すだけ。`remember`）。
// 控えは 1 セッション 1 ファイルなので、**引くたびにディレクトリを舐めると
// 「解析する」を押すたびに待たされる。**
func (t *StudyStore) index() {
	if t.indexed {
		return
	}
	t.indexed = true
	t.games = map[string]string{}
	t.keys = map[string]string{}
	t.cards = map[string]bool{}
	names, err := t.list()
	if err != nil {
		log.Warn("控えの索引を作れませんでした", "dir", t.dir, "error", err)
		return
	}
	// ⚠️ **古い順に読むこと**（`list` がそう返す）。同じ棋譜の控えが複数あったら
	// **後から書いたほうが勝つ**（あとの行が上書きする）。
	for _, n := range names {
		body, err := os.ReadFile(filepath.Join(t.dir, n))
		if err != nil {
			continue
		}
		// ⚠️ **`gameId` と鍵だけ読めればよい**（木も評価値も要らない）。
		var head struct {
			GameID    string `json:"gameId"`
			SourceKey string `json:"sourceKey"`
			Card      bool   `json:"card"`
		}
		if err := json.Unmarshal(body, &head); err != nil {
			continue
		}
		if head.GameID != "" {
			t.games[head.GameID] = n
		}
		if head.SourceKey != "" {
			t.keys[head.SourceKey] = n
			t.cards[head.SourceKey] = head.Card
		}
	}
}

// remember は索引を更新する（書いたとき）。
func (t *StudyStore) remember(gameID, key, sessionID string, card bool) {
	if gameID == "" && key == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.index()
	if gameID != "" {
		t.games[gameID] = sessionID + ".json"
	}
	if key != "" {
		t.keys[key] = sessionID + ".json"
		t.cards[key] = card
	}
}

// RestoreGame は棚の棋譜に紐づく控えを開く（**棋譜タブの「解析する」**）。
//
// ⚠️ **今の検討と入れ替える**（`adoptSession`）。`Restore`（起動時）と違って
// **人が「この棋譜を解析する」と言っている**ので、門番は要らない。
//
// ⚠️ **戻せなくてもエラーにしないこと**（false を返すだけ）。呼び出し側は
// **棋譜を普通に読み込む**へ落ちればよく、**控えが読めないことで
// 「解析する」が押せなくなってはいけない**（設計原則3）。
func (t *StudyStore) RestoreGame(gameID string) (StudyState, bool) {
	if gameID == "" {
		return StudyState{}, false
	}
	return t.restoreIndexed(func() string { return t.games[gameID] }, "gameId", gameID)
}

// RestoreKey は**出どころの鍵が同じ控え**を開く（2026-09-26。`studykey.go`）。
//
// **中継カードの「解析する」と貼り付けの「解析する」が引く。** 棚に入れる前でも
// 同じ棋譜なら前の検討の続きから開ける（中継は数時間かけて完成し、そのあいだに
// 別の棋譜を解析するのが普通なので）。⚠️ **戻せなくてもエラーにしないこと**
// （`RestoreGame` と同じ。呼び出し側は普通に読み込むへ落ちる）。
func (t *StudyStore) RestoreKey(key string) (StudyState, bool) {
	if key == "" {
		return StudyState{}, false
	}
	return t.restoreIndexed(func() string { return t.keys[key] }, "key", key)
}

// restoreIndexed は索引で引いた控えを開いて、今の検討と入れ替える。
func (t *StudyStore) restoreIndexed(lookup func() string, what, value string) (StudyState, bool) {
	// ⚠️ **引く前に今の検討を書かせること**（2026-09-26）。今開いている検討を
	// もう一度開く（中継カードの「解析する」を押し直す）と、**間引きの幅（3 秒）
	// だけ古い控えを読んで、それで今の検討を上書きする**ことになる。
	t.svc.saveNow()
	t.mu.Lock()
	t.index()
	name := lookup()
	t.mu.Unlock()
	if name == "" {
		return StudyState{}, false
	}
	path := filepath.Join(t.dir, name)
	body, err := os.ReadFile(path)
	if err != nil {
		log.Warn("控えが読めませんでした", "path", path, "error", err)
		return StudyState{}, false
	}
	var rec StudyRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		log.Warn("控えが読めませんでした", "path", path, "error", err)
		return StudyState{}, false
	}
	st, err := t.svc.adoptSession(rec)
	if err != nil {
		log.Warn("控えを開けませんでした", "path", path, "error", err)
		return StudyState{}, false
	}
	// ⚠️ **開いた中身を `last` に入れること**（復元直後に同じ内容を書き直さない）。
	rec.SavedAt = 0
	if b, err := json.Marshal(rec); err == nil {
		t.last = b
	}
	log.Info("この棋譜の前の検討を開きました", what, value, "path", path)
	return st, true
}

// LinkGame は**出どころの鍵が同じ控え**に棚の棋譜 id を書き足す（2026-09-26）。
//
// **棋譜タブに入れたときに呼ぶ**（中継カードの「保存」・URL / 貼り付けの登録）。
// これで**棋譜タブの「解析する」からその検討の続きが開く** —— 終局してから
// 保存するのが普通なので、**保存より前に積んだ解析を結ぶ道**がここ。
//
// **今の検討が相手なら今の検討に結ぶ**（控えは次の書き込みで追随する）。
// そうでなければ一番新しい控えのファイルを書き直す。
// ⚠️ **既に別の棋譜と結んでいる控えは触らない**（移すと前の行から開けなくなる）。
// ⚠️ **結べなくても失敗にしない**（保存そのものは済んでいる。設計原則3）。
func (t *StudyStore) LinkGame(key, gameID string) {
	if key == "" || gameID == "" {
		return
	}
	if t.svc.linkGame(key, gameID) {
		// ⚠️ **すぐ書かせること** —— 書かないと索引に載らず、直後に棋譜タブから
		// 開いても続きが出ない（間引きの幅のあいだ）。
		t.svc.saveNow()
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.index()
	name := t.keys[key]
	if name == "" {
		return
	}
	path := filepath.Join(t.dir, name)
	body, err := os.ReadFile(path)
	if err != nil {
		log.Warn("控えが読めませんでした", "path", path, "error", err)
		return
	}
	var rec StudyRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		log.Warn("控えが読めませんでした", "path", path, "error", err)
		return
	}
	if rec.GameID != "" {
		return
	}
	// ⚠️ **今開いている検討のファイルは書き直さないこと**（そちらは `linkGame` の
	// 担当。ここで書くと、次の自動保存が古い中身で上書きし合う）。
	if rec.ID == t.svc.currentSession() {
		return
	}
	rec.GameID = gameID
	out, err := json.Marshal(rec)
	if err != nil {
		return
	}
	if err := t.write(rec.ID, out); err != nil {
		log.Warn("控えに棋譜を結べませんでした", "path", path, "error", err)
		return
	}
	t.games[gameID] = name
	log.Info("前の検討を棋譜タブの棋譜に結びました", "gameId", gameID, "path", path)
}
