package guide

// 自動フィットで**盤を探す順番**（枠の内側 → 枠がいるディスプレイ全体）。撮る・検出するは関数で受ける。
// 2026-12-06 に _cmd/ikkyoku/capture_fit.go から移した（`CaptureService.findBoard` はこれを呼ぶだけ）。

import (
	"fmt"
	"image"

	"github.com/ShinteLab/ikkyoku"
	"github.com/ShinteLab/ikkyoku/log"
)

// FindBoard は盤を探し、**スクリーン座標・物理ピクセル**の矩形と信頼度を返す。
// 見つからなければ空の矩形を返す(error はキャプチャ自体に失敗したときだけ)。
//
//   - captureInside は枠の内側を撮る（`ikkyoku.Capture`）
//   - captureDisplay は枠がいるディスプレイ 1 枚を、自分のウィンドウを除いて撮る
//     （`frameDisplay` → `captureWithoutSelf`。どのディスプレイを撮ったかも返す）
//   - detect は盤の矩形と信頼度を返す（`recognize.DetectRegion`。⚠️ **error のときも信頼度は返すこと**）
//
// **枠の内側 → 画面全体、の順に探す。**
//
// 画面全体だけにしないのは、**小さく切り出した画像のほうが確実に当たる**ため。
// 実測(デスクトップのスクリーンショットに盤を合成して検出)では、盤だけを切り出せば
// ほぼ 1.00 で当たるものが、2560x1440 の画面全体では 12 回中 3 回見つからず、
// 1 回は「半分の周期」の誤検出になった。**枠が既に盤を囲んでいるなら、
// その中で探すほうが速くて確実。**
//
// 逆に画面全体を見ないと、枠を先に盤へ近づけておく必要があり、それができるなら
// 手で合わせるのと変わらない。両方やるのはそのため。
func FindBoard(
	region ikkyoku.Region,
	captureInside func(ikkyoku.Region) (image.Image, error),
	captureDisplay func(ikkyoku.Region) (ikkyoku.Region, image.Image, error),
	detect func(image.Image) (image.Rectangle, float64, error),
) (image.Rectangle, float64, error) {
	// 1) 枠の内側。ここは枠を隠す必要が無い(ガイド枠もツールバーも領域の外)。
	if img, err := captureInside(region); err == nil {
		rect, conf, err := detect(img)
		b := rect.Sub(img.Bounds().Min).Add(image.Pt(region.X, region.Y))
		switch {
		case err != nil:
			log.Debug("枠の内側には盤がありませんでした", "confidence", conf)
		case looksLikePartOfBoard(b, region, conf):
			// 縦横とも半分に縮む候補は「盤の一部」を掴んでいる可能性が高い。
			// 採らずに画面全体の探索へ回す(そちらで本来の盤が見つかることがある)。
		default:
			log.Info("枠の内側で盤を見つけました",
				"rect", b.String(), "confidence", conf)
			return b, conf, nil
		}
	} else {
		log.Warn("枠の内側を撮れませんでした", "error", err)
	}

	// 2) 画面全体(枠がいるディスプレイ 1 枚)。
	disp, img, err := captureDisplay(region)
	if err != nil {
		return image.Rectangle{}, 0, err
	}
	rect, conf, err := detect(img)
	if err != nil {
		log.Info("画面に盤が見つかりませんでした",
			"display", disp.String(), "confidence", conf, "error", err)
		return image.Rectangle{}, conf, nil
	}
	b := rect.Sub(img.Bounds().Min).Add(image.Pt(disp.X, disp.Y))
	log.Info("画面の中に盤を見つけました", "rect", b.String(), "confidence", conf)
	return b, conf, nil
}

// looksLikePartOfBoard は「枠が囲んでいる盤の一部」を掴んだ疑いがあるかを返す。
//
// 9x9 のグリッド検出には**マス 2 つぶんを 1 マスとみなす**当たり方があり、
// 格子線が 1 本おきに一致するうえ盤の内側は色が均一なので、信頼度 1.00 のまま
// 盤の 1/4 が返る(guide.MinShrinkRatio 参照)。縦横の**両方**がちょうど半分になるのが
// 特徴なので、大きさで見分ける。片辺だけ小さいのは「枠の縦横比が盤と違う」という
// 普通の状態なので弾かない。
//
// **枠の内側を探すときだけの判定。** 画面全体から探すときは、見つけた盤が
// 今の枠と無関係な場所にあるので比べる意味が無い。
func looksLikePartOfBoard(board image.Rectangle, region ikkyoku.Region, conf float64) bool {
	// **大きさの線引きは ikkyoku/guide**（この節の理由もあちらのコメントにある）。
	// ⚠️ **ログはここに残すこと** —— 採るかどうかは幾何の話だが、
	// 「採らなかった」と知らせるのは探す段取りの仕事（`TooSmall` は判定だけ）。
	if !TooSmall(board, region) {
		return false
	}
	log.Info("枠の内側で見つけた盤が小さすぎるので採りませんでした",
		"board", fmt.Sprintf("%dx%d", board.Dx(), board.Dy()),
		"region", fmt.Sprintf("%dx%d", region.Width, region.Height),
		"confidence", conf)
	return true
}
