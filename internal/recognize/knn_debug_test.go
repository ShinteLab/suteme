package recognize

import (
	"strings"
	"testing"
)

// k-NN は読み込み元とサンプル数を返す（どのデータで認識したかの切り分け用）。
func TestKNNDebug(t *testing.T) {
	kn := NewKNN([]TrainingSample{{Input: make([]float64, InputSize), Label: 0}})
	if kn == nil {
		t.Fatal("NewKNN = nil")
	}
	kn.source = "training_data_v3.json"

	d := kn.Debug()
	if d.Kind != "knn" || d.Source != "training_data_v3.json" {
		t.Errorf("Debug = %+v", d)
	}
	if !strings.Contains(d.Detail, "samples=1") {
		t.Errorf("Detail = %q", d.Detail)
	}
	if !strings.Contains(d.String(), "knn(") {
		t.Errorf("String = %q", d.String())
	}
}
