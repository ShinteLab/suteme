# suteme

将棋盤の画像から盤面状態を解析して SFEN 形式で出力する Pure Go プロジェクト。

**目標は「どんな盤の画像からでも局面を割り出す」こと。** 特定の盤（同じ中継・
同じゲーム画面）だけを読みたいなら、その盤を多く学習させれば済むので、それは
目標ではない。**この 1 行で学習データの集め方と評価指標が決まる**（種類を優先して
集め、実力は「その見た目を丸ごと学習から外した成績」で測る。「同じ出所を厚く」の
節に出てくる数字は、この目標のもとで読むこと）。

## モジュール / 位置づけ

独立した Go モジュール `github.com/ShinteLab/suteme`。
import パスは `github.com/ShinteLab/suteme`, `github.com/ShinteLab/suteme/training`。
`core` は**タグで引いている**（`v0.2.0`。2026-10-05 に `replace ../core` から切り替えた）。
手元の `core` を直しても、タグを打って `go get github.com/ShinteLab/core@<タグ>` するまで suteme には入らない。
プロジェクト横断の方針は親ディレクトリの `AGENTS.md` を参照。
**課題は `TODO.md` にまとめてある**（未解決のものはすべてそちら）。直したものの経緯と
試して駄目だったものの記録は `_docs/history.md`（「資料」の節）。

### リリース（`_cmd/version.go`）

**suteme の版は `_cmd/version` が唯一の正**（中身は `0.2.6` のような `X.Y.Z` だけ）。
タグ打ちは手でやらずに次のコマンドで行う（どのディレクトリから実行してもよい）:

```
go run _cmd/version.go          # v+今の版のタグがあれば patch を上げる。無ければ今の版のまま
go run _cmd/version.go -bump    # patch / minor / major を対話で選ぶ（Enter = patch）
go run _cmd/version.go 1.2.3    # 版を指定する
go run _cmd/version.go -print   # 今の版を表示するだけ
```

やることは順に「go.mod に `replace` が無いか確かめる → `go build ./...` →
`_cmd/version` を書き換えてそれだけをコミット（`chore: suteme X.Y.Z`）→ HEAD に軽量タグ `vX.Y.Z`」。
途中で失敗したらそこで止まり、何も書き換えない。

- **push はしない。** 最後に `git push origin <ブランチ> vX.Y.Z` を表示するので、それを手で流す
  （push の前に使う側から取りに行かないこと。親の AGENTS.md）
- 直前のリリースのあと何もコミットしていなければ何もしない（同じ中身で patch だけ上がるのを防ぐ）
- 上げた先のタグがすでにあれば止まる（`_cmd/version` とタグがずれている。手で直す）
- 未コミットの変更があれば知らせる（**タグのコミットには入らない**ので、先にコミットしておく）

**版はコードから `suteme.Version()` で読める**（ルートの `version.go` が `_cmd/version` を `go:embed` する）。
学習サーバはタブの右端に `suteme 0.2.7 (e8ba346)` の形で出す（`/api/version`。ローカル限定）。
- **`training` からは `_cmd/version` を直接埋め込めない**（`go:embed` はそのパッケージのディレクトリより下しか見ない）
  ので、ルートのパッケージで埋め込んで公開している
- リリースの間のコミットでも版は直前のリリースのままなので、**ビルド情報があればコミットを添える**
  （`go build` / `go install` したもの。未コミットの変更があれば「+変更あり」）。`go run` では付かない

依存:

- `github.com/goml/gobrain` — 駒種認識の NN
- `github.com/ShinteLab/core/sfen`, `github.com/ShinteLab/core/usi` — **SFEN / USI の仕様。自前実装は持たない**
  （`board.go` / `komadai.go` / `recognize.go` から利用）
- `github.com/ShinteLab/core/web` — 共有フロント資産。`training/server.go` が `embed.FS` を配信（後述）

SFEN の駒文字マッピングや盤面文字列の組み立てを suteme 側に書き足さないこと。
必要なら `core/sfen` に足して、Go 側テストと `core/web/test.mjs` の両方を揃える。

---

## テストの走らせ方

**`data/` の局面が増えるほど費用が伸びる。3 段階に分けてある。**

```powershell
go test -short ./...                  # 28s   いま書いたコードが通るか（239 局面・2026-10-11）
go test ./...                         # 2分13秒  判定を持つテスト全部（既定）
$env:SUTEME_SLOW=1; go test -timeout 6h ./...   # 計測まで全部
```

**データをリポジトリの外に置いているなら `SUTEME_DATA_DIR` で渡すこと**（`data/` と学習データを持つ
ディレクトリ。学習サーバに位置引数で渡すものと同じ。例 `_cmd/suteme-training/training_data`）。
テストは `data/` をリポジトリの直下（worktree なら本体の直下）でしか探さないので、渡さないと
**データを使うテストが全部スキップになり、通ったように見える**。

**分ける基準は「合否を判定するか」。**

