// Package region は盤の外枠とマス割り（BoardRegion）・マスの切り出し・盤の地色。
package region

import (
	"image"
	"math"

	"github.com/ShinteLab/suteme/internal/imaging"
)

type BoardRegion struct {
	Bounds image.Rectangle
	Cells  [9][9]image.Rectangle
}

// BoardRegionFromRect は手動指定の2点からBoardRegionを作成する
func BoardRegionFromRect(x1, y1, x2, y2 int) *BoardRegion {
	left, right := x1, x2
	if left > right {
		left, right = right, left
	}
	top, bottom := y1, y2
	if top > bottom {
		top, bottom = bottom, top
	}
	w := right - left
	h := bottom - top
	br := &BoardRegion{Bounds: image.Rect(left, top, right, bottom)}
	for r := 0; r < 9; r++ {
		for c := 0; c < 9; c++ {
			br.Cells[r][c] = image.Rect(
				left+w*c/9, top+h*r/9,
				left+w*(c+1)/9, top+h*(r+1)/9,
			)
		}
	}
	return br
}

// CellPadding はセル抽出時に各辺に加える余白の割合（0.15 = 15%）
const CellPadding = 0.15

// ExtractCell はマス画像を切り出す。CellPadding 分だけ外側まで含めるが、
// **盤の外枠より外へは出さない。**
//
// 余白を含めるのは `cellBoardColor`（マス画像の中央値＝局所地色）のためで、
// 駒がマスの大半を覆っていても地色の画素が中央値を取れる程度に残るようにしている。
// ところが**外周のマスでは、その余白が盤の外（枠線・盤外の背景）を読んでいた。**
// 枠が暗ければ局所地色ごと暗いほうへ引きずられ、許容帯（±`pieceDiffFrac`）の
// 中心が盤の地色から外れる。すると**盤の木地も駒も両方「地色と異なる画素」に
// なり**、被覆率が跳ね上がって `pieceSideOf` のマスクが濁る。
//
// 実測（桜の絵柄の盤 `ad2394e4`、盤の地色 165）: 1 段目のマスの局所地色が
// 127〜147 まで落ち、被覆率が 0.73（正常な駒は 0.45〜0.65）になって
// **後手の駒 7 枚が先手に反転**していた。空→駒 の誤りも外周に偏る。
//
// 盤の外枠で切ると、外周マスは内側にしか余白が付かなくなる。
// 実測（保存済み 118 局面 / 9558 マス、手動座標・分類器のみ）:
// 空→駒 26 → 16 件、向きの反転 242 → 233 件。
// `BoardEmptyCover` と合わせて 97.11% → 97.39%。
//
// **なお `cellBoardColor` 自体を「余白を除いた範囲」で取るのは駄目**（試した）。
// 駒がマスの大半を覆うマスで中央値が駒の色になり、マスクが全反転する。
// 向きの反転が 242 → 623 件に増える。
//
// **返す画像は `*imaging.Cell`**（余白を除いた本当のマスの範囲 `Inner` を持つ）。余白を外枠で
// 切ったぶん、外周のマスは 4 辺の余白が揃わないので、画像の大きさからは範囲が決まらない。
//
// **外周マスの入力ベクトルが変わるので、学習データの版を上げること**
// （v5 → v6。_docs/recognize.md「シフト不変性」の末尾）。
func (br *BoardRegion) ExtractCell(src image.Image, row, col int) image.Image {
	return br.extractCell(src, row, col, true)
}

func (br *BoardRegion) extractCell(src image.Image, row, col int, clip bool) image.Image {
	return br.extractCellAt(src, br.Cells[row][col], clip)
}

func (br *BoardRegion) extractCellAt(src image.Image, cell image.Rectangle, clip bool) image.Image {
	pad := int(float64(cell.Dx()) * CellPadding)
	expanded := image.Rect(
		cell.Min.X-pad, cell.Min.Y-pad,
		cell.Max.X+pad, cell.Max.Y+pad,
	)
	rect := expanded.Intersect(src.Bounds())
	if clip {
		rect = rect.Intersect(br.Bounds)
	}
	if rect.Empty() {
		return nil
	}
	inner := cell.Intersect(rect).Sub(rect.Min)
	// 輝度を先に作ってある画像なら、そこから写す（`RGBAGray` は「RGBA へ写して輝度に
	// 直したもの」と同じ値なので、下の RGBA の写しを輝度に直したものと一致する）
	if p, ok := src.(*imaging.GrayPlaned); ok && rect.In(p.Area) {
		g := image.NewGray(image.Rect(0, 0, rect.Dx(), rect.Dy()))
		for y := 0; y < rect.Dy(); y++ {
			o := p.Gray.PixOffset(rect.Min.X, rect.Min.Y+y)
			copy(g.Pix[y*g.Stride:y*g.Stride+rect.Dx()], p.Gray.Pix[o:o+rect.Dx()])
		}
		return &imaging.Cell{Image: g, Inner: inner}
	}
	dst := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			dst.Set(x-rect.Min.X, y-rect.Min.Y, src.At(x, y))
		}
	}
	return &imaging.Cell{Image: dst, Inner: inner}
}

// BoardColor は盤の地色（グレースケール明度）を推定する。
// 盤面領域の全画素の中央値を採る。駒が置かれていても盤の地色が
// 最も広い領域を占めるため、中央値は安定して地色を指す
// （マスごとの中央値の中央値だと、駒を持つマスが半数を超える序盤で崩れる）。
func BoardColor(img image.Image, br *BoardRegion) uint8 {
	if img == nil || br == nil {
		return 0
	}
	r := br.Bounds.Intersect(img.Bounds())
	if g, ok := imaging.ExactGray(img, r); ok {
		return imaging.MedianGrayRect(g, r)
	}
	return imaging.MedianBrightnessRect(img, r)
}

// AroundBoard は画像のうち、盤の外枠から 1 マス外までの範囲。見えないマスの判定が読む範囲で、
// マスの切り出し・検証が読む範囲もこの中に入る。
func AroundBoard(img image.Image, br *BoardRegion) image.Rectangle {
	pad := image.Pt(int(math.Ceil(float64(br.Bounds.Dx())/9)), int(math.Ceil(float64(br.Bounds.Dy())/9)))
	return image.Rectangle{Min: br.Bounds.Min.Sub(pad), Max: br.Bounds.Max.Add(pad)}.Intersect(img.Bounds())
}
