package detect

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/region"
	"github.com/ShinteLab/suteme/internal/testutil"
)

// 盤面検出を速くした部分（grayplane.go ほか）が、**総当たりの旧実装と同じ答えを返す**こと。
// 旧実装はここに写してある（`BoxBlurNaive` と同じ流儀）。

// copyToRGBA は旧実装の「範囲 r を *image.RGBA へ写す」（原点は 0）。
func copyToRGBA(img image.Image, r image.Rectangle) *image.RGBA {
	sub := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			sub.Set(x-r.Min.X, y-r.Min.Y, img.At(x, y))
		}
	}
	return sub
}

// medianBrightnessNaive は旧 `medianBrightness`（全画素を並べて真ん中）。
func medianBrightnessNaive(img image.Image) uint8 {
	b := img.Bounds()
	pixels := make([]int, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			pixels = append(pixels, int(imaging.GrayValue(img.At(x, y))))
		}
	}
	sort.Ints(pixels)
	if len(pixels) == 0 {
		return 0
	}
	return uint8(pixels[len(pixels)/2])
}

// cellUniformityNaive は旧 `cellUniformitySkip`（マスを *image.RGBA に写して中央値を並べ替えで取る）。
func cellUniformityNaive(img image.Image, br *region.BoardRegion, skip *[9][9]bool) float64 {
	medians := make([]uint8, 0, 81)
	for r := 0; r < 9; r++ {
		for c := 0; c < 9; c++ {
			if skip != nil && skip[r][c] {
				continue
			}
			rect := unclippedCellRect(img, br, r, c)
			if rect.Empty() {
				return 0
			}
			medians = append(medians, medianBrightnessNaive(copyToRGBA(img, rect)))
		}
	}
	sorted := make([]int, len(medians))
	for i, v := range medians {
		sorted[i] = int(v)
	}
	sort.Ints(sorted)
	boardColor := sorted[len(sorted)/2]
	ok := 0
	for _, v := range medians {
		d := int(v) - boardColor
		if d < 0 {
			d = -d
		}
		if d <= 40 {
			ok++
		}
	}
	return float64(ok) / float64(len(medians))
}

// lineProjectionsNaive は旧 `lineProjections`（GrayAt で読み、int の勾配を持つ）。
func lineProjectionsNaive(blurred *image.Gray) (row, col []float64) {
	b := blurred.Bounds()
	w, h := b.Dx(), b.Dy()
	row = make([]float64, h)
	col = make([]float64, w)
	if w < 3 || h < 3 {
		return row, col
	}
	at := func(x, y int) int { return int(blurred.GrayAt(x+b.Min.X, y+b.Min.Y).Y) }
	gx := make([]int, w*h)
	gy := make([]int, w*h)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			tl, tc, tr := at(x-1, y-1), at(x, y-1), at(x+1, y-1)
			bl, bc, br := at(x-1, y+1), at(x, y+1), at(x+1, y+1)
			gx[y*w+x] = absInt(-tl - 2*at(x-1, y) - bl + tr + 2*at(x+1, y) + br)
			gy[y*w+x] = absInt(-tl - 2*tc - tr + bl + 2*bc + br)
		}
	}
	median := func(v []int) float64 {
		s := append([]int(nil), v...)
		for i := range s {
			s[i] = minInt(s[i], 255)
		}
		sort.Ints(s)
		return float64(s[len(s)/2])
	}
	for y := 0; y < h; y++ {
		row[y] = median(gy[y*w : (y+1)*w])
	}
	for x := 0; x < w; x++ {
		v := make([]int, h)
		for y := 0; y < h; y++ {
			v[y] = gx[y*w+x]
		}
		col[x] = median(v)
	}
	return row, col
}

