package app

import (
	"strings"
	"testing"
	"time"

	"github.com/ShinteLab/kicho/store"
)

// 棋譜の情報を直す（2026-12-08。棋戦名だけから 5 項目に広げた。`KifuService.Annotate`）。
//
// ⚠️ 歯止めは —— **取得した値を書き換えないこと**（`GameSummary.Black` などは取得した値のまま運ぶ。
// まとめて渡すと画面から取得元の値が消える）・**日付の無い棋譜に日付を入れれば一覧のその位置に並び、
// 日付の絞り込みにも当たること**（ユーザーが困っていたこと）・**時刻の無い日付は日本時間で読むこと**
// （UTC で読むと前の日になる）・**開いている棋譜の対局者名がすぐ変わること**・
// **直した名前が KIF の書き出しに入らないこと**（自分の棋譜を保存し直すと、棚の「取得した値」が
// 直した名前になって取り消しても戻らなくなる）。

func TestKifuServiceAnnotateAllHeaders(t *testing.T) {
	svc, _ := newTestKifuService(t)
	at := time.Date(2026, 7, 29, 0, 0, 0, 0, time.UTC)
	save := func(id string, started time.Time) GameSummary {
		d := GameDetail{
			GameSummary: GameSummary{Source: store.SourceShogiLive, SourceID: id, Black: "先手太郎", White: "後手花子",
				Place: "会館"},
			KIF: "先手：先手太郎\n後手：後手花子\n手数----指手---------消費時間--\n   1 ７六歩(77)\n",
		}
		if !started.IsZero() {
			d.StartedAt = started.Format(time.RFC3339)
		}
		g, err := svc.Save(d)
		if err != nil {
			t.Fatalf("Save: %v", err)
		}
		return g
	}
	dated := save("oui/kifu/67/a", at)
	undated := save("oui/kifu/67/b", time.Time{})

	// 日付の無い棋譜に日付（時刻なし）と対局者・場所を入れる。
	got, err := svc.Annotate(undated.ID, GameAnnotation{BlackEdited: "羽生善治", WhiteEdited: " 谷川浩司 ",
		PlaceEdited: "将棋会館", StartedAtEdited: "2026-08-01"})
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if got.BlackEdited != "羽生善治" || got.WhiteEdited != "谷川浩司" || got.PlaceEdited != "将棋会館" {
		t.Errorf("直した値 = %+v", got.GameSummary)
	}
	if got.Black != "先手太郎" || got.White != "後手花子" || got.Place != "会館" || got.StartedAt != "" {
		t.Errorf("取得した値が書き換わっています: %+v", got.GameSummary)
	}
	want := time.Date(2026, 8, 1, 0, 0, 0, 0, jst)
	if ts, err := time.Parse(time.RFC3339, got.StartedAtEdited); err != nil || !ts.Equal(want) {
		t.Errorf("StartedAtEdited = %q, want %v（時刻の無い日付は日本時間の 0 時）", got.StartedAtEdited, want)
	}

	// 一覧の並びは直した日付が勝つ（日付の無い棋譜は末尾に沈んでいた）。
	list, err := svc.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list.Games) != 2 || list.Games[0].ID != undated.ID || list.Games[1].ID != dated.ID {
		t.Errorf("並び = %v, want 日付を入れた棋譜が先頭", list.Games)
	}
	// 日付の絞り込みにも当たる。
	res, err := svc.Search(SearchQuery{From: "2026-08-01", To: "2026-08-01"})
	if err != nil || len(res.Games) != 1 || res.Games[0].ID != undated.ID {
		t.Errorf("日付の絞り込み = %+v, %v", res.Games, err)
	}
	// 直した対局者で検索できる（2 文字は LIKE、3 文字以上は索引）。
	for _, text := range []string{"羽生", "谷川浩司", "将棋会館"} {
		if res, err := svc.Search(SearchQuery{Text: text}); err != nil || len(res.Games) != 1 {
			t.Errorf("検索 %q = %+v, %v", text, res.Games, err)
		}
	}

	// 時刻つきも受ける。読めない形は断る（黙って直していないにしない）。
	if g, err := svc.Annotate(dated.ID, GameAnnotation{StartedAtEdited: "2026-07-30T10:30"}); err != nil {
		t.Errorf("時刻つき: %v", err)
	} else if ts, _ := time.Parse(time.RFC3339, g.StartedAtEdited); !ts.Equal(time.Date(2026, 7, 30, 10, 30, 0, 0, jst)) {
		t.Errorf("時刻つき = %q", g.StartedAtEdited)
	}
	if _, err := svc.Annotate(dated.ID, GameAnnotation{StartedAtEdited: "7月30日"}); err == nil {
		t.Error("読めない日付を受けました")
	}

	// 空で取り消せる（全部の欄をまとめて書く口）。
	g, err := svc.Annotate(undated.ID, GameAnnotation{})
	if err != nil {
		t.Fatalf("Annotate（取り消し）: %v", err)
	}
	if g.BlackEdited != "" || g.WhiteEdited != "" || g.PlaceEdited != "" || g.StartedAtEdited != "" {
		t.Errorf("取り消せていません: %+v", g.GameSummary)
	}
}

