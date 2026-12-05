package suteme

import (
	"errors"
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/ShinteLab/suteme/internal/testutil"
)

// TestMain は向き照合データ（`orient_data_v3.bin`）の自動探索を止める。
//
// **カレントにファイルがあるかで結果が変わってはいけない。**
// このパッケージのテストは合成画像（暗いブロブ）を使うので、
// 実物の駒サンプルと照合されると向きが決まらない。
// 帯の判定器（`SetStripJudge(nil)`）を各テストで外しているのと同じ理由で、
// こちらは全体に効かせる。入れて測りたいテストは `SetOrientMatcher` で明示すること。
func TestMain(m *testing.M) {
	SetOrientMatcher(nil)
	os.Exit(m.Run())
}

// stubPredictor は常に同じ駒種を返す推論器（LoadSFEN の配線確認用）
type stubPredictor struct {
	class int
	calls int
}

func (s *stubPredictor) Predict(cell image.Image) (int, float64) {
	s.calls++
	return s.class, 1.0
}

func TestLoadSFENWithEmptyBoard(t *testing.T) {
	img := testutil.MakeBoardImage(nil)
	p := &stubPredictor{class: LabelToClass("K")}

	got, err := LoadSFENWith(img, p)
	if err != nil {
		t.Fatalf("LoadSFENWith: %v", err)
	}
	if want := "9/9/9/9/9/9/9/9/9"; got != want {
		t.Errorf("LoadSFENWith = %q, want %q", got, want)
	}
	if p.calls != 0 {
		t.Errorf("空マスで推論器が %d 回呼ばれた", p.calls)
	}
}

func TestLoadSFENWithPieces(t *testing.T) {
	// 端のマスは ExtractCell のパディングが画像外で切られるため内側に置く
	img := testutil.MakeBoardImage([]testutil.Piece{
		{Row: 2, Col: 3, Gote: true},
		{Row: 6, Col: 5},
	})
	p := &stubPredictor{class: LabelToClass("K")}

	got, err := LoadSFENWith(img, p)
	if err != nil {
		t.Fatalf("LoadSFENWith: %v", err)
	}
	if want := "9/9/3k5/9/9/9/5K3/9/9"; got != want {
		t.Errorf("LoadSFENWith = %q, want %q", got, want)
	}
	if p.calls != 2 {
		t.Errorf("推論器の呼び出し回数 = %d, want 2", p.calls)
	}
}

// 成駒は後手でも '+' を先頭に保ったまま小文字化されること
func TestLoadSFENWithPromoted(t *testing.T) {
	img := testutil.MakeBoardImage([]testutil.Piece{
		{Row: 4, Col: 4, Gote: true},
		{Row: 5, Col: 4},
	})
	p := &stubPredictor{class: LabelToClass("+P")}

	got, err := LoadSFENWith(img, p)
	if err != nil {
		t.Fatalf("LoadSFENWith: %v", err)
	}
	if want := "9/9/9/9/4+p4/4+P4/9/9/9"; got != want {
		t.Errorf("LoadSFENWith = %q, want %q", got, want)
	}
}

func TestLoadSFENWithBoardNotFound(t *testing.T) {
	// 横方向グラデーション: マスごとの背景色がばらつくので ValidateBoard が低い
	img := image.NewGray(image.Rect(0, 0, 20, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			img.SetGray(x, y, color.Gray{Y: uint8(x * 13)})
		}
	}

	_, err := LoadSFENWith(img, &stubPredictor{})
	if !errors.Is(err, ErrBoardNotFound) {
		t.Fatalf("err = %v, want ErrBoardNotFound", err)
	}
}

func TestLoadSFENWithInvalidArgs(t *testing.T) {
	if _, err := LoadSFENWith(nil, &stubPredictor{}); err == nil {
		t.Error("画像 nil でエラーにならない")
	}
	if _, err := LoadSFENWith(testutil.MakeBoardImage(nil), nil); !errors.Is(err, ErrNoPredictor) {
		t.Error("推論器 nil で ErrNoPredictor にならない")
	}
}

// SetPredictor で差し替えた推論器が LoadSFEN から使われること
func TestLoadSFENUsesSetPredictor(t *testing.T) {
	p := &stubPredictor{class: LabelToClass("K")}
	SetPredictor(p)
	defer SetPredictor(nil)

	got, err := LoadSFEN(testutil.MakeBoardImage([]testutil.Piece{{Row: 4, Col: 4}}))
	if err != nil {
		t.Fatalf("LoadSFEN: %v", err)
	}
	if want := "9/9/9/9/4K4/9/9/9/9"; got != want {
		t.Errorf("LoadSFEN = %q, want %q", got, want)
	}
}

// 推論器が見つからないディレクトリでは ErrNoPredictor
func TestLoadPredictorMissing(t *testing.T) {
	if _, err := LoadPredictor(t.TempDir()); !errors.Is(err, ErrNoPredictor) {
		t.Fatalf("err = %v, want ErrNoPredictor", err)
	}
}
