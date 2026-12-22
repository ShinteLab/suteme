package training

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ShinteLab/suteme"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// TestLookPairs は**局面どうしの助け合い**を全ペアで測って CSV に書き出す（調査用）。
//
//	$env:SUTEME_LOOKPAIRS="pairs.csv"; go test -run TestLookPairs -timeout 3h -v ./training
//
// 1 行は「partner の 1 局面だけを学習データにして target を読んだ成績」。
// 読み方は見た目LOO と同じ（格子線へ寄せた手動座標・`Recognize`）。
// 人が付けた見た目（`HistoryEntry.Look`）を使わずに見た目を束ねられるかを調べる材料で、
// 束ね方そのものは CSV を外で見て決める（`TestLookGroupHoldout` で成績を測る）。
//
// 同じディレクトリに `<名前>.boards.csv`（局面ごとの見た目・出所・登録日時）も書く。
// `SUTEME_LOOKPAIRS_LABELED=1` なら見た目の判定済みの局面だけで測る。
func TestLookPairs(t *testing.T) {
	out := os.Getenv("SUTEME_LOOKPAIRS")
	if out == "" {
		t.Skip("SUTEME_LOOKPAIRS が空なのでスキップ（調査用）")
	}
	if abs, err := filepath.Abs(out); err == nil {
		out = abs
	}
	if !chdirToData(t) {
		t.Fatal("data/history.json が見つかりません")
	}
	labeledOnly := os.Getenv("SUTEME_LOOKPAIRS_LABELED") != ""
	h := loadHistory()

	type board struct {
		e  HistoryEntry
		tg *evalTarget
		kn *recognize.KNN
	}
	var cand []HistoryEntry
	for _, e := range h.Entries {
		if !e.IsVerified() || e.BoardBounds == nil {
			continue
		}
		if labeledOnly && strings.TrimSpace(e.Look) == "" {
			continue
		}
		cand = append(cand, e)
	}
	boards := make([]*board, len(cand))
	start := time.Now()
	parallelIndex(len(cand), runtime.NumCPU(), func(i int) {
		e := cand[i]
		tg, err := loadEvalTarget(e)
		if err != nil {
			return
		}
		s, err := samplesFromHistory(e)
		if err != nil {
			return
		}
		kn := recognize.NewKNN(MergeSamples(s))
		if kn == nil {
			return
		}
		boards[i] = &board{e: e, tg: tg, kn: kn}
	})
	var bs []*board
	for _, b := range boards {
		if b != nil {
			bs = append(bs, b)
		}
	}
	t.Logf("局面 %d（準備 %s）", len(bs), time.Since(start).Round(time.Second))

	// 局面の一覧
	{
		f, err := os.Create(strings.TrimSuffix(out, ".csv") + ".boards.csv")
		if err != nil {
			t.Fatal(err)
		}
		w := csv.NewWriter(f)
		w.Write([]string{"id", "look", "source", "created_at", "want"})
		for _, b := range bs {
			w.Write([]string{b.e.ID, strings.TrimSpace(b.e.Look), b.e.Source, b.e.CreatedAt, gridString(b.tg.want)})
		}
		w.Flush()
		f.Close()
	}

	// target ごとに全 partner を読む。Recognize の中で 81マスが並列になるので、外は控えめに
	n := len(bs)
	rows := make([][]string, n)
	var done int
	var mu sync.Mutex
	start = time.Now()
	parallelIndex(n, max(1, runtime.NumCPU()/4), func(i int) {
		tg := bs[i].tg
		s := tg.snap
		var sb strings.Builder
		for j := range bs {
			if j == i {
				continue
			}
			m := EvalMetrics{Boards: 1, Cells: 81}
			got := ""
			if g, _, err := recognizeGrid(tg.img, recognize.Predictor(bs[j].kn), suteme.WithRect(s.Min.X, s.Min.Y, s.Max.X, s.Max.Y)); err == nil {
				m = gradeBoard(tg.want, g)
				got = gridString(g)
			}
			fmt.Fprintf(&sb, "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%s\n", bs[i].e.ID, bs[j].e.ID,
				m.OK, m.Cells, m.PieceOK, m.PieceCells, m.EmptyAsPiece, m.PieceAsEmpty, m.OrientFlip, m.TypeMiss, got)
		}
		rows[i] = []string{sb.String()}
		mu.Lock()
		done++
		if done%10 == 0 || done == n {
			t.Logf("  %d/%d（%s）", done, n, time.Since(start).Round(time.Second))
		}
		mu.Unlock()
	})

	var sb strings.Builder
	sb.WriteString("target,partner,ok,cells,piece_ok,piece_cells,empty_as_piece,piece_as_empty,orient_flip,type_miss,got\n")
	for _, r := range rows {
		if r != nil {
			sb.WriteString(r[0])
		}
	}
	if err := os.WriteFile(out, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("書き出し: %s", out)
}

// TestLookGroupHoldout は**外から与えた束ね方**で見た目LOO を測る（調査用）。
//
//	$env:SUTEME_LOOKGROUPS="groups.csv"; go test -run TestLookGroupHoldout -timeout 3h -v ./training
//
// groups.csv は `id,group` の 2 列（見出し行あり）。載っている局面だけを学習にも評価にも使う
// （載っていない局面は `holdoutPredictors` の key が空＝飛ばすのと同じ扱い）。
// 人の見た目の名前を group に入れれば評価タブの「見た目LOO」と同じ数字になる。
func TestLookGroupHoldout(t *testing.T) {
	in := os.Getenv("SUTEME_LOOKGROUPS")
	if in == "" {
		t.Skip("SUTEME_LOOKGROUPS が空なのでスキップ（調査用）")
	}
	if abs, err := filepath.Abs(in); err == nil {
		in = abs
	}
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	group := map[string]string{}
	for i, r := range recs {
		if i == 0 || len(r) < 2 {
			continue
		}
		group[r[0]] = strings.TrimSpace(r[1])
	}
	if !chdirToData(t) {
		t.Fatal("data/history.json が見つかりません")
	}
	unseenHoldout(t, loadHistory(), group)
}

// TestMachineLookGroups は評価タブと同じ機械の束ね方で見た目LOO を測る（調査用）。
//
//	$env:SUTEME_LOOKGROUP=1; go test -run TestMachineLookGroups -timeout 3h -v ./training
//
// data/look_pairs.json（局面どうしの助け合いの控え）を作る・使う。続けて、
// 控えから束ね直すと何も測らないこと、1 局面の控えを消すとその局面の組だけを
// 測り直して同じ束になることを確かめる。
func TestMachineLookGroups(t *testing.T) {
	if os.Getenv("SUTEME_LOOKGROUP") == "" {
		t.Skip("SUTEME_LOOKGROUP が空なのでスキップ（調査用）")
	}
	if !chdirToData(t) {
		t.Fatal("data/history.json が見つかりません")
	}
	h := loadHistory()
	start := time.Now()
	g, err := machineLookGroups(h.Entries, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("束 %d / 局面 %d / しきい値 %.3f（校正 %v）/ 測った組 %d（%s）",
		g.Groups, len(g.Group), g.Threshold, g.Calibrated, g.Measured, time.Since(start).Round(time.Second))

	// 控えだけで束ね直せる
	g2, err := machineLookGroups(h.Entries, nil)
	if err != nil {
		t.Fatal(err)
	}
	if g2.Measured != 0 || !reflect.DeepEqual(g.Group, g2.Group) {
		t.Errorf("控えから束ね直すと: 測った組 %d / 同じ束 %v", g2.Measured, reflect.DeepEqual(g.Group, g2.Group))
	}

	// 1 局面の控えを消すと、その局面の組（局面数の 2 倍）だけを測り直す
	var drop string
	for id := range g.Group {
		if drop == "" || id < drop {
			drop = id
		}
	}
	st := loadLookPairs()
	delete(st.Boards, drop)
	if err := writeJSONFile(lookPairsFile, st); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	g3, err := machineLookGroups(h.Entries, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("1 局面（%s）を測り直す: 測った組 %d（%s）", drop, g3.Measured, time.Since(start).Round(time.Second))
	if want := 2 * (len(g.Group) - 1); g3.Measured != want || !reflect.DeepEqual(g.Group, g3.Group) {
		t.Errorf("測り直し: 測った組 %d（期待 %d）/ 同じ束 %v", g3.Measured, want, reflect.DeepEqual(g.Group, g3.Group))
	}

	// 束の中身（人の名前）
	members := map[int][]string{}
	for _, e := range h.Entries {
		if k := g.Group[e.ID]; k > 0 {
			name := strings.TrimSpace(e.Look)
			if name == "" {
				name = "-"
			}
			members[k] = append(members[k], name)
		}
	}
	for k := 1; k <= g.Groups; k++ {
		cnt := map[string]int{}
		for _, n := range members[k] {
			cnt[n]++
		}
		t.Logf("束%d: %d 局面 %v", k, len(members[k]), cnt)
	}

	group := map[string]string{}
	for id, k := range g.Group {
		group[id] = fmt.Sprintf("g%d", k)
	}
	unseenHoldout(t, h, group)
}

// unseenHoldout は与えた束ね方で見た目LOO を測ってログに出す。
func unseenHoldout(t *testing.T, h *HistoryData, group map[string]string) {
	t.Helper()
	keyOf := func(e HistoryEntry) string { return group[e.ID] }
	kns := holdoutPredictors(h.Entries, holdoutSamples(h.Entries, nil), keyOf, nil, "")

	var targets []HistoryEntry
	for _, e := range h.Entries {
		if _, ok := kns[keyOf(e)]; ok && keyOf(e) != "" && e.IsVerified() {
			targets = append(targets, e)
		}
	}
	res := make([]*EvalMetrics, len(targets))
	parallelIndex(len(targets), max(1, runtime.NumCPU()/4), func(i int) {
		e := targets[i]
		tg, err := loadEvalTarget(e)
		if err != nil {
			return
		}
		s := tg.snap
		m := EvalMetrics{}
		if g, _, err := recognizeGrid(tg.img, recognize.Predictor(kns[keyOf(e)]), suteme.WithRect(s.Min.X, s.Min.Y, s.Max.X, s.Max.Y)); err == nil {
			m = gradeBoard(tg.want, g)
		}
		res[i] = &m
	})
	var total EvalMetrics
	for i, m := range res {
		if m == nil {
			continue
		}
		total.add(*m)
		t.Logf("%s [%s]: %d/81 駒 %d/%d", targets[i].ID, keyOf(targets[i]), m.OK, m.PieceOK, m.PieceCells)
	}
	if total.Cells == 0 {
		t.Skip("評価できる局面が無い")
	}
	t.Logf("RESULT 束 %d / 局面 %d: 全マス %.2f%%  駒種 %.2f%%  完全一致 %d  空→駒 %d 駒→空 %d 向き %d 駒種違い %d",
		len(kns), total.Boards, 100*float64(total.OK)/float64(total.Cells),
		100*float64(total.PieceOK)/float64(total.PieceCells), total.BoardsPerfect,
		total.EmptyAsPiece, total.PieceAsEmpty, total.OrientFlip, total.TypeMiss)
}

// gridString は 81マスの表記を段ごとに並べる（空は "."、マスは空白区切り、段は "/"）。
func gridString(g *[9][9]string) string {
	var sb strings.Builder
	for r := 0; r < 9; r++ {
		if r > 0 {
			sb.WriteByte('/')
		}
		for c := 0; c < 9; c++ {
			if c > 0 {
				sb.WriteByte(' ')
			}
			if v := g[r][c]; v == recognize.EmptyLabel || v == "" {
				sb.WriteByte('.')
			} else {
				sb.WriteString(v)
			}
		}
	}
	return sb.String()
}
