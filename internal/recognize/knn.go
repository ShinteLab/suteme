package recognize

import (
	"fmt"
	"image"
	"math"

	"github.com/ShinteLab/suteme/internal/imaging"
)

// KNN は近傍法による駒種認識器
// 学習処理が不要で、サンプルを追加した瞬間に反映される。
// ゲーム画面のように同じ駒がほぼ同一ピクセルで描画される画像では
// NN より安定して高精度になる。
//
// **駒種は最も近い 1 件で決める（k=1）。上位 5 件の多数決に戻さないこと。**
// 多数決では、近い正解 1 件が「少し遠いが数の多い別の駒種」に負ける。
// 学習データは歩が最も多いので、小さく薄い駒（墨の字しか拾えない実盤）が
// 歩に寄っていた。実測（233 局面、手動座標）:
//
//	                       全マス   駒種    駒種違い
//	局面 LOO   多数決(k=5)  97.4%   93.8%    449
//	           最近傍(k=1)  97.8%   94.9%    365
//	見た目 LOO 多数決(k=5)  91.4%   79.6%    519
//	           最近傍(k=1)  92.3%   81.7%    459
//
// 日付順（その日より前だけで学習して読む）でも 4 条件すべてで最近傍が上回る。
// k=3 / k=9 はどちらも k=5 と同じか悪い。票を件数で割る補正は歩への誤読を
// 減らすが、別の駒種違いが同じだけ増える（_docs/recognize.md「駒種認識 k-NN」の節）。
type KNN struct {
	// **空サンプルは別に持つ。** 駒種の比較にも向きの照合にも使わず、
	// 「既知の空パターンと一致するか」だけに使う別物なので、同じ配列に
	// 混ぜておくと走査のたびにラベルを見て弾くことになる。
	// しかも**学習データの 2/3 が空**（実測 65226 件中 44220 件）なので、
	// 分けておかないと駒サンプルの走査が 3 倍の距離を歩く。
	pieces  []TrainingSample // 駒サンプル（空を除く）
	empties []TrainingSample // 空サンプル（ClassEmpty）
	source  string           // 読み込み元のファイルパス（LoadPredictor が設定。デバッグ表示用）
}

// NewKNN はサンプルから k-NN 認識器を作る。サンプルが空なら nil
func NewKNN(samples []TrainingSample) *KNN {
	kn := &KNN{}
	for _, s := range samples {
		if len(s.Input) != inputSize || s.Label < 0 || s.Label >= numClasses {
			continue
		}
		if s.Label == ClassEmpty {
			kn.empties = append(kn.empties, s)
		} else {
			kn.pieces = append(kn.pieces, s)
		}
	}
	if len(kn.pieces)+len(kn.empties) == 0 {
		return nil
	}
	return kn
}

// Len は保持しているサンプル数を返す
func (kn *KNN) Len() int {
	return len(kn.pieces) + len(kn.empties)
}

// PieceDistance は駒サンプル（空を除く）への最近傍の2乗距離を返す。
// 一致するサンプルが無ければ +Inf。
//
// **nil でも落ちない。** `NewKNN` はサンプルが無ければ nil を返すので、
// `SetOrientMatcher(NewKNN(...))` のように**型付きの nil が
// インタフェースに入る**ことがある（呼ぶ側では nil 判定にかからない）。
// 距離を +Inf で返せば「照合できない」として扱われ、向きは分類器に落ちる。
func (kn *KNN) PieceDistance(cell image.Image) float64 {
	if kn == nil {
		return math.Inf(1)
	}
	input := CellToInput(cell)
	best := noDist
	for _, s := range kn.pieces {
		if d, ok := dist2(input, s.Input, best); ok {
			best = d
		}
	}
	return distFloat(best)
}

// ConcurrentPredict は「複数のゴルーチンから同時に Predict を呼んでよい」の表明
// （`ConcurrentPredictor`）。k-NN は学習データを読むだけで何も書き換えない。
func (kn *KNN) ConcurrentPredict() {}

// Debug は認識結果に載せる推論器の素性を返す（DebugPredictor）。
func (kn *KNN) Debug() PredictorDebug {
	return PredictorDebug{
		Kind:   "knn",
		Source: kn.source,
		Detail: fmt.Sprintf("k=1, samples=%d", kn.Len()),
	}
}

