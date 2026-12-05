package training

import (
	"image"
	"image/color"

	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/region"
)

// analyzeResult は解析タブで出す検出結果（エッジ画像と盤の外枠）。
type analyzeResult struct {
	Edges *image.Gray
	Board *region.BoardRegion
}

// analyze は画像のエッジと盤の外枠を求める。
func analyze(img image.Image) *analyzeResult {
	gray := imaging.ConvertGray(img)
	blurred := imaging.BoxBlur(gray, 2)
	edges := imaging.Sobel(blurred)
	board := detect.DetectBoard(img)

	return &analyzeResult{
		Edges: edges,
		Board: board,
	}
}

func (r *analyzeResult) drawBoard(src image.Image) *image.RGBA {
	out := imaging.CloneRGBA(src)
	if r.Board == nil {
		return out
	}

	bounds := src.Bounds()
	green := color.RGBA{R: 0, G: 255, B: 0, A: 255}
	yellow := color.RGBA{R: 255, G: 255, B: 0, A: 255}

	b := r.Board.Bounds
	drawRectOutline(out, b, green)

	for row := 0; row < 9; row++ {
		for col := 0; col < 9; col++ {
			cell := r.Board.Cells[row][col]
			drawRectOutline(out, cell, yellow)
		}
	}
	_ = bounds

	return out
}

func drawRectOutline(img *image.RGBA, rect image.Rectangle, c color.RGBA) {
	for x := rect.Min.X; x < rect.Max.X; x++ {
		if image.Pt(x, rect.Min.Y).In(img.Bounds()) {
			img.SetRGBA(x, rect.Min.Y, c)
		}
		if image.Pt(x, rect.Max.Y-1).In(img.Bounds()) {
			img.SetRGBA(x, rect.Max.Y-1, c)
		}
	}
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		if image.Pt(rect.Min.X, y).In(img.Bounds()) {
			img.SetRGBA(rect.Min.X, y, c)
		}
		if image.Pt(rect.Max.X-1, y).In(img.Bounds()) {
			img.SetRGBA(rect.Max.X-1, y, c)
		}
	}
}
