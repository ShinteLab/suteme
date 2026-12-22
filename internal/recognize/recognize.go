// Package recognize は駒種の認識（推論器・k-NN・NN・入力ベクトル・学習データ）と、81マスを読んで盤面にする処理。
package recognize

import (
	"image"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ShinteLab/core/sfen"
	"github.com/ShinteLab/suteme/internal/classify"
	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/region"
)

// RecognizeBoard は盤面全体を認識してSFENを返す
//
// 空/駒は ClassifyCellWith が判定し、向きは Predictor との回転照合
// （`classifyCellInfo`）で決める。駒種は Predictor（NN または k-NN）で
// 推論する。Predictor が空クラス（ClassEmpty）を返した場合は分類より優先して
// 空とする。グリッド線や木目で被覆率が上がったマスは、被覆率では駒と分離できないが
// 画素の並びは既知の空マスと一致するため、学習済みの空パターンのほうが確かなため。
// 逆方向（分類が空・推論が駒）は、被覆率が境目に近いか測れなかったマスに限って
// 駒サンプルとの照合が十分近ければ覆す（`overturnEmpty`）。以前は「向きが決まらない」
// として覆さなかったが、向きは回転照合で決められる。
func RecognizeBoard(img image.Image, br *region.BoardRegion, m Predictor) string {
	board, _, _, _ := RecognizeBoardDetail(img, br, m)
	return board
}

// RecognizeBoardDetail は RecognizeBoard の本体で、盤面文字列に加えて
// マスごとの認識過程（Result.Debug 用）と盤の地色を返す。
//
// **81マスは互いに独立なので並列に読む**（`recognizeCells`）。中継の指し手を
// 追いかける用途（ikkyoku）では 1 枚あたりの時間がそのまま追従の遅さになり、
// k-NN は全件走査なので学習データが増えるほどここが伸びる。
// **結果はマスごとに決まった場所へ書く**ので、並びも答えも逐次版と同じ
// （並列にした痕跡が出力に出ないのが正しい）。
func RecognizeBoardDetail(img image.Image, br *region.BoardRegion, m Predictor) (string, []CellDebug, uint8, float64) {
	b := prepareBoard(img, br)
	cells := make([]CellDebug, 81)
	recognizeCells(m, 81, func(i int) {
		cells[i] = b.readCell(i/9, i%9, m)
	})
	// 盤面文字列化(空マスのランレングス圧縮・段区切り)は core/sfen に委譲する。
	board := sfen.FormatBoard(func(rank, file int) string { return cells[rank*9+file].Piece })
	return board, cells, b.bc, b.bo.emptyMax
}

// ReadCellsDetail は盤 br の**指定したマスだけ**を読む（idx は 行*9+列。範囲外は Row/Col だけ入れて返す）。
//
// 中継を追いかける側（ikkyoku）が、変わったマスだけを読み直す速い経路。**マスの読み方は
// `RecognizeBoardDetail` と同じ**（`readCell` を共有する）。盤ごとの空判定の境目（`BoardEmptyCover`）と
// 見えないマスの判定は盤全体から決まるので、読むマスが少なくても盤ぶんは計算する
// （81 マスを読んだときと同じ答えにするため）。
func ReadCellsDetail(img image.Image, br *region.BoardRegion, m Predictor, idx []int) []CellDebug {
	b := prepareBoard(img, br)
	cells := make([]CellDebug, len(idx))
	recognizeCells(m, len(idx), func(k int) {
		i := idx[k]
		if i < 0 || i >= 81 {
			cells[k] = CellDebug{Row: -1, Col: -1, Class: -1}
			return
		}
		cells[k] = b.readCell(i/9, i%9, m)
	})
	return cells
}

// boardRead は 1 枚の盤を読むための、盤全体から決まる材料（マスごとの読みが共有する）。
type boardRead struct {
	img    image.Image
	br     *region.BoardRegion
	bc     uint8
	hidden [9][9]bool
	bo     *BoardOrient
}

// prepareBoard は盤の地色・見えないマス・空判定の境目を求め、マスの切り出しが読む輝度を先に作る。
func prepareBoard(img image.Image, br *region.BoardRegion) *boardRead {
	// 地色・見えないマス・マスの切り出しが読む輝度を、盤の 1 マス外まで先に作っておく
	// （grayplane.go。`ExtractCell` が RGBA へ写したものと同じ輝度のグレースケールを返すように
	// なる。`Recognize` が作った輝度が添えてあればそれを使い回す）
	img = imaging.WithGrayPlane(img, region.AroundBoard(img, br))
	bc := region.BoardColor(img, br)
	hidden := detect.HiddenCellsWith(img, br, bc)
	return &boardRead{img: img, br: br, bc: bc, hidden: hidden, bo: NewBoardOrient(img, br, bc)}
}

