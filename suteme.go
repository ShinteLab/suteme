package suteme

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sync"

	"github.com/ShinteLab/core/sfen"
	"github.com/ShinteLab/suteme/internal/detect"
	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/recognize"
	"github.com/ShinteLab/suteme/internal/region"
)

// ErrBoardNotFound は画像から盤面領域を特定できなかったことを表す
var ErrBoardNotFound = errors.New("盤面を検出できませんでした")

var (
	predictorMu sync.RWMutex
	predictor   Predictor // SetPredictor で明示指定、または既定探索の結果をキャッシュ
)

// SetPredictor は LoadSFEN が使う駒種推論器を差し替える。
// nil を渡すと既定の探索（LoadPredictor によるファイル探索）に戻る。
func SetPredictor(p Predictor) {
	predictorMu.Lock()
	defer predictorMu.Unlock()
	predictor = p
}

// defaultPredictor は既定の推論器を返す。
// カレントディレクトリ → 実行ファイルのディレクトリの順に探し、
// 見つかった結果はキャッシュする（失敗はキャッシュしないので、
// あとからファイルを置けば次の呼び出しで拾える）。
func defaultPredictor() (Predictor, error) {
	predictorMu.RLock()
	p := predictor
	predictorMu.RUnlock()
	if p != nil {
		return p, nil
	}

	dirs := []string{"."}
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe))
	}
	var lastErr error
	for _, dir := range dirs {
		found, err := LoadPredictor(dir)
		if err != nil {
			lastErr = err
			continue
		}
		predictorMu.Lock()
		if predictor == nil {
			predictor = found
		}
		p = predictor
		predictorMu.Unlock()
		return p, nil
	}
	return nil, lastErr
}

// LoadSFEN は画像から盤面を認識し、SFEN の盤面部分（'/' 区切りの9段）を返す。
// 手番・持ち駒・手数は付けない（suteme の責務は「画像 → 盤面」に閉じる）。
// 持ち駒や検証結果も要るなら Recognize を使う。
//
// 駒種の推論器はカレントディレクトリ、次に実行ファイルのディレクトリから
// 自動で読み込む（training_data_v10.bin → k-NN 優先、無ければ model_v10.json）。
// 明示的に指定する場合は SetPredictor / WithPredictor を使う。
//
// 既定では盤面の検証は行うがエラーにはしない。おかしい盤面をエラーにしたい場合は
// WithErrorOn / WithStrict を渡す（違反の内容は BoardError から取れる）。
func LoadSFEN(img image.Image, opts ...Option) (string, error) {
	r, err := Recognize(img, opts...)
	if r == nil {
		return "", err
	}
	return r.Board, err
}

// LoadSFENWith は推論器を指定して画像から SFEN 盤面文字列を認識する。
// LoadSFEN(img, WithPredictor(p), ...) と同じだが、こちらは推論器の指定が必須
// （nil なら ErrNoPredictor）。
func LoadSFENWith(img image.Image, p Predictor, opts ...Option) (string, error) {
	if p == nil {
		return "", ErrNoPredictor
	}
	return LoadSFEN(img, append([]Option{WithPredictor(p)}, opts...)...)
}

