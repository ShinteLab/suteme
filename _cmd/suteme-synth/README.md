# suteme-synth

OFL フォントだけから将棋盤の画像を合成し、学習サーバの data ディレクトリと同じ形
（`<out>/data/history.json` と `<out>/data/<id>.png`）で書き出すコマンド。

## 目的

**権利物を含まない学習データ**を作るため。中継や他者の画像・アプリの素材を使わずに、
配布できる入門用モデルを学習する。精度と、描き方で効いたことは `../../_docs/starter-model.md`。

## 実行

suteme 本体に依存を増やさないよう、独立した Go モジュールになっている。

```bash
cd _cmd/suteme-synth
GOWORK=off go run . -fonts <フォントのディレクトリ> -out <出力先> [-n 400] [-text 0] [-seed 1] [-style real|cg|mix]
```

- `-style` は `real`（実物の盤を真上から撮った風）、`cg`（アプリ・ゲーム風）、`mix`（既定。約 65% が real）
- `-text` は、駒の形を描かず字だけを置く盤（将棋ソフトの盤面表示・棋書の図面）を足す枚数。ID は `synth-text-` で始まり、
  `suteme-training -export-starter` はここから帯の教師データを取らない。`-n` の盤の絵は、足しても変わらない
- 盤の外には、段・筋の数字（6 割の盤）・駒台・無関係な文字や矩形を描く。盤の枠が 1 マス滑るのを直す判定器の材料になる
- 同じ seed・同じフォント一式なら、並列度によらず同じ出力になる
- `<out>/data/history.json` に `source` が `synth` でないエントリがあると書き込まない

テストはフォントのディレクトリを指定して動かす（未指定ならフォントの要るテストは飛ばす）。

```bash
SUTEME_FONTS=<フォントのディレクトリ> GOWORK=off go test ./...
```

## フォント

**OFL（SIL Open Font License）の `.ttf` だけを置くこと。** [Google Fonts](https://fonts.google.com/) から取得できる。
フォントはリポジトリに入れない（コピーも埋め込みもしない）。

- 筆文字: Yuji Syuku / Yuji Boku / Yuji Mai（実物風の盤で最も多く使う）
- 行書・草書（中国語の書体）: Ma Shan Zheng / Liu Jian Mao Cao / Long Cang / Zhi Mang Xing（成駒の崩し字にだけ使う）
- 明朝・その他: Kaisei Tokumin、Zen Antique、New Tegomin、Hina Mincho、Shippori Mincho、Zen Old Mincho など

ファイル名に `[` を含む可変フォントは使わない。

## 生成物

**生成した画像はコミットしない。** いつでも作り直せる。
入門用モデルにするには、出力先を `suteme-training -export-starter` に渡す（`../../_docs/starter-model.md`「書き出し方」）。
