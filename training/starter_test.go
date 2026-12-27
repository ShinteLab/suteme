package training

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// writeDrawnBoards はカレントに、罫線だけの盤 n 枚の画像と履歴（出所 source）を作る。
func writeDrawnBoards(t *testing.T, source string, n int) {
	t.Helper()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	h := &HistoryData{}
	for k := range n {
		const x0, y0, cw, ch = 50, 55, 40, 44
		img := image.NewGray(image.Rect(0, 0, 2*x0+9*cw, 2*y0+9*ch))
		for y := range img.Rect.Dy() {
			for x := range img.Rect.Dx() {
				v := uint8(60)
				if in := x >= x0 && x <= x0+9*cw && y >= y0 && y <= y0+9*ch; in {
					v = uint8(170 + (x*7+y*3+k*11)%20)
					if (x-x0)%cw < 2 || (y-y0)%ch < 2 {
						v = 30
					}
				}
				img.SetGray(x, y, color.Gray{Y: v})
			}
		}
		id := string(rune('a'+k)) + "board"
		f, err := os.Create(filepath.Join(dataDir, id+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
		h.Entries = append(h.Entries, HistoryEntry{ID: id, SFEN: "lnsgkgsnl/1r5b1/ppppppppp/9/9/9/PPPPPPPPP/1B5R1/LNSGKGSNL b - 1",
			BoardBounds: &BoardBounds{X1: x0, Y1: y0, X2: x0 + 9*cw, Y2: y0 + 9*ch}, Source: source, Verified: true})
	}
	b, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(historyFile, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestThinKeepRatio は、合計がちょうど指定した件数になり、駒種の比率が保たれることを確かめる。
func TestThinKeepRatio(t *testing.T) {
	var samples []recognize.TrainingSample
	want := map[int]int{0: 600, 3: 250, recognize.ClassEmpty: 149, 9: 1}
	for label, n := range want {
		for i := range n {
			samples = append(samples, sample(label, i))
		}
	}
	got := thinKeepRatio(samples, 100)
	if len(got) != 100 {
		t.Fatalf("%d 件（100 件のはず）", len(got))
	}
	n := map[int]int{}
	for _, s := range got {
		n[s.Label]++
	}
	for label, total := range want {
		if d := n[label]*10 - total; d < -10 || d > 10 {
			t.Errorf("クラス %d が %d 件（元は %d 件の 1/10 のはず）", label, n[label], total)
		}
	}
	if !reflect.DeepEqual(got, thinKeepRatio(samples, 100)) {
		t.Error("選び方が毎回同じでない")
	}
	if got := thinKeepRatio(samples, 5000); len(got) != 1000 {
		t.Errorf("元より多く残そうとすると %d 件（全部の 1000 件のはず）", len(got))
	}
}

// TestThinKeepRatioMixesShifts は、間隔がずらし方の周期（9）と重なっても、同じずらし方だけを残さないことを確かめる。
func TestThinKeepRatioMixesShifts(t *testing.T) {
	var samples []recognize.TrainingSample
	shift := map[*uint8]int{}
	for i := range 900 {
		s := sample(0, i)
		shift[&s.Input[0]] = i % 9
		samples = append(samples, s)
	}
	seen := map[int]bool{}
	for _, s := range thinKeepRatio(samples, 100) {
		seen[shift[&s.Input[0]]] = true
	}
	if len(seen) < 9 {
		t.Errorf("9 通りのずらし方のうち %d 通りしか残っていない", len(seen))
	}
}

// TestExportStarter は、描いた盤から配布用と同じ形の一式（学習データ・帯・記録）ができることを確かめる。
func TestExportStarter(t *testing.T) {
	chdirTemp(t)
	writeDrawnBoards(t, synthSource, 2)

	files, err := ExportStarter(StarterOptions{Keep: 60, Version: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("書き出したファイルが %d 個（学習データ + 帯 + 記録の 3 つのはず）", len(files))
	}
	data, err := recognize.LoadTrainingData(filepath.Join(distDir, recognize.DefaultDataFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Samples) != 60 {
		t.Errorf("学習データが %d 件（60 件のはず）", len(data.Samples))
	}
	strips, err := detect.LoadStripData(filepath.Join(distDir, stripFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(strips) != 16 { // 1 枚 8 本
		t.Errorf("帯が %d 本（16 本のはず）", len(strips))
	}
	b, err := os.ReadFile(filepath.Join(distDir, ExportInfoFile))
	if err != nil {
		t.Fatal(err)
	}
	var info ExportInfo
	if err := json.Unmarshal(b, &info); err != nil {
		t.Fatal(err)
	}
	// **受け取る側が「描いた盤だけ」と確かめられるのは source だけ**
	if info.Source != synthSource || info.Keep != 60 || info.Samples != 60 || info.PerClass != 0 || info.Date.IsZero() ||
		info.Version != 3 {
		t.Errorf("記録 = %+v", info)
	}
	// データディレクトリに学習データを作らない
	if _, err := os.Stat(recognize.DefaultDataFile); !os.IsNotExist(err) {
		t.Errorf("データディレクトリに学習データができている: %v", err)
	}
}

// TestStarterStripPicks は、帯を取る盤が上限の枚数に収まり、文字だけの盤を足しても選ぶ盤が変わらないことを確かめる。
func TestStarterStripPicks(t *testing.T) {
	var entries []HistoryEntry
	for k := range starterStripBoards * 4 {
		entries = append(entries, HistoryEntry{ID: fmt.Sprintf("synth-%05d", k+1)})
	}
	before := starterStripPicks(entries)
	for k := range 50 {
		entries = append(entries, HistoryEntry{ID: fmt.Sprintf("%s%05d", synthTextPrefix, k+1)})
	}
	after := starterStripPicks(entries)
	n := 0
	for i, p := range after {
		if p {
			n++
		}
		if want := i < len(before) && before[i]; p != want {
			t.Fatalf("%s: 帯を取る = %v（%v のはず）", entries[i].ID, p, want)
		}
	}
	if n != starterStripBoards {
		t.Errorf("帯を取る盤が %d 枚（%d 枚のはず）", n, starterStripBoards)
	}
}

// TestExportStarterRejects は入口の断りを確かめる。
//
// ⚠️ **描いた盤でない局面が 1 つでも混じっていたら、何も書かずに断ること**（公開するモデルに
// 中継やゲームの画面を入れないための関門）。
func TestExportStarterRejects(t *testing.T) {
	chdirTemp(t)
	if _, err := ExportStarter(StarterOptions{Keep: 10}); err == nil {
		t.Error("描いた盤が無いのにエラーにならない")
	}

	writeDrawnBoards(t, synthSource, 2)
	if _, err := ExportStarter(StarterOptions{}); err == nil {
		t.Error("0 件を断っていない")
	}
	if _, err := ExportStarter(StarterOptions{Dir: ".", Keep: 10}); err == nil {
		t.Error("データディレクトリへの書き出しを断っていない")
	}

	h := loadHistory()
	for _, source := range []string{"", "ui", "api"} {
		h.Entries[1].Source = source
		b, err := json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(historyFile, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExportStarter(StarterOptions{Keep: 10}); err == nil || !strings.Contains(err.Error(), h.Entries[1].ID) {
			t.Errorf("出所 %q の局面が混じっているのに断っていない: %v", source, err)
		}
	}
	if _, err := os.Stat(distDir); !os.IsNotExist(err) {
		t.Errorf("断ったのに書き出し先ができている: %v", err)
	}
}