// emptyMatchMax は空マスと判定する空サンプルへの最近傍距離の上限（EmptyDistNorm で正規化後）。
//
// **空は「空サンプルに十分近く、かつ駒サンプルより近い」ときだけ空**（`matchesEmpty`）。
// 上限を外して距離の比較だけにしてはいけない。模様の無い空マスは勾配がほとんど無く、
// 特徴がほぼ原点に写る（`gradientFloor`）。原点はどの駒ベクトルからもそこそこ近いので、
// 初めて見る盤の駒（駒サンプルまで遠い）が空に飲まれる。
//
// 実測（v11。見た目LOO 252 局面 / 24 束・手動座標。空→駒 / 駒→空 のマス数）:
//
//	上限                  0.05     0.055    0.06    0.065    0.07    0.08
//	全件                 13 / 3    8 / 3      —     5 / 17     —       —
//	配布用（4000/class） 19 / 3   10 / 3    9 / 5   8 / 14   6 / 47  6 / 220
//
// **0.06 を超えると駒が空に飲まれ始める**ので、駒→空が増えない範囲の 0.055 を採る
// （v10 は 0.05。配布用に空サンプルを間引くと、届かない空マスが駒に化けるため上げた）。
const emptyMatchMax = 0.055

// EmptyDistNorm は距離の正規化係数（2 * 次元数 * 倍率の 2 乗）。入力ベクトルは 2 乗和が
// 次元数 * 倍率の 2 乗になるよう揃えてあるので、これで割ると 0（一致）〜1（直交）の値になる
const EmptyDistNorm = 2 * inputSize * inputScale * inputScale

// emptyDistCap は空サンプルへの距離を測るときの打ち切り上限（2 乗距離）。
// 要るのは「emptyMatchMax より近いか」だけなので、最初からこの値を上限にしてよい。
const emptyDistCap = emptyMatchMax * EmptyDistNorm

// noDist は「まだ相手がいない」距離（2 乗距離は最大でも 576 * 255^2 = 3745 万）。
const noDist int32 = math.MaxInt32

// distFloat は 2 乗距離を実数にする（相手がいなければ +Inf）。
func distFloat(d int32) float64 {
	if d == noDist {
		return math.Inf(1)
	}
	return float64(d)
}

// distLimit は実数の上限を整数の上限にする（整数の距離 d について d < limit と同じ意味になる）。
func distLimit(limit float64) int32 {
	if limit >= float64(noDist) {
		return noDist
	}
	return int32(math.Ceil(limit))
}

// dist2 は 2乗距離を返す。limit 以上になった時点で打ち切り、false を返す。
//
// **整数なので厳密**（足す順序にも打ち切りの有無にも依らない）。打ち切りが変えるのは
// 「捨てる相手にどれだけ時間をかけるか」だけで、残った相手の距離も順位も動かない。
//
// k-NN の時間はほぼ全部がここ。判定は `knnDistCheck` 次元ごと（1 次元ごとだと比較のほうが
// 加算より高くつく）、和は 4 本に分ける（前の足し算の結果を待たずに済む）。
func dist2(a, b []uint8, limit int32) (int32, bool) {
	a, b = a[:inputSize], b[:inputSize]
	d := int32(0)
	for j := 0; j < inputSize; j += knnDistCheck {
		x, y := (*[knnDistCheck]uint8)(a[j:]), (*[knnDistCheck]uint8)(b[j:])
		var s0, s1, s2, s3 int32
		for i := 0; i+3 < knnDistCheck; i += 4 {
			e0, e1 := int32(x[i])-int32(y[i]), int32(x[i+1])-int32(y[i+1])
			e2, e3 := int32(x[i+2])-int32(y[i+2]), int32(x[i+3])-int32(y[i+3])
			s0 += e0 * e0
			s1 += e1 * e1
			s2 += e2 * e2
			s3 += e3 * e3
		}
		if d += s0 + s1 + s2 + s3; d >= limit {
			return 0, false
		}
	}
	return d, true
}

// knnDistCheck は打ち切りを確かめる間隔（次元数）。inputSize を割り切る 4 の倍数にすること
const knnDistCheck = 64

