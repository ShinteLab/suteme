package recognize

import (
	"errors"
	"fmt"
	"image"
	"io"
	"path/filepath"

	"github.com/ShinteLab/suteme/internal/fileio"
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

func DescribePredictor(p Predictor) PredictorDebug {
	if d, ok := p.(DebugPredictor); ok {
		return d.Debug()
	}
	if p == nil {
		return PredictorDebug{Kind: "none"}
	}
	return PredictorDebug{Kind: fmt.Sprintf("%T", p)}
}

// PredictorFrom は駒種推論器を io.Reader から作る。
//
// **中身を見て形式を決める**（学習データなら k-NN、JSON なら gobrain の NN）ので、
// 埋め込む側はどちらを焼き込んでも同じ呼び出しで済む。
// **旧 JSON 形式の学習データはここでは読めない**（NN モデルと区別が付かないため）。
// 旧形式は読まない方針なので実害は無い（`LegacyDataFiles` は空）。
func PredictorFrom(r io.Reader, name string) (Predictor, error) {
	br := fileio.AsPeeker(r)
	head, err := br.Peek(1)
	if err != nil {
		return nil, fmt.Errorf("認識器のデータが読めません: %w", err)
	}
	if head[0] == '{' {
		m, err := ReadModel(br)
		if err != nil {
			return nil, err
		}
		m.source = name
		return m, nil
	}
	data, err := readTrainingData(br)
	if err != nil {
		return nil, err
	}
	kn := NewKNN(data.Samples)
	if kn == nil {
		return nil, fmt.Errorf("学習データが空です")
	}
	kn.source = name
	return kn, nil
}

// LoadPredictor は dir から駒種推論器を読み込む。
// 学習データ（DefaultDataFile、無ければ LegacyDataFiles）があれば k-NN を
// 優先する（学習処理が要らず、サンプルを足した瞬間に反映されるため）。
// 無ければ DefaultModelFile の gobrain モデルを使う。
func LoadPredictor(dir string) (Predictor, error) {
	for _, name := range append([]string{DefaultDataFile}, LegacyDataFiles...) {
		dataPath := filepath.Join(dir, name)
		data, err := LoadTrainingData(dataPath)
		if err != nil {
			continue
		}
		if kn := NewKNN(data.Samples); kn != nil {
			kn.source = dataPath
			return kn, nil
		}
	}
	modelPath := filepath.Join(dir, DefaultModelFile)
	if m, err := LoadModel(modelPath); err == nil {
		m.source = modelPath
		return m, nil
	}
	return nil, fmt.Errorf("%w: %s に %s / %s がありません",
		ErrNoPredictor, dir, DefaultDataFile, DefaultModelFile)
}

// 既定の認識器ファイル名（training パッケージが書き出すものと同じ）。
//
// **入力ベクトルの作り方（CellToInput / gradientVector / ResizeGray）を変えたら版を上げること。**
// MergeSamples は入力の内容でマージするので、表現の違うサンプルを同じファイルに
// 混ぜると古いものが消えずに残り続ける。
// v11: 外周マスの切り出しを直し（CellToInput の `cellInner`）、ずらす幅をマスの大きさの割合にし
//
//	（training の `shiftOffsets`）、値を 8bit の整数にした（gradientVector。ファイルの中の版は 7）
//
// v10: 駒の入力を外接矩形ではなくマスの中央の固定範囲から作るようにした（CellToInput 参照。
//
//	ファイルの中の版は 6）
//
// v9: 入力を 24x24 の輝度から勾配方向の特徴に替えた（feature.go。駒も空も別物になる。
//
//	ファイルの中の版 `trainingDataVersion` も 4 → 5 に上げ、v8 以前を読めなくしてある）
//
// v8: 空マス（ClassEmpty）の入力をマス全体で作るようにした（CellToInputFull 参照。
//
//	外接矩形は駒にしか定義できず、空マスでは木目を囲んだでたらめな矩形になる。
//	駒サンプルの表現は v7 と同じ）
//
// v7: 盤面座標を `SnapToGrid` で格子線へ寄せてから切り出すようにした
//
//	（学習データも検出も同じ一点で切り出す。全マスの入力が変わる）
//
// v6: ExtractCell の余白を盤の外枠でクリップした（外周 32 マスの切り出しが変わる）
// v5: 駒の外接矩形に切り揃えてから 24x24 に落とすようにした（CellToInput 参照）
// v4: 入力ベクトルを float32 の精度へ丸め、ファイルもバイナリにした
//
//	（JSON は float64 1 個が 20 文字前後になり 186MB / 読み込み 1.8s だった）
//
// v3: リサイズを最近傍法から面積平均に変更（v2 は標準化・回転正規化・空クラス対応）
const (
	DefaultDataFile  = "training_data_v11.bin"
	DefaultModelFile = "model_v11.json"
)

// LegacyDataFiles は既定のファイルが無いときに読みにいく旧版の学習データ。
//
// **v10 以前は入れない。** 入力ベクトルが別物なので、混ぜると
// `MergeSamples` が畳めず、推論時の入力と一致しない古いサンプルが残り続ける。
// 学習データは `data/history.json` の画像と正解 SFEN から作り直せるので、
// 履歴タブで全件を選んで学習し直せば v11 のファイルができる。
var LegacyDataFiles []string

// ErrNoPredictor は駒種推論器（k-NN / NN）が用意できなかったことを表す
var ErrNoPredictor = errors.New("駒種推論器がありません")
