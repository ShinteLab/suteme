package training

import (
	"math/rand"
	"sort"
	"strings"
	"sync"
	"testing"
)

// TestSameSourceEffect は「同じ見た目（同じゲーム画面・同じ中継）の局面が
// 学習データにあると何が変わるか」を測る。合否判定なし。
//
//	$env:SUTEME_SLOW=1; go test -run TestSameSourceEffect -timeout 3h -v ./training
//
// 対象は、人が同じ名前を付けた局面が 5 枚以上ある見た目（名前ごとに出す）。
// 「他所」は対象と**束が違う**局面だけ。名前が違うだけだと、同じ画面の別の対局や
// 名前の無い同じ画面が他所に混ざる。
func TestSameSourceEffect(t *testing.T) {
	requireSlow(t)
	bs := loadMeasureBoards(t)
	const reps = 3
	byName := map[string][]*measureBoard{}
	for _, b := range bs {
		if n := strings.TrimSpace(b.name); n != "" {
			byName[n] = append(byName[n], b)
		}
	}
	var names []string
	for n, g := range byName {
		if len(g) >= 5 {
			names = append(names, n)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if len(byName[names[i]]) != len(byName[names[j]]) {
			return len(byName[names[i]]) > len(byName[names[j]])
		}
		return names[i] < names[j]
	})

	sizes := []int{1, 2, 3, 4, 5, 8, 11}
	sumSame, sumOther := map[int]*EvalMetrics{}, map[int]*EvalMetrics{}
	for _, n := range sizes {
		sumSame[n], sumOther[n] = &EvalMetrics{}, &EvalMetrics{}
	}
	var sumAll EvalMetrics
	for _, name := range names {
		group := byName[name]
		same, other := map[int]*EvalMetrics{}, map[int]*EvalMetrics{}
		for _, n := range sizes {
			same[n], other[n] = &EvalMetrics{}, &EvalMetrics{}
		}
		var all EvalMetrics
		var mu sync.Mutex
		parallelIndex(len(group), evalWorkers(), func(i int) {
			target := group[i]
			rnd := rand.New(rand.NewSource(int64(i)))
			sibs := append(append([]*measureBoard{}, group[:i]...), group[i+1:]...)
			var others []*measureBoard
			for _, b := range bs {
				if b.group != target.group {
					others = append(others, b)
				}
			}
			add := func(to *EvalMetrics, train []*measureBoard) {
				m := target.read(knnOf(train))
				mu.Lock()
				to.add(m)
				mu.Unlock()
			}
			for range reps {
				rnd.Shuffle(len(sibs), func(a, b int) { sibs[a], sibs[b] = sibs[b], sibs[a] })
				rnd.Shuffle(len(others), func(a, b int) { others[a], others[b] = others[b], others[a] })
				for _, n := range sizes {
					if n <= len(sibs) {
						add(same[n], sibs[:n])
						add(other[n], others[:n])
					}
				}
			}
			add(&all, others)
		})
		t.Logf("=== %s（%d 枚）===", name, len(group))
		for _, n := range sizes {
			if same[n].Boards == 0 {
				continue
			}
			t.Logf("%2d 枚: 同じ見た目 駒種 %s  他所 駒種 %s", n,
				percent(same[n].PieceOK, same[n].PieceCells), percent(other[n].PieceOK, other[n].PieceCells))
			sumSame[n].add(*same[n])
			sumOther[n].add(*other[n])
		}
		t.Logf("他所 全部: 駒種 %s", percent(all.PieceOK, all.PieceCells))
		sumAll.add(all)
	}
	t.Logf("=== %d 通りの合計（枚数が多い行は、枚数の足りる見た目だけ）===", len(names))
	for _, n := range sizes {
		t.Logf("%2d 枚: 同じ見た目 %s", n, metricsLine(*sumSame[n]))
		t.Logf("       他所       %s", metricsLine(*sumOther[n]))
	}
	t.Logf("他所 全部: %s", metricsLine(sumAll))
}
