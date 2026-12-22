package training

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ShinteLab/suteme"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// 機械で束ねる「見た目」（初めて見る盤の物差し）。
//
// **見た目ホールドアウトは「同じ盤」を丸ごと学習から外して測る。** 何を同じ盤とみなすかを
// 人に決めさせていたが（見た目タブ）、名前を付ける作業が 8 月から止まり、名前の無い局面は
// 学習にも評価にも入らなくなっていた。ここでは**局面どうしの助け合い**で機械が束ねる。
//
//	助け合い … 相手の 1 局面だけを学習データにして読んだときの駒の一致率（`lookHelp`）
//	束ね方   … 両向きの平均が しきい値 以上のものを完全連結で束ねる（`completeLinkage`）
//	しきい値 … 人が同じ名前を付けた局面どうしの助け合いの 5% 点（`lookThreshold`）
//
// 実測（2026-12-05、247 局面。`_docs/look-holdout.md`）: 判定済み 83 局面だけで束ねると
// 人の名前と同じ大きさの数字が出て、同じ画面の別対局まで束ねるぶん人の名前より厳しい。
//
// **人が付けた名前（`HistoryEntry.Look`）は消さずに使う。** しきい値の校正と、同じ名前の
// 局面を同じ束にまとめること（機械だけだと名前の束を割り、初見の成績が約 1pt 甘く出る）。
// 新しく名前を付ける必要は無い。

const (
	lookPairsFile = "data/look_pairs.json"
	// lookPairsVersion は助け合いの測り方の版。採点の仕方を変えたら上げる
	// （学習データの版 `dataFile` が変わったときも測り直す）
	lookPairsVersion = 1
	// lookGroupQuantile は「同じ名前どうしの助け合い」の何 % 点をしきい値にするか
	lookGroupQuantile = 0.05
	// lookGroupMinNamedPairs より同じ名前の組が少なければ lookGroupFallback を使う
	lookGroupMinNamedPairs = 20
	// lookGroupFallback は人の名前が足りないときのしきい値（2026-12-05 の実測の 5% 点）
	lookGroupFallback = 0.88
)

// lookPairStore は局面どうしの助け合いの控え（data/look_pairs.json）。
//
// **全組を測ると局面数の 2 乗に比例する**（247 局面で約 6 万回の認識・8 分）。
// 局面の指紋（画像・盤面座標・正解の盤面）が変わっていない組は測り直さないので、
// 1 局面足したときに走るのはその局面の組（局面数の 2 倍）だけ。
type lookPairStore struct {
	Version string `json:"version"`
	// Boards は局面 ID → 指紋
	Boards map[string]string `json:"boards"`
	// Help は "target partner" → 助け合い（0.0〜1.0）
	Help map[string]float64 `json:"help"`
}

var lookPairsMu sync.Mutex

func lookPairsVersionString() string {
	return fmt.Sprintf("%s/pairs%d", dataFile, lookPairsVersion)
}

func lookPairKey(target, partner string) string { return target + " " + partner }

// lookFingerprint は局面の指紋。画像の更新時刻・大きさ・盤面座標・正解の盤面の
// どれかが変われば、その局面が関わる組を測り直す。
func lookFingerprint(e HistoryEntry) (string, bool) {
	if e.BoardBounds == nil {
		return "", false
	}
	st, err := os.Stat(filepath.Join(dataDir, e.ID+".png"))
	if err != nil {
		return "", false
	}
	b := e.BoardBounds
	board := ""
	if f := strings.Fields(e.SFEN); len(f) > 0 {
		board = f[0]
	}
	return fmt.Sprintf("%d/%d/%d,%d,%d,%d/%s", st.ModTime().UnixNano(), st.Size(),
		b.X1, b.Y1, b.X2, b.Y2, board), true
}