| 段 | 中身 |
|---|---|
| `-short` | 重い leave-one-out（`TestShiftRobustness` / `TestUnslipHoldout`）を外す |
| 既定 | **t.Error を持つテストは全部走る。** 落ちうるものを外さない |
| `SUTEME_SLOW=1` | `t.Error` を 1 つも持たない計測（`TestKNNHoldout` / `TestKNNCellHoldout` / `TestLearningCurve` / `TestSameSourceEffect` / `TestEvaluateSavedBoards` / `TestSourceCoverage` / `TestVarietyVsThickness` / `TestLookHoldout`）と、判定に使っていない数字（`TestShiftRobustness` の +2/+4px と局面ホールドアウト）|

**`SUTEME_SLOW` はファイルを書き換えるものには効かない。**
`SUTEME_REBUILD`（学習データの作り直し）と CSV を吐くダンプ系
（`SUTEME_LOOKSIG` / `SUTEME_LOOKHELP` / `SUTEME_LOOKCHECK` / `SUTEME_ORIENT` / `SUTEME_EMPTIED`）は
別の名前のまま＝「うっかり全部走らせた」で資産が変わらないようにする。

テストを速くした経緯（局面ごとのループの並列化・`SUTEME_SLOW` に回した計測）は `_docs/performance.md`。

## ファイル構成

**ルートの `suteme` パッケージは公開 API と窓口だけを持ち、中身は層ごとの `internal/` パッケージにある。**
ikkyoku などの使う側は今までどおり `suteme.X` だけを使う（`internal/` は import できない）。

- **層: 下回り → 盤の外枠 → 分類 / 検出 → 認識 → 公開 API。下の層は上の層を参照しない**（同じ層の中は自由）。
  検出は分類にも認識にも依らない（盤の地色 `BoardColor` は盤の外枠に置いてある）。認識は検出を参照してよい
  （`HiddenCellsWith`）。**`layer_test.go`（`TestLayers`）が internal どうしの import とルートからの参照を層で調べて落とす。**
  パッケージを足したら `pkgLayers` に、ルートにファイルを足したら `fileLayers` に層を書くこと
- **公開 API はルートにしか無い。** internal の公開名（大文字）は公開 API ではない。公開したい名前は internal に
  書いてから、ルートの窓口 `<pkg>_api.go` に型の別名（`type X = pkg.X`）か薄い関数を足す
- ⚠️ **窓口で別名にしている型（`BoardRegion` / `KNN` / `StripJudge` など）に公開のメソッドやフィールドを足すと、
  そのまま `suteme.X` の公開 API になる。** パッケージの外から触らせたいだけなら、パッケージ直下の関数にする
  （`recognize.NearestEmpty` のように）
- **内部の振る舞いを確かめるテストは、そのパッケージの中に置く**（非公開の名前を使える）。公開 API を通して
  確かめるテストはルートに置く。テストの共通の補助（保存済み局面の読み込み・合成盤面など）は `internal/testutil`

