package training

// 合成した盤だけで作った k-NN が、実際に保存してある盤をどこまで読めるかの計測。
//
// **合否は判定しない。** 実データは評価にだけ使い（4 の B・C と教える分を除く）、何も書き込まない。
//
//	SUTEME_SYNTH_DIR      合成データのディレクトリ（学習サーバと同じ data/history.json と data/<id>.png）。無ければスキップ
//	SUTEME_SYNTH_PACK     合成データの代わりに、書き出した入門用モデル（`ExportStarter`。.gz でもよい）をそのまま測る。
//	                      間引きの指定は効かない
//	SUTEME_DATA_DIR       実データのディレクトリ（`chdirToData`）
//	SUTEME_SYNTH_PERCLASS 合成の k-NN を間引く 1 クラスあたりの件数（既定 CompactPerClass。0 で間引かない）
//	SUTEME_SYNTH_KEEP     駒種の比率を保ったまま、この件数まで間引く（SUTEME_SYNTH_PERCLASS=0 と一緒に使う）
//	SUTEME_SYNTH_TEACH=1  「自分の見た目を数局面教える」計測も回す
//	SUTEME_SYNTH_SPLIT    dev なら奇数番・test なら偶数番の見た目だけで測る（描き方の調整は dev だけを見て行い、test は確認に使う）
//	SUTEME_SYNTH_CSV      局面ごとの内訳を書き出す CSV（実データのディレクトリの外）
//
//	go test -run '^TestSynthModel$' -count=1 -timeout 20m -v ./training

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ShinteLab/suteme"
	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// synthBoard は実データの 1 局面分の結果
type synthBoard struct {
	t            *evalTarget
	group        int // 機械で束ねた見た目の番号（0 は束ねられていない）
	manual, auto EvalMetrics
	got          *[9][9]string // 手動座標での認識結果
}

