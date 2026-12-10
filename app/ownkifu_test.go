package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShinteLab/kicho/store"
)

// 自分で起こした棋譜（own。2026-12-08。`ownkifu.go`）。
//
// ⚠️ 歯止めは —— **別の棋譜を開いたあとでもカードから続きが開くこと**（これが無いと、起こしかけの
// 棋譜が迷子になる）・**保存し直しても棚は 1 件のまま**（増えると同じ対局が何件も並ぶ）・
// **終局していなくても保存できること**（中継で投了を押すと勝敗をでっち上げる）・**終局してから
// 保存したらカードが外れること**・**閉じても控えと棚の棋譜は残ること**・**カードの控えが上限で
// 消えないこと**・**根を入れ替えたらカードが落ちること**（撮った別の局面がカードとして並ぶ）。

// ownKifuService は棚（temp の SQLite）と控え（temp dir）を繋いだ KifuService を返す。
func ownKifuService(t *testing.T) (*KifuService, *StudyService, *StudyStore) {
	t.Helper()
	svc, study := newTestKifuService(t)
	st := NewStudyStore(t.TempDir(), study)
	st.Start()
	t.Cleanup(func() { _ = st.Close() })
	svc.Store = st
	return svc, study, st
}

// ownCards は OwnCards を呼んでエラーなら落とす。
func ownCards(t *testing.T, svc *KifuService) []OwnCard {
	t.Helper()
	cards, err := svc.OwnCards()
	if err != nil {
		t.Fatalf("OwnCards: %v", err)
	}
	return cards
}

// playAll は手を続けて指す。
func playAll(t *testing.T, s *StudyService, moves ...string) {
	t.Helper()
	for _, m := range moves {
		if _, err := s.Play(m); err != nil {
			t.Fatalf("Play(%s): %v", m, err)
		}
	}
}

// 新規対局で own の鍵とカードが立ち、別の棋譜を開いたあともカードから続きが開くこと。
func TestOwnNewGameCardResumesAfterOtherKifu(t *testing.T) {
	svc, s, _ := ownKifuService(t)
	if _, err := s.NewGame(""); err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	cards := ownCards(t, svc)
	if len(cards) != 1 || !cards[0].Current || !isOwnKey(cards[0].Key) || cards[0].Moves != 0 {
		t.Fatalf("新規対局のカード: %+v", cards)
	}
	key := cards[0].Key
	playAll(t, s, "7g7f", "3c3d")

	if _, err := s.LoadKifu(keyKifB); err != nil {
		t.Fatalf("LoadKifu: %v", err)
	}
	cards = ownCards(t, svc)
	if len(cards) != 1 || cards[0].Key != key || cards[0].Current || cards[0].Moves != 2 || cards[0].Ended {
		t.Fatalf("別の棋譜を開いたあとのカード: %+v", cards)
	}

	load, err := svc.OpenOwn(key)
	if err != nil {
		t.Fatalf("OpenOwn: %v", err)
	}
	if !hasMove(s, "3c3d") || len(load.State.Nodes) != 2 {
		t.Fatalf("続きが開いていません: %d 節点", len(load.State.Nodes))
	}
	if cards = ownCards(t, svc); len(cards) != 1 || !cards[0].Current {
		t.Fatalf("開き直したあとのカード: %+v", cards)
	}
	// 開いている検討をもう一度開いても入れ替えない。
	if _, err := svc.OpenOwn(key); err != nil || !hasMove(s, "3c3d") {
		t.Fatalf("開いている検討を開き直せません: %v", err)
	}
}

