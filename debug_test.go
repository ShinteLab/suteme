package suteme

import (
	"strings"
	"testing"

	"github.com/ShinteLab/suteme/internal/recognize"
	"github.com/ShinteLab/suteme/internal/testutil"
)

// Debug が「盤面と判定した矩形・その決め方・使った推論器・マスごとの結果」を
// 揃えて返すこと。呼び出し側はこれだけで座標の問題か認識器の問題かを切り分ける。
func TestRecognizeDebug(t *testing.T) {
	img := testutil.MakeBoardImage([]testutil.Piece{
		{Row: 2, Col: 3, Gote: true},
		{Row: 6, Col: 5},
	})
	p := &testutil.StubPredictor{Class: recognize.LabelToClass("K")}

	r, err := Recognize(img, WithPredictor(p))
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	d := r.Debug
	if d == nil {
		t.Fatal("Debug が nil")
	}
	if d.Region.Empty() {
		t.Error("Region が空")
	}
	if d.ImageBounds != img.Bounds() {
		t.Errorf("ImageBounds = %v, want %v", d.ImageBounds, img.Bounds())
	}
	if d.Confidence != r.Confidence {
		t.Errorf("Confidence = %v, want %v", d.Confidence, r.Confidence)
	}
	if d.RegionSource != RegionFromDetect && d.RegionSource != RegionFromWholeImage {
		t.Errorf("RegionSource = %q", d.RegionSource)
	}
	if d.BoardColor != testutil.BoardV {
		t.Errorf("BoardColor = %d, want %d", d.BoardColor, testutil.BoardV)
	}
	if len(d.Cells) != 81 {
		t.Fatalf("len(Cells) = %d, want 81", len(d.Cells))
	}

	// 駒のあるマスは分類・駒種・確信度が入り、空マスは Class = -1 のまま
	gote := d.Cell(2, 3)
	if gote.Category != CellPieceDown || gote.Piece != "k" {
		t.Errorf("(2,3) = %+v, want 後手の k", *gote)
	}
	if gote.Class != recognize.LabelToClass("K") || gote.Confidence != 1.0 {
		t.Errorf("(2,3) の推論結果 = class %d conf %v", gote.Class, gote.Confidence)
	}
	if sente := d.Cell(6, 5); sente.Category != CellPieceUp || sente.Piece != "K" {
		t.Errorf("(6,5) = %+v, want 先手の K", *sente)
	}
	empty := d.Cell(0, 0)
	if empty.Category != CellEmpty || empty.Piece != "" || empty.Class != -1 {
		t.Errorf("(0,0) = %+v, want 空マス", *empty)
	}
	if empty.Rect != d.Cells[0].Rect || empty.Rect.Empty() {
		t.Errorf("(0,0) の Rect = %v", empty.Rect)
	}
	if d.Cell(9, 0) != nil || d.Cell(-1, 0) != nil {
		t.Error("範囲外の Cell が nil でない")
	}

	// 推論器の素性。WithPredictor で直接渡した場合は型名だけ
	if !strings.Contains(d.Predictor.Kind, "StubPredictor") {
		t.Errorf("Predictor.Kind = %q", d.Predictor.Kind)
	}
	if !strings.Contains(d.String(), "region=") {
		t.Errorf("String() = %q", d.String())
	}
	if lines := strings.Count(d.Dump(), "\n"); lines != 10 {
		t.Errorf("Dump() の行数 = %d, want 10（要約 + 9段）", lines)
	}
}

// ReadCells は Recognize と同じ読み方をする: 前に読んだ Debug.Cells のマス割りで
// 指定したマスを読み直すと、Debug.Cells と同じ結果になる。範囲外の番号は Row/Col が -1。
func TestReadCellsMatchesRecognize(t *testing.T) {
	img := testutil.MakeBoardImage([]testutil.Piece{
		{Row: 2, Col: 3, Gote: true},
		{Row: 6, Col: 5},
	})
	p := &testutil.StubPredictor{Class: recognize.LabelToClass("K")}
	r, err := Recognize(img, WithPredictor(p))
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	br := &BoardRegion{Bounds: r.Debug.Region}
	for _, c := range r.Debug.Cells {
		br.Cells[c.Row][c.Col] = c.Rect
	}

	idx := []int{2*9 + 3, 6*9 + 5, 0, 80, 81, -1}
	got, err := ReadCells(img, br, idx, WithPredictor(p))
	if err != nil {
		t.Fatalf("ReadCells: %v", err)
	}
	if len(got) != len(idx) {
		t.Fatalf("len = %d, want %d", len(got), len(idx))
	}
	for k, i := range idx[:4] {
		if want := *r.Debug.Cell(i/9, i%9); got[k] != want {
			t.Errorf("マス %d = %+v, want %+v", i, got[k], want)
		}
	}
	for k, i := range idx[4:] {
		if c := got[4+k]; c.Row != -1 || c.Col != -1 || c.Piece != "" {
			t.Errorf("範囲外のマス %d = %+v", i, c)
		}
	}

	if _, err := ReadCells(img, nil, idx, WithPredictor(p)); err == nil {
		t.Error("盤の領域が nil でもエラーにならない")
	}
}

// WithRect で座標を渡した場合は RegionSource がその旨を示し、
// 矩形もそのまま載ること（信頼度でゲートしないので低くても採用される）。
func TestRecognizeDebugRegionFromOption(t *testing.T) {
	img := testutil.MakeBoardImage(nil)
	size := testutil.Cell * 9

	r, err := Recognize(img, WithPredictor(&testutil.StubPredictor{}), WithRect(0, 0, size, size))
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	if r.Debug.RegionSource != RegionFromOption {
		t.Errorf("RegionSource = %q, want %q", r.Debug.RegionSource, RegionFromOption)
	}
	if got := r.Debug.Region; got.Dx() != size || got.Dy() != size {
		t.Errorf("Region = %v", got)
	}
}

// 低確信度のマスだけを拾えること（怪しいマスの絞り込み用）
func TestDebugLowConfidenceCells(t *testing.T) {
	d := &Debug{Cells: []CellDebug{
		{Row: 0, Col: 0, Category: CellEmpty, Confidence: 0},
		{Row: 0, Col: 1, Category: CellPieceUp, Confidence: 0.9},
		{Row: 0, Col: 2, Category: CellPieceDown, Confidence: 0.3},
	}}
	got := d.LowConfidenceCells(0.5)
	if len(got) != 1 || got[0].Col != 2 {
		t.Errorf("LowConfidenceCells = %+v, want (0,2) のみ", got)
	}
}
