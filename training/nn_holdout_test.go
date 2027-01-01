package training

import (
	"math/rand"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/ShinteLab/suteme/internal/recognize"
)

// TestNNHoldout は NN（公開 API の `Train` で作るモデル）の成績を測る。合否判定なし。
//
//	$env:SUTEME_SLOW=1; go test -run TestNNHoldout -timeout 3h -v ./training
//
// 見た目LOO（束ごとに 1 つ学習）で測る。
// 学習の時間はサンプル数に比例するので、`BalanceData` のあと `SUTEME_NN_SAMPLES` 件（既定 5000）に
// 絞る。**同じサンプルで作った k-NN** と並べるので、差は推論器の差。
func TestNNHoldout(t *testing.T) {
	requireSlow(t)
	limit := 5000
	if s := os.Getenv("SUTEME_NN_SAMPLES"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatal(err)
		}
		limit = n
	}
	bs := loadMeasureBoards(t)
	type part struct {
		test   []*measureBoard
		nn     *recognize.Model
		kn     *recognize.KNN
		orient *recognize.KNN
		n      int
		self   int // 学習に使ったサンプルのうち読めた数
	}
	parts := map[int]*part{}
	var keys []int
	for _, b := range bs {
		k := b.group
		if parts[k] == nil {
			parts[k] = &part{}
			keys = append(keys, k)
		}
		parts[k].test = append(parts[k].test, b)
	}
	start := time.Now()
	parallelIndex(len(keys), max(1, runtime.NumCPU()-2), func(i int) {
		p := parts[keys[i]]
		var train [][]recognize.TrainingSample
		for _, b := range bs {
			if b.group != keys[i] {
				train = append(train, b.samples)
			}
		}
		all := MergeSamples(train...)
		p.orient = recognize.NewKNN(BuildOrientData(all, OrientPerClass))
		s := BalanceData(all)
		rand.Shuffle(len(s), func(a, b int) { s[a], s[b] = s[b], s[a] })
		s = s[:min(limit, len(s))]
		p.n = len(s)
		p.kn = recognize.NewKNN(s)
		p.nn = Train(&recognize.TrainingData{Samples: s})
		for _, x := range s {
			if best(p.nn.NN.Update(recognize.InputFloats(x.Input))) == x.Label {
				p.self++
			}
		}
	})
	t.Logf("=== 見た目LOO: %d 個を学習（1 つ %d 件・%s）===", len(keys), parts[keys[0]].n, time.Since(start).Round(time.Second))

	// 学習に使ったサンプルすら読めない束があれば、学習そのものが崩れている
	for _, k := range keys {
		t.Logf("束 %2d: 学習した分 %s", k, percent(parts[k].self, parts[k].n))
	}

	// 向き照合データは全体で 1 つなので、束ごとに差し替えて 1 つずつ読む
	var nn, nnOrient, kn EvalMetrics
	for _, k := range keys {
		p := parts[k]
		for _, b := range p.test {
			recognize.SetOrientMatcher(nil)
			nn.add(b.read(p.nn))
			recognize.SetOrientMatcher(p.orient)
			nnOrient.add(b.read(p.nn))
			kn.add(b.read(p.kn))
		}
	}
	recognize.SetOrientMatcher(nil)
	t.Logf("NN のみ        : %s", metricsLine(nn))
	t.Logf("NN + 向き照合  : %s", metricsLine(nnOrient))
	t.Logf("同じ件数の k-NN: %s", metricsLine(kn))
}

// best は最も大きい出力の番号。
func best(out []float64) int {
	b := 0
	for i, v := range out {
		if v > out[b] {
			b = i
		}
	}
	return b
}
