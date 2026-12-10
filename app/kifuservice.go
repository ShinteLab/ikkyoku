package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/kicho"
	"github.com/ShinteLab/kicho/store"
)

// KifuService は棋譜データベース（棚）をフロントに公開する。
//
// **棋譜データベースの実装は `kicho` のままで、ikkyoku はそれを利用する側**
// （`kicho.Library` を開いて呼ぶだけ）。ここに書くのは DTO の変換と入力チェックだけで、
// **取得・保存・検索のロジックは kicho に置く。** kicho の UI は将来
// 「テスト用のモック」または「ikkyoku 以外の将棋ソフトからの読み込み口」になる。
//
// ⚠️ **取得元の知識をここに書かないこと。** 取得元ごとの `source_url` の決め方、
// 文字コードの既定、手数の数え方、「再読み込みで取り直せる URL か」の判断は
// **すべて kicho 側にある**（`kicho.Fetched` / `Library.Save` / `RefetchableURL`）。
// 以前はここと `kicho/_cmd/kicho/kifuservice.go` が同じ変換をそれぞれ持っていて、
// 片方だけ直せば黙って挙動が割れる状態だった。
//
// ⚠️ **棚は解析の前提条件ではない**（設計原則3「段階的に劣化すること」）。
// DB が開けなくてもアプリは起動し、撮った 1 局面と貼った棋譜の解析は今までどおり
// 動く。**このサービスのメソッドだけが理由を返して何もしない。**
//
// ⚠️ **棚に入るのは KIF の原本だけ。** 検討ツリー（`position.Study`）も評価値も
// 入れない（kicho の「原本を保持する。整形し直さない」原則そのもの）。
// ikkyoku で伸ばした枝を KIF に書き戻さないこと —— 棚の KIF は
// 「実際に現れた指し手」で、エンジンの読み筋や自分で指した手ではない。
//
// **取得(Fetch)と保存(Save)は別操作。** 対局中の棋譜は随時更新されるため、
// 「取得して内容を確認 → その表示内容をそのまま保存」という流れにするのが目的で、
// 保存時にサイトへ取り直しには行かない（kicho の役割分担をそのまま引き継ぐ）。
type KifuService struct {
	// study は「解析する」の行き先（SendToStudy）。
	//
	// ⚠️ **`PositionService`（訂正タブ）は持たない。** 棋譜は既に確定した局面なので
	// 訂正タブを経由しない（`StudyService.LoadKifu` と同じ線引き）。撮った局面が
	// 戻り先として残る。
	study *StudyService

	// Store は検討の控え（2026-09-16。Step 2）。**`_cmd/ikkyoku` が起動時に差す。**
	//
	// **「解析する」で前の検討を開き直す**のに使う。
	//
	// ⚠️ **メソッド（`SetStudyStore`）にしないこと**（2026-09-16 に一度やって
	// 直した）。**Service の公開メソッドはそのままフロントの API になる**ので、
	// `StudyStore` まで bindings のモデルに出てくる。**差し込みは公開フィールド**
	// （`SettingsService.PickFile` / `AnalyzeService.Emit` と同じ形）。
	//
	// ⚠️ **nil でも動くこと**（設計原則3）—— 印が出ず、毎回まっさらに始まるだけ。
	Store *StudyStore

	// PickFile はファイル選択ダイアログ（2026-11-15。棋譜ファイルを開く）。**`_cmd/ikkyoku` が差す**
	// （`SettingsService.PickFile` と同じ形。公開フィールドなので bindings には出ない）。
	PickFile FilePicker

	mu      sync.Mutex
	path    string
	lib     *kicho.Library
	openErr error
	// lastKifuDir は最後に棋譜ファイルを開いたディレクトリ（次に開くときの始まり）。
	lastKifuDir string
	// opened は最近開いた棋譜ファイル（`kifufile.go`。登録するときに元の文字コードを残す）。
	// ⚠️ **1 件ではなく何件か覚える**（2026-11-18）—— 開いたファイルはカードになって並ぶので、
	// 後から開いた別のファイルで前のカードの文字コードが落ちないように。
	opened []openedKifu
}

// NewKifuService は棚を**まだ開かずに**作る。
//
// 開くのは open（main が起動時に、設定タブがパスを変えたときに呼ぶ）。
// **コンストラクタで開かないのは、開けなかったときにアプリを止めないため。**
func NewKifuService(study *StudyService) *KifuService {
	s := &KifuService{study: study}
	// 解析タブが棚の指摘を読み・付けられるように（2026-11-19。`kifufixshelf.go`）。
	s.connectStudyFlags()
	return s
}

// 操作ごとの制限時間。
//
// ⚠️ **`context.Background()` をそのまま渡さないこと。** kicho の store は
// 接続を1本に絞っているので、止まらないクエリが1つあると以後の棚の操作が
// 全部待たされる（画面からは「棚が反応しない」に見える）。
const (
	kifuDBTimeout    = 10 * time.Second
	kifuNetTimeout   = 60 * time.Second
	kifuCloseTimeout = 5 * time.Second
)

func kifuDBContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), kifuDBTimeout)
}

func kifuNetContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), kifuNetTimeout)
}

// Open は指定パスの棚を開く（既に開いていれば閉じてから開き直す）。
//
// ⚠️ **エラーを返さない。** 開けなかったことは openErr に残して Status から
// 見せる —— ここで失敗を上へ投げると、呼び出し側（main の起動シーケンス・
// 設定の保存）が「棚が開けないとアプリが動かない」形になってしまう。
//
// ⚠️ **`//wails:ignore` を外さないこと。** これは `_cmd/ikkyoku` が起動・終了で
// 呼ぶための口で、**フロントの API ではない**（外すと bindings に出てしまう）。
//
//wails:ignore
func (s *KifuService) Open(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.openLocked(path)
}

func (s *KifuService) openLocked(path string) {
	if s.lib != nil {
		ctx, cancel := context.WithTimeout(context.Background(), kifuCloseTimeout)
		if err := s.lib.Close(ctx); err != nil {
			log.Warn("棋譜データベースを閉じられませんでした", "path", s.path, "error", err)
		}
		cancel()
		s.lib = nil
	}
	s.path, s.openErr = path, nil

	if strings.TrimSpace(path) == "" {
		s.openErr = fmt.Errorf("棋譜データベースの場所が決まっていません")
		log.Warn("棋譜データベースの場所が決まっていません")
		return
	}
	lib, err := kicho.Open(path, slog.Default())
	if err != nil {
		s.openErr = describeOpenError(err)
		log.Warn("棋譜データベースを開けませんでした", "path", path, "error", s.openErr)
		return
	}
	s.lib = lib
	// NOTICE（常に残す。2026-10-11）: どの棚で動いていたか。
	log.Notice("棋譜データベースを開きました", "path", path)
}

