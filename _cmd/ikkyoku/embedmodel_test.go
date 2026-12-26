//go:build embedmodel

package main

import (
	"compress/gzip"
	"io"
	"testing"

	"github.com/ShinteLab/suteme"

	"github.com/ShinteLab/ikkyoku/recognize"
)

// 焼き込んだデータが**実際に認識器として組み立てられる**ことを確かめる。
//
// **ビルドが通ることでは足りない。** go:embed はファイルがあれば通るので、
// 中身が壊れていても（gzip でない・版が違う・別のファイルを入れた）気づけない。
// **配布ビルドを作る前にここで止める**のが狙い:
//
//	go test -tags embedmodel -skip Clipboard .
//
// タグを付けないビルドでは丸ごと対象外（データが無いのが正しい状態）。
func TestEmbeddedModel(t *testing.T) {
	t.Cleanup(func() { recognize.SetEmbedded(nil) })
	recognize.SetEmbedded(embeddedModel())
	if !recognize.EmbeddedAvailable() {
		t.Fatal("embedmodel タグ付きなのに焼き込みが空です（model/ に suteme の書き出しがあるか）")
	}
	s, err := recognize.LoadEmbedded()
	if err != nil {
		t.Fatalf("焼き込んだ認識器を組み立てられません: %v", err)
	}
	if s.StripErr != nil || s.StripSamples == 0 {
		t.Fatalf("焼き込んだ帯の判定器を組み立てられません: samples=%d err=%v", s.StripSamples, s.StripErr)
	}
	if s.Date.IsZero() {
		t.Errorf("書き出しの記録（export.json）から日時が読めません（配布モデルとの新旧を比べられない）: %q", s.Source)
	}
	if n := embeddedSamples(t); n != s.Samples {
		t.Errorf("記録（export.json）は %d サンプル、中身は %d サンプル。別のモデルの記録が付いています", s.Samples, n)
	}
}

// embeddedSamples は焼き込んだ学習データの件数（**記録ではなく中身**を数える）。
// 公開してよいか（`_cmd/build.go` の checkPublicModel）は記録で決めるので、記録だけ付け替わっていないかを見る。
func embeddedSamples(t *testing.T) int {
	t.Helper()
	fsys := embeddedModel()
	var r io.Reader
	if f, err := fsys.Open(suteme.DefaultDataFile + ".gz"); err == nil {
		defer f.Close()
		if r, err = gzip.NewReader(f); err != nil {
			t.Fatal(err)
		}
	} else {
		f, err := fsys.Open(suteme.DefaultDataFile)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		r = f
	}
	p, err := suteme.PredictorFrom(r, "test")
	if err != nil {
		t.Fatal(err)
	}
	n, ok := p.(interface{ Len() int })
	if !ok {
		t.Fatalf("件数を数えられない推論器です: %T", p)
	}
	return n.Len()
}
