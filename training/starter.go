package training

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// 描いた盤だけの入門用モデル（_docs/starter-model.md）の書き出し。
//
// **配布用の書き出し（`ExportCompactTo`）と違うのは 2 つ。**
//
//   - 学習データのファイルではなく、`_cmd/suteme-synth` が書いた盤（履歴と画像）から直接作る。
//     **描いた盤でない局面が 1 つでも混じっていたら断る** —— 学習データを配ることは盤の画像を
//     配るのとほぼ同じで、公開する入門用モデルに中継やゲームの画面を入れないための関門
//   - 件数は駒種ごとに揃えず、**比率を保って減らす**。描いた盤で揃えると歩の割合が減り、歩の誤読が増える

// synthSource は描いた盤の局面の出所（`HistoryEntry.Source`。`_cmd/suteme-synth` が付ける）
const synthSource = "synth"

// StarterKeep は入門用モデルに残す件数の既定値。
const StarterKeep = 36000

// starterStripBoards は帯の教師データを取る盤の数の上限。
//
// 帯は 1 本が駒のサンプル 4 件分の大きさなので、1200 枚ぶん全部だと駒の学習データより大きくなる（20.3MB）。
// 4 分の 1 にしても 1マス滑りは増えない（_docs/starter-model.md「配る件数」）。
const starterStripBoards = 300

// synthTextPrefix は、駒の形を描かない文字だけの盤の ID の頭（`_cmd/suteme-synth` が付ける）。
const synthTextPrefix = "synth-text-"

// StarterOptions は入門用モデルの書き出しの行き先と形。
type StarterOptions struct {
	// Dir は書き出し先。空なら `dist/`。データディレクトリそのものは断る（ExportOptions.Dir と同じ）。
	Dir string
	// Keep は残す件数の合計（駒種の比率は保つ）。
	Keep int
	// Gzip は `.gz` を付けて圧縮して書く（ExportOptions.Gzip と同じ）。
	Gzip bool
	// Version は入門用モデルの版（`_cmd/starter-model/version`）。記録に残す。0 なら書かない（手元の試作）。
	Version int
}

// ExportStarter は、カレントの描いた盤（`data/history.json` と画像）から入門用モデルを o.Dir に書き出す。
// 帯の判定器の教師データも同じ盤から作る（`starterStripBoards` 枚ぶん）。**ファイル名と記録は配布用の書き出しと同じ**なので、
// 受け取る側の読み方は変わらない（記録の `source` が `synth` になる）。
func ExportStarter(o StarterOptions) ([]ExportedFile, error) {
	if o.Keep <= 0 {
		return nil, fmt.Errorf("残す件数は 1 以上にしてください")
	}
	dir, err := exportDir(o.Dir)
	if err != nil {
		return nil, err
	}
	samples, strips, boards, err := starterSamples()
	if err != nil {
		return nil, err
	}
	kept := thinKeepRatio(samples, o.Keep)
	return writePack(dir, pack{
		samples: kept,
		note: fmt.Sprintf("駒種の認識（k-NN）。描いた盤 %d 枚の %d 件から、駒種の比率を保って %d 件に間引いたもの",
			boards, len(samples), len(kept)),
		strip: func(dst string) (int64, error) { return saveStripDataAs(dst, strips, o.Gzip) },
		info: ExportInfo{
			Keep: o.Keep, Source: synthSource, Version: o.Version,
			From: historyFile, FromSamples: len(samples), Gzip: o.Gzip,
		},
	})
}

