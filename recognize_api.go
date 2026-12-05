package suteme

// internal/recognize の公開名の窓口（中身はそちら。`go doc` で読める説明もそちらにある）。

import (
	"image"
	"io"

	"github.com/ShinteLab/suteme/internal/recognize"
)

// CellDebug はマス1つ分の認識過程。
type CellDebug = recognize.CellDebug

// CellToInput は駒のマス画像を入力ベクトルにする（勾配方向の特徴。feature.go）。
func CellToInput(cell image.Image) []float64 {
	return recognize.CellToInput(cell)
}

// ClassEmpty は空マスのクラスID。駒種 14 クラスの次に置く。
const ClassEmpty = recognize.ClassEmpty

// ClassToBaseLabel は ClassToLabel の別名
func ClassToBaseLabel(class int) string {
	return recognize.ClassToBaseLabel(class)
}

// ClassifyCellFor は推論器も使ってマスを 空/先手/後手 に分類する。
func ClassifyCellFor(cell image.Image, boardColor uint8, m Predictor) (cat CellCategory, byMatch bool) {
	return recognize.ClassifyCellFor(cell, boardColor, m)
}

// ConcurrentPredictor は複数のゴルーチンから同時に `Predict` を呼べる推論器。
type ConcurrentPredictor = recognize.ConcurrentPredictor

// DebugPredictor は自分の素性を説明できる Predictor。
// 実装していない推論器は型名だけが記録される。
type DebugPredictor = recognize.DebugPredictor

const DefaultDataFile = recognize.DefaultDataFile

// 向きの回転照合だけを担う小さなデータ（配布用）。
const DefaultOrientFile = recognize.DefaultOrientFile

// ErrNoPredictor は駒種推論器（k-NN / NN）が用意できなかったことを表す
var ErrNoPredictor = recognize.ErrNoPredictor

// LoadPredictor は dir から駒種推論器を読み込む。
// 学習データ（DefaultDataFile、無ければ LegacyDataFiles）があれば k-NN を
// 優先する（学習処理が要らず、サンプルを足した瞬間に反映されるため）。
// 無ければ DefaultModelFile の gobrain モデルを使う。
func LoadPredictor(dir string) (Predictor, error) {
	return recognize.LoadPredictor(dir)
}

// LoadTrainingData は学習データをファイルから読み込む。
// v4 のバイナリと、v3 までの JSON の**どちらも読める**
// （186MB の既存ファイルを捨てずに移行するため。書き出しは常に v4）。
func LoadTrainingData(path string) (*TrainingData, error) {
	return recognize.LoadTrainingData(path)
}

// OrientMatcherFrom は向きの回転照合器を io.Reader から作る
// （`SetOrientMatcher` に渡す）。**要るのは NN を推論器にする構成だけ**で、
// k-NN は自分で照合できる（orient.go）。
func OrientMatcherFrom(r io.Reader, name string) (OrientationMatcher, error) {
	return recognize.OrientMatcherFrom(r, name)
}

// OrientationMatcher は「このマス画像が、先手向きに正規化された学習データから
// どれだけ離れているか」を返せる推論器。`boardorient.go` が向きの決定に使う。
type OrientationMatcher = recognize.OrientationMatcher

// Predictor は駒種推論器の共通インターフェース（gobrain NN / k-NN）
type Predictor = recognize.Predictor

// PredictorDebug は駒種推論器の素性。
type PredictorDebug = recognize.PredictorDebug

// PredictorFrom は駒種推論器を io.Reader から作る。
func PredictorFrom(r io.Reader, name string) (Predictor, error) {
	return recognize.PredictorFrom(r, name)
}

// ReadTrainingData は学習データを io.Reader から読む。
// バイナリ（現行）と旧 JSON のどちらでも読める（`LoadTrainingData` と同じ）。
func ReadTrainingData(r io.Reader) (*TrainingData, error) {
	return recognize.ReadTrainingData(r)
}

// ResetOrientMatcher はファイルからの自動探索に戻す。
func ResetOrientMatcher() {
	recognize.ResetOrientMatcher()
}

// SaveTrainingData は学習データをバイナリファイルに保存する。
func SaveTrainingData(path string, data *TrainingData) error {
	return recognize.SaveTrainingData(path, data)
}

// SetOrientMatcher は向きの回転照合に使う照合器を明示指定する。
func SetOrientMatcher(om OrientationMatcher) {
	recognize.SetOrientMatcher(om)
}

// TrainingData は学習データ
type TrainingData = recognize.TrainingData

type TrainingSample = recognize.TrainingSample