func loadLookPairs() *lookPairStore {
	s := &lookPairStore{}
	if b, err := os.ReadFile(lookPairsFile); err == nil {
		if err := json.Unmarshal(b, s); err != nil {
			logger().Warn("look_pairs.json を読めないので測り直します", "err", err)
			s = &lookPairStore{}
		}
	}
	if s.Version != lookPairsVersionString() {
		s = &lookPairStore{Version: lookPairsVersionString()}
	}
	if s.Boards == nil {
		s.Boards = map[string]string{}
	}
	if s.Help == nil {
		s.Help = map[string]float64{}
	}
	return s
}

// pieceTypes は盤にある駒種（向きは問わない。"+P" と "P" は別）。
func pieceTypes(g *[9][9]string) map[string]bool {
	out := map[string]bool{}
	for r := range g {
		for _, v := range g[r] {
			if v != recognize.EmptyLabel && v != "" {
				out[strings.TrimPrefix(v, "-")] = true
			}
		}
	}
	return out
}

// lookHelp は相手の局面で学習して target を読んだ結果を採点する。
//
// **採点するのは target の駒のうち、相手の局面にある駒種のマスだけ。**
// 相手に無い駒種は原理的に読めないので、駒マス全部で採点すると
// 「盤が似ているか」より「同じ駒種がそろっているか」が混ざる。
// 採点できるマスが無ければ 0。
func lookHelp(want, got *[9][9]string, partnerTypes map[string]bool) float64 {
	ok, n := 0, 0
	for r := 0; r < 9; r++ {
		for c := 0; c < 9; c++ {
			w := want[r][c]
			if w == recognize.EmptyLabel || !partnerTypes[strings.TrimPrefix(w, "-")] {
				continue
			}
			n++
			if got != nil && got[r][c] == w {
				ok++
			}
		}
	}
	if n == 0 {
		return 0
	}
	return float64(ok) / float64(n)
}

// LookGrouping は機械で束ねた結果。
type LookGrouping struct {
	// Group は局面 ID → 束の番号（1 始まり。大きい束から）
	Group map[string]int
	// Groups は束の数
	Groups int
	// Threshold は束ねたしきい値。Calibrated なら人の名前から取った値
	Threshold  float64
	Calibrated bool
	// Measured は今回新たに測った組の数（0 なら控えだけで済んだ）
	Measured int
}

