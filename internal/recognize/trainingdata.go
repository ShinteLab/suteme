package recognize

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/ShinteLab/suteme/internal/fileio"
)

// TrainingData は学習データ
type TrainingData struct {
	Samples []TrainingSample `json:"samples"`
}

type TrainingSample struct {
	Input []float64 `json:"input"`
	Label int       `json:"label"`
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
			s.Input[i] = fileio.Quantize(s.Input[i])
		}
	}
	return &data, nil
}

// ReadTrainingData は学習データを io.Reader から読む。
// バイナリ（現行）と旧 JSON のどちらでも読める（`LoadTrainingData` と同じ）。
func ReadTrainingData(r io.Reader) (*TrainingData, error) {
	br := fileio.AsPeeker(r)
	head, err := br.Peek(1)
	if err != nil {
		return nil, err
	}
	if head[0] == '{' {
		return readTrainingDataJSON(br)
	}
	return readTrainingData(br)
}
