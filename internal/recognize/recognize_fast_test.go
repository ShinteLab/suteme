package recognize

import (
	"bytes"
	"image"
	"math"
	"math/rand"
	"path/filepath"
	"testing"

	"github.com/ShinteLab/suteme/internal/classify"
	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/region"
	"github.com/ShinteLab/suteme/internal/testutil"
)

// 認識の速い経路が、素直に書いた経路と同じ答えを返すこと（「認識の速さ」の節）。
//
//   - 向きと駒種を 1 回の走査にまとめる（`KNN.matchPiece`）
//   - マスの輝度を盤ごとに先に作る（`RecognizeBoardDetail` の `WithGrayPlane`）
//
// どちらも計算の中身は変えていないので、盤面・向き・駒種・確信度（ビット単位）が一致する。

// classifyCellSeparate は `classifyCellInfo` + `Predict` を、向きの照合 2 回と
// 駒種の推論 1 回に分けて書いたもの（まとめる前の実装）。
func classifyCellSeparate(cell image.Image, boardColor uint8, emptyMax float64, kn *KNN) (cat classify.CellCategory, overturned bool, class int, conf float64) {
	cat, _, cover := classify.ClassifyCellCover(cell, boardColor, emptyMax)
	rot := imaging.Rotate180(cell)
	up := kn.PieceDistance(cell)
	down := kn.PieceDistance(rot)
	if cat == classify.CellEmpty {
		if cover != classify.CoverUnmeasured && cover < emptyMax*overturnCoverFrac {
			return classify.CellEmpty, false, -1, 0
		}
		pd := distLimit(math.Min(up, down))
		if distFloat(pd)/EmptyDistNorm > overturnPieceMax {
			return classify.CellEmpty, false, -1, 0
		}
		if _, empty := kn.matchesEmpty(cell, rot, pd); empty {
			return classify.CellEmpty, false, -1, 0
		}
		overturned = true
	}
	cat, ncell := classify.CellPieceUp, cell
	if down < up {
		cat, ncell = classify.CellPieceDown, rot
	}
	class, conf = kn.Predict(ncell)
	return cat, overturned, class, conf
}

// randomKNN は合成盤のマスから作った入力に雑音を足したサンプルで k-NN を作る。
func randomKNN(t *testing.T, img image.Image, br *region.BoardRegion, rng *rand.Rand) *KNN {
	t.Helper()
	var samples []TrainingSample
	for r := 0; r < 9; r++ {
		for c := 0; c < 9; c++ {
			cell := br.ExtractCell(img, r, c)
			for _, in := range [][]uint8{CellToInput(cell), CellToInput(imaging.Rotate180(cell)), CellToInputFull(cell)} {
				for k := 0; k < 3; k++ {
					v := make([]uint8, len(in))
					for i := range v {
						v[i] = uint8(max(0, min(255, int(in[i])+int(rng.NormFloat64()*0.3*inputScale*float64(k)))))
					}
					samples = append(samples, TrainingSample{Input: v, Label: rng.Intn(numClasses)})
				}
			}
		}
	}
	return NewKNN(samples)
}

func TestMatchPieceMatchesSeparate(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for name, img := range testutil.ImageVariants(t) {
		br := region.BoardRegionFromRect(0, 0, testutil.Cell*9, testutil.Cell*9)
		kn := randomKNN(t, img, br, rng)
		bc := region.BoardColor(img, br)
		for _, emptyMax := range []float64{classify.EmptyCoverMax, 0.5, 2} {
			for r := 0; r < 9; r++ {
				for c := 0; c < 9; c++ {
					cell := br.ExtractCell(img, r, c)
					got := classifyCellInfo(cell, bc, emptyMax, kn)
					cat, over, class, conf := classifyCellSeparate(cell, bc, emptyMax, kn)
					if got.cat != cat || got.overturned != over {
						t.Fatalf("%s (%d,%d) 境目 %.2f: cat=%v overturned=%v（分けた経路は %v / %v）", name, r, c, emptyMax, got.cat, got.overturned, cat, over)
					}
					if cat == classify.CellEmpty {
						continue
					}
					if !got.predicted || got.class != class || math.Float64bits(got.conf) != math.Float64bits(conf) {
						t.Fatalf("%s (%d,%d) 境目 %.2f: class=%d conf=%v（分けた経路は %d / %v）", name, r, c, emptyMax, got.class, got.conf, class, conf)
					}
					// 先に試す向きを変えても答えは同じ
					rot := imaging.Rotate180(cell)
					d1, t1 := kn.matchPiece(cell, rot, false)
					d2, t2 := kn.matchPiece(cell, rot, true)
					if d1 != d2 || t1 != t2 {
						t.Fatalf("%s (%d,%d): 先に試す向きで答えが変わる %v/%+v 対 %v/%+v", name, r, c, d1, t1, d2, t2)
					}
				}
			}
		}
	}
}

// そのままと 180 度が同じ距離なら先手（`up <= down`）。上下対称の入力で確かめる。
func TestMatchPieceTieIsUp(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			v := uint8(200)
			if (x >= 18 && x < 22 && y >= 6 && y < 34) || (y >= 18 && y < 22 && x >= 6 && x < 34) {
				v = 40 // 上下左右対称の十字
			}
			img.Pix[y*img.Stride+x] = v
		}
	}
	other := gradientVector(strokeImage(40, 10, true))
	kn := NewKNN([]TrainingSample{{Input: other, Label: 3}, {Input: gradientVector(strokeImage(40, 25, false)), Label: 5}})
	rot := imaging.Rotate180(img)
	if up, down := kn.PieceDistance(img), kn.PieceDistance(rot); up != down {
		t.Fatalf("対称の入力のはずが距離が違う: %v / %v", up, down)
	}
	for _, guess := range []bool{false, true} {
		if down, _ := kn.matchPiece(img, rot, guess); down {
			t.Errorf("同じ距離なのに後手になった（先に試す向き down=%v）", guess)
		}
	}
}

