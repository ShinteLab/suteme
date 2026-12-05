package recognize

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/ShinteLab/suteme/internal/fileio"
)

func sqNorm(v []float64) float64 {
	s := 0.0
	for _, x := range v {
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
	v := gradientVector(strokeImage(60, 28, true))
	if len(v) != inputSize {
		t.Fatalf("長さ %d（%d のはず）", len(v), inputSize)
	}
	if n := sqNorm(v); math.Abs(n-inputSize) > 1e-3*inputSize {
		t.Errorf("模様のある画像の 2 乗和が %.2f（%d のはず）", n, inputSize)
	}
	for i, x := range v {
		if x != fileio.Quantize(x) {
			t.Fatalf("%d 番目が float32 に丸められていない", i)
		}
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
	ds, _ := dist2(base, shifted, math.Inf(1))
	do, _ := dist2(base, other, math.Inf(1))
	if ds >= do/2 {
		t.Errorf("2px ずらした距離 %.1f が、向きの違う線との距離 %.1f の半分以上", ds, do)
	}
}
