# 使い方

ライブラリとしての使い方。README から移した（2026-12-29）。

外部の画像処理ライブラリや機械学習フレームワークには依存しない。盤面の検出も
駒の分類も標準ライブラリの `image` の上に自前で書いてある。駒種の判定にだけ
学習データを使う（既定は k-NN。学習処理は不要）。

将棋の仕様（SFEN / USI / KIF）は [`core`](https://github.com/ShinteLab/core) に
一本化していて、suteme は自前の変換を持たない。

## できないこと・約束

- **駒台（持ち駒）の画像認識は未実装。** 盤上の駒数から逆算した不足分を、
  便宜的にどちらかの駒台へ寄せることはできる（`WithHandTo`）。
  学習用サーバでは解析タブから手入力できる
- **手番は画像からは決まらない。** `Result.SFEN()` はオプションで与えた値を書くだけ。
  画面ごとに表現が違いすぎるので、手番と手数の認識は実装しない方針
- **「手前が先手」で固定する（規約）。** 駒の向きから分かるのは「どちらの対局者の駒か」
  だけで、その人が先手か後手かは盤の絵に写っていない（中継・紙面は「手前が先手」だが、
  ゲーム画面では自分が後手番のとき手前が後手になる）。**原理的に解けないので解かない。**
  実際の対局で後手が手前でも、**手前側を先手として扱った SFEN が返る**。
  必要なら呼び出し側で読み替える
- **駒数の検証は参考情報であってエラーではない。** 正しいのは画像であり、
  **駒落ちや詰将棋では駒が少ないほうが正常**。多すぎる場合だけが認識の誤りを示す
- **学習データが要る。** リポジトリにはモデルも学習データも含まれていない
  （`.gitignore` で除外）。後述の学習用 Web サーバで自分の画像から作る

## インストール

```bash
go get github.com/ShinteLab/suteme
```

`core` はタグ（`v0.5.0`）で引いている（2026-10-05。それまでは相対パスの `replace`）。
`core` を手元で直しても、タグを打って `go.mod` を上げるまで `suteme` には入らない。

## 画像 → SFEN 盤面文字列

```go
img, _, _ := image.Decode(f)

board, err := suteme.LoadSFEN(img)
if err != nil {
    log.Fatal(err)
}
fmt.Println(board) // '/' 区切りの9段。手番・持ち駒・手数は付かない
```

`LoadSFEN` が返すのは**盤面部分だけ**。suteme の責務を「画像 → 盤面」に閉じてある。

駒種の推論器はカレントディレクトリ、次に実行ファイルのディレクトリから自動で読む
（`training_data_v11.bin` があれば k-NN、無ければ `model_v11.json` の NN）。
見つからなければ `ErrNoPredictor` を返す。

## 駒数の検証・持ち駒の推定まで

```go
r, err := suteme.Recognize(img,
    suteme.WithErrorOn(sfen.CheckPieceCount|sfen.CheckKing), // 駒数が合わなければエラー
    suteme.WithHandTo(suteme.HandBlack),                     // 足りない駒は先手の駒台へ
    suteme.WithTurn(true))

// **エラーを返すときも Result は返る**ので、どこがおかしいかを画面に出せる
for _, w := range r.Warnings() {
    fmt.Println(w) // 「歩が19枚あります(上限 18枚)」など
}
fmt.Println(r.SFEN()) // "lnsg... b 2R2B4G4S4N4L18P 1"
```

エラーは `errors.Is` で判別する。

| | |
|---|---|
| `ErrBoardNotFound` | 盤面を検出できなかった（信頼度が閾値未満） |
| `ErrNoPredictor` | 駒種の推論器が見つからない |
| `ErrInvalidBoard` | 盤面の検証に違反があった（`errors.As` で `*BoardError`） |

**既定は「全部調べるが、エラーにはしない」。** 中継が盤を映していない・認識器が
外すのは異常ではない、という前提に合わせてある。厳しくするなら `WithErrorOn` /
`WithStrict`、一切エラーにしないなら `WithLenient`。

## オプション

| | |
|---|---|
| `WithPredictor(p)` | 推論器を指定（既定はファイル探索） |
| `WithRegion(br)` / `WithRect(x1,y1,x2,y2)` | 盤面領域を明示指定（検出を挟まない） |
| `WithChecks(c)` | 実施するチェック（既定 `sfen.CheckAll`） |
| `WithErrorOn(c)` | 違反をエラーとして返すチェック（既定は無し） |
| `WithStrict()` / `WithLenient()` | 全部エラーにする / 一切エラーにしない |
| `WithHandTo(side)` | 盤上に無い駒をどちらの持ち駒として扱うか |
| `WithTurn(black)` / `WithMoveNumber(n)` | `Result.SFEN()` が出力する手番・手数 |

## 盤面座標が分かっているとき

UI 上でドラッグして指定する場合など、座標が分かっているなら渡すほうが確実。
**手動指定の座標は検証せずそのまま使う**（機械が疑わない）。

```go
r, err := suteme.Recognize(img, suteme.WithRect(4, 1, 637, 703))
```

## 認識が外れたときに中を見る

画像と SFEN しか手元に無いと、盤面をどこだと思ったのか・どの推論器を使ったのかが
分からず、座標の問題か認識器の問題かを切り分けられない。`Result.Debug` は必ず入る。

```go
r, _ := suteme.Recognize(img)

fmt.Println(r.Debug)
// region=(4,1)-(637,703) cell=70x78 src=detect conf=1.00 predictor=knn(k=1, samples=5265) <- ./training_data_v11.bin

fmt.Print(r.Debug.Dump())        // 盤の形に並べた表記と確信度
r.Debug.LowConfidenceCells(0.6)  // 怪しいマスだけ絞り込む
r.Debug.HiddenCells()            // 手や頭が被って見えないマス
```

**中継で手や頭が盤に被ったマスには `CellDebug.Hidden` が立つ。** 読んだ駒（SFEN）は
そのままなので、盤面の変化から指し手を割り出す側は、印の付いたマスを根拠に使わないこと。

`RegionSource` が領域の決め方（`option` / `detect` / `whole`）を示す。
**観測用であって認識の判断には使わない。**