// nearestTwo は「最も近い駒種」と「それ以外で最も近い駒種」を保つ。
//
// 2 位の距離は確信度にだけ使う（`pieceConf`）。**2 位の距離を打ち切りに渡せる**
// ので、全件を最後まで足す必要は無い（1 位も 2 位も動かせない相手は、
// 2 位の距離を超えた時点で捨ててよい）。
type nearestTwo struct {
	d1, d2 int32 // 1 位の距離・1 位と違う駒種で最も近い距離（いなければ noDist）
	l1     int
}

func newNearestTwo() nearestTwo {
	return nearestTwo{d1: noDist, d2: noDist, l1: -1}
}

func (t *nearestTwo) push(d int32, label int) {
	switch {
	case d < t.d1:
		if label != t.l1 {
			t.d2 = t.d1
		}
		t.d1, t.l1 = d, label
	case d < t.d2 && label != t.l1:
		t.d2 = d
	}
}

// pieceConfSpread は確信度の伸ばし方（`pieceConf`）。
const pieceConfSpread = 0.12

// pieceConf は 1 位と 2 位の駒種の距離から確信度を作る。拮抗していれば 0.5、
// 差が開くほど 1 に近づく（`confFromDist` と同じ意味）。
//
// **ikkyoku はこの値をマスごとの費用にそのまま使う**（修復の予算・下限 0.15）ので、
// 多数決の頃の重み比率と同じ尺度に寄せてある。`confFromDist` の素の値は
// 0.5 付近に固まる（2 乗距離どうしの比なので差が出にくい）ため、
// 0.5 からの差を `pieceConfSpread` で割って伸ばし、1 で頭打ちにする。
// 実測（見た目 LOO の駒マス）で、正しいマスの平均 0.94・誤ったマス 0.68・
// 0.6 未満 10.8%（多数決の頃は 0.93・0.68・11.7%）。
// **誤りの見分けは多数決の頃より良い**（AUC 0.834 → 0.886。局面 LOO では 0.887 → 0.911）。
func pieceConf(t nearestTwo) float64 {
	c := 0.5 + (confFromDist(distFloat(t.d2), distFloat(t.d1))-0.5)/pieceConfSpread
	if c > 1 {
		return 1
	}
	return c
}

// nearestEmpty は空サンプルへの最近傍距離を返す（`limit` で頭打ち。
// 2 乗距離のまま。通常の一致判定なら `emptyDistCap`）。
//
// 空には向きが無いので、そのままと 180 度回した版の近いほうで測る
// （空サンプルは回転させずに 1 通りしか持っていない）。
func (kn *KNN) nearestEmpty(full [2][]uint8, limit int32) int32 {
	best := limit
	for _, s := range kn.empties {
		for _, in := range full {
			if d, ok := dist2(in, s.Input, best); ok {
				best = d
			}
		}
	}
	return best
}

// NearestEmpty は空サンプルへの最近傍の 2 乗距離を上限なしで返す（`nearestEmpty`）。
// 調べ物（`TestEmptiedPiecesRead` の距離の表示）のための口で、認識には使わない。
func NearestEmpty(kn *KNN, full [2][]uint8) float64 {
	return distFloat(kn.nearestEmpty(full, noDist))
}

// emptyVsPiece は「空サンプルのほうが近い」とみなす倍率。空サンプルへの最近傍が、
// 駒サンプルへの最近傍のこの倍より近ければ空の側に倒す（`matchesEmpty`）。
//
// 空はマス全体、駒はマスの中央で測るので、2 つの距離は同じ尺度ではない。
// 倍率 1.0 だと初めて見る盤の空マスが駒に化ける（見た目LOO で 空→駒 10。1.5 で 3）。
// 1.5〜3.0 は同じ成績（`overturnEmpty` の表）。
const emptyVsPiece = 1.5

