# ライブラリの API（suteme）

パッケージの分け方・先後の規約・公開 API・認識オプション・認識過程の観測。

**AGENTS.md から移した記録。** 「〜」の節という参照は、[`README.md`](README.md) の「節の索引」で
どのファイルにあるかを引くこと。

## パッケージ分割の方針

- **`suteme`（ルート）**: 「画像 → 盤面」の入口。認識（`Recognize` / `ReadCells` / `LoadSFEN`）・検出
  （`DetectBoard` / `ValidateBoard`）・推論器と帯の判定器の読み込み（`LoadPredictor` / `LoadStripJudge` ほか）・
  観測（`Debug`）だけを持つ
- **`suteme/training`**: モデルや学習データを「作る」側。NN訓練・バランシング・`SaveModel`・学習用サーバ、
  学習データ・帯データのファイルを作る名前（`TrainingData` / `CellToInput` / `StripInput` / `Save*` / `Load*`。
  `types_api.go`）。依存方向は training → suteme（と internal）の一方向のみ
- **`suteme` の中身は層ごとの `internal/` パッケージにある**（下回り `imaging` / `fileio` → 盤の外枠 `region` →
  分類 `classify` / 検出 `detect` → 認識 `recognize`）。ルートは公開 API と、internal の公開名の窓口
  `<pkg>_api.go`（型の別名と薄い関数）だけを持つ（下の層から上の層を参照しないことは `TestLayers` が調べる。
  AGENTS.md「ファイル構成」）
- **`training` は同じモジュールなので internal を直接 import する。** 以前はルートの窓口を通していたので、
  学習側しか使わない名前（`KNN` / `NewBoardOrient` / `SnapToGrid` / `LabelToClass` など）まで `suteme` の
  公開 API になっていた（2026-12-06 に外した。173 項目 → 85 項目）
- **マスを読む部品（分類・回転・ラベル変換）は公開しない。** ikkyoku が「変わったマスだけ読む」ために部品を
  つないで読み方を写していたが、写しは `Recognize` と食い違う（下の「指定したマスだけを読む」）。読み方は
  `readCell` の 1 か所に置き、外へは `ReadCells` として出す
- 公開のサブパッケージ（`suteme/detect` など）にはしていない。使う側の import がばらけるうえ、層をまたぐために
  公開名にした内部の名前（`WithGrayPlane` など）が公開 API に漏れる

## 先後の割り当ては「手前が先手」で固定（規約）

**suteme は「手前（駒が上を向いている側）＝先手」に固定する。**
`CellPieceUp`（底辺が下＝上向き）がそのまま SFEN の大文字（先手）になる。
**これは変えない。設定で反転できるようにもしない。**

前提として、将棋盤の画像で手前が先手とは限らない:

- **中継・紙面の原則は「手前が先手、奥が後手」**
- **ゲーム画面では「手前（自分）が後手、奥が先手」がある**
  （自分の駒を手前に描くので、自分が後手番の対局では先後が入れ替わる）

そして**駒の向きから分かるのは「どちらの対局者の駒か」だけで、その人が先手か
後手かは盤の絵に写っていない。** 画像認識では原理的に解けない。

**なので解かない。正規化は送信側の責任にする。**
呼び出し側（ikkyoku など）は、実際の対局で後手が手前であっても
**手前側を先手として表現した SFEN** を渡す。suteme はその規約に従って
盤の向きだけを見ればよく、先後の判定を持ち込まない。

**この規約は学習データにも効く。** `samplesFromRegion` の向き正規化
（`if !black { Rotate180 }`）は「正解 SFEN の先後」と「画像の駒の向き」が
一致していることが前提。規約を外れた SFEN を登録すると**その出所だけ
逆向きに正規化され、同じ駒種に上下反転した 2 群ができる**。
`/api/register` に送る SFEN も同じ規約に従うこと。

