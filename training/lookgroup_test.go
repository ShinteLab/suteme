package training

import (
	"reflect"
	"testing"

	"github.com/ShinteLab/suteme/internal/recognize"
)

// 完全連結は「束のどの 2 つを取ってもしきい値以上」のものだけを束ねる。
// 単連結なら A-B・B-C の連鎖で A と C も同じ束になるが、ここではならない。
func TestCompleteLinkageDoesNotChain(t *testing.T) {
	m := [][]float64{
		{1, 0.95, 0.10, 0.00},
		{0.95, 1, 0.92, 0.00},
		{0.10, 0.92, 1, 0.00},
		{0.00, 0.00, 0.00, 1},
	}
	sim := func(i, j int) float64 { return m[i][j] }
	got := completeLinkage(4, sim, 0.9)
	want := [][]int{{0, 1}, {2}, {3}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("completeLinkage = %v, want %v", got, want)
	}
	if got := completeLinkage(4, sim, 0.05); !reflect.DeepEqual(got, [][]int{{0, 1, 2}, {3}}) {
		t.Errorf("低いしきい値 = %v", got)
	}
}

// 人が同じ名前を付けた局面は、機械が別の束にしても同じ束にまとめる。
func TestMergeByName(t *testing.T) {
	groups := [][]int{{0, 1}, {2}, {3}, {4}}
	names := []string{"A", "", "A", "", "B"}
	got := mergeByName(groups, names)
	want := [][]int{{0, 1, 2}, {3}, {4}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mergeByName = %v, want %v", got, want)
	}
}

// 採点するのは相手の盤にある駒種のマスだけ。向き（"-"）は問わない。
func TestLookHelpScoresOnlySharedTypes(t *testing.T) {
	var want, got [9][9]string
	for r := range want {
		for c := range want[r] {
			want[r][c], got[r][c] = recognize.EmptyLabel, recognize.EmptyLabel
		}
	}
	want[0][0], got[0][0] = "-P", "-P" // 相手にある（先手の歩）→ 正解
	want[0][1], got[0][1] = "P", "S"   // 相手にある → 誤り
	want[0][2], got[0][2] = "R", "B"   // 相手に無い → 採点しない
	got[5][5] = "G"                    // 空のマスは採点しない
	types := map[string]bool{"P": true}
	if h := lookHelp(&want, &got, types); h != 0.5 {
		t.Errorf("lookHelp = %v, want 0.5", h)
	}
	if h := lookHelp(&want, nil, types); h != 0 {
		t.Errorf("読めなかったときは 0: %v", h)
	}
	if h := lookHelp(&want, &got, map[string]bool{"K": true}); h != 0 {
		t.Errorf("採点できるマスが無ければ 0: %v", h)
	}
	if !reflect.DeepEqual(pieceTypes(&want), map[string]bool{"P": true, "R": true}) {
		t.Errorf("pieceTypes = %v", pieceTypes(&want))
	}
}

// しきい値は同じ名前どうしの助け合いの 5% 点。組が足りなければ既定値。
func TestLookThreshold(t *testing.T) {
	sim := func(i, j int) float64 { return 0.5 + 0.01*float64(i+j) }
	if v, ok := lookThreshold(3, sim, []string{"A", "A", ""}); ok || v != lookGroupFallback {
		t.Errorf("組が足りないとき = %v %v", v, ok)
	}
	names := make([]string, 8)
	for i := range names {
		names[i] = "A" // 28 組
	}
	v, ok := lookThreshold(8, sim, names)
	if !ok {
		t.Fatal("校正されていない")
	}
	// 28 組の最小は (0,1) = 0.51。5% 点は int(0.05*27)=1 番目 = (0,2) = 0.52
	if v != 0.52 {
		t.Errorf("lookThreshold = %v, want 0.52", v)
	}
}
