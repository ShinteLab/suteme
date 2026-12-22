package recognize

import "sort"

// k-NN の走査の足切り。
//
// k-NN の時間はほぼ全部が `dist2`（全件の学習データで認識の CPU の 8 割強）。サンプルは
// 1 件ずつ別の `[]float64` なので、走査のたびに飛び飛びのメモリを読むことになる。
// そこで同じ値を**連続した float32**（値は元から float32 の精度に丸めてある。`Quantize`）に
// 並べた控えを持ち、「確実に遠い」と分かる相手をここで捨てる。
//
// **答えは変わらない。** 捨てるのは float32 で測った距離が、丸め誤差より十分に大きい余裕
// （`filterSlackRel` / `filterSlackAbs`）を足した上限を超えた相手だけで、残った相手は
// 今までどおり `dist2` が float64 で測って決める。回帰テストは `TestFastKNNMatchesPlain`。
type distFilter struct {
	v []float32 // サンプル i は v[i*inputSize:(i+1)*inputSize]。次元は perm の順
	// perm は次元を見る順（ばらつきの大きい順）。差が付きやすい次元を先に足すと早く打ち切れる
	perm []int
}

const (
	// 余裕は float32 の足し算の誤差（576 次元で相対 1e-5 程度）より 1 桁以上大きく取る
	filterSlackRel = 1.0001
	filterSlackAbs = 0.01
	// filterBlock は打ち切りを確かめる間隔（次元数）。inputSize を割り切ること
	filterBlock = 64
	// filterVarSamples はばらつきを見積もるのに使うサンプル数の目安
	filterVarSamples = 2000
)

// newDistFilter は samples と同じ並びの控えを作る。
func newDistFilter(samples []TrainingSample) *distFilter {
	f := &distFilter{
		v:    make([]float32, len(samples)*inputSize),
		perm: make([]int, inputSize),
	}
	var sum, sq [inputSize]float64
	n := 0.0
	for i := 0; i < len(samples); i += len(samples)/filterVarSamples + 1 {
		n++
		for j, v := range samples[i].Input {
			sum[j] += v
			sq[j] += v * v
		}
	}
	var variance [inputSize]float64
	for j := range f.perm {
		f.perm[j] = j
		if n > 0 {
			variance[j] = sq[j]/n - (sum[j]/n)*(sum[j]/n)
		}
	}
	sort.SliceStable(f.perm, func(a, b int) bool { return variance[f.perm[a]] > variance[f.perm[b]] })

	for i, s := range samples {
		f.arrange(f.v[i*inputSize:(i+1)*inputSize], s.Input)
	}
	return f
}

func (f *distFilter) arrange(dst []float32, in []float64) {
	for j, p := range f.perm {
		dst[j] = float32(in[p])
	}
}

// query は入力を控えと同じ並びにする。控えが無ければ nil（足切りしない）。
func (f *distFilter) query(in []float64) []float32 {
	if f == nil {
		return nil
	}
	q := make([]float32, inputSize)
	f.arrange(q, in)
	return q
}

// farther は「サンプル i への 2 乗距離は確実に limit 以上」なら true。
// false は「近いかもしれない」（`dist2` で測り直すこと）。
func (f *distFilter) farther(q []float32, i int, limit float64) bool {
	s := f.v[i*inputSize : (i+1)*inputSize]
	lim := float32(limit)*filterSlackRel + filterSlackAbs
	var d float32
	for b := 0; b < inputSize; b += filterBlock {
		x, y := q[b:b+filterBlock], s[b:b+filterBlock]
		var d0, d1, d2, d3 float32 // 4 本に分けて足すと、前の足し算の結果を待たずに済む
		for k := 0; k+3 < filterBlock; k += 4 {
			e0, e1, e2, e3 := x[k]-y[k], x[k+1]-y[k+1], x[k+2]-y[k+2], x[k+3]-y[k+3]
			d0 += e0 * e0
			d1 += e1 * e1
			d2 += e2 * e2
			d3 += e3 * e3
		}
		if d += d0 + d1 + d2 + d3; d > lim {
			return true
		}
	}
	return false
}
