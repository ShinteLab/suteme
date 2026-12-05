package suteme

// internal/region の公開名の窓口（中身はそちら。`go doc` で読める説明もそちらにある）。

import (
	"image"

	"github.com/ShinteLab/suteme/internal/region"
)

// BoardColor は盤の地色（グレースケール明度）を推定する。
// 盤面領域の全画素の中央値を採る。駒が置かれていても盤の地色が
// 最も広い領域を占めるため、中央値は安定して地色を指す
// （マスごとの中央値の中央値だと、駒を持つマスが半数を超える序盤で崩れる）。
func BoardColor(img image.Image, br *BoardRegion) uint8 {
	return region.BoardColor(img, br)
}

type BoardRegion = region.BoardRegion

// BoardRegionFromRect は手動指定の2点からBoardRegionを作成する
func BoardRegionFromRect(x1 int, y1 int, x2 int, y2 int) *BoardRegion {
	return region.BoardRegionFromRect(x1, y1, x2, y2)
}
