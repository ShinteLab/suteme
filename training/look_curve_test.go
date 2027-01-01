package training

import (
	"math/rand"
	"sort"
	"sync"
	"testing"
)

// TestLookCurve は「見た目を何種類集めれば、初めて見る盤を読めるか」を測る
// （集めるのをいつ止めるか。`_docs/look-holdout.md`「止めどきの測定」）。合否判定なし。
//
//	$env:SUTEME_SLOW=1; go test -run TestLookCurve -timeout 3h -v ./training
//
// 対象の盤の束は学習から丸ごと外し、残りから見た目を 1・2・4…種類と増やして読む。
// 並べ替えた順の先頭から取るので、種類の多い条件は少ない条件を含む（差がくじ運に埋もれにくい）。
//
//	1 枚ずつ … 1 種類から 1 局面だけ（種類の数だけの効き）
//	全部     … その種類の局面を全部（手元の集まり方のままの効き）
//
// 大きい束が合計を占めるので、束ごとの成績の平均も出す。誤りの数は全回の合計。
func TestLookCurve(t *testing.T) {
	requireSlow(t)
	bs := loadMeasureBoards(t)
	const reps = 5
	const everything = 1 << 30 // 残りの全種類

	byGroup := map[int][]*measureBoard{}
	for _, b := range bs {
		byGroup[b.group] = append(byGroup[b.group], b)
	}
	// 段階は、**どの束を外しても用意できる種類の数まで**にする。大きい束を外すと残りの
	// 種類が少ないので、用意できた束だけで測ると段階ごとに読む盤が変わり、比べられない
	left := map[int]int{}
	fewest := len(bs)
	for g := range byGroup {
		var rest []*measureBoard
		for _, b := range bs {
			if b.group != g {
				rest = append(rest, b)
			}
		}
		left[g] = countBy(rest, func(b *measureBoard) int { return b.unit })
		fewest = min(fewest, left[g])
	}
	var sizes []int
	for n := 1; n < fewest; n *= 2 {
		sizes = append(sizes, n)
	}
	sizes = append(sizes, everything)

	type key struct {
		size  int
		whole bool
	}
	type stat struct {
		total         EvalMetrics
		rep           [reps]EvalMetrics
		group         map[int]*EvalMetrics
		looks, boards int // 学習に使った数の合計（runs で割る）
		runs          int
	}
	stats := map[key]*stat{}
	var mu sync.Mutex

	type task struct{ group, rep int }
	var tasks []task
	for g := range byGroup {
		for r := range reps {
			tasks = append(tasks, task{g, r})
		}
	}
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].group != tasks[j].group {
			return tasks[i].group < tasks[j].group
		}
		return tasks[i].rep < tasks[j].rep
	})
	parallelIndex(len(tasks), evalWorkers(), func(i int) {
		tk := tasks[i]
		rnd := rand.New(rand.NewSource(int64(tk.group*1000 + tk.rep)))
		byUnit := map[int][]*measureBoard{}
		var units []int
		for _, b := range bs {
			if b.group == tk.group {
				continue
			}
			if byUnit[b.unit] == nil {
				units = append(units, b.unit)
			}
			byUnit[b.unit] = append(byUnit[b.unit], b)
		}
		rnd.Shuffle(len(units), func(i, j int) { units[i], units[j] = units[j], units[i] })
		one := map[int]*measureBoard{}
		for _, u := range units {
			one[u] = byUnit[u][rnd.Intn(len(byUnit[u]))]
		}
		for _, size := range sizes {
			n := size
			if size == everything {
				n = len(units)
			}
			for _, whole := range []bool{false, true} {
				var train []*measureBoard
				for _, u := range units[:n] {
					if whole {
						train = append(train, byUnit[u]...)
					} else {
						train = append(train, one[u])
					}
				}
				kn := knnOf(train)
				var m EvalMetrics
				for _, b := range byGroup[tk.group] {
					m.add(b.read(kn))
				}
				mu.Lock()
				s := stats[key{size, whole}]
				if s == nil {
					s = &stat{group: map[int]*EvalMetrics{}}
					stats[key{size, whole}] = s
				}
				s.total.add(m)
				s.rep[tk.rep].add(m)
				if s.group[tk.group] == nil {
					s.group[tk.group] = &EvalMetrics{}
				}
				s.group[tk.group].add(m)
				s.looks += n
				s.boards += len(train)
				s.runs++
				mu.Unlock()
			}
		}
	})

	for _, whole := range []bool{false, true} {
		name := map[bool]string{false: "1 枚ずつ", true: "全部"}[whole]
		t.Logf("=== 初めて見る盤（学習に足すのは種類ごとに%s。%d 回の合計）===", name, reps)
		for _, size := range sizes {
			s := stats[key{size, whole}]
			lo, hi := 1.0, 0.0
			for _, m := range s.rep {
				v := float64(m.PieceOK) / float64(m.PieceCells)
				lo, hi = min(lo, v), max(hi, v)
			}
			var cells, pieces float64
			for _, m := range s.group {
				cells += float64(m.OK) / float64(m.Cells)
				pieces += float64(m.PieceOK) / float64(m.PieceCells)
			}
			n := float64(len(s.group))
			t.Logf("%5.1f 種類 %5.1f 局面: %s  駒種の幅 %.1f〜%.1f%%  束の平均 全マス %.1f%% 駒種 %.1f%%",
				float64(s.looks)/float64(s.runs), float64(s.boards)/float64(s.runs), metricsLine(s.total),
				100*lo, 100*hi, 100*cells/n, 100*pieces/n)
		}
	}
	// 全種類を足しても残る誤りがどの束にあるか
	s := stats[key{everything, true}]
	for g := 1; g <= len(byGroup); g++ {
		if m := s.group[g]; m != nil {
			t.Logf("束 %2d（%2d 局面・学習に残る種類 %d）: %s", g, len(byGroup[g]), left[g], metricsLine(*m))
		}
	}
}
