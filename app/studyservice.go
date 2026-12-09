package app

import (
	"fmt"
	"strings"
	"sync"

	"github.com/ShinteLab/ikkyoku/legal"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
	"github.com/ShinteLab/kicho/store"
)

// StudyService は**確定した局面**を持つ Service（解析タブ）。
//
// ⚠️ **PositionService とは別の局面を持つ。同じものを 2 つの意味で使わない。**
//
//	PositionService … 訂正タブ。認識の誤りを直す面。**合法性を問わない**自由編集で、
//	                  手番も駒台の先後も未決でよい。**画像に見えたとおりの盤**
//	StudyService    … 解析タブ。手を選んで局面を進める面。**確定した局面が根**で、
//	                  ここから先は合法手だけを辿る（手を進める UI は次段）
//
// 受け渡しは `Adopt`（訂正タブの「この局面を解析する」）の 1 か所だけ。**写しを取る**
// ので、採ったあとに訂正タブ側をいじってもこちらは動かない（動くと、解析結果が
// どの局面の値なのか分からなくなる）。
//
// **戻れる。** 訂正タブへ戻って直し、もう一度 `Adopt` すればよい。そのとき前の
// 手順と解析結果は捨てる（別の局面の話になるため）。捨てるのはフロントではなく
// ここが `Adopt` のたびに根ごと入れ替えることで担保する。
//
// **永続化しない**（PositionService と同じ。2026-08-07 決定）。検討セッションは
// メモリ上に持つだけで、保存は明示的なエクスポート。
//
// **手順はここに乗る**（2026-08-11）。`position.Study` が「根 + 指した手の並び」を
// 持ち、合法手は `ikkyoku/legal`（engine）が出す。⚠️ **`ikkyoku → engine` の Go 依存が
// ここで戻るが、解析だけは USI 経由のまま**にすること（棋力の問題を設定の問題にした
// 意味が無くなる）。**用途が違う** —— こちらは手の検証であって解析ではない。
//
// **手順は木**（2026-08-13）。戻って別の手を指すと**枝が生える**（前の手順は消えない）。
// 木の形の最終形は `core/kifu` が持てるようになってから決める（`position` に仮置き）。
type StudyService struct {
	// src は訂正タブの局面。**読むのは Adopt の瞬間だけ。**
	src *PositionService

	// Emit は**局面が変わったこと**をフロントへ知らせる口（`study:changed`）。
	// 形は `AnalyzeService.Emit` と同じで、`_cmd/ikkyoku/wire.go` が起動時に 1 度だけ入れる。
	//
	// ⚠️ **nil でも動くこと**（設計原則3）。イベントを捨てても、**呼んだ窓は
	// 戻り値で描ける**ので今までどおり動く。効かなくなるのは**別の窓との連動**だけ。
	Emit EventEmitter

	// Camera は**中継を追うときの撮る側**（`followsession.go`。2026-10-11）。`_cmd/ikkyoku/wire.go` が `followcam.Camera`（`CaptureService.follow`）を
	// 起動時に 1 度だけ入れる。⚠️ **nil なら中継は追えない**（`StartFollow` が断る。ほかは今までどおり動く）。
	// ⚠️ **公開フィールドで差し込む**（メソッドにすると bindings に出る。`app/AGENTS.md`）。
	Camera FollowCamera
	// follow は中継の追従（`follower`。段取りと判断と、中継を追う 1 回の持ち物。`follower.go`）。
	follow follower

	mu sync.Mutex
	// play はエンジンとの対局（2026-12-03。`studyplay.go`）。⚠️ **読むときは `playLocked`**
	// （対局を始めたときの検討と今の検討が違えば、対局はもう無い）。
	play *playState
	// playEnd は最後に終わった対局の結果（`StudyState.PlayResult`）。
	playEnd playEnd
	// study は確定した局面を根にした検討（手順を含む）。まだ採っていなければ nil。
	//
	// ⚠️ **局面を単体で持たない。** 「今の局面」は根 + 手順から組み立てるもので、
	// 別に持つと手順とずれる（どちらが本当か分からなくなる）。
	study *position.Study
	// game は対局の素性（対局者・棋戦・日時）。**棋譜を読んだときだけ埋まる。**
	//
	// ⚠️ **ikkyoku で対局者フィールドを定義し直さないこと**（`position.Game` は
	// `core/kifu.Document` のエイリアス）。今使っているのは対局者名だけだが、
	// 棋戦名や日時が要るようになってもここから足せる。
	//
	// ⚠️ **根を入れ替えたら捨てること。** 撮った局面にも新規対局にも対局者は
	// 居ないので、前の棋譜の名前が残っていると**別の対局の名前を今の盤に出す**。
	game position.Game
	// sourceURL は棋譜の取得元（**URL から読んだときだけ埋まる**。2026-08-13）。
	//
	// **再取得できることが分かるのはここだけ**なので、`StudyState` に載せて
	// 手順の見出しに「再読み込み」を出す鍵にする。⚠️ **根を入れ替えたら捨てること**
	// —— 撮った局面にも貼り付けた棋譜にも新規対局にも取得元は無いので、
	// 残っていると**別の対局の URL で今の手順を上書きできてしまう**。
	sourceURL string
	// gameID は棚（`kicho`）の棋譜 id（**棚から開いたときだけ埋まる**。2026-09-16）。
	//
	// **控えをこの棋譜に紐づける鍵**（`StudyRecord.GameID`）。次に同じ棋譜を
	// 棚から開いたとき、**前の検討がそのまま戻る**のはこれがあるから。
	//
	// ⚠️ **`sourceURL` とは別物。** あちらは**取り直す先**（URL）で、こちらは
	// **棚のどの行か**。URL から取っただけで棚に入れていない棋譜は
	// `sourceURL` だけが埋まる。
	//
	// ⚠️ **根を入れ替えたら捨てること**（`sourceURL` と同じ）。撮った局面にも
	// 新規対局にも棚の行は無いので、残っていると**別の対局の控えを上書きする**。
	gameID string
	// kifuFollow は**取得元の URL を自動で取り直しているか**（2026-09-26）。
	//
	// ⚠️ **持っているのは入切だけ。** 取り直す間隔を刻むのはフロントの持ち主の窓
	// （連続解析が走っているかを知っているのがそちらだけなので）。ここに置くのは
	// **どの窓でも同じ入切が見える**ようにするため（`StudyState.KifuFollow`）。
	//
	// ⚠️ **`sourceURL` を捨てるところでは必ず一緒に切ること** —— 残ると、
	// 取り直す先が無いのに「自動更新中」と出る。⚠️ **設定ファイルにも控えにも
	// 持たない**（その場かぎり。再起動や前の検討を開き直したら切れている）。
	kifuFollow bool
	// sourceKey は**この検討の出どころの鍵**（2026-09-26。`studykey.go`）。
	//
	// 中継カードなら取得元、貼り付けなら本文のハッシュ。**棚に入っていない検討を、
	// あとから同じ棋譜に結び直す**ための手掛かりで、控えに一緒に書く。
	// ⚠️ **`sourceURL` を捨てるところでは一緒に捨てること**（撮った局面にも
	// 出どころは無い。残ると**別の棋譜の控えと結ばれる**）。新規対局は**新しく振った**
	// 自分の棋譜の鍵（own。2026-12-08。`newOwnKey`）を持つ —— 前の鍵を残すのとは違う。
	sourceKey string
	// card は**入力タブに「自分の棋譜」のカードを出すか**（2026-12-08。`ownkifu.go`）。
	//
	// 立つのは新規対局と、自分で起こした検討で中継を追い始めたときだけ（鍵は own。`newOwnKey`）。
	// 控えに一緒に書く（`StudyRecord.Card`）。⚠️ **根を入れ替えたら落とす**（`newSessionLocked`）——
	// 残ると、撮った別の局面や読んだ棋譜がカードとして並ぶ。
	card bool
	// rev は状態の版（**変えるたびに 1 つ進む**。2026-09-08）。
	//
	// **どの窓がどこまで描いたかを揃えるための番号。** `study:changed` は
	// メソッドの戻り値とは**別の経路**で届くので、**順番が入れ替わりうる**
	// （続けて手を辿ると、古い局面のイベントが後から届く）。受け取る側は
	// 「**既に描いた版より新しいときだけ描く**」で弾ける。
	//
	// ⚠️ **画面に出す数ではない。** 手数とは何の関係も無い。
	rev int
	// session は今の検討の id（**控え 1 ファイルの鍵**。2026-09-16）。
	//
	// ⚠️ **根を入れ替えたら振り直すこと**（`newSessionLocked`）。別の対局の話に
	// なったのに同じ id で書くと、**前の検討の控えが上書きされる。**
	//
	// ⚠️ **棚（`kicho`）の id とは無関係。** 中継を撮っている最中は棚に行が
	// 作れないので、**同一性を棋譜から借りない**（`studyrecord.go`）。
	session string
	// dirty は**控えを書き直す必要がある**ことを知らせる口（`StudyStore` が入れる）。
	//
	// ⚠️ **nil でも動くこと**（設計原則3）。控えはおまけで、**無いと解析が
	// できないものにしない。**
	// ⚠️ **ロックを持ったまま呼ぶので、ここで待たないこと**（詰まる）。
	dirty func()
	// save は**今すぐ控えを書かせる**口（`StudyStore` が入れる。2026-09-16）。
	//
	// ⚠️ **セッションを入れ替える前に呼ぶこと**（`saveNow`）—— 間引きの幅
	// （3 秒）のあいだに入れ替えると、**直前までの手と評価値が前のセッションから
	// 落ちる**。⚠️ **nil でも動くこと**（設計原則3）。
	save func()
	// resume は**出どころの鍵が同じ控え**を今の検討と入れ替える口（`StudyStore` が入れる。
	// 2026-09-26。`studykey.go`）。戻せなければ false。
	//
	// ⚠️ **nil でも動くこと**（設計原則3）。無ければ棋譜を普通に読み込むだけ。
	// ⚠️ **ロックを持ったまま呼ばないこと**（向こうが `adoptSession` でロックを取る）。
	resume func(key string) (StudyState, bool)
	// evals は手順の 1 手ごとの評価値（評価値グラフ。2026-08-12）。
	//
	// ⚠️ **置き場所がここなのは、記録が手順に紐づくから。** 節点を消す操作
	// （`DropFrom`・根の入れ替え）を知っているのはここだけなので、
	// **どこまでを捨てるかの判断もここに置く**（`AnalyzeService` は記録を頼むだけ）。
	evals evalStore

	// fix は原本と直しの表（棋譜の誤記を直す。`kifufix.go`）。⚠️ **根を入れ替えたら捨てる**（`newSessionLocked`）。
	fix kifuFixState
	// flagsOf は棚の棋譜の指摘と kicho のエラーの印を読む口（`KifuService` が入れる）。⚠️ **nil でも動くこと**。
	// ⚠️ **ロックを持ったまま呼ばないこと**（棚を読む）。
	flagsOf func(gameID string) ([]store.Flag, int)
	// addFlag は棚の棋譜に指摘を付ける口（`KifuService` が入れる。反則手の指摘）。⚠️ **nil でも動くこと**。
	addFlag func(gameID string, move int, reason, by string) error
	// namesOf は棚の棋譜で**人が直した対局者名**を読む口（`KifuService` が入れる。2026-12-08）。
	// ⚠️ **nil でも動くこと**・⚠️ **ロックを持ったまま呼ばないこと**（棚を読む）。
	namesOf func(gameID string) (black, white string)
	// shelfBlack / shelfWhite は棚の棋譜で人が直した対局者名（2026-12-08。読むのは `refreshFlags`）。
	//
	// **解析タブの勝率バーの名前に重ねるだけ**（`StudyState.Black` / `White`）。⚠️ **`game` に書かないこと** ——
	// `game` は控えにも KIF の書き出しにも入るので、重ねた名前が本文に入り、自分の棋譜（own）を保存し直すと
	// 棚の「取得した値」が直した名前になる（直した列が取得した値と同じになり、取り消しても元の名前に戻らない）。
	// ⚠️ **控えに書かない**（棚が本物。開くたびに読み直す）。根を入れ替えたら捨てる（`newSessionLocked`）。
	shelfBlack, shelfWhite string
}

