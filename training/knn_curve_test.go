package training

import (
	"math/rand"
	"sync"
	"testing"
)

// TestLearningCurve は「学習局面を何件集めれば精度がいくらになるか」を測る。合否判定なし。
//
//	$env:SUTEME_SLOW=1; go test -run TestLearningCurve -timeout 3h -v ./training
//
// 対象の局面を除いた中から N 件をくじで選んで k-NN を作り、対象を読む。
// **同じ画面の別の局面が学習に入ることがある**（N が大きいほど入りやすい）ので、
// 「手元と同じ集まり方で N 件集めたとき」の成績。初めて見る盤の成績は `TestLookCurve`。
func TestLearningCurve(t *testing.T) {
	requireSlow(t)
	bs := loadMeasureBoards(t)
	const reps = 3
	sizes := []int{1, 2, 4, 8, 16, 32, 64, 128}
	total := make([]EvalMetrics, len(sizes))
	var mu sync.Mutex
	parallelIndex(len(bs), evalWorkers(), func(i int) {
		rnd := rand.New(rand.NewSource(int64(i)))
		others := append(append([]*measureBoard{}, bs[:i]...), bs[i+1:]...)
		for range reps {
			rnd.Shuffle(len(others), func(a, b int) { others[a], others[b] = others[b], others[a] })
			for k, n := range sizes {
				if n > len(others) {
					continue
				}
				m := bs[i].read(knnOf(others[:n]))
				mu.Lock()
				total[k].add(m)
				mu.Unlock()
			}
		}
	})
	for k, n := range sizes {
		t.Logf("学習 %3d 局面: %s", n, metricsLine(total[k]))
	}
}