func TestSynthModel(t *testing.T) {
	dir, packDir := os.Getenv("SUTEME_SYNTH_DIR"), os.Getenv("SUTEME_SYNTH_PACK")
	if dir == "" && packDir == "" {
		t.Skip("SUTEME_SYNTH_DIR も SUTEME_SYNTH_PACK も無いのでスキップ")
	}
	perClass := CompactPerClass
	if v := os.Getenv("SUTEME_SYNTH_PERCLASS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			t.Fatalf("SUTEME_SYNTH_PERCLASS: %v", err)
		}
		perClass = n
	}
	// 相対パスは移動する前に解決する
	csvPath := os.Getenv("SUTEME_SYNTH_CSV")
	if csvPath != "" {
		abs, err := filepath.Abs(csvPath)
		if err != nil {
			t.Fatal(err)
		}
		csvPath = abs
	}

	// カレントや実行ファイルの横にある帯・向き照合データ（＝実データ由来）を拾わせない
	suteme.SetStripJudge(nil)
	suteme.SetOrientMatcher(nil)
	t.Cleanup(func() {
		suteme.ResetStripJudge()
		suteme.ResetOrientMatcher()
	})

	start := time.Now()
	var synth []recognize.TrainingSample
	var strips []detect.StripSample
	if packDir != "" {
		perClass = 0
		synth, strips = loadPack(t, packDir)
		t.Logf("書き出したモデル: サンプル %d / 帯 %d（%s）", len(synth), len(strips), time.Since(start).Round(time.Millisecond))
	} else {
		var n int
		synth, strips, n = loadSynth(t, dir)
		t.Logf("合成: %d 局面 / サンプル %d / 帯 %d（%s）", n, len(synth), len(strips), time.Since(start).Round(time.Millisecond))
	}
	t.Logf("合成のクラス別: %s", classCounts(synth))
	if perClass > 0 {
		synth = BuildCompactData(synth, perClass)
		t.Logf("1クラス %d 件に間引き: %d 件 %s", perClass, len(synth), classCounts(synth))
	}
	// 駒種の比率を保った間引き。描いた盤では、件数を駒種ごとに揃えると歩の割合が減り、歩の誤読が増える
	if v := os.Getenv("SUTEME_SYNTH_KEEP"); v != "" && packDir == "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			t.Fatalf("SUTEME_SYNTH_KEEP: %q", v)
		}
		synth = thinKeepRatio(synth, n)
		t.Logf("比率を保って %d 件に間引き: %s", len(synth), classCounts(synth))
	}
	synthKNN := recognize.NewKNN(synth)
	if synthKNN == nil {
		t.Fatal("合成データから k-NN を作れません")
	}

	// ここからは実データ（読むだけ）
	if !chdirToData(t) {
		t.Skip("実データ（data/history.json）が無いのでスキップ")
	}
	realDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if abs, err := filepath.Abs(dir); err == nil && dir != "" {
		if same, err := sameDir(abs, realDir); err == nil && same {
			t.Fatal("合成データと実データが同じディレクトリです")
		}
	}
	if csvPath != "" {
		if rel, err := filepath.Rel(realDir, csvPath); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("SUTEME_SYNTH_CSV は実データのディレクトリの外にしてください: %s", csvPath)
		}
	}

	step := time.Now()
	var entries []HistoryEntry
	for _, e := range loadHistory().Entries {
		if e.IsVerified() && e.BoardBounds != nil && e.Source != synthSource {
			entries = append(entries, e)
		}
	}
	loaded := make([]*evalTarget, len(entries))
	errs := make([]error, len(entries))
	parallelIndex(len(entries), runtime.GOMAXPROCS(0), func(i int) {
		loaded[i], errs[i] = loadEvalTarget(entries[i])
	})
	group, groups := readOnlyLookGroups(t, entries)
	var boards []*synthBoard
	for i, tg := range loaded {
		if errs[i] != nil {
			t.Logf("%s: 読めないので外します: %v", entries[i].ID, errs[i])
			continue
		}
		boards = append(boards, &synthBoard{t: tg, group: group[entries[i].ID]})
	}
	if split := os.Getenv("SUTEME_SYNTH_SPLIT"); split != "" {
		want := map[string]int{"dev": 1, "test": 0}
		rem, ok := want[split]
		if !ok {
			t.Fatalf("SUTEME_SYNTH_SPLIT は dev か test です: %s", split)
		}
		boards = slices.DeleteFunc(boards, func(b *synthBoard) bool { return b.group == 0 || b.group%2 != rem })
	}
	if len(boards) == 0 {
		t.Skip("評価できる実局面がありません")
	}
	t.Logf("実データ: %d 局面 / %d 見た目（読み込み %s）", len(boards), groups, time.Since(step).Round(time.Millisecond))

	// 3a. 手動座標
	step = time.Now()
	parallelIndex(len(boards), evalWorkers(), func(i int) {
		b := boards[i]
		b.manual, b.got = readManual(b.t, synthKNN)
	})
	t.Logf("手動座標の認識 %s", time.Since(step).Round(time.Millisecond))

	// 3b. 自動検出（帯の判定器は合成の盤だけから）
	step = time.Now()
	suteme.SetStripJudge(detect.NewStripJudge(strips))
	parallelIndex(len(boards), evalWorkers(), func(i int) {
		b := boards[i]
		g, dbg, err := recognizeGrid(b.t.img, synthKNN)
		if err == nil && dbg != nil {
			b.auto = gradeBoard(b.t.want, g)
		} else {
			b.auto = missedBoard(b.t.want)
		}
	})
	if packDir != "" {
		logReadTime(t, boards, synthKNN)
	}
	suteme.SetStripJudge(nil)
	t.Logf("自動検出の認識 %s", time.Since(step).Round(time.Millisecond))

	logSynthTotals(t, "手動座標", boards, func(b *synthBoard) EvalMetrics { return b.manual })
	logSynthTotals(t, "自動検出", boards, func(b *synthBoard) EvalMetrics { return b.auto })
	logSynthGroups(t, boards)
	logSynthConfusion(t, boards)
	if csvPath != "" {
		writeSynthCSV(t, csvPath, boards)
	}
	t.Logf("ここまで %s", time.Since(start).Round(time.Millisecond))

	if os.Getenv("SUTEME_SYNTH_TEACH") == "1" {
		step = time.Now()
		teachSynth(t, synth, strips, boards)
		t.Logf("教える計測 %s / 全体 %s", time.Since(step).Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
	}
}

