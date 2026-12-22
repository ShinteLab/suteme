package recognize

import (
	"image"
	"math"

	"github.com/ShinteLab/suteme/internal/classify"
	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/region"
)

// BoardOrient は盤ごとの空判定の境目（`BoardEmptyCover`）を持つ。
//
// **向きは回転照合（`OrientationMatcher`）で決める。分類器の向き判定は
// 照合できないときの控えでしかない。** 以前はここに「確信度が盤の下位
// 25% のマスだけ回転照合に回す」という境目（`OrientMarginQuantile`）を
// 持っていたが、局面が増えて回転照合が単独で分類器を大きく上回ったので
// 不要になった（`classifyCellInfo` の実測表）。
type BoardOrient struct {
	emptyMax float64
}

// NewBoardOrient は盤ごとの空判定の境目を求める。
func NewBoardOrient(img image.Image, br *region.BoardRegion, boardColor uint8) *BoardOrient {
	if img == nil || br == nil {
		return &BoardOrient{emptyMax: classify.EmptyCoverMax}
	}
	return &BoardOrient{emptyMax: classify.BoardEmptyCover(img, br, boardColor)}
}

// Classify はマスを 空/先手/後手 に分類する。
// byMatch は向きを回転照合で決めたかどうか（観測用。`CellDebug.OrientBy`）。
func (bo *BoardOrient) Classify(cell image.Image, boardColor uint8, m Predictor) (cat classify.CellCategory, byMatch bool) {
	c := classifyCellInfo(cell, boardColor, bo.emptyMax, m)
	return c.cat, c.byMatch
}

// ClassifyAt は (row, col) のマスを 空/先手/後手 に分類する。cell はそのマスを
// `ExtractCell` で切り出したもの。`Classify` と同じ（マスの位置は使っていない）。
func (bo *BoardOrient) ClassifyAt(row, col int, cell image.Image, boardColor uint8, m Predictor) (cat classify.CellCategory, byMatch bool) {
	return bo.Classify(cell, boardColor, m)
}

// EmptyMax はこの盤の空判定の境目（被覆率）を返す（観測用。`Debug.EmptyCover`）。
func (bo *BoardOrient) EmptyMax() float64 { return bo.emptyMax }

// ClassifyCellFor は推論器も使ってマスを 空/先手/後手 に分類する。
//
// **空/先手/後手 を出すところは必ずこれか `BoardOrient.ClassifyAt` を通すこと。**
// `ClassifyCellWith` は画像処理だけの一次判定で、向きは推論器との回転照合で
// 決め直される。素の `ClassifyCellWith` を別途呼ぶと `RecognizeBoard` が返す
// SFEN と食い違う。
//
// 盤全体を扱えるなら `NewBoardOrient` のほうが精度が高い
// （空判定の境目を盤ごとに引き直せる）。
func ClassifyCellFor(cell image.Image, boardColor uint8, m Predictor) (cat classify.CellCategory, byMatch bool) {
	c := classifyCellInfo(cell, boardColor, classify.EmptyCoverMax, m)
	return c.cat, c.byMatch
}

