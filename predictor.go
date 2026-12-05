package suteme

import (
	"fmt"
	"image"
)

// Predictor は駒種推論器の共通インターフェース（gobrain NN / k-NN）
type Predictor interface {
	Predict(cell image.Image) (int, float64)
}

// OrientationMatcher は「このマス画像が、先手向きに正規化された学習データから
// どれだけ離れているか」を返せる推論器。`boardorient.go` が向きの決定に使う。
//
// 学習データは後手の駒を Rotate180 して先手向きに揃えてあるので、
// そのままと 180度回した版のどちらが近いかで向きが決まる。
type OrientationMatcher interface {
	// PieceDistance は駒サンプルへの最近傍距離を返す（小さいほど近い）。
	// 比較にしか使わないので尺度は実装依存でよい。
	PieceDistance(cell image.Image) float64
}

// ConcurrentPredictor は複数のゴルーチンから同時に `Predict` を呼べる推論器。
//
// **81マスを並列に読むかどうかはこれで決まる**（`recognizeCells`）。
// 名乗らない推論器は逐次で呼ぶ —— gobrain の `FeedForward.Update` は
// 内部の配列を書き換えるので、`*Model` は同時に呼べない。
// **「たぶん安全だろう」で並列にしない**（壊れ方が認識結果の揺らぎとして出る
// ので、原因に辿り着けない）。
//
// 実装しているのは `*KNN`（学習データを読むだけで何も書き換えない）。
// 自前の推論器を `WithPredictor` / `SetPredictor` で渡す側は、
// 同時に呼べるなら空のメソッドを足せば並列になる。
type ConcurrentPredictor interface {
	Predictor
	// ConcurrentPredict は表明のためだけのメソッド（中身は空でよい）。
	ConcurrentPredict()
}

// PredictorDebug は駒種推論器の素性。
type PredictorDebug struct {
	// Kind は "knn" / "nn" / それ以外は Go の型名。
	Kind string `json:"kind"`
	// Source は読み込み元のファイルパス（SetPredictor / WithPredictor で
	// 直接渡された場合は空）。
	Source string `json:"source,omitempty"`
	// Detail は種別ごとの補足（k-NN なら "k=1, samples=4455"）。
	Detail string `json:"detail,omitempty"`
}

func (p PredictorDebug) String() string {
	s := p.Kind
	if p.Detail != "" {
		s += "(" + p.Detail + ")"
	}
	if p.Source != "" {
		s += " <- " + p.Source
	}
	return s
}

// DebugPredictor は自分の素性を説明できる Predictor。
// 実装していない推論器は型名だけが記録される。
type DebugPredictor interface {
	Predictor
	Debug() PredictorDebug
}

func predictorDebug(p Predictor) PredictorDebug {
	if d, ok := p.(DebugPredictor); ok {
		return d.Debug()
	}
	if p == nil {
		return PredictorDebug{Kind: "none"}
	}
	return PredictorDebug{Kind: fmt.Sprintf("%T", p)}
}
