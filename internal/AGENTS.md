# internal の AGENTS.md

認識の中身を層ごとに分けたパッケージ。**層の順と、公開 API に何を出すかはルートの `AGENTS.md`「ファイル構成」。**
`detect` / `classify` / `recognize` にはそれぞれの `AGENTS.md` がある。ここには internal 全体の約束と、
残りの小さいパッケージ（`region` / `imaging` / `fileio` / `testutil`）を置く。

## internal 全体の約束

- ⚠️ **窓口で別名にしている型（`BoardRegion` / `KNN` / `StripJudge` など）に公開のメソッドやフィールドを足すと、
  そのまま `suteme.X` の公開 API になる。** パッケージの外から触らせたいだけなら、パッケージ直下の関数にする
  （`recognize.NearestEmpty` のように）
- **内部の振る舞いを確かめるテストは、そのパッケージの中に置く**（非公開の名前を使える）。公開 API を通して
  確かめるテストはルートに置く。テストの共通の補助（保存済み局面の読み込み・合成盤面など）は `internal/testutil`

## 盤の外枠と下回り

| パッケージ | ファイル | 役割 |
|---|---|---|
| `region`（盤の外枠） | `region.go` | **盤の外枠とマス割り**: `BoardRegion` / `BoardRegionFromRect`・マスの切り出し `ExtractCell`（余白は盤の外枠で切る）・盤の地色 `BoardColor` |
| `imaging`（下回り） | `imaging.go` | グレースケール変換・`BoxBlur`（分離＋窓和）・Sobel・`Rotate180`・面積平均の縮小（`ResizeGray`）・輝度の中央値 |
| | `grayplane.go` | **盤の範囲の輝度を先に作る**: `WithGrayPlane`（切り出し・検証・地色・見えないマスが同じ輝度を読む）・`ExactGray`（元の読み方と値が同じときだけ使う口）・範囲のぼかし `BlurredGray`（全体を 1 回ぼかして写す）・`ParallelFor` |
| | `cell.go` | **マスの切り出し画像** `Cell`（余白を除いた本当のマスの範囲 `Inner` を添える）・`SubImage` |
| | `draw.go` | 画像の複製（`CloneRGBA`）|
| `fileio`（下回り） | `fileio.go` | **ファイル表現の下回り**: float32 への丸め（`Quantize`）・`AsPeeker` |
| `testutil`（テスト専用） | `data.go` / `board.go` / `blur.go` / `stub.go` | 保存済み局面の読み込み（`FindDataDir` / `LoadSavedBoards` / `MapSavedBoards`。`data/` はモジュールのルートから引く）・合成盤面（`MakeBoardImage`）・`BoxBlur` の素直な実装・推論器の代役 |

- `ExtractCell` の余白は盤の外枠で切る
- **余白を除いたマスの範囲は `imaging.Cell` の `Inner` から取る。** 外周の 32 マスは外側の余白が無いので、画像の
  大きさから見積もると（`TrimCellPadding`）範囲がずれる。切り出しを包み直す処理を足すなら `Inner` も運ぶ（`Rotate180` のように）
- `ExtractCell` / `ResizeGray` を変えると入力ベクトルが変わる（ルートの `AGENTS.md`「学習データの版」）