// readCell は (r, c) のマスを 1 つ読む。**読み方はここ 1 か所**（81 マスでも指定マスでも同じ答え）。
func (b *boardRead) readCell(r, c int, m Predictor) CellDebug {
	cur := CellDebug{Row: r, Col: c, Rect: b.br.Cells[r][c], Class: -1, Hidden: b.hidden[r][c]}

	cell := b.br.ExtractCell(b.img, r, c)
	if cell == nil {
		return cur
	}

	cc := classifyCellInfo(cell, b.bc, b.bo.emptyMax, m)
	cat := cc.cat
	cur.Category, cur.Cover = cat, cc.cover
	if cc.byMatch {
		cur.OrientBy = "match"
	}
	if cc.overturned {
		cur.PieceBy = "match"
	}
	if cat == classify.CellEmpty {
		return cur
	}

	if m == nil {
		// モデルなし: 向き不問で駒があることだけを示す
		cur.Piece = "?"
		return cur
	}
	// 駒種を推論（後手は180度回転して先手向きに正規化）
	ncell := cell
	if cat == classify.CellPieceDown {
		ncell = imaging.Rotate180(cell)
	}
	class, conf := cc.class, cc.conf
	if !cc.predicted {
		class, conf = m.Predict(ncell)
	}
	cur.Class, cur.Confidence = class, conf
	if class == ClassEmpty {
		return cur
	}
	base := ClassToBaseLabel(class)
	if cat == classify.CellPieceDown {
		if len(base) > 0 {
			if base[0] == '+' {
				cur.Piece = "+" + strings.ToLower(base[1:])
			} else {
				cur.Piece = strings.ToLower(base)
			}
		}
	} else {
		cur.Piece = base
	}
	return cur
}

// recognizeCells はマスの処理 fn(0..n-1) を走らせる。
//
// **並列にしてよいかは推論器が決める**（`ConcurrentPredictor`）。
// gobrain の `FeedForward.Update` は内部の配列を書き換えるので、
// `*Model` を同時に呼ぶと壊れる。**名乗らない推論器は逐次**にする
// （外から渡される推論器が安全かどうかは、こちらからは分からない）。
//
// fn が書き込むのはマスごとに決まった場所（`cells[i]`）だけで、
// 集計や追記はしない。**この約束を破ると並列にした瞬間に競合する**ので、
// fn を書き換えるときは「i 番目の置き場所にしか触らない」ことを保つこと。
func recognizeCells(m Predictor, n int, fn func(i int)) {
	if !concurrentPredictor(m) {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}

	workers := runtime.GOMAXPROCS(0)
	if workers > n {
		workers = n
	}
	if workers < 2 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}

	var next atomic.Int32
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}

// concurrentPredictor は推論器を同時に呼んでよいかを返す。
// 推論器が無い（分類だけで読む）場合も並列でよい。
func concurrentPredictor(m Predictor) bool {
	if m == nil {
		return true
	}
	_, ok := m.(ConcurrentPredictor)
	return ok
}

// CellDebug はマス1つ分の認識過程。
type CellDebug struct {
	Row int `json:"row"` // 0 = 上段（後手側）
	Col int `json:"col"` // 0 = 左（9筋）
	// Rect は切り出しに使った矩形（ExtractCell の 15% 拡張は含まない）。
	Rect image.Rectangle `json:"rect"`
	// Category は最終的に採用した 空/先手/後手（0=空 / 1=先手 / 2=後手）。
	Category classify.CellCategory `json:"category"`
	// OrientBy は向きの決め方。回転照合で決めたなら "match"、
	// 照合できず分類器の幅プロファイルに落ちたときは ""。
	// 推論器が `OrientationMatcher` を実装していれば通常は "match" になる。
	OrientBy string `json:"orient_by,omitempty"`
	// PieceBy は駒があると決めた材料。分類器（被覆率）が空と言ったのを
	// 駒サンプルとの照合で駒に戻したなら "match"（`overturnEmpty`）、
	// 分類器が駒と言ったなら ""。
	PieceBy string `json:"piece_by,omitempty"`
	// Class は Predictor が返した駒種クラス（推論しなかったら -1、
	// ClassEmpty なら分類を覆して空にしたということ）。
	Class int `json:"class"`
	// Confidence は Predictor が返した確信度。
	Confidence float64 `json:"confidence"`
	// Piece は最終的に採用した SFEN 表記（空マスなら ""）。
	Piece string `json:"piece"`
	// Hidden は「このマスは見えない」（手や頭などが盤に被っている）という印。
	// **Piece / Category はそのまま読んだ結果で、空きにはしていない**
	// （空きは「駒が無い」という読みなので、手の根拠になってしまう）。
	// 呼び出し側は Hidden のマスを盤面の根拠に使わないこと（判定は visible.go）。
	Hidden bool `json:"hidden,omitempty"`
	// Cover は分類器の一次マスクの被覆率（地色と異なる画素の割合）。
	// `Debug.EmptyCover` 未満なら分類器は空と判定している。**-1 は測れなかった**
	// （マスのほぼ全体が盤の地色と違う。直前の手の色付けなど）。
	Cover float64 `json:"cover"`
}
