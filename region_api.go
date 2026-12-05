package suteme

// internal/region の公開名の窓口（中身はそちら。`go doc` で読める説明もそちらにある）。

import (
	"github.com/ShinteLab/suteme/internal/region"
)

type BoardRegion = region.BoardRegion

// BoardRegionFromRect は手動指定の2点からBoardRegionを作成する
func BoardRegionFromRect(x1 int, y1 int, x2 int, y2 int) *BoardRegion {
	return region.BoardRegionFromRect(x1, y1, x2, y2)
}