// gridAlignmentNaive は旧 `gridAlignment`（範囲を *image.RGBA に写して ConvertGray）。
func gridAlignmentNaive(img image.Image, br *region.BoardRegion) float64 {
	b := br.Bounds.Intersect(img.Bounds())
	if b.Dx() < 9*3 || b.Dy() < 9*3 {
		return 0
	}
	rowProj, colProj := lineProjectionsNaive(testutil.BoxBlurNaive(imaging.ConvertGray(copyToRGBA(img, b)), 2))
	v, vOn := axisAlignmentOn(rowProj, float64(br.Bounds.Min.Y-b.Min.Y), float64(br.Bounds.Dy())/9)
	h, hOn := axisAlignmentOn(colProj, float64(br.Bounds.Min.X-b.Min.X), float64(br.Bounds.Dx())/9)
	if vOn < minLineStrength || hOn < minLineStrength {
		return 0
	}
	return math.Min(v, h)
}

func validateBoardNaive(img image.Image, br *region.BoardRegion) float64 {
	u := cellUniformityNaive(img, br, nil)
	if u == 0 {
		return 0
	}
	a := gridAlignmentNaive(img, br) / gridAlignFull
	if a <= 0 {
		return 0
	}
	if a > 1 {
		a = 1
	}
	return u * a
}

// sobelNaive は旧 `Sobel`（GrayAt / SetGray）。
func sobelNaive(src *image.Gray) *image.Gray {
	b := src.Bounds()
	dst := image.NewGray(b)
	for y := b.Min.Y + 1; y < b.Max.Y-1; y++ {
		for x := b.Min.X + 1; x < b.Max.X-1; x++ {
			gx := -int(src.GrayAt(x-1, y-1).Y) - 2*int(src.GrayAt(x-1, y).Y) - int(src.GrayAt(x-1, y+1).Y) +
				int(src.GrayAt(x+1, y-1).Y) + 2*int(src.GrayAt(x+1, y).Y) + int(src.GrayAt(x+1, y+1).Y)
			gy := -int(src.GrayAt(x-1, y-1).Y) - 2*int(src.GrayAt(x, y-1).Y) - int(src.GrayAt(x+1, y-1).Y) +
				int(src.GrayAt(x-1, y+1).Y) + 2*int(src.GrayAt(x, y+1).Y) + int(src.GrayAt(x+1, y+1).Y)
			mag := math.Sqrt(float64(gx*gx + gy*gy))
			if mag > 255 {
				mag = 255
			}
			dst.SetGray(x, y, color.Gray{Y: uint8(mag)})
		}
	}
	return dst
}

func TestRGBAGrayMatchesCopy(t *testing.T) {
	for name, img := range testutil.ImageVariants(t) {
		b := img.Bounds()
		for _, r := range []image.Rectangle{b, image.Rect(b.Min.X+3, b.Min.Y+5, b.Max.X-11, b.Max.Y-2), image.Rect(40, 41, 97, 130)} {
			want := imaging.ConvertGray(copyToRGBA(img, r))
			for _, src := range []image.Image{img, imaging.WithGrayPlane(img, b), imaging.WithGrayPlane(img, r.Inset(4))} {
				got := imaging.RGBAGray(src, r)
				if got.Bounds() != r {
					t.Fatalf("%s: bounds %v, want %v", name, got.Bounds(), r)
				}
				for y := 0; y < r.Dy(); y++ {
					for x := 0; x < r.Dx(); x++ {
						if g, w := got.GrayAt(r.Min.X+x, r.Min.Y+y).Y, want.GrayAt(x, y).Y; g != w {
							t.Fatalf("%s %v (%d,%d): %d, want %d", name, r, x, y, g, w)
						}
					}
				}
			}
		}
		// DetectBoard の近道: *image.RGBA なら ConvertGray(img) とも同じ
		if _, ok := img.(*image.RGBA); ok {
			want := imaging.ConvertGray(img)
			got := imaging.RGBAGray(img, b)
			for i := range want.Pix {
				if want.Pix[i] != got.Pix[i] {
					t.Fatalf("%s: ConvertGray と違う (%d)", name, i)
				}
			}
		}
	}
}