| パッケージ | ファイル | 役割 |
|---|---------|------|
| ルート（公開 API） | `suteme.go` | `Recognize` / `LoadSFEN` / `LoadSFENWith` / `SetPredictor`・`ViewDebug` |
| | `option.go` | 認識オプション（`Option` / `WithChecks` / `WithErrorOn` / `WithHandTo` ほか）|
| | `result.go` | 認識結果 `Result`（駒数・持ち駒・違反）と `BoardError` / `ErrInvalidBoard` |
| | `debug.go` | 認識過程の観測情報 `Debug`（盤面矩形・その決め方・推論器・マスごとの結果）|
| | `embed.go` | **ファイル以外から認識器を渡す**ときの説明だけ（実体は `PredictorFrom` / `OrientMatcherFrom` が認識、`StripJudgeFrom` が検出）|
| | `komadai.go` | **駒台推定**: `ValidatePieces` / `CountFromSFEN`（盤面 + 駒台 = 全駒 検証）|
| | `analyze.go` | `Analyze()` / `AnalyzeResult` / `DrawBoard()` |
| | `board.go` / `piece.go` | `Board` / `BoardRow` / `BoardSquare`・`Piece` / `PieceType` データモデル・SFEN出力 |
| | `version.go` | **版**: `Version()`（`_cmd/version` を埋め込む）|
| | `<pkg>_api.go` | **internal の公開名の窓口**（`imaging` / `region` / `classify` / `detect` / `recognize`）|
| `internal/recognize`（認識） | `predictor.go` | **推論器の約束と読み込み**: `Predictor` / `OrientationMatcher` / `ConcurrentPredictor`・素性 `PredictorDebug`・`LoadPredictor` / `PredictorFrom`・学習データのファイル名（`DefaultDataFile` ほか）|
| | `recognize.go` | **盤面の認識**: 81マスを読んで盤面文字列にする（`RecognizeBoard` / `RecognizeBoardDetail`）・マスごとの記録 `CellDebug`・81マスの並列化（`recognizeCells`）|
| | `boardorient.go` | **空/先手/後手の判定**: `BoardOrient` / `ClassifyCellFor`（向きの回転照合）・分類器の「空」を照合で駒に戻す（`overturnEmpty`）|
| | `knn.go` | **駒種認識(k-NN)**: 学習不要・最近傍 1 件で駒種を決める。現在の主認識器。1 位と 2 位の駒種の距離（`nearestTwo` / `dist2`）と確信度（`pieceConf`）|
| | `model.go` | **駒種認識(NN推論)**: gobrain `Model` の読み込み（`LoadModel` / `ReadModel`）と推論（比較用。主認識器は k-NN）|
| | `orient.go` | **向き照合データの探索**: `orient_data_v3.bin`・`SetOrientMatcher` / `OrientMatcherFrom`（NN を配る構成の穴埋め）|
| | `feature.go` | **入力ベクトル**: マスの中央の切り出し（`CellToInput` / `SampleInput`）・勾配方向の特徴（`gradientVector`。40px・8x8 セル・9 方向 = 576 次元）|
| | `trainingdata.go` | **学習データ**: `TrainingData` / `TrainingSample`・ファイル形式（v4 バイナリ。`SaveTrainingData` / `LoadTrainingData` / `ReadTrainingData`）|
| | `label.go` | **クラスとラベル**: 駒種 14 + 空のクラス番号・`LabelToClass` / `ClassToLabel`・`InputSize` / `NumClasses` |
| `internal/classify`（分類） | `classify.go` | **空/先手/後手の分類**: 画像処理のみ（学習不要）・`BoardEmptyCover`・マスの局所地色 `cellBoardColor` |
| `internal/detect`（検出） | `detect.go` | **盤面検出**: エッジ投影 → ピーク検出 → 等間隔の 10 本 → 外枠の微調整・1マス滑りの戻し（`DetectBoard`）・検出の信頼度の下限 `MinBoardConfidence` |
| | `segment.go` | **盤領域の絞り込み**: 横線の線分抽出 → x/y 範囲のクラスタ → `boardROIs` |
| | `validate.go` | 盤面検出の妥当性チェック（背景色の均一性 × グリッド整合度）|
| | `unslip.go` | **1マス滑りの補正(学習)**: 盤の縁の帯が盤か外かを k-NN で判定・`StripJudge`・帯データの入出力（`ReadStripData` / `StripJudgeFrom` ほか）|
| | `snapgrid.go` | **切り出しを撮り方に依らせない**: 外枠を格子線へサブピクセルで合わせ直す（`SnapToGrid`）|
| | `visible.go` | **見えないマス**: 手や頭が盤に被ったマスの判定（罫線の交点が見えているか）・`HiddenCells` / `HiddenCellsWith`・遮られたマス `occludedCells`（検出の 1 マス戻しに使う）|
| `internal/region`（盤の外枠） | `region.go` | **盤の外枠とマス割り**: `BoardRegion` / `BoardRegionFromRect`・マスの切り出し `ExtractCell`（余白は盤の外枠で切る）・盤の地色 `BoardColor` |
| `internal/imaging`（下回り） | `imaging.go` | グレースケール変換・二値化・`BoxBlur`（分離＋窓和）・Sobel・`Rotate180`・面積平均の縮小（`ResizeGray`）・輝度の中央値 |
| | `grayplane.go` | **盤の範囲の輝度を先に作る**: `WithGrayPlane`（切り出し・検証が同じ輝度を読む）・`ParallelFor` |
| | `draw.go` | Bresenham 線描画・PNG 保存 |
| `internal/fileio`（下回り） | `fileio.go` | **ファイル表現の下回り**: float32 への丸め（`Quantize`）・`AsPeeker` |
| `internal/testutil`（テスト専用） | `data.go` / `board.go` / `blur.go` / `stub.go` | 保存済み局面の読み込み（`FindDataDir` / `LoadSavedBoards` / `MapSavedBoards`。`data/` はモジュールのルートから引く）・合成盤面（`MakeBoardImage`）・`BoxBlur` の素直な実装・推論器の代役 |

