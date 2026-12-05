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

// LoadStripData は帯の教師データを読む。
// **壊れたファイルはエラーにする**（空として読むと、次の保存で消える）。
func LoadStripData(path string) ([]StripSample, error) {
	return detect.LoadStripData(path)
}

// NewStripJudge はサンプルから判定器を作る。空なら nil。
func NewStripJudge(samples []StripSample) *StripJudge {
	return detect.NewStripJudge(samples)
}

// ReadStripData は帯データ（1マス滑りの判定器）を io.Reader から読む。
func ReadStripData(r io.Reader) ([]StripSample, error) {
	return detect.ReadStripData(r)
}

// ResetStripJudge はファイルからの自動探索に戻す。
func ResetStripJudge() {
	detect.ResetStripJudge()
}

// SaveStripData は帯の教師データを保存する（一時ファイル + rename）。
func SaveStripData(path string, samples []StripSample) error {
	return detect.SaveStripData(path, samples)
}

// SetStripJudge は使う帯判定器を明示指定する。
func SetStripJudge(j *StripJudge) {
	detect.SetStripJudge(j)
}

// SnapToGrid は外枠を**格子線そのもの**へサブピクセルで合わせ直す。
func SnapToGrid(img image.Image, br *BoardRegion) *BoardRegion {
	return detect.SnapToGrid(img, br)
}

// StripInput は帯（9マス分の細長い矩形）を判定器の入力ベクトルにする。
// vertical は「列の帯」＝縦長のとき true。転置して向きを揃える。
func StripInput(img image.Image, r image.Rectangle, vertical bool) []float64 {
	return detect.StripInput(img, r, vertical)
}

// StripJudge は「その帯が盤の中か外か」を返す k-NN。
type StripJudge = detect.StripJudge

// StripJudgeFrom は帯の判定器を io.Reader から作る（`SetStripJudge` に渡す）。
func StripJudgeFrom(r io.Reader, name string) (*StripJudge, error) {
	return detect.StripJudgeFrom(r, name)
}

// StripSample は帯 1 本の教師データ。Board が true なら盤の縁の帯。
type StripSample = detect.StripSample

// ValidateBoard は検出した盤面が妥当かチェックする。
// 戻り値は 0.0-1.0 の信頼度で、次の 2 つの積。
func ValidateBoard(img image.Image, br *BoardRegion) float64 {
	return detect.ValidateBoard(img, br)
}