func TestCellUniformityMatchesCopy(t *testing.T) {
	var skip [9][9]bool
	skip[0][0], skip[4][5] = true, true
	for name, img := range testutil.ImageVariants(t) {
		b := img.Bounds()
		for _, br := range []*region.BoardRegion{
			region.BoardRegionFromRect(0, 0, testutil.Cell*9, testutil.Cell*9),
			region.BoardRegionFromRect(-20, 10, testutil.Cell*9-15, testutil.Cell*9+30), // はみ出す窓
			region.BoardRegionFromRect(b.Min.X, b.Min.Y, b.Max.X, b.Max.Y),
		} {
			for _, sk := range []*[9][9]bool{nil, &skip} {
				want := cellUniformityNaive(img, br, sk)
				for _, src := range []image.Image{img, imaging.WithGrayPlane(img, b)} {
					if got := cellUniformitySkip(src, br, sk); got != want {
						t.Errorf("%s %v: %v, want %v", name, br.Bounds, got, want)
					}
				}
			}
		}
	}
}

func TestValidateBoardMatchesNaive(t *testing.T) {
	for name, img := range testutil.ImageVariants(t) {
		b := img.Bounds()
		for _, br := range []*region.BoardRegion{
			region.BoardRegionFromRect(0, 0, testutil.Cell*9, testutil.Cell*9),
			region.BoardRegionFromRect(testutil.Cell/2, 3, testutil.Cell*9+testutil.Cell/2, testutil.Cell*9+3), // 半マスずれ
			region.BoardRegionFromRect(-20, 10, testutil.Cell*9-15, testutil.Cell*9+30),
		} {
			want := validateBoardNaive(img, br)
			if got := boardConfidence(img, br); got != want {
				t.Errorf("%s %v: %v, want %v", name, br.Bounds, got, want)
			}
			// 検出の中で使う控え（同じ値を返すこと）
			p := imaging.WithGrayPlane(img, b)
			for i := 0; i < 2; i++ {
				if got := boardConfidence(p, br); got != want {
					t.Errorf("%s %v（控え %d 回目）: %v, want %v", name, br.Bounds, i, got, want)
				}
			}
		}
	}
}

func TestLineProjectionsMatchesNaive(t *testing.T) {
	for name, img := range testutil.ImageVariants(t) {
		g := imaging.BoxBlur(imaging.ConvertGray(img), 2)
		for _, sub := range []*image.Gray{g, g.SubImage(image.Rect(10, 12, 200, 170)).(*image.Gray)} {
			wr, wc := lineProjectionsNaive(sub)
			gr, gc := lineProjections(sub)
			for i := range wr {
				if wr[i] != gr[i] {
					t.Fatalf("%s row[%d] = %v, want %v", name, i, gr[i], wr[i])
				}
			}
			for i := range wc {
				if wc[i] != gc[i] {
					t.Fatalf("%s col[%d] = %v, want %v", name, i, gc[i], wc[i])
				}
			}
		}
	}
}

func TestSobelMatchesNaive(t *testing.T) {
	for name, img := range testutil.ImageVariants(t) {
		g := imaging.BoxBlur(imaging.ConvertGray(img), 2)
		for _, sub := range []*image.Gray{g, g.SubImage(image.Rect(10, 12, 200, 170)).(*image.Gray)} {
			want, got := sobelNaive(sub), imaging.Sobel(sub)
			r := sub.Bounds()
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					if want.GrayAt(x, y) != got.GrayAt(x, y) {
						t.Fatalf("%s (%d,%d): %v, want %v", name, x, y, got.GrayAt(x, y), want.GrayAt(x, y))
					}
				}
			}
		}
	}
}