| ファイル | 役割 |
|---|---------|------|
| 公開 API | `suteme.go` | `Recognize` / `LoadSFEN` / `LoadSFENWith` / `LoadPredictor` / `SetPredictor`・`ViewDebug` |
| | `option.go` | 認識オプション（`Option` / `WithChecks` / `WithErrorOn` / `WithHandTo` ほか）|
| | `result.go` | 認識結果 `Result`（駒数・持ち駒・違反）と `BoardError` / `ErrInvalidBoard` |
| | `debug.go` | 認識過程の観測情報 `Debug`（盤面矩形・その決め方・推論器・マスごとの結果）|
| | `embed.go` | **ファイル以外から認識器を渡す**: `PredictorFrom` / `StripJudgeFrom` / `OrientMatcherFrom`（`go:embed` 用）|
| | `komadai.go` | **駒台推定**: `ValidatePieces` / `CountFromSFEN`（盤面 + 駒台 = 全駒 検証）|
| | `analyze.go` | `Analyze()` / `AnalyzeResult` / `DrawBoard()` |
| | `board.go` / `piece.go` | `Board` / `BoardRow` / `BoardSquare`・`Piece` / `PieceType` データモデル・SFEN出力 |
| | `version.go` | **版**: `Version()`（`_cmd/version` を埋め込む）|
| 認識 | `predictor.go` | **推論器の約束**: `Predictor` / `OrientationMatcher` / `ConcurrentPredictor`・素性 `PredictorDebug` / `DebugPredictor` |
| | `recognize.go` | **盤面の認識**: 81マスを読んで盤面文字列にする（`RecognizeBoard`）・マスごとの記録 `CellDebug`・81マスの並列化（`recognizeCells`）|
| | `boardorient.go` | **空/先手/後手の判定**: `BoardOrient` / `ClassifyCellFor`（向きの回転照合）・分類器の「空」を照合で駒に戻す（`overturnEmpty`）|
| | `knn.go` | **駒種認識(k-NN)**: 学習不要・最近傍 1 件で駒種を決める。現在の主認識器。1 位と 2 位の駒種の距離（`nearestTwo` / `dist2`）と確信度（`pieceConf`）|
| | `model.go` | **駒種認識(NN推論)**: gobrain `Model` の読み込み（`LoadModel` / `ReadModel`）と推論（比較用。主認識器は k-NN）|
| | `orient.go` | **向き照合データの探索**: `orient_data_v3.bin`・`SetOrientMatcher`（NN を配る構成の穴埋め）|
| | `feature.go` | **入力ベクトル**: マスの中央の切り出し（`CellToInput` / `SampleInput`）・勾配方向の特徴（`gradientVector`。40px・8x8 セル・9 方向 = 576 次元）|
| | `trainingdata.go` | **学習データ**: `TrainingData` / `TrainingSample`・ファイル形式（v4 バイナリ。`SaveTrainingData` / `LoadTrainingData` / `ReadTrainingData`）|
| | `label.go` | **クラスとラベル**: 駒種 14 + 空のクラス番号・`LabelToClass` / `ClassToLabel`・`InputSize` / `NumClasses` |
| 分類 | `classify.go` | **空/先手/後手の分類**: 画像処理のみ（学習不要）・`BoardEmptyCover`・マスの局所地色 `cellBoardColor` |
| 検出 | `detect.go` | **盤面検出**: エッジ投影 → ピーク検出 → 等間隔の 10 本 → 外枠の微調整・1マス滑りの戻し（`DetectBoard`）|
| | `segment.go` | **盤領域の絞り込み**: 横線の線分抽出 → x/y 範囲のクラスタ → `boardROIs` |
| | `validate.go` | 盤面検出の妥当性チェック（背景色の均一性 × グリッド整合度）|
| | `unslip.go` | **1マス滑りの補正(学習)**: 盤の縁の帯が盤か外かを k-NN で判定・`StripJudge`・帯データの入出力（`ReadStripData` ほか）|
| | `snapgrid.go` | **切り出しを撮り方に依らせない**: 外枠を格子線へサブピクセルで合わせ直す（`SnapToGrid`）|
| | `visible.go` | **見えないマス**: 手や頭が盤に被ったマスの判定（罫線の交点が見えているか）・`HiddenCells`・遮られたマス `occludedCells`（検出の 1 マス戻しに使う）|
| 盤の外枠 | `region.go` | **盤の外枠とマス割り**: `BoardRegion` / `BoardRegionFromRect`・マスの切り出し `ExtractCell`（余白は盤の外枠で切る）・盤の地色 `BoardColor` |
| 下回り | `imaging.go` | グレースケール変換・二値化・`BoxBlur`（分離＋窓和）・Sobel・`Rotate180`・面積平均の縮小（`ResizeGray`）・輝度の中央値 |
| | `grayplane.go` | **盤の範囲の輝度を先に作る**: `WithGrayPlane`（切り出し・検証が同じ輝度を読む）・`ParallelFor` |
| | `fileio.go` | **ファイル表現の下回り**: float32 への丸め（`Quantize`）・`AsPeeker` |
| | `draw.go` | Bresenham 線描画・PNG 保存 |

認識は検出（`visible.go` の `HiddenCellsWith`）を参照してよい（上向きではない）。

| ファイル | 役割 |
|---------|------|
| `training/training.go` | **学習パッケージ**: `Train` / `BalanceData` / `ClassDistribution` / `SaveModel` |
| `training/server.go` | **学習用Webサーバ**: `Serve(port)`・APIハンドラ・履歴管理・UI embed |
| `training/version.go` | **画面に出す版**: `/api/version`（版 + ビルド情報のコミット）|
| `training/logger.go` | **ログの差し込み口**: `SetLogger`（受け口は `*slog.Logger` だけ。設定は持たない）|
| `training/trainprogress.go` | **学習の進み具合**: 画面が付ける印（job）ごとの工程と件数・`/api/trainprogress` |
| `training/session.go` | **解析中の画像（セッション）**: 出し入れ（`addSession` / `getSession`）・古いものを消す・消えたときの説明 |
| `training/api.go` | **外部からの訓練データ登録**: アクセス制御・`/api/status`・`/api/settings`・`/api/register` |
| `training/proxy.go` | **プロキシの裏での接続元**: ヘッダをたどって本当の接続元を割り出す・このマシンからかの判定（`isLocal`）・信頼するプロキシ（`-trusted-proxy`）|
| `training/evaluate.go` | **認識率の記録**: 保存済み局面の正解と突き合わせ・盤面検出のずれ・実行ごとの記録（評価タブ）|
| `training/negative.go` | **盤面が写っていない画像（負例）**: `data/negative/` に置くだけで登録・誤検出率の計測 |
| `training/lookgroup.go` | **見た目を機械で束ねる**: 局面どうしの助け合いの控え（`data/look_pairs.json`）・完全連結で束ねる・評価の見た目LOO の束 |
| `training/compact.go` | **配布用の書き出し**: `BuildCompactData` / `ExportCompact`（`dist/` に間引いた k-NN と帯）|
| `training/orient.go` | **向き照合データの間引き**: `BuildOrientData`（配布用に学習データから抜く）|
| `training/unslip.go` | **盤の縁の帯の教師データ**: 履歴の盤面座標から機械的に作る（新たなラベル付けは不要）|
| `_cmd/suteme-training/` | 学習用Webサーバの起動コマンド（`training.ServeWith` を呼ぶ）・**ログの出力先**（標準エラー + `<データディレクトリ>/logs/` の日ごとのファイル。`logfile.go`）|
| `_cmd/version.go` / `_cmd/version` | **リリース**: 版の更新・コミット・タグ打ち（`go run _cmd/version.go`）/ 版そのもの |