func NewStudyService(src *PositionService) *StudyService {
	s := &StudyService{src: src}
	s.initFollower()
	return s
}

// StudyState は解析タブが描くのに要るもの一式。
//
// **EditState とは別の型にしてある。** 見た目が似ていても中身の意味が違う
// （あちらは「直している最中の局面」、こちらは「確定した局面」）ので、
// 片方の型をもう片方に流用しない。訂正の道具（在庫の負の値・足りない駒）は
// ここには要らない。
type StudyState struct {
	// Loaded はまだ何も採っていなければ false。
	Loaded bool `json:"loaded"`
	// BoardSFEN は盤面部分の SFEN。盤を描くのに使う。
	BoardSFEN string `json:"boardSfen"`
	// SFEN は局面全体の SFEN。**確定しているので必ず埋まる**
	// （Adopt が確定していない局面を断るため）。
	SFEN string `json:"sfen"`
	// Turn は 1=先手番 / 2=後手番（0 は Loaded == false のときだけ）。
	Turn      int    `json:"turn"`
	TurnLabel string `json:"turnLabel"`
	// MoveNumber は SFEN の数え方の手数（0 は不明）。
	MoveNumber int `json:"moveNumber"`
	// Hands は駒台。**訂正タブと違い未決は残っていない**（確定した局面なので）。
	Hands []position.Stock `json:"hands"`
	// Warnings は局面として成立していない点。**確定を止めはしない**
	// （詰将棋のような「論理的におかしくても正しい」局面があるため。設計原則3）。
	// 解析タブでも出しておくのは、変な評価値が出たときの手掛かりになるから。
	Warnings []string `json:"warnings"`
	// Black / White は対局者名（**棋譜を読んだときだけ埋まる。無ければ空**）。
	//
	// 勝率バーの左右に出す。⚠️ **空のときに「先手」「後手」で埋めないこと** ——
	// 名前が分かっているのか、既定を出しているだけなのかが区別できなくなる。
	// **既定の文言は表示側が持つ。**
	Black string `json:"black"`
	White string `json:"white"`
	// Handicap は手合割（**平手なら空**。2026-09-12）。
	//
	// **駒落ちかどうかを画面が知るための 1 つの口。** 対局者名の既定を
	// 「先手／後手」から「下手／上手」に替えるのに使う。
	// ⚠️ **これで局面の解釈を変えないこと** —— 落ちている駒も手番も
	// 根の SFEN が既に持っている（駒落ちの初手は上手＝後手）。
	// ⚠️ **平手を "平手" と書いて埋めない** —— 「駒落ちか」の判定が
	// 文字列比較 1 つで済まなくなる。
	Handicap string `json:"handicap"`
	// SourceURL は棋譜の取得元（**URL から読んだときだけ埋まる**。2026-08-13）。
	//
	// **空でなければ「再読み込み」を出す**（`ReloadKifu`）。⚠️ **フロントで
	// URL 欄の中身から判断しないこと** —— 入力タブの欄はいつでも書き換えられるので、
	// **今の手順がどこから来たか**とは別物になる。
	SourceURL string `json:"sourceUrl"`
	// GameID は棚（`kicho`）の棋譜 id（**棚と結んでいるときだけ**。2026-09-16）。
	//
	// **棋譜タブのどの行とこの検討が結ばれているか。** 棋譜タブから開いたとき・
	// 同じ出どころの棋譜を棋譜タブに入れたとき（`linkStudy`）に付く。
	// ⚠️ **空が普通**（撮った 1 局面・貼り付け・URL から取っただけ）。
	// （2026-09-26 まで「棚に登録する」のアイコンの出し分けに使っていた。今は画面の
	// 出し分けには使っていない）
	//
	// ⚠️ **id を画面に出すためのものではない**（人が読む値ではない）。
	GameID string `json:"gameId"`
	// KifuFollow は**取得元の URL を自動で取り直しているか**（2026-09-26）。
	//
	// ⚠️ **どの窓でも同じ入切を見せるための口。** 取り直す間隔を刻むのは
	// フロントの持ち主の窓（`FollowKifu` を呼ぶ）。`SourceURL` が空なら必ず偽。
	KifuFollow bool `json:"kifuFollow"`
	// CanResign は**今ここで手番の側が投了できるか**（駒台のそばの「投了」。2026-10-09）。
	// 本譜の先端を見ていて、まだ終局しておらず、URL から読んだ棋譜でないとき。
	// ⚠️ **中継を追っているかは見ていない**（Go 側に無い）—— 押させないのはフロント。
	//
	// ⚠️ **対局中は「自分の手番か」だけ**（2026-12-03。対局の手は枝なので本譜の先端の条件は外す。
	// URL から読んだ棋譜でも押せる）。押すと対局を終えるだけで終局印は立てない。
	CanResign bool `json:"canResign"`
	// CanUnresign は**投了を取り消せるか**（投了の行の右クリック）。自分で投了していて、
	// まだ棋譜タブに登録していないとき。
	CanUnresign bool `json:"canUnresign"`
	// CanRegister は**棋譜タブに登録できるか**（投了の行の右クリック。`KifuService.SaveStudy`）。
	// 本譜が終局で終わっていて、まだ棋譜タブと結んでおらず、URL から読んだ棋譜でないとき。
	// ⚠️ **フロントで同じ判定を書かないこと**（判断は `registerableLocked` の 1 か所）。
	CanRegister bool `json:"canRegister"`
	// RegisterLabel は投了の行の登録の項目名（直した手があれば「訂正版として登録」。2026-11-19）。
	RegisterLabel string `json:"registerLabel"`

	// KifuStop は原本を読み進められなかった手（手順リストの ⚠ の行。読めたなら nil。2026-11-19）。
	// ⚠️ **節点ではない**（終局の行と同じ）。描くのはフロント、出すかどうかは Go。
	KifuStop *KifuStop `json:"kifuStop"`
	// MoveMarks は手の後ろの印（直した手 ✎・枝に下がった原本の手・指摘 ⚑）。
	MoveMarks []MoveMark `json:"moveMarks"`
	// MoveActions は手の右クリックで出す直し・指摘の項目（⚠️ **出す条件は Go**。フロントで手数を比べない）。
	MoveActions []MoveAction `json:"moveActions"`

	// RootSFEN は根の局面（採ったときの局面）。**同じ対局かを見る鍵**（手順リストが畳み方を覚え直す）。
	// ⚠️ **エンジンに渡す局面ではない**（2026-12-09。仕切り直しの先では Played はその節点から。`analyzeTarget`）。
	RootSFEN string `json:"rootSfen"`
	// First は根までに指された手数（＝**棋譜の手数の起点**）。
	//
	// ⚠️ **`Move.Number` は根からの手数で、棋譜の手数ではない**（あちらは `GoTo` に
	// 渡す値も兼ねているので、起点をずらせない）。撮った 41 手目の局面を根にすると
	// `Move.Number` は 1 から始まるので、**画面に手数として出すときは First を足す**。
	// 評価値グラフの横軸（`EvalGraph.First`）と**同じ値**にすること。
	First int `json:"first"`
	// Nodes は手順ツリーの全部の手（**表示順**。日本語表記つき）。
	//
	// ⚠️ **一直線ではない**（2026-08-13）。`Depth` が字下げ、`Main` が本譜側。
	// 並びは「その手 → 枝 → 本譜の続き」で、**ある手の子孫は必ずその直後に固まる**。
	Nodes []position.Node `json:"nodes"`
	// RootComment は**開始局面のコメント**（棋譜の最初の手より前の `*` 行。2026-10-04）。
	// 手のコメントは `Node.Comment`。
	RootComment string `json:"rootComment,omitempty"`
	// CurrentID は今見ている節点（0 なら根）。**手順リストの現在位置。**
	CurrentID int `json:"currentId"`
	// MainTip は**本譜の先端**の節点（手が 1 つも無ければ 0 ＝ 根）。
	//
	// **中継を追うときの繋ぎ先**（`followProbe`）で、⚠️ **`CurrentID` とは別物** ——
	// ユーザーが枝の途中を読んでいるのは普通にある。
	// ⚠️ **`Nodes` を走査して `Main` の最後を探さないこと**（フロントで同じ判定を
	// 書くと、「分岐にする」で下げた手の扱いが割れる）。
	MainTip int `json:"mainTip"`
	// Line は今の経路の節点 id（**ply 番目がその手数の節点**。先頭は根の 0）。
	//
	// ⚠️ **連続解析が次に進む先はここから取る。** 枝に居るならその枝を辿る。
	Line []int `json:"line"`
	// Ply は今どこまで進めて見ているか（0 なら根）。
	//
	// **len(Line)-1 より小さいことがある**（戻って見ている状態）。
	Ply int `json:"ply"`
	// Played は今の局面までの手（USI）。**解析に渡す moves そのもの**（仕切り直しの先なら、その節点から）。
	Played []string `json:"played"`
	// LastMove は**今の局面に至った最後の手**（居た場所と動いた場所。根なら nil。2026-10-07）。
	//
	// 解析タブの盤で「何を指したか」を薄く塗るのに使う。⚠️ **座標は `legal.Parse` で作る**
	// （フロントで `Played` の USI を解釈しないこと。読み替えを 2 か所に書くと 1 マスずれても気づけない）。
	// 打ちは `FromRank` / `FromFile` が -1。
	LastMove *legal.Move `json:"lastMove"`
	// Legal は今の局面で指せる手。**駒をクリックしたときに光らせる先。**
	//
	// ⚠️ **同じ移動先に成りと不成の 2 つが並ぶことがある。** どちらを指すかは
	// 人が決めることなので、**Go 側で片方に丸めないこと**（UI が聞く）。
	Legal []legal.Move `json:"legal"`
	// LegalError は合法手を出せなかった理由（出せたなら空）。
	//
	// ⚠️ **これはエラーにしない**（設計原則3）。玉の欠けた局面などでは手を進められ
	// ないが、盤は描けるし解析タブに居ることもできる。**手が指せなくなるだけ。**
	LegalError string `json:"legalError"`

	// Play はエンジンとの対局（2026-12-03。**対局していなければ nil**）。どの窓でも同じ対局を見せるための口で、
	// エンジンに考えさせて指させる繰り返しはフロント（`sidepane.ts`）。
	Play *PlayInfo `json:"play"`
	// PlayResult は**最後に終わった対局の結果**（「詰ませました（あなたの勝ち）」など。無ければ空）。
	// ⚠️ **根を入れ替えたら出さない**（別の局面の話になる）。
	PlayResult string `json:"playResult"`
	// MateProblem は**根が詰将棋か**（2026-12-03）。攻方の玉が無い局面は同梱エンジンにしか読ませない
	// （`analyze`）ので、「エンジンと対局」のモーダルが選べるエンジンを絞るのに使う。
	MateProblem bool `json:"mateProblem"`

	// Rev は状態の版（**変わるたびに 1 つ進む**。2026-09-08）。
	//
	// ⚠️ **画面に出すものではない。** `study:changed` は戻り値と別の経路で届くので、
	// **自分が既に描いたもの**と**遅れて届いた古いもの**をこれで弾く
	// （フロントは「既に描いた版より新しいときだけ描く」）。
	Rev int `json:"rev"`
}

