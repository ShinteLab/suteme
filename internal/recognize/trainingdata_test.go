package recognize

import (
	"bytes"
	"image"
	"image/color"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func sampleData(n int) *TrainingData {
	rng := rand.New(rand.NewSource(7))
	d := &TrainingData{Samples: make([]TrainingSample, n)}
	for i := range d.Samples {
		in := make([]uint8, InputSize)
		for j := range in {
			in[j] = uint8(rng.Intn(256))
		}
		d.Samples[i] = TrainingSample{Input: in, Label: i % NumClasses}
	}
	return d
}

// 書いて読み戻すと同じ内容になること
func TestTrainingDataRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "training_data.bin")
	want := sampleData(trainingDataBlock + 5) // 塊をまたぐ件数
	if err := SaveTrainingData(path, want); err != nil {
		t.Fatal(err)
	}

	got, err := LoadTrainingData(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Samples) != len(want.Samples) {
		t.Fatalf("samples = %d, want %d", len(got.Samples), len(want.Samples))
	}
	for i := range want.Samples {
		if got.Samples[i].Label != want.Samples[i].Label {
			t.Fatalf("[%d] label = %d, want %d", i, got.Samples[i].Label, want.Samples[i].Label)
		}
		if !bytes.Equal(got.Samples[i].Input, want.Samples[i].Input) {
			t.Fatalf("[%d] input が一致しない", i)
		}
	}

	// ヘッダ 16 バイト + (ラベル4 + 576) * 件数
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if wantSize := 16 + (4+InputSize)*int64(len(want.Samples)); fi.Size() != wantSize {
		t.Errorf("size = %d, want %d", fi.Size(), wantSize)
	}
}

// 「ファイルから読んだサンプル」と「同じマスから作り直したサンプル」が一致すること。
// 食い違うと MergeSamples の重複除去が効かなくなり、学習を押すたびに同じサンプルが積み上がる。
func TestCellToInputSurvivesSaveLoad(t *testing.T) {
	cell := image.NewRGBA(image.Rect(0, 0, 40, 44))
	rng := rand.New(rand.NewSource(3))
	for y := 0; y < 44; y++ {
		for x := 0; x < 40; x++ {
			v := uint8(rng.Intn(256))
			cell.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	want := CellToInput(cell)

	path := filepath.Join(t.TempDir(), "training_data.bin")
	if err := SaveTrainingData(path, &TrainingData{
		Samples: []TrainingSample{{Input: want, Label: 3}},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadTrainingData(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Samples[0].Input, want) {
		t.Error("保存して読み直した入力が CellToInput の出力と一致しない" +
			"（MergeSamples の重複除去が効かなくなる）")
	}
}

// 途中で切れたファイル・版の違うファイル・昔の JSON は、読めたことにしないでエラーにすること。
func TestLoadTrainingDataRejectsOthers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "training_data.bin")
	if err := SaveTrainingData(path, sampleData(3)); err != nil {
		t.Fatal(err)
	}
	ok, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := append([]byte{}, ok...)
	old[8]-- // 版
	for name, b := range map[string][]byte{
		"途中で切れている": ok[:len(ok)-10],
		"版が違う":     old,
		"JSON":     []byte(`{"samples":[]}`),
	} {
		if _, err := ReadTrainingData(bytes.NewReader(b)); err == nil {
			t.Errorf("%s: エラーにならない", name)
		}
	}
}

// 学習データは手でラベル付けした資産なので、壊れたファイルを黙って
// 空データとして読まない（新規扱いになって上書きで消える）
func TestLoadTrainingDataRejectsGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.bin")
	if err := os.WriteFile(path, []byte("not a training data file at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTrainingData(path); err == nil {
		t.Error("壊れたファイルがエラーにならない")
	}
}
