package training

import (
	"math/rand"
	"sort"
	"sync"
	"testing"
)

// TestVarietyVsThickness は「未知の盤に効くのはどちらか」を測る（調査用）。合否判定なし。
//
//	$env:SUTEME_VARIETY=1; go test -run TestVarietyVsThickness -timeout 3h -v ./training
//
// **「同じ見た目を厚くする」はその見た目にしか効かない**のではないか、という
// 当然の疑問に答えるためのもの。**学習に使う枚数を揃えて**種類と厚みの割り方を変え、
// 「その見た目を一度も見ていない盤」を読む。対象の束は必ず学習から丸ごと外す。
//
// 比べるのは**同じ種類の集まり**（`want` 枚以上ある種類）の中から選んだものどうし。
// 厚みの側だけ枚数の多い種類に偏ると、割り方ではなく種類の差を見てしまう。
func TestVarietyVsThickness(t *testing.T) {
	requireSlow(t, "SUTEME_VARIETY")
	bs := loadMeasureBoards(t)
	const reps = 5
	for _, budget := range []int{2, 4, 8} {
		var splits [][2]int // {種類, 1 種類あたりの枚数}
		for per := 1; per <= budget; per *= 2 {
			splits = append(splits, [2]int{budget / per, per})
		}
		total := make([]EvalMetrics, len(splits))
		var mu sync.Mutex
		pools := map[int]bool{}
		parallelIndex(len(bs), evalWorkers(), func(i int) {
			target := bs[i]
			byUnit := map[int][]*measureBoard{}
			for _, b := range bs {
				if b.group != target.group {
					byUnit[b.unit] = append(byUnit[b.unit], b)
				}
			}
			var units []int
			for u, g := range byUnit {
				if len(g) >= budget {
					units = append(units, u)
				}
			}
			sort.Ints(units)
			if len(units) < budget {
				return // 全部の割り方を同じ集まりから作れない
			}
			mu.Lock()
			pools[len(units)] = true
			mu.Unlock()
			rnd := rand.New(rand.NewSource(int64(i)))
			for range reps {
				rnd.Shuffle(len(units), func(a, b int) { units[a], units[b] = units[b], units[a] })
				for _, u := range units {
					g := byUnit[u]
					rnd.Shuffle(len(g), func(a, b int) { g[a], g[b] = g[b], g[a] })
				}
				for k, sp := range splits {
					var train []*measureBoard
					for _, u := range units[:sp[0]] {
						train = append(train, byUnit[u][:sp[1]]...)
					}
					m := target.read(knnOf(train))
					mu.Lock()
					total[k].add(m)
					mu.Unlock()
				}
			}
		})
		t.Logf("=== %d 枚をどう割るか（対象の束は除外。選べる種類の数 %v）===", budget, pools)
		for k, sp := range splits {
			t.Logf("%d 種類 × %d 枚: %s", sp[0], sp[1], metricsLine(total[k]))
		}
	}
}