// starterSamples はカレントの描いた盤から、駒（すべての盤）と帯（一部の盤）の教師データを作る。
func starterSamples() ([]recognize.TrainingSample, []detect.StripSample, int, error) {
	h := loadHistory()
	if h == nil || len(h.Entries) == 0 {
		return nil, nil, 0, fmt.Errorf("描いた盤がありません（%s。_cmd/suteme-synth の出力先を渡します）", historyFile)
	}
	for _, e := range h.Entries {
		if e.Source != synthSource {
			return nil, nil, 0, fmt.Errorf("描いた盤でない局面が混じっています（入門用モデルには入れられません）: %s（出所 %q）", e.ID, e.Source)
		}
	}
	n := len(h.Entries)
	withStrip := starterStripPicks(h.Entries)
	per := make([][]recognize.TrainingSample, n)
	strips := make([][]detect.StripSample, n)
	errs := make([]error, n)
	parallelIndex(n, runtime.GOMAXPROCS(0), func(i int) {
		if per[i], errs[i] = samplesFromHistory(h.Entries[i]); errs[i] != nil || !withStrip[i] {
			return
		}
		strips[i], errs[i] = stripSamplesFromHistory(h.Entries[i])
	})
	var allStrips []detect.StripSample
	for i, err := range errs {
		if err != nil {
			return nil, nil, 0, fmt.Errorf("%s: %w", h.Entries[i].ID, err)
		}
		allStrips = append(allStrips, strips[i]...)
	}
	return MergeSamples(per...), allStrips, n, nil
}

// starterStripPicks は帯の教師データを取る盤を選ぶ（`starterStripBoards` 枚まで。等間隔）。
//
// **文字だけの盤からは取らない。** 混ぜると、実物の盤で枠が 1マス滑る局面が増える（_docs/starter-model.md「文字だけの盤を足す」）。
func starterStripPicks(entries []HistoryEntry) []bool {
	var from []int
	for i, e := range entries {
		if !strings.HasPrefix(e.ID, synthTextPrefix) {
			from = append(from, i)
		}
	}
	picks := make([]bool, len(entries))
	for k, m := 0, min(len(from), starterStripBoards); k < m; k++ {
		picks[from[k*len(from)/m]] = true
	}
	return picks
}

// thinKeepRatio は駒種の比率を保ったまま、合計 keep 件まで間引く（keep 以下なら全部残す）。
//
// 駒種の中では並びを等分し、**1 区間から 1 件ずつ、位置をずらして選ぶ**。等分なのは盤をまたいで
// 散らすため（`thinByClass` と同じ）。位置をずらすのは、1 マスから 9 通りの切り出し（`shiftOffsets`）が
// 続けて並ぶので、間隔が 9 の倍数になると同じずらし方だけが残るため。選び方は毎回同じ。
func thinKeepRatio(samples []recognize.TrainingSample, keep int) []recognize.TrainingSample {
	if keep <= 0 {
		return nil
	}
	byClass := map[int][]int{}
	total := 0
	for i, s := range samples {
		if s.Label < 0 {
			continue
		}
		byClass[s.Label] = append(byClass[s.Label], i)
		total++
	}
	classes := make([]int, 0, len(byClass))
	for c := range byClass {
		classes = append(classes, c)
	}
	sort.Ints(classes)

	quota := map[int]int{}
	if keep >= total {
		for _, c := range classes {
			quota[c] = len(byClass[c])
		}
	} else {
		// 端数は大きい順に 1 件ずつ配る（合計をちょうど keep にする）
		left := keep
		for _, c := range classes {
			quota[c] = keep * len(byClass[c]) / total
			left -= quota[c]
		}
		order := append([]int(nil), classes...)
		sort.SliceStable(order, func(a, b int) bool {
			return keep*len(byClass[order[a]])%total > keep*len(byClass[order[b]])%total
		})
		for _, c := range order[:left] {
			quota[c]++
		}
	}

	out := make([]recognize.TrainingSample, 0, min(keep, total))
	for _, c := range classes {
		idx, q := byClass[c], quota[c]
		r := rand.New(rand.NewPCG(1, uint64(c)))
		for k := range q {
			lo, hi := k*len(idx)/q, (k+1)*len(idx)/q
			out = append(out, samples[idx[lo+r.IntN(hi-lo)]])
		}
	}
	return out
}

// saveStripDataAs は帯の教師データを書く。gz なら圧縮して書く。書いた大きさを返す。
func saveStripDataAs(dst string, strips []detect.StripSample, gz bool) (int64, error) {
	if !gz {
		if err := detect.SaveStripData(dst, strips); err != nil {
			return 0, err
		}
		return fileSize(dst), nil
	}
	raw := filepath.Join(filepath.Dir(dst), filepath.Base(dst)+".raw")
	if err := detect.SaveStripData(raw, strips); err != nil {
		return 0, err
	}
	defer os.Remove(raw)
	return copyFileAs(raw, dst, true)
}