// loadPack は書き出した入門用モデルを読む（.gz でも、そのままでも）。
func loadPack(t *testing.T, dir string) ([]recognize.TrainingSample, []detect.StripSample) {
	t.Helper()
	b, err := readPack(dir)
	if err != nil {
		t.Fatalf("SUTEME_SYNTH_PACK: %v", err)
	}
	return b.samples, b.strips
}

// logReadTime は 1 枚を読む時間（中央値）を出す。40 局面を 1 枚ずつ読む。
func logReadTime(t *testing.T, boards []*synthBoard, p recognize.Predictor) {
	t.Helper()
	n := min(40, len(boards))
	rect, auto := make([]time.Duration, n), make([]time.Duration, n)
	for k := range n {
		b := boards[k*len(boards)/n].t
		s := b.snap
		at := time.Now()
		recognizeGrid(b.img, p, suteme.WithRect(s.Min.X, s.Min.Y, s.Max.X, s.Max.Y))
		rect[k] = time.Since(at)
		at = time.Now()
		recognizeGrid(b.img, p)
		auto[k] = time.Since(at)
	}
	slices.Sort(rect)
	slices.Sort(auto)
	t.Logf("1 枚を読む時間（%d 局面の中央値）: 矩形を渡す %s / 盤を探す %s", n,
		rect[n/2].Round(time.Millisecond), auto[n/2].Round(time.Millisecond))
}

// loadSynth は合成データのディレクトリへ移動して駒と帯のサンプルを作り、元の場所へ戻る。
func loadSynth(t *testing.T, dir string) ([]recognize.TrainingSample, []detect.StripSample, int) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("SUTEME_SYNTH_DIR: %v", err)
	}
	defer func() {
		if err := os.Chdir(wd); err != nil {
			t.Fatal(err)
		}
	}()

	var entries []HistoryEntry
	for _, e := range loadHistory().Entries {
		if e.Source == synthSource && e.IsVerified() {
			entries = append(entries, e)
		}
	}
	if len(entries) == 0 {
		t.Fatalf("%s に source %q の確認済み局面がありません", dir, synthSource)
	}
	per := make([][]recognize.TrainingSample, len(entries))
	strips := make([][]detect.StripSample, len(entries))
	errs := make([]error, len(entries))
	parallelIndex(len(entries), runtime.GOMAXPROCS(0), func(i int) {
		if per[i], errs[i] = samplesFromHistory(entries[i]); errs[i] != nil {
			return
		}
		strips[i], errs[i] = stripSamplesFromHistory(entries[i])
	})
	for i, err := range errs {
		if err != nil {
			t.Fatalf("合成 %s: %v", entries[i].ID, err)
		}
	}
	return MergeSamples(per...), slices.Concat(strips...), len(entries)
}

