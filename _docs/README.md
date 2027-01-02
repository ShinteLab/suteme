# 資料の索引（suteme）

どのコードを触る前にどの資料を読むかは、ルートの [`AGENTS.md`](../AGENTS.md)「資料」にある。

## 節の索引

`_docs/` の資料の見出し。資料やコードのコメントにある「〜」の節はここで引く。

| 節 | 資料 |
|---|---|
| 盤面検出（`detect.go`） | [`detect.md`](detect.md) |
| 切り出しを撮り方に依らせない（`SnapToGrid`） | [`detect.md`](detect.md) |
| 盤領域の絞り込み（`segment.go`） | [`detect.md`](detect.md) |
| 盤面検出の検証（`validate.go`） | [`detect.md`](detect.md) |
| 「半分の周期」で 1.00 が出る当たり方 | [`detect.md`](detect.md) |
| もっと大きい格子の一部（`gridContinues`） | [`detect.md`](detect.md) |
| 見えないマス（`visible.go` / `CellDebug.Hidden`） | [`detect.md`](detect.md) |
| 頭が上辺を覆うと検出が 1 段ずれる（`unslipRegion` / `occludedConfidence`） | [`detect.md`](detect.md) |
| 駒分類（`classify.go`） | [`classify.md`](classify.md) |
| シフト不変性（`ResizeGray` + `shiftOffsets`） | [`recognize.md`](recognize.md) |
| 駒種認識 NN（`model.go` + `training/`） | [`recognize.md`](recognize.md) |
| 駒種認識 k-NN（`knn.go`）— 現在の主認識器 | [`recognize.md`](recognize.md) |
| 駒種ごとの成績 | [`recognize.md`](recognize.md) |
| 駒台推定・盤面検証（`komadai.go` → `core/sfen`） | [`recognize.md`](recognize.md) |
| 認識フロー（ハイブリッド方式） | [`recognize.md`](recognize.md) |
| 向きの回転照合（`BoardOrient` / `KNN.PieceDistance`） | [`recognize.md`](recognize.md) |
| 照合できない推論器のための穴埋め（`orient_data_v4.bin`） | [`recognize.md`](recognize.md) |
| 188 局面で 600 秒に収まらなくなった（2026-09-13） | [`performance.md`](performance.md) |
| 学習の速さ（1 局面 40s → 0.7s） | [`performance.md`](performance.md) |
| 全件学習（252 局面 37s → 5s）と進み具合（2026-12-06） | [`performance.md`](performance.md) |
| 評価の速さと進み具合（2026-12-23） | [`performance.md`](performance.md) |
| 認識の速さ（1 枚 2.5s → 1.0s） | [`performance.md`](performance.md) |
| 盤面検出の速さ（`DetectBoard` + `ValidateBoard`） | [`performance.md`](performance.md) |
| 認識器を配る（どのファイルをセットにするか） | [`distribution.md`](distribution.md) |
| 書き出し方（履歴タブ「配布用に書き出す」/ `POST /api/export` / `-export`） | [`distribution.md`](distribution.md) |
| バイナリに埋め込んで配る（`embed.go`） | [`distribution.md`](distribution.md) |
| 学習データのファイル形式（v4 = バイナリ） | [`distribution.md`](distribution.md) |
| 描いた盤だけの入門用モデル（試作） | [`starter-model.md`](starter-model.md) |
| 配る件数（描いた盤だけのモデル） | [`starter-model.md`](starter-model.md) |
| 書き出し方（描いた盤だけのモデル。`-export-starter`） | [`starter-model.md`](starter-model.md) |
| 土台にして育てる（学習サーバの `starter/`） | [`starter-model.md`](starter-model.md) |
| 育った学習データに敷く（入門用モデル） | [`starter-model.md`](starter-model.md) |
| 自動検出で落ちる分（描いた盤だけのモデル） | [`starter-model.md`](starter-model.md) |
| パッケージ分割の方針 | [`library-api.md`](library-api.md) |
| 先後の割り当ては「手前が先手」で固定（規約） | [`library-api.md`](library-api.md) |
| 公開 API（`suteme.go`） | [`library-api.md`](library-api.md) |
| 指定したマスだけを読む（`ReadCells`） | [`library-api.md`](library-api.md) |
| ikkyoku の書き換え（2026-12-06 に公開 API から外した名前） | [`library-api.md`](library-api.md) |
| 認識オプション（`option.go` / `result.go`） | [`library-api.md`](library-api.md) |
| 認識過程の観測（`debug.go` / `Result.Debug`） | [`library-api.md`](library-api.md) |
| ラベリング・学習用 Web サーバ（`training/server.go` + `_cmd/suteme-training/`） | [`training-server.md`](training-server.md) |
| 共有フロント資産（`@shinte/web`） | [`training-server.md`](training-server.md) |
| 起動 | [`training-server.md`](training-server.md) |
| API エンドポイント | [`training-server.md`](training-server.md) |
| 保存済みの入力は必ず 81マスに展開する（`reenterHistory`） | [`training-server.md`](training-server.md) |
| マスの色分けと駒種候補は同じ判断から出す（`predictCells`） | [`training-server.md`](training-server.md) |
| セッション画像は長期キャッシュにする（`setSessionImageCache`） | [`training-server.md`](training-server.md) |
| 古いセッションは消す（`session.go`） | [`training-server.md`](training-server.md) |
| 履歴一覧のサムネイルは縮小して配る（`thumb.go`） | [`training-server.md`](training-server.md) |
| 手番と持ち駒の入力（解析タブ「3. 手番と持ち駒」） | [`training-server.md`](training-server.md) |
| 手番の既定は「不明」。SFEN では手数で表す | [`training-server.md`](training-server.md) |
| 駒数の突き合わせは「参考情報」であってエラーではない（`handleHandCheck`） | [`training-server.md`](training-server.md) |
| 外部からの訓練データ登録（`api.go` + APIタブ） | [`training-server.md`](training-server.md) |
| 画面を外に公開する（`UIExternal`。2026-11-09） | [`training-server.md`](training-server.md) |
| 履歴の上限（300 件）と eviction の廃止 | [`training-server.md`](training-server.md) |
| 認識率の記録（`evaluate.go` + 評価タブ） | [`training-server.md`](training-server.md) |
| 目標に対する実力は「見た目ホールドアウト」（`ManualUnseen`） | [`training-server.md`](training-server.md) |
| 検出の成績は局面の出所で分ける（`EvalSourceDetect` / `EvalDetect.Exact`） | [`training-server.md`](training-server.md) |
| 盤面が写っていない画像（負例。`negative.go`） | [`training-server.md`](training-server.md) |
| 見た目を機械で束ねる（`lookgroup.go`） | [`training-server.md`](training-server.md) |
| 画面の幅（`--page-width` / `--board-width`） | [`training-server.md`](training-server.md) |
| 読み込み中は画面を覆う（`busyStart` / `busyStep` / `busyEnd`） | [`training-server.md`](training-server.md) |
| UI 構成（タブ） | [`training-server.md`](training-server.md) |
| 局面 ID を画面に出す（`idChipHTML`） | [`training-server.md`](training-server.md) |
| ラベリング UI の操作フロー | [`training-server.md`](training-server.md) |
| 履歴・再入力・履歴からの学習 | [`training-server.md`](training-server.md) |
| データの永続化 | [`training-server.md`](training-server.md) |
| 対応画像タイプ | [`data-collection.md`](data-collection.md) |
| 文字だけの盤 | [`data-collection.md`](data-collection.md) |
| 文字だけの盤を足す（入門用モデル） | [`starter-model.md`](starter-model.md) |
| 距離の白色化 | [`starter-model.md`](starter-model.md) |
| 学習データの集め方（「同じ出所を厚く」） | [`data-collection.md`](data-collection.md) |
| 止めどきの測定（見た目を何種類集めるか） | [`look-holdout.md`](look-holdout.md) |
| 使い方（ライブラリ。できないこと・約束・オプション） | [`usage.md`](usage.md) |
| 学習用 Web サーバの使い方（使う人向け） | [`training-guide.md`](training-guide.md) |
| 仕組み（認識の流れの概要）・開発（精度を測るテスト） | [`how-it-works.md`](how-it-works.md) |
| 直した課題の記録 | [`history.md`](history.md) |
| 版上げ・リリース・手元に入れる・配る zip（`_cmd/build.go`） | [`release.md`](release.md) |
