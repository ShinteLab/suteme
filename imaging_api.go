package suteme

// internal/imaging の公開名の窓口（中身はそちら。`go doc` で読める説明もそちらにある）。

import (
	"image"

	"github.com/ShinteLab/suteme/internal/imaging"
)

// Rotate180 は画像を180度回転する
// 後手の駒を先手向きに正規化してNNに入力するために使う
func Rotate180(src image.Image) image.Image {
	return imaging.Rotate180(src)
}
