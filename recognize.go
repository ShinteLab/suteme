package suteme

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ShinteLab/core/sfen"
	"github.com/goml/gobrain"
)

const (
	cellSize  = 24
	inputSize = cellSize * cellSize
	// ClassEmpty は空マスのクラスID。駒種 14 クラスの次に置く。
	//
	// 空判定は ClassifyCellWith（地色との被覆率）が一次判定を担うが、
	// グリッド線・木目・隣のマスの駒の写り込みは「地色と異なる画素」を
	// 増やすため、被覆率が駒と重なって原理的に分離できないマスが出る
	// （実測で空マスの被覆率 0.38 に対し同一画像の駒の最小が 0.36）。
	// 空も学習対象にすることで、画素の並びで照合できるようにする。
	ClassEmpty = 14
	numClasses = ClassEmpty + 1 // 駒種14（向きなし）+ 空
)

// InputSize は外部パッケージから参照できる入力サイズ
const InputSize = inputSize

// NumClasses は推論器の出力クラス数（駒種 + 空）
const NumClasses = numClasses

// EmptyLabel は空マスを表すラベル文字列
const EmptyLabel = "none"

// BaseLabels はクラスIDと駒種（向きなし大文字）の対応
var BaseLabels = []string{
	"P",  // 0: 歩
	"L",  // 1: 香
	"N",  // 2: 桂
	"S",  // 3: 銀
	"G",  // 4: 金
	"B",  // 5: 角
	"R",  // 6: 飛
	"K",  // 7: 玉
	"+P", // 8: と
	"+L", // 9: 杏
	"+N", // 10: 圭
	"+S", // 11: 全
	"+B", // 12: 馬
	"+R", // 13: 龍
}

// LabelToClass はSFENラベルをクラスIDに変換
// 空マス（"none"）は ClassEmpty、それ以外の未知ラベルは -1 を返す
func LabelToClass(label string) int {
	upper := strings.ToUpper(label)
	if upper == strings.ToUpper(EmptyLabel) {
		return ClassEmpty
	}
	for i, b := range BaseLabels {
		if strings.ToUpper(b) == upper {
			return i
		}
	}
	return -1
}

// ClassToLabel はクラスIDをSFENラベルに変換（向きなし大文字）
// 空マスは EmptyLabel を返す
func ClassToLabel(class int) string {
	if class == ClassEmpty {
		return EmptyLabel
	}
	if class < 0 || class >= len(BaseLabels) {
		return "P"
	}
	return BaseLabels[class]
}

// ClassToBaseLabel は ClassToLabel の別名
func ClassToBaseLabel(class int) string {
	return ClassToLabel(class)
}

// TrainingData は学習データ
type TrainingData struct {
	Samples []TrainingSample `json:"samples"`
}

type TrainingSample struct {
	Input []float64 `json:"input"`
	Label int       `json:"label"`
}

// pieceCropInset は駒の入力に使う範囲の、マス（余白を除いた内側）の縁からの寄せ幅（割合）。
const pieceCropInset = 15 // %

// CellToInput は駒のマス画像を入力ベクトルにする（勾配方向の特徴。feature.go）。
//
// **マスの中央を固定の範囲で切り出す**（`ExtractCell` の余白を除いた内側を、さらに 15% ずつ
// 寄せた範囲。v10）。罫線と隣のマスの写り込みを外し、駒だけを残す。
//
// **v9 までは駒の外接矩形（地色と違う画素を囲んだ矩形）に切り揃えていた。** 輝度の特徴では
// それが効いた（駒がマスのどこに・どの大きさで描かれるかを消せる）が、勾配の特徴では逆に
// 足を引っ張っていた: 駒の色が盤に近いと矩形が墨の字だけを囲み、撮るたびに揺れる。
// 実測（見た目LOO 83 局面 / 16 見た目・手動座標。空の判定は v9 のまま）:
//
//	                         全マス   駒種    駒種違い  向き  完全一致
//	外接矩形（v9）           96.61%  91.90%    212      12     16
//	外接矩形 + 1 割の余白    95.05%  88.18%    311      17      7
//	外接矩形を最小 70x80%    97.16%  93.19%    179       9     17
//	マスの内側ぜんぶ         96.77%  92.33%    195      17     20
//	内側を 5% 寄せる         97.32%  93.62%    154      22     22
//	内側を 10% 寄せる        97.75%  94.66%    130      17     28
//	内側を 12% 寄せる        97.86%  95.02%    117      20     28
//	**内側を 15% 寄せる**    97.77%  94.98%    114      24     26
//	内側を 20% 寄せる        97.84%  95.20%    104      28     27
//
// 8〜20% は横ばい。局面LOO（250 局面）でも 10% で全マス 99.1%・駒種 98.0%、15% で 99.3%・98.5%
// （外接矩形は 98.9%・97.4%）。寄せるほど駒種違いは減るが向きの反転と空→駒が増えるので、中ほどを採る。
//
// **値は float32 の精度へ丸めてある（`quantize`）。** 学習データファイルが float32 で
// 持つので、合わせないと `MergeSamples` の重複除去が効かなくなる
// （ファイルから読んだサンプルと、同じマスから作り直したサンプルが食い違う）。
func CellToInput(cell image.Image) []float64 {
	in := trimCellPadding(cell.Bounds())
	dx, dy := in.Dx()*pieceCropInset/100, in.Dy()*pieceCropInset/100
	return gradientVector(cropImage(cell, image.Rect(in.Min.X+dx, in.Min.Y+dy, in.Max.X-dx, in.Max.Y-dy)))
}

