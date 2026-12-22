package recognize

import (
	"image"
	"math"
	"sort"

	"github.com/ShinteLab/suteme/internal/classify"
	"github.com/ShinteLab/suteme/internal/imaging"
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
	// inputScale は値を 8bit の整数にするときの倍率（`gradientVector`）。255/24 = 10.6 まで
	// 表せる。保存済み局面のサンプルの最大は 6.1 なので頭打ちにはならない
	inputScale = 24
)

// gradientOrder は入力ベクトルの並び。order[k] = k 番目に置く「セル*gradientBins + 方向」。
//
// **距離の計算（`dist2`）は先頭から足して途中で打ち切るので、サンプルによる差が大きい次元を
// 先に置くほど速い**（答えは並びに依らない）。差の大きさは「セルの差 × 方向の差」で近似する。
// 盤の外周のセルは小さく、横線・縦線の向きは大きい。
// ⚠️ **並びを変えたら学習データの版を上げること**（別のベクトルになる）。
var gradientOrder = func() [inputSize]int {
	// 保存済み 252 局面の駒サンプルの分散（セルごと・方向ごとの平均の 100 倍）
	cellVar := [gradientCells * gradientCells]int{
		10, 12, 12, 14, 13, 11, 10, 9,
		12, 13, 17, 25, 24, 17, 13, 11,
		10, 15, 25, 29, 27, 25, 17, 11,
		11, 19, 27, 26, 28, 31, 23, 12,
		13, 22, 25, 23, 26, 30, 26, 14,
		12, 21, 24, 21, 24, 27, 25, 14,
		13, 23, 30, 29, 31, 33, 26, 14,
		12, 23, 31, 32, 34, 38, 26, 14,
	}
	binVar := [gradientBins]int{30, 21, 19, 19, 24, 21, 16, 15, 20}
	var order [inputSize]int
	for i := range order {
		order[i] = i
	}
	v := func(i int) int { return cellVar[i/gradientBins] * binVar[i%gradientBins] }
	sort.SliceStable(order[:], func(a, b int) bool { return v(order[a]) > v(order[b]) })
	return order
}()

// gradientVector は画像を勾配方向の特徴にする。2 乗和は inputSize に揃える
// （勾配が `gradientFloor` に満たない画像はそれより小さくなる）。
//
// **値は `inputScale` 倍して 8bit の整数に丸める（v11）。** 丸めの誤差は距離に対して十分小さく、
// 初めて見る盤の駒の誤りは 148 → 149 マス（8659 マス中）で変わらない。整数なので距離が厳密に
// 決まり（`dist2`）、サンプル 1 件が 4.6KB（float64）→ 576 バイトになる。
func gradientVector(cell image.Image) []uint8 {
	const n = gradientSize
	g := imaging.ResizeGray(cell, n, n)
	at := func(x, y int) float64 {
		return float64(g.Pix[imaging.ClampIndex(y, n)*g.Stride+imaging.ClampIndex(x, n)])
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
	k := math.Sqrt(inputSize/ss) * inputScale
	out := make([]uint8, inputSize)
	for i, src := range gradientOrder {
		out[i] = uint8(math.Min(math.Round(h[src]*k), 255))
	}
	return out
}

// inputFloats は入力ベクトルを元の尺度（2 乗和が `inputSize`）の実数に戻す（NN に渡すため）。
func inputFloats(in []uint8) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		out[i] = float64(v) / inputScale
	}
	return out
}

// InputFloats は `inputFloats`（学習側が NN の教師データを作るのに使う）。
func InputFloats(in []uint8) []float64 { return inputFloats(in) }

// pieceCropInset は駒の入力に使う範囲の、マス（余白を除いた内側）の縁からの寄せ幅（%）。
const pieceCropInset = 15

// CellToInput は駒のマス画像を入力ベクトルにする（勾配方向の特徴。feature.go）。
//
// **マスの中央を固定の範囲で切り出す**（`ExtractCell` の余白を除いた内側を、さらに 15% ずつ
// 寄せた範囲。v10）。罫線と隣のマスの写り込みを外し、駒だけを残す。
//
// **v9 までは駒の外接矩形（地色と違う画素を囲んだ矩形）に切り揃えていた。** 輝度の特徴では
// それが効いた（駒がマスのどこに・どの大きさで描かれるかを消せる）が、勾配の特徴では逆に
// 足を引っ張っていた: 駒の色が盤に近いと矩形が墨の字だけを囲み、撮るたびに揺れる。
// 実測（見た目LOO 83 局面 / 16 見た目・手動座標。空の判定は v9 のまま）:
//
//	                         全マス   駒種    駒種違い  向き  完全一致
//	外接矩形（v9）           96.61%  91.90%    212      12     16
//	外接矩形 + 1 割の余白    95.05%  88.18%    311      17      7
//	外接矩形を最小 70x80%    97.16%  93.19%    179       9     17
//	マスの内側ぜんぶ         96.77%  92.33%    195      17     20
//	内側を 5% 寄せる         97.32%  93.62%    154      22     22
//	内側を 10% 寄せる        97.75%  94.66%    130      17     28
//	内側を 12% 寄せる        97.86%  95.02%    117      20     28
//	**内側を 15% 寄せる**    97.77%  94.98%    114      24     26
//	内側を 20% 寄せる        97.84%  95.20%    104      28     27
//
// 8〜20% は横ばい。局面LOO（250 局面）でも 10% で全マス 99.1%・駒種 98.0%、15% で 99.3%・98.5%
// （外接矩形は 98.9%・97.4%）。寄せるほど駒種違いは減るが向きの反転と空→駒が増えるので、中ほどを採る。
//
// **余白を除く範囲は、切り出しに添えてある本当のマスの範囲を使う（`cellInner`。v11）。**
// 画像の大きさから見積もると、外側の余白が無い外周の 32 マスだけ範囲が内側へずれる。
// 実測（見た目LOO 252 局面 / 24 束・手動座標）で、直すと誤りが 232 → 191 マス、
// 完全一致が 133 → 162 局面になった（直す前の駒の誤り率は外周 3.95%・内側 1.78%）。
func CellToInput(cell image.Image) []uint8 {
	in := cellInner(cell)
	dx, dy := in.Dx()*pieceCropInset/100, in.Dy()*pieceCropInset/100
	return gradientVector(imaging.SubImage(cell, image.Rect(in.Min.X+dx, in.Min.Y+dy, in.Max.X-dx, in.Max.Y-dy)))
}

// CellToInputFull は余白も含めたマス全体を入力ベクトルにする。
//
// **空マスの照合はこちらを使う**（空サンプルも学習側でこちらで作る。`SampleInput`）。
// 空は罫線と木目がそのまま手掛かりなので、切り出さない。
func CellToInputFull(cell image.Image) []uint8 { return gradientVector(cell) }

// SampleInput は学習サンプルの入力ベクトルを作る。
// 空（ClassEmpty）だけマス全体を使う（CellToInputFull 参照）。
func SampleInput(cell image.Image, class int) []uint8 {
	if class == ClassEmpty {
		return CellToInputFull(cell)
	}
	return CellToInput(cell)
}

// cellInner は余白を除いた本当のマスの範囲。`ExtractCell` の切り出しでなければ
// （範囲が添えられていなければ）、余白が 4 辺に付いているものとして大きさから見積もる。
func cellInner(cell image.Image) image.Rectangle {
	if c, ok := cell.(*imaging.Cell); ok {
		return c.Inner
	}
	return classify.TrimCellPadding(cell.Bounds())
}
