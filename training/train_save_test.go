package training

import (
	"math/rand"
	"os"
	"testing"

	"github.com/ShinteLab/suteme/internal/recognize"
)

// testSamples はダミーの学習サンプルを作る（中身は問わない。件数だけが要る）
func testSamples(n int) []recognize.TrainingSample {
	rng := rand.New(rand.NewSource(1))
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

// 学習は学習データを保存して k-NN を組み直す。NN のモデルは作らず、返す値にも NN のものを混ぜない。
func TestTrainAndSaveRebuildsKNNOnly(t *testing.T) {
	chdirTemp(t)
	modelLock.Lock()
	knn = nil
	modelLock.Unlock()

	res, err := trainAndSave(testSamples(4), nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(recognize.DefaultModelFile); !os.IsNotExist(err) {
		t.Errorf("%s が作られている（NN を学習してしまっている）", recognize.DefaultModelFile)
	}
	if _, err := os.Stat(dataFile); err != nil {
		t.Errorf("学習データが保存されていない: %v", err)
	}
	modelLock.RLock()
	built := knn != nil
	modelLock.RUnlock()
	if !built {
		t.Error("k-NN が再構築されていない")
	}
	for _, k := range []string{"nn", "nn_stale", "nn_busy", "model_file", "balanced"} {
		if v, ok := res[k]; ok {
			t.Errorf("NN の値 %s = %v が残っている", k, v)
		}
	}
	if dist, ok := res["distribution"].(map[string]int); !ok || len(dist) == 0 {
		t.Errorf("distribution = %v", res["distribution"])
	}
}