**手番（`b`/`w`）と手数は認識しない。** 画面ごとに表現が違いすぎるので、
実装しない方針で確定している。どちらも `Result.SFEN()` がオプションの値を
そのまま書くだけで、**認識の精度には関係しない。最悪欠落していても構わない。**
ただし**与えられていれば保持する**（`mergeSFEN` / 解析タブの「手番と持ち駒」）。
なお手番を外から指定する場合も、盤の見た目ではなく上の規約に沿った先手/後手で渡す。

## 公開 API（`suteme.go`）

`LoadSFEN(img) (string, error)` が「画像 → SFEN 盤面文字列」の入口。
**返すのは盤面部分（'/' 区切りの9段）だけ**で、手番・持ち駒・手数は付けない
（suteme の責務を「画像 → 盤面」に閉じるため。持ち駒枚数が要るなら
戻り値を `ValidatePieces` に渡す）。

```
LoadSFEN(img)
  ↓ defaultPredictor: カレントディレクトリ → 実行ファイルのディレクトリの順に探索
  │   training_data_v11.bin → k-NN（優先）/ model_v11.json → gobrain
  │   ※ 見つかった結果はキャッシュ。失敗はキャッシュしない（後からファイルを置けば拾う）
  ↓ detectBoardRegion: DetectBoard → 信頼度不足なら「画像全体が盤面」で再評価
  │   ※ ikkyoku のガイド枠のように盤だけを切り出した画像はグリッド線が
  │      画像端に来て DetectBoard が外れるため
  │   ValidateBoard の値が MinBoardConfidence(0.5) 未満なら ErrBoardNotFound
  ↓ RecognizeBoard
SFEN 盤面文字列
```

- `Recognize(img, opts...) (*Result, error)` … 盤面 + 駒数検証 + 持ち駒推定まで返す入口（後述）
- `LoadSFENWith(img, Predictor, opts...)` … 推論器を明示指定（テスト・比較用）
- `LoadPredictor(dir)` … 指定ディレクトリから推論器を読む
- `SetPredictor(p)` … 既定の推論器を差し替え（nil で自動探索に戻る）
- `LoadStripJudge(path)` / `StripJudgeFrom(r, name)` … 盤の縁の判定器（1マス滑りの補正）を読む。`SetStripJudge` に渡す
- `ReadCells(img, br, idx, opts...)` … 指定したマスだけを読む（次節）
- エラーは `errors.Is` で判別する（`ErrBoardNotFound` / `ErrNoPredictor` / `ErrInvalidBoard`）

## 指定したマスだけを読む（`ReadCells`）

中継を追いかける側（ikkyoku）は、変わったマスだけを読み直して手を割り出す。81 マスを読み直すより速いが、
**読み方は `Recognize` と同じでなければならない**（同じマスを 2 つの経路で読んで答えが違うと、手の割り出しが
経路しだいで変わる）。

- `ReadCells(img, br, idx, opts...) ([]CellDebug, error)`。idx は 行*9+列（0 = 上段の左）。結果は idx の順。
  範囲外の番号は Row/Col が -1 の空の結果
- br はそのまま使う（検出も `SnapToGrid` も通さない）。前に読んだ `Debug.Region` と `Debug.Cells` の Rect を
  並べた `BoardRegion` を渡せば、81 マスを読んだときと同じ切り出しになる
- 中身は `Recognize` と同じ `readCell`。盤ごとの空判定の境目（`BoardEmptyCover`）と見えないマスの判定は
  盤全体から決まるので、読むマスが少なくても盤ぶんは計算する

以前の ikkyoku は `ClassifyCellFor` → `Rotate180` → `Predict` → `ClassToBaseLabel` を自前でつないでいた。
`ClassifyCellFor` は空判定の境目に固定の上限を使うので、`Recognize` と食い違っていた（2026-12-06。保存済み
252 局面・手動座標の 20412 マスで、空/先手/後手が 25 マス・駒の表記が 15 マス）。`ReadCells` は 252 局面 ×
3 マスで `Debug.Cells` と全部一致し、3 マスで 1 局面 32ms（旧経路 53ms・81 マス 132ms。30 局面の平均）。

