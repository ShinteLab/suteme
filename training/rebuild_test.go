package training

import (
	"os"
	"testing"

	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// TestRebuildTrainingData は保存済み局面（data/）から学習データを作り直す。
//
// **入力ベクトルの作り方（`recognize.CellToInput`）を変えたときに使う。**
// 版を上げると古いファイルのベクトルは使えなくなるが、学習データは
// 履歴の画像と正解 SFEN から全部作り直せる。UI の履歴タブで全件を選んで
// 学習するのと同じことを、コマンドラインからやるためのもの。
//
//	go test -run TestRebuildTrainingData -timeout 30m -v ./training
//
// 誤って走らせるとファイルを上書きするので、環境変数を付けたときだけ動く。
func TestRebuildTrainingData(t *testing.T) {
	if os.Getenv("SUTEME_REBUILD") == "" {
		t.Skip("SUTEME_REBUILD が空なのでスキップ（学習データを上書きする）")
	}
	if !chdirToData(t) {
		t.Fatal("data/history.json が見つかりません")
	}
	h := loadHistory()
	if h == nil || len(h.Entries) == 0 {
		t.Fatal("履歴が空です")
	}

	var all []recognize.TrainingSample
	used := 0
	for _, e := range h.Entries {
		// 未確認（API で届いたまま人が開いていない局面）は学習に入れない。
		// 履歴タブの「学習」が選ばせないのと同じ
		if !e.IsVerified() {
			t.Logf("%s: スキップ (未確認)", e.ID)
			continue
		}
		s, err := samplesFromHistory(e)
		if err != nil {
			t.Logf("%s: スキップ (%v)", e.ID, err)
			continue
		}
		all = append(all, s...)
		used++
	}
	base, err := loadStarterBase()
	if err != nil {
		t.Fatal(err)
	}
	all = MergeSamples(base.samples, all)
	if len(all) == 0 {
		t.Fatal("サンプルが作れませんでした")
	}

	data := recognize.TrainingData{Samples: all}
	if err := recognize.SaveTrainingData(dataFile, &data); err != nil {
		t.Fatalf("保存に失敗: %v", err)
	}
	t.Logf("%s に %d サンプルを書き出しました（%d 局面）",
		dataFile, len(all), used)
}

// TestRebuildStripData は保存済み局面（data/）から
// 盤の縁の帯の教師データ（1マス滑りの判定器）を作り直す。
//
// **通常は履歴タブの「学習」で一緒に作られる**ので、これを使うのは
// `detect.StripInput` を変えたときと、学習を回さずにファイルだけ欲しいとき。
//
//	go test -run TestRebuildStripData -timeout 10m -v ./training
//
// 誤って走らせるとファイルを上書きするので、環境変数を付けたときだけ動く。
func TestRebuildStripData(t *testing.T) {
	if os.Getenv("SUTEME_REBUILD") == "" {
		t.Skip("SUTEME_REBUILD が空なのでスキップ（帯データを上書きする）")
	}
	if !chdirToData(t) {
		t.Fatal("data/history.json が見つかりません")
	}
	base, err := loadStarterBase()
	if err != nil {
		t.Fatal(err)
	}
	n, err := rebuildStripData(base.strips)
	if err != nil {
		t.Fatalf("帯データを作れませんでした: %v", err)
	}
	if n == 0 {
		t.Fatal("帯が 1 本も作れませんでした")
	}
	st, err := os.Stat(detect.DefaultStripFile)
	if err != nil {
		t.Fatalf("%s が見つかりません: %v", detect.DefaultStripFile, err)
	}
	t.Logf("%s に %d 本（%.1f KB）", detect.DefaultStripFile, n, float64(st.Size())/1024)
}
