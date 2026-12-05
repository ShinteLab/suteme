package recognize

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/ShinteLab/suteme/internal/imaging"
)

// woodCell は木目の縞が数本入った空マスを作る。
// extra が真なら縁に短いかけらを足す（撮り直しで縞の端が出入りする状況）。
func woodCell(w, h int, extra bool) image.Image {
	img := image.NewGray(image.Rect(0, 0, w, h))
	lines := []float64{14, 20, 27}
	for y := 0; y < h; y++ {
		// 実盤の木目はまっすぐではない。蛇行させないと「列のほぼ全高が
		// 埋まっている列」としてグリッド線と一緒に落ちてしまう
		wob := 2 * math.Sin(float64(y)/7)
		for x := 0; x < w; x++ {
			v := uint8(170)
			for _, cx := range lines {
				if math.Abs(float64(x)-(cx+wob)) < 1.2 {
					v = 120
				}
			}
			// 縁に短い縞のかけら。**マスの見た目はほとんど変わらないのに
			// 外接矩形の左端はここまで広がる**
			if extra && y >= 12 && y < 22 && (x == 8 || x == 9) {
				v = 120
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img
}

func inputDist(x, y []float64) float64 {
	d := 0.0
	for i := range x {
		d += (x[i] - y[i]) * (x[i] - y[i])
	}
	return d / EmptyDistNorm
}

// 縁に数 px のかけらが出入りしただけの同じ空マスは、空サンプルと一致すること。
func TestEmptyMatchIgnoresFragments(t *testing.T) {
	a := woodCell(40, 46, false)
	b := woodCell(40, 46, true)

	if full := inputDist(CellToInputFull(a), CellToInputFull(b)); full >= emptyMatchMax {
		t.Errorf("マス全体の距離 %.3f が %.2f 以上。空の一致判定が働かない", full, emptyMatchMax)
	}

	// 学習側（SampleInput）も同じ表現でなければ意味が無い
	kn := NewKNN([]TrainingSample{{Input: SampleInput(a, ClassEmpty), Label: ClassEmpty}})
	if class, _ := kn.Predict(b); class != ClassEmpty {
		t.Errorf("class = %d, want ClassEmpty（縁に数px 増えただけの同じ空マス）", class)
	}
	// 分類器が後手と誤って 180 度回して渡してきても拾えること（空に向きは無い）
	if class, _ := kn.Predict(imaging.Rotate180(b)); class != ClassEmpty {
		t.Error("180度回した空マスが ClassEmpty にならない")
	}
}

// 駒サンプルは CellToInput（マスの中央）、空サンプルは CellToInputFull（マス全体）
func TestSampleInputCropsPieces(t *testing.T) {
	cell := woodCell(40, 46, true)
	got, want := SampleInput(cell, 0), CellToInput(cell)
	for i := range want {
		if got[i] != want[i] {
			t.Fatal("駒サンプルは CellToInput のままであること")
		}
	}
}
