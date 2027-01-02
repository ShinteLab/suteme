package training

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/ShinteLab/core/sfen"
	"github.com/ShinteLab/suteme"
	"github.com/ShinteLab/suteme/internal/classify"
	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/recognize"
	"github.com/ShinteLab/suteme/internal/region"
)

// secondCell は駒と読んだマス 1 つと、駒種を近い順に並べたもの。
type secondCell struct {
	row, col int
	conf     float64
	down     bool
	order    []int // 駒種（近い順。order[0] は読んだ駒種）
}

// label は n 番目の候補にしたときのラベル（boardGrid と同じ書き方）。
func (c *secondCell) label(n int) string {
	l := recognize.ClassToLabel(c.order[n])
	if c.down {
		return "-" + l
	}
	return l
}

// TestSecondChoice は「2 番目に近い駒種」が読み違いを直す材料になるかを測る。
// 合否を見るのは、ここで並べた 1 番目が本番の読みと一致することだけ。
//
//   - 駒種違いのマスで、正解が何番目の候補か
//   - 駒の数の違反（上限超え・同じ側に玉 2 枚・二歩）があるとき、関わるマスのうち
//     確信度が最も低いものを 2 番目の候補に替える修復で、直るマスと壊すマス
//
// 測り方:
//
//	$env:SUTEME_SLOW=1; go test -run TestSecondChoice -timeout 3h -v ./training
func TestSecondChoice(t *testing.T) {
	requireSlow(t)
	bs := loadMeasureBoards(t)

	type board struct {
		want, got *[9][9]string
		cells     []*secondCell
	}
	read := func(b *measureBoard, train []recognize.TrainingSample, kn *recognize.KNN) *board {
		s := b.tg.snap
		got, dbg, err := recognizeGrid(b.tg.img, kn, suteme.WithRect(s.Min.X, s.Min.Y, s.Max.X, s.Max.Y))
		if err != nil {
			t.Errorf("%s を読めない: %v", b.id, err)
			return nil
		}
		res := &board{want: b.tg.want, got: got}
		br := region.BoardRegionFromRect(s.Min.X, s.Min.Y, s.Max.X, s.Max.Y)
		for _, c := range dbg.Cells {
			if c.Piece == "" {
				continue
			}
			sc := &secondCell{row: c.Row, col: c.Col, conf: c.Confidence, down: c.Category == classify.CellPieceDown}
			cell := br.ExtractCell(b.tg.img, c.Row, c.Col)
			if sc.down {
				cell = imaging.Rotate180(cell)
			}
			d := classDistances(recognize.CellToInput(cell), train)
			for k := range recognize.ClassEmpty {
				if d[k] != math.MaxInt32 {
					sc.order = append(sc.order, k)
				}
			}
			sort.SliceStable(sc.order, func(i, j int) bool { return d[sc.order[i]] < d[sc.order[j]] })
			if d[sc.order[0]] != d[c.Class] {
				t.Errorf("%s %d%d: 並べた 1 番目 %s が読み %s と違う", b.id, 9-c.Col, c.Row+1, recognize.ClassToLabel(sc.order[0]), c.Piece)
			}
			res.cells = append(res.cells, sc)
		}
		return res
	}

	byGroup := map[int][]int{}
	for i, b := range bs {
		byGroup[b.group] = append(byGroup[b.group], i)
	}
	var tasks [2][][]int // 一緒に学習から外す局面
	for i := range bs {
		tasks[0] = append(tasks[0], []int{i})
	}
	for _, g := range byGroup {
		tasks[1] = append(tasks[1], g)
	}

	for mode, name := range []string{"局面LOO", "見た目LOO"} {
		res := make([]*board, len(bs))
		parallelIndex(len(tasks[mode]), evalWorkers(), func(k int) {
			out := map[int]bool{}
			for _, i := range tasks[mode][k] {
				out[i] = true
			}
			var groups [][]recognize.TrainingSample
			for i, b := range bs {
				if !out[i] {
					groups = append(groups, b.samples)
				}
			}
			train := MergeSamples(groups...)
			kn := recognize.NewKNN(train)
			var wg sync.WaitGroup
			sem := make(chan struct{}, 4)
			for i := range out {
				wg.Add(1)
				sem <- struct{}{}
				go func() {
					defer wg.Done()
					res[i] = read(bs[i], train, kn)
					<-sem
				}()
			}
			wg.Wait()
		})

		var total EvalMetrics
		ranks := map[string]map[int]int{"成駒": {}, "成っていない駒": {}}
		pairs := map[string]int{}
		var miss, second, low, lowSecond int
		var boards, wrong [2]int // 違反の無い局面 / ある局面
		for _, r := range res {
			if r == nil {
				continue
			}
			m := gradeBoard(r.want, r.got)
			total.add(m)
			v := 0
			if len(countSuspects(r.got)) > 0 {
				v = 1
			}
			boards[v]++
			wrong[v] += m.Cells - m.OK
			for _, c := range r.cells {
				w, g := r.want[c.row][c.col], r.got[c.row][c.col]
				if w == g || w == recognize.EmptyLabel || strings.HasPrefix(w, "-") != strings.HasPrefix(g, "-") {
					continue // 2 番目の候補では直らない（空→駒・向き）
				}
				kind := "成っていない駒"
				if strings.Contains(w, "+") {
					kind = "成駒"
				}
				miss++
				rank := 0
				for n := range c.order {
					if c.label(n) == w {
						rank = n + 1
					}
				}
				ranks[kind][rank]++
				if c.conf < 0.6 {
					low++
				}
				if rank == 2 {
					second++
					pairs[strings.TrimPrefix(w, "-")+"→"+strings.TrimPrefix(g, "-")]++
					if c.conf < 0.6 {
						lowSecond++
					}
				}
			}
		}
		t.Logf("=== %s: %s ===", name, metricsLine(total))
		t.Logf("駒種違い %d のうち 2 番目の候補が正解 %d（%s）。確信度 0.6 未満では %d のうち %d（%s）",
			miss, second, percent(second, miss), low, lowSecond, percent(lowSecond, low))
		for _, kind := range []string{"成駒", "成っていない駒"} {
			t.Logf("%s: 正解が何番目か（0 は学習データに無い） %v", kind, ranks[kind])
		}
		t.Logf("2 番目が正解だった組（正解→読み） %v", pairs)
		t.Logf("違反の無い %d 局面に誤り %d マス / 違反のある %d 局面に誤り %d マス", boards[0], wrong[0], boards[1], wrong[1])

		for _, maxConf := range []float64{math.Inf(1), 0.6} {
			var fixed, broken, still int
			where := map[string]int{} // 直した・壊したマスがどの束にあるか
			for i, r := range res {
				if r == nil {
					continue
				}
				g := *r.got
				done := map[*secondCell]bool{}
				for {
					c := weakest(r.cells, countSuspects(&g), done, maxConf)
					if c == nil {
						break
					}
					done[c] = true
					before := g[c.row][c.col]
					g[c.row][c.col] = c.label(1)
					switch w := r.want[c.row][c.col]; {
					case before == w:
						broken++
						where[fmt.Sprintf("束 %d 壊す", bs[i].group)]++
					case g[c.row][c.col] == w:
						fixed++
						where[fmt.Sprintf("束 %d 直る", bs[i].group)]++
					default:
						still++
					}
				}
			}
			t.Logf("修復（確信度 %v 未満）: 直る %d・壊す %d・誤りのまま %d %v", maxConf, fixed, broken, still, where)
		}
	}
}

