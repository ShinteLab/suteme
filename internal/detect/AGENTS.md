# internal/detect の AGENTS.md

盤面検出。画像から盤の外枠を決める。**処理の流れ・理由・実測は `_docs/detect.md`**（触る前に読むこと）。
速くする変更なら `_docs/performance.md` も。

| ファイル | 役割 |
|---|---|
| `detect.go` | **盤面検出**: エッジ投影 → ピーク検出 → 等間隔の 10 本 → 外枠の微調整・1マス滑りの戻し（`DetectBoard`）・検出の信頼度の下限 `MinBoardConfidence` |
| `segment.go` | **盤領域の絞り込み**: 横線の線分抽出 → x/y 範囲のクラスタ → `boardROIs` |
| `validate.go` | 盤面検出の妥当性チェック（背景色の均一性 × グリッド整合度）|
| `unslip.go` | **1マス滑りの補正(学習)**: 盤の縁の帯が盤か外かを k-NN で判定・`StripJudge`・帯データの入出力（`LoadStripJudge` / `StripJudgeFrom` / `SaveStripData` ほか）|
| `snapgrid.go` | **切り出しを撮り方に依らせない**: 外枠を格子線へサブピクセルで合わせ直す（`SnapToGrid`）|
| `visible.go` | **見えないマス**: 手や頭が盤に被ったマスの判定（罫線の交点が見えているか）・`HiddenCells` / `HiddenCellsWith`・遮られたマス `occludedCells`（検出の 1 マス戻しに使う）|

## 守る約束

外枠の決め方を変えると学習データの切り出しも変わる（ルートの `AGENTS.md`「切り出しと読み方」「学習データの版」）。

- **`gridAlignment` は全マスシフトに不変。** 1マス滑った窓も信頼度 1.00 で通るので、信頼度で滑りを落とせと
  テストに求めない（件数を縛る）。滑りを見るのは最弱の線（`weakestLineRatio`。候補どうしの比較専用で信頼度には使えない）と帯の判定器
- **帯の判定器には `SnapToGrid` を通した窓を見せる**（`finishRegion`）。教師データが合わせた窓から取ってあるので、
  合わせる前の窓を見せると正しい窓を 1マス動かす
- `ValidateBoard` の均一性は `unclippedCellRect`（盤の外も含める）で測る。`ExtractCell` に寄せない
- 行間隔の上限は `h/9`（`min(w,h)/9` にしない）・`findPeaks` は端も走査する・マスの縦横比は `boardAspect` = 1.09。
  どれも盤だけを切り出した画像で 1〜3 マスずれていた原因
- 負例を落とすために `MinBoardConfidence` を上げない（格子線の薄い実盤の中継画像を落とす）
- **外枠の先まで続く格子を落とすのは `ValidateBoard` だけ**（`gridContinues`）。候補を比べる `boardConfidence` には入れない。
  1 マス先まで続くだけなら落とさない（番号のマスを囲んだ盤・1マス滑った窓）
- **見えないマスは印（`CellDebug.Hidden`）だけ付け、読んだ結果は変えない。** 空きにすると手の根拠になる
