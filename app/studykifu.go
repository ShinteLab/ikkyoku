package app

// 解析タブに棋譜を入れる口（`LoadKifu` / `LoadKifuURL` / `NewGame`）と、控えから据え直す `resumeByKey`。
// 2026-12-06 に studyservice.go から分けた。取り直し（`ReloadKifu`）は studyreload.go。

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ShinteLab/core/kifu"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
)

// KifuLoad は棋譜を読み込んだ結果（入力タブのカード・棋譜タブの「解析する」）。
type KifuLoad struct {
	// State は読み込んだあとの解析タブの状態。**そのまま showStudy に渡す。**
	State StudyState `json:"state"`
	// Summary は「何手読み込んだか」の 1 行（対局者・棋戦が分かれば添える）。
	Summary string `json:"summary"`
	// Note は全部は載らなかった理由（載ったなら空）。
	//
	// ⚠️ **これはエラーではない。** 途中で止まっても、そこまでの手順は正しいので
	// 解析できる（設計原則3）。**フロントで空でないことをエラー扱いしないこと。**
	Note string `json:"note"`
	// Added は取り直しで**本譜に増えた手の数**（`ReloadKifu` / `FollowKifu` だけが埋める）。
	//
	// 自動更新で**手が来たかどうか**を知らせるのに使う（来ていないときは黙る）。
	Added int `json:"added"`
	// Followed は自動更新で**先端へ付いていったか**（`FollowKifu` だけが立てる）。
	Followed bool `json:"followed"`
}

// LoadKifu は KIF テキストを読んで解析タブの根と手順にする。
//
// ⚠️ **訂正タブを経由しない 2 つめの入口。** 「受け渡しは Adopt の 1 か所だけ」は
// **訂正タブとの受け渡し**の話で、入力の口が増えること自体は想定どおり
// （画像は認識を通るので訂正タブへ、KIF は既に確定しているので直接ここへ）。
// **`PositionService` は触らない** —— 撮った局面を消してしまうと、
// 貼り付けたのが誤りだったときに戻る先が無くなる。
//
// **指し手は全て載せるが、見ているのは開始局面**（2026-08-18）。手順はそのまま
// 手順のリストから辿れる。⚠️ **最終手に置かないこと** —— 棋譜を読むのは
// 「この対局を初手から解析する」ためで、連続解析の始点も**今見ている手**なので、
// 最終手に置くと**押す前に必ず開始局面まで戻る操作が要る**（先まで見たいなら
// 手順リストか評価値グラフで飛べばよい）。
//
// ⚠️ **そのぶん `ReloadKifu` は伸びた先へ進まない**（あちらの「最後の手を見ていたら
// 進める」の条件から外れる）。中継を追うなら**一度最終手を見ておくこと**で、
// これは「見ている位置を保つ」という取り直しの規約どおり。
func (s *StudyService) LoadKifu(text string) (KifuLoad, error) {
	// ⚠️ **同じ本文を前にも解析していたら、その続きから開く**（2026-09-26）。
	// 鍵は本文のハッシュで、**棋譜タブに登録したときに結び直す手掛かり**にもなる。
	key := pasteKeyOf(text)
	if load, ok := s.resumeByKey(key, text); ok {
		return load, nil
	}
	// ⚠️ **貼り付けには取り直す先も棚の行も無い**ので、どちらも空。
	return s.loadKifuFrom(text, "", "", key)
}

// resumeByKey は**出どころの鍵が同じ控え**があれば、それを開いてから棋譜を据え直す
// （2026-09-26。中継カードの「解析する」と貼り付けの「解析する」）。
//
// **中継は数時間かけて完成し、そのあいだに別の棋譜を解析するのが普通。**
// 控えは起動時に一番新しいものしか戻らないので、これが無いと開き直すたびに
// **解析がゼロから**になる（追いつくまで数分かかる）。
//
// ⚠️ **据え直しは `graftKifu`**（棋譜タブから開くときと同じ規約：枝と評価値を
// 捨てない・見ている位置を動かさない・本譜が入れ替わったら断る）。
// ⚠️ **据え直せなくても開けたことは成功**（設計原則3）。
func (s *StudyService) resumeByKey(key, text string) (KifuLoad, bool) {
	s.mu.Lock()
	resume := s.resume
	s.mu.Unlock()
	if resume == nil || key == "" {
		return KifuLoad{}, false
	}
	st, ok := resume(key)
	if !ok {
		return KifuLoad{}, false
	}
	load, err := s.graftKifu(text)
	if err != nil {
		log.Warn("前の検討に棋譜を据え直せませんでした", "key", key, "error", err)
		return KifuLoad{State: st, Summary: "前の検討の続きを開きました",
			Note: "棋譜は読めませんでした"}, true
	}
	load.Summary = "前の検討の続きを開きました：" + load.Summary
	return load, true
}

