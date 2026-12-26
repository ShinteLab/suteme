package recognize

import (
	"encoding/json"
	"image"
	"io"
	"os"

	"github.com/goml/gobrain"
)

// Model は駒認識モデル
type Model struct {
	NN *gobrain.FeedForward

	source string // 読み込み元のファイルパス（LoadPredictor が設定。デバッグ表示用）
}

// Debug は認識結果に載せる推論器の素性を返す（DebugPredictor）。
func (m *Model) Debug() PredictorDebug {
	return PredictorDebug{Kind: "nn", Source: m.source}
}

// LoadModel はモデルをJSONファイルから読み込み
func LoadModel(path string) (*Model, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ReadModel(f)
}

// Predict はマス画像から駒を推論する
func (m *Model) Predict(cell image.Image) (int, float64) {
	input := CellToInput(cell)
	output := m.NN.Update(inputFloats(input))

	bestClass := 0
	bestConf := 0.0
	for i, v := range output {
		if v > bestConf {
			bestConf = v
			bestClass = i
		}
	}
	return bestClass, bestConf
}

// ReadModel は gobrain の NN モデル（JSON）を io.Reader から読む。
func ReadModel(r io.Reader) (*Model, error) {
	var nn gobrain.FeedForward
	if err := json.NewDecoder(r).Decode(&nn); err != nil {
		return nil, err
	}
	return &Model{NN: &nn}, nil
}