// CellToInputFull は余白も含めたマス全体を入力ベクトルにする。
//
// **空マスの照合はこちらを使う**（空サンプルも学習側でこちらで作る。`SampleInput`）。
// 空は罫線と木目がそのまま手掛かりなので、切り出さない。
func CellToInputFull(cell image.Image) []float64 { return gradientVector(cell) }

// SampleInput は学習サンプルの入力ベクトルを作る。
// 空（ClassEmpty）だけマス全体を使う（CellToInputFull 参照）。
func SampleInput(cell image.Image, class int) []float64 {
	if class == ClassEmpty {
		return CellToInputFull(cell)
	}
	return CellToInput(cell)
}

// quantize は float32 の精度へ丸める（ファイル表現と揃えるため。CellToInput 参照）
func quantize(v float64) float64 { return float64(float32(v)) }

// cropImage は画像の一部を切り出す。SubImage を持たない実装のために
// グレースケールへ落としてから切る道も用意しておく。
func cropImage(src image.Image, r image.Rectangle) image.Image {
	type subImager interface {
		SubImage(image.Rectangle) image.Image
	}
	r = r.Intersect(src.Bounds())
	if r.Empty() {
		return src
	}
	if s, ok := src.(subImager); ok {
		return s.SubImage(r)
	}
	return ConvertGray(src).SubImage(r)
}

// 学習データファイル（v4）のバイナリ表現。
//
// **v3 まではこれを JSON で持っていたが、float64 1 個が 20 文字前後の
// テキストになるので実測 16605 サンプルで 186MB あった**（576 × 16605 ≒
// 956 万個の数値）。読むたびに全部を strconv で数値に戻すため、
// 読み込み 1.8s・保存 0.8s かかっていた。同じ内容を float32 で並べれば
// 38MB・0.1s 程度で済む。
//
//	ヘッダ 16 バイト
//	  magic     [8]byte  "SUTEMETD"
//	  version   uint16   = 6
//	  inputSize uint16   = 576
//	  count     uint32   サンプル数
//	以降 count 件
//	  label     int32
//	  input     [inputSize]float32
//
// すべてリトルエンディアン。
//
// **version は入力ベクトルの表現が変わったら上げる。** ファイルの並びは同じでも、
// 中身が別の特徴（v8 までの輝度 = 4、v9 の勾配方向 = 5、v10 の中央の切り出し = 6）なら読んではいけない。
// 版はファイル名（`DefaultDataFile`）でも分けてあるが、**焼き込んで配る側は名前を通らない**
// （`PredictorFrom`）ので、古い配布セットを新しいコードが黙って読むのをここで止める。
const (
	trainingDataVersion = 6
	trainingDataHeader  = 16
)

var trainingDataMagic = [8]byte{'S', 'U', 'T', 'E', 'M', 'E', 'T', 'D'}