// Adopt は訂正タブの局面を採って、解析タブの根にする。
//
// ⚠️ **確定していない局面は採らない。** 手番か駒台の先後が未決だと
// `position.Position.SFEN()` がエラーを返すので、そのまま理由として返す。
// ここで先手に倒すと、決めていない手番でエンジンが読むことになる（設計原則5）。
// **これは警告ではなくエラー** —— 決めてもらう以外に手が無い。
func (s *StudyService) Adopt() (st StudyState, err error) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(st, err) }()
	// ⚠️ **入れ替える前に控えを書かせること**（2026-09-16）。**根を入れ替えると
	// 別のセッションになる**ので、間引きの幅（3 秒）のあいだに入れ替えると
	// **直前までの手と評価値が前のセッションから落ちる。**
	// ⚠️ **ロックを取る前に呼ぶこと**（向こうがロックを取る）。
	s.saveNow()
	// ⚠️ **ここで向きが直る。** 撮った画像が後手目線なら、盤・先後・駒台・手番を
	// まとめて 180 度回した写しが返る（`PositionService.adoptPosition`）。
	// 訂正タブ側は撮った向きのままで、**回るのはこの 1 回だけ**。
	p, rotated := s.src.adoptPosition()
	if p == nil {
		return s.State(), fmt.Errorf("まだ局面がありません")
	}
	// 確定しているかの判定は SFEN が組み上がるかどうかそのもの。
	if _, err := p.SFEN(); err != nil {
		return s.State(), err
	}
	if err := foulOf(p); err != nil {
		return s.State(), err
	}

	s.mu.Lock()
	// **根ごと入れ替える。** 前の手順と（呼び出し側が消す）解析結果は捨てる ——
	// 別の局面の話になるので、残すと「どちらの局面の手順か」が分からなくなる。
	s.study = position.NewStudy(p)
	// **対局者も捨てる**（撮った局面に対局者は付いていない）。
	s.game = position.Game{}
	// **取得元も捨てる**（撮った局面に取得元は無い）。
	s.sourceURL = ""
	s.kifuFollow = false
	s.sourceKey = ""
	// **棚の行も捨てる**（撮った局面は棚のどの棋譜でもない）。
	s.gameID = ""
	// **評価値グラフも捨てる。** 別の局面から始まる別の手順なので、前の折れ線を
	// 残すと**違う対局の評価値が同じ横軸に並ぶ。**
	s.newSessionLocked()
	st = s.changed()
	s.mu.Unlock()

	log.Info("局面を解析タブへ採りました", "sfen", st.SFEN, "rotated", rotated)
	return st, nil
}