// classDistances は駒種ごとの最近傍の 2 乗距離（相手がいなければ MaxInt32）。
func classDistances(input []uint8, samples []recognize.TrainingSample) [recognize.NumClasses]int32 {
	var best [recognize.NumClasses]int32
	for i := range best {
		best[i] = math.MaxInt32
	}
	for _, s := range samples {
		if s.Label == recognize.ClassEmpty || len(s.Input) != len(input) {
			continue
		}
		limit := best[s.Label]
		var d int32
		for i := 0; i < len(input) && d < limit; i += 64 {
			for j := i; j < min(i+64, len(input)); j++ {
				v := int32(input[j]) - int32(s.Input[j])
				d += v * v
			}
		}
		best[s.Label] = min(limit, d)
	}
	return best
}

// countSuspects は駒の数の違反（上限超え・同じ側に玉 2 枚・二歩）ごとに、関わるマスを返す。
func countSuspects(g *[9][9]string) [][][2]int {
	groups := map[string][][2]int{}
	limit := map[string]int{}
	for r := range 9 {
		for c := range 9 {
			l := g[r][c]
			if l == recognize.EmptyLabel {
				continue
			}
			side := l[:len(l)-len(strings.TrimPrefix(l, "-"))]
			kind := strings.TrimPrefix(l, "-")
			base := strings.TrimPrefix(kind, "+")
			add := func(key string, n int) {
				groups[key] = append(groups[key], [2]int{r, c})
				limit[key] = n
			}
			code, _ := sfen.ParsePieceLetter(base[0])
			add(base, sfen.PieceLimit(code))
			if kind == "K" {
				add(side+"K:side", 1)
			}
			if kind == "P" {
				add(fmt.Sprintf("%sP:%d", side, c), 1)
			}
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		if len(groups[k]) > limit[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([][][2]int, len(keys))
	for i, k := range keys {
		out[i] = groups[k]
	}
	return out
}

// weakest は違反に関わるマスのうち、まだ替えていない確信度の最も低いものを返す。
func weakest(cells []*secondCell, suspects [][][2]int, done map[*secondCell]bool, maxConf float64) *secondCell {
	in := map[[2]int]bool{}
	for _, s := range suspects {
		for _, p := range s {
			in[p] = true
		}
	}
	var best *secondCell
	for _, c := range cells {
		if in[[2]int{c.row, c.col}] && !done[c] && c.conf < maxConf && len(c.order) > 1 && (best == nil || c.conf < best.conf) {
			best = c
		}
	}
	return best
}