// describeOpenError は棚を開けなかった理由に、ikkyoku 側の直し方を足す。
//
// ⚠️ **文言比較で分岐しないこと。** kicho は sentinel を公開しているので
// `errors.Is` で見分ける（画面と文言はこちらにあるので、種類だけ向こうから貰う）。
//
// スキーマ版が新しすぎるのは「DB が壊れている」ではなく、**kicho アプリと
// 同じ DB を共用していてあちらだけ更新した**ときに起きる。直し方が違うので
// そう分かるようにする。
func describeOpenError(err error) error {
	if errors.Is(err, store.ErrSchemaTooNew) {
		return fmt.Errorf("%w。kicho アプリと同じ DB を共用しているなら、ikkyoku を更新するか別の DB を指してください", err)
	}
	return err
}

// describeKifuError は kicho が返した理由に、ikkyoku 側の直し方を足す。
//
// ⚠️ **文言比較で分岐しないこと**（`describeOpenError` と同じ）。kicho は
// **「画面と文言は使う側にある」という前提で sentinel を公開している**ので、
// **種類だけ向こうから貰い、何をすればよいかはこちらが書く。**
//
// ⚠️ **kicho の文言を書き写さないこと** —— `%w` で包んで足すだけにする。
// 写すと向こうを直してもここだけ古い言い方で残る。
//
// ⚠️ **足すのは「ikkyoku の画面で何をすればよいか」だけ。** kicho の文は
// どの入口から来たかを知らないので、そこはこちらにしか書けない。
func describeKifuError(err error) error {
	switch {
	case errors.Is(err, kicho.ErrEmptyKifu):
		return fmt.Errorf("%w。KIF・KI2・CSA 形式のテキストを貼るか、棋譜の URL を指定してください", err)
	case errors.Is(err, kicho.ErrNotKifu):
		// 一番よくあるのが「中継のトップページを貼った」。
		// **棋譜そのものを指しているか**を確かめてもらう。
		return fmt.Errorf("%w。棋譜そのもの（.kif / .ki2 / .csa）を指しているか確かめてください", err)
	case errors.Is(err, kicho.ErrUnsupportedSource):
		// 取り直せるのは取りに行く先があるものだけ。
		// ⚠️ **貼り付けを「中継だけ」と言わないこと**（2026-09-12）——
		// URL から取った棋譜も取り直せるようになったので、残っているのは
		// 「貼り付けた棋譜には取りに行く先が無い」だけ。
		return fmt.Errorf("%w。貼り付けた棋譜は取りに行く先が無いので取り直せません", err)
	}
	return err
}

// Close は棚を閉じる（アプリの終了時。quit から呼ぶ）。
//
// ⚠️ **`//wails:ignore` を外さないこと。** これは `_cmd/ikkyoku` が起動・終了で
// 呼ぶための口で、**フロントの API ではない**（外すと bindings に出てしまう）。
//
//wails:ignore
func (s *KifuService) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lib == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), kifuCloseTimeout)
	defer cancel()
	if err := s.lib.Close(ctx); err != nil {
		log.Warn("棋譜データベースを閉じられませんでした", "path", s.path, "error", err)
	}
	s.lib = nil
}

// library は開いている棚を返す。開けていなければ**理由の分かるエラー**を返す。
//
// ⚠️ **すべての公開メソッドがここを通ること。** nil の Library を触ると panic するし、
// 「なぜ使えないのか」を画面に出せないと設定タブへ辿り着けない。
func (s *KifuService) library() (*kicho.Library, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lib != nil {
		return s.lib, nil
	}
	if s.openErr != nil {
		return nil, fmt.Errorf("棋譜データベースを開けていません（%v）。設定タブで場所を確かめてください", s.openErr)
	}
	return nil, fmt.Errorf("棋譜データベースを開けていません。設定タブで場所を確かめてください")
}

// KifuDBStatus は棚の状態（設定タブの「棋譜データベース」の行）。
type KifuDBStatus struct {
	// Path は今開こうとしている DB ファイルの場所（既定は解決済み）。
	Path string `json:"path"`
	// Ready は開けているか。**false でもアプリは動く**（設計原則3）。
	Ready bool `json:"ready"`
	// Count は保存件数（開けていなければ 0）。
	Count int `json:"count"`
	// Error は開けなかった / 件数を数えられなかった理由。
	Error string `json:"error"`
}

// Status は棚の状態を返す（設定タブ用）。
func (s *KifuService) Status() KifuDBStatus {
	s.mu.Lock()
	st := KifuDBStatus{Path: s.path, Ready: s.lib != nil}
	lib, openErr := s.lib, s.openErr
	s.mu.Unlock()

	if openErr != nil {
		st.Error = openErr.Error()
	}
	if lib == nil {
		return st
	}

	ctx, cancel := kifuDBContext()
	defer cancel()

	n, err := lib.Count(ctx)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	st.Count = n
	return st
}

// GameSummary は一覧表示用の 1 件（KIF 本文なし）。
type GameSummary struct {
	ID       string `json:"id"`
	Source   string `json:"source"`
	SourceID string `json:"sourceId"`
	// SourceURL は取得元の URL。
	//
	// ⚠️ **解析タブの「再読み込み」の鍵になる**（SendToStudy が一緒に渡す）。
	// 連盟の中継はここが**中継ページ（HTML）の URL** なので、取り直す側は
	// HTML から .kif を辿れる必要がある。
	SourceURL string `json:"sourceUrl"`
	Event     string `json:"event"`
	Handicap  string `json:"handicap"`
	Place     string `json:"place"`
	Black     string `json:"black"`
	White     string `json:"white"`
	StartedAt string `json:"startedAt"` // RFC3339。未設定なら空文字
	// EndMark は終局の種別（例 "投了"）。対局中は空。
	EndMark string `json:"endMark"`
	// Finished は終局済みかどうか。棋譜タブの一覧は終局していないものに「未」を付け、
	// 詳細と中継のカードは手数の横に「（終局）」を出す。
	Finished bool `json:"finished"`
	Moves    int  `json:"moves"`

	// ここから下は**人が書く欄**（2026-10-02。`Annotate` で書く）。
	//
	// ⚠️ **`Event` / `Black` / `White` / `Place` / `StartedAt` は取得した値のまま運ぶこと**
	// （直した値で上書きして渡さない）。画面は両方を見て「直してあるか」と「取得元では何だったか」を
	// 出すので、こちらで 1 つにまとめると**取得元の値が画面から消える**。
	// 表示に使う値は `EventEdited || Event` など（kicho の `Record.DisplayEvent` / `DisplayBlack` と同じ規則）。
	// 2026-12-08 に棋戦名だけから 5 項目に広げた。⚠️ **手合割・手数・終局は直せない**（本文の指し手から決まる）。

	// EventEdited は人が直した棋戦名。空なら直していない。
	EventEdited string `json:"eventEdited"`
	// BlackEdited / WhiteEdited / PlaceEdited は人が直した先手・後手・場所。空なら直していない。
	BlackEdited string `json:"blackEdited"`
	WhiteEdited string `json:"whiteEdited"`
	PlaceEdited string `json:"placeEdited"`
	// StartedAtEdited は人が直した開始日時（RFC3339。`StartedAt` と同じ形）。空なら直していない。
	// **一覧の並びと日付の絞り込みはこちらが勝つ**（kicho が並べる。画面で並べ直さない）。
	StartedAtEdited string `json:"startedAtEdited"`
	// Note は備考。
	Note string `json:"note"`

	// ここから下は**kicho が付けた印**（2026-11-19。`_docs/app-shelf.md` の「棋譜の印」）。
	// ⚠️ **kicho の値をそのまま運ぶこと**（画面でもここでも本文を読んで判定し直さない）。
	// 取得しただけのカード（`fetchedToDetail`）に入るのは `ErrorMove` / `Error` だけ。

	// ErrorMove は本文を盤に当てられない最初の手（1 始まり。0 = 無し）。Error はその理由。
	ErrorMove int    `json:"errorMove"`
	Error     string `json:"error"`
	// Flags は指摘の数。FlaggedMove は指摘された最も若い手（棋譜全体への指摘だけなら 0）。
	// FlagsStale は付けたあとに本文が変わった指摘があるか。
	Flags       int  `json:"flags"`
	FlaggedMove int  `json:"flaggedMove"`
	FlagsStale  bool `json:"flagsStale"`
	// ParentID / Relation は派生棋譜（訂正版など）の親と関係。ParentChanged は子を作ったあとに
	// 親の本文が変わったか、ParentMissing は親が削除済みか。Children はこの棋譜を親に持つ棋譜の数。
	ParentID      string `json:"parentId"`
	Relation      string `json:"relation"`
	ParentChanged bool   `json:"parentChanged"`
	ParentMissing bool   `json:"parentMissing"`
	Children      int    `json:"children"`
}

