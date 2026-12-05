package training

import (
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ShinteLab/suteme/internal/classify"
	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/recognize"
	"github.com/ShinteLab/suteme/internal/region"
)

// predictCellsSequential は並列化する前の predictCells（81マスを 1 マスずつ、
// `ClassifyAt` のあとに `Predict` を呼び直す版）。答えが変わらないことを
// 突き合わせるために残してある
func predictCellsSequential(s *session) (*[9][9]int, *[9][9]map[string]interface{}) {
	if s == nil || s.Result == nil || s.Result.Board == nil {
		return nil, nil
	}
	m := currentPredictor()
	var cats [9][9]int
	var grid [9][9]map[string]interface{}
	bc := region.BoardColor(s.Original, s.Result.Board)
	bo := recognize.NewBoardOrient(s.Original, s.Result.Board, bc)
	for row := 0; row < 9; row++ {
		for col := 0; col < 9; col++ {
			cell := s.Result.Board.ExtractCell(s.Original, row, col)
			if cell == nil {
				continue
			}
			cat, _ := bo.ClassifyAt(row, col, cell, bc, m)
			cats[row][col] = int(cat)
			if m == nil {
				continue
			}
			if cat == classify.CellEmpty {
				grid[row][col] = map[string]interface{}{"label": recognize.EmptyLabel, "confidence": 95}
				continue
			}
			ncell := cell
			if cat == classify.CellPieceDown {
				ncell = imaging.Rotate180(cell)
			}
			class, conf := m.Predict(ncell)
			if class == recognize.ClassEmpty {
				cats[row][col] = int(classify.CellEmpty)
				grid[row][col] = map[string]interface{}{
					"label":      recognize.EmptyLabel,
					"confidence": int(conf * 100),
				}
				continue
			}
			base := recognize.ClassToBaseLabel(class)
			label := base
			if cat == classify.CellPieceDown {
				if len(base) > 1 && base[0] == '+' {
					label = "+" + strings.ToLower(base[1:])
				} else {
					label = strings.ToLower(base)
				}
			}
			grid[row][col] = map[string]interface{}{
				"label":      label,
				"confidence": int(conf * 100),
			}
		}
	}
	if m == nil {
		return &cats, nil
	}
	return &cats, &grid
}

// predictCellsCheckBoards は突き合わせる局面の数（新しい順）。
// 逐次版は 1 局面 2 秒ほどかかるので、既定では絞る。全件は 0
var predictCellsCheckBoards = 8

// TestPredictCellsMatchesSequential は、解析タブの色分けと推論候補
// （predictCells）が並列化する前の逐次版と同じ答えを返すことを確かめる。
// 盤面は 2 通り: 検出した窓（/api/analyze）と、保存された座標を格子線へ寄せた窓
// （/api/setboard。履歴からの再入力）
func TestPredictCellsMatchesSequential(t *testing.T) {
	if testing.Short() {
		t.Skip("-short では外す（逐次版が 1 局面 2 秒ほどかかる）")
	}
	if !chdirToData(t) {
		t.Skip("data/ が無いのでスキップ")
	}
	data, _ := loadExistingTrainingData()
	if data == nil {
		t.Skip("学習データが無いのでスキップ")
	}
	kn := recognize.NewKNN(data.Samples)
	if kn == nil {
		t.Skip("k-NN を構築できないのでスキップ")
	}
	modelLock.Lock()
	saved := knn
	knn = kn
	modelLock.Unlock()
	t.Cleanup(func() {
		modelLock.Lock()
		knn = saved
		modelLock.Unlock()
	})

	h := loadHistory()
	var ents []HistoryEntry
	for i := len(h.Entries) - 1; i >= 0; i-- {
		if h.Entries[i].BoardBounds == nil {
			continue
		}
		ents = append(ents, h.Entries[i])
		if predictCellsCheckBoards > 0 && len(ents) >= predictCellsCheckBoards {
			break
		}
	}
	if len(ents) == 0 {
		t.Skip("盤面座標のある局面が無い")
	}

	checked := 0
	for _, e := range ents {
		f, err := os.Open(filepath.Join(dataDir, e.ID+".png"))
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			t.Fatalf("%s: %v", e.ID[:8], err)
		}
		b := e.BoardBounds
		regions := map[string]*region.BoardRegion{
			"detect": analyze(img).Board,
			"saved": detect.SnapToGrid(img,
				region.BoardRegionFromRect(b.X1, b.Y1, b.X2, b.Y2)),
		}
		for name, br := range regions {
			if br == nil {
				continue
			}
			s := &session{Original: img, Result: &analyzeResult{Board: br}}
			wantCats, wantSug := predictCellsSequential(s)
			gotCats, gotSug := predictCells(s)
			if !reflect.DeepEqual(gotCats, wantCats) {
				t.Errorf("%s %s: 色分けが逐次版と違う\n got %v\nwant %v", e.ID[:8], name, gotCats, wantCats)
			}
			if !reflect.DeepEqual(gotSug, wantSug) {
				t.Errorf("%s %s: 推論候補が逐次版と違う\n got %v\nwant %v", e.ID[:8], name, gotSug, wantSug)
			}
			checked++
		}
	}
	t.Logf("%d 局面・%d 通りの盤面で一致を確かめた", len(ents), checked)
}
