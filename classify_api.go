package suteme

// internal/classify の公開名の窓口（中身はそちら。`go doc` で読める説明もそちらにある）。

import (
	"github.com/ShinteLab/suteme/internal/classify"
)

// CellCategory はマスの大分類。
type CellCategory = classify.CellCategory

const CellEmpty = classify.CellEmpty

const CellPieceDown = classify.CellPieceDown

const CellPieceUp = classify.CellPieceUp
