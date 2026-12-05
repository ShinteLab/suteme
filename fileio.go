package suteme

import (
	"bufio"
	"io"
)

// quantize は float32 の精度へ丸める（ファイル表現と揃えるため。CellToInput 参照）
func quantize(v float64) float64 { return float64(float32(v)) }

// asPeeker は Peek できる Reader にする。
// 既に bufio.Reader ならそのまま使う（二重にバッファしない）。
func asPeeker(r io.Reader) *bufio.Reader {
	if br, ok := r.(*bufio.Reader); ok {
		return br
	}
	return bufio.NewReaderSize(r, 1<<20)
}