// 途中でも保存でき、保存し直しても棚は 1 件のまま。終局してから保存するとカードが外れる。
func TestOwnSaveUpsertsAndClosesWhenEnded(t *testing.T) {
	svc, s, _ := ownKifuService(t)
	if _, err := s.NewGame(""); err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	key := ownCards(t, svc)[0].Key
	playAll(t, s, "7g7f")

	first, err := svc.SaveOwn(key)
	if err != nil {
		t.Fatalf("SaveOwn（途中）: %v", err)
	}
	if first.Source != store.SourceOwn || first.EndMark != "" {
		t.Fatalf("途中の保存: %+v", first)
	}
	if s.State().GameID != first.ID {
		t.Fatalf("棚の id が結ばれていません: %q", s.State().GameID)
	}
	if cards := ownCards(t, svc); len(cards) != 1 || cards[0].GameID != first.ID {
		t.Fatalf("途中で保存したあともカードは残る: %+v", cards)
	}

	playAll(t, s, "3c3d")
	second, err := svc.SaveOwn(key)
	if err != nil {
		t.Fatalf("SaveOwn（保存し直し）: %v", err)
	}
	if second.ID != first.ID || second.Moves <= first.Moves {
		t.Fatalf("保存し直し: %+v → %+v", first, second)
	}
	if n, err := svc.Count(); err != nil || n != 1 {
		t.Fatalf("棚の件数 = %d, %v（1 件のまま）", n, err)
	}

	if _, err := s.Resign(); err != nil {
		t.Fatalf("Resign: %v", err)
	}
	third, err := svc.SaveOwn(key)
	if err != nil {
		t.Fatalf("SaveOwn（終局）: %v", err)
	}
	if third.ID != first.ID || third.EndMark == "" {
		t.Fatalf("終局してからの保存: %+v", third)
	}
	if cards := ownCards(t, svc); len(cards) != 0 {
		t.Fatalf("終局して保存したのにカードが残っています: %+v", cards)
	}
}

// 開いていない自分の棋譜も、解析タブを触らずに控えから保存できる。
func TestOwnSaveFromRecord(t *testing.T) {
	svc, s, st := ownKifuService(t)
	if _, err := s.NewGame(""); err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	key := ownCards(t, svc)[0].Key
	playAll(t, s, "7g7f", "3c3d")
	if _, err := s.LoadKifu(keyKifB); err != nil {
		t.Fatalf("LoadKifu: %v", err)
	}

	rec, err := svc.SaveOwn(key)
	if err != nil {
		t.Fatalf("SaveOwn: %v", err)
	}
	if rec.Source != store.SourceOwn || !strings.HasSuffix(key, rec.SourceID) {
		t.Fatalf("保存の中身: %+v", rec)
	}
	if !hasMove(s, "2g2f") || hasMove(s, "3c3d") {
		t.Fatal("控えから保存したのに解析タブが入れ替わりました")
	}
	if cards := ownCards(t, svc); len(cards) != 1 || cards[0].GameID != rec.ID {
		t.Fatalf("控えに棚の id が結ばれていません: %+v", cards)
	}
	// 棋譜タブの「解析する」で続きが開く（棚の id で引ける）。
	if _, ok := st.RestoreGame(rec.ID); !ok || !hasMove(s, "3c3d") {
		t.Fatal("棋譜タブから続きが開きません")
	}
	// 保存し直しても増えない（今度は今の検討から）。
	if again, err := svc.SaveOwn(key); err != nil || again.ID != rec.ID {
		t.Fatalf("保存し直し: %+v, %v", again, err)
	}
}

// カードで書いた棋戦名・対局者名がカードに出て、保存すると棋譜タブにも入る（今の検討でも、
// 開いていないものでも）。⚠️ 歯止めは —— **撮った局面から起こした棋譜のカードが見分けられること**
// （名前が無いとどれも「撮った局面から」になる）・**開いていないカードを書いても解析タブが
// 入れ替わらないこと**・**空白は落ちること**。
func TestOwnSetInfo(t *testing.T) {
	svc, s, _ := ownKifuService(t)
	if _, err := s.NewGame(""); err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	key := ownCards(t, svc)[0].Key
	playAll(t, s, "7g7f")

	if err := svc.SetOwnInfo(key, OwnInfo{Event: " 竜王戦 第1局 ", Black: "甲", White: "乙"}); err != nil {
		t.Fatalf("SetOwnInfo（今の検討）: %v", err)
	}
	c := ownCards(t, svc)[0]
	if c.Event != "竜王戦 第1局" || c.Black != "甲" || c.White != "乙" {
		t.Fatalf("今の検討のカード: %+v", c)
	}
	if st := s.State(); st.Black != "甲" || st.White != "乙" {
		t.Fatalf("解析タブの対局者名: %q / %q", st.Black, st.White)
	}

	// 別の棋譜へ移ってから、開いていないカードを書き直す。
	if _, err := s.LoadKifu(keyKifB); err != nil {
		t.Fatalf("LoadKifu: %v", err)
	}
	if err := svc.SetOwnInfo(key, OwnInfo{Event: "王将戦", Black: "丙"}); err != nil {
		t.Fatalf("SetOwnInfo（控え）: %v", err)
	}
	if !hasMove(s, "2g2f") || hasMove(s, "7g7f") {
		t.Fatal("開いていないカードを書いたのに解析タブが入れ替わりました")
	}
	c = ownCards(t, svc)[0]
	if c.Event != "王将戦" || c.Black != "丙" || c.White != "" || c.Moves != 1 {
		t.Fatalf("控えのカード: %+v", c)
	}

	rec, err := svc.SaveOwn(key)
	if err != nil {
		t.Fatalf("SaveOwn: %v", err)
	}
	if rec.Event != "王将戦" || rec.Black != "丙" {
		t.Fatalf("棋譜タブに名前が入っていません: %+v", rec)
	}
	if err := svc.SetOwnInfo("src:url:x", OwnInfo{}); err == nil {
		t.Fatal("自分の棋譜でない鍵を書けました")
	}
}