// classifyCellInfo は空/駒を分類器で決め、駒の向きは回転照合で決める。
//
// **向きは回転照合が主で、分類器（上下半分の幅の差）は照合できないときの控え。**
// 学習データは後手の駒を `Rotate180` して先手向きに揃えてあるので、
// そのままのほうが近ければ先手、180度回した版のほうが近ければ後手。
//
// **以前は逆で、分類器を主にして「確信度が低いマスだけ」照合に回していた**
// （`OrientMarginQuantile` = 盤ごとの下位 25%）。**局面が増えたので測り直したら
// 逆転していた。** 回転照合は同じ駒の絵を一度見ていれば当たるので、
// 出所ごとの枚数が増えるほど強くなる。一方で分類器は画像処理なので
// データが増えても変わらない。実測（141局面 / 4761 駒マス、向きの誤り件数。
// `TestOrientDump` が書き出した材料で数え直したもの）:
//
//	                        局面ホールドアウト   出所ホールドアウト
//	分類器のみ                    275                275
//	**回転照合のみ（現在）**       41                 60
//	分位点 0.25（旧）             147                156
//	どちらも外す（oracle）         22                 28
//
// 51局面の頃は「分類器のみ 92 / 回転照合のみ 74 / 分位点 65」で、
// 混ぜたほうが良かった。**同じ測り方でも局面数が違えば結論が変わる**ので、
// この表は局面数とセットで読むこと。
//
// **確信度を足し合わせる形（`mscore + w * 分類器の確信度`）は測って駄目だった。**
// 分類器の確信度を盤ごとの分位点に直して足しても、w を上げるほど単調に悪化する
// （局面ホールドアウトで w=0.05 → 41、0.1 → 44、0.2 → 60、0.5 → 89、1.0 → 118）。
// 分類器の誤りは回転照合の誤りをほぼ包含していて、足すぶんだけ濁る。
//
// **「照合が拮抗しているマスだけ分類器に返す」も効きが薄い。** 距離の差の比
// |(up-down)/(up+down)| が 0.02 以下のとき分類器を採ると 41 → 38 / 60 → 56 に
// なるが、4761 マス中 3〜4 件のために定数がもう 1 つ増えるので採らない
// （0.05 まで緩めると 43 / 58 で逆に悪くなる。最適が狭い）。
//
// **盤ごとに「その盤を見たことがあるか」で切り替えるのも駄目だった。**
// 最近傍距離の中央値が大きい盤＝未知の出所とみなして分類器に任せる形にしても、
// 回転照合が良い盤（0.42〜0.44）のほうが悪い盤（0.32）より距離が遠く、
// しきい値を置ける並びになっていない。
//
// **代償は推論時間。** 全駒マスで最近傍探索を 2 回（そのまま / 180度）走らせるので、
// 分位点で 25% だけ回していた頃より増える。実測は `TestKNNHoldout` で
// 219s → 243s（+11%。141局面 × 81マス、駒種の推論も含めた全体）。
//
// **分類器が空と言ったマスも、条件を満たせば照合で駒に戻す**（`overturnEmpty`）。
func classifyCellInfo(cell image.Image, boardColor uint8, emptyMax float64, m Predictor) cellClass {
	cat, _, cover := classify.ClassifyCellCover(cell, boardColor, emptyMax)
	res := cellClass{cat: cat, cover: cover}
	if cat == classify.CellEmpty {
		return overturnEmpty(cell, res, emptyMax, m)
	}
	// k-NN なら向きと駒種を一度に求める（`KNN.matchPiece`。答えは下の経路 + `Predict` と同じ）
	if kn, isKNN := m.(*KNN); isKNN && kn != nil && len(kn.pieces) > 0 {
		rot := imaging.Rotate180(cell)
		down, top := kn.matchPiece(cell, rot, cat == classify.CellPieceDown)
		return res.matched(kn, cell, rot, down, top)
	}
	om, ok := m.(OrientationMatcher)
	if !ok {
		// **推論器が照合できないなら、向き専用の照合データを探す**
		// （`orient_data_v4.bin`。NN を配る構成のための穴埋め。orient.go）。
		// それも無ければ分類器の判定がそのまま残る
		if om = defaultOrientMatcher(); om == nil {
			return res
		}
	}
	up := om.PieceDistance(cell)
	down := om.PieceDistance(imaging.Rotate180(cell))
	if math.IsInf(up, 1) && math.IsInf(down, 1) {
		return res
	}
	res.byMatch = true
	if up <= down {
		res.cat = classify.CellPieceUp
	} else {
		res.cat = classify.CellPieceDown
	}
	return res
}

// cellClass は `classifyCellInfo` の結果。
type cellClass struct {
	cat        classify.CellCategory
	byMatch    bool    // 向きを回転照合で決めた
	cover      float64 // 一次マスクの被覆率（観測用。`CellDebug.Cover`）
	overturned bool    // 分類器の「空」を照合で駒に戻した（`CellDebug.PieceBy`）
	// predicted は駒種の推論も済んでいること（k-NN のとき。`KNN.matchPiece`）。
	// class / conf は `Predict` が返すのと同じ値
	predicted bool
	class     int
	conf      float64
}

// matched は `KNN.matchPiece` の結果を書き込む（向き・駒種・確信度）。
func (res cellClass) matched(kn *KNN, cell, rot image.Image, down bool, top nearestTwo) cellClass {
	res.byMatch, res.cat = true, classify.CellPieceUp
	ncell, other := cell, rot
	if down {
		res.cat = classify.CellPieceDown
		ncell, other = rot, cell
	}
	res.predicted = true
	res.class, res.conf = kn.predictMatched(ncell, other, top)
	return res
}