// SaveTrainingData は学習データをバイナリファイルに保存する。
//
// **一時ファイルに書いてから rename する。** 手でラベル付けした正解から
// 作られる壊れやすい資産で、しかも書き込みに数百 ms かかるので、
// 途中で落ちたときに全損させない（history.json と同じ扱い）。
func SaveTrainingData(path string, data *TrainingData) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename に成功していれば消えるものは無い

	w := bufio.NewWriterSize(tmp, 1<<20)
	if err := writeTrainingData(w, data); err != nil {
		tmp.Close()
		return err
	}
	if err := w.Flush(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func writeTrainingData(w io.Writer, data *TrainingData) error {
	var head [trainingDataHeader]byte
	copy(head[:8], trainingDataMagic[:])
	binary.LittleEndian.PutUint16(head[8:], trainingDataVersion)
	binary.LittleEndian.PutUint16(head[10:], uint16(inputSize))
	binary.LittleEndian.PutUint32(head[12:], uint32(len(data.Samples)))
	if _, err := w.Write(head[:]); err != nil {
		return err
	}

	buf := make([]byte, 4+inputSize*4)
	for _, s := range data.Samples {
		if len(s.Input) != inputSize {
			return fmt.Errorf("入力長が %d ではありません: %d", inputSize, len(s.Input))
		}
		binary.LittleEndian.PutUint32(buf, uint32(int32(s.Label)))
		for i, v := range s.Input {
			binary.LittleEndian.PutUint32(buf[4+i*4:], math.Float32bits(float32(v)))
		}
		if _, err := w.Write(buf); err != nil {
			return err
		}
	}
	return nil
}

// LoadTrainingData は学習データをファイルから読み込む。
// v4 のバイナリと、v3 までの JSON の**どちらも読める**
// （186MB の既存ファイルを捨てずに移行するため。書き出しは常に v4）。
func LoadTrainingData(path string) (*TrainingData, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	return ReadTrainingData(f)
}

func readTrainingData(r io.Reader) (*TrainingData, error) {
	var head [trainingDataHeader]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, fmt.Errorf("学習データのヘッダが読めません: %w", err)
	}
	if !bytes.Equal(head[:8], trainingDataMagic[:]) {
		return nil, fmt.Errorf("学習データファイルではありません")
	}
	if v := binary.LittleEndian.Uint16(head[8:]); v != trainingDataVersion {
		return nil, fmt.Errorf("学習データの版が違います: %d (対応 %d)", v, trainingDataVersion)
	}
	n := int(binary.LittleEndian.Uint16(head[10:]))
	if n != inputSize {
		return nil, fmt.Errorf("入力長が違います: %d (対応 %d)", n, inputSize)
	}
	count := int(binary.LittleEndian.Uint32(head[12:]))

	data := &TrainingData{Samples: make([]TrainingSample, 0, count)}
	buf := make([]byte, 4+n*4)
	for i := 0; i < count; i++ {
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, fmt.Errorf("%d 件目が読めません: %w", i, err)
		}
		input := make([]float64, n)
		for j := 0; j < n; j++ {
			input[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[4+j*4:])))
		}
		data.Samples = append(data.Samples, TrainingSample{
			Input: input,
			Label: int(int32(binary.LittleEndian.Uint32(buf))),
		})
	}
	return data, nil
}

// readTrainingDataJSON は v3 までの JSON 形式を読む。
// **読んだ値は float32 に丸める。** v4 のファイルから読んだ場合と同じ値にしないと、
// MergeSamples の重複判定が形式をまたいだときだけ効かなくなる（CellToInput 参照）。
func readTrainingDataJSON(r io.Reader) (*TrainingData, error) {
	var data TrainingData
	if err := json.NewDecoder(r).Decode(&data); err != nil {
		return nil, err
	}
	for _, s := range data.Samples {
		for i := range s.Input {
			s.Input[i] = quantize(s.Input[i])
		}
	}
	return &data, nil
}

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
	output := m.NN.Update(input)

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
func NewBoardOrient(img image.Image, br *BoardRegion, boardColor uint8) *BoardOrient {
	if img == nil || br == nil {
		return &BoardOrient{emptyMax: emptyCoverMax}
	}
	return &BoardOrient{emptyMax: BoardEmptyCover(img, br, boardColor)}
}

// Classify はマスを 空/先手/後手 に分類する。
// byMatch は向きを回転照合で決めたかどうか（観測用。`CellDebug.OrientBy`）。
func (bo *BoardOrient) Classify(cell image.Image, boardColor uint8, m Predictor) (cat CellCategory, byMatch bool) {
	c := classifyCellInfo(cell, boardColor, bo.emptyMax, m)
	return c.cat, c.byMatch
}

