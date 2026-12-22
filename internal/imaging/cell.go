package imaging

import "image"

// Cell はマスの切り出し画像に「余白を除いた、本当のマスの範囲」を添えたもの
// （`region.BoardRegion.ExtractCell` が返す）。
//
// **余白は 4 辺に同じだけ付いているとは限らない。** 盤の外枠より外へは出さないので、
// 外周の 32 マスは外側の余白が無い。画像の大きさだけから余白を見積もると
// （`classify.TrimCellPadding`）、外周のマスだけ範囲が内側へずれる。
type Cell struct {
	image.Image
	Inner image.Rectangle
}

// unwrap は Cell や GrayPlaned の中の画像を返す（画素を直接読むため）。
func unwrap(img image.Image) image.Image {
	switch v := img.(type) {
	case *Cell:
		return v.Image
	case *GrayPlaned:
		return v.Image // 添えた輝度（`RGBAGray`）とは丸め方が違うので、元の画像から読む
	}
	return img
}

// SubImage は範囲 r を切り出す。SubImage を持たない画像はグレースケールへ落としてから切る。
func SubImage(img image.Image, r image.Rectangle) image.Image {
	img = unwrap(img)
	r = r.Intersect(img.Bounds())
	if r.Empty() {
		return img
	}
	if s, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return s.SubImage(r)
	}
	return ConvertGray(img).SubImage(r)
}
