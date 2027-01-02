# suteme

将棋盤の画像から盤面状態を解析して SFEN 形式で出力する Pure Go プロジェクト。

**目標は「どんな盤の画像からでも局面を割り出す」こと。** 特定の盤（同じ中継・
同じゲーム画面）だけを読みたいなら、その盤を多く学習させれば済むので、それは
目標ではない。**この 1 行で学習データの集め方と評価指標が決まる**（種類を優先して
集め、実力は「その見た目を丸ごと学習から外した成績」で測る。「同じ出所を厚く」の
節に出てくる数字は、この目標のもとで読むこと）。

## 触る前に読むもの

**このファイルには、どこを触っても効くことだけを置く。** そこを触るときだけ要る約束とファイルの一覧は、
**そのディレクトリの `AGENTS.md`** にある。自動で読み込まれるかはエージェントによるので、
**コードを触る前に自分で開くこと**（`internal/` の下は `internal/AGENTS.md` も）。

| 場所 | 中身 |
|---|---|
| [`internal/AGENTS.md`](internal/AGENTS.md) | internal 全体の約束・盤の外枠（`region`）と下回り（`imaging` / `fileio` / `testutil`）|
| [`internal/detect/AGENTS.md`](internal/detect/AGENTS.md) | 盤面検出・1マス滑り・見えないマス |
| [`internal/classify/AGENTS.md`](internal/classify/AGENTS.md) | 空/先手/後手の分類器（画像処理だけ）|
| [`internal/recognize/AGENTS.md`](internal/recognize/AGENTS.md) | 駒種の認識・向きの回転照合・入力ベクトル・学習データの形式 |
| [`training/AGENTS.md`](training/AGENTS.md) | 学習・学習用サーバと画面・評価・配布用の書き出し |
| [`_docs/release.md`](_docs/release.md) | **版上げ・リリースの手順、配る zip の作り方**（`_cmd/build.go`）|
| [`TODO.md`](TODO.md) | 未解決の課題（すべてここ）|

### 資料（`_docs/`）

実測の表・経緯・「試して駄目だったもの」は `_docs/` にある。**下の表のコードを触る前に、対応する資料を読むこと**
（約束の理由と、同じ道を再訪しないための記録はそちらにしか無い）。

| 資料 | 中身 | 触る前に読むコード |
|---|---|---|
| [`_docs/detect.md`](_docs/detect.md) | 盤面検出・切り出しを撮り方に依らせない（`SnapToGrid`）・盤領域の絞り込み・検証・1マス滑り・見えないマス | `internal/detect/` `internal/region/` `internal/imaging/grayplane.go` |
| [`_docs/classify.md`](_docs/classify.md) | 空/先手/後手の分類器（画像処理だけ）| `internal/classify/` |
| [`_docs/recognize.md`](_docs/recognize.md) | シフト不変性・NN・k-NN・空の判定・認識の流れ・向きの回転照合 | `internal/recognize/` `training/training.go` |
| [`_docs/performance.md`](_docs/performance.md) | テストの時間・学習・認識・盤面検出の速さ | 速くする変更すべて |
| [`_docs/distribution.md`](_docs/distribution.md) | 認識器を配る・書き出し・バイナリへの埋め込み・学習データのファイル形式 | `embed.go` `internal/recognize/predictor.go` `internal/recognize/orient.go` `internal/recognize/trainingdata.go` `internal/detect/unslip.go` `training/compact.go` `training/orient.go` |
| [`_docs/starter-model.md`](_docs/starter-model.md) | 描いた盤だけの入門用モデル（公開用）の精度と、描き方で効いたこと | `_cmd/suteme-synth/` `training/synth_model_test.go` |
| [`_docs/library-api.md`](_docs/library-api.md) | パッケージの分け方・先後の規約・公開 API・認識オプション・認識過程の観測 | `suteme.go` `option.go` `result.go` `debug.go` `komadai.go` `*_api.go` |
| [`_docs/training-server.md`](_docs/training-server.md) | 学習用サーバの起動・API・画面・履歴・外部からの登録・評価・データの置き場所 | `training/` の残り・`training/static/index.html` |
| [`_docs/data-collection.md`](_docs/data-collection.md) | 対応する画像の種類・学習データの集め方 | 何を集めるか・何で測るかを決めるとき |
| [`_docs/look-holdout.md`](_docs/look-holdout.md) | 見た目ホールドアウトの束ね方を確かめた記録・見た目を何種類集めるか（止めどき）の測定 | `training/lookgroup.go` |
| [`_docs/history.md`](_docs/history.md) | 直した課題の記録・試して駄目だったもの | 課題に手を付ける前（`TODO.md` と両方）|

**資料の中の「〜」の節という参照は、[`_docs/README.md`](_docs/README.md) の「節の索引」でファイルを引く。**
コードのコメントは `_docs/<資料>「節の名前」` の形で指す。

### 書き足すとき