// machineLookGroups は確認済みで盤面座標のある局面を機械で束ねる。
// 足りない組の助け合いを測って控え（data/look_pairs.json）に足してから束ねる。
// 進み具合は job に出す（数えるのは組。局面ごとに足りない組の数が大きく違うので）
func machineLookGroups(entries []HistoryEntry, job *progressJob) (*LookGrouping, error) {
	lookPairsMu.Lock()
	defer lookPairsMu.Unlock()

	type board struct {
		e  HistoryEntry
		fp string
	}
	var bs []board
	for _, e := range entries {
		if !e.IsVerified() {
			continue
		}
		if fp, ok := lookFingerprint(e); ok {
			bs = append(bs, board{e, fp})
		}
	}
	store := loadLookPairs()

	// 指紋が変わった・消えた局面の組は捨てる
	live := map[string]bool{}
	for _, b := range bs {
		live[b.e.ID] = true
		if old, ok := store.Boards[b.e.ID]; ok && old != b.fp {
			delete(store.Boards, b.e.ID)
		}
	}
	for id := range store.Boards {
		if !live[id] {
			delete(store.Boards, id)
		}
	}
	for k := range store.Help {
		t, p, _ := strings.Cut(k, " ")
		if _, ok := store.Boards[t]; !ok {
			delete(store.Help, k)
			continue
		}
		if _, ok := store.Boards[p]; !ok {
			delete(store.Help, k)
		}
	}

	// 足りない組（指紋が控えに無い局面が関わる組）
	missing := map[string][]string{} // target → partners
	needKNN := map[string]bool{}
	for _, a := range bs {
		for _, b := range bs {
			if a.e.ID == b.e.ID {
				continue
			}
			if _, ok := store.Help[lookPairKey(a.e.ID, b.e.ID)]; ok {
				continue
			}
			missing[a.e.ID] = append(missing[a.e.ID], b.e.ID)
			needKNN[b.e.ID] = true
		}
	}

	total := 0
	for _, ps := range missing {
		total += len(ps)
	}
	job.setPhase(phaseEvalLook, total)
	measured := 0
	if len(missing) > 0 {
		start := time.Now()
		byID := map[string]HistoryEntry{}
		for _, b := range bs {
			byID[b.e.ID] = b.e
		}
		// 相手ごとの k-NN と、相手の盤にある駒種
		type partner struct {
			kn    *recognize.KNN
			types map[string]bool
		}
		pids := make([]string, 0, len(needKNN))
		for id := range needKNN {
			pids = append(pids, id)
		}
		sort.Strings(pids)
		parts := make([]*partner, len(pids))
		parallelIndex(len(pids), runtime.NumCPU(), func(i int) {
			e := byID[pids[i]]
			want, err := boardGrid(e.SFEN)
			if err != nil {
				return
			}
			s, err := samplesFromHistory(e)
			if err != nil {
				return
			}
			if kn := recognize.NewKNN(MergeSamples(s)); kn != nil {
				parts[i] = &partner{kn: kn, types: pieceTypes(want)}
			}
		})
		pmap := map[string]*partner{}
		for i, id := range pids {
			if parts[i] != nil {
				pmap[id] = parts[i]
			}
		}

		tids := make([]string, 0, len(missing))
		for id := range missing {
			tids = append(tids, id)
		}
		sort.Strings(tids)
		logger().Info("look: 局面どうしの助け合いを測ります", "pairs", total, "targets", len(tids))

		var mu sync.Mutex
		done := 0
		failed := map[string]bool{}
		// Recognize の中で 81マスが並列になるので、外は控えめに
		parallelIndex(len(tids), max(1, runtime.NumCPU()/4), func(i int) {
			tid := tids[i]
			tg, err := loadEvalTarget(byID[tid])
			if err != nil {
				mu.Lock()
				failed[tid] = true
				mu.Unlock()
				return
			}
			s := tg.snap
			res := map[string]float64{}
			for _, pid := range missing[tid] {
				job.step()
				p := pmap[pid]
				if p == nil {
					continue
				}
				g, _, err := recognizeGrid(tg.img, recognize.Predictor(p.kn), suteme.WithRect(s.Min.X, s.Min.Y, s.Max.X, s.Max.Y))
				if err != nil {
					g = nil
				}
				res[lookPairKey(tid, pid)] = lookHelp(tg.want, g, p.types)
			}
			mu.Lock()
			for k, v := range res {
				store.Help[k] = v
			}
			measured += len(res)
			done++
			if done%20 == 0 || done == len(tids) {
				logger().Info(fmt.Sprintf("look: %d/%d 局面（%s）", done, len(tids), time.Since(start).Round(time.Second)))
			}
			mu.Unlock()
		})

		// 読めなかった局面（画像・SFEN が壊れている）は束ねる対象から外す
		kept := bs[:0]
		for _, b := range bs {
			if failed[b.e.ID] {
				continue
			}
			if needKNN[b.e.ID] && pmap[b.e.ID] == nil {
				continue
			}
			kept = append(kept, b)
		}
		bs = kept
		for _, b := range bs {
			store.Boards[b.e.ID] = b.fp
		}
		if err := writeJSONFile(lookPairsFile, store); err != nil {
			logger().Warn("look_pairs.json を保存できませんでした", "err", err)
		}
	}

	n := len(bs)
	sim := func(i, j int) float64 {
		a, b := bs[i].e.ID, bs[j].e.ID
		return (store.Help[lookPairKey(a, b)] + store.Help[lookPairKey(b, a)]) / 2
	}
	names := make([]string, n)
	for i, b := range bs {
		names[i] = strings.TrimSpace(b.e.Look)
	}
	t, calibrated := lookThreshold(n, sim, names)
	groups := completeLinkage(n, sim, t)
	groups = mergeByName(groups, names)

	// 大きい束から番号を振る（同じ大きさなら先に出てくる局面の順）
	sort.SliceStable(groups, func(i, j int) bool {
		if len(groups[i]) != len(groups[j]) {
			return len(groups[i]) > len(groups[j])
		}
		return groups[i][0] < groups[j][0]
	})
	out := &LookGrouping{Group: map[string]int{}, Groups: len(groups), Threshold: t, Calibrated: calibrated, Measured: measured}
	for k, g := range groups {
		for _, i := range g {
			out.Group[bs[i].e.ID] = k + 1
		}
	}
	return out, nil
}

