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

// ClassifyCell はマス画像を 空/先手/後手 に分類する。
// 盤の地色をマス画像単体から推定するため、盤面全体を扱えるなら
// BoardColor で求めた地色を ClassifyCellWith に渡すほうが安定する。
func ClassifyCell(cell image.Image) CellCategory {
	return classify.ClassifyCell(cell)
}

// ClassifyCellDetail は ClassifyCellWith の判定に加えて、向き判定の
// **確信の度合い**（0.0〜1.0）を返す。空マスでは 0。
func ClassifyCellDetail(cell image.Image, boardColor uint8) (CellCategory, float64) {
	return classify.ClassifyCellDetail(cell, boardColor)
}

// ClassifyCellWith は盤の地色を与えてマス画像を 空/先手/後手 に分類する。
func ClassifyCellWith(cell image.Image, boardColor uint8) CellCategory {
	return classify.ClassifyCellWith(cell, boardColor)
}