// matchesEmpty はマスが空サンプルと一致するかと、空サンプルへの最近傍の 2 乗距離を返す。
// pieceDist は駒サンプルへの最近傍の 2 乗距離（向きを決めた近いほう）。
//
// 一致＝空サンプルへの最近傍が `emptyMatchMax` 未満で、かつ駒サンプルへの最近傍の
// `emptyVsPiece` 倍より近い。空サンプルはマス全体で作ってあるので、こちらもマス全体で測る
// （`CellToInputFull`）。空には向きが無いので、そのままと 180 度回した版の近いほうで測る。
func (kn *KNN) matchesEmpty(cell, rotated image.Image, pieceDist int32) (int32, bool) {
	limit := distLimit(math.Min(emptyDistCap, distFloat(pieceDist)*emptyVsPiece))
	full := [2][]uint8{CellToInputFull(cell), CellToInputFull(rotated)}
	e := kn.nearestEmpty(full, limit)
	return e, e < limit
}

// Predict はマス画像から駒種を推論する
//
// 空マス（ClassEmpty）は既知の空パターンとの一致で判定する（`matchesEmpty`）。
// 駒種は空を除いたサンプルの最近傍 1 件で決める（`KNN` のコメント）。
// 信頼度は 1 位と 2 位の駒種の距離の差（`pieceConf`）。
func (kn *KNN) Predict(cell image.Image) (int, float64) {
	top := kn.scanTwo(CellToInput(cell))
	if e, ok := kn.matchesEmpty(cell, imaging.Rotate180(cell), top.d1); ok {
		return ClassEmpty, confFromDist(distFloat(top.d1), distFloat(e))
	}
	if top.l1 < 0 {
		return 0, 0
	}
	return top.l1, pieceConf(top)
}

// confFromDist は勝った側の距離と負けた側の距離から信頼度を作る。
// 差が開くほど 1 に近づき、拮抗していれば 0.5 に近づく
func confFromDist(loser, winner float64) float64 {
	if math.IsInf(loser, 1) {
		return 1
	}
	if sum := loser + winner; sum > 0 {
		return loser / sum
	}
	return 0.5
}

// scanTwo は駒サンプルを 1 回走査して、1 位と 2 位の駒種を返す。
func (kn *KNN) scanTwo(input []uint8) nearestTwo {
	top := newNearestTwo()
	for _, s := range kn.pieces {
		if d, ok := dist2(input, s.Input, top.d2); ok {
			top.push(d, s.Label)
		}
	}
	return top
}

// nearerThan は limit より近い駒サンプルがあるかを返す。
func (kn *KNN) nearerThan(input []uint8, limit int32) bool {
	for _, s := range kn.pieces {
		if _, ok := dist2(input, s.Input, limit); ok {
			return true
		}
	}
	return false
}

// matchPiece は向き（そのまま / 180 度）と、その向きでの 1 位・2 位の駒種を一度に求める。
// rot は cell を 180 度回したもの。guessDown は先に試す向きで、**答えは guessDown に依らない**
// （当たっていれば走査が 1 回と少しで済む、というだけ）。
//
// 向きの規則は `PieceDistance` を 2 回呼んで比べるのと同じ: そのままのほうが近いか同じなら
// 先手、180 度のほうが真に近ければ後手。先に試した向きの最近傍距離が分かっていれば、
// もう一方は「それより近いサンプルがあるか」だけ見ればよく、ほとんどのサンプルを
// 数十次元で打ち切れる。
func (kn *KNN) matchPiece(cell, rot image.Image, guessDown bool) (down bool, top nearestTwo) {
	inUp, inDown := CellToInput(cell), CellToInput(rot)
	if !guessDown {
		tU := kn.scanTwo(inUp)
		if kn.nearerThan(inDown, tU.d1) {
			return true, kn.scanTwo(inDown)
		}
		return false, tU
	}
	tD := kn.scanTwo(inDown)
	// 「近いか同じ」を dist2 の「limit 未満」で見るために、limit を 1 つ上の値にする
	if kn.nearerThan(inUp, min(tD.d1, noDist-1)+1) {
		return false, kn.scanTwo(inUp)
	}
	return true, tD
}

// predictMatched は matchPiece の結果から `Predict` と同じ答えを作る。
// ncell は向きを正規化したマス、other はその 180 度。
func (kn *KNN) predictMatched(ncell, other image.Image, top nearestTwo) (int, float64) {
	if e, ok := kn.matchesEmpty(ncell, other, top.d1); ok {
		return ClassEmpty, confFromDist(distFloat(top.d1), distFloat(e))
	}
	return top.l1, pieceConf(top)
}