// ClassifyAt は (row, col) のマスを 空/先手/後手 に分類する。cell はそのマスを
// `ExtractCell` で切り出したもの。`Classify` と同じ（マスの位置は使っていない）。
func (bo *BoardOrient) ClassifyAt(row, col int, cell image.Image, boardColor uint8, m Predictor) (cat CellCategory, byMatch bool) {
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
func ClassifyCellFor(cell image.Image, boardColor uint8, m Predictor) (cat CellCategory, byMatch bool) {
	c := classifyCellInfo(cell, boardColor, emptyCoverMax, m)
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
	cat, _, cover := classifyCellCover(cell, boardColor, emptyMax)
	res := cellClass{cat: cat, cover: cover}
	if cat == CellEmpty {
		return overturnEmpty(cell, res, emptyMax, m)
	}
	// k-NN なら向きと駒種を一度に求める（`KNN.matchPiece`。答えは下の経路 + `Predict` と同じ）
	if kn, isKNN := m.(*KNN); isKNN && kn != nil && len(kn.pieces) > 0 {
		rot := Rotate180(cell)
		down, top := kn.matchPiece(cell, rot, cat == CellPieceDown)
		return res.matched(kn, cell, rot, down, top)
	}
	om, ok := m.(OrientationMatcher)
	if !ok {
		// **推論器が照合できないなら、向き専用の照合データを探す**
		// （`orient_data_v3.bin`。NN を配る構成のための穴埋め。orient.go）。
		// それも無ければ分類器の判定がそのまま残る
		if om = defaultOrientMatcher(); om == nil {
			return res
		}
	}
	up := om.PieceDistance(cell)
	down := om.PieceDistance(Rotate180(cell))
	if math.IsInf(up, 1) && math.IsInf(down, 1) {
		return res
	}
	res.byMatch = true
	if up <= down {
		res.cat = CellPieceUp
	} else {
		res.cat = CellPieceDown
	}
	return res
}

// cellClass は `classifyCellInfo` の結果。
type cellClass struct {
	cat        CellCategory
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
	res.byMatch, res.cat = true, CellPieceUp
	ncell, other := cell, rot
	if down {
		res.cat = CellPieceDown
		ncell, other = rot, cell
	}
	res.predicted = true
	res.class, res.conf = kn.predictMatched(ncell, other, top)
	return res
}

const (
	// overturnCoverFrac は「分類器が空と言ったマスを照合に回す」被覆率の下限
	// （その盤の境目 `emptyMax` に対する割合）。被覆率を測れなかったマス
	// （`coverUnmeasured`）も回す。
	overturnCoverFrac = 0.7
	// overturnPieceMax は空を駒に戻す駒サンプルへの最近傍距離の上限
	// （`emptyDistNorm` で正規化）。駒サンプルからも遠いマスは、分類器の「空」を残す。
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
	if res.cover != coverUnmeasured && res.cover < emptyMax*overturnCoverFrac {
		return res
	}
	if len(kn.pieces) == 0 {
		return res
	}
	rot := Rotate180(cell)
	down, top := kn.matchPiece(cell, rot, false)
	if top.d1/emptyDistNorm > overturnPieceMax {
		return res
	}
	if _, empty := kn.matchesEmpty(cell, rot, top.d1); empty {
		return res
	}
	res.overturned = true
	return res.matched(kn, cell, rot, down, top)
}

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
func RecognizeBoard(img image.Image, br *BoardRegion, m Predictor) string {
	board, _, _, _ := recognizeBoardDetail(img, br, m)
	return board
}

// recognizeBoardDetail は RecognizeBoard の本体で、盤面文字列に加えて
// マスごとの認識過程（Result.Debug 用）と盤の地色を返す。
//
// **81マスは互いに独立なので並列に読む**（`recognizeCells`）。中継の指し手を
// 追いかける用途（ikkyoku）では 1 枚あたりの時間がそのまま追従の遅さになり、
// k-NN は全件走査なので学習データが増えるほどここが伸びる。
// **結果はマスごとに決まった場所へ書く**ので、並びも答えも逐次版と同じ
// （並列にした痕跡が出力に出ないのが正しい）。
func recognizeBoardDetail(img image.Image, br *BoardRegion, m Predictor) (string, []CellDebug, uint8, float64) {
	// 各マスの SFEN 表記("" は空マス)を組み立て、盤面文字列化(空マスの
	// ランレングス圧縮・段区切り)は core/sfen に委譲する。
	var grid [9][9]string
	bc := BoardColor(img, br)
	hidden := hiddenCells(img, br, bc)
	// マスの切り出しが読む輝度を、盤の範囲ぶん先に作っておく（grayplane.go。
	// `ExtractCell` が RGBA へ写したものと同じ輝度のグレースケールを返すようになる）
	img = withGrayPlane(img, br.Bounds)
	bo := NewBoardOrient(img, br, bc)
	cells := make([]CellDebug, 81)

	recognizeCells(m, func(i int) {
		r, c := i/9, i%9
		cur := &cells[i]
		*cur = CellDebug{Row: r, Col: c, Rect: br.Cells[r][c], Class: -1, Hidden: hidden[r][c]}

		cell := br.ExtractCell(img, r, c)
		if cell == nil {
			return
		}

		cc := classifyCellInfo(cell, bc, bo.emptyMax, m)
		cat := cc.cat
		cur.Category, cur.Cover = cat, cc.cover
		if cc.byMatch {
			cur.OrientBy = "match"
		}
		if cc.overturned {
			cur.PieceBy = "match"
		}
		if cat == CellEmpty {
			return
		}

		if m != nil {
			// 駒種を推論（後手は180度回転して先手向きに正規化）
			ncell := cell
			if cat == CellPieceDown {
				ncell = Rotate180(cell)
			}
			class, conf := cc.class, cc.conf
			if !cc.predicted {
				class, conf = m.Predict(ncell)
			}
			cur.Class, cur.Confidence = class, conf
			if class == ClassEmpty {
				return
			}
			base := ClassToBaseLabel(class)
			if cat == CellPieceDown {
				if len(base) > 0 {
					if base[0] == '+' {
						grid[r][c] = "+" + strings.ToLower(base[1:])
					} else {
						grid[r][c] = strings.ToLower(base)
					}
				}
			} else {
				grid[r][c] = base
			}
		} else {
			// モデルなし: 向き不問で駒があることだけを示す
			grid[r][c] = "?"
		}
		cur.Piece = grid[r][c]
	})

	board := sfen.FormatBoard(func(rank, file int) string { return grid[rank][file] })
	return board, cells, bc, bo.emptyMax
}

// recognizeCells は 81マスの処理 fn(0..80) を走らせる。
//
// **並列にしてよいかは推論器が決める**（`ConcurrentPredictor`）。
// gobrain の `FeedForward.Update` は内部の配列を書き換えるので、
// `*Model` を同時に呼ぶと壊れる。**名乗らない推論器は逐次**にする
// （外から渡される推論器が安全かどうかは、こちらからは分からない）。
//
// fn が書き込むのはマスごとに決まった場所（`cells[i]` と `grid[r][c]`）だけで、
// 集計や追記はしない。**この約束を破ると並列にした瞬間に競合する**ので、
// fn を書き換えるときは「i 番目の置き場所にしか触らない」ことを保つこと。
func recognizeCells(m Predictor, fn func(i int)) {
	const n = 81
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

// resizeGray は画像を指定サイズのグレースケールにリサイズする（面積平均）。
//
// **最近傍法にしてはいけない。** 1マスは 40〜115px あり、これを 24x24 に
// 落とすので最近傍だと 3〜5px おきの点をつまむ形になる。盤面座標が 1px ずれると
// つまむ点が総入れ替えになり、576次元ベクトルが別物になってしまう。
// 実測で、盤面座標を 1px ずらすだけで誤認識マスが 22 → 112（全891マス）に
// 増えていた。面積平均なら 1px のずれは各画素の重みがわずかに動くだけになる。
func resizeGray(src image.Image, w, h int) *image.Gray {
	srcBounds := src.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()

	dst := image.NewGray(image.Rect(0, 0, w, h))
	if srcW <= 0 || srcH <= 0 {
		return dst
	}
	// グレースケールなら画素を直接読む（`At` は 1 画素ごとに色をインタフェースへ詰める）。
	// 値は同じ（輝度 y の色を輝度に直すと y に戻る）
	sg, _ := src.(*image.Gray)
	for y := 0; y < h; y++ {
		y0 := srcBounds.Min.Y + y*srcH/h
		y1 := srcBounds.Min.Y + (y+1)*srcH/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0 := srcBounds.Min.X + x*srcW/w
			x1 := srcBounds.Min.X + (x+1)*srcW/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			sum, n := 0, 0
			if sg != nil {
				for sy := y0; sy < y1; sy++ {
					o := sg.PixOffset(x0, sy)
					for _, v := range sg.Pix[o : o+x1-x0] {
						sum += int(v)
					}
				}
				dst.Pix[y*dst.Stride+x] = uint8(sum / ((y1 - y0) * (x1 - x0)))
				continue
			}
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, b, _ := src.At(sx, sy).RGBA()
					sum += int((19595*r + 38470*g + 7471*b + 1<<15) >> 24)
					n++
				}
			}
			if n == 0 {
				continue
			}
			dst.SetGray(x, y, color.Gray{Y: uint8(sum / n)})
		}
	}
	return dst
}

// Detail は盤ごとの空判定の境目を使った `ClassifyCellDetail`。
// 分類器だけの判定（空/先手/後手 と向きの確信度）が要る呼び出し側のためのもので、
// 認識そのものは `Classify` を通すこと。
func (bo *BoardOrient) Detail(cell image.Image, boardColor uint8) (CellCategory, float64) {
	return classifyCellDetail(cell, boardColor, bo.emptyMax)
}
