package recognize

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/region"
)

// sqNorm は元の尺度（`inputFloats`）での 2 乗和
func sqNorm(v []uint8) float64 {
	s := 0.0
	for _, x := range inputFloats(v) {
		s += x * x
	}
	return s
}

// strokeImage は明るい地に暗い線を 1 本引いた画像（horizontal なら横線）。
func strokeImage(size, pos int, horizontal bool) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	for t := 4; t < size-4; t++ {
		for w := 0; w < 3; w++ {
			if horizontal {
				img.SetGray(t, pos+w, color.Gray{Y: 30})
			} else {
				img.SetGray(pos+w, t, color.Gray{Y: 30})
			}
		}
	}
	return img
}

// 入力ベクトルの長さと 2 乗和の約束（距離の尺度 `EmptyDistNorm` の前提）。
func TestGradientVectorNorm(t *testing.T) {
	v := gradientVector(crossHatch(60))
	if len(v) != inputSize {
		t.Fatalf("長さ %d（%d のはず）", len(v), inputSize)
	}
	if n := sqNorm(v); math.Abs(n-inputSize) > 0.01*inputSize {
		t.Errorf("模様のある画像の 2 乗和が %.2f（%d のはず）", n, inputSize)
	}
}

// 模様の無い画像は原点の近くに写ること（ノイズを引き伸ばさない。`gradientFloor`）。
func TestGradientVectorFlat(t *testing.T) {
	flat := image.NewGray(image.Rect(0, 0, 60, 60))
	for i := range flat.Pix {
		flat.Pix[i] = uint8(200 + i%2) // 1 階調のざらつき
	}
	if n := sqNorm(gradientVector(flat)); n > 0.5*inputSize {
		t.Errorf("平らな画像の 2 乗和が %.2f（%d の半分未満のはず）", n, inputSize)
	}
}

// 数 px のずれより、線の向きの違いのほうが遠いこと。
func TestGradientVectorShiftVsShape(t *testing.T) {
	base := gradientVector(strokeImage(60, 28, true))
	shifted := gradientVector(strokeImage(60, 30, true))
	other := gradientVector(strokeImage(60, 28, false))
	ds, _ := dist2(base, shifted, noDist)
	do, _ := dist2(base, other, noDist)
	if ds >= do/2 {
		t.Errorf("2px ずらした距離 %.1f が、向きの違う線との距離 %.1f の半分以上", float64(ds), float64(do))
	}
}

// crossHatch は縦横の線が何本も入った画像（字画のように勾配が散っている）。
func crossHatch(size int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		x, y := i%size, i/size
		img.Pix[i] = 200
		if x%14 < 3 || y%14 < 3 {
			img.Pix[i] = 30
		}
	}
	return img
}

// 並べ替え（`gradientOrder`）が全部の次元を 1 回ずつ使うこと。
func TestGradientOrderIsPermutation(t *testing.T) {
	seen := map[int]bool{}
	for _, i := range gradientOrder {
		if i < 0 || i >= inputSize || seen[i] {
			t.Fatalf("%d が範囲の外か重複", i)
		}
		seen[i] = true
	}
}

// 外周のマスでも、駒の入力はマスの同じ範囲から作られること。
//
// 盤の外枠で余白を切るので、外周のマスは外側の余白が無い。画像の大きさから余白を
// 見積もると範囲が内側へずれる（v10 までの不具合）。同じ絵を全部のマスに描いて、
// 入力が 1 つも違わないことを見る。
func TestCellToInputSameOnEdges(t *testing.T) {
	const cw, ch = 60, 66
	img := image.NewRGBA(image.Rect(0, 0, cw*9+40, ch*9+40))
	for y := 0; y < img.Rect.Dy(); y++ {
		for x := 0; x < img.Rect.Dx(); x++ {
			img.Set(x, y, color.Gray{Y: 200})
		}
	}
	for i := 0; i < 81; i++ {
		x0, y0 := 20+i%9*cw, 20+i/9*ch
		for y := 14; y < 52; y++ {
			for x := 14; x < 46; x++ {
				if x < 17 || y > 48 || (x+y)%13 < 3 {
					img.Set(x0+x, y0+y, color.Gray{Y: 40})
				}
			}
		}
	}
	br := region.BoardRegionFromRect(20, 20, 20+cw*9, 20+ch*9)
	for _, src := range []image.Image{img, imaging.WithGrayPlane(img, img.Bounds())} {
		want := CellToInput(br.ExtractCell(src, 4, 4))
		wantRot := CellToInput(imaging.Rotate180(br.ExtractCell(src, 4, 4)))
		for i := 0; i < 81; i++ {
			cell := br.ExtractCell(src, i/9, i%9)
			if !bytes.Equal(CellToInput(cell), want) {
				t.Errorf("(%d,%d): 盤の中央のマスと入力が違う", i/9, i%9)
			}
			if !bytes.Equal(CellToInput(imaging.Rotate180(cell)), wantRot) {
				t.Errorf("(%d,%d): 180 度回したときの入力が違う", i/9, i%9)
			}
		}
	}
}