// horizontalLinesNaive の閾値は旧実装（全値を並べて分位を取る）。
func horizontalLinesThreshNaive(blurred *image.Gray) int {
	b := blurred.Bounds()
	w, h := b.Dx(), b.Dy()
	var vals []int
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			X, Y := x+b.Min.X, y+b.Min.Y
			v := -int(blurred.GrayAt(X-1, Y-1).Y) - 2*int(blurred.GrayAt(X, Y-1).Y) - int(blurred.GrayAt(X+1, Y-1).Y) +
				int(blurred.GrayAt(X-1, Y+1).Y) + 2*int(blurred.GrayAt(X, Y+1).Y) + int(blurred.GrayAt(X+1, Y+1).Y)
			vals = append(vals, absInt(v))
		}
	}
	sort.Ints(vals)
	return vals[int(float64(len(vals)-1)*segEdgePercentile)]
}

// 度数で取る分位が並べ替えと同じになること、線分の答えが変わらないこと
// （線分そのものは閾値と |gy| だけで決まる）。
func TestHorizontalLinesMatchesNaive(t *testing.T) {
	for name, img := range testutil.ImageVariants(t) {
		g := imaging.BoxBlur(imaging.ConvertGray(img), 2)
		for _, sub := range []*image.Gray{g, g.SubImage(image.Rect(10, 12, 200, 170)).(*image.Gray), imaging.TransposeGray(g)} {
			want := horizontalLinesThreshNaive(sub)
			// 閾値を直接は返さないので、同じ閾値で線分を作る旧実装と突き合わせる
			got := horizontalLines(sub)
			ref := horizontalLinesWithThresh(sub, maxInt(want, 1))
			if len(got) != len(ref) {
				t.Fatalf("%s: %d 本, want %d 本", name, len(got), len(ref))
			}
			for i := range got {
				if got[i] != ref[i] {
					t.Fatalf("%s [%d]: %v, want %v", name, i, got[i], ref[i])
				}
			}
		}
	}
}

// horizontalLinesWithThresh は旧 `horizontalLines` の閾値より後ろ（閾値を外から与える）。
func horizontalLinesWithThresh(blurred *image.Gray, thresh int) []lineSegment {
	b := blurred.Bounds()
	w, h := b.Dx(), b.Dy()
	gy := make([]int, w*h)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			X, Y := x+b.Min.X, y+b.Min.Y
			v := -int(blurred.GrayAt(X-1, Y-1).Y) - 2*int(blurred.GrayAt(X, Y-1).Y) - int(blurred.GrayAt(X+1, Y-1).Y) +
				int(blurred.GrayAt(X-1, Y+1).Y) + 2*int(blurred.GrayAt(X, Y+1).Y) + int(blurred.GrayAt(X+1, Y+1).Y)
			gy[y*w+x] = absInt(v)
		}
	}
	minLen := maxInt(int(float64(w)*segMinLenRatio), 10)
	on := func(x, y int) bool {
		for dy := -1; dy <= 1; dy++ {
			if ny := y + dy; ny >= 0 && ny < h && gy[ny*w+x] >= thresh {
				return true
			}
		}
		return false
	}
	var rows []lineSegment
	for y := 1; y < h-1; y++ {
		best := lineSegment{pos: y, start: 0, end: -1}
		for x := 0; x < w; {
			if !on(x, y) {
				x++
				continue
			}
			start, last := x, x
			for x < w {
				if on(x, y) {
					last = x
				} else if x-last > segGapTol {
					break
				}
				x++
			}
			if last-start > best.end-best.start {
				best = lineSegment{pos: y, start: start, end: last}
			}
		}
		if best.end-best.start >= minLen {
			rows = append(rows, lineSegment{pos: y, start: best.start + b.Min.X, end: best.end + b.Min.X})
		}
	}
	tol := maxInt(w/50, 10)
	var lines []lineSegment
	for _, r := range rows {
		if n := len(lines); n > 0 && r.pos-lines[n-1].pos <= segGapTol &&
			absInt(r.start-lines[n-1].start) < tol && absInt(r.end-lines[n-1].end) < tol {
			continue
		}
		lines = append(lines, r)
	}
	return lines
}

