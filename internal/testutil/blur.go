package testutil

import "image"

// BoxBlurNaive は BoxBlur の素直な実装（(2r+1)^2 の窓を毎回舐める）。
// **高速化した BoxBlur の答えが変わっていないことを測るためだけに置いてある。**
// 検出・分類・帯判定はすべてこの値の上に乗っているので、
// 「速いが少し違う」は許容できない（学習データの版が上がることになる）。
func BoxBlurNaive(src *image.Gray, radius int) *image.Gray {
	bounds := src.Bounds()
	dst := image.NewGray(bounds)
	size := 2*radius + 1
	div := size * size
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			sum := 0
			for dy := -radius; dy <= radius; dy++ {
				for dx := -radius; dx <= radius; dx++ {
					ny, nx := y+dy, x+dx
					if ny < bounds.Min.Y {
						ny = bounds.Min.Y
					}
					if ny >= bounds.Max.Y {
						ny = bounds.Max.Y - 1
					}
					if nx < bounds.Min.X {
						nx = bounds.Min.X
					}
					if nx >= bounds.Max.X {
						nx = bounds.Max.X - 1
					}
					sum += int(src.GrayAt(nx, ny).Y)
				}
			}
			dst.Pix[dst.PixOffset(x, y)] = uint8(sum / div)
		}
	}
	return dst
}
