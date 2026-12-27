package training

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/ShinteLab/suteme"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// TestPieceClassHoldout は、局面LOO と見た目LOO の成績を**駒種ごと**に出す（手動座標。合否判定なし）。
//
// 評価タブに出るのは全駒種の合計なので、枚数の少ない駒（成駒）の成績が見えない。
// 見た目の束は評価タブの最後の記録（`data/accuracy.json`）のものを使う（束ね直しは控えのファイルを書き換えるため）。
//
//	$env:SUTEME_SLOW=1; go test -run TestPieceClassHoldout -v ./training
func TestPieceClassHoldout(t *testing.T) {
	requireSlow(t)
	if !chdirToData(t) {
		t.Skip("data/history.json が無いのでスキップ")
	}
	group := map[string]string{}
	for _, run := range loadEvalHistory().Runs {
		if run.UnseenGroups == 0 {
			continue
		}
		t.Logf("束: %s の記録（%d 束）", run.CreatedAt, run.UnseenGroups)
		for _, e := range run.Entries {
			if e.Group > 0 {
				group[e.ID] = fmt.Sprintf("g%d", e.Group)
			}
		}
		break
	}

	h := loadHistory()
	samples := holdoutSamples(h.Entries, nil)
	lookOf := func(e HistoryEntry) string { return group[e.ID] }
	looks := holdoutPredictors(h.Entries, samples, lookOf, nil, "")

	type result struct {
		want, board, look *[9][9]string
	}
	res := make([]result, len(h.Entries))
	parallelIndex(len(h.Entries), evalWorkers(), func(i int) {
		e := h.Entries[i]
		tg, err := loadEvalTarget(e)
		if err != nil || samples[e.ID] == nil || looks[lookOf(e)] == nil {
			return
		}
		var train [][]recognize.TrainingSample
		for _, o := range h.Entries {
			if o.ID != e.ID {
				train = append(train, samples[o.ID])
			}
		}
		read := func(p recognize.Predictor) *[9][9]string {
			g, _, err := recognizeGrid(tg.img, p, suteme.WithRect(tg.snap.Min.X, tg.snap.Min.Y, tg.snap.Max.X, tg.snap.Max.Y))
			if err != nil {
				return &[9][9]string{} // 1 マスも当たらない
			}
			return g
		}
		res[i] = result{tg.want, read(recognize.NewKNN(MergeSamples(train...))), read(looks[lookOf(e)])}
	})

	type stat struct {
		cells, board, look  int
		boards, groups      map[string]bool
		missBoard, missLook map[string]int
	}
	stats := map[string]*stat{}
	var total [2]EvalMetrics
	n := 0
	for i, r := range res {
		if r.want == nil {
			continue
		}
		n++
		e := h.Entries[i]
		total[0].add(gradeBoard(r.want, r.board))
		total[1].add(gradeBoard(r.want, r.look))
		for y := range 9 {
			for x := range 9 {
				w := r.want[y][x]
				kind := strings.TrimPrefix(w, "-")
				s := stats[kind]
				if s == nil {
					s = &stat{boards: map[string]bool{}, groups: map[string]bool{}, missBoard: map[string]int{}, missLook: map[string]int{}}
					stats[kind] = s
				}
				s.cells++
				s.boards[e.ID], s.groups[lookOf(e)] = true, true
				count := func(got string, ok *int, miss map[string]int) {
					if got == w {
						*ok++
						return
					}
					g := strings.TrimPrefix(got, "-")
					if g == kind {
						g = "逆向き"
					}
					miss[g]++
				}
				count(r.board[y][x], &s.board, s.missBoard)
				count(r.look[y][x], &s.look, s.missLook)
			}
		}
	}
	if n == 0 {
		t.Skip("評価できる局面が無い（評価タブで一度測っておくこと）")
	}
	for i, name := range []string{"局面LOO", "見た目LOO"} {
		m := total[i]
		t.Logf("%s %d 局面: 全マスの誤り %d・駒 %d/%d", name, n, m.Cells-m.OK, m.PieceOK, m.PieceCells)
	}
	kinds := make([]string, 0, len(stats))
	for k := range stats {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		s := stats[k]
		t.Logf("%-5s %5d マス %3d 局面 %2d 束  局面LOO %5d (%.1f%%) %v  見た目LOO %5d (%.1f%%) %v", k, s.cells, len(s.boards), len(s.groups),
			s.board, 100*float64(s.board)/float64(s.cells), s.missBoard, s.look, 100*float64(s.look)/float64(s.cells), s.missLook)
	}
	for i, r := range res {
		if r.want == nil {
			continue
		}
		for y := range 9 {
			for x := range 9 {
				if w := r.want[y][x]; strings.Contains(w, "+") && r.look[y][x] != w {
					t.Logf("成駒の外れ %s [%s] %d%d: %s → 局面LOO %s・見た目LOO %s", h.Entries[i].ID, lookOf(h.Entries[i]), 9-x, y+1, w, r.board[y][x], r.look[y][x])
				}
			}
		}
	}
}
