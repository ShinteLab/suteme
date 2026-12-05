package testutil

import (
	"image"
	"image/color"
	"math/rand"
	"testing"
)

const (
	Cell   = 40  // 1マスの辺
	BoardV = 200 // 盤面の明るさ
	pieceV = 30  // 駒（暗いブロブ）の明るさ
	LineV  = 90  // グリッド線の明るさ
)

// Piece は合成画像に置く駒。gote=true なら駒を180度回転して置く
// （ClassifyCellWith は駒の幅プロファイルの重心が底辺側に寄ることで向きを決める）
type Piece struct {
	Row, Col int
	Gote     bool
}

// MakeBoardImage は 9x9 の合成盤面画像を作る。画像全体がちょうど盤面で、
// 外枠も含めた 10x10 のグリッド線を引く。
//
// **グリッド線は省略できない。** ValidateBoard はマス割りが実際の格子線に
// 乗っているかで信頼度を出すので、線の無い一様な板は「盤面ではない」と
// 判定されて detectBoardRegion が nil を返す。実盤の画像には必ず線がある。
func MakeBoardImage(pieces []Piece) *image.Gray {
	size := Cell * 9
	img := image.NewGray(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: BoardV})
		}
	}
	// グリッド線。右端・下端の線は画像内に収まるよう 1px 内側に引く
	for i := 0; i <= 9; i++ {
		p := i * Cell
		if p >= size {
			p = size - 1
		}
		for j := 0; j < size; j++ {
			img.SetGray(p, j, color.Gray{Y: LineV})
			img.SetGray(j, p, color.Gray{Y: LineV})
		}
	}
	// 駒を模した台形。尖り側(apex)が狭く底辺側(base)が広い五角形の代用で、
	// この上下の幅の差が向き判定の手がかりになる
	const (
		pieceH    = 26
		apexW     = 8
		baseW     = 26
		pieceTopY = (Cell - pieceH) / 2
	)
	for _, p := range pieces {
		for i := 0; i < pieceH; i++ {
			w := apexW + (baseW-apexW)*i/(pieceH-1)
			y := p.Row*Cell + pieceTopY + i
			if p.Gote {
				// 後手: 底辺が上
				y = p.Row*Cell + pieceTopY + (pieceH - 1 - i)
			}
			x0 := p.Col*Cell + (Cell-w)/2
			for x := x0; x < x0+w; x++ {
				img.SetGray(x, y, color.Gray{Y: pieceV})
			}
		}
	}
	return img
}

// ImageVariants は色の持ち方が違う画像（同じ盤の絵）。JPEG（YCbCr）と半透明の NRGBA は
// `*image.RGBA` へ写すと 8bit に丸められるので、輝度の取り方の違いが出やすい。
func ImageVariants(t *testing.T) map[string]image.Image {
	t.Helper()
	board := MakeBoardImage([]Piece{{Row: 2, Col: 3, Gote: true}, {Row: 6, Col: 5}, {Row: 0, Col: 0}})
	rng := rand.New(rand.NewSource(1))
	b := board.Bounds().Inset(-7) // 盤の外にも少し余白
	rgba := image.NewRGBA(b)
	nrgba := image.NewNRGBA(b)
	ycc := image.NewYCbCr(b, image.YCbCrSubsampleRatio420)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			v := 230
			if (image.Point{x, y}).In(board.Bounds()) {
				v = int(board.GrayAt(x, y).Y)
			}
			v += rng.Intn(21) - 10
			v = min(max(v, 0), 255)
			c := color.RGBA{uint8(v), uint8(min(v+rng.Intn(40), 255)), uint8(v / 2), 255}
			rgba.SetRGBA(x, y, c)
			nrgba.SetNRGBA(x, y, color.NRGBA{c.R, c.G, c.B, uint8(128 + rng.Intn(128))})
			yy, cb, cr := color.RGBToYCbCr(c.R, c.G, c.B)
			ycc.Y[ycc.YOffset(x, y)] = yy
			ycc.Cb[ycc.COffset(x, y)] = cb
			ycc.Cr[ycc.COffset(x, y)] = cr
		}
	}
	return map[string]image.Image{"rgba": rgba, "nrgba": nrgba, "ycbcr": ycc, "gray": board}
}
