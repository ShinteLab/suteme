package suteme

import (
	"image"
	"math"
)

// 入力ベクトルは勾配方向の特徴（v9）。マス画像を gradientSize 四方に落とし、
// gradientCells x gradientCells のセルごとに「どの向きの縁がどれだけあるか」を
// gradientBins 方向のヒストグラムにする（8 x 8 x 9 = 576 次元 = inputSize）。
//
// **v8 までは 24x24 の輝度そのものを並べていた。** 輝度は 1px のずれ・線の太さ・
// 駒の地の濃淡がそのまま距離に乗るので、初めて見る盤の駒が学習済みの同じ駒に
// 近づかない。勾配の向きは字画の形だけを残し、セルにまたがって配るので数px の
// ずれにも鈍い。実測（k-NN もしきい値もそのまま、駒の入力だけ差し替えた段階）:
//
//	                                 全マス   駒種    駒種違い  向き
//	見た目 LOO（83 局面）  輝度       92.40%  81.73%    459      45
//	                       勾配       96.31%  91.51%    220      13
//	局面 LOO（250 局面）   輝度       97.4%   94.0%      —       38
//	                       勾配       98.6%   97.2%      —       15
//
// 大きさ・セル・方向の数は見た目 LOO で掃引した（全マス）。32〜48px は横ばいで、
// 中ほどの 40 を採ってある。
//
//	40px 8x8x9（採用） 96.50%    32px 96.31%    48px 96.33%    24px 96.07%
//	36px 6x6x16        95.88%    符号つき 16 方向 96.04%       48px 12x12x4 95.92%
//	平方根を取らない   96.43%（駒種違いは 199 に減るが向きの反転が 13 → 30）
//	セルごとに正規化   94.57%
const (
	gradientSize  = 40
	gradientCells = 8
	gradientBins  = 9
	// gradientFloor は正規化の下限（1 画素あたりの勾配の大きさ）。模様の無い空マスは
	// 勾配がほとんど無いので、そのまま 2 乗和を揃えるとノイズを引き伸ばすことになる。
	// 下限を置くとそうしたマスは原点の近くに写る（輝度の頃の「標準偏差の下限」と同じ役目）
	gradientFloor = 4.0
)

// gradientVector は画像を勾配方向の特徴にする。2 乗和は inputSize に揃える
// （勾配が `gradientFloor` に満たない画像はそれより小さくなる）。
// 値は float32 の精度へ丸める（`quantize`）。
func gradientVector(cell image.Image) []float64 {
	const n = gradientSize
	g := resizeGray(cell, n, n)
	at := func(x, y int) float64 {
		return float64(g.Pix[clampIndex(y, n)*g.Stride+clampIndex(x, n)])
	}
	const px = float64(n) / gradientCells // 1 セルの画素数
	h := make([]float64, inputSize)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			gx := at(x+1, y) - at(x-1, y)
			gy := at(x, y+1) - at(x, y-1)
			mag := math.Hypot(gx, gy)
			if mag == 0 {
				continue
			}
			// 向きは 180 度で同じとみなす（明→暗 と 暗→明 を区別しない）
			ang := math.Atan2(gy, gx)
			if ang < 0 {
				ang += math.Pi
			}
			if ang >= math.Pi {
				ang -= math.Pi
			}
			// 隣り合う 2 方向・4 セルに按分する（境目をまたいでも値が飛ばない）
			b := ang / math.Pi * gradientBins
			b0 := int(math.Floor(b))
			fb := b - float64(b0)
			b0 %= gradientBins
			b1 := (b0 + 1) % gradientBins
			cx := (float64(x)+0.5)/px - 0.5
			cy := (float64(y)+0.5)/px - 0.5
			x0, y0 := int(math.Floor(cx)), int(math.Floor(cy))
			fx, fy := cx-float64(x0), cy-float64(y0)
			for dy := 0; dy < 2; dy++ {
				yy := y0 + dy
				if yy < 0 || yy >= gradientCells {
					continue
				}
				wy := mag * (1 - fy)
				if dy == 1 {
					wy = mag * fy
				}
				for dx := 0; dx < 2; dx++ {
					xx := x0 + dx
					if xx < 0 || xx >= gradientCells {
						continue
					}
					w := wy * (1 - fx)
					if dx == 1 {
						w = wy * fx
					}
					i := (yy*gradientCells + xx) * gradientBins
					h[i+b0] += w * (1 - fb)
					h[i+b1] += w * fb
				}
			}
		}
	}
	// 平方根で強い縁の寄与を抑えてから、2 乗和を揃える（平方根の 2 乗和＝勾配の大きさの合計）
	var ss float64
	for i, v := range h {
		h[i] = math.Sqrt(v)
		ss += v
	}
	if f := float64(n*n) * gradientFloor; ss < f {
		ss = f
	}
	k := math.Sqrt(inputSize / ss)
	for i := range h {
		h[i] = quantize(h[i] * k)
	}
	return h
}