### ikkyoku の書き換え（2026-12-06 に公開 API から外した名前）

| 以前 | いま |
|---|---|
| `ClassifyCellFor` / `Rotate180` / `Predict` / `ClassToBaseLabel` / `BoardColor` でマスを読む | `suteme.ReadCells(img, br, idx, suteme.WithPredictor(m))`。駒は `CellDebug.Piece`（後手は小文字）、向きは `Category`（`CellPieceUp` / `CellPieceDown`）、確信度は `Confidence`。`Class == ClassEmpty` は推論が空と言ったマス |
| `LoadStripData(path)` → `NewStripJudge(samples)` | `suteme.LoadStripJudge(path)`（空・壊れたファイルはエラー）|
| テストで偽の学習データを作る `TrainingData` / `TrainingSample` / `SaveTrainingData` / `CellToInput` | `training.` の同じ名前（`github.com/ShinteLab/suteme/training`）。長さだけなら `training.InputSize` |
| テストで偽の帯データを作る `StripSample` / `StripInput` / `SaveStripData` | `training.` の同じ名前 |

## 認識オプション（`option.go` / `result.go`）

**「盤面がおかしいときどうするか」はアプリごとに違う**ので、関数オプションで渡す。
既定は **「全部調べるが、エラーにはしない」**（中継が盤を映していない・認識器が外す、は
異常ではないという ikkyoku の設計原則に合わせてある）。判定は `core/sfen` に委譲する。

| オプション | 内容 |
|---|---|
| `WithPredictor(p)` | 駒種推論器を指定（既定はファイル探索） |
| `WithRegion(br)` / `WithRect(x1,y1,x2,y2)` | 盤面領域を明示指定（検出を挟まない。座標が分かっているならこちらが確実） |
| `WithChecks(sfen.Check)` | 実施するチェック（既定 `sfen.CheckAll`）。外したチェックの違反は結果にも載らない |
| `WithErrorOn(sfen.Check)` | 違反をエラーとして返すチェック（既定は無し）。指定したチェックは自動的に実施される |
| `WithStrict()` / `WithLenient()` | 全部エラーにする / 一切エラーにしない |
| `WithHandTo(HandNone/HandBlack/HandWhite)` | 盤上に無い駒をどちらの持ち駒として扱うか（既定 `HandNone`） |
| `WithTurn(black)` / `WithMoveNumber(n)` | `Result.SFEN()` が出力する手番・手数（既定 先手・1手目） |

```go
r, err := suteme.Recognize(img,
    suteme.WithErrorOn(sfen.CheckPieceCount|sfen.CheckKing), // 駒数が合わなければエラー
    suteme.WithHandTo(suteme.HandBlack))                     // 足りない駒は先手の駒台へ
// err != nil でも r は返る。r.Warnings() に「歩が19枚あります(上限 18枚)」等
fmt.Println(r.SFEN()) // "lnsg... b 2R2B4G4S4N4L18P 1"
```

- **エラーを返すときも `Result` は返す。** 「エラー扱いにしたうえで、どこがおかしいかも
  画面に出す」ができるように。`errors.Is(err, ErrInvalidBoard)` で判別し、
  `errors.As` で `*BoardError`（違反一覧）や個々の `sfen.Violation` を取り出す。
- `Result.SFEN()` は完全な SFEN を返す。**手番も持ち駒の割り振りも盤面からは決まらない**ので、
  オプションで与えた値をそのまま書くだけ（既定の `HandNone` なら持ち駒欄は `-`）。
  `LoadSFEN` が盤面部分だけを返す方針は変えていない。
- 駒台の画像認識は未実装。`WithHandTo` は「駒数の逆算で出た不足分を、便宜的に
  どちらかに寄せる」ための逃げ道であって、正しい持ち駒が分かるわけではない。