// readOnlyLookGroups は控え（data/look_pairs.json）にある助け合いだけで見た目を束ねる。
//
// **`machineLookGroups` は足りない組を測って控えを書き換えるので呼ばない。**
// 控えに無い（指紋が変わった）局面は束に入れない（番号 0）。束ね方と番号の振り方は同じ。
func readOnlyLookGroups(t *testing.T, entries []HistoryEntry) (map[string]int, int) {
	t.Helper()
	store := loadLookPairs()
	var bs []HistoryEntry
	for _, e := range entries {
		fp, ok := lookFingerprint(e)
		if !ok || store.Boards[e.ID] != fp {
			continue
		}
		complete := true
		for _, o := range bs {
			_, a := store.Help[lookPairKey(e.ID, o.ID)]
			_, b := store.Help[lookPairKey(o.ID, e.ID)]
			if !a || !b {
				complete = false
				break
			}
		}
		if complete {
			bs = append(bs, e)
		}
	}
	if n := len(entries) - len(bs); n > 0 {
		t.Logf("⚠️ %s に助け合いが揃っていない局面が %d 件あります（束に入れない。学習サーバの評価で測ると埋まる）", lookPairsFile, n)
	}
	sim := func(i, j int) float64 {
		a, b := bs[i].ID, bs[j].ID
		return (store.Help[lookPairKey(a, b)] + store.Help[lookPairKey(b, a)]) / 2
	}
	names := make([]string, len(bs))
	for i, e := range bs {
		names[i] = strings.TrimSpace(e.Look)
	}
	th, calibrated := lookThreshold(len(bs), sim, names)
	groups := mergeByName(completeLinkage(len(bs), sim, th), names)
	sort.SliceStable(groups, func(i, j int) bool {
		if len(groups[i]) != len(groups[j]) {
			return len(groups[i]) > len(groups[j])
		}
		return groups[i][0] < groups[j][0]
	})
	out := map[string]int{}
	for k, g := range groups {
		for _, i := range g {
			out[bs[i].ID] = k + 1
		}
	}
	t.Logf("見た目の束ね: しきい値 %.3f（人の名前から校正=%v）", th, calibrated)
	return out, len(groups)
}

// readManual は格子線へ寄せた手動座標で読んで採点する（`evaluateBoard` の手動と同じ）。
func readManual(tg *evalTarget, p recognize.Predictor) (EvalMetrics, *[9][9]string) {
	s := tg.snap
	g, _, err := recognizeGrid(tg.img, p, suteme.WithRect(s.Min.X, s.Min.Y, s.Max.X, s.Max.Y))
	if err != nil {
		return EvalMetrics{}, nil
	}
	return gradeBoard(tg.want, g), g
}

func classCounts(samples []recognize.TrainingSample) string {
	var n [recognize.NumClasses]int
	for _, s := range samples {
		if s.Label >= 0 && s.Label < len(n) {
			n[s.Label]++
		}
	}
	var out []string
	for c, v := range n {
		label := recognize.EmptyLabel
		if c != recognize.ClassEmpty {
			label = recognize.ClassToBaseLabel(c)
		}
		out = append(out, fmt.Sprintf("%s=%d", label, v))
	}
	return strings.Join(out, " ")
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

func logSynthTotals(t *testing.T, name string, boards []*synthBoard, of func(*synthBoard) EvalMetrics) {
	t.Helper()
	var m EvalMetrics
	var ge78, ge73, lt60 int
	for _, b := range boards {
		v := of(b)
		m.add(v)
		if v.OK >= 78 {
			ge78++
		}
		if v.OK >= 73 {
			ge73++
		}
		if v.OK < 60 {
			lt60++
		}
	}
	t.Logf("【%s】%d 局面: 全マス %d/%d = %.2f%%  駒種まで %d/%d = %.2f%%  完全一致 %d  検出失敗 %d",
		name, m.Boards, m.OK, m.Cells, pct(m.OK, m.Cells), m.PieceOK, m.PieceCells, pct(m.PieceOK, m.PieceCells), m.BoardsPerfect, m.NoBoard)
	t.Logf("  空→駒 %d  駒→空 %d  向き %d  駒種違い %d  /  1局面の正解マス: >=78 が %d, >=73 が %d, <60 が %d",
		m.EmptyAsPiece, m.PieceAsEmpty, m.OrientFlip, m.TypeMiss, ge78, ge73, lt60)
}

// logSynthGroups は見た目ごとの成績を駒の正解率の低い順に出す。
func logSynthGroups(t *testing.T, boards []*synthBoard) {
	t.Helper()
	type row struct {
		g            int
		id           string
		manual, auto EvalMetrics
	}
	rows := map[int]*row{}
	for _, b := range boards {
		r := rows[b.group]
		if r == nil {
			r = &row{g: b.group, id: b.t.entry.ID}
			rows[b.group] = r
		}
		r.id = min(r.id, b.t.entry.ID)
		r.manual.add(b.manual)
		r.auto.add(b.auto)
	}
	var list []*row
	for _, r := range rows {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := pct(list[i].manual.PieceOK, list[i].manual.PieceCells), pct(list[j].manual.PieceOK, list[j].manual.PieceCells)
		if a != b {
			return a < b
		}
		return list[i].g < list[j].g
	})
	t.Logf("見た目ごと（駒の正解率の低い順。束 0 は束ねられていない局面）: 束 / 局面数 / 代表ID / 手動 全マス%% 駒%% / 自動 全マス%% 駒%% 検出失敗")
	for _, r := range list {
		t.Logf("  g%-3d %3d  %s  手動 %6.2f %6.2f / 自動 %6.2f %6.2f %d",
			r.g, r.manual.Boards, r.id, pct(r.manual.OK, r.manual.Cells), pct(r.manual.PieceOK, r.manual.PieceCells),
			pct(r.auto.OK, r.auto.Cells), pct(r.auto.PieceOK, r.auto.PieceCells), r.auto.NoBoard)
	}
}