// Recognize は画像から盤面を認識し、駒数の検証結果と持ち駒の推定まで含めて返す。
//
// 検証で違反が見つかっても既定ではエラーにしない（画像から出てきた盤面が
// おかしいこと自体は異常ではないため）。WithErrorOn / WithStrict を指定した
// 場合は ErrInvalidBoard を包んだ *BoardError を返すが、**そのときも Result は
// 返す**ので、呼び出し側は「どこがおかしいか」を UI に出せる。
//
//	// 駒数がおかしければエラー。足りない駒は先手の駒台に置く
//	r, err := suteme.Recognize(img,
//	    suteme.WithErrorOn(sfen.CheckPieceCount|sfen.CheckKing),
//	    suteme.WithHandTo(suteme.HandBlack))
func Recognize(img image.Image, opts ...Option) (*Result, error) {
	cfg := defaultConfig().apply(opts)

	if img == nil {
		return nil, errors.New("画像がありません")
	}
	p := cfg.predictor
	if p == nil {
		var err error
		if p, err = defaultPredictor(); err != nil {
			return nil, err
		}
	}
	// 輝度を 1 回だけ作り、検出・検証・認識で使い回す（_docs/performance.md「認識の速さ」）。
	// 盤の矩形が分かっているなら、読むのは盤のまわりだけ
	area := img.Bounds()
	if cfg.region != nil {
		area = region.AroundBoard(img, cfg.region)
	}
	img = imaging.WithGrayPlane(img, area)
	br, conf, src := cfg.boardRegion(img)
	if br == nil {
		return nil, fmt.Errorf("%w（信頼度 %.0f%%）", ErrBoardNotFound, conf*100)
	}

	board, cells, bc, emptyMax := recognize.RecognizeBoardDetail(img, br, p)
	info := sfen.Inspect(board, cfg.checks)
	r := newResult(board, conf, info, cfg)
	r.Debug = &Debug{
		ImageBounds:  img.Bounds(),
		Region:       br.Bounds,
		RegionSource: src,
		Confidence:   conf,
		BoardColor:   bc,
		EmptyCover:   emptyMax,
		Predictor:    recognize.DescribePredictor(p),
		Cells:        cells,
	}

	if fatal := info.Filter(cfg.fatal); len(fatal) > 0 {
		return r, &BoardError{Board: board, Violations: fatal}
	}
	return r, nil
}

// ReadCells は盤 br の**指定したマスだけ**を読み、マスごとの結果を idx と同じ順で返す
// （idx は 行*9+列。0 = 上段の左＝9一。範囲外の番号は Row/Col が -1 の空の結果になる）。
//
// 中継を追いかける側が、変わったマスだけを読み直すための速い経路。**マスの読み方は
// Recognize と同じ**なので、同じ盤・同じマスなら `Result.Debug.Cells` と同じ結果になる
// （空/先手/後手・駒種・確信度・見えない印）。盤ごとの空判定の境目と見えないマスの判定は
// 盤全体から決まるので、読むマスが少なくてもその分の計算はかかる。
//
// br はそのまま使う（検出も `SnapToGrid` も通さない）。マス割り（`BoardRegion.Cells`）は
// 9 等分でなくてよい。前に読んだ `Debug.Cells` の Rect を並べて渡せば同じ切り出しになる。
// オプションのうち効くのは `WithPredictor` だけ（無ければ Recognize と同じ既定の推論器）。
func ReadCells(img image.Image, br *BoardRegion, idx []int, opts ...Option) ([]CellDebug, error) {
	if img == nil {
		return nil, errors.New("画像がありません")
	}
	if br == nil {
		return nil, errors.New("盤面の領域がありません")
	}
	cfg := defaultConfig().apply(opts)
	p := cfg.predictor
	if p == nil {
		var err error
		if p, err = defaultPredictor(); err != nil {
			return nil, err
		}
	}
	return recognize.ReadCellsDetail(img, br, p, idx), nil
}

// detectBoardRegion は認識に使う盤面領域・信頼度・領域の決め方を返す。
// グリッド検出（DetectBoard）を第一候補とし、信頼度が足りない場合のみ
// 「画像全体が盤面」の候補を試す。ikkyoku のガイド枠のように盤だけを
// 切り出した画像はグリッド線が画像端に来て検出が外れるため。
// どちらも MinBoardConfidence に届かなければ nil を返す。
func detectBoardRegion(img image.Image) (*BoardRegion, float64, RegionSource) {
	best := DetectBoard(img)
	conf := ValidateBoard(img, best) // br が nil なら 0
	src := RegionFromDetect

	if conf < detect.MinBoardConfidence {
		b := img.Bounds()
		whole := BoardRegionFromRect(b.Min.X, b.Min.Y, b.Max.X, b.Max.Y)
		if c := ValidateBoard(img, whole); c > conf {
			best, conf, src = whole, c, RegionFromWholeImage
		}
	}

	if conf < detect.MinBoardConfidence {
		return nil, conf, src
	}
	return best, conf, src
}
