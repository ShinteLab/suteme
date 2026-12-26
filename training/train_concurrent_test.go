package training

import (
	"math/rand"
	"sync"
	"testing"

	"github.com/ShinteLab/suteme/internal/recognize"
)

// seededSamples は seed ごとに中身の違うダミーの学習サンプルを作る
// （MergeSamples は入力の内容で畳むので、呼び出しごとに別物にしないと数えられない）
func seededSamples(n int, seed int64) []recognize.TrainingSample {
	rng := rand.New(rand.NewSource(seed))
	samples := make([]recognize.TrainingSample, n)
	for i := range samples {
		in := make([]uint8, recognize.InputSize)
		for j := range in {
			in[j] = uint8(rng.Intn(256))
		}
		samples[i] = recognize.TrainingSample{Input: in, Label: i % recognize.NumClasses}
	}
	return samples
}

// 2 人（タブ 2 つでも）が同時に「学習」を押しても、どちらのサンプルも消えないこと。
// 学習データは「読み込み → マージ → 保存」なので、直列にしないと後から保存したほうが
// 先に保存したほうを上書きする
func TestTrainAndSaveConcurrentKeepsAllSamples(t *testing.T) {
	chdirTemp(t)
	modelLock.Lock()
	knn = nil
	modelLock.Unlock()

	const callers, each = 8, 20
	var wg sync.WaitGroup
	errs := make([]error, callers)
	for i := range callers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = trainAndSave(seededSamples(each, int64(i+1)), nil)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("学習 %d が失敗した: %v", i, err)
		}
	}

	data, err := recognize.LoadTrainingData(dataFile)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(data.Samples), callers*each; got != want {
		t.Errorf("学習データ %d 件（%d 件のはず。同時に学習したぶんが消えている）", got, want)
	}
	modelLock.RLock()
	defer modelLock.RUnlock()
	if knn == nil || knn.Len() != callers*each {
		n := -1
		if knn != nil {
			n = knn.Len()
		}
		t.Errorf("k-NN %d 件（%d 件のはず。最後に組み直した k-NN が全部を持っていない）", n, callers*each)
	}
}