// logSynthConfusion は手動座標での駒種の取り違えと、駒種ごとの再現率を出す。
func logSynthConfusion(t *testing.T, boards []*synthBoard) {
	t.Helper()
	miss := map[string]int{}
	ok, total := map[string]int{}, map[string]int{}
	for _, b := range boards {
		for r := 0; r < 9; r++ {
			for c := 0; c < 9; c++ {
				w := b.t.want[r][c]
				if w == recognize.EmptyLabel {
					continue
				}
				base := strings.TrimPrefix(w, "-")
				total[base]++
				if b.got == nil {
					continue
				}
				g := b.got[r][c]
				switch {
				case g == w:
					ok[base]++
				case g != recognize.EmptyLabel && strings.HasPrefix(w, "-") == strings.HasPrefix(g, "-"):
					miss[base+"→"+strings.TrimPrefix(g, "-")]++
				}
			}
		}
	}
	keys := make([]string, 0, len(miss))
	for k := range miss {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if miss[keys[i]] != miss[keys[j]] {
			return miss[keys[i]] > miss[keys[j]]
		}
		return keys[i] < keys[j]
	})
	var top []string
	for _, k := range keys[:min(15, len(keys))] {
		top = append(top, fmt.Sprintf("%s %d", k, miss[k]))
	}
	t.Logf("駒種の取り違え 上位（手動座標、正解→認識）: %s", strings.Join(top, ", "))
	var recall []string
	for _, l := range recognize.BaseLabels {
		if l == recognize.EmptyLabel {
			continue
		}
		recall = append(recall, fmt.Sprintf("%s %d/%d=%.1f%%", l, ok[l], total[l], pct(ok[l], total[l])))
	}
	t.Logf("駒種ごとの再現率（手動座標、向きも一致）: %s", strings.Join(recall, ", "))
}