// 閉じてもカードが外れるだけで、控えと棚の棋譜は残る（今の検討でも、開いていないものでも）。
func TestOwnCloseKeepsRecordAndShelf(t *testing.T) {
	svc, s, _ := ownKifuService(t)
	if _, err := s.NewGame(""); err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	a := ownCards(t, svc)[0].Key
	playAll(t, s, "7g7f")
	saved, err := svc.SaveOwn(a)
	if err != nil {
		t.Fatalf("SaveOwn: %v", err)
	}
	if err := svc.CloseOwn(a); err != nil {
		t.Fatalf("CloseOwn（今の検討）: %v", err)
	}
	if cards := ownCards(t, svc); len(cards) != 0 {
		t.Fatalf("閉じたのにカードが残っています: %+v", cards)
	}

	// 2 局目を起こして別の棋譜へ移り、開いていないほうを閉じる。
	if _, err := s.NewGame(""); err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	b := ownCards(t, svc)[0].Key
	playAll(t, s, "2g2f")
	if _, err := s.LoadKifu(keyKifA); err != nil {
		t.Fatalf("LoadKifu: %v", err)
	}
	if err := svc.CloseOwn(b); err != nil {
		t.Fatalf("CloseOwn（控え）: %v", err)
	}
	if cards := ownCards(t, svc); len(cards) != 0 {
		t.Fatalf("閉じたのにカードが残っています: %+v", cards)
	}
	if n, err := svc.Count(); err != nil || n != 1 {
		t.Fatalf("棚の件数 = %d, %v（閉じても消えない）", n, err)
	}
	if _, err := svc.OpenOwn(a); err != nil || !hasMove(s, "7g7f") {
		t.Fatalf("閉じた棋譜の控えが開けません: %v", err)
	}
	if s.State().GameID != saved.ID {
		t.Fatalf("棚との結びが消えています: %q", s.State().GameID)
	}
	if _, err := svc.OpenOwn(b); err != nil || !hasMove(s, "2g2f") {
		t.Fatalf("閉じた棋譜の控えが開けません: %v", err)
	}
}