// GameDetail は棋譜 1 件の詳細（KIF 本文つき）。
// Fetch が返したものをそのまま Save に渡せる。
type GameDetail struct {
	GameSummary
	KIF string `json:"kif"`
	// Encoding は KIF の元の文字コード（本文は UTF-8 に寄せてある）。
	// 連盟の中継は Shift_JIS なので、保存の記録として一緒に運ぶ。
	Encoding string `json:"encoding"`
}

func toSummary(r store.Record) GameSummary {
	s := GameSummary{
		ID:        r.ID,
		Source:    r.Source,
		SourceID:  r.SourceID,
		SourceURL: r.SourceURL,
		Event:     r.Event,
		Handicap:  r.Handicap,
		Place:     r.Place,
		Black:     r.Black,
		White:     r.White,
		EndMark:   r.EndMark,
		Finished:  r.Finished(),
		Moves:     r.Moves,
		// ⚠️ **`Event` に `DisplayEvent()` を入れないこと**（上の `GameSummary` の約束。対局者・場所・日時も同じ）。
		EventEdited: r.EventEdited,
		BlackEdited: r.BlackEdited,
		WhiteEdited: r.WhiteEdited,
		PlaceEdited: r.PlaceEdited,
		Note:        r.Note,

		ErrorMove:     r.ErrorMove,
		Error:         r.Error,
		Flags:         r.Flags,
		FlaggedMove:   r.FlaggedMove,
		FlagsStale:    r.FlagsStale,
		ParentID:      r.ParentID,
		Relation:      r.Relation,
		ParentChanged: r.ParentChanged,
		ParentMissing: r.ParentMissing,
		Children:      r.Children,
	}
	if !r.StartedAt.IsZero() {
		s.StartedAt = r.StartedAt.Format(time.RFC3339)
	}
	if !r.StartedAtEdited.IsZero() {
		s.StartedAtEdited = r.StartedAtEdited.Format(time.RFC3339)
	}
	return s
}

// recordToDetail は棚の棋譜（KIF 本文つき）を詳細に変換する（`Get` と `Annotate`）。
func recordToDetail(r store.Record) GameDetail {
	return GameDetail{GameSummary: toSummary(r), KIF: r.Body, Encoding: r.Encoding}
}

// fetchedToDetail は kicho.Fetched を画面用に変換する（表示のための整形だけ）。
func fetchedToDetail(f kicho.Fetched) GameDetail {
	d := GameDetail{
		GameSummary: GameSummary{
			Source:    f.Source,
			SourceID:  f.SourceID,
			SourceURL: f.SourceURL,
			Event:     f.Event,
			Handicap:  f.Handicap,
			Place:     f.Place,
			Black:     f.Black,
			White:     f.White,
			EndMark:   f.EndMark,
			Finished:  f.Finished(),
			Moves:     f.Moves,
			// 指摘と親子は棚の行の持ち物なので、取得しただけの棋譜にはエラーの印だけ。
			ErrorMove: f.ErrorMove,
			Error:     f.Error,
		},
		KIF:      f.KIF,
		Encoding: f.Encoding,
	}
	if !f.StartedAt.IsZero() {
		d.StartedAt = f.StartedAt.Format(time.RFC3339)
	}
	return d
}

// detailToFetched は画面の内容を保存できる形に戻す。
//
// **諸元（source_url）と手数は `Library.Save` が決め直す**ので、ここでは運ぶだけ。
// エラーの印も kicho が本文から付け直すので運ばない。
//
// ⚠️ **`EventEdited` / `BlackEdited` / `WhiteEdited` / `PlaceEdited` / `StartedAtEdited` / `Note` は運ばないこと**（2026-10-02。2026-12-08 に 5 項目）。`kicho.Fetched` は
// **取得した値**の入れ物で、`Library.Save` はどうせ人が書く欄に触らないが、
// 運ぶ道を作ると**取得した値の列に人の値が入る経路**ができる（たとえば
// `Event` に直した名前を詰めて保存すると、取得元の棋戦名が消える）。
// 人が書く欄を書く口は `Annotate` の 1 か所だけにする。
func detailToFetched(d GameDetail) kicho.Fetched {
	f := kicho.Fetched{
		Source:    d.Source,
		SourceID:  d.SourceID,
		SourceURL: d.SourceURL,
		Event:     d.Event,
		Handicap:  d.Handicap,
		Place:     d.Place,
		Black:     d.Black,
		White:     d.White,
		EndMark:   d.EndMark,
		Moves:     d.Moves,
		KIF:       d.KIF,
		Encoding:  d.Encoding,
	}
	if d.StartedAt != "" {
		if t, err := time.Parse(time.RFC3339, d.StartedAt); err == nil {
			f.StartedAt = t
		}
	}
	return f
}

// SearchQuery は検索条件。空の項目は「条件なし」。
type SearchQuery struct {
	// Text は棋戦名・対局者・場所への部分一致。
	// **人が直した棋戦名と備考にも当たる**（2026-10-02。kicho の検索が見ている）。
	// 3 文字以上なら索引（FTS5 trigram）が効く。それ未満は走査になる。
	Text string `json:"text"`
	// From / To は開始日の範囲。"YYYY-MM-DD" 形式。空なら無制限。
	From string `json:"from"`
	To   string `json:"to"`
	// FinishedOnly が true なら終局済みのみ。
	FinishedOnly bool `json:"finishedOnly"`
	// NeedsAttention が true ならエラーの印か指摘のある棋譜のみ（棋譜タブの「要確認」。
	// 判定は kicho の `Query.NeedsAttention`）。
	NeedsAttention bool `json:"needsAttention"`
	// Limit は取得件数の上限（0 なら MaxSearchRows）。
	Limit int `json:"limit"`
	// Offset は読み飛ばす件数。
	Offset int `json:"offset"`
}