const (
	// overturnCoverFrac は「分類器が空と言ったマスを照合に回す」被覆率の下限
	// （その盤の境目 `emptyMax` に対する割合）。被覆率を測れなかったマス
	// （`CoverUnmeasured`）も回す。
	overturnCoverFrac = 0.7
	// overturnPieceMax は空を駒に戻す駒サンプルへの最近傍距離の上限
	// （`EmptyDistNorm` で正規化）。駒サンプルからも遠いマスは、分類器の「空」を残す。
	overturnPieceMax = 0.20
)

// overturnEmpty は分類器が空と言ったマスを、k-NN との照合で駒に戻す。
//
// 分類器（被覆率）は学習データでは育たないので、ここで覆さないと何枚登録しても
// 直らない誤りが出る:
//
//   - 字画の細い「と」（中継。墨の字が細く、被覆率が境目のすぐ下に来る。0.091 / 境目 0.10）
//   - ゲーム画面の直前の手のマスの赤い色付けの上の駒（マス全体が地色と違うので
//     全列がグリッド線として落ち、被覆率を測れない＝マスクが作れない）
//
// **回すのは「被覆率が境目の 7 割以上」か「被覆率を測れなかった」マスだけ。**
// 真っさらな空マスは照合しない（速さのためにも要る）。回したマスは、
// 空サンプルと一致すれば空のまま（`KNN.matchesEmpty`）、一致せず駒サンプルへの
// 最近傍が `overturnPieceMax` 以内なら駒に戻す。分類器が駒と言ったマスは
// `KNN.Predict` が同じ `matchesEmpty` で空に覆す。
//
// 実測（空→駒 / 駒→空 のマス数。247 局面の局面 LOO・83 局面 / 16 見た目の見た目 LOO、
// 格子線へ寄せた座標。採用した値から 1 つずつ動かした。輝度の特徴の頃は 11 / 6 と 1 / 6）:
//
//	                                  局面LOO   見た目LOO
//	**採用（0.05 / 0.20 / 0.7）**      3 / 4     2 / 2
//	空サンプルまでの上限 0.04          8 / 4     5 / 2
//	                     0.055         2 / 4     1 / 2
//	                     0.06          2 / 5     1 / 3
//	                     0.07          2 / 23    1 / 28
//	駒サンプルまでの上限 0.15          2 / 4     1 / 4
//
// 空サンプルまでの上限を 0.055 にした上で動かすと、駒サンプルまでの上限を外して 3 / 4・2 / 2、
// 照合に回す下限を 0.5 にして 4 / 3・6 / 1、1.0（＝覆さない）にして 2 / 8・1 / 4。
//
// **空サンプルまでの上限（`emptyMatchMax`）は 0.06 と 0.07 の間が崖**（駒が空に飲まれ始める）
// なので、いちばん良い 0.055 ではなく崖から離した 0.05 を採ってある。
// 上の表は駒を外接矩形で切っていた段階（v9）の測定。マスの中央から作る v10 では、同じ上限のまま
// 「駒サンプルより近い」の側に倍率を足した（`emptyVsPiece`。1.0 だと見た目LOO の 空→駒 が 10、1.5 で 3）。
// 推論器が `*KNN` でなければ覆さない。
func overturnEmpty(cell image.Image, res cellClass, emptyMax float64, m Predictor) cellClass {
	kn, ok := m.(*KNN)
	if !ok || kn == nil {
		return res
	}
	if res.cover != classify.CoverUnmeasured && res.cover < emptyMax*overturnCoverFrac {
		return res
	}
	if len(kn.pieces) == 0 {
		return res
	}
	rot := imaging.Rotate180(cell)
	down, top := kn.matchPiece(cell, rot, false)
	if distFloat(top.d1)/EmptyDistNorm > overturnPieceMax {
		return res
	}
	if _, empty := kn.matchesEmpty(cell, rot, top.d1); empty {
		return res
	}
	res.overturned = true
	return res.matched(kn, cell, rot, down, top)
}

// Detail は盤ごとの空判定の境目を使った `ClassifyCellDetail`。
// 分類器だけの判定（空/先手/後手 と向きの確信度）が要る呼び出し側のためのもので、
// 認識そのものは `Classify` を通すこと。
func (bo *BoardOrient) Detail(cell image.Image, boardColor uint8) (classify.CellCategory, float64) {
	return classify.ClassifyCellDetailMax(cell, boardColor, bo.emptyMax)
}