// foulOf は**局面として成り立っていない点**を返す（無ければ nil。2026-10-09）。
//
// 確定させると、そのまま解析にも中継の追い始めにも使われる（二歩の局面から追い始めた。実機で踏んだ）。
// 中身は `position.Position.Warnings()` そのもので、**属性ごとに許すものはあちらが既に外している**:
//
//   - 平手（属性なし）… 何も許さない（二歩・行き所のない駒・玉の数・駒数の超過。足りない駒は未決で先に断る）
//   - 駒落ち（`HandsFixed`）… **駒が少ないことだけ**許す（二歩などは平手と同じく駄目）
//   - 詰将棋（`MateProblem`）… **攻方（先手）の玉が無いことだけ**許す（玉方の玉は要る。二歩なども駄目）
//
// ⚠️ **ここで属性を見て許すものを足さないこと**（許す範囲は `Warnings()` の 1 か所で決める。
// 訂正タブの警告と、確定を断る理由が食い違わないように）。⚠️ **自前で検証を書かない**。
func foulOf(p *position.Position) error {
	if w := p.Warnings(); len(w) > 0 {
		return fmt.Errorf("局面がおかしいので確定できません: %s", strings.Join(w, " / "))
	}
	return nil
}

// Session は今の検討の id（根を入れ替えるたびに振り直る。2026-10-09）。
//
// `_cmd/ikkyoku` の `CaptureService` が、**中継を追う盤（マスタ）にする訂正した 1 枚が、
// 今の根を採った 1 枚か**を確かめるのに使う（棋譜や新規対局で根を入れ替えたら使わない）。
//
// ⚠️ **`//wails:ignore` を外さないこと**（`main` から渡す口。フロントの API ではない）。
//
//wails:ignore
func (s *StudyService) Session() string {
	return s.currentSession()
}