---

## 資料（`_docs/`）

**このファイルには毎回要る指示と、守る約束の要点だけを置く。** 実測の表・経緯・
「試して駄目だったもの」は `_docs/` にある。**下の表のコードを触る前に、対応する資料を読むこと**
（約束の理由と、同じ道を再訪しないための記録はそちらにしか無い）。

| 資料 | 中身 | 触る前に読むコード |
|---|---|---|
| [`_docs/detect.md`](_docs/detect.md) | 盤面検出・切り出しを撮り方に依らせない（`SnapToGrid`）・盤領域の絞り込み・検証・1マス滑り・見えないマス | `internal/detect/` `internal/region/` `internal/imaging/grayplane.go` |
| [`_docs/classify.md`](_docs/classify.md) | 空/先手/後手の分類器（画像処理だけ）| `internal/classify/` |
| [`_docs/recognize.md`](_docs/recognize.md) | シフト不変性・NN・k-NN・空の判定・認識の流れ・向きの回転照合 | `internal/recognize/` `training/training.go` |
| [`_docs/performance.md`](_docs/performance.md) | テストの時間・学習・認識・盤面検出の速さ | 速くする変更すべて |
| [`_docs/distribution.md`](_docs/distribution.md) | 認識器を配る・書き出し・バイナリへの埋め込み・学習データのファイル形式 | `embed.go` `internal/recognize/predictor.go` `internal/recognize/orient.go` `internal/recognize/trainingdata.go` `internal/detect/unslip.go` `training/compact.go` `training/orient.go` |
| [`_docs/library-api.md`](_docs/library-api.md) | パッケージの分け方・先後の規約・公開 API・認識オプション・認識過程の観測 | `suteme.go` `option.go` `result.go` `debug.go` `komadai.go` `*_api.go` |
| [`_docs/training-server.md`](_docs/training-server.md) | 学習用サーバの起動・API・画面・履歴・外部からの登録・評価・データの置き場所 | `training/` の残り・`training/static/index.html` |
| [`_docs/data-collection.md`](_docs/data-collection.md) | 対応する画像の種類・学習データの集め方 | 何を集めるか・何で測るかを決めるとき |
| [`_docs/look-holdout.md`](_docs/look-holdout.md) | 見た目ホールドアウトの束ね方を確かめた記録 | `training/lookgroup.go` |
| [`_docs/history.md`](_docs/history.md) | 直した課題の記録・試して駄目だったもの | 課題に手を付ける前（`TODO.md` と両方）|

**資料の中の「〜」の節という参照は、末尾の「節の索引」でファイルを引く。**
コードのコメントは `_docs/<資料>「節の名前」` の形で指す。

## 処理の流れ

盤面検出（詳細は `_docs/detect.md`）:

```
入力画像
  ↓ グレースケール → BoxBlur(r=2) → Sobel エッジ検出
  ↓
detectBoardIn(範囲): その範囲の中だけで
  Pass 1: 横方向投影 → ピーク検出 → 等間隔10本選択（外枠2本 + 内部8本）
    ↓ hSpacing 取得（マスの高さ）
  Pass 2: 行範囲内の縦方向投影 → 等間隔10本選択（期待マス幅 hSpacing/boardAspect）
    ↓
  外枠 (vPos[0],hPos[0])-(vPos[9],hPos[9]) を BoardRegionFromRect に渡して9等分
  ↓
DetectBoard: まず画像全体で detectBoardIn
  ↓ 信頼度が segSkipConfidence(0.9) 未満なら
  boardROIs（segment.go）の候補領域それぞれで detectBoardIn
  → 縦横比が boardAspect±20% のものだけ残す
  → refineRegion: 外枠を整合度が最大になる位置へ寄せる（原点±半マス・間隔±10%）
  → ValidateBoard が最大のものを採る（同点なら票が多いほう。candidateSet）
  ↓
unslipRegion: 画像からはみ出していたら 1マス内側へ戻す
  ↓
snapToOuterFrame: ±1マスずらした窓と見比べ、最弱の線がはっきり強くなるなら乗り換える
  ↓
unslipByJudge: 盤の縁の帯（9マス）が盤らしいほうへ乗り換える（帯の教師データがあるときだけ）
  ↓
SnapToGrid: 外枠を格子線そのものへサブピクセルで合わせ直す
```