// linkGame は**出どころの鍵が同じなら**、今の検討に棚の棋譜 id を結ぶ（2026-09-26）。
// 結んだなら true。
//
// ⚠️ **既に結んでいるなら触らない**（別の行へ移すと、前の行から開けなくなる）。
// ⚠️ **ロックの外で publish すること**（切り離した窓にも伝わる）。
func (s *StudyService) linkGame(key, gameID string) bool {
	if key == "" || gameID == "" {
		return false
	}
	s.mu.Lock()
	if s.study == nil || s.sourceKey != key || s.gameID != "" {
		s.mu.Unlock()
		return false
	}
	s.gameID = gameID
	s.mu.Unlock()
	// 棚の行に人が直した対局者名があれば重ねる（2026-12-08。既にある行に結ぶこともある）。⚠️ **ロックの外で**。
	s.refreshFlags()
	s.mu.Lock()
	// ⚠️ **`changed()` を通すこと** —— 控えを書き直させる（`markDirty`）。
	st := s.changed()
	s.mu.Unlock()
	s.publish(st, nil)
	log.Info("今の検討を棋譜タブの棋譜に結びました", "gameId", gameID)
	return true
}

// loadKifuFrom は KIF テキストを読み込んで、**取得元の URL も一緒に覚える**。
//
// ⚠️ **取得元まで含めて 1 回のロックで入れ替えること**（2026-09-08）。以前は
// `LoadKifu` が読み込んでから取得元を入れ直していたが、**`study:changed` を
// 出すようになると「取得元が空の状態」が 1 回ぶん外へ漏れる**
// （別の窓で再読み込みのアイコンが出たり消えたりする）。
//
// **`sourceURL` は手順の見出しの「再読み込み」の鍵**（これが空だとアイコンが出ない）。
// ⚠️ **公開しない** —— フロントから任意の URL を紐付けられると、
// 「今の手順がどこから来たか」が実際の取得元と食い違いうる。
// gameID は棚（`kicho`）の棋譜 id。**棚から開いた入口だけが埋める**
// （控えをこの棋譜に紐づける鍵。2026-09-16）。
func (s *StudyService) loadKifuFrom(text, sourceURL, gameID, key string) (load KifuLoad, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(load.State, err) }()

	// ⚠️ **入れ替える前に控えを書かせること**（2026-09-16）。**根を入れ替えると
	// 別のセッションになる**ので、間引きの幅（3 秒）のあいだに入れ替えると
	// **直前までの手と評価値が前のセッションから落ちる。**
	// ⚠️ **ロックを取る前に呼ぶこと**（向こうがロックを取る）。
	s.saveNow()

	// **原本として読む**（2026-11-19。止まった手の先まで持つ。直しの表は根を入れ替えるので空から）。
	o, study, k, b, err := readOriginal(text, nil)
	if err != nil {
		return KifuLoad{State: s.State()}, err
	}
	// 棚の棋譜なら、読み終えたあとに指摘を読み、反則手で止まっていれば指摘を付ける（ロックの外）。
	// ⚠️ **返す状態もこちらで描き直したものにする**（この defer は publish より先に走る）。
	defer func() {
		if err == nil {
			load.State = s.afterKifuRead()
		}
	}()

	s.mu.Lock()
	// **根ごと入れ替える**（Adopt と同じ）。前の手順と解析結果は別の局面の話になる。
	s.study = study
	// **見るのは開始局面**（`FromKIF` は最終手まで進めた状態で返す）。
	// ⚠️ **手順は 1 手も消さない** —— `GoTo` は見る位置を動かすだけ。
	_ = s.study.GoTo(0)
	// **対局者はここでだけ埋まる**（勝率バーの左右に出す）。
	s.game = k.Game
	// **取得元が分かっている入口だけが埋める**（貼り付けは空）。
	s.sourceURL = strings.TrimSpace(sourceURL)
	// ⚠️ **読み込んだだけでは追わない**（自動更新は人が入れるもの）。
	s.kifuFollow = false
	// **棚から開いた入口だけが埋める**（貼り付けも URL の取得だけも空）。
	s.gameID = strings.TrimSpace(gameID)
	// **出どころの鍵**（控えを同じ棋譜に結び直す手掛かり。`studykey.go`）。
	s.sourceKey = key
	s.newSessionLocked()
	s.fix.original, s.fix.text = o, text
	s.takeBuiltLocked(b)
	st := s.changed()
	s.mu.Unlock()

	log.Info("棋譜を読み込みました",
		"moves", k.Loaded, "total", k.Total, "note", k.Note, "url", s.sourceURL)
	return KifuLoad{State: st, Summary: kifuSummary(k), Note: k.Note}, nil
}

