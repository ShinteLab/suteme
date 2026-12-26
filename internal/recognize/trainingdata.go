package recognize

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ShinteLab/suteme/internal/fileio"
)

// TrainingData は学習データ
type TrainingData struct {
	Samples []TrainingSample
}

// TrainingSample は学習データの 1 件。
type TrainingSample struct {
	Input []uint8 // 入力ベクトル（`SampleInput`。長さ inputSize）
	Label int     // クラス（label.go）
}

// 学習データファイルのバイナリ表現。
//
//	ヘッダ 16 バイト
//	  magic     [8]byte  "SUTEMETD"
//	  version   uint16   = 7
//	  inputSize uint16   = 576
//	  count     uint32   サンプル数
//	以降 count 件
//	  label     int32
//	  input     [inputSize]uint8
//
// すべてリトルエンディアン。v10 までは input が float32 だった（1 件 2.3KB → 580 バイト）。
//
// **version は入力ベクトルの表現が変わったら上げる。** 中身が別の特徴（v8 までの輝度 = 4、
// v9 の勾配方向 = 5、v10 の中央の切り出し = 6、v11 の 8bit と外周マスの切り出し = 7）なら読んではいけない。
// 版はファイル名（`DefaultDataFile`）でも分けてあるが、**焼き込んで配る側は名前を通らない**
// （`PredictorFrom`）ので、古い配布セットを新しいコードが黙って読むのをここで止める。
const (
	trainingDataVersion = 7
	trainingDataHeader  = 16
	trainingDataRecord  = 4 + inputSize
	// trainingDataBlock は読み込むときに一度に確保する件数（`readTrainingData`）
	trainingDataBlock = 4096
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

	buf := make([]byte, trainingDataRecord)
	for _, s := range data.Samples {
		if len(s.Input) != inputSize {
			return fmt.Errorf("入力長が %d ではありません: %d", inputSize, len(s.Input))
		}
		binary.LittleEndian.PutUint32(buf, uint32(int32(s.Label)))
		copy(buf[4:], s.Input)
		if _, err := w.Write(buf); err != nil {
			return err
		}
	}
	return nil
}

// LoadTrainingData は学習データをファイルから読み込む。版の違うファイルはエラーにする。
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

	// 入力ベクトルは大きな塊にまとめて持つ（k-NN は全件を順に読むので、並んでいるほうが速い）。
	// 件数はヘッダの言い値なので、一度に全部は確保しない（壊れたファイルで大きく取らない）
	data := &TrainingData{}
	buf := make([]byte, trainingDataRecord*trainingDataBlock)
	for i := 0; i < count; {
		k := min(count-i, trainingDataBlock)
		if got, err := io.ReadFull(r, buf[:k*trainingDataRecord]); err != nil {
			return nil, fmt.Errorf("%d 件目が読めません: %w", i+got/trainingDataRecord, err)
		}
		block := make([]uint8, k*inputSize)
		for j := 0; j < k; j++ {
			rec := buf[j*trainingDataRecord : (j+1)*trainingDataRecord]
			in := block[j*inputSize : (j+1)*inputSize : (j+1)*inputSize]
			copy(in, rec[4:])
			data.Samples = append(data.Samples, TrainingSample{
				Input: in,
				Label: int(int32(binary.LittleEndian.Uint32(rec))),
			})
		}
		i += k
	}
	return data, nil
}

// ReadTrainingData は学習データを io.Reader から読む（`LoadTrainingData` と同じ）。
func ReadTrainingData(r io.Reader) (*TrainingData, error) {
	return readTrainingData(fileio.AsPeeker(r))
}