マスの認識（詳細は `_docs/recognize.md` / `_docs/classify.md`）:

```
BoardColor で盤の地色を求める（画像ごとに1回）
  ↓
NewBoardOrient で盤ごとの空判定の境目を決める（同上、1回。BoardEmptyCover）
  ↓
各マス画像（81マスを並列に読む。recognizeCells）
  ↓ BoardOrient.Classify(cell, 地色, Predictor)
  │   空/駒 は画像処理、駒の向きは Predictor との回転照合
  │   └ 分類器が空でも、被覆率が境目の 7 割以上か測れないマスは k-NN と照合して駒に戻すことがある（overturnEmpty）
  空 → SFEN に空カウント追加
  先手/後手 → Predictor で駒種を推論 → 向きに応じて大文字/小文字
             └ ClassEmpty が返れば分類を覆して空にする（matchesEmpty）
  ↓
SFEN 文字列を生成 → ValidatePieces で駒数検証
```

## 守る約束

どれも実測で壊れたことがあるか、壊すと気付けない所。**理由と数字は右の資料にある。**
戻したくなったら、先にそちらを読むこと。

### 進め方

- **測ってから決める。** 数字は局面数・条件（手動座標か検出か、局面LOO か見た目LOO か）と一緒に書く。
  局面数が違う数字どうしを直接比べない
- **速くする変更は、旧実装と突き合わせて答えが変わらないことを確かめる。** 旧実装をテストに残して
  比べる（`recognize_fast_test.go` / `detect_fast_test.go` / `TestPredictCellsMatchesSequential` など）。
  「速いが少し違う」は記録の数字を全部測り直す羽目になる（`_docs/performance.md`）
- **テストでは帯の判定器と向き照合データを外す**（`SetStripJudge(nil)` / `SetOrientMatcher(nil)`）。
  カレントにファイルがあるかで数字が変わらないように。`SetStripJudge(nil)` は「使わない」で、
  自動探索に戻すのは `ResetStripJudge`
- SFEN / USI の仕様は `core/sfen` に一本化する。駒文字の対応表や駒数の上限表を suteme に書き足さない

### 盤面検出（`_docs/detect.md`）

- **切り出しは撮り方に依らせない。** `SnapToGrid` を 検出（`finishRegion`）・学習（`samplesFromHistory`）・
  帯（`stripSamplesFromHistory`）・`/api/setboard` の 4 か所すべてに通す。1 つでも外すとそこだけ別の切り出しになる。
  `WithRegion` / `WithRect` は通さない（手動指定はそのまま使う、という公開 API の約束）
- **`gridAlignment` は全マスシフトに不変。** 1マス滑った窓も信頼度 1.00 で通るので、信頼度で滑りを落とせと
  テストに求めない（件数を縛る）。滑りを見るのは最弱の線（`weakestLineRatio`。候補どうしの比較専用で信頼度には使えない）と帯の判定器
- `ValidateBoard` の均一性は `extractCellUnclipped`（盤の外も含める）で測る。`ExtractCell` に寄せない
- 行間隔の上限は `h/9`（`min(w,h)/9` にしない）・`findPeaks` は端も走査する・マスの縦横比は `boardAspect` = 1.09。
  どれも盤だけを切り出した画像で 1〜3 マスずれていた原因
- 負例を落とすために `MinBoardConfidence` を上げない（格子線の薄い実盤の中継画像を落とす）
- **見えないマスは印（`CellDebug.Hidden`）だけ付け、読んだ結果は変えない。** 空きにすると手の根拠になる

### 分類と認識（`_docs/classify.md` / `_docs/recognize.md`）

- **空/先手/後手を出す所は必ず `BoardOrient.Classify`（`ClassifyAt` / `ClassifyCellFor`）を通す。**
  素の `ClassifyCellWith` や `ClassifyBoard` で別に作ると、保存される SFEN と食い違う。81マスを読むなら
  `Recognize`（`WithRegion`）の `Debug.Cells` を使う（`Classify` のあとに `Predict` を呼ぶと駒種の走査がもう 1 回走る）
- 向きは回転照合が主で、分類器（幅プロファイル）は照合できないときの控え。足し合わせない
- 駒種は最近傍 1 件（k=1）。クラスの偏りを補正しない
- **確信度（`pieceConf`）の尺度は ikkyoku がマスごとの費用に使っている。** 変えるなら ikkyoku 側も直す
- 空の判定の上限（`emptyMatchMax`）を外して距離の比較だけにしない（初めて見る盤の駒が空に飲まれる）
- 分類器の空判定の境目は盤ごとに引き直す（`BoardEmptyCover`）。上限 `EmptyCoverHigh`(0.30) を緩めない
- `ExtractCell` の余白は盤の外枠で切る。`cellBoardColor` を余白抜きで取らない
- 推論器を並列に呼んでよいかは推論器が決める（`ConcurrentPredictor`）。名乗らない推論器は逐次

### 学習データの版（`_docs/recognize.md` / `_docs/distribution.md`）