// 輝度を先に作った画像から切り出したマスが、今までの切り出し（RGBA への写し）と
// 同じ輝度・同じ入力ベクトルになること。
func TestExtractCellGrayPlaneMatchesCopy(t *testing.T) {
	for name, img := range testutil.ImageVariants(t) {
		br := region.BoardRegionFromRect(0, 0, testutil.Cell*9, testutil.Cell*9)
		planed := imaging.WithGrayPlane(img, br.Bounds)
		for r := 0; r < 9; r++ {
			for c := 0; c < 9; c++ {
				want := br.ExtractCell(img, r, c)
				got := br.ExtractCell(planed, r, c)
				g, ok := got.(*imaging.Cell).Image.(*image.Gray)
				if !ok {
					t.Fatalf("%s: 輝度を先に作った画像からの切り出しが輝度になっていない", name)
				}
				if a, b := got.(*imaging.Cell).Inner, want.(*imaging.Cell).Inner; a != b {
					t.Fatalf("%s (%d,%d): マスの範囲 %v（%v のはず）", name, r, c, a, b)
				}
				if g.Bounds() != want.Bounds() {
					t.Fatalf("%s (%d,%d): 範囲 %v（%v のはず）", name, r, c, g.Bounds(), want.Bounds())
				}
				wg := imaging.ConvertGray(want)
				for i := range wg.Pix {
					if wg.Pix[i] != g.Pix[i] {
						t.Fatalf("%s (%d,%d): 輝度が違う", name, r, c)
					}
				}
				if a, b := imaging.MedianBrightnessRect(want, want.Bounds()), imaging.MedianBrightnessRect(g, g.Bounds()); a != b {
					t.Fatalf("%s (%d,%d): 中央値 %d 対 %d", name, r, c, a, b)
				}
				for _, pair := range [][2]image.Image{{want, got}, {imaging.Rotate180(want), imaging.Rotate180(got)}} {
					for k, f := range []func(image.Image) []uint8{CellToInput, CellToInputFull} {
						x, y := f(pair[0]), f(pair[1])
						if !bytes.Equal(x, y) {
							t.Fatalf("%s (%d,%d): 入力ベクトル %d が違う", name, r, c, k)
						}
					}
				}
			}
		}
	}
}

// 保存済みの局面でも、分けた経路と同じ答えになること（データがあるときだけ）。
func TestRecognizeMatchesSeparate(t *testing.T) {
	dir, entries := testutil.LoadSavedBoards(t)
	p, err := LoadPredictor(filepath.Dir(dir))
	if err != nil {
		t.Skipf("学習データが無いのでスキップ（%v）", err)
	}
	kn, ok := p.(*KNN)
	if !ok {
		t.Skip("k-NN ではないのでスキップ")
	}
	if len(entries) > 12 {
		entries = entries[len(entries)-12:] // 分けた経路は遅い
	}
	type res struct{ cells, diff int }
	rs := testutil.MapSavedBoards(dir, entries, func(e testutil.HistoryEntry, img image.Image) res {
		b := e.Bounds
		br := region.BoardRegionFromRect(b.X1, b.Y1, b.X2, b.Y2)
		// 81マスを読む本体（`Recognize` の `WithRegion` と同じ経路）
		_, cells, _, emptyMax := RecognizeBoardDetail(img, br, kn)
		bc := region.BoardColor(img, br)
		var out res
		for _, cd := range cells {
			cell := br.ExtractCell(img, cd.Row, cd.Col)
			cat, over, class, conf := classifyCellSeparate(cell, bc, emptyMax, kn)
			out.cells++
			if cd.Category != cat || (cd.PieceBy == "match") != over ||
				(cat != classify.CellEmpty && (cd.Class != class || math.Float64bits(cd.Confidence) != math.Float64bits(conf))) {
				out.diff++
			}
		}
		return out
	})
	cells, diff := 0, 0
	for _, r := range rs {
		cells += r.cells
		diff += r.diff
	}
	t.Logf("%d 局面 / %d マス: 分けた経路との食い違い %d", len(entries), cells, diff)
	if diff > 0 {
		t.Errorf("分けた経路と %d マス食い違う", diff)
	}
}

// 打ち切りのある `dist2` が、最後まで足した 2 乗距離と同じ答えを返すこと。
func TestDist2MatchesNaive(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	for trial := 0; trial < 300; trial++ {
		a, b := make([]uint8, inputSize), make([]uint8, inputSize)
		for i := range a {
			a[i] = uint8(rng.Intn(256))
			b[i] = uint8(max(0, min(255, int(a[i])+rng.Intn(1+trial)-trial/2)))
			if trial == 0 { // 最も遠い組でも桁あふれしないこと
				a[i], b[i] = 0, 255
			}
		}
		want := int32(0)
		for i := range a {
			d := int32(a[i]) - int32(b[i])
			want += d * d
		}
		for _, limit := range []int32{noDist, want + 1, want, want/2 + 1} {
			got, ok := dist2(a, b, limit)
			if ok != (want < limit) || (ok && got != want) {
				t.Fatalf("%d 回目 上限 %d: %d/%v, want %d", trial, limit, got, ok, want)
			}
		}
	}
}
