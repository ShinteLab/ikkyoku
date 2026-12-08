package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/ShinteLab/kicho/store"
)

// 検討の「出どころの鍵」（2026-09-26）。
//
// **棋譜タブ（棚）に入っていない検討を、あとから同じ棋譜に結び直すための鍵。**
// 控え（`StudyRecord.SourceKey`）に書いておき、次の 2 つで引く:
//
//	同じ棋譜をもう一度「解析する」  … 前の検討の続きから開く（中継カード・貼り付け）
//	同じ棋譜を棋譜タブに入れた      … その控えに棚の棋譜 id を書き足す（`GameID`）
//
// **なぜ要るか。** 中継は数時間かけて完成し、そのあいだに別の棋譜を解析するのが
// 普通。控えは起動時に「一番新しいもの」しか戻らないので、**鍵が無いと
// カードから開き直すたびに解析がゼロから**になる（追いつくまで数分かかる）。
// 棚の棋譜 id は**終局して保存するまで付かない**ので、それより前から使える鍵が要る。
//
// ⚠️ **同一性を棚の id から借りない**、という `StudyRecord.ID` の約束はそのまま。
// これは**あとから結ぶための手掛かり**であって、検討の id ではない。

// sourceKeyOf は取得元（kicho の `source` / `source_id`）から鍵を作る。
//
// **中継カードの鍵。** 連盟・読売なら取り直しても同じ値になる（kicho の
// `(source, source_id)` は棚の主キーでもある）ので、**カードの「解析する」と
// 「保存」と棋譜タブの行が同じ鍵で繋がる。** どちらかが空なら鍵は無い。
func sourceKeyOf(source, sourceID string) string {
	source, sourceID = strings.TrimSpace(source), strings.TrimSpace(sourceID)
	if source == "" || sourceID == "" {
		return ""
	}
	return "src:" + source + ":" + sourceID
}

// splitSourceKey は `sourceKeyOf` の鍵を取得元と棋譜 ID に戻す（2026-11-18。取り直したことを
// 入力タブのカードへ知らせるため）。取得元の鍵でなければ ok は偽。
//
// ⚠️ **切るのは最初の ":" だけ**（取得元の名前に ":" は無いが、棋譜 ID は URL のことがある）。
func splitSourceKey(key string) (source, sourceID string, ok bool) {
	rest, found := strings.CutPrefix(key, "src:")
	if !found {
		return "", "", false
	}
	source, sourceID, found = strings.Cut(rest, ":")
	if !found || source == "" || sourceID == "" {
		return "", "", false
	}
	return source, sourceID, true
}

// pasteKeyOf は貼り付けた KIF の本文から鍵を作る（**同じ本文なら同じ鍵**）。
//
// ⚠️ **本文そのものを控えに書かないこと**（ハッシュで足りる）。
// ⚠️ **改行コードと前後の空白だけ揃える** —— 貼り付け元によって CRLF / LF が
// 入れ替わるのは普通にあるので、そこで別物にしない。中身を解釈して揃えるのは
// やめておく（揃え方を間違えると**別の棋譜を同じ検討に結ぶ**）。
func pasteKeyOf(text string) string {
	t := strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if t == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(t))
	return "kif:" + hex.EncodeToString(sum[:])
}

// ---- 自分で起こした棋譜の鍵（own。2026-12-08。`ownkifu.go`）----
//
// **新規対局・中継を追って起こした手順の鍵。** 中継カードと同じ形（`sourceKeyOf`）で、取得元が
// kicho の `own`、棋譜 ID が**ここで振る乱数**。そのまま kicho の `SaveOwn` の sourceID になるので、
// **控え・入力タブのカード・棋譜タブの行が同じ鍵で繋がる**（保存し直しても棚は 1 件のまま）。
//
// ⚠️ **検討の id（`session`）を使わない** —— 鍵は棚の行の主キーにもなるので、控えの事情
// （根を入れ替えると振り直す）と結ばない。

// newOwnKey は自分の棋譜の鍵を新しく振る。
//
// ⚠️ **乱数が取れなくても鍵を返すこと**（`newSessionID` と同じ。保存できないより、まず動くほうが大事）。
func newOwnKey() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return sourceKeyOf(store.SourceOwn, newSessionID())
	}
	return sourceKeyOf(store.SourceOwn, hex.EncodeToString(b[:]))
}

// ownIDOf は自分の棋譜の鍵から棋譜 ID（kicho の sourceID）を取り出す。own の鍵でなければ ok は偽。
func ownIDOf(key string) (id string, ok bool) {
	source, sourceID, ok := splitSourceKey(key)
	if !ok || source != store.SourceOwn {
		return "", false
	}
	return sourceID, true
}

// isOwnKey は自分の棋譜の鍵か。
func isOwnKey(key string) bool {
	_, ok := ownIDOf(key)
	return ok
}
