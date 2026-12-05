package suteme

// internal/classify の公開名の窓口（中身はそちら。`go doc` で読める説明もそちらにある）。

import (
	"image"

	"github.com/ShinteLab/suteme/internal/classify"
)

// BoardEmptyCover は盤ごとの「空マスと見なす被覆率の上限」を求める。
func BoardEmptyCover(img image.Image, br *BoardRegion, boardColor uint8) float64 {
	return classify.BoardEmptyCover(img, br, boardColor)
}

// CellCategory はマスの大分類。
type CellCategory = classify.CellCategory

const CellEmpty = classify.CellEmpty

const CellPieceDown = classify.CellPieceDown

const CellPieceUp = classify.CellPieceUp

// ClassifyBoard は盤面の全81マスを分類する
func ClassifyBoard(img image.Image, br *BoardRegion) [9][9]CellCategory {
	return classify.ClassifyBoard(img, br)
}
