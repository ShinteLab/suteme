package detect

import (
	"image"
	"image/draw"
	"math"

	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/region"
)

// 「このマスは見えない」の判定。
//
// 中継では、指している手や解説者の頭が盤に被った 1 枚が撮れる。認識はどのマスも
// 「空き・先手・後手」のどれかに決めるので、**手や頭は空きか、どちらかの駒に化ける**
// （手で隠れた飛車が空き、指先が先手の金、髪が後手の歩）。呼び出し側（ikkyoku）は
// それをそのまま手の根拠にしてしまうので、**被っているマスに印を付けて返す**。
//
// **色では見分けられない**（髪は黒いが、禿頭や手は肌色で盤の地色に近い）。
// 手掛かりは**罫線が見えているか**で、それも**罫線の交点の近く**で測る:
//
//   - 駒はマスの中央に置かれる。**ゲーム画面や木の盤では駒がマスより大きく、
//     辺の中ほどの罫線は駒が覆う**ので、「マスの四辺の罫線」では駒と手を見分けられない
//     （実測: 保存済み 206 局面で、隠れていないのに四辺の最小が 0.05 未満のマスが 841）
//   - 交点は 4 つのマスの角が集まる所で、**駒から最も遠い**。駒が交点まで覆うのは
//     まれだが、手や頭は交点ごと覆う
//
// 交点から伸びる 4 本の腕（`armFrom`〜`armTo`）で、罫線が見えている点の割合を測り、
// **どの腕もろくに見えていなければその交点は隠れている**。マスは 4 隅のどれかの交点が
// 隠れていれば「見えない」。

const (
	// visScanWin は罫線の中心を探す範囲（マス間隔に対する割合。推定位置の ±）。
	// マス割りは外枠を 9 等分したものなので、実際の罫線とは数px ずれる。
	visScanWin = 0.06
	// visLineHalf は罫線の半幅（同上）。その外側を罫線の両脇として測る。
	visLineHalf = 0.025
	// visSideWidth は罫線の両脇を測る幅（同上）。
	visSideWidth = 0.08
	// armFrom / armTo は交点から腕を測る範囲（同上）。交点のすぐ近くは
	// 直交する罫線が乗るので測らない。
	armFrom = 0.08
	armTo   = 0.30
	// visLineFrac は「罫線が見えている」とみなすコントラスト
	// （その盤の罫線のコントラストの中央値に対する割合）。
	visLineFrac = 0.4
	// visLineMin はその下限（輝度の差）。
	visLineMin = 4
	// armSeenMin は腕が「見えている」とみなす割合。交点の腕がどれもこれ未満なら隠れている。
	armSeenMin = 0.5
	// frameArmSeenMin は外枠の上の交点に使う割合。外枠の外は盤の外なので
	// 内側だけと比べることになり、測りにくい（盤が画像の端で切れている・外が暗い）。
	frameArmSeenMin = 0.3
	// solidDarkFrac は「太い暗い塊」とみなす輝度（盤の地色に対する割合）。
	solidDarkFrac = 0.5
	// solidRadius は塊の太さの篩（マス間隔に対する割合。この半径の正方形が
	// 丸ごと暗い画素だけを残す）。
	solidRadius = 0.08
)

// lineProber は罫線のコントラストを点ごとに測る道具。
type lineProber struct {
	g      *image.Gray
	xs, ys [10]int          // 縦線の x / 横線の y
	pw, ph float64          // マスの幅 / 高さ
	solid  *image.Gray      // 太い暗い塊（髪など）。0 以外 = 塊の中
	lines  [20]lineContrast // 罫線ごとの線の暗さ（`lineIndex`）
}

func newLineProber(g *image.Gray, br *region.BoardRegion) *lineProber {
	p := &lineProber{g: g}
	for i := 0; i < 9; i++ {
		p.xs[i] = br.Cells[0][i].Min.X
		p.ys[i] = br.Cells[i][0].Min.Y
	}
	p.xs[9] = br.Cells[0][8].Max.X
	p.ys[9] = br.Cells[8][0].Max.Y
	p.pw = float64(p.xs[9]-p.xs[0]) / 9
	p.ph = float64(p.ys[9]-p.ys[0]) / 9
	p.measureLines()
	return p
}

// lineContrast は罫線 1 本の、線に沿った点ごとの「線の暗さ」（`measure`）の控え。
// しきい値を決めるとき（`lineThreshold`）に全部の点を測るので、腕を測るとき（`armSeen`）は
// 測り直さずにここから引く。
type lineContrast struct {
	from int     // 先頭の点の座標
	c    []int16 // 線の暗さ（測れない点は contrastNone）
}