// peakTable が axisAlignment とビット単位で同じ値を返すこと（refineAxis が使う）。
func TestPeakTableMatchesAxisAlignment(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for trial := 0; trial < 20; trial++ {
		proj := make([]float64, 50+rng.Intn(400))
		for i := range proj {
			proj[i] = float64(rng.Intn(120))
		}
		pt := newPeakTable(proj)
		for k := 0; k < 300; k++ {
			origin := rng.Float64()*float64(len(proj)) - 30
			span := 3 + rng.Float64()*float64(len(proj))/8
			if a, b := axisAlignment(proj, origin, span), pt.alignment(origin, span); math.Float64bits(a) != math.Float64bits(b) {
				t.Fatalf("origin=%v span=%v: %v, want %v", origin, span, b, a)
			}
		}
	}
}

// 検出の答えが並列化・近道で変わらないこと（同じ画像を何度検出しても同じ、
// *image.RGBA と同じ絵の *image.NRGBA（不透明）でも同じ）。
func TestDetectBoardDeterministic(t *testing.T) {
	imgs := testutil.ImageVariants(t)
	rgba := imgs["rgba"].(*image.RGBA)
	opaque := image.NewNRGBA(rgba.Bounds())
	draw.Draw(opaque, opaque.Bounds(), rgba, rgba.Bounds().Min, draw.Src)
	first := DetectBoard(rgba)
	for i := 0; i < 5; i++ {
		for _, img := range []image.Image{rgba, opaque} {
			got := DetectBoard(img)
			if (got == nil) != (first == nil) || (got != nil && *got != *first) {
				t.Fatalf("%d 回目で答えが変わった: %v / %v", i, got, first)
			}
		}
	}
}

// lineContrastNaive は旧 `lineProber.sample`（1 画素ごとに範囲を確かめて読む）。
func lineContrastNaive(p *lineProber, horiz bool, line, t int) (float64, bool) {
	pos, pitch := p.xs[line], p.pw
	if horiz {
		pos, pitch = p.ys[line], p.ph
	}
	win := maxInt(2, int(math.Round(pitch*visScanWin)))
	k := maxInt(2, int(math.Round(pitch*visLineHalf)))
	side := maxInt(3, int(math.Round(pitch*visSideWidth)))
	at := func(d int) (int, bool) {
		q := image.Pt(pos+d, t)
		if horiz {
			q = image.Pt(t, pos+d)
		}
		if !q.In(p.g.Bounds()) {
			return 0, false
		}
		return int(p.g.GrayAt(q.X, q.Y).Y), true
	}
	brightest := func(d0, d1 int) (int, bool) {
		mx := -1
		for d := d0; d <= d1; d++ {
			if v, ok := at(d); ok && v > mx {
				mx = v
			}
		}
		return mx, mx >= 0
	}
	best, found := math.Inf(-1), false
	for d := -win; d <= win; d++ {
		v, ok := at(d)
		if !ok {
			continue
		}
		low, okL := brightest(d-k-side, d-k)
		high, okH := brightest(d+k, d+k+side)
		var bg int
		switch {
		case line == 0 && okH:
			bg = high
		case line == 9 && okL:
			bg = low
		case line != 0 && line != 9 && okL && okH:
			bg = minInt(low, high)
		default:
			continue
		}
		if c := float64(bg - v); c > best {
			best, found = c, true
		}
	}
	return best, found
}

