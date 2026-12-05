// Package imaging は画像処理の下回り（グレースケール・ぼかし・Sobel・回転・縮小・盤の範囲の輝度）。
package imaging

import (
	"image"
	"image/color"
	"image/draw"
	"math"
)

func ConvertGray(src image.Image) *image.Gray {
	bounds := src.Bounds()
	gray := image.NewGray(bounds)
	if sg, ok := src.(*image.Gray); ok {
		w := bounds.Dx()
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			o, d := sg.PixOffset(bounds.Min.X, y), gray.PixOffset(bounds.Min.X, y)
			copy(gray.Pix[d:d+w], sg.Pix[o:o+w])
		}
		return gray
	}
	draw.Draw(gray, bounds, src, bounds.Min, draw.Src)
	return gray
}

// GrayValue は色を ITU-R BT.601 の輝度に変換する
func GrayValue(c color.Color) uint8 {
	r, g, b, _ := c.RGBA()
	return uint8((19595*r + 38470*g + 7471*b + 1<<15) >> 24)
}

func Threshold(src *image.Gray, thresh uint8) *image.Gray {
	bounds := src.Bounds()
	dst := image.NewGray(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if src.GrayAt(x, y).Y < thresh {
				dst.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	return dst
}

// BoxBlur は半径 radius の箱ぼかしをかける。端は最も近い画素で埋める。
//
// **分離して計算する（横の窓和 → 縦の窓和 → 最後に 1 回だけ割る）。**
// 素直に (2r+1)^2 の窓を毎回舐める版は 1 画素あたり 25 回の `GrayAt`
// （境界チェック + `PixOffset`）を回すので、これが検出まわりの CPU の
// 半分を占めていた。**割り算を最後の 1 回に寄せてあるので出力は
// 総当たり版とビット単位で一致する**（横の和を int のまま持ち回るため
// 途中の丸めが入らない）。実測 1280x900 / radius 2 で 59ms → 8ms。
// 回帰テストは `TestBoxBlurMatchesNaive`。
func BoxBlur(src *image.Gray, radius int) *image.Gray {
	bounds := src.Bounds()
	dst := image.NewGray(bounds)
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return dst
	}
	size := 2*radius + 1
	div := size * size

	// 横方向の窓和。割らずに整数のまま持つ（最大 (2r+1)*255。int32 で足りる）
	rowSum := make([]int32, w*h)
	for y := 0; y < h; y++ {
		base := src.PixOffset(bounds.Min.X, bounds.Min.Y+y)
		pix := src.Pix[base : base+w]
		out := rowSum[y*w : (y+1)*w]
		sum := int32(0)
		for dx := -radius; dx <= radius; dx++ {
			sum += int32(pix[ClampIndex(dx, w)])
		}
		out[0] = sum
		for x := 1; x < w; x++ {
			sum -= int32(pix[ClampIndex(x-radius-1, w)])
			sum += int32(pix[ClampIndex(x+radius, w)])
			out[x] = sum
		}
	}

	// 縦方向の窓和。ここで初めて div で割る。
	// **行ごとに進める**（列ごとに縦へ舐めると rowSum を w 飛びに読むことになる）。
	// 列ごとの窓和を 1 行ずつずらすだけなので、足す値も結果も列ごとに進めた場合と同じ
	colSum := make([]int32, w)
	for dy := -radius; dy <= radius; dy++ {
		r := rowSum[ClampIndex(dy, h)*w : ClampIndex(dy, h)*w+w]
		for x, v := range r {
			colSum[x] += v
		}
	}
	d := int32(div)
	for y := 0; y < h; y++ {
		if y > 0 {
			sub := rowSum[ClampIndex(y-radius-1, h)*w:][:w]
			add := rowSum[ClampIndex(y+radius, h)*w:][:w]
			for x := range colSum {
				colSum[x] += add[x] - sub[x]
			}
		}
		out := dst.Pix[dst.PixOffset(bounds.Min.X, bounds.Min.Y+y):][:w]
		for x, s := range colSum {
			out[x] = uint8(s / d)
		}
	}
	return dst
}

// ClampIndex は添字を [0, n) に丸める（画像の端は最も近い画素で埋める）
func ClampIndex(i, n int) int {
	if i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}

// Rotate180 は画像を180度回転する
// 後手の駒を先手向きに正規化してNNに入力するために使う
func Rotate180(src image.Image) image.Image {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if sg, ok := src.(*image.Gray); ok {
		g := image.NewGray(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			o := sg.PixOffset(bounds.Min.X, bounds.Min.Y+y)
			row := sg.Pix[o : o+w]
			out := g.Pix[(h-1-y)*g.Stride : (h-1-y)*g.Stride+w]
			for x, v := range row {
				out[w-1-x] = v
			}
		}
		return g
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(w-1-x, h-1-y, src.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}
	return dst
}

// TransposeGray は縦横を入れ替えたグレースケール画像を返す。
// 横線を探す処理（segment.go）をそのまま縦線に使うためのもの
func TransposeGray(src *image.Gray) *image.Gray {
	b := src.Bounds()
	dst := image.NewGray(image.Rect(0, 0, b.Dy(), b.Dx()))
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dst.SetGray(y-b.Min.Y, x-b.Min.X, src.GrayAt(x, y))
		}
	}
	return dst
}