// contrastNone は測れなかった点の印（線の暗さは -255..255 なので重ならない）
const contrastNone = math.MinInt16

// lineIndex は控えの番号（0..9 が横線、10..19 が縦線）
func lineIndex(horiz bool, line int) int {
	if horiz {
		return line
	}
	return 10 + line
}

// measureLines は 20 本の罫線の全部の点を測って控える。線どうしは独立なので並列に測る。
func (p *lineProber) measureLines() {
	imaging.ParallelFor(len(p.lines), func(i int) {
		horiz, line := i < 10, i%10
		from, to := p.ys[0], p.ys[9]
		if horiz {
			from, to = p.xs[0], p.xs[9]
		}
		lc := lineContrast{from: from, c: make([]int16, maxInt(to-from, 0))}
		w := p.probe(horiz)
		buf := make([]int, 2*w.reach()+1)
		for k := range lc.c {
			lc.c[k] = p.measure(horiz, line, from+k, w, buf)
		}
		p.lines[i] = lc
	})
}

// sample は罫線 line の、線に沿った座標 t における「線の暗さ」を控えから返す。
func (p *lineProber) sample(horiz bool, line, t int) (float64, bool) {
	c := int16(contrastNone)
	lc := &p.lines[lineIndex(horiz, line)]
	if k := t - lc.from; k >= 0 && k < len(lc.c) {
		c = lc.c[k]
	} else {
		w := p.probe(horiz)
		c = p.measure(horiz, line, t, w, make([]int, 2*w.reach()+1))
	}
	return float64(c), c != contrastNone
}

// probeWidth は線の暗さを測る幅（px）
type probeWidth struct {
	win  int // 線の中心を探す範囲（±）
	half int // 線の半幅
	side int // 両脇を測る幅
}

// reach は推定位置からいちばん遠くまで読む距離
func (w probeWidth) reach() int { return w.win + w.half + w.side }

func (p *lineProber) probe(horiz bool) probeWidth {
	pitch := p.pw
	if horiz {
		pitch = p.ph
	}
	return probeWidth{
		win:  maxInt(2, int(math.Round(pitch*visScanWin))),
		half: maxInt(2, int(math.Round(pitch*visLineHalf))),
		side: maxInt(3, int(math.Round(pitch*visSideWidth))),
	}
}

// measure は罫線 line（横線なら horiz=true で ys[line]、縦線なら xs[line]）の、
// 線に沿った座標 t における「線の暗さ」（両脇の明るさ − 線の明るさ）を測る。
// 測れなければ contrastNone。buf は長さ 2*w.reach()+1 の作業用。
//
// **線の中心を ±visScanWin の中で走査し、その中心から見た両脇で比べる。**
// 推定位置から固定の範囲で「最も暗い値」と「その外側」を比べると、
// 線のすぐ脇にある駒の輪郭を線と取り違え、外側の明るさも輪郭に引っ張られて、
// 見えている罫線を「見えない」と読む。
//
// **両脇は平均ではなく最も明るい値を取る**（同じ理由。脇の輪郭や木目で暗く引っ張られない）。
// **外枠は盤の内側だけと比べる**（外は盤の外で、何があるか分からない）。
//
// 線を横切る画素を先に buf へ写してから比べる（1 画素ごとに範囲の確認と添字の計算を
// すると、認識 1 枚の 3 分の 1 をここで使っていた）。答えは素直に読む版と同じ
// （`TestLineContrastMatchesNaive`）。
func (p *lineProber) measure(horiz bool, line, t int, w probeWidth, buf []int) int16 {
	b := p.g.Rect
	// q は線を横切る向きの座標。画素は Pix[base+(q-lo)*step]
	pos, lo, hi, base, step := p.xs[line], b.Min.X, b.Max.X, (t-b.Min.Y)*p.g.Stride, 1
	in := t >= b.Min.Y && t < b.Max.Y
	if horiz {
		pos, lo, hi, base, step = p.ys[line], b.Min.Y, b.Max.Y, t-b.Min.X, p.g.Stride
		in = t >= b.Min.X && t < b.Max.X
	}
	if !in {
		return contrastNone
	}
	m := w.reach()
	for i := range buf {
		buf[i] = -1 // 画像の外
		if q := pos - m + i; q >= lo && q < hi {
			buf[i] = int(p.g.Pix[base+(q-lo)*step])
		}
	}
	// 推定位置から d0..d1 の最も明るい値（全部が画像の外なら -1）
	brightest := func(d0, d1 int) int {
		mx := -1
		for _, v := range buf[m+d0 : m+d1+1] {
			mx = max(mx, v)
		}
		return mx
	}
	best := contrastNone
	for d := -w.win; d <= w.win; d++ {
		v := buf[m+d]
		if v < 0 {
			continue
		}
		var bg int
		switch line {
		case 0:
			bg = brightest(d+w.half, d+w.half+w.side)
		case 9:
			bg = brightest(d-w.half-w.side, d-w.half)
		default:
			bg = min(brightest(d-w.half-w.side, d-w.half), brightest(d+w.half, d+w.half+w.side))
		}
		if bg >= 0 {
			best = max(best, bg-v)
		}
	}
	return int16(best)
}