// SearchResult は検索結果と件数。
//
// **件数を 2 つ返すのは UI が「N 件中 M 件」を出すため。** 以前は Search と
// Count を別々に呼んでいたが、条件付きの該当件数が取れなかった。
type SearchResult struct {
	Games []GameSummary `json:"games"`
	// Matched は条件に合う件数（上限で切る前）。
	Matched int `json:"matched"`
	// Total は棚全体の件数。
	Total int `json:"total"`
	// Truncated は上限で切ったかどうか。
	Truncated bool `json:"truncated"`
	// Shown は実際に並べた件数。UI が「先頭 N 件だけ」と出すのに使う。
	//
	// ⚠️ **`MaxSearchRows` を決め打ちで返さないこと。** kicho が丸めるのは
	// 「0 か上限超え」のときだけで、**呼び出し側が指定した Limit はそのまま効く**
	// （`SearchQuery.Limit`）。決め打ちだと 50 件だけ並べておきながら
	// 「500 件だけを表示しています」と出す、という**画面が嘘をつく**状態になる。
	//
	// 切ったときは並んだ行数がそのまま適用された上限なので、
	// **数え直さずここから取る** —— 丸め方（kicho の規則）を写さずに済む。
	Shown int `json:"shown"`
}

// MinSearchLength は索引が効く最小文字数（UI の案内表示に使う）。
//
// ⚠️ **フロントに 3 と書かないこと**（trigram の性質は store が持っている）。
const MinSearchLength = store.MinTrigramLen

// MaxSearchRows は `SearchQuery.Limit` を指定しなかったときに効く上限。
//
// ⚠️ **上限を決めているのは kicho**（棚は溜め込んでいく前提なので、切らないと
// 蔵書が増えたぶんだけ全行が JSON に載る）。**こちらに数値を書かないこと。**
//
// ⚠️ **これを「実際に並んだ件数」として画面へ渡さないこと** ——
// 呼び出し側が Limit を指定すればそちらが効く（`SearchResult.Shown`）。
const MaxSearchRows = kicho.MaxSearchRows

// jst は日付入力の解釈に使うタイムゾーン。
var jst = time.FixedZone("JST", 9*60*60)

// List は保存済み棋譜の一覧を新しい順に返す（KIF 本文は含まない）。
func (s *KifuService) List() (SearchResult, error) {
	return s.Search(SearchQuery{})
}

// Search は条件に合う棋譜を新しい順に返す（KIF 本文は含まない）。
//
// **件数も一緒に返る。** 条件付きの該当件数は検索と同じ条件で数える必要があり、
// kicho 側で同じ WHERE を共有している。
func (s *KifuService) Search(q SearchQuery) (SearchResult, error) {
	lib, err := s.library()
	if err != nil {
		return SearchResult{}, err
	}

	sq := store.Query{
		Text:           q.Text,
		FinishedOnly:   q.FinishedOnly,
		NeedsAttention: q.NeedsAttention,
		Limit:          q.Limit,
		Offset:         q.Offset,
	}

	// 日付は JST の 0:00 / 23:59:59 として解釈する。
	if q.From != "" {
		t, err := time.ParseInLocation("2006-01-02", q.From, jst)
		if err != nil {
			return SearchResult{}, fmt.Errorf("開始日の形式が不正です: %s", q.From)
		}
		sq.From = t
	}
	if q.To != "" {
		t, err := time.ParseInLocation("2006-01-02", q.To, jst)
		if err != nil {
			return SearchResult{}, fmt.Errorf("終了日の形式が不正です: %s", q.To)
		}
		sq.To = t.Add(24*time.Hour - time.Second)
	}
	if !sq.From.IsZero() && !sq.To.IsZero() && sq.To.Before(sq.From) {
		return SearchResult{}, fmt.Errorf("終了日が開始日より前になっています")
	}

	ctx, cancel := kifuDBContext()
	defer cancel()

	res, err := lib.Search(ctx, sq)
	if err != nil {
		return SearchResult{}, err
	}
	out := SearchResult{
		Games:     make([]GameSummary, 0, len(res.Games)),
		Matched:   res.Matched,
		Total:     res.Total,
		Truncated: res.Truncated,
		Shown:     len(res.Games),
	}
	for _, r := range res.Games {
		out.Games = append(out.Games, toSummary(r))
	}
	return out, nil
}

// ⚠️ **一覧に「検討あり」の印を出さないこと**（2026-09-16 に入れて外した）。
// **ほとんどの棋譜は一度は開く**ので、印を付けると**全部に付いて情報量がゼロ**に
// なる。⚠️ **一覧の行に「たいてい真になる印」を足さないこと** —— 行が増えた
// ぶんだけ読みにくくなるだけで、何も分からない。