- **入力ベクトルが変わる変更をしたら `DefaultDataFile` / `DefaultModelFile` の版を上げる。** `CellToInput` /
  `ResizeGray` / `ExtractCell` / 盤面座標の決め方 / 一部のクラスだけの表現の変更も含む。`MergeSamples` は
  入力の内容で畳むので、表現の違うサンプルを混ぜると古いものが消えずに残る。帯も同じ座標から取るなら帯も作り直す
- `CellToInput` は float32 の精度に丸める（ファイルから読んだサンプルと作り直したサンプルを `MergeSamples` が畳めるように）
- 学習データ・履歴は一時ファイル + rename で保存する。壊れたファイルは読み飛ばさずエラーにする
- **学習データを配ることは、盤の画像を配るのとほぼ同じ**（並べ直せば盤の絵になる）。配布は間引いて `dist/` へ。
  データディレクトリそのものへは書かない

### 先後・手番（`_docs/library-api.md`）

- **手前（駒が上を向いている側）＝先手で固定。** 反転のオプションは作らない。画像からは決まらないので、
  正規化は送る側（ikkyoku など）の責任。`/api/register` に送る SFEN も同じ規約
- 手番と手数は認識しない。与えられていれば保持する
- `LoadSFEN` は盤面部分だけを返す

### 学習用サーバ（`_docs/training-server.md`）

- **人が入力したものを消さない。**
  - 保存済みの SFEN は、確認済みかどうかに依らず必ず 81マスに展開する（`reenterHistory`）
  - SFEN から展開した局面では、未入力のマスを推論候補で埋めない（`labelsFromSFEN`）
  - 入力済みの盤面の上書きは、画面が読み込んだ盤面を `based_on` で名乗ったときだけ通す（`checkBasedOn`。サーバの門番）。
    盤面の合法性は保存の条件にしない
  - SFEN 欄を保存の入力源にしない。送られてきた手番・持ち駒は確認（保存し直し）で消さない（`mergeSFEN`）
  - 履歴は上限（300 件）で 507 を返す。古いものを消して空けない
- API で登録された局面は未確認（`Verified=false`）として入り、人が見て保存し直すまで学習に使わない
- **アクセス制御**（`training/proxy.go` / `api.go`）:「このマシンから」はこのマシンから来た接続だけ。プロキシのヘッダは
  右端からたどり、信じるのは直接の相手が localhost か `-trusted-proxy` のときだけ。ヘッダの中の localhost は
  このマシンの中を通ってきた間だけ飛ばす。削除・配布用の書き出し・設定はこのマシンからだけ（`adminOnly`）
- 学習は `trainMu` で 1 本ずつ通す。NN（比較用）は既定で回さない
- 画面の URL は相対で書く（`-base` でサブパスに載せるため）。セッション画像を `no-cache` にしない
- 画面では「先手/後手」ではなく「手前/奥」と書く。手数は「次が N 手目」と書く
- ログは `*slog.Logger` を受け取るだけ（`training.SetLogger`）。`log.Printf` に戻さない
- **worktree でサーバの起動・配布用の書き出しをしない**（`data/` と `*.bin` が無い。本体のチェックアウトをデータディレクトリに渡す）

### 評価（`_docs/training-server.md` / `_docs/data-collection.md`）

- **実力は見た目ホールドアウト**（その見た目を丸ごと学習から外す）。局面 leave-one-out は同じ盤を知っている条件
- 検出できなかった局面は 0/81 として数える（平均から外さない）
- 未確認の局面の SFEN を正解として測らない（送り手の認識結果であって正解ではない）
- 盤面検出の成績は局面の出所（`api` / `ui`）で分けて読む

## 節の索引

`_docs/` の資料の見出し。資料やコードのコメントにある「〜」の節はここで引く。