// currentSession は今の検討の控えの id（**控えの書き直しが今の検討とぶつからないか**
// を見るため。公開しない）。
func (s *StudyService) currentSession() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session
}

// mainTipID は本譜の先端の節点（組み立てられなければ根）。**画面へ出す用。**
func mainTipID(st followTree) int {
	id, _, err := st.MainTip()
	if err != nil {
		return 0
	}
	return id
}

// rootSFEN は根の局面の SFEN（組み上がらなければ空）。**同じ対局かの判定用。**
func rootSFEN(s followTree) string {
	v, err := s.Root().SFEN()
	if err != nil {
		return ""
	}
	return v
}

// State は今の状態を返す（何も変えない）。フロントの初期表示用。
func (s *StudyService) State() StudyState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state()
}

// Clear は解析タブを空に戻す（根・対局者・取得元・評価値を全部捨てる）。
//
// ⚠️ **撮り直しでは呼ばない**（2026-08-22 にフロントの呼び出しを外した）。
// **撮ることと、解析している局面を捨てることは別の操作** —— 学習データを
// 集めるために撮る使い方では、**解析している局面はそのまま**でないと
// 撮るたびに検討が消える。捨てるのは「この局面を解析する」を押したときで、
// **そこは `Adopt` が根ごと入れ替えるので、先回りして消す必要が無い。**
//
// **入口は解析タブの黒地の右クリックの「解析を閉じる」**（2026-12-06。`studytab.ts` の `closeStudy`）。
// ⚠️ **控えは消さない**（同じ棋譜を開き直せば続きが出る）。空のまま終えると次の起動で
// 前の検討を開かないのは `StudyStore.markClosedEmpty` の印。
// **撮った時点で呼ぶ形に戻さないこと。**
func (s *StudyService) Clear() (st StudyState) {
	// ⚠️ **`publish` はロックの外で走らせること**（`defer` は LIFO なので、
	// ここで登録しておけば `s.mu.Unlock()` の**後**に走る）。
	defer func() { s.publish(st, nil) }()

	// ⚠️ **入れ替える前に控えを書かせること**（2026-09-16）。**根を入れ替えると
	// 別のセッションになる**ので、間引きの幅（3 秒）のあいだに入れ替えると
	// **直前までの手と評価値が前のセッションから落ちる。**
	// ⚠️ **ロックを取る前に呼ぶこと**（向こうがロックを取る）。
	s.saveNow()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.study = nil
	s.game = position.Game{}
	s.sourceURL = ""
	s.kifuFollow = false
	s.sourceKey = ""
	s.gameID = ""
	s.newSessionLocked()
	return s.changed()
}

