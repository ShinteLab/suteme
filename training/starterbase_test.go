package training

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// placeStarter はカレントの `starter/` に、描いた盤から作った入門用モデルを置く。
func placeStarter(t *testing.T, gz bool) starterBase {
	t.Helper()
	data, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(data)
	writeDrawnBoards(t, synthSource, 2)
	if _, err := ExportStarter(StarterOptions{Dir: filepath.Join(data, starterDir), Keep: 60, Gzip: gz}); err != nil {
		t.Fatal(err)
	}
	b, err := readPack(filepath.Join(data, starterDir))
	if err != nil {
		t.Fatal(err)
	}
	if len(b.samples) != 60 || len(b.strips) != 16 {
		t.Fatalf("土台 = 駒 %d 件 / 帯 %d 本（60 / 16 のはず）", len(b.samples), len(b.strips))
	}
	return b
}

// resetRecognizer は k-NN と帯の判定器（プロセス全体の状態）を空にし、終わったら戻す。
func resetRecognizer(t *testing.T) {
	t.Helper()
	clear := func() {
		modelLock.Lock()
		knn = nil
		modelLock.Unlock()
		detect.SetStripJudge(nil)
	}
	modelLock.RLock()
	was := knn
	modelLock.RUnlock()
	t.Cleanup(func() {
		modelLock.Lock()
		knn = was
		modelLock.Unlock()
		detect.ResetStripJudge()
	})
	clear()
}

// saved は書いてある学習データと帯の件数。
func saved(t *testing.T) (samples, strips int) {
	t.Helper()
	d, err := recognize.LoadTrainingData(dataFile)
	if err != nil {
		t.Fatal(err)
	}
	s, err := detect.LoadStripData(stripFile)
	if err != nil {
		t.Fatal(err)
	}
	return len(d.Samples), len(s)
}

// TestTrainOnStarter は、学習が入門用モデルの上に教えた盤を足し、何度学習しても増え続けないことを確かめる。
//
// ⚠️ **帯も足すこと。** 帯は履歴から毎回ゼロで作り直すので、足し忘れると学習した途端に土台の帯が消える。
func TestTrainOnStarter(t *testing.T) {
	for _, gz := range []bool{false, true} {
		chdirTemp(t)
		resetRecognizer(t)
		placeStarter(t, gz)
		writeDrawnBoards(t, "ui", 1)
		fresh, err := samplesFromHistory(loadHistory().Entries[0])
		if err != nil {
			t.Fatal(err)
		}
		fresh = MergeSamples(fresh)
		// 土台と同じ絵の盤なので、両方に入っているサンプルは 1 件に畳まれる
		base, err := loadStarterBase()
		if err != nil {
			t.Fatal(err)
		}
		want := len(MergeSamples(base.samples, fresh))

		for round := range 2 {
			res, err := trainAndSave(MergeSamples(fresh), nil)
			if err != nil {
				t.Fatal(err)
			}
			samples, strips := saved(t)
			if samples != want || strips != 16+8 {
				t.Errorf("gzip=%v %d 回目: 駒 %d 件 / 帯 %d 本（%d / 24 のはず）", gz, round+1, samples, strips, want)
			}
			if res["starter"] != 60 || res["strips"] != 24 {
				t.Errorf("gzip=%v %d 回目: 返した件数 = starter %v / strips %v", gz, round+1, res["starter"], res["strips"])
			}
			// 前に敷いた土台を「重複除去」に数えない
			if round == 0 && res["duplicates"] != 0 {
				t.Errorf("gzip=%v: 初めての学習で重複 %v 件", gz, res["duplicates"])
			}
		}
	}
}

// TestTrainPrefersTaughtOverStarter は、同じ入力に違うラベルを教えたとき、教えたほうが残ることを確かめる。
func TestTrainPrefersTaughtOverStarter(t *testing.T) {
	chdirTemp(t)
	resetRecognizer(t)
	base := placeStarter(t, false)
	taught := base.samples[0]
	taught.Label = (taught.Label + 1) % recognize.NumClasses
	for range 2 { // 2 回目は既存のデータからも土台と同じ入力が来る
		if _, err := trainAndSave([]recognize.TrainingSample{taught}, nil); err != nil {
			t.Fatal(err)
		}
		d, err := recognize.LoadTrainingData(dataFile)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range d.Samples {
			if equalInput(s.Input, taught.Input) && s.Label != taught.Label {
				t.Fatalf("ラベル = %d（教えた %d のはず）", s.Label, taught.Label)
			}
		}
	}
}

// TestTrainStopsOnBrokenStarter は、置いてある入門用モデルが読めなければ何も書かずに止まることを確かめる
// （黙って土台なしで学習すると、教えた途端に読めなくなったように見える）。
func TestTrainStopsOnBrokenStarter(t *testing.T) {
	for name, file := range map[string]string{
		"版が違う":  "training_data_v1.bin",
		"壊れている": recognize.DefaultDataFile,
		"帯だけ":   stripFile + ".gz",
	} {
		chdirTemp(t)
		resetRecognizer(t)
		if err := os.MkdirAll(starterDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(starterDir, file), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := trainAndSave(testSamples(4), nil); err == nil {
			t.Errorf("%s: 止まらない", name)
		}
		if _, err := os.Stat(dataFile); !os.IsNotExist(err) {
			t.Errorf("%s: 学習データを書いている: %v", name, err)
		}
		loadRecognizer() // 起動は止めない
	}
}

// TestLoadRecognizerFallsBackToStarter は、まだ学習していなければ入門用モデルで動き、
// 学習した後は書いてあるファイルを使うことを確かめる。
func TestLoadRecognizerFallsBackToStarter(t *testing.T) {
	chdirTemp(t)
	resetRecognizer(t)
	loadRecognizer()
	if currentPredictor() != nil {
		t.Fatal("何も置いていないのに推論器がある")
	}
	if err := os.MkdirAll(starterDir, 0o755); err != nil { // 空なら無いのと同じ
		t.Fatal(err)
	}
	if b, err := loadStarterBase(); err != nil || len(b.samples) != 0 {
		t.Fatalf("空の %s: %d 件, %v", starterDir, len(b.samples), err)
	}

	placeStarter(t, true)
	loadRecognizer()
	if p, ok := currentPredictor().(*recognize.KNN); !ok || p.Len() != 60 {
		t.Fatalf("入門用モデルで動いていない: %v", currentPredictor())
	}

	writeSamples(t, dataFile, testSamples(4))
	loadRecognizer()
	if p := currentPredictor().(*recognize.KNN); p.Len() != 4 {
		t.Errorf("学習データがあるのに %d 件で動いている（4 件のはず）", p.Len())
	}
}

// TestLayStrips は、土台の帯を敷くのは教えた帯が溜まるまでであることを確かめる。
func TestLayStrips(t *testing.T) {
	base, taught := make([]detect.StripSample, 100), make([]detect.StripSample, starterStripUntil)
	if n := len(layStrips(base, taught[:starterStripUntil-1])); n != 100+starterStripUntil-1 {
		t.Errorf("溜まる前 = %d 本", n)
	}
	if n := len(layStrips(base, taught)); n != starterStripUntil {
		t.Errorf("溜まった後 = %d 本（教えた帯だけのはず）", n)
	}
}