## 認識過程の観測（`debug.go` / `Result.Debug`）

**認識が外れたとき、呼び出し側が持っているのは画像と SFEN だけ**で、
盤面をどこだと思ったのか・どの推論器を使ったのかが分からず、
座標の問題なのか認識器の問題なのかを切り分けられなかった。
`Recognize` は `Result.Debug` にその材料を必ず載せる（`nil` にはならない）。
**観測用であって認識の判断には使わない。**

| フィールド | 内容 |
|---|---|
| `ImageBounds` / `Region` | 入力画像の範囲 / 盤面と判定した外枠。マス割りはこれを9等分したもの |
| `RegionSource` | 領域の決め方。`option`（`WithRegion`/`WithRect`）/ `detect`（`DetectBoard`）/ `whole`（画像全体フォールバック）|
| `Confidence` | `ValidateBoard` の値（`Result.Confidence` と同じ）|
| `BoardColor` | 分類の基準にした盤の地色 |
| `EmptyCover` | この盤の空判定の境目（被覆率。`BoardEmptyCover`）|
| `Predictor` | 種別（`knn` / `nn` / 型名）・読み込み元ファイル・`k=1, samples=4455` |
| `Cells` | 81マス分の `CellDebug`（矩形・分類・向きの決め方 `OrientBy`・**空を駒に戻したか `PieceBy`**・被覆率 `Cover`（測れなければ -1）・推論クラス・確信度・採用した表記・**見えない印 `Hidden`**）|

```go
r, _ := suteme.Recognize(img)
// region=(4,1)-(637,703) cell=70x78 src=detect conf=1.00 predictor=knn(k=1, samples=5265) <- ./training_data_v11.bin
log.Println(r.Debug)
fmt.Print(r.Debug.Dump())       // 盤の形に並べた表記と確信度（" l  100% n   91% +p  43% ..."）
r.Debug.LowConfidenceCells(0.6) // 怪しいマスだけ絞り込む
r.Debug.HiddenCells()           // 手や頭が被って見えないマス（Dump では表記の前に #）
```

- **`CellDebug.Hidden` だけは呼び出し側が判断に使うためのもの**（次節）。
  Debug は認識が常に埋めて返すので、置き場所として借りている。
- **`RegionSource` が `option` のときの `Confidence` はゲートに使っていない。**
  手動指定は検証せずそのまま使う仕様なので、低い値が出ていても領域はその座標のまま。
- `CellDebug.Class` が `ClassEmpty` なら、`Category` の駒判定を推論が覆して空にしたということ。
  `-1` は推論を呼んでいない（空と分類された / 推論器が nil）。
- 推論器の素性は `DebugPredictor`（`Debug() PredictorDebug`）で取る。`*KNN` と `*Model` が
  実装していて、読み込み元のパスは `LoadPredictor` が入れる。`WithPredictor` で
  直接渡した独自の推論器は型名だけが載る。

**認識精度のボトルネックは検出ではなく k-NN のシフト不変性にある。**
`DetectBoard` は手動指定座標に対して 11 件中 10 件が 0.5マス以内（多くは 0.1マス以内）
まで来ているのに、認識の誤りは 81マス中 12〜28 件残る。
**手動指定座標を 1px ずらすだけで誤りが 0 → 4 / 0 → 10 / 1 → 22 に跳ねる**ので、
これは検出のズレではなく認識器の問題。学習データが同じ画像の手動座標から
作られているため、k-NN が「そのクロップ」を丸暗記していて 1px の差で
最近傍が入れ替わる（`training` の `TestKNNHoldout` / `TestKNNCellHoldout` が
本来の汎化性能を測る）。

盤面座標が分かっているなら `Recognize(img, WithRect(...))`（または `WithRegion`）で渡すほうが確実。
分類（空/先手/後手）自体はグリッド線の混入や数 px のズレに耐えるようにしてある。