// kifuFetchTimeout は棋譜を取りに行くときの上限。
//
// 棋譜 1 局は数十 KB なので、これで足りないのは相手が居ないときだけ。
// **長くしないこと**（返らない URL を打ったときに画面が固まる）。
const kifuFetchTimeout = 20 * time.Second

// LoadKifuURL は URL から棋譜を取ってきて読み込む（`LoadKifu` の口違い）。
//
// ⚠️ **画面からは呼んでいない**（2026-09-12）。入力タブの URL は**「取得」
// だけ**になり、**解析はカードの「解析する」**（`KifuService.SendToStudyGame`）が
// 担う。**残してあるのは `ReloadKifu` と同じ取得の口だから**で、ここを消すと
// 「URL から 1 手も経由せず読む」という口が無くなる。
//
// ⚠️ **画面にボタンを戻すなら、カードとどちらが正かを先に決めること** ——
// 同じ URL に対して「解析する」が 2 か所にある状態にはしない。
//
// **取ってくるのは `fetchKIF`**（中身は `kicho/scrape`。文字コードの判別も
// HTML から .kif を辿るのもあちら。日本将棋連盟の棋譜中継は Shift_JIS）。
// ここは繋ぐだけで、**取得も KIF の解釈もここに書かない。**
func (s *StudyService) LoadKifuURL(rawURL string) (KifuLoad, error) {
	ctx, cancel := context.WithTimeout(context.Background(), kifuFetchTimeout)
	defer cancel()

	got, err := fetchKIF(ctx, rawURL)
	if err != nil {
		return KifuLoad{State: s.State()}, err
	}
	log.Info("棋譜を取得しました", "url", got.URL, "encoding", got.Encoding, "bytes", len(got.Text))

	// ⚠️ **棚の行は無い**（URL から取っただけで棚には入っていない）。
	load, err := s.loadKifuFrom(got.Text, got.URL, "", "")
	if err != nil {
		return load, err
	}
	// **何を読んだかを出す。** URL は打ち間違えても「棋譜が読めません」としか
	// 出ないことがあるので、**取れた側の事実**（どこから・何文字コードで）を見せる。
	load.Summary += fmt.Sprintf("（%s）", got.Encoding)
	return load, nil
}

