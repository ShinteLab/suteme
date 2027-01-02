package training

import (
	"fmt"
	"testing"

	"github.com/ShinteLab/suteme"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// 学習データの集め方を測るテスト（`TestLearningCurve` / `TestSameSourceEffect` /
// `TestVarietyVsThickness` / `TestLookCurve` / `TestNNHoldout`）の共通部分。
//
// **読み方は評価タブと同じにそろえる**（格子線へ寄せた手動座標・`Recognize`）。
// マスごとの読みを別に組むと、盤ごとの空判定の境目などが抜けて本番と違う数字になる。

// measureBoard は測定に使う局面（確認済み・盤面座標あり・束が決まっているもの）。
type measureBoard struct {
	id, name string // name は人が付けた見た目（無ければ ""）
	// group は評価タブの見た目LOO の束。**「初めて見る盤」で外す単位**
	group int
	// unit は人の名前でまとめる前の束。学習に足す「見た目 1 種類」の単位
	// （名前でつなぐと大きい束が 2 つできて、種類の数を刻めない）
	unit    int
	tg      *evalTarget
	samples []recognize.TrainingSample
}

// loadMeasureBoards は局面を読む。束は評価タブの最後の記録（`data/accuracy.json`）と
// 助け合いの控え（`data/look_pairs.json`）から取る（束ね直しは控えを書き換えるため）。
func loadMeasureBoards(t *testing.T) []*measureBoard {
	t.Helper()
	if !chdirToData(t) {
		t.Skip("data/history.json が無いのでスキップ")
	}
	group := map[string]int{}
	var threshold float64
	for _, run := range loadEvalHistory().Runs {
		if run.UnseenGroups == 0 {
			continue
		}
		for _, e := range run.Entries {
			group[e.ID] = e.Group
		}
		threshold = run.UnseenThreshold
		t.Logf("束: %s の記録（%d 束・しきい値 %.3f）", run.CreatedAt, run.UnseenGroups, threshold)
		break
	}

	h := loadHistory()
	samples := holdoutSamples(h.Entries, nil)
	all := make([]*measureBoard, len(h.Entries))
	parallelIndex(len(h.Entries), evalWorkers(), func(i int) {
		e := h.Entries[i]
		if group[e.ID] == 0 || samples[e.ID] == nil {
			return
		}
		if tg, err := loadEvalTarget(e); err == nil {
			all[i] = &measureBoard{id: e.ID, name: e.Look, group: group[e.ID], tg: tg, samples: MergeSamples(samples[e.ID])}
		}
	})
	var bs []*measureBoard
	for _, b := range all {
		if b != nil {
			bs = append(bs, b)
		}
	}
	if len(bs) == 0 {
		t.Skip("測れる局面が無い（評価タブで一度測っておくこと）")
	}

	help := loadLookPairs().Help
	units := completeLinkage(len(bs), func(i, j int) float64 {
		return (help[lookPairKey(bs[i].id, bs[j].id)] + help[lookPairKey(bs[j].id, bs[i].id)]) / 2
	}, threshold)
	for u, g := range units {
		for _, i := range g {
			bs[i].unit = u + 1
		}
	}
	t.Logf("%d 局面 / 外す単位 %d 束 / 足す単位 %d 種類", len(bs), countBy(bs, func(b *measureBoard) int { return b.group }), len(units))
	return bs
}

func countBy(bs []*measureBoard, key func(*measureBoard) int) int {
	seen := map[int]bool{}
	for _, b := range bs {
		seen[key(b)] = true
	}
	return len(seen)
}

// knnOf は局面の学習サンプルをまとめて k-NN を作る。
func knnOf(bs []*measureBoard) *recognize.KNN {
	groups := make([][]recognize.TrainingSample, len(bs))
	for i, b := range bs {
		groups[i] = b.samples
	}
	return recognize.NewKNN(MergeSamples(groups...))
}

// grid は局面を読む。読めなければ 1 マスも当たらない盤を返す。
func (b *measureBoard) grid(p recognize.Predictor) *[9][9]string {
	s := b.tg.snap
	g, _, err := recognizeGrid(b.tg.img, p, suteme.WithRect(s.Min.X, s.Min.Y, s.Max.X, s.Max.Y))
	if err != nil {
		return &[9][9]string{}
	}
	return g
}

// read は局面を読んで採点する。読めなければ 0/81。
func (b *measureBoard) read(p recognize.Predictor) EvalMetrics {
	return gradeBoard(b.tg.want, b.grid(p))
}

func percent(ok, n int) string {
	if n == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(ok)/float64(n))
}

// metricsLine は 1 行の成績（全マス・駒種・誤りの内訳）。
func metricsLine(m EvalMetrics) string {
	return fmt.Sprintf("全マス %s  駒種 %s  (%d 局面ぶん 誤り %d: 駒種違い %d 向き %d 空→駒 %d 駒→空 %d)",
		percent(m.OK, m.Cells), percent(m.PieceOK, m.PieceCells), m.Boards, m.Cells-m.OK,
		m.TypeMiss, m.OrientFlip, m.EmptyAsPiece, m.PieceAsEmpty)
}