// lineThreshold は盤全体の罫線のコントラストの中央値から「見えている」のしきい値を決める。
// 同じ画像の中での比なので、解像度・ボケ・盤の配色に依らない。
// 中央値は度数で取る（小さい順に並べて len/2 番目と同じ）。
func (p *lineProber) lineThreshold() float64 {
	var hist [2*255 + 1]int
	n := 0
	for i := range p.lines {
		for _, c := range p.lines[i].c {
			if c != contrastNone {
				hist[int(c)+255]++
				n++
			}
		}
	}
	if n == 0 {
		return visLineMin
	}
	acc := 0
	for i, k := range hist {
		if acc += k; acc > n/2 {
			return math.Max(float64(i-255)*visLineFrac, visLineMin)
		}
	}
	return visLineMin
}

// buildSolidDark は「盤の地色よりずっと暗い画素」を太さで篩い、太い塊だけを残す。
//
// **髪のような暗い塊が外枠に被ると、塊の縁が罫線に見える**（盤の内側と比べると
// 暗いので）。駒の字・罫線は細いので篩で消え、髪や袖は残る。塊の上の点は
// 罫線が見えていないものとして数える。
func (p *lineProber) buildSolidDark(level uint8, r int) {
	g := p.g
	b := g.Bounds()
	w, h := b.Dx(), b.Dy()
	ii := make([]int32, (w+1)*(h+1)) // 暗い画素の数の積分画像
	for y := 0; y < h; y++ {
		var row int32
		for x := 0; x < w; x++ {
			if g.Pix[y*g.Stride+x] < level {
				row++
			}
			ii[(y+1)*(w+1)+x+1] = ii[y*(w+1)+x+1] + row
		}
	}
	out := image.NewGray(b)
	area := int32((2*r + 1) * (2*r + 1))
	for y := r; y < h-r; y++ {
		for x := r; x < w-r; x++ {
			x0, y0, x1, y1 := x-r, y-r, x+r+1, y+r+1
			if ii[y1*(w+1)+x1]-ii[y0*(w+1)+x1]-ii[y1*(w+1)+x0]+ii[y0*(w+1)+x0] == area {
				out.Pix[y*out.Stride+x] = 1
			}
		}
	}
	p.solid = out
}

func (p *lineProber) solidAt(x, y int) bool {
	if p.solid == nil {
		return false
	}
	b := p.solid.Bounds()
	if !(image.Point{x, y}.In(b)) {
		return false
	}
	return p.solid.Pix[(y-b.Min.Y)*p.solid.Stride+(x-b.Min.X)] != 0
}

// armSeen は罫線 line の t0..t1 の区間で、罫線が見えている点の割合を返す（測れなければ -1）。
func (p *lineProber) armSeen(horiz bool, line, t0, t1 int, th float64) float64 {
	if t0 > t1 {
		t0, t1 = t1, t0
	}
	n, seen := 0, 0
	for t := t0; t <= t1; t++ {
		c, ok := p.sample(horiz, line, t)
		if !ok {
			continue
		}
		n++
		x, y := p.xs[line], t
		if horiz {
			x, y = t, p.ys[line]
		}
		if c >= th && !p.solidAt(x, y) {
			seen++
		}
	}
	if n == 0 {
		return -1
	}
	return float64(seen) / float64(n)
}

// intersectionArms は交点 (i=縦線, j=横線) から伸びる腕（左・右・上・下）それぞれで
// 罫線が見えている割合を返す。盤の外へ出る腕と測れない腕は -1。
func (p *lineProber) intersectionArms(i, j int, th float64) [4]float64 {
	out := [4]float64{-1, -1, -1, -1}
	x, y := p.xs[i], p.ys[j]
	ax0, ax1 := int(math.Round(p.pw*armFrom)), int(math.Round(p.pw*armTo))
	ay0, ay1 := int(math.Round(p.ph*armFrom)), int(math.Round(p.ph*armTo))
	if i > 0 {
		out[0] = p.armSeen(true, j, x-ax1, x-ax0, th)
	}
	if i < 9 {
		out[1] = p.armSeen(true, j, x+ax0, x+ax1, th)
	}
	if j > 0 {
		out[2] = p.armSeen(false, i, y-ay1, y-ay0, th)
	}
	if j < 9 {
		out[3] = p.armSeen(false, i, y+ay0, y+ay1, th)
	}
	return out
}