// nodeLocked は節点の写しを引く（0 は根。**消えていれば false**）。
func (s *StudyService) nodeLocked(id int) (position.Node, bool) {
	if id == 0 {
		return position.Node{}, true
	}
	for _, n := range s.study.Nodes() {
		if n.ID == id {
			return n, true
		}
	}
	return position.Node{}, false
}

// changed は**変えたあとの状態**を作る（`rev` を 1 つ進める）。
//
// ⚠️ **読むだけのときは `state()` を使うこと。** `rev` は「別の窓が描き直すべきか」
// の判断そのものなので、何も変えていないのに進めると**全部の窓が無駄に描き直す**。
// ⚠️ **ロックを取った状態で呼ぶこと。**
func (s *StudyService) changed() StudyState {
	s.rev++
	s.markDirty()
	return s.state()
}

// markDirty は**控えを書き直す必要がある**ことを知らせる（2026-09-16）。
//
// ⚠️ **ロックを取った状態で呼ぶこと**（呼ぶ側が既に持っている）。
// ⚠️ **ここで書かないこと** —— ディスクへの書き込みをロックの中でやると、
// **解析の途中経過が届くたびに待たされる**（深さが進むたび・エンジンの数だけ来る）。
// 知らせるだけで、間引くのも書くのも `StudyStore` の仕事。
func (s *StudyService) markDirty() {
	if s.dirty != nil {
		s.dirty()
	}
}

