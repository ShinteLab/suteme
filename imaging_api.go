package suteme

// internal/imaging の公開名の窓口（中身はそちら。`go doc` で読める説明もそちらにある）。

import (
	"image"
	"image/color"

	"github.com/ShinteLab/suteme/internal/imaging"
)

// BoxBlur は半径 radius の箱ぼかしをかける。端は最も近い画素で埋める。
func BoxBlur(src *image.Gray, radius int) *image.Gray {
	return imaging.BoxBlur(src, radius)
}

func CloneRGBA(src image.Image) *image.RGBA {
	return imaging.CloneRGBA(src)
}

func ConvertGray(src image.Image) *image.Gray {
	return imaging.ConvertGray(src)
}

func DrawLine(img *image.RGBA, p1 image.Point, p2 image.Point, c color.RGBA) {
	imaging.DrawLine(img, p1, p2, c)
}

// Rotate180 は画像を180度回転する
// 後手の駒を先手向きに正規化してNNに入力するために使う
func Rotate180(src image.Image) image.Image {
	return imaging.Rotate180(src)
}

func SaveImage(path string, img image.Image) error {
	return imaging.SaveImage(path, img)
}

func Sobel(src *image.Gray) *image.Gray {
	return imaging.Sobel(src)
}

func Threshold(src *image.Gray, thresh uint8) *image.Gray {
	return imaging.Threshold(src, thresh)
}