// intersectionSeen は 10x10 の交点それぞれについて、最もよく見えている腕の割合を返す
// （添字は [横線][縦線]。腕が 1 本も測れなければ -1）。
func intersectionSeen(img image.Image, br *region.BoardRegion, boardColor uint8) [10][10]float64 {
	// 盤の外枠から 1 マス外までを灰色にする（画像全体は要らない）
	rect := region.AroundBoard(img, br)
	g, ok := imaging.ExactGray(img, rect)
	if !ok {
		g = image.NewGray(rect)
		draw.Draw(g, rect, img, rect.Min, draw.Src)
	}

	p := newLineProber(g, br)
	th := p.lineThreshold()
	p.buildSolidDark(uint8(float64(boardColor)*solidDarkFrac),
		maxInt(2, int(math.Round(math.Min(p.pw, p.ph)*solidRadius))))
	var out [10][10]float64
	for j := 0; j < 10; j++ {
		for i := 0; i < 10; i++ {
			best := -1.0
			for _, v := range p.intersectionArms(i, j, th) {
				best = math.Max(best, v)
			}
			out[j][i] = best
		}
	}
	return out
}

// HiddenCellsWith は 81マスそれぞれが「見えない」（4 隅のどれかの交点が隠れている）かを返す。
func HiddenCellsWith(img image.Image, br *region.BoardRegion, boardColor uint8) [9][9]bool {
	seen := intersectionSeen(img, br, boardColor)
	var hid [10][10]bool
	for j := 0; j < 10; j++ {
		for i := 0; i < 10; i++ {
			min := armSeenMin
			if i == 0 || i == 9 || j == 0 || j == 9 {
				min = frameArmSeenMin
			}
			// 腕が 1 本も測れない交点（画像の外）は隠れているとはみなさない
			hid[j][i] = seen[j][i] >= 0 && seen[j][i] < min
		}
	}
	var out [9][9]bool
	for r := 0; r < 9; r++ {
		for c := 0; c < 9; c++ {
			out[r][c] = hid[r][c] || hid[r][c+1] || hid[r+1][c] || hid[r+1][c+1]
		}
	}
	return out
}

// HiddenCells は 81マスそれぞれが「見えない」（手や頭などが被っている）かを返す。
// 添字は [段][筋の左から]（[0][0] が 9一）。`Recognize` の `Debug.Cells[].Hidden` と同じもの。
func HiddenCells(img image.Image, br *region.BoardRegion) [9][9]bool {
	return HiddenCellsWith(img, br, region.BoardColor(img, br))
}

// occludedCells は「罫線はあるのに、途中を何かが覆っている」マスを返す。
//
// HiddenCellsWith との違いは**罫線そのものがあるか**を見ること。窓が盤からずれて
// 盤の外を含むと、その辺の罫線は丸ごと見えない（隠れているのではなく無い）。
// 線ごとに、測れる交点の半分以上で見えていれば「その線はある」とみなし、
// ある線どうしの交点が隠れているときだけ遮られているとする。
func occludedCells(img image.Image, br *region.BoardRegion, boardColor uint8) [9][9]bool {
	seen := intersectionSeen(img, br, boardColor)
	var hid, ok [10][10]bool // ok = 測れて見えている
	for j := 0; j < 10; j++ {
		for i := 0; i < 10; i++ {
			min := armSeenMin
			if i == 0 || i == 9 || j == 0 || j == 9 {
				min = frameArmSeenMin
			}
			hid[j][i] = seen[j][i] >= 0 && seen[j][i] < min
			ok[j][i] = seen[j][i] >= min
		}
	}
	exists := func(n, seenN int) bool { return n > 0 && seenN*2 >= n }
	var hx, vx [10]bool
	for k := 0; k < 10; k++ {
		hn, hs, vn, vs := 0, 0, 0, 0
		for m := 0; m < 10; m++ {
			if hid[k][m] || ok[k][m] {
				hn++
			}
			if ok[k][m] {
				hs++
			}
			if hid[m][k] || ok[m][k] {
				vn++
			}
			if ok[m][k] {
				vs++
			}
		}
		hx[k], vx[k] = exists(hn, hs), exists(vn, vs)
	}
	occ := func(i, j int) bool { return hid[j][i] && hx[j] && vx[i] }
	var out [9][9]bool
	for r := 0; r < 9; r++ {
		for c := 0; c < 9; c++ {
			out[r][c] = occ(c, r) || occ(c+1, r) || occ(c, r+1) || occ(c+1, r+1)
		}
	}
	return out
}