- **約束（「〜しないこと」）は、触ったときに読まれる場所へ置く。** 1 つのパッケージの中で済むならその
  `AGENTS.md`、パッケージをまたぐものだけここの「守る約束」へ
- 手順・理由・実測・経緯は `_docs/` へ。節を足したら `_docs/README.md` の「節の索引」にも足す
- 同じことを 2 か所に書かない（片方だけ古くなる）

## モジュール / 位置づけ

独立した Go モジュール `github.com/ShinteLab/suteme`。
import パスは `github.com/ShinteLab/suteme`, `github.com/ShinteLab/suteme/training`。
`core` は**タグで引いている**（`v0.5.0`。2026-10-05 に `replace ../core` から切り替えた）。
手元の `core` を直しても、タグを打って `go get github.com/ShinteLab/core@<タグ>` するまで suteme には入らない。
プロジェクト横断の方針は親ディレクトリの `AGENTS.md` を参照。

**版は `_cmd/version` が唯一の正**（入門用モデルだけは別の番号。`_cmd/starter-model/version`）。版上げもタグ打ちも手でやらない（`_docs/release.md`）。

依存:

- `github.com/goml/gobrain` — 駒種認識の NN
- `github.com/ShinteLab/core/sfen` — **SFEN の仕様。自前実装は持たない**
  （`komadai.go` / `internal/recognize/recognize.go` から利用）
- `github.com/ShinteLab/core/web` — 共有フロント資産。`training/server.go` が `embed.FS` を配信（`_docs/training-server.md`「共有フロント資産」）

SFEN の駒文字マッピングや盤面文字列の組み立てを suteme 側に書き足さないこと。
必要なら `core/sfen` に足して、Go 側テストと `core/web/test.mjs` の両方を揃える。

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
| `SUTEME_SLOW=1` | `t.Error` を 1 つも持たない計測（`TestKNNHoldout` / `TestKNNCellHoldout` / `TestLearningCurve` / `TestSameSourceEffect` / `TestEvaluateSavedBoards` / `TestSourceCoverage` / `TestVarietyVsThickness` / `TestLookCurve` / `TestNNHoldout` / `TestLookHoldout` / `TestPieceClassHoldout` / `TestStarterLay`。`TestSecondChoice` は測り方の確かめにだけ使う）と、判定に使っていない数字（`TestShiftRobustness` の +2/+4px と局面ホールドアウト）|

**`SUTEME_SLOW` はファイルを書き換えるものには効かない。**
`SUTEME_REBUILD`（学習データの作り直し）と CSV を吐くダンプ系
（`SUTEME_LOOKPAIRS` / `SUTEME_LOOKGROUPS` / `SUTEME_LOOKGROUP` / `SUTEME_ORIENT` / `SUTEME_EMPTIED`）は
別の名前のまま＝「うっかり全部走らせた」で資産が変わらないようにする。

テストを速くした経緯（局面ごとのループの並列化・`SUTEME_SLOW` に回した計測）は `_docs/performance.md`。

## ファイル構成

**ルートの `suteme` パッケージは公開 API と窓口だけを持ち、中身は層ごとの `internal/` パッケージにある。**
ikkyoku などの使う側は `suteme.X`（認識する側）と `training.X`（学習データを作る側）だけを使う
（`internal/` は import できない）。

- **層: 下回り → 盤の外枠 → 分類 / 検出 → 認識 → 公開 API。下の層は上の層を参照しない**（同じ層の中は自由）。
  検出は分類にも認識にも依らない（盤の地色 `BoardColor` は盤の外枠に置いてある）。認識は検出を参照してよい
  （`HiddenCellsWith`）。**`layer_test.go`（`TestLayers`）が internal どうしの import とルートからの参照を層で調べて落とす。**
  パッケージを足したら `pkgLayers` に、ルートにファイルを足したら `fileLayers` に層を書くこと
- **公開 API はルート（認識する側）と `training`（学習データを作る側）にしか無い。** internal の公開名（大文字）は
  公開 API ではない。公開したい名前は internal に書いてから、窓口（ルートの `<pkg>_api.go` / `training/types_api.go`）に
  型の別名（`type X = pkg.X`）か薄い関数を足す
- **ルートに出すのは「画像 → 盤面」に要るものだけ**（認識・検出・推論器と帯の判定器の読み込み・観測）。
  学習データの型や入力ベクトル、マスを読む部品（分類・回転・ラベル変換）は出さない。マスを読むなら
  `Recognize` か `ReadCells`（読み方が 1 か所に揃う）。**`training` は同じモジュールなので internal を直接
  import する**（ルートの窓口を学習側のために広げない）。`training` の公開関数に internal の型が出るときは
  `training/types_api.go` で別名にする（外から名指しできるように）

ルート（`suteme` パッケージ＝公開 API）のファイル。`internal/` と `training/` の一覧はそれぞれの `AGENTS.md`。