// NewGame は何もないところから対局を始める（入力タブの「新しく対局を始める」）。
//
// ⚠️ **訂正タブを経由しない 3 つめの入口**（画像 → 訂正タブ、棋譜 → ここ、新規 → ここ）。
// 棋譜と同じ扱いなのは、**初期局面が手合割で一意に決まる**から（直すものが無い）。
// **`PositionService` は触らない** —— 撮った局面を消してしまうと、
// 新しく始めたのが誤操作だったときに戻る先が無くなる。
//
// ⚠️ **戻り値の型を棋譜の読み込みと共有しているのは、フロントの描き方が同じだから**
// （根を入れ替えて解析タブを開き、1 行の説明を出す）。**別の経路を作らないこと。**
//
// ⚠️ **「自分がどちら側か」はここでは受けない。** 今それが決めているのは
// **画面の向き（視点）だけ**で、局面には一切効かない（平手の初期局面は
// どちらを持っても同じ）。対局モード（人が片側を持ち、エンジンがもう片側を指す）を
// 入れる段になったら、その時点でここに載せる。**先回りして未使用の欄を作らない。**
func (s *StudyService) NewGame(handicap string) (load KifuLoad, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(load.State, err) }()

	// ⚠️ **入れ替える前に控えを書かせること**（2026-09-16）。**根を入れ替えると
	// 別のセッションになる**ので、間引きの幅（3 秒）のあいだに入れ替えると
	// **直前までの手と評価値が前のセッションから落ちる。**
	// ⚠️ **ロックを取る前に呼ぶこと**（向こうがロックを取る）。
	s.saveNow()

	study, err := position.NewGame(handicap)
	if err != nil {
		return KifuLoad{State: s.State()}, err
	}

	name := strings.TrimSpace(handicap)
	if name == "" {
		name = position.Hirate
	}

	s.mu.Lock()
	// **根ごと入れ替える**（Adopt / LoadKifu と同じ）。前の手順と解析結果は
	// 別の局面の話になる。
	s.study = study
	// **新規対局に対局者は居ないが、手合割は残す**（2026-09-12）。
	// ⚠️ **駒落ちを捨てないこと** —— 手合割が根の SFEN にしか無いと、
	// 棚へ保存する段でも KIF に書き出す段でも**平手の棋譜として扱われる**
	// （落ちている駒が「初手までに消えた」ことになり、そこから先が全部ずれる）。
	// 名前は `core/kifu` が読める表記そのまま（別名は向こうが吸収する）。
	s.game = position.Game{Handicap: name}
	// **取り直す先も無い。**
	s.sourceURL = ""
	s.kifuFollow = false
	s.gameID = ""
	s.newSessionLocked()
	// **自分で起こす棋譜なので own の鍵を振り、入力タブにカードを出す**（2026-12-08。`ownkifu.go`）。
	// 別の棋譜を開いたあとでもカードから続きを開け、終局していなくても棋譜タブに保存し直せる。
	// ⚠️ **`newSessionLocked` のあとで立てる**（向こうがカードを落とす）。
	s.sourceKey = newOwnKey()
	s.card = true
	st := s.changed()
	s.mu.Unlock()

	log.Info("新しい対局を作りました", "handicap", name, "sfen", st.SFEN)
	summary := fmt.Sprintf("%sで対局を始めました", name)
	if name != position.Hirate {
		// ⚠️ **駒落ちは上手（後手）から指す。** 盤を見ただけでは手番が分からず、
		// 「始めた直後なのに後手番になっている」はバグに見える。**先に言っておく。**
		summary += "（上手＝後手から指します）"
	}
	return KifuLoad{State: st, Summary: summary}, nil
}

// shownName は画面に出す対局者名（棚で人が直した名前があればそれ、無ければ棋譜の名前。2026-12-08）。
func shownName(edited, fromKifu string) string {
	if edited != "" {
		return edited
	}
	return fromKifu
}

// isGame は今の検討が棚の棋譜 id と結んでいるか（棋譜タブで直した名前をすぐ重ねるため）。
func (s *StudyService) isGame(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.study != nil && id != "" && s.gameID == id
}

// handicapLabel は画面に出す手合割名（**平手と未設定は空**）。
//
// ⚠️ **平手を空にするのは意図的。** 画面側は「空でなければ駒落ち」で分岐する
// （`StudyState.Handicap`）。ここで "平手" を返すと、表示のたびに
// 「平手かどうか」の比較をフロントにも書くことになる。
func handicapLabel(name string) string {
	v := strings.TrimSpace(name)
	if v == kifu.HirateHandicap {
		return ""
	}
	return v
}

// kifuSummary は「何手読み込んだか」の 1 行を組み立てる。
func kifuSummary(load position.KIFLoad) string {
	head := fmt.Sprintf("%d手を読み込みました", load.Loaded)
	if load.Loaded < load.Total {
		head = fmt.Sprintf("%d手を読み込みました（棋譜には%d手）", load.Loaded, load.Total)
	}
	var who []string
	if load.Game.Event != "" {
		who = append(who, load.Game.Event)
	}
	if load.Game.Black != "" || load.Game.White != "" {
		who = append(who, fmt.Sprintf("先手 %s / 後手 %s", load.Game.Black, load.Game.White))
	}
	if load.Game.Handicap != "" && load.Game.Handicap != kifu.HirateHandicap {
		who = append(who, load.Game.Handicap)
	}
	if len(who) == 0 {
		return head
	}
	return head + "（" + strings.Join(who, "・") + "）"
}