// 罫線の線の暗さ（控え）としきい値が、1 点ずつ素直に測る旧実装と同じになること。
// 画像からはみ出す窓・控えの範囲の外の点も見る。
func TestLineContrastMatchesNaive(t *testing.T) {
	for name, img := range testutil.ImageVariants(t) {
		b := img.Bounds()
		for _, br := range []*region.BoardRegion{
			region.BoardRegionFromRect(0, 0, testutil.Cell*9, testutil.Cell*9),
			region.BoardRegionFromRect(-20, 10, testutil.Cell*9-15, testutil.Cell*9+30),
			region.BoardRegionFromRect(b.Min.X, b.Min.Y, b.Max.X, b.Max.Y),
		} {
			p := newLineProber(imaging.ConvertGray(img), br)
			var all []float64
			for line := 0; line < 10; line++ {
				for _, horiz := range []bool{true, false} {
					from, to := p.ys[0], p.ys[9]
					if horiz {
						from, to = p.xs[0], p.xs[9]
					}
					for q := from - 5; q < to+5; q++ {
						want, wok := lineContrastNaive(p, horiz, line, q)
						got, ok := p.sample(horiz, line, q)
						if ok != wok || (ok && got != want) {
							t.Fatalf("%s %v 横=%v 線%d 点%d: %v/%v, want %v/%v", name, br.Bounds, horiz, line, q, got, ok, want, wok)
						}
						if wok && q >= from && q < to {
							all = append(all, want)
						}
					}
				}
			}
			sort.Float64s(all)
			if want := math.Max(all[len(all)/2]*visLineFrac, visLineMin); p.lineThreshold() != want {
				t.Errorf("%s %v: しきい値 %v, want %v", name, br.Bounds, p.lineThreshold(), want)
			}
		}
	}
}

// 先に作った輝度を添えた画像でも、地色・見えないマス・遮られたマス・検出が同じになること
// （`Recognize` が 1 回だけ作った輝度を使い回すため）。
func TestPlanedImageSameAnswers(t *testing.T) {
	for name, img := range testutil.ImageVariants(t) {
		b := img.Bounds()
		if a, p := DetectBoard(img), DetectBoard(imaging.WithGrayPlane(img, b)); (a == nil) != (p == nil) || (a != nil && *a != *p) {
			t.Errorf("%s: 検出が変わる %v / %v", name, a, p)
		}
		for _, br := range []*region.BoardRegion{
			region.BoardRegionFromRect(0, 0, testutil.Cell*9, testutil.Cell*9),
			region.BoardRegionFromRect(-20, 10, testutil.Cell*9-15, testutil.Cell*9+30),
		} {
			bc := region.BoardColor(img, br)
			for _, area := range []image.Rectangle{b, region.AroundBoard(img, br), br.Bounds} {
				p := imaging.WithGrayPlane(img, area)
				if got := region.BoardColor(p, br); got != bc {
					t.Errorf("%s %v: 地色 %d, want %d", name, br.Bounds, got, bc)
				}
				if HiddenCellsWith(p, br, bc) != HiddenCellsWith(img, br, bc) {
					t.Errorf("%s %v: 見えないマスが変わる", name, br.Bounds)
				}
				if occludedCells(p, br, bc) != occludedCells(img, br, bc) {
					t.Errorf("%s %v: 遮られたマスが変わる", name, br.Bounds)
				}
			}
		}
	}
}