| ファイル | 役割 |
|---|---|
| `suteme.go` | `Recognize` / `ReadCells`（指定したマスだけを読む）/ `LoadSFEN` / `LoadSFENWith` / `SetPredictor` |
| `option.go` | 認識オプション（`Option` / `WithChecks` / `WithErrorOn` / `WithHandTo` ほか）|
| `result.go` | 認識結果 `Result`（駒数・持ち駒・違反）と `BoardError` / `ErrInvalidBoard` |
| `debug.go` | 認識過程の観測情報 `Debug`（盤面矩形・その決め方・推論器・マスごとの結果）|
| `embed.go` | **ファイル以外から認識器を渡す**ときの説明だけ（実体は `PredictorFrom` / `OrientMatcherFrom` が認識、`StripJudgeFrom` が検出）|
| `komadai.go` | **駒台推定**: `ValidatePieces` / `CountFromSFEN`（盤面 + 駒台 = 全駒 検証）|
| `version.go` | **版**: `Version()`（`_cmd/version` を埋め込む）|
| `<pkg>_api.go` | **internal の公開名の窓口**（`region` / `classify` / `detect` / `recognize`）|

| ほか | 役割 |
|---|---|
| `_cmd/suteme-training/` | 学習用Webサーバの起動コマンド（`training.ServeWith` を呼ぶ）・**ログの出力先**（標準エラー + `<データディレクトリ>/logs/` の日ごとのファイル。`logfile.go`）|
| `_cmd/build.go` / `_cmd/version` | **版上げ・リリース**: 版の更新・コミット・タグ打ち・手元に入れる・配る zip（`go run ./_cmd/build.go`）/ 版そのもの |
| `.github/workflows/` / `INSTALL.md` / `_cmd/starter-model/` | 公開用の zip を作る Actions（学習ツール・入門用モデル）/ 初回起動の案内 / **入門用モデルの版**とフォントの一覧（`_docs/release.md`） |
| `_cmd/licenses.go` / `_cmd/licenses/` / `_cmd/release/` | 配る zip に入れるライセンス表記を作る / 文が付いてこないものの写し / zip の `README.txt` |

## 守る約束

どれも実測で壊れたことがあるか、壊すと気付けない所。**理由と数字は見出しの資料にある。**
戻したくなったら、先にそちらを読むこと。
ここにあるのはパッケージをまたぐものだけで、残りは各ディレクトリの `AGENTS.md` にある。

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
- **worktree でサーバの起動・配布用の書き出しをしない**（`data/` と `*.bin` が無い。本体のチェックアウトをデータディレクトリに渡す）

### 切り出しと読み方（検出・認識・学習でそろえる）

- **切り出しは撮り方に依らせない。** `SnapToGrid` を 検出（`finishRegion`）・学習（`samplesFromHistory`）・
  帯（`stripSamplesFromHistory`）・`/api/setboard` の 4 か所すべてに通す。1 つでも外すとそこだけ別の切り出しになる。
  `WithRegion` / `WithRect` は通さない（手動指定はそのまま使う、という公開 API の約束）
- **空/先手/後手を出す所は必ず `BoardOrient.Classify`（`ClassifyAt` / `ClassifyCellFor`）を通す。**
  素の `ClassifyCellWith` や `ClassifyBoard` で別に作ると、保存される SFEN と食い違う。81マスを読むなら
  `Recognize`（`WithRegion`）の `Debug.Cells` を使う（`Classify` のあとに `Predict` を呼ぶと駒種の走査がもう 1 回走る）。
  一部のマスだけなら `ReadCells`。**マスの読み方は `readCell` の 1 か所**で、81 マスでも指定マスでも同じ答えにする
  （`ClassifyCellFor` は盤ごとの空判定の境目を使わないので、81 マスの読みと食い違う。2026-12-06 に 252 局面で
  空/先手/後手 25 マス・駒 15 マス）

### 学習データの版（`_docs/recognize.md` / `_docs/distribution.md`）

- **入力ベクトルが変わる変更をしたら `DefaultDataFile` / `DefaultModelFile` の版を上げる。** `CellToInput` /
  `ResizeGray` / `ExtractCell` / 盤面座標の決め方 / 一部のクラスだけの表現の変更も含む。`MergeSamples` は
  入力の内容で畳むので、表現の違うサンプルを混ぜると古いものが消えずに残る。帯も同じ座標から取るなら帯も作り直す
- 学習データ・履歴は一時ファイル + rename で保存する。壊れたファイルは読み飛ばさずエラーにする

### 先後・手番（`_docs/library-api.md`）

- **手前（駒が上を向いている側）＝先手で固定。** 反転のオプションは作らない。画像からは決まらないので、
  正規化は送る側（ikkyoku など）の責任。`/api/register` に送る SFEN も同じ規約
- 手番と手数は認識しない。与えられていれば保持する
- `LoadSFEN` は盤面部分だけを返す
