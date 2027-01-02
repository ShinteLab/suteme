package training

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/ShinteLab/suteme/internal/recognize"
)

// TestStarterLay は、入門用モデル（描いた盤）を実局面の学習データの下に敷くと読みが良くなるかを、
// **駒種ごとに**測る（`starter/` に置いて学習し直したときと同じ混ぜ方）。合否判定なし。
//
//	$env:SUTEME_SLOW=1; $env:SUTEME_STARTER_PACK="<書き出した一式>"; go test -run TestStarterLay -timeout 3h -v ./training
//
// `SUTEME_STARTER_COMPACT=1` を足すと、配布用に間引いたもの（`BuildCompactData`）どうしを比べる。
//
// 手動座標で読む。盤の縁の帯は、実局面が 10 を超えれば土台のものを使わない（`starterStripUntil`）ので、
// 検出の成績は敷いても変わらない。
func TestStarterLay(t *testing.T) {
	requireSlow(t)
	dir := os.Getenv("SUTEME_STARTER_PACK")
	if dir == "" {
		t.Skip("SUTEME_STARTER_PACK が無いのでスキップ")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := readPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	var promoted []recognize.TrainingSample
	for _, s := range pack.samples {
		if s.Label != recognize.ClassEmpty && strings.HasPrefix(recognize.ClassToLabel(s.Label), "+") {
			promoted = append(promoted, s)
		}
	}
	t.Logf("土台 %d 件: %s", len(pack.samples), classCounts(pack.samples))

	bs := loadMeasureBoards(t)
	type arm struct {
		name string
		make func(real []recognize.TrainingSample) []recognize.TrainingSample
	}
	lay := func(base []recognize.TrainingSample, perClass int) func([]recognize.TrainingSample) []recognize.TrainingSample {
		return func(real []recognize.TrainingSample) []recognize.TrainingSample {
			all := real
			if base != nil {
				all = MergeSamples(base, real)
			}
			if perClass > 0 {
				all = BuildCompactData(all, perClass)
			}
			return all
		}
	}
	arms := []arm{{"実局面だけ", lay(nil, 0)}, {"土台を敷く", lay(pack.samples, 0)}, {"土台の成駒だけ敷く", lay(promoted, 0)}}
	if os.Getenv("SUTEME_STARTER_COMPACT") != "" {
		arms = []arm{
			{"実局面だけを間引く（4000）", lay(nil, 4000)},
			{"土台を敷いて間引く（4000）", lay(pack.samples, 4000)},
			{"土台を敷いて間引く（6000）", lay(pack.samples, 6000)},
		}
	}

	// 敷くと学習データが増えるぶん、読むのが遅くなる
	boards := make([]*synthBoard, len(bs))
	all := make([][]recognize.TrainingSample, len(bs))
	for i, b := range bs {
		boards[i], all[i] = &synthBoard{t: b.tg}, b.samples
	}
	for _, arm := range arms {
		kn := recognize.NewKNN(arm.make(MergeSamples(all...)))
		t.Logf("%s: %d 件", arm.name, kn.Len())
		logReadTime(t, boards, kn)
	}

	byGroup := map[int][]int{}
	for i, b := range bs {
		byGroup[b.group] = append(byGroup[b.group], i)
	}
	var tasks [2][][]int // 一緒に学習から外す局面
	for i := range bs {
		tasks[0] = append(tasks[0], []int{i})
	}
	for g := 1; g <= len(bs); g++ {
		if byGroup[g] != nil {
			tasks[1] = append(tasks[1], byGroup[g])
		}
	}

	type grid = [9][9]string
	for mode, name := range []string{"局面LOO", "見た目LOO"} {
		res := make([][]*grid, len(arms))
		for a := range res {
			res[a] = make([]*grid, len(bs))
		}
		parallelIndex(len(tasks[mode]), evalWorkers(), func(k int) {
			out := map[int]bool{}
			for _, i := range tasks[mode][k] {
				out[i] = true
			}
			var groups [][]recognize.TrainingSample
			for i, b := range bs {
				if !out[i] {
					groups = append(groups, b.samples)
				}
			}
			real := MergeSamples(groups...)
			for a, arm := range arms {
				kn := recognize.NewKNN(arm.make(real))
				var wg sync.WaitGroup
				sem := make(chan struct{}, 4)
				for i := range out {
					wg.Add(1)
					sem <- struct{}{}
					go func() {
						defer wg.Done()
						res[a][i] = bs[i].grid(kn)
						<-sem
					}()
				}
				wg.Wait()
			}
		})

		t.Logf("=== %s ===", name)
		for a, arm := range arms {
			var total EvalMetrics
			var fixed, broken, better, worse int
			byGroup := map[string]int{} // 束ごとの誤りの増減
			for i, b := range bs {
				m, before := gradeBoard(b.tg.want, res[a][i]), gradeBoard(b.tg.want, res[0][i])
				total.add(m)
				if m.OK > before.OK {
					better++
				} else if m.OK < before.OK {
					worse++
				}
				if d := before.OK - m.OK; d != 0 {
					byGroup[fmt.Sprintf("束 %d", b.group)] += d
				}
				for r := range 9 {
					for c := range 9 {
						w := b.tg.want[r][c]
						was, now := res[0][i][r][c] == w, res[a][i][r][c] == w
						if now && !was {
							fixed++
						} else if was && !now {
							broken++
						}
					}
				}
			}
			t.Logf("%s: %s", arm.name, metricsLine(total))
			if a > 0 {
				t.Logf("  直る %d マス・壊す %d マス / 良くなる %d 局面・悪くなる %d 局面 / 誤りの増減 %v", fixed, broken, better, worse, byGroup)
			}
		}

		// 駒種ごと（正解がその駒種のマスのうち読めた数と、外れた先）
		cells := map[string]int{}
		ok := make([]map[string]int, len(arms))
		miss := make([]map[string]map[string]int, len(arms))
		for a := range arms {
			ok[a], miss[a] = map[string]int{}, map[string]map[string]int{}
			for i, b := range bs {
				for r := range 9 {
					for c := range 9 {
						w, g := b.tg.want[r][c], res[a][i][r][c]
						kind := strings.TrimPrefix(w, "-")
						if a == 0 {
							cells[kind]++
						}
						if w == g {
							ok[a][kind]++
							continue
						}
						if miss[a][kind] == nil {
							miss[a][kind] = map[string]int{}
						}
						if g = strings.TrimPrefix(g, "-"); g == kind {
							g = "逆向き"
						}
						miss[a][kind][g]++
					}
				}
			}
		}
		kinds := make([]string, 0, len(cells))
		for k := range cells {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		var promo [3]int // 成駒の合計
		promoCells := 0
		for _, k := range kinds {
			line := fmt.Sprintf("%-5s %5d マス", k, cells[k])
			for a := range arms {
				line += fmt.Sprintf("  | %5d (%s) %v", ok[a][k], percent(ok[a][k], cells[k]), miss[a][k])
				if strings.HasPrefix(k, "+") {
					promo[a] += ok[a][k]
				}
			}
			if strings.HasPrefix(k, "+") {
				promoCells += cells[k]
			}
			t.Log(line)
		}
		t.Logf("成駒の合計 %d マス: %d (%s) | %d (%s) | %d (%s)", promoCells,
			promo[0], percent(promo[0], promoCells), promo[1], percent(promo[1], promoCells), promo[2], percent(promo[2], promoCells))
	}
}