// pickWithSpacingNaive は旧 `pickWithSpacing`（期待位置ごとに全部のピークを見て最も近いものを探す）。
func pickWithSpacingNaive(peaks []int, signal []int, count int, targetSpacing float64, maxSpacing float64) ([]int, float64) {
	n := len(peaks)
	minFound := max(count*6/10, 5)
	if n < minFound {
		return nil, 0
	}
	bestScore, bestSpacing, bestOrigin := 0.0, 0.0, 0.0
	bestSlots := make([]int, count)
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			diff := float64(peaks[j] - peaks[i])
			for gap := 1; gap <= count-1; gap++ {
				spacing := diff / float64(gap)
				if spacing < 10 || maxSpacing > 0 && spacing > maxSpacing {
					continue
				}
				if targetSpacing > 0 {
					if ratio := spacing / targetSpacing; ratio < 0.7 || ratio > 1.4 {
						continue
					}
				}
				tolerance := spacing * 0.3
				origin := float64(peaks[i])
				found, score := 0, 0.0
				slots := make([]int, count)
				for k := 0; k < count; k++ {
					expected := origin + float64(k)*spacing
					bestDist, bestIdx := tolerance, -1
					for idx, p := range peaks {
						if d := math.Abs(float64(p) - expected); d < bestDist {
							bestDist, bestIdx = d, idx
						}
					}
					if bestIdx >= 0 {
						slots[k] = peaks[bestIdx]
						found++
						score += float64(signal[peaks[bestIdx]]) * (1 - pickTaper*bestDist/tolerance)
					} else {
						slots[k] = -1
					}
				}
				if found >= minFound && score > bestScore {
					bestScore, bestSpacing, bestOrigin = score, spacing, origin
					copy(bestSlots, slots)
				}
			}
		}
	}
	if bestSpacing == 0 {
		return nil, 0
	}
	result := make([]int, count)
	for k := range result {
		if result[k] = bestSlots[k]; result[k] < 0 {
			result[k] = int(bestOrigin + float64(k)*bestSpacing)
		}
	}
	return result, bestSpacing
}

// ピークを表で引いても、選ぶ並びも間隔も全部見て探す版と 1 つも変わらないこと。
// 平らな投影（同じ値が並んで全部ピークになる）と、間隔の揃った格子の両方で見る
func TestPickWithSpacingMatchesNaive(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	picked := 0
	for trial := range 150 {
		signal := make([]int, 60+rng.Intn(240))
		switch trial % 3 {
		case 0: // でたらめ
			for i := range signal {
				signal[i] = rng.Intn(1000)
			}
		case 1: // 段ごとに平ら（色の縞）
			v := 0
			for i := range signal {
				if i%(10+trial%17) == 0 {
					v = rng.Intn(4) * 100
				}
				signal[i] = v
			}
		case 2: // 格子 + 雑音
			for i := range signal {
				signal[i] = rng.Intn(200)
				if i%(11+trial%15) < 2 {
					signal[i] += 800
				}
			}
		}
		peaks := findPeaks(signal, 1+rng.Intn(4))
		if len(peaks) > 90 {
			peaks = peaks[:90] // 旧実装は 3 乗で重い
		}
		for _, c := range []struct {
			count  int
			target float64
		}{{10, 0}, {8, 0}, {10, 15}} {
			limit := float64(len(signal)) / 9
			got, gs := pickWithSpacing(peaks, signal, c.count, c.target, limit)
			want, ws := pickWithSpacingNaive(peaks, signal, c.count, c.target, limit)
			if gs != ws || !reflect.DeepEqual(got, want) {
				t.Fatalf("%d 回目 %+v: %v (%v)、旧実装は %v (%v)", trial, c, got, gs, want, ws)
			}
			if got != nil {
				picked++
			}
		}
	}
	if picked < 110 {
		t.Errorf("並びが選ばれたのは %d 回だけで、比べられていない", picked)
	}
}

// 色の縞だけの画像（投影が平らで、数百の画素がすべてピークになる）で止まったようにならないこと。
// ピークを全部見て探していた頃は、この 2 枚に 48 秒かかっていた
func TestDetectBoardFlatStripes(t *testing.T) {
	for _, vertical := range []bool{false, true} {
		img := image.NewRGBA(image.Rect(0, 0, 832, 832))
		for y := range 832 {
			for x := range 832 {
				k := y / 89
				if vertical {
					k = x / 89
				}
				img.SetRGBA(x, y, color.RGBA{uint8(40 + k*53%200), uint8(60 + k*97%180), uint8(30 + k*31%210), 255})
			}
		}
		start := time.Now()
		br := DetectBoard(img)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("vertical=%v: %v かかった", vertical, d)
		}
		if br != nil && ValidateBoard(img, br) >= MinBoardConfidence {
			t.Errorf("vertical=%v: 縞を盤とみなした（%v）", vertical, br.Bounds)
		}
	}
}
