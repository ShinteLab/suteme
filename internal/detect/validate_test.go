package detect

import (
	"image"
	"image/color"
	"testing"

	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/region"
)

// makeStripeImage は「9本の縞模様だけ」の画像を作る。
// 縞の境目は盤の格子線と同じ周期で並ぶが、直交する方向には何も無い。
//
// 直交する方向に**ごく薄い線**（4 階調）を置いてあるのは、実物の負例
// （角丸のカードが背景に載ったスクリーンショット）でカードの縁がそう見えるため。
// **これが無いと投影が完全に 0 になり、`axisAlignment` の `on+off == 0` の
// ガードで落ちてしまう**＝ここで塞ぎたい「off が 0 なので比が +1 に張り付く」
// 経路を通らない。
//
// 縞の階調を近づけてあるのも実物に合わせたもの（色は派手でも輝度は近い）。
// 散らすと `cellUniformity` のほうで落ちてしまい、やはり経路が変わる。
func makeStripeImage(w, h int, horizontal bool) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	shades := []uint8{120, 140, 150, 160, 145, 135, 155, 125, 165}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := x * 9 / w
			if horizontal {
				i = y * 9 / h
			}
			v := int(shades[i])
			// 直交方向の「縁」。盤の格子線と同じ位置に来るが 4 階調しかない
			if horizontal {
				if x%(w/9) < 2 {
					v += 4
				}
			} else if y%(h/9) < 2 {
				v += 4
			}
			img.SetGray(x, y, color.Gray{Y: uint8(v)})
		}
	}
	return img
}

// 縞模様だけの画像を盤面として採用してはいけない。
//
// **`axisAlignment` の比 (on-off)/(on+off) では落ちない。** 縞に直交する軸は
// 線が無いに等しいので on も off も 0 付近になり、比が +1 に張り付く。
// 実測（負例 `d112c258`、横縞）: 直交軸が on=0.8 / off=0.0 で整合度 +1.00、
// 均一性 0.78 と掛けて**信頼度 0.78 で採用**されていた。
// 落とすのは絶対量の下限（`minLineStrength`）。
func TestValidateBoardRejectsStripes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		horizontal bool
	}{
		{"横縞", true},
		{"縦縞", false},
	} {
		img := makeStripeImage(450, 495, tc.horizontal)
		b := img.Bounds()
		whole := region.BoardRegionFromRect(b.Min.X, b.Min.Y, b.Max.X, b.Max.Y)
		if got := ValidateBoard(img, whole); got >= MinBoardConfidence {
			t.Errorf("%s: 画像全体を盤面として採用してしまう conf=%.2f", tc.name, got)
		}
		if br := DetectBoard(img); br != nil {
			if got := ValidateBoard(img, br); got >= MinBoardConfidence {
				t.Errorf("%s: 検出結果を採用してしまう region=%v conf=%.2f", tc.name, br.Bounds, got)
			}
		}
	}
}

// TestLineProjectionsAxesMatchesBoth は「要る軸だけ計算する」版が
// 両方求めた場合と同じ値を返すことを確かめる。
// `SnapToGrid` はこの投影の上でサブピクセルの重心を取るので、
// わずかでも違えば切り出しが動く（＝学習データの版が上がる）。
func TestLineProjectionsAxesMatchesBoth(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 120, 96))
	for y := 0; y < 96; y++ {
		for x := 0; x < 120; x++ {
			v := 180
			if x%13 == 0 || y%11 == 0 {
				v = 40
			}
			img.SetGray(x, y, color.Gray{Y: uint8(v)})
		}
	}
	blurred := imaging.BoxBlur(img, 2)
	wantRow, wantCol := lineProjections(blurred)

	gotRow, _ := lineProjectionsAxes(blurred, true, false)
	for i := range wantRow {
		if gotRow[i] != wantRow[i] {
			t.Fatalf("row[%d] = %v, want %v", i, gotRow[i], wantRow[i])
		}
	}
	_, gotCol := lineProjectionsAxes(blurred, false, true)
	for i := range wantCol {
		if gotCol[i] != wantCol[i] {
			t.Fatalf("col[%d] = %v, want %v", i, gotCol[i], wantCol[i])
		}
	}
}

// makeFramedImage は白い背景に載った「カード」を作る。カードの縁（外枠の 2 本）は
// 強い線になる。bars は内側の縦の桟の位置（カードの幅を 9 等分した境界の番号 1..8）で、
// 横方向には 9 本の縞（境目が格子線と同じ周期）を敷く。
func makeFramedImage(bars []int) (*image.Gray, image.Rectangle) {
	const margin, w, h = 12, 450, 495
	img := image.NewGray(image.Rect(0, 0, w+2*margin, h+2*margin))
	for i := range img.Pix {
		img.Pix[i] = 250
	}
	card := image.Rect(margin, margin, margin+w, margin+h)
	shades := []uint8{120, 140, 150, 160, 145, 135, 155, 125, 165}
	for y := card.Min.Y; y < card.Max.Y; y++ {
		for x := card.Min.X; x < card.Max.X; x++ {
			img.SetGray(x, y, color.Gray{Y: shades[(y-card.Min.Y)*9/h]})
		}
	}
	for _, b := range bars {
		x0 := card.Min.X + b*w/9
		for y := card.Min.Y; y < card.Max.Y; y++ {
			for d := -1; d <= 1; d++ {
				img.SetGray(x0+d, y, color.Gray{Y: 60})
			}
		}
	}
	return img, card
}