| 節 | 資料 |
|---|---|
| 盤面検出（`detect.go`） | [`_docs/detect.md`](_docs/detect.md) |
| 切り出しを撮り方に依らせない（`SnapToGrid`） | [`_docs/detect.md`](_docs/detect.md) |
| 盤領域の絞り込み（`segment.go`） | [`_docs/detect.md`](_docs/detect.md) |
| 盤面検出の検証（`validate.go`） | [`_docs/detect.md`](_docs/detect.md) |
| 「半分の周期」で 1.00 が出る当たり方 | [`_docs/detect.md`](_docs/detect.md) |
| 見えないマス（`visible.go` / `CellDebug.Hidden`） | [`_docs/detect.md`](_docs/detect.md) |
| 頭が上辺を覆うと検出が 1 段ずれる（`unslipRegion` / `occludedConfidence`） | [`_docs/detect.md`](_docs/detect.md) |
| 駒分類（`classify.go`） | [`_docs/classify.md`](_docs/classify.md) |
| シフト不変性（`ResizeGray` + `shiftAugment`） | [`_docs/recognize.md`](_docs/recognize.md) |
| 駒種認識 NN（`model.go` + `training/`） | [`_docs/recognize.md`](_docs/recognize.md) |
| 駒種認識 k-NN（`knn.go`）— 現在の主認識器 | [`_docs/recognize.md`](_docs/recognize.md) |
| 駒台推定・盤面検証（`komadai.go` → `core/sfen`） | [`_docs/recognize.md`](_docs/recognize.md) |
| 認識フロー（ハイブリッド方式） | [`_docs/recognize.md`](_docs/recognize.md) |
| 向きの回転照合（`BoardOrient` / `KNN.PieceDistance`） | [`_docs/recognize.md`](_docs/recognize.md) |
| 照合できない推論器のための穴埋め（`orient_data_v3.bin`） | [`_docs/recognize.md`](_docs/recognize.md) |
| 188 局面で 600 秒に収まらなくなった（2026-09-13） | [`_docs/performance.md`](_docs/performance.md) |
| 学習の速さ（1 局面 40s → 0.7s） | [`_docs/performance.md`](_docs/performance.md) |
| 全件学習（252 局面 37s → 5s）と進み具合（2026-12-06） | [`_docs/performance.md`](_docs/performance.md) |
| 認識の速さ（1 枚 2.5s → 1.0s） | [`_docs/performance.md`](_docs/performance.md) |
| 盤面検出の速さ（`DetectBoard` + `ValidateBoard`） | [`_docs/performance.md`](_docs/performance.md) |
| 認識器を配る（どのファイルをセットにするか） | [`_docs/distribution.md`](_docs/distribution.md) |
| 書き出し方（履歴タブ「配布用に書き出す」/ `POST /api/export` / `-export`） | [`_docs/distribution.md`](_docs/distribution.md) |
| バイナリに埋め込んで配る（`embed.go`） | [`_docs/distribution.md`](_docs/distribution.md) |
| 学習データのファイル形式（v4 = バイナリ） | [`_docs/distribution.md`](_docs/distribution.md) |
| パッケージ分割の方針 | [`_docs/library-api.md`](_docs/library-api.md) |
| 先後の割り当ては「手前が先手」で固定（規約） | [`_docs/library-api.md`](_docs/library-api.md) |
| 公開 API（`suteme.go`） | [`_docs/library-api.md`](_docs/library-api.md) |
| 認識オプション（`option.go` / `result.go`） | [`_docs/library-api.md`](_docs/library-api.md) |
| 認識過程の観測（`debug.go` / `Result.Debug`） | [`_docs/library-api.md`](_docs/library-api.md) |
| ラベリング・学習用 Web サーバ（`training/server.go` + `_cmd/suteme-training/`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 共有フロント資産（`@shinte/web`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 起動 | [`_docs/training-server.md`](_docs/training-server.md) |
| API エンドポイント | [`_docs/training-server.md`](_docs/training-server.md) |
| 保存済みの入力は必ず 81マスに展開する（`reenterHistory`） | [`_docs/training-server.md`](_docs/training-server.md) |
| マスの色分けと駒種候補は同じ判断から出す（`predictCells`） | [`_docs/training-server.md`](_docs/training-server.md) |
| セッション画像は長期キャッシュにする（`setSessionImageCache`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 古いセッションは消す（`session.go`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 履歴一覧のサムネイルは縮小して配る（`thumb.go`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 手番と持ち駒の入力（解析タブ「3. 手番と持ち駒」） | [`_docs/training-server.md`](_docs/training-server.md) |
| 手番の既定は「不明」。SFEN では手数で表す | [`_docs/training-server.md`](_docs/training-server.md) |
| 駒数の突き合わせは「参考情報」であってエラーではない（`handleHandCheck`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 外部からの訓練データ登録（`api.go` + APIタブ） | [`_docs/training-server.md`](_docs/training-server.md) |
| 画面を外に公開する（`UIExternal`。2026-11-09） | [`_docs/training-server.md`](_docs/training-server.md) |
| 履歴の上限（300 件）と eviction の廃止 | [`_docs/training-server.md`](_docs/training-server.md) |
| 認識率の記録（`evaluate.go` + 評価タブ） | [`_docs/training-server.md`](_docs/training-server.md) |
| 目標に対する実力は「見た目ホールドアウト」（`ManualUnseen`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 検出の成績は局面の出所で分ける（`EvalSourceDetect` / `EvalDetect.Exact`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 盤面が写っていない画像（負例。`negative.go`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 見た目を機械で束ねる（`lookgroup.go`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 画面の幅（`--page-width` / `--board-width`） | [`_docs/training-server.md`](_docs/training-server.md) |
| 読み込み中は画面を覆う（`busyStart` / `busyStep` / `busyEnd`） | [`_docs/training-server.md`](_docs/training-server.md) |
| UI 構成（タブ） | [`_docs/training-server.md`](_docs/training-server.md) |
| 局面 ID を画面に出す（`idChipHTML`） | [`_docs/training-server.md`](_docs/training-server.md) |
| ラベリング UI の操作フロー | [`_docs/training-server.md`](_docs/training-server.md) |
| 履歴・再入力・履歴からの学習 | [`_docs/training-server.md`](_docs/training-server.md) |
| データの永続化 | [`_docs/training-server.md`](_docs/training-server.md) |
| 対応画像タイプ | [`_docs/data-collection.md`](_docs/data-collection.md) |
| 学習データの集め方（「同じ出所を厚く」） | [`_docs/data-collection.md`](_docs/data-collection.md) |
| 直した課題の記録 | [`_docs/history.md`](_docs/history.md) |
