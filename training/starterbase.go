package training

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/recognize"
)

// 入門用モデルを土台にした学習（_docs/starter-model.md「土台にして育てる」）。
//
// データディレクトリの `starter/` に書き出した入門用モデル（`ExportStarter` の一式）を置くと、
// 学習のたびに**教えた盤の下へ敷く**。教えた盤だけの学習データは最初の数枚のあいだ入門用モデルに負けるため。
//
//   - 学習データ（`dataFile`）と帯（`stripFile`）には**土台も合わせて書く**（帯は教えた盤が溜まるまで。
//     `starterStripUntil`）。読む側（ikkyoku など）は土台を知らなくてよい
//   - 土台そのものは書き換えない。学習データのファイルを消してゼロから作り直しても、土台は敷き直される

// starterDir は土台にする入門用モデルの置き場所（データディレクトリの下）。
const starterDir = "starter"

// starterStripUntil は土台の帯を敷くのをやめる、教えた帯の本数（1 局面 8 本なので 10 局面ぶん）。
//
// 帯は**実物が 10 局面ぶん溜まれば実物だけのほうが滑らない**（_docs/starter-model.md「土台にして育てる」）。
// 描いた盤の帯が投票に混じり続けると、直せていた滑りが残る。駒のほうは敷いたままのほうが良い。
const starterStripUntil = 10 * 8

// starterBase は土台の中身。無ければ両方とも空。
type starterBase struct {
	samples []recognize.TrainingSample
	strips  []detect.StripSample
}

// loadStarterBase は土台を読む。`starter/` が無い（空も含む）なら空を返す。
//
// ⚠️ **置いてあるのに読めないときはエラーにする**（版が合わない・壊れている）。黙って土台なしで学習すると、
// 教えた盤だけのモデルになって読めなくなったように見え、理由が分からない。
func loadStarterBase() (starterBase, error) {
	names, err := os.ReadDir(starterDir)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(names) == 0) {
		return starterBase{}, nil
	}
	if err != nil {
		return starterBase{}, fmt.Errorf("入門用モデルが読めません: %w", err)
	}
	b, err := readPack(starterDir)
	if err != nil {
		return starterBase{}, fmt.Errorf("入門用モデル（%s）が読めません: %w", starterDir, err)
	}
	return b, nil
}

// layStrips は土台の帯 base の上に、教えた盤の帯 taught を足す。taught が十分あれば土台は使わない。
func layStrips(base, taught []detect.StripSample) []detect.StripSample {
	if len(taught) >= starterStripUntil {
		return taught
	}
	return slices.Concat(base, taught)
}

// readPack は書き出した一式（`writePack`）を読む。`.gz` を先に見て、無ければ圧縮しないほうを読む。
// 帯は無くてもよい（書き出しでも省かれることがある）。
func readPack(dir string) (starterBase, error) {
	var b starterBase
	err := readPackFile(dir, recognize.DefaultDataFile, func(r io.Reader) error {
		data, err := recognize.ReadTrainingData(r)
		if err == nil {
			b.samples = data.Samples
		}
		return err
	})
	if err != nil {
		return starterBase{}, err
	}
	if len(b.samples) == 0 {
		return starterBase{}, fmt.Errorf("%s が空です", recognize.DefaultDataFile)
	}
	err = readPackFile(dir, stripFile, func(r io.Reader) error {
		b.strips, err = detect.ReadStripData(r)
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return starterBase{}, err
	}
	return b, nil
}

func readPackFile(dir, name string, read func(io.Reader) error) error {
	path := filepath.Join(dir, name+".gz")
	f, err := os.Open(path)
	gz := err == nil
	if errors.Is(err, fs.ErrNotExist) {
		path = filepath.Join(dir, name)
		f, err = os.Open(path)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	if gz {
		zr, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		defer zr.Close()
		r = zr
	}
	if err := read(r); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// loadRecognizer は起動時の k-NN と帯の判定器を読み込む。学習データ・帯のファイルを優先し、
// **まだ無ければ土台だけで動かす**（最初の 1 枚から推論候補が出る）。
//
// 学習した後で `starter/` を置いた・替えたときは、次の学習で敷き直される（ここでは混ぜない。
// 画面の認識を、書いてあるファイルを読む側と同じ中身にしておくため）。
func loadRecognizer() {
	base, err := loadStarterBase()
	if err != nil {
		logger().Error("入門用モデルを土台にできません", "err", err)
	}

	samples, from := base.samples, starterDir
	if data, path := loadExistingTrainingData(); data != nil {
		samples, from = data.Samples, path
	}
	if kn := recognize.NewKNN(samples); kn != nil {
		modelLock.Lock()
		knn = kn
		modelLock.Unlock()
		logger().Info("Built k-NN", "samples", kn.Len(), "file", from)
	}

	// 盤の縁の帯の判定器（1マス滑りの補正）。無ければ補正しないだけ
	strips, from := base.strips, starterDir
	if ss, err := detect.LoadStripData(stripFile); err == nil && len(ss) > 0 {
		strips, from = ss, stripFile
	}
	if j := detect.NewStripJudge(strips); j != nil {
		detect.SetStripJudge(j)
		logger().Info("Loaded strip judge", "file", from, "strips", j.Samples())
	}
}