func writeSynthCSV(t *testing.T, path string, boards []*synthBoard) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"id", "group", "manual_ok", "piece_ok", "piece_cells", "empty_as_piece", "piece_as_empty", "orient_flip", "type_miss", "detected", "auto_ok"})
	for _, b := range boards {
		m := b.manual
		rec := []string{b.t.entry.ID}
		for _, v := range []int{b.group, m.OK, m.PieceOK, m.PieceCells, m.EmptyAsPiece, m.PieceAsEmpty, m.OrientFlip, m.TypeMiss} {
			rec = append(rec, strconv.Itoa(v))
		}
		rec = append(rec, strconv.FormatBool(b.auto.NoBoard == 0), strconv.Itoa(b.auto.OK))
		w.Write(rec)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
	t.Logf("CSV: %s", path)

	// 誤ったマスの一覧（どこを直すかを目で見るため）
	f2, err := os.Create(strings.TrimSuffix(path, ".csv") + "_miss.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	w2 := csv.NewWriter(f2)
	w2.Write([]string{"id", "group", "rank", "file", "want", "got", "x1", "y1", "x2", "y2"})
	for _, b := range boards {
		if b.got == nil {
			continue
		}
		s := b.t.snap
		for r := range 9 {
			for c := range 9 {
				if b.t.want[r][c] == b.got[r][c] {
					continue
				}
				rec := []string{b.t.entry.ID, strconv.Itoa(b.group), strconv.Itoa(r), strconv.Itoa(c), b.t.want[r][c], b.got[r][c]}
				for _, v := range []int{s.Min.X, s.Min.Y, s.Max.X, s.Max.Y} {
					rec = append(rec, strconv.Itoa(v))
				}
				w2.Write(rec)
			}
		}
	}
	w2.Flush()
	if err := w2.Error(); err != nil {
		t.Fatal(err)
	}
}

// spread は 0..n-1 から k 個を均等に選ぶ（k <= n）。
func spread(n, k int) []int {
	out := make([]int, k)
	for i := range out {
		out[i] = (2*i + 1) * n / (2 * k)
	}
	return out
}

// teachSynth は「見ている盤を数局面教える」と成績がどう伸びるかを測る（手動座標と自動検出）。
// 帯の判定器も同じ盤から作る（学習サーバが書くものと同じ組み合わせ）。
//
// 6 局面以上ある見た目ごとに、ID 順で均等に 5 局面を教える候補にし、**残りを k に依らず同じ評価対象**にする。
// k 局面はその 5 局面の中からさらに均等に選ぶ。
//
//	A … 合成 + 教えた k 局面
//	B … 教えた k 局面だけ（k>=1）
//	C … 参考。ほかの見た目の実局面すべて（見た目ホールドアウト。合成は混ぜない）
//	D … 合成 + ほかの見た目の実局面すべて（もう大量に教えてあるところへ土台を敷いたとき）
func teachSynth(t *testing.T, synth []recognize.TrainingSample, synthStrips []detect.StripSample, boards []*synthBoard) {
	t.Helper()
	const maxTeach = 5
	ks := []int{0, 1, 2, 3, maxTeach}

	samples := make([][]recognize.TrainingSample, len(boards))
	strips := make([][]detect.StripSample, len(boards))
	parallelIndex(len(boards), runtime.GOMAXPROCS(0), func(i int) {
		s, err := samplesFromHistory(boards[i].t.entry)
		if err != nil {
			t.Logf("%s: サンプル化に失敗: %v", boards[i].t.entry.ID, err)
			return
		}
		samples[i] = s
		if strips[i], err = stripSamplesFromHistory(boards[i].t.entry); err != nil {
			t.Logf("%s: 帯が作れない: %v", boards[i].t.entry.ID, err)
		}
	})

	members := map[int][]int{}
	last := 0
	for i, b := range boards {
		if b.group > 0 {
			members[b.group] = append(members[b.group], i)
			last = max(last, b.group)
		}
	}

	// withSynth なら合成を土台に敷き、train の局面を足して idx の局面を読む
	eval := func(idx []int, withSynth bool, train []int) (manual, auto EvalMetrics) {
		var ss [][]recognize.TrainingSample
		var st []detect.StripSample
		if withSynth {
			ss = append(ss, synth)
		}
		for _, i := range train {
			ss, st = append(ss, samples[i]), append(st, strips[i]...)
		}
		if withSynth {
			st = layStrips(synthStrips, st)
		}
		kn := recognize.NewKNN(MergeSamples(ss...))
		if kn == nil {
			t.Fatal("教える計測: k-NN を作れません")
		}
		suteme.SetStripJudge(detect.NewStripJudge(st))
		defer suteme.SetStripJudge(nil)
		m, a := make([]EvalMetrics, len(idx)), make([]EvalMetrics, len(idx))
		parallelIndex(len(idx), evalWorkers(), func(i int) {
			tg := boards[idx[i]].t
			m[i], _ = readManual(tg, kn)
			if g, dbg, err := recognizeGrid(tg.img, kn); err == nil && dbg != nil {
				a[i] = gradeBoard(tg.want, g)
			} else {
				a[i] = missedBoard(tg.want)
			}
		})
		for i := range idx {
			manual.add(m[i])
			auto.add(a[i])
		}
		return manual, auto
	}

	pooled := map[string]*EvalMetrics{}
	record := func(line *strings.Builder, key string, m, auto EvalMetrics) {
		if pooled[key] == nil {
			pooled[key], pooled[key+"自動"] = &EvalMetrics{}, &EvalMetrics{}
		}
		pooled[key].add(m)
		pooled[key+"自動"].add(auto)
		fmt.Fprintf(line, "  %s %.1f/%.1f", key, pct(m.PieceOK, m.PieceCells), pct(auto.PieceOK, auto.PieceCells))
	}
	used := 0
	for g := 1; g <= last; g++ {
		m := members[g]
		if len(m) < maxTeach+1 {
			continue
		}
		used++
		sort.Slice(m, func(i, j int) bool { return boards[m[i]].t.entry.ID < boards[m[j]].t.entry.ID })
		var teach, rest []int
		for _, p := range spread(len(m), maxTeach) {
			teach = append(teach, m[p])
		}
		for _, i := range m {
			if !slices.Contains(teach, i) {
				rest = append(rest, i)
			}
		}
		line := &strings.Builder{}
		for _, k := range ks {
			var taught []int
			if k > 0 {
				for _, p := range spread(maxTeach, k) {
					taught = append(taught, teach[p])
				}
			}
			m, a := eval(rest, true, taught)
			record(line, fmt.Sprintf("A%d", k), m, a)
			if k > 0 {
				m, a := eval(rest, false, taught)
				record(line, fmt.Sprintf("B%d", k), m, a)
			}
		}
		var others []int
		for i, b := range boards {
			if b.group != g {
				others = append(others, i)
			}
		}
		cm, ca := eval(rest, false, others)
		record(line, "C", cm, ca)
		dm, da := eval(rest, true, others)
		record(line, "D", dm, da)
		t.Logf("  g%d（%d 局面、評価 %d）駒%%（手動/自動）:%s", g, len(m), len(rest), line)
	}
	if used == 0 {
		t.Logf("%d 局面以上の見た目が無いので、教える計測はできません", maxTeach+1)
		return
	}
	show := func(key, name string) {
		if m := pooled[key]; m != nil {
			t.Logf("  %s: 駒 %d/%d = %.2f%%  全マス %d/%d = %.2f%%  完全一致 %d/%d",
				name, m.PieceOK, m.PieceCells, pct(m.PieceOK, m.PieceCells), m.OK, m.Cells, pct(m.OK, m.Cells), m.BoardsPerfect, m.Boards)
			a := pooled[key+"自動"]
			t.Logf("    自動検出: 駒 %.2f%%  全マス %.2f%%  完全一致 %d/%d",
				pct(a.PieceOK, a.PieceCells), pct(a.OK, a.Cells), a.BoardsPerfect, a.Boards)
		}
	}
	t.Logf("教える計測の合算（%d 見た目、評価 %d 局面。上が手動座標）", used, pooled["A0"].Boards)
	for _, k := range ks {
		show(fmt.Sprintf("A%d", k), fmt.Sprintf("A 合成+%d局面", k))
	}
	for _, k := range ks {
		show(fmt.Sprintf("B%d", k), fmt.Sprintf("B %d局面だけ", k))
	}
	show("C", "C ほかの見た目の実局面すべて")
	show("D", "D 合成+ほかの見た目の実局面すべて")
}
