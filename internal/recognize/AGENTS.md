# internal/recognize の AGENTS.md

81 マスを読んで盤面にする層（k-NN・向きの回転照合・空の判定）と、学習データの形式。
**処理の流れ・理由・実測は `_docs/recognize.md`、ファイルの形式と配り方は `_docs/distribution.md`**（触る前に読むこと）。
速くする変更なら `_docs/performance.md` も。

| ファイル | 役割 |
|---|---|
| `predictor.go` | **推論器の約束と読み込み**: `Predictor` / `OrientationMatcher` / `ConcurrentPredictor`・素性 `PredictorDebug`・`LoadPredictor` / `PredictorFrom`・学習データのファイル名（`DefaultDataFile` ほか）|
| `recognize.go` | **盤面の認識**: 81マスを読んで盤面文字列にする（`RecognizeBoard` / `RecognizeBoardDetail`）・指定したマスだけを読む（`ReadCellsDetail`）・マスを 1 つ読む（`readCell`。どちらもこれを通る）・マスごとの記録 `CellDebug`・マスの並列化（`recognizeCells`）|
| `boardorient.go` | **空/先手/後手の判定**: `BoardOrient` / `ClassifyCellFor`（向きの回転照合）・分類器の「空」を照合で駒に戻す（`overturnEmpty`）|
| `knn.go` | **駒種認識(k-NN)**: 学習不要・最近傍 1 件で駒種を決める。現在の主認識器。1 位と 2 位の駒種の距離（`nearestTwo` / `dist2`。8bit の整数で厳密）と確信度（`pieceConf`）|
| `model.go` | **駒種認識(NN推論)**: gobrain `Model` の読み込み（`LoadModel` / `ReadModel`）と推論（小さなモデルを配る使う側のための公開 API。主認識器は k-NN で、学習サーバは使わない）|
| `orient.go` | **向き照合データの探索**: `orient_data_v4.bin`・`SetOrientMatcher` / `OrientMatcherFrom`（NN を配る構成の穴埋め）|
| `feature.go` | **入力ベクトル**: マスの中央の切り出し（`CellToInput` / `SampleInput`）・勾配方向の特徴（`gradientVector`。40px・8x8 セル・9 方向 = 576 次元を 8bit の整数で持つ）|
| `trainingdata.go` | **学習データ**: `TrainingData` / `TrainingSample`・ファイル形式（8bit のバイナリ。`SaveTrainingData` / `LoadTrainingData` / `ReadTrainingData`）|
| `label.go` | **クラスとラベル**: 駒種 14 + 空のクラス番号・`LabelToClass` / `ClassToLabel`・`InputSize` / `NumClasses` |

検出（`internal/detect/visible.go` の `HiddenCellsWith`）を参照してよい（上向きではない）。

## 守る約束

マスの読み方（`BoardOrient.Classify` / `readCell`）と学習データの版の約束は、学習側にもまたがるのでルートの `AGENTS.md` にある。

- 向きは回転照合が主で、分類器（幅プロファイル）は照合できないときの控え。足し合わせない
- 駒種は最近傍 1 件（k=1）。クラスの偏りを補正しない
- **確信度（`pieceConf`）の尺度は ikkyoku がマスごとの費用に使っている。** 変えるなら ikkyoku 側も直す
- 空の判定の上限（`emptyMatchMax`）を外して距離の比較だけにしない（初めて見る盤の駒が空に飲まれる）
- 推論器を並列に呼んでよいかは推論器が決める（`ConcurrentPredictor`）。名乗らない推論器は逐次
- 入力ベクトルは 8bit の整数（`gradientVector` で丸める。ファイルから読んだサンプルと作り直したサンプルを `MergeSamples` が畳めるように）