// 棋譜タブで直した対局者名は、解析タブで開いたとき（と開いているあいだに直したとき）に重なる。
// ⚠️ KIF の書き出しには入らない（重ねるのは表示だけ）。
func TestAnnotateOverlaysStudyNames(t *testing.T) {
	svc, s, _ := ownKifuService(t)
	d := GameDetail{
		GameSummary: GameSummary{Source: store.SourceShogiLive, SourceID: "oui/kifu/67/c"},
		KIF:         "先手：先手太郎\n後手：後手花子\n手数----指手---------消費時間--\n   1 ７六歩(77)\n",
	}
	saved, err := svc.Save(d)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := svc.SendToStudy(saved.ID); err != nil {
		t.Fatalf("SendToStudy: %v", err)
	}
	if st := s.State(); st.Black != "先手太郎" || st.White != "後手花子" {
		t.Fatalf("開いた直後の名前 = %q / %q", st.Black, st.White)
	}

	// 開いているあいだに直すと、すぐ重なる。
	if _, err := svc.Annotate(saved.ID, GameAnnotation{BlackEdited: "直した先手"}); err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if st := s.State(); st.Black != "直した先手" || st.White != "後手花子" {
		t.Errorf("直したあとの名前 = %q / %q", st.Black, st.White)
	}
	text, err := s.exportKIF()
	if err != nil {
		t.Fatalf("exportKIF: %v", err)
	}
	if strings.Contains(text, "直した先手") || !strings.Contains(text, "先手太郎") {
		t.Errorf("直した名前が KIF に入っています:\n%s", text)
	}

	// 別の棋譜を開くと捨て、棋譜タブから開き直すと（控えから戻っても）また重なる。
	if _, err := s.NewGame(""); err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	if st := s.State(); st.Black != "" {
		t.Errorf("別の棋譜に名前が残っています: %q", st.Black)
	}
	if _, err := svc.SendToStudy(saved.ID); err != nil {
		t.Fatalf("SendToStudy（開き直し）: %v", err)
	}
	if st := s.State(); st.Black != "直した先手" {
		t.Errorf("開き直した名前 = %q", st.Black)
	}
}

// 自分の棋譜（own）を直してから保存し直しても、棚の「取得した値」は本文のまま・直した値は残る。
func TestAnnotateOwnResaveKeepsEdits(t *testing.T) {
	svc, s, _ := ownKifuService(t)
	if _, err := s.NewGame(""); err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	key := ownCards(t, svc)[0].Key
	playAll(t, s, "7g7f")
	first, err := svc.SaveOwn(key)
	if err != nil {
		t.Fatalf("SaveOwn: %v", err)
	}
	if _, err := svc.Annotate(first.ID, GameAnnotation{BlackEdited: "自分", WhiteEdited: "友人",
		StartedAtEdited: "2026-12-08"}); err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if st := s.State(); st.Black != "自分" || st.White != "友人" {
		t.Errorf("開いている自分の棋譜の名前 = %q / %q", st.Black, st.White)
	}

	playAll(t, s, "3c3d")
	if _, err := svc.SaveOwn(key); err != nil {
		t.Fatalf("SaveOwn（保存し直し）: %v", err)
	}
	g, err := svc.Get(first.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if g.Black != "" || g.White != "" {
		t.Errorf("取得した値に直した名前が入りました: %q / %q", g.Black, g.White)
	}
	if g.BlackEdited != "自分" || g.WhiteEdited != "友人" || g.StartedAtEdited == "" || g.Moves != 2 {
		t.Errorf("保存し直したら直した値が消えたか、手数が伸びていません: %+v", g.GameSummary)
	}
}