func Sobel(src *image.Gray) *image.Gray {
	bounds := src.Bounds()
	dst := image.NewGray(bounds)

	// 画素は Pix から直接読み書きする（GrayAt / SetGray は 1 回ごとに範囲の確認と
	// PixOffset を回す）。計算は同じ（`TestSobelMatchesNaive`）
	for y := bounds.Min.Y + 1; y < bounds.Max.Y-1; y++ {
		up := src.Pix[src.PixOffset(bounds.Min.X, y-1):]
		md := src.Pix[src.PixOffset(bounds.Min.X, y):]
		dn := src.Pix[src.PixOffset(bounds.Min.X, y+1):]
		out := dst.Pix[dst.PixOffset(bounds.Min.X, y):]
		for i := 1; i < bounds.Dx()-1; i++ {
			gx := -int(up[i-1]) - 2*int(md[i-1]) - int(dn[i-1]) +
				int(up[i+1]) + 2*int(md[i+1]) + int(dn[i+1])
			gy := -int(up[i-1]) - 2*int(up[i]) - int(up[i+1]) +
				int(dn[i-1]) + 2*int(dn[i]) + int(dn[i+1])

			mag := math.Sqrt(float64(gx*gx + gy*gy))
			if mag > 255 {
				mag = 255
			}
			out[i] = uint8(mag)
		}
	}
	return dst
}

// ResizeGray は画像を指定サイズのグレースケールにリサイズする（面積平均）。
//
// **最近傍法にしてはいけない。** 1マスは 40〜115px あり、これを 24x24 に
// 落とすので最近傍だと 3〜5px おきの点をつまむ形になる。盤面座標が 1px ずれると
// つまむ点が総入れ替えになり、576次元ベクトルが別物になってしまう。
// 実測で、盤面座標を 1px ずらすだけで誤認識マスが 22 → 112（全891マス）に
// 増えていた。面積平均なら 1px のずれは各画素の重みがわずかに動くだけになる。
func ResizeGray(src image.Image, w, h int) *image.Gray {
	srcBounds := src.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()

	dst := image.NewGray(image.Rect(0, 0, w, h))
	if srcW <= 0 || srcH <= 0 {
		return dst
	}
	// グレースケールなら画素を直接読む（`At` は 1 画素ごとに色をインタフェースへ詰める）。
	// 値は同じ（輝度 y の色を輝度に直すと y に戻る）
	sg, _ := src.(*image.Gray)
	for y := 0; y < h; y++ {
		y0 := srcBounds.Min.Y + y*srcH/h
		y1 := srcBounds.Min.Y + (y+1)*srcH/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0 := srcBounds.Min.X + x*srcW/w
			x1 := srcBounds.Min.X + (x+1)*srcW/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			sum, n := 0, 0
			if sg != nil {
				for sy := y0; sy < y1; sy++ {
					o := sg.PixOffset(x0, sy)
					for _, v := range sg.Pix[o : o+x1-x0] {
						sum += int(v)
					}
				}
				dst.Pix[y*dst.Stride+x] = uint8(sum / ((y1 - y0) * (x1 - x0)))
				continue
			}
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, b, _ := src.At(sx, sy).RGBA()
					sum += int((19595*r + 38470*g + 7471*b + 1<<15) >> 24)
					n++
				}
			}
			if n == 0 {
				continue
			}
			dst.SetGray(x, y, color.Gray{Y: uint8(sum / n)})
		}
	}
	return dst
}

func MedianBrightnessRect(img image.Image, rect image.Rectangle) uint8 {
	if rect.Empty() {
		return 0
	}
	var hist [256]int
	if sg, ok := img.(*image.Gray); ok && rect.In(sg.Rect) {
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			o := sg.PixOffset(rect.Min.X, y)
			for _, v := range sg.Pix[o : o+rect.Dx()] {
				hist[v]++
			}
		}
	} else {
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				hist[GrayValue(img.At(x, y))]++
			}
		}
	}
	half := rect.Dx() * rect.Dy() / 2
	sum := 0
	for v, n := range hist {
		sum += n
		if sum > half {
			return uint8(v)
		}
	}
	return 255
}