// カードの立っている控えは、上限を超えても消さない。
func TestOwnPruneKeepsCardRecords(t *testing.T) {
	dir := t.TempDir()
	s := NewStudyService(NewPositionService())
	st := NewStudyStore(dir, s)
	key := newOwnKey()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("20000101-000000-card.json", fmt.Sprintf(`{"version":%d,"id":"20000101-000000-card","sourceKey":%q,"card":true}`, studyRecordVersion, key))
	write("20000101-000001-old.json", `{"version":1,"id":"20000101-000001-old"}`)
	for i := 0; i < studyStoreKeep; i++ {
		write(fmt.Sprintf("20260101-%06d-x.json", i), `{}`)
	}
	st.prune()
	if _, err := os.Stat(filepath.Join(dir, "20000101-000000-card.json")); err != nil {
		t.Fatalf("カードの控えが消えました: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "20000101-000001-old.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("上限を超えた古い控えが残っています: %v", err)
	}
}

// 根を入れ替えたらカードが落ちる（撮った局面・読んだ棋譜・閉じた解析タブ）。
func TestOwnCardDroppedOnNewRoot(t *testing.T) {
	pos := NewPositionService()
	if _, err := pos.Load(hirateBoard); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := pos.SetTurn(1); err != nil {
		t.Fatalf("SetTurn: %v", err)
	}
	s := NewStudyService(pos)
	steps := []struct {
		name string
		do   func() error
	}{
		{"Adopt", func() error { _, err := s.Adopt(); return err }},
		{"LoadKifu", func() error { _, err := s.LoadKifu(keyKifA); return err }},
		{"Clear", func() error { s.Clear(); return nil }},
	}
	for _, step := range steps {
		if _, err := s.NewGame(""); err != nil {
			t.Fatalf("NewGame: %v", err)
		}
		if _, _, ok := s.ownCardNow(); !ok {
			t.Fatal("新規対局でカードが立っていません")
		}
		if err := step.do(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		s.mu.Lock()
		card, key := s.card, s.sourceKey
		s.mu.Unlock()
		if card || isOwnKey(key) {
			t.Errorf("%s のあとにカードか own の鍵が残っています: card=%v key=%q", step.name, card, key)
		}
	}
}

// 自分で起こした検討で中継を追い始めるとカードが立つ。棋譜から読んだ検討では立たない。
func TestOwnStartFollowOpensCard(t *testing.T) {
	s := adopted(t)
	s.Camera = &fakeCamera{anchorErr: errors.New("枠の中に盤が映っていません")}
	if err := s.StartFollow(); err != nil {
		t.Fatalf("StartFollow: %v", err)
	}
	s.StopFollow()
	card, key, ok := s.ownCardNow()
	if !ok || !isOwnKey(key) || !card.Current {
		t.Fatalf("追い始めてもカードが立っていません: %+v", card)
	}
	// もう一度追い始めても鍵は振り直さない。
	if err := s.StartFollow(); err != nil {
		t.Fatalf("StartFollow（2 回目）: %v", err)
	}
	s.StopFollow()
	if _, again, _ := s.ownCardNow(); again != key {
		t.Fatalf("鍵が振り直されました: %q → %q", key, again)
	}

	if _, err := s.LoadKifu(keyKifA); err != nil {
		t.Fatalf("LoadKifu: %v", err)
	}
	if err := s.StartFollow(); err != nil {
		t.Fatalf("StartFollow（棋譜）: %v", err)
	}
	s.StopFollow()
	if _, _, ok := s.ownCardNow(); ok {
		t.Fatal("貼り付けた棋譜でカードが立ちました")
	}
}

// 投了の行の「棋譜に登録」は、自分で起こした検討なら own で保存し直せる形で入る。
func TestOwnResignRegisterUpserts(t *testing.T) {
	svc, s, _ := ownKifuService(t)
	if _, err := s.src.Load(hirateBoard); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := s.src.SetTurn(1); err != nil {
		t.Fatalf("SetTurn: %v", err)
	}
	if _, err := s.Adopt(); err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	playAll(t, s, "7g7f", "3c3d")
	if _, err := s.Resign(); err != nil {
		t.Fatalf("Resign: %v", err)
	}
	first, err := svc.SaveStudy()
	if err != nil {
		t.Fatalf("SaveStudy: %v", err)
	}
	if first.Source != store.SourceOwn || first.EndMark == "" {
		t.Fatalf("登録の中身: %+v", first)
	}
	// ⚠️ **own は登録し直しても増えない**（断りもしない）。
	again, err := svc.SaveStudy()
	if err != nil || again.ID != first.ID {
		t.Fatalf("登録し直し: %+v, %v", again, err)
	}
	if n, err := svc.Count(); err != nil || n != 1 {
		t.Fatalf("棚の件数 = %d, %v", n, err)
	}
	// 撮った局面から起こした棋譜にはカードを立てない（終局しているのでどのみち外れる）。
	if cards := ownCards(t, svc); len(cards) != 0 {
		t.Fatalf("カードが立っています: %+v", cards)
	}
}
