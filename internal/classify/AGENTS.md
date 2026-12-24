# internal/classify の AGENTS.md

空/先手/後手の分類器。**画像処理だけで、学習データに依存しない**（回転照合は `internal/recognize` の `boardorient.go`）。
**理由・実測は `_docs/classify.md`**（触る前に読むこと）。

| ファイル | 役割 |
|---|---|
| `classify.go` | **空/先手/後手の分類**: 画像処理のみ（学習不要）・`BoardEmptyCover`・マスの局所地色 `cellBoardColor` |

## 守る約束

- 分類器の空判定の境目は盤ごとに引き直す（`BoardEmptyCover`）。上限 `emptyCoverHigh`(0.30) を緩めない
- `cellBoardColor` を余白抜きで取らない
