// Package fileio は学習データ・帯データのファイル表現の下回り（float32 への丸め・先読みできる Reader）。
package fileio

import (
	"bufio"
	"io"
)

// Quantize は float32 の精度へ丸める（ファイル表現と揃えるため。CellToInput 参照）
func Quantize(v float64) float64 { return float64(float32(v)) }

// AsPeeker は Peek できる Reader にする。
// 既に bufio.Reader ならそのまま使う（二重にバッファしない）。
func AsPeeker(r io.Reader) *bufio.Reader {
	if br, ok := r.(*bufio.Reader); ok {
		return br
	}
	return bufio.NewReaderSize(r, 1<<20)
}