// 外枠の 2 本だけが強い絵を盤面として採用してはいけない（`minInnerLines`）。
//
// on の下限（`minLineStrength`）は 10 本を偶数番・奇数番に分けた平均の弱いほうで測るので、
// 外枠の 0 番と 9 番が 1 本ずつ強ければ、内側に線が無くても超えてしまう。
// 実物は負例 `d112c258`（角丸のカードに載った横縞）と障子（縦の桟が内側に 2 本）。
// **この合成画像で下限が無いと通ってしまうのは障子の形だけ**（枠つきの横縞は下限が無くても
// 落ちる。実物の `d112c258` の再現にはなっていない）。
func TestValidateBoardRejectsOuterFrameOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		bars []int
	}{
		{"枠つきの横縞", nil},
		{"縦の桟が 2 本（障子）", []int{3, 6}},
	} {
		img, card := makeFramedImage(tc.bars)
		br := region.BoardRegionFromRect(card.Min.X, card.Min.Y, card.Max.X, card.Max.Y)
		if got := ValidateBoard(img, br); got >= MinBoardConfidence {
			t.Errorf("%s: カードを盤面として採用してしまう conf=%.2f", tc.name, got)
		}
		if d := DetectBoard(img); d != nil {
			if got := ValidateBoard(img, d); got >= MinBoardConfidence {
				t.Errorf("%s: 検出結果を採用してしまう region=%v conf=%.2f", tc.name, d.Bounds, got)
			}
		}
	}
	// 桟が内側にそろっていれば格子として認める（下限が効きすぎていないこと）
	img, card := makeFramedImage([]int{1, 2, 3, 4, 5, 6, 7, 8})
	br := region.BoardRegionFromRect(card.Min.X, card.Min.Y, card.Max.X, card.Max.Y)
	if n := innerLines(colProjOf(img, br), 0, float64(card.Dx())/9); n != 8 {
		t.Errorf("内側の縦線 8 本のうち %d 本しか数えていない", n)
	}
}

func colProjOf(img image.Image, br *region.BoardRegion) []float64 {
	_, col := lineProjections(imaging.BoxBlur(imaging.RGBAGray(img, br.Bounds), 2))
	return col
}

// makeGridImage は、盤（マス 40px。左上は (120,120)）の左右上下に、それぞれ out マスぶん線を延ばした格子を描く。
func makeGridImage(left, right, top, bottom int) (*image.Gray, *region.BoardRegion) {
	const cell, org, size = 40, 120, 9*40 + 2*120
	img := image.NewGray(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	x0, x1 := org-left*cell, org+(9+right)*cell
	y0, y1 := org-top*cell, org+(9+bottom)*cell
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if (x-x0)%cell < 2 || (y-y0)%cell < 2 {
				if x < size && y < size {
					img.SetGray(x, y, color.Gray{Y: 40})
				}
			}
		}
	}
	return img, region.BoardRegionFromRect(org, org, org+9*cell, org+9*cell)
}

// 碁盤・方眼・表のように、もっと大きい格子の一部を盤面として採用してはいけない（`gridContinues`）。
// **1 マス先までなら落とさない**（番号のマスまで罫線で囲んだ盤・1マス滑った窓）。
func TestValidateBoardRejectsPartOfLargerGrid(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		left, right, top, bottom int
		want                     bool // 盤として認める
	}{
		{"盤だけ", 0, 0, 0, 0, true},
		{"番号のマスまで囲んだ盤", 0, 1, 1, 0, true},
		{"四方に 1 マス", 1, 1, 1, 1, true},
		{"左に 2 マス続く", 2, 0, 0, 0, false},
		{"右に 2 マス続く", 0, 2, 0, 0, false},
		{"上に 2 マス続く", 0, 0, 2, 0, false},
		{"下に 2 マス続く", 0, 0, 0, 2, false},
		{"四方に続く", 3, 3, 3, 3, false},
	} {
		img, br := makeGridImage(tc.left, tc.right, tc.top, tc.bottom)
		if c := ValidateBoard(img, br); (c >= MinBoardConfidence) != tc.want {
			t.Errorf("%s: 信頼度 %.2f（盤として認める = %v のはず）", tc.name, c, tc.want)
		}
		if c := boardConfidence(img, br); c < MinBoardConfidence {
			t.Errorf("%s: 内側だけの信頼度が %.2f しか無い（この絵では確かめられない）", tc.name, c)
		}
	}
}
