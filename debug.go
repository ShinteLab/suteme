package suteme

import (
	"fmt"
	"image"
	"strings"
)

// 認識が「どういう材料でその答えを出したか」を呼び出し側に見せるための情報。
//
// 認識が外れたとき、呼び出し側（ikkyoku など）が持っているのは画像と SFEN だけで、
// **盤面をどこだと思ったのか・どの推論器を使ったのかが分からない**ため、
// 座標の問題なのか認識器の問題なのかを切り分けられなかった。
// Result.Debug はその切り分けに要る材料だけを載せる。
//
// 認識の判断には使わない（あくまで観測用）。値は Recognize が常に埋める。

// RegionSource は盤面領域をどうやって決めたか。
type RegionSource string

const (
	// RegionFromOption は WithRegion / WithRect による明示指定。
	// **この場合 ValidateBoard の値でゲートしていない**ので、
	// Confidence が低くても領域はそのまま使われる。
	RegionFromOption RegionSource = "option"
	// RegionFromDetect は DetectBoard による検出。
	RegionFromDetect RegionSource = "detect"
	// RegionFromWholeImage は「画像全体が盤面」フォールバック
	// （盤だけを切り出した画像でグリッド線が画像端に来る場合）。
	RegionFromWholeImage RegionSource = "whole"
)

// Debug は認識1回分の観測情報。
type Debug struct {
	// ImageBounds は入力画像の範囲。
	ImageBounds image.Rectangle `json:"image_bounds"`
	// Region は盤面と判定した外枠の矩形。マス割りはこれを9等分したもの。
	Region image.Rectangle `json:"region"`
	// RegionSource は Region の決め方。
	RegionSource RegionSource `json:"region_source"`
	// Confidence は ValidateBoard の値（Result.Confidence と同じ）。
	// **RegionFromOption のときはゲートに使っていない**（手動指定は検証せず
	// そのまま使う）ので、低くても領域はその座標のまま。
	Confidence float64 `json:"confidence"`
	// BoardColor は盤の地色（分類の基準にした輝度の中央値）。
	BoardColor uint8 `json:"board_color"`
	// EmptyCover はこの盤の空判定の境目（被覆率。`BoardEmptyCover`）。
	EmptyCover float64 `json:"empty_cover"`
	// Predictor は使った駒種推論器。
	Predictor PredictorDebug `json:"predictor"`
	// Cells は81マスの認識過程（行優先）。
	Cells []CellDebug `json:"cells"`
}

// String は1行の要約を返す（ログ用）。
func (d *Debug) String() string {
	if d == nil {
		return "<no debug>"
	}
	r := d.Region
	return fmt.Sprintf("region=(%d,%d)-(%d,%d) cell=%dx%d src=%s conf=%.2f predictor=%s",
		r.Min.X, r.Min.Y, r.Max.X, r.Max.Y, r.Dx()/9, r.Dy()/9,
		d.RegionSource, d.Confidence, d.Predictor)
}

// Cell は指定マスの認識過程を返す（範囲外なら nil）。
func (d *Debug) Cell(row, col int) *CellDebug {
	if d == nil || row < 0 || row > 8 || col < 0 || col > 8 {
		return nil
	}
	i := row*9 + col
	if i >= len(d.Cells) {
		return nil
	}
	return &d.Cells[i]
}

// LowConfidenceCells は確信度が th 未満だった駒マスを返す。
// 認識が外れたときに「どのマスが怪しかったか」を絞り込むためのもの。
func (d *Debug) LowConfidenceCells(th float64) []CellDebug {
	if d == nil {
		return nil
	}
	var out []CellDebug
	for _, c := range d.Cells {
		if c.Category != CellEmpty && c.Confidence < th {
			out = append(out, c)
		}
	}
	return out
}

// HiddenCells は「見えない」（手や頭などが被っている）マスを返す。
func (d *Debug) HiddenCells() []CellDebug {
	if d == nil {
		return nil
	}
	var out []CellDebug
	for _, c := range d.Cells {
		if c.Hidden {
			out = append(out, c)
		}
	}
	return out
}

// Dump は盤の形に並べた文字列を返す（マスの表記と確信度。見えないマスは表記の前に `#`）。
func (d *Debug) Dump() string {
	if d == nil {
		return "<no debug>"
	}
	var b strings.Builder
	b.WriteString(d.String())
	b.WriteByte('\n')
	for r := 0; r < 9; r++ {
		for c := 0; c < 9; c++ {
			cell := d.Cell(r, c)
			if cell == nil {
				continue
			}
			p := cell.Piece
			if p == "" {
				p = "."
			}
			mark := " "
			if cell.Hidden {
				mark = "#"
			}
			fmt.Fprintf(&b, "%s%-3s%3.0f%%", mark, p, cell.Confidence*100)
		}
		b.WriteByte('\n')
	}
	return b.String()
}