// publish は「解析タブの局面が変わった」を**全部の窓へ**知らせる（`study:changed`）。
//
// **これが別ウィンドウとの連動の土台**（2026-09-08）。以前は変更の結果を
// **戻り値だけ**で返していたので、**呼んだ窓しか気づけなかった**。
//
// ⚠️ **ロックを外してから呼ぶこと。** 先はフロントなので、ロックを持ったまま
// 渡すと、そこから戻ってきた呼び出しと噛み合う余地がある。**`defer` は LIFO** なので、
// `s.mu.Unlock()` より**先に登録**すれば後に走る（各メソッドの先頭に置いてあるのはこのため）。
//
// ⚠️ **失敗したときは出さない**（状態は変わっていない）。出すと全部の窓が
// 同じ絵を描き直すだけになる。
func (s *StudyService) publish(st StudyState, err error) {
	if err != nil || s.Emit == nil {
		return
	}
	s.Emit("study:changed", st)
}

// state はロックを取った状態で呼ぶこと。
func (s *StudyService) state() StudyState {
	if s.study == nil {
		return StudyState{
			Hands: []position.Stock{}, Warnings: []string{},
			Nodes: []position.Node{}, Line: []int{},
			Played: []string{}, Legal: []legal.Move{},
			MoveMarks: []MoveMark{}, MoveActions: []MoveAction{},
			Rev: s.rev,
		}
	}
	// **描くのは常に「今見ている局面」**（根 + 手順の ply 手目まで）。
	// 根と混ぜないこと —— 手を進めたのに根の盤が出ると、何を見ているのか分からない。
	cur := s.study.Current()
	full, _ := cur.SFEN() // Adopt が通っている以上ここは埋まる
	root, _ := s.study.Root().SFEN()
	warnings := cur.Warnings()
	if warnings == nil {
		warnings = []string{}
	}
	// ⚠️ **合法手が出せなくても局面は返す**（設計原則3）。手が指せなくなるだけで、
	// 盤も評価値もそのまま使える。
	moves, err := s.study.Legal()
	legalErr := ""
	if err != nil {
		moves, legalErr = []legal.Move{}, err.Error()
	}
	played := s.study.Played()
	nodes := s.study.Nodes()
	aligned := s.alignedLocked(nodes)
	fixActs := s.fixActionsLocked()
	acts := []MoveAction{}
	for _, a := range fixActs {
		if a.ID != 0 {
			acts = append(acts, a.MoveAction)
		}
	}
	registerLabel := "棋譜に登録"
	if s.hasFixesLocked() {
		registerLabel = "訂正版として登録"
	}
	var last *legal.Move
	if n := len(played); n > 0 {
		if m, ok := legal.Parse(played[n-1]); ok {
			last = &m
		}
	}
	return StudyState{
		Loaded:      true,
		BoardSFEN:   cur.BoardSFEN(),
		SFEN:        full,
		Turn:        int(cur.Turn),
		TurnLabel:   cur.Turn.String(),
		MoveNumber:  cur.MoveNumber,
		Hands:       cur.Inventory(),
		Warnings:    warnings,
		RootSFEN:    root,
		First:       s.moveBaseLocked(),
		Nodes:       nodes,
		RootComment: s.study.RootComment(),
		CurrentID:   s.study.CurrentID(),
		MainTip:     mainTipID(s.study),
		Line:        s.study.Line(),
		Ply:         s.study.Ply(),
		Played:      played,
		LastMove:    last,
		Legal:       moves,
		LegalError:  legalErr,
		Black:       shownName(s.shelfBlack, s.game.Black),
		White:       shownName(s.shelfWhite, s.game.White),
		Handicap:    handicapLabel(s.game.Handicap),
		SourceURL:   s.sourceURL,
		GameID:      s.gameID,
		KifuFollow:  s.kifuFollow,
		CanResign:   s.canResignLocked(),
		CanUnresign: s.gameID == "" && s.study.RecordEndByHand(),
		CanRegister: s.registerableLocked() == nil,
		Rev:         s.rev,

		Play:        s.playInfoLocked(),
		PlayResult:  s.playResultLocked(),
		MateProblem: s.study.Root().MateProblem,

		RegisterLabel: registerLabel,
		KifuStop:      s.kifuStopLocked(aligned, fixActs),
		MoveMarks:     s.moveMarksLocked(nodes, aligned),
		MoveActions:   acts,
	}
}

