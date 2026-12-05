package training

// 学習データを「作る」側の公開 API。中身は internal にある。
//
// training は suteme と同じモジュールなので internal を直接使えるが、使う側
// （このモジュールの外）は internal の名前を名指しできないので、ここで別名にして見せる。
// 学習データ・帯データのファイルを作る（テスト用の小さな認識器を作るなど）のはこちら。
// 認識するだけなら suteme（ルート）の `LoadPredictor` / `LoadStripJudge` を使う。

import (
	"image"

	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// Model は gobrain の NN による駒種の推論器（`Train` が作り、`SaveModel` が書き出す）。
type Model = recognize.Model

// TrainingData は駒種の学習データ（`suteme.DefaultDataFile` の中身）。
type TrainingData = recognize.TrainingData

// TrainingSample は学習データの 1 件（入力ベクトルとクラス）。
type TrainingSample = recognize.TrainingSample

// InputSize は駒種の入力ベクトルの長さ（`CellToInput` の長さ）。
const InputSize = recognize.InputSize

// CellToInput はマス画像を駒種の入力ベクトルにする（先手向きに揃えたマスを渡す）。
func CellToInput(cell image.Image) []float64 {
	return recognize.CellToInput(cell)
}

// SaveTrainingData は学習データを保存する（一時ファイル + rename）。
func SaveTrainingData(path string, data *TrainingData) error {
	return recognize.SaveTrainingData(path, data)
}

// LoadTrainingData は学習データを読む。壊れたファイルはエラーにする。
func LoadTrainingData(path string) (*TrainingData, error) {
	return recognize.LoadTrainingData(path)
}

// StripSample は盤の縁の帯 1 本の教師データ（`suteme.DefaultStripFile` の中身）。
type StripSample = detect.StripSample

// StripInput は画像の帯 r を帯の判定器の入力ベクトルにする。vertical なら縦の帯。
func StripInput(img image.Image, r image.Rectangle, vertical bool) []float64 {
	return detect.StripInput(img, r, vertical)
}

// SaveStripData は帯の教師データを保存する（一時ファイル + rename）。
func SaveStripData(path string, samples []StripSample) error {
	return detect.SaveStripData(path, samples)
}

// LoadStripData は帯の教師データを読む。壊れたファイルはエラーにする。
func LoadStripData(path string) ([]StripSample, error) {
	return detect.LoadStripData(path)
}