// lookThreshold は人が同じ名前を付けた局面どうしの助け合いの lookGroupQuantile 点を返す。
// 同じ名前の組が lookGroupMinNamedPairs に満たなければ lookGroupFallback。
func lookThreshold(n int, sim func(i, j int) float64, names []string) (float64, bool) {
	var same []float64
	for i := 0; i < n; i++ {
		if names[i] == "" {
			continue
		}
		for j := i + 1; j < n; j++ {
			if names[j] == names[i] {
				same = append(same, sim(i, j))
			}
		}
	}
	if len(same) < lookGroupMinNamedPairs {
		return lookGroupFallback, false
	}
	sort.Float64s(same)
	return same[int(lookGroupQuantile*float64(len(same)-1))], true
}

// completeLinkage は 0..n-1 を完全連結で束ねる。束のどの 2 つを取っても sim が t 以上の
// ものだけを束ねる（単連結だと「A と B が近い、B と C が近い」の連鎖で別の盤まで流れ込む）。
// 返す束の中の番号は昇順。
func completeLinkage(n int, sim func(i, j int) float64, t float64) [][]int {
	d := make([][]float64, n)
	for i := range d {
		d[i] = make([]float64, n)
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			v := sim(i, j)
			d[i][j], d[j][i] = v, v
		}
	}
	groups := make([][]int, n)
	alive := make([]bool, n)
	for i := range groups {
		groups[i] = []int{i}
		alive[i] = true
	}
	for {
		best, bi, bj := -1.0, -1, -1
		for i := 0; i < n; i++ {
			if !alive[i] {
				continue
			}
			for j := i + 1; j < n; j++ {
				if alive[j] && d[i][j] > best {
					best, bi, bj = d[i][j], i, j
				}
			}
		}
		if bi < 0 || best < t {
			break
		}
		groups[bi] = append(groups[bi], groups[bj]...)
		alive[bj] = false
		for k := 0; k < n; k++ {
			if alive[k] && k != bi {
				v := min(d[bi][k], d[bj][k])
				d[bi][k], d[k][bi] = v, v
			}
		}
	}
	var out [][]int
	for i := range groups {
		if alive[i] {
			g := groups[i]
			sort.Ints(g)
			out = append(out, g)
		}
	}
	return out
}

// mergeByName は人が同じ名前を付けた局面を含む束をまとめる。
// 同じ対局・同じ画面の局面が別の束に分かれると、片方が学習に残って初見の成績が甘く出る。
func mergeByName(groups [][]int, names []string) [][]int {
	parent := make([]int, len(groups))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	first := map[string]int{}
	for gi, g := range groups {
		for _, i := range g {
			if names[i] == "" {
				continue
			}
			if o, ok := first[names[i]]; ok {
				if a, b := find(o), find(gi); a != b {
					parent[b] = a
				}
			} else {
				first[names[i]] = gi
			}
		}
	}
	merged := map[int][]int{}
	var order []int
	for gi, g := range groups {
		r := find(gi)
		if _, ok := merged[r]; !ok {
			order = append(order, r)
		}
		merged[r] = append(merged[r], g...)
	}
	out := make([][]int, 0, len(order))
	for _, r := range order {
		g := merged[r]
		sort.Ints(g)
		out = append(out, g)
	}
	return out
}

// parallelIndex は 0..n-1 を workers 本で回す。
func parallelIndex(n, workers int, f func(i int)) {
	ch := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := range ch {
				f(i)
			}
		})
	}
	for i := range n {
		ch <- i
	}
	close(ch)
	wg.Wait()
}