// registerableLocked は**今の検討を棋譜タブに登録できるか**（できなければ理由。2026-10-09）。
//
// ⚠️ **終局していなければ断る** —— 対局の途中で誤って登録する事故を防ぐのがこの機能の
// 目的（以前は手順の見出しの「再読み込み」の隣にボタンがあって押し間違えた）。
// ⚠️ **URL から読んだ棋譜は中継カードの「保存」で入れる**（取得元の原本のまま入る）。
func (s *StudyService) registerableLocked() error {
	// **直した手があれば訂正版として登録する**（2026-11-19）。原本（親）と直した本譜（子）が親子で入るので、
	// 棚と結んでいても URL から読んでいても通す。⚠️ **同じ本譜で 2 度登録しない**。
	if s.study != nil && s.hasFixesLocked() {
		switch {
		case !s.endedOnMainLocked():
			return fmt.Errorf("終局していません（直して原本の最後まで読めると、訂正版として登録できます）")
		case s.fix.registered == mainDigest(s.study.MainLine()):
			return fmt.Errorf("この本譜はもう訂正版として登録しました")
		}
		return nil
	}
	switch {
	case s.study == nil:
		return fmt.Errorf("まだ局面がありません")
	case s.gameID != "" && !isOwnKey(s.sourceKey):
		// ⚠️ **自分の棋譜（own）は断らない**（2026-12-08）—— 同じ棋譜を保存し直すだけ（`KifuService.SaveOwn`）。
		return fmt.Errorf("この検討は既に棋譜タブの棋譜と結んでいます（棋譜タブの「解析する」で続きから開けます）")
	case s.sourceURL != "":
		return fmt.Errorf("URL から読んだ棋譜は入力タブの「保存」で棋譜タブに入れてください")
	case !s.endedOnMainLocked():
		return fmt.Errorf("終局していません（投了すると棋譜タブに登録できます）")
	}
	return nil
}