// Count は保存件数を返す。
//
// 一覧の件数は Search が一緒に返すので、こちらは棚の状態を単独で見たいとき用。
func (s *KifuService) Count() (int, error) {
	lib, err := s.library()
	if err != nil {
		return 0, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	return lib.Count(ctx)
}

// Get は棋譜 1 件を KIF 本文つきで返す。
func (s *KifuService) Get(id string) (GameDetail, error) {
	lib, err := s.library()
	if err != nil {
		return GameDetail{}, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	r, err := lib.Get(ctx, id)
	if err != nil {
		return GameDetail{}, err
	}
	return recordToDetail(r), nil
}

// GameAnnotation は棋譜タブの詳細で人が書く欄（2026-12-08。`Annotate` に渡す）。
//
// ⚠️ **全部の欄をまとめて書く**（部分的に書く口ではない）。空の欄は「直していない」に戻るので、
// 画面は変えない欄も今の直した値を入れて渡すこと。JSON の名前は `GameSummary` の直した値と同じ。
type GameAnnotation struct {
	EventEdited string `json:"eventEdited"`
	BlackEdited string `json:"blackEdited"`
	WhiteEdited string `json:"whiteEdited"`
	PlaceEdited string `json:"placeEdited"`
	// StartedAtEdited は直した開始日時。**"YYYY-MM-DD"（日付だけ）・"YYYY-MM-DDTHH:MM"・RFC3339** を受ける。
	// 時刻の無い形は日本時間（検索の日付と同じ `jst`）として読む。空なら直していない。
	StartedAtEdited string `json:"startedAtEdited"`
	Note            string `json:"note"`
}

// parseEditedDate は直した開始日時を読む（空ならゼロ値）。
func parseEditedDate(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, jst); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("開始日時の形式が不正です: %s", v)
}

// Annotate は保存済みの棋譜に、直した棋戦名・先手・後手・場所・開始日時と備考を書く
// （2026-10-02 に棋戦名と備考で入れ、2026-12-08 に 5 項目へ広げた。詳細モーダルの「保存」）。
//
// **中継などの外部サービス由来の棋譜は棋戦名・対局者・日付が欠けていたり誤っていたりすることがあり、
// 一覧で見分けられるよう人が埋める・直す**ための口。欄を空にすれば直したのを取り消せる（「元に戻す」）。
// 前後の空白を落とすのも、取得した値と同じ値を「直していない」として持つのも kicho（`Library.Annotate`）
// が決める —— **こちらで整え直さないこと**（2 か所に書くと規則が割れる）。ここがするのは日時を読むことだけ。
//
// ⚠️ **取得した値（`Event` / `Black` / `White` / `Place` / `StartedAt`）も KIF 本文も書き換えない。**
// 人が書く欄は別の列にあるので、**取り直して保存しても消えない**（`Library.Save` が触らない）。
// ⚠️ **外部ツールへの配信（kicho の httpapi）は取得した値のまま**で、直した値は棋譜タブの一覧・並び・
// 検索と、解析タブの対局者名にだけ効く。⚠️ **手合割・手数・終局は直せない**（本文の指し手から決まる）。
// ⚠️ **対象は棚に入っている棋譜だけ。** 仮の一覧（`watches`）・中継のカードには
// 書けない（あちらは「どのサイトのどの棋譜か」の写しで、人が書く欄を持たない）。
//
// **今その棋譜を解析タブで開いていれば、直した対局者名をすぐ重ねる**（勝率バーの名前。`refreshFlags`）。
//
// 返すのは書いたあとの詳細（KIF 本文つき）。画面はこれでモーダルを描き直す。
func (s *KifuService) Annotate(id string, a GameAnnotation) (GameDetail, error) {
	at, err := parseEditedDate(a.StartedAtEdited)
	if err != nil {
		return GameDetail{}, err
	}
	lib, err := s.library()
	if err != nil {
		return GameDetail{}, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	r, err := lib.Annotate(ctx, id, kicho.Annotation{
		EventEdited: a.EventEdited, BlackEdited: a.BlackEdited, WhiteEdited: a.WhiteEdited,
		PlaceEdited: a.PlaceEdited, StartedAtEdited: at, Note: a.Note,
	})
	if err != nil {
		return GameDetail{}, err
	}
	if s.study != nil && s.study.isGame(id) {
		// ⚠️ **ロックの外で**（棚を読む）。別の窓にも知らせる。
		s.study.flagsChanged()
	}
	return recordToDetail(r), nil
}

// FlagEntry は棋譜に付いた指摘 1 件（棋譜タブの詳細の一覧。kicho の `store.Flag` の写し）。
type FlagEntry struct {
	ID string `json:"id"`
	// Move は指摘した手（1 始まり。0 は棋譜全体）。
	Move   int    `json:"move"`
	Reason string `json:"reason"`
	// By は誰が付けたか（"ikkyoku" / "user"。kicho アプリなど他から付けたものはその値のまま）。
	By        string `json:"by"`
	CreatedAt string `json:"createdAt"` // RFC3339
	// Stale は付けたあとに本文が変わったか。
	Stale bool `json:"stale"`
}

// GameFlags は棚の棋譜の指摘を手の順に返す（棋譜タブの詳細）。
func (s *KifuService) GameFlags(id string) ([]FlagEntry, error) {
	lib, err := s.library()
	if err != nil {
		return nil, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	flags, err := lib.Flags(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]FlagEntry, 0, len(flags))
	for _, f := range flags {
		e := FlagEntry{ID: f.ID, Move: f.Move, Reason: f.Reason, By: f.By, Stale: f.Stale}
		if !f.CreatedAt.IsZero() {
			e.CreatedAt = f.CreatedAt.Format(time.RFC3339)
		}
		out = append(out, e)
	}
	return out, nil
}

// FlagGame は棚の棋譜の全体に指摘を付ける（棋譜タブの詳細の「この棋譜に指摘する…」。手数 0・`By` は "user"）。
//
// 手に付ける指摘は解析タブの手順から（`FlagMove`）。外すのはどちらも `Unflag`。
func (s *KifuService) FlagGame(id, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fmt.Errorf("指摘の理由を書いてください")
	}
	lib, err := s.library()
	if err != nil {
		return err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	if _, err := lib.Flag(ctx, id, 0, reason, flagByUser); err != nil {
		return describeKifuError(err)
	}
	log.Info("棋譜全体に指摘を付けました", "gameId", id)
	return nil
}

// Children は棚の棋譜を親に持つ棋譜（訂正版など）を新しい順に返す（棋譜タブの詳細。本文なし）。
func (s *KifuService) Children(id string) ([]GameSummary, error) {
	lib, err := s.library()
	if err != nil {
		return nil, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	list, err := lib.Children(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]GameSummary, 0, len(list))
	for _, r := range list {
		out = append(out, toSummary(r))
	}
	return out, nil
}

// Delete は棋譜を削除する。
func (s *KifuService) Delete(id string) error {
	lib, err := s.library()
	if err != nil {
		return err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	return lib.Delete(ctx, id)
}

// SendToStudy は棚の棋譜を解析タブへ送る（一覧の「解析する」）。
//
// **kicho の UI にあった「棋譜 URL をコピー」の置き換え。** あちらは ShogiHome 等の
// 外部ツールへ渡すためのものだが、ikkyoku では渡す先が自分自身なので、
// 代わりに置くのがこれ。
//
// ⚠️ **取得元の URL も一緒に渡す。** これがあると解析タブの「再読み込み」で
// 中継の最新手を追えるようになる（TODO.md「本譜は URL が更新し続ける」）。
// 貼り付け登録（paste）には取得元が無いので空のまま。
//
// **戻り値は KifuLoad を共有している** —— フロントの描き方が
// 「根を入れ替えて解析タブを開き、1 行の説明を出す」で同じだから
// （新規対局・貼り付け・URL が既にそうしている）。**別の経路を作らないこと。**
// ⚠️ **前に解析していたなら、その続きを開く**（2026-09-16。Step 2）。
// **枝も評価値もそのまま戻る**のがこの口の値打ちで、棚の棋譜はそのあと
// **据え直す**（`graftKifu`）—— 棚の側が伸びていても検討を捨てない。
//
// ⚠️ **控えが読めなくても「解析する」は成立すること**（設計原則3）。
// そのときは今までどおり棋譜を読み込むだけ。
func (s *KifuService) SendToStudy(id string) (KifuLoad, error) {
	d, err := s.Get(id)
	if err != nil {
		return KifuLoad{State: s.study.State()}, err
	}
	if s.Store == nil {
		return s.SendToStudyGame(d)
	}
	st, ok := s.Store.RestoreGame(d.ID)
	if !ok {
		return s.SendToStudyGame(d)
	}
	// **棚の棋譜を据え直す**（前より伸びているかもしれない）。
	// ⚠️ **据え直せなくても復元は成立している** —— 検討は開けているので、
	// 棋譜が読めなかったことだけを断って返す。
	load, err := s.study.graftKifu(d.KIF)
	if err != nil {
		log.Warn("棋譜を据え直せませんでした", "id", d.ID, "error", err)
		return KifuLoad{State: st, Note: "前の検討を開きました（棚の棋譜は読めませんでした）"}, nil
	}
	return load, nil
}

// SendToStudyGame は手元にある棋譜（棚に入れていないものも）を解析タブへ送る。
//
// **取得カードの「解析する」がここを通る。** ⚠️ **棚を経由しない** ——
// 取得しただけの棋譜も解析できる（「棚は解析の前提条件ではない」の一部）。
//
// 「再読み込みで取り直せる URL か」の判断は **kicho の `RefetchableURL`**。
// ⚠️ **ここで取得元ごとに分岐しないこと** —— 取り直せない URL を渡すと
// 解析タブに再読み込みのアイコンが出るのに押すと必ず失敗する、という
// 画面からは理由の分からない壊れ方になる。
//
// ⚠️ **付くかどうかが重要になった**（2026-09-12）。URL の口が「取得 → カード」に
// なり、**カードの「解析する」がここを通る唯一の道**になったので、ここで URL を
// 落とすと**解析タブの「再読み込み」が出ない** —— つまり
// **中継を追いながら検討する**（枝と評価値を残して最新手だけ差し替える）流れが
// 成立しない。落ちるのは貼り付けだけ。
func (s *KifuService) SendToStudyGame(d GameDetail) (KifuLoad, error) {
	if strings.TrimSpace(d.KIF) == "" {
		// ⚠️ **文言を書き写さないこと。** kicho が同じことを言う口
		// （`ErrEmptyKifu`）を公開しているので、そちらを包む。写すと
		// 向こうを直してもここだけ古い言い方で残る。
		return KifuLoad{State: s.study.State()}, kicho.ErrEmptyKifu
	}
	// ⚠️ **棚の id も渡す**（2026-09-16）。**控えをこの棋譜に紐づける鍵**で、
	// 次に同じ棋譜を開いたときに前の検討が戻るのはこれがあるから。
	// **棚に入っていない棋譜（取得しただけ）は空**（`d.ID` が無い）。
	// ⚠️ **前にこの棋譜を解析していたら、その続きから開く**（2026-09-26）。
	// 鍵は取得元（`source` / `source_id`）なので、**棚に保存していない中継カード
	// でも引ける** —— 中継は数時間かけて完成し、そのあいだに別の棋譜を解析する
	// のが普通なので、開き直すたびにゼロからだと追いつくまで数分かかる。
	key := sourceKeyOf(d.Source, d.SourceID)
	if load, ok := s.study.resumeByKey(key, d.KIF); ok {
		// 棋譜タブの行から来たなら、ここで結んでおく（次からは id で引ける）。
		if d.ID != "" && s.study.linkGame(key, d.ID) {
			load.State = s.study.State()
		}
		return load, nil
	}
	return s.study.loadKifuFrom(d.KIF, kicho.RefetchableURL(d.Source, d.SourceURL), d.ID, key)
}

// IsKifuRef は入力タブで貼り付けた・手入力した文字が、**棋譜の本文ではなく在り処（URL か棋譜 ID）**かどうか
// （2026-11-18。入力タブの入り方を「貼り付け」と「手入力」の 2 つにし、どちらも URL・KIF・CSA を受ける）。
//
// 真なら `Fetch`（取得したカード）に、偽なら本文として `PreviewPaste`（貼り付けたカード）に渡す。
// 見分け方は**1 行で空白を含まない**こと —— KIF / CSA の本文は必ず何行かあり、
// URL と読売の棋譜 ID は空白を含まない 1 語なので、ここで両者は重ならない。
//
// ⚠️ **ここで取得元（連盟 / 読売 / それ以外）を見分けないこと**（判別は kicho の `Fetch`）。
// ⚠️ **フロントに同じ判定を書かないこと**（画面が知るのは真か偽かだけ）。
func (s *KifuService) IsKifuRef(text string) bool {
	return isKifuRef(text)
}

func isKifuRef(text string) bool {
	t := strings.TrimSpace(text)
	return t != "" && !strings.ContainsFunc(t, unicode.IsSpace)
}

// FetchedGames は FetchAll の結果。
type FetchedGames struct {
	// Games は取れた棋譜（ページに並ぶ順）。1 枚ずつカードになる。
	Games []GameDetail `json:"games"`
	// Skipped は取れなかった局と理由（1 ページに複数局を並べる中継で、対局中などで取れなかった局）。
	Skipped []string `json:"skipped"`
}

// FetchAll は URL（か棋譜 ID）から棋譜を取得する（**保存はしない**）。
//
// 取得元は入力から判別する（判別も取得も kicho 側。`kicho.Fetcher.FetchAll`）。
// **1 ページに複数の対局を並べる中継（朝日新聞の中継ページ）は並ぶ局を全部**返し、
// それ以外は 1 局を返す。取れなかった局は Skipped に理由が入る（取れた局があればエラーにしない）。
//
//   - live.shogi.or.jp の URL  → 日本将棋連盟の棋譜中継
//   - shogidb2.com の URL      → 将棋DB2
//   - fuwalete.com の URL      → ふわりと将棋の棋譜速報（記事の KI2 を原本のまま返す。読むのは `position.FromKifu`）
//   - digital.asahi.com/shougi/ の URL → 朝日新聞の中継（中継ページならその日の局を全部）
//   - yomiuri.co.jp の URL     → 読売（竜王戦）
//   - それ以外の http(s) URL   → その中身を .kif として読む
//   - URL でない文字列         → 読売の棋譜 ID
//
// 対局中の棋譜も取得できる（その場合 Finished は false）。
//
// ⚠️ **棚（DB）を要らないこと**（2026-09-12。`kifuFetcher`）。取得は棚を 1 度も
// 触らないので、**棚が開けていないことと取得できないことを繋げない**（設計原則3）。
// 棚が要るのは `Save` のほう。
func (s *KifuService) FetchAll(input string) (FetchedGames, error) {
	ctx, cancel := kifuNetContext()
	defer cancel()

	all, err := kifuFetcher.FetchAll(ctx, input)
	if err != nil {
		return FetchedGames{}, describeKifuError(err)
	}
	out := FetchedGames{Games: make([]GameDetail, 0, len(all.Games)), Skipped: all.Skipped}
	if out.Skipped == nil {
		out.Skipped = []string{}
	}
	for _, f := range all.Games {
		out.Games = append(out.Games, fetchedToDetail(f))
	}
	return out, nil
}

// Refresh は取得済みのカードを取り直す。
//
// 入力欄からの Fetch と違って**取得元が分かっている**ので、判別も
// 中継ページ → 棋譜 ID の往復も挟まらず、棋譜 ID で直接取りに行く。
func (s *KifuService) Refresh(source, sourceID string) (GameDetail, error) {
	ctx, cancel := kifuNetContext()
	defer cancel()

	// ⚠️ **Fetch と同じで棚は要らない**（`kifuFetcher`）。
	f, err := kifuFetcher.Refresh(ctx, source, sourceID)
	if err != nil {
		return GameDetail{}, describeKifuError(err)
	}
	return fetchedToDetail(f), nil
}

// Save は Fetch で取得して画面に表示している内容を**そのまま**保存する。
// サイトへ取り直しには行かない。
//
// 同じ棋譜を保存し直しても重複せず、既存の ID を維持したまま内容が更新される
// （(source, source_id) の upsert。対局中に保存 → 終局後に取り直して保存、で
// 同じ ID のまま最新になる）。
func (s *KifuService) Save(d GameDetail) (GameSummary, error) {
	lib, err := s.library()
	if err != nil {
		return GameSummary{}, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	rec, err := lib.Save(ctx, detailToFetched(d))
	if err != nil {
		return GameSummary{}, describeKifuError(err)
	}
	// ⚠️ **このカードで積んだ解析を結ぶ**（2026-09-26）。終局してから保存するのが
	// 普通なので、**保存より前の解析**を棋譜タブから開けるようにするのはここ。
	s.linkStudy(sourceKeyOf(rec.Source, rec.SourceID), rec.ID)
	return toSummary(rec), nil
}

// linkStudy は棋譜タブに入れた棋譜に、**同じ出どころの検討を結ぶ**（2026-09-26）。
//
// ⚠️ **結べなくても保存は成功のまま**（検討が無いのが普通。設計原則3）。
func (s *KifuService) linkStudy(key, gameID string) {
	if s.Store != nil {
		s.Store.LinkGame(key, gameID)
		return
	}
	s.study.linkGame(key, gameID)
}

// PastedKifu は貼り付けた・開いた棋譜をカードにしたもの（2026-11-18。入力タブの「貼り付け」）。
type PastedKifu struct {
	// Game はカードに出す中身（対局者・手数など。`Source` は paste、`SourceID` は空）。
	Game GameDetail `json:"game"`
	// Key はカードの鍵（本文のハッシュ。**同じ本文を貼り直してもカードを増やさない**）。
	// ⚠️ **検討の控えの鍵と同じ作り方**（`pasteKeyOf`）—— 画面が鍵を作らない。
	Key string `json:"key"`
}

// PreviewPaste は貼り付けた（開いた）棋譜を読んでカードの中身を返す（**保存はしない**。2026-11-18）。
//
// 入力タブの「貼り付け」「ファイルを開く…」・ドラッグ＆ドロップがここを通り、カードから
// 「解析する」（`StudyService.LoadKifu`）・「棋譜に保存」（`ImportKIF`）へ進む。
//
// ⚠️ **棚（DB）を要らないこと**（`kifuFetcher`。設計原則3）—— 棚が開けていなくても
// 貼ってカードにして解析できる。棚が要るのは登録のほう。
// ⚠️ **棋譜として読めなければ断る**（カードにしない。判定は kicho の `PreviewKIF`）。
func (s *KifuService) PreviewPaste(text string) (PastedKifu, error) {
	f, err := kifuFetcher.PreviewKIF(text)
	if err != nil {
		return PastedKifu{}, describeKifuError(err)
	}
	return PastedKifu{Game: fetchedToDetail(f), Key: pasteKeyOf(text)}, nil
}

// PreviewKIF は KIF テキストを解析して内容を返す（**保存はしない**）。
func (s *KifuService) PreviewKIF(text string) (GameDetail, error) {
	lib, err := s.library()
	if err != nil {
		return GameDetail{}, err
	}
	f, err := lib.PreviewKIF(text)
	if err != nil {
		return GameDetail{}, describeKifuError(err)
	}
	return fetchedToDetail(f), nil
}

// ImportKIF は KIF / KI2 / CSA のテキストを解析して棚に入れる（入力タブの「棚に登録する」）。
//
// 取得元での一意な ID が無いため、**毎回新しい棋譜として登録される**
// （同じものを 2 回登録すれば 2 件になる。重複は棋譜タブから消す）。
//
// **ファイルから開いた本文のままなら、元の文字コードも記録する**（2026-11-15。`encodingFor`）。
func (s *KifuService) ImportKIF(text string) (GameSummary, error) {
	lib, err := s.library()
	if err != nil {
		return GameSummary{}, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	rec, err := lib.ImportKIFWithEncoding(ctx, text, s.encodingFor(text))
	if err != nil {
		return GameSummary{}, describeKifuError(err)
	}
	// ⚠️ **貼り付けて解析していたなら、その解析を結ぶ**（2026-09-26）。鍵は本文の
	// ハッシュ（`StudyService.LoadKifu` と同じ作り方）なので、**解析してから
	// 登録しても**棋譜タブの「解析する」で続きが開く。
	s.linkStudy(pasteKeyOf(text), rec.ID)
	return toSummary(rec), nil
}

// PreviewURL は URL から KIF を取得して解析する（**保存はしない**）。
func (s *KifuService) PreviewURL(rawURL string) (GameDetail, error) {
	lib, err := s.library()
	if err != nil {
		return GameDetail{}, err
	}
	ctx, cancel := kifuNetContext()
	defer cancel()

	f, err := lib.PreviewURL(ctx, rawURL)
	if err != nil {
		return GameDetail{}, describeKifuError(err)
	}
	return fetchedToDetail(f), nil
}

// ImportURL は URL（か棋譜 ID）から棋譜を取って棚に入れる。
//
// ⚠️ **`kicho.Library.ImportURL` ではなく `Fetch` + `Save`**（2026-09-12）。
// あちらは何を渡しても `source` が `url` になるので、**連盟や読売の URL を
// 入れたときに中継としての ID を捨ててしまう**（取り直せない棋譜として入る）。
// `Fetch` を通せば取得元ごとに正しい `source` / `source_id` が付くので、
// **どのサイトの URL でも「登録し直しても増えない・更新で追える」形で入る。**
//
// ⚠️ **取得元ごとの分岐をここに書かないこと** —— 判別は kicho（親 CLAUDE.md）。
func (s *KifuService) ImportURL(rawURL string) (GameSummary, error) {
	lib, err := s.library()
	if err != nil {
		return GameSummary{}, err
	}
	netCtx, cancelNet := kifuNetContext()
	defer cancelNet()

	f, err := kifuFetcher.Fetch(netCtx, rawURL)
	if err != nil {
		return GameSummary{}, describeKifuError(err)
	}
	dbCtx, cancelDB := kifuDBContext()
	defer cancelDB()

	rec, err := lib.Save(dbCtx, f)
	if err != nil {
		return GameSummary{}, describeKifuError(err)
	}
	// 中継カードの「保存」と同じ（取得元が同じなら同じ鍵）。
	s.linkStudy(sourceKeyOf(rec.Source, rec.SourceID), rec.ID)
	return toSummary(rec), nil
}

// ---- 仮の一覧（追跡中の中継 / kicho の `watches`）--------------------------
//
// **2 日制の対局では翌日また中継の URL を貼り直すことになる。** それを避けるため、
// 入力タブの取得カードを DB に残して再起動後に並べ直す。
//
// ⚠️ **残すのは「サイト」であって棋譜ではない。** 持つのは
// 「どのサイトのどの棋譜か」（source / source_id / source_url）と、一覧で
// 見分けるためのメタだけで、**KIF 本文は持たない。** 棋譜そのものを残すのは
// `Save`（棚）の役目で、**役割を混ぜないこと。**
//
// ⚠️ **どれを載せられるか・諸元をどう決めるかは kicho 側**（`Library.Watch`）。
// 載るのは**取り直せるもの**だけで、向こうが `ErrUnsupportedSource` で弾く
// （2026-09-12 時点では貼り付けだけが弾かれる。URL は `source_id` が URL
// そのものになったので取り直せる）。
// **ここに取得元ごとの分岐を書かないこと**（この節の外にある約束と同じ）。

// WatchEntry は仮の一覧 1 件。
//
// ⚠️ **`GameDetail` を返さないこと。** あちらは KIF 本文を持つ形なので、
// 空の本文を詰めて返すと「棋譜が取れている」ように見える。
// 復元したカードの中身はユーザが「更新」を押した時点で `Refresh` が取りに行く。
type WatchEntry struct {
	Source   string `json:"source"`
	SourceID string `json:"sourceId"`
	// SourceURL は人が開いて確認できる URL。
	SourceURL string `json:"sourceUrl"`
	Event     string `json:"event"`
	Black     string `json:"black"`
	White     string `json:"white"`
	StartedAt string `json:"startedAt"` // RFC3339。未設定なら空文字
	// EndMark は終局の種別（例 "投了"）。対局中は空。
	EndMark string `json:"endMark"`
	// Finished は終局済みかどうか。
	Finished bool `json:"finished"`
	// Moves は最後に取得したときの手数。
	Moves int `json:"moves"`
}

func toWatchEntry(w store.Watch) WatchEntry {
	e := WatchEntry{
		Source:    w.Source,
		SourceID:  w.SourceID,
		SourceURL: w.SourceURL,
		Event:     w.Event,
		Black:     w.Black,
		White:     w.White,
		EndMark:   w.EndMark,
		Finished:  w.Finished(),
		Moves:     w.Moves,
	}
	if !w.StartedAt.IsZero() {
		e.StartedAt = w.StartedAt.Format(time.RFC3339)
	}
	return e
}

// Watches は仮の一覧を新しい順に返す（入力タブの取得カードの復元に使う）。
//
// ⚠️ **ここからサイトへは取りに行かない**（棚を読むだけで返す）。起動時の取り直しは
// 画面が復元して描いたあとに 1 枚ずつ `Refresh` を呼ぶ（2026-11-18。`fetchcards.ts` の `restore`）。
func (s *KifuService) Watches() ([]WatchEntry, error) {
	lib, err := s.library()
	if err != nil {
		return nil, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	list, err := lib.Watches(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WatchEntry, 0, len(list))
	for _, w := range list {
		out = append(out, toWatchEntry(w))
	}
	return out, nil
}

// Watch は取得したカードを仮の一覧に載せる（既にあれば内容を最新化する）。
//
// **諸元（source_url）は kicho が取得元から決め直す**ので、ここでは運ぶだけ
// （`Save` と同じ約束）。
func (s *KifuService) Watch(d GameDetail) (WatchEntry, error) {
	lib, err := s.library()
	if err != nil {
		return WatchEntry{}, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	w, err := lib.Watch(ctx, detailToFetched(d))
	if err != nil {
		return WatchEntry{}, describeKifuError(err)
	}
	return toWatchEntry(w), nil
}

// Unwatch は仮の一覧から外す（カードの「閉じる」）。
//
// ⚠️ **保存済みの棋譜は消えない。** 消えるのは「翌日また並べ直す」という約束だけ。
func (s *KifuService) Unwatch(source, sourceID string) error {
	lib, err := s.library()
	if err != nil {
		return err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	// ⚠️ **既に無いのを失敗にしないこと。** 目的は画面から消すことで、
	// 終局した棋譜を保存すると kicho 側が先に外している（`Library.Save`）。
	if err := lib.Unwatch(ctx, source, sourceID); err != nil &&
		!errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// UnwatchAll は仮の一覧を空にする。消した件数を返す。
//
// ⚠️ **画面からは呼んでいない**（2026-09-12 に入力タブの「クリア」を外した）。
// 1 枚ずつ「閉じる」で足りる（カードは 2〜3 枚）うえ、**「閉じる」は問い合わせ
// があるのに全部消すクリアは問い合わせ無し**という不揃いな操作だった。
// ⚠️ **画面に戻すなら「閉じる」と同じ作法（問い合わせ）にすること。**
func (s *KifuService) UnwatchAll() (int, error) {
	lib, err := s.library()
	if err != nil {
		return 0, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	return lib.UnwatchAll(ctx)
}

// SaveStudy は**今の検討を棚に登録する**（2026-09-16。Step 3）。
//
// **口は投了の行の右クリック →「棋譜に登録」だけ**（2026-10-09 に画面へ戻した）。
// 2026-09-26 に手順の見出しの「棋譜に登録」を外した —— **棋譜タブに入れるのは
// 終局してから**という使い方なのに、「再読み込み」の隣にあって押し間違えた。
// ⚠️ **終局していなければ断る**（`registerableLocked`）。終局は人の「投了」か
// 棋譜の終局印で立つので、**対局の途中で登録する事故が構造的に起きない。**
// ⚠️ **手順の見出しの行に戻さないこと。**
// 取得したカード・貼り付けたカードの「棋譜に保存」は別の口（`linkStudy` で結ぶ）。
//
// **撮った 1 局面から始めた検討にも「棚のどの棋譜か」を持たせるための口。**
// 入れれば `GameID` が付き、次からは棋譜タブから前の検討の続きを開ける
// （Step 2 の口にそのまま乗る）。
//
// ⚠️ **棚に入るのは本譜だけ**（`core/kifu` がまだ木を持っていない）。
// **枝が消えるわけではない** —— 木は控え（`ikkyoku/studies/`）にそのまま残り、
// 棋譜タブから開けば戻る。
//
// ⚠️ **既に棚の棋譜と結んでいるなら断ること。** 通すと**同じ対局が棚に 2 件**
// 並び、しかも**控えが新しいほうに移る**ので、前の行から開けなくなる。
func (s *KifuService) SaveStudy() (GameSummary, error) {
	if err := s.study.registerable(); err != nil {
		return GameSummary{}, err
	}
	// **直した手があれば訂正版として入れる**（2026-11-19。原本が親、直した本譜が子）。
	if s.study.correctionPending() {
		return s.saveCorrection()
	}
	// **自分で起こした検討は own として保存し直せる形で入れる**（2026-12-08。`ownkifu.go`）。
	// 撮った局面・新規対局・中継を追って起こした手順はここ。⚠️ **毎回新しい棋譜にしない**
	// （`ImportKIF` を通すと、あとでカードから保存し直したときに 2 件になる）。
	if key := s.study.ownKeyForSave(); key != "" {
		return s.SaveOwn(key)
	}
	text, err := s.study.exportKIF()
	if err != nil {
		return GameSummary{}, err
	}
	lib, err := s.library()
	if err != nil {
		return GameSummary{}, err
	}
	ctx, cancel := kifuDBContext()
	defer cancel()

	// ⚠️ **`ImportKIF` は毎回新しい棋譜として登録する**（取得元での一意な ID が
	// 無いため）。**押すたびに増える**ので、上の「既に結んでいるなら断る」が
	// そのまま歯止めになっている。
	rec, err := lib.ImportKIF(ctx, text)
	if err != nil {
		return GameSummary{}, describeKifuError(err)
	}
	// ⚠️ **結んでから控えを書かせること**（`saveNow`）。書かないと**索引に
	// 載らない**ので、次の起動まで「解析する」が続きから開かない。
	s.study.setGameID(rec.ID)
	s.study.saveNow()
	log.Info("検討を棚に登録しました", "id", rec.ID, "moves", rec.Moves)
	return toSummary(rec), nil
}
