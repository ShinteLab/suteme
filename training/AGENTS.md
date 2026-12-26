# training の AGENTS.md

学習データを作る側。NN の訓練・学習用サーバと画面・評価・配布用の書き出し。
**触る前に読む資料**: サーバ・画面・評価は `_docs/training-server.md`、書き出しは `_docs/distribution.md`、
見た目の束ね方は `_docs/look-holdout.md`、何を集めて何で測るかは `_docs/data-collection.md`。

起動は `go run ./_cmd/suteme-training/`。**worktree では起動しない**（ルートの `AGENTS.md`「進め方」）。

| ファイル | 役割 |
|---|---|
| `training.go` | **学習パッケージ**: `Train` / `BalanceData` / `SaveModel`（NN。学習サーバは使わない）/ `ClassDistribution` |
| `types_api.go` | **学習データを作る側の公開 API**: `TrainingData` / `TrainingSample` / `CellToInput` / `StripSample` / `StripInput` / `Save*` / `Load*`・`Model`（中身は internal）|
| `analyze.go` | 解析タブの検出結果（エッジ画像と盤の外枠。`analyze`）|
| `server.go` | **学習用Webサーバ**: `Serve(port)`・APIハンドラ・履歴管理・UI embed |
| `version.go` | **画面に出す版**: `/api/version`（版 + ビルド情報のコミット）|
| `logger.go` | **ログの差し込み口**: `SetLogger`（受け口は `*slog.Logger` だけ。設定は持たない）|
| `progress.go` | **学習・評価の進み具合**: 画面が付ける印（job）ごとの工程と件数・`/api/progress` |
| `session.go` | **解析中の画像（セッション）**: 出し入れ（`addSession` / `getSession`）・古いものを消す・消えたときの説明 |
| `api.go` | **外部からの訓練データ登録**: アクセス制御・`/api/status`・`/api/settings`・`/api/register` |
| `proxy.go` | **プロキシの裏での接続元**: ヘッダをたどって本当の接続元を割り出す・このマシンからかの判定（`isLocal`）・信頼するプロキシ（`-trusted-proxy`）|
| `evaluate.go` | **認識率の記録**: 保存済み局面の正解と突き合わせ・盤面検出のずれ・実行ごとの記録（評価タブ）|
| `negative.go` | **盤面が写っていない画像（負例）**: `data/negative/` に置くだけで登録・誤検出率の計測 |
| `lookgroup.go` | **見た目を機械で束ねる**: 局面どうしの助け合いの控え（`data/look_pairs.json`）・完全連結で束ねる・評価の見た目LOO の束 |
| `compact.go` | **配布用の書き出し**: `BuildCompactData` / `ExportCompact`（`dist/` に間引いた k-NN と帯）|
| `starter.go` | **描いた盤だけの入門用モデルの書き出し**（公開用）: `ExportStarter`・比率を保つ間引き `thinKeepRatio` |
| `starterbase.go` | **入門用モデルを土台にした学習**: `starter/` の読み込み・学習データと帯の下へ敷く（`layStrips`）・起動時の読み込み（`loadRecognizer`）|
| `orient.go` | **向き照合データの間引き**: `BuildOrientData`（配布用に学習データから抜く）|
| `unslip.go` | **盤の縁の帯の教師データ**: 履歴の盤面座標から機械的に作る（新たなラベル付けは不要）|
| `base.go` | **サーバをサブパスに載せる**（`-base`）: `NormalizeBase`・接頭辞を剥がす `withBase` |
| `thumb.go` | 履歴一覧のサムネイル（縮小して配る）|
| `static/index.html` | 画面（embed）|

## 守る約束

切り出し（`SnapToGrid`）とマスの読み方（`BoardOrient.Classify`）を検出・認識とそろえる約束、学習データの版と
保存のしかたは、ルートの `AGENTS.md` にある。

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
- 学習は `trainMu` で 1 本ずつ通す。NN は学習サーバに持ち込まない（学習・比較表示とも。`_docs/recognize.md`「駒種認識 NN」）
- 画面の URL は相対で書く（`-base` でサブパスに載せるため）。セッション画像を `no-cache` にしない
- 画面では「先手/後手」ではなく「手前/奥」と書く。手数は「次が N 手目」と書く
- ログは `*slog.Logger` を受け取るだけ（`training.SetLogger`）。`log.Printf` に戻さない

### 評価（`_docs/training-server.md` / `_docs/data-collection.md`）

- **実力は見た目ホールドアウト**（その見た目を丸ごと学習から外す）。局面 leave-one-out は同じ盤を知っている条件
- 検出できなかった局面は 0/81 として数える（平均から外さない）
- 未確認の局面の SFEN を正解として測らない（送り手の認識結果であって正解ではない）
- 盤面検出の成績は局面の出所（`api` / `ui`）で分けて読む

### 配布（`_docs/distribution.md`）

- **学習データを配ることは、盤の画像を配るのとほぼ同じ**（並べ直せば盤の絵になる）。配布は間引いて `dist/` へ。
  データディレクトリそのものへは書かない
- **入門用モデル（`ExportStarter`）には描いた盤（出所 `synth`）だけを入れる。** 混じっていたら断る関門を緩めない
- **土台（`starter/`）が置いてあるのに読めなければ、何も書かずに学習を止める。** 黙って土台なしで学習すると、
  教えた途端に読めなくなったように見える。帯も敷くこと（履歴から毎回作り直すので、足し忘れると消える）
