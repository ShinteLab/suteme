package suteme

// internal/detect の公開名の窓口（中身はそちら。`go doc` で読める説明もそちらにある）。

import (
	"image"
	"io"

	"github.com/ShinteLab/suteme/internal/detect"
)

// DefaultStripFile は帯の教師データの既定のファイル名。
// **駒種の学習データとは別ファイル**（入力の意味が違う）。
const DefaultStripFile = detect.DefaultStripFile

// DetectBoard は画像から盤面領域を検出する。
func DetectBoard(img image.Image) *BoardRegion {
	return detect.DetectBoard(img)
}

// HiddenCells は 81マスそれぞれが「見えない」（手や頭などが被っている）かを返す。
// 添字は [段][筋の左から]（[0][0] が 9一）。`Recognize` の `Debug.Cells[].Hidden` と同じもの。
func HiddenCells(img image.Image, br *BoardRegion) [9][9]bool {
	return detect.HiddenCells(img, br)
}

// ReadStripData は帯データ（1マス滑りの判定器）を io.Reader から読む。
// LoadStripJudge は帯の判定器（盤の縁の判定データ `DefaultStripFile`）をファイルから作る（`SetStripJudge` に渡す）。
func LoadStripJudge(path string) (*StripJudge, error) {
	return detect.LoadStripJudge(path)
}

// ResetStripJudge はファイルからの自動探索に戻す。
func ResetStripJudge() {
	detect.ResetStripJudge()
}

// SetStripJudge は使う帯判定器を明示指定する。
func SetStripJudge(j *StripJudge) {
	detect.SetStripJudge(j)
}

// StripJudge は「その帯が盤の中か外か」を返す k-NN。
type StripJudge = detect.StripJudge

// StripJudgeFrom は帯の判定器を io.Reader から作る（`SetStripJudge` に渡す）。
func StripJudgeFrom(r io.Reader, name string) (*StripJudge, error) {
	return detect.StripJudgeFrom(r, name)
}

// ValidateBoard は検出した盤面が妥当かチェックする。
// 戻り値は 0.0-1.0 の信頼度。格子が外枠の先まで続いているもの（碁盤・方眼・表の一部）は 0。
func ValidateBoard(img image.Image, br *BoardRegion) float64 {
	return detect.ValidateBoard(img, br)
}
