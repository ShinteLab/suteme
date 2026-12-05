package training

import (
	"math/rand"
	"os"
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
		in := make([]float64, recognize.InputSize)
		for j := range in {
			in[j] = float64(float32(rng.NormFloat64())) // 保存の丸め（float32）と揃える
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
	knn, model, nnStale = nil, nil, false
	gen0 := dataGen
	modelLock.Unlock()

	const callers, each = 8, 20
	var wg sync.WaitGroup
	errs := make([]error, callers)
	for i := range callers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = trainAndSave(seededSamples(each, int64(i+1)), false, nil)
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
	if dataGen-gen0 != callers {
		t.Errorf("学習データの世代が %d 進んだ（%d のはず）", dataGen-gen0, callers)
	}
}

// NN の学習が回っている間に NN を頼まれたら、学習データの更新だけをして NN は飛ばす
// （数十分かかるものを 2 本重ねない・後の人を待たせない）
func TestTrainAndSaveSkipsNNWhileAnotherRuns(t *testing.T) {
	chdirTemp(t)
	modelLock.Lock()
	knn, model, nnStale = nil, nil, false
	modelLock.Unlock()

	nnMu.Lock() // 別の NN の学習が回っている
	res, err := trainAndSave(seededSamples(4, 1), true, nil)
	nnMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if res["nn_busy"] != true {
		t.Errorf("nn_busy = %v, want true", res["nn_busy"])
	}
	if _, err := os.Stat(modelFile); !os.IsNotExist(err) {
		t.Errorf("NN が回っている最中なのに %s を作った", modelFile)
	}
	if _, err := os.Stat(dataFile); err != nil {
		t.Errorf("NN を飛ばしたときも学習データは保存すること: %v", err)
	}
	modelLock.RLock()
	built := knn != nil
	modelLock.RUnlock()
	if !built {
		t.Error("NN を飛ばしたときも k-NN は組み直すこと")
	}
}
