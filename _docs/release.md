# 版上げ・リリース（suteme）

`_cmd/build.go` の使い方と、版の持ち方。

## 版上げ・リリース（`_cmd/build.go`）

**suteme の版は `_cmd/version` が唯一の正**（中身は `0.2.6` のような `X.Y.Z` だけ）。
版上げもタグ打ちも手でやらず、`_cmd/build.go` 1 本でやる（ikkyoku と同じ wails3 スキルの標準の形。
コマンドの名前と動きをそろえてある。標準ライブラリだけで書く）:

```
go run ./_cmd/build.go version -all    # 今の版・タグの有無・上がる先（引数なしは今の版だけ、-next は次の版だけ）
go run ./_cmd/build.go deploy          # リリース: check → 版上げ → コミット → v+版のタグ
go run ./_cmd/build.go deploy minor    # minor を上げてリリース（major・1.2.3 も）
go run ./_cmd/build.go versionup       # 版上げとコミットだけ（タグは打たない。あとの deploy は同じ版で出す）
go run ./_cmd/build.go check           # go.mod に replace が無いか・go build ./... が通るか
```

- 引数なしの版上げは、`v`+今の版のタグがあれば patch +1、無ければ（まだ出していなければ）今の版のまま
- **push はしない。** `deploy` が最後に `git push origin <ブランチ> vX.Y.Z` を表示するので、それを手で流す
  （push の前に使う側から取りに行かないこと。親の AGENTS.md）
- コミットするのは `_cmd/version` だけ（`chore: suteme X.Y.Z`）。タグは最後に打つので、途中で失敗してもタグは残らない
- 未コミットの変更があると `deploy` は止まる（`check` で見たものとタグの中身をそろえるため。追跡していないファイルは見ない）
- 直前のリリースのあと何もコミットしていなければ何もしない（同じ中身で patch だけ上がるのを防ぐ。版や `minor` を書けば出せる）
- 上げた先のタグがすでにあれば止まる（`_cmd/version` とタグがずれている。版を書いて出す）
- 標準の `sync` / `install` / `audit` / `ldflags` は無い（Wails のアプリもビルド情報のファイルも無いため）

### 配る zip を作る（`dist`。2026-12-26）

```
go run ./_cmd/suteme-training -export-starter -gzip -out <モデル> <描いた盤>   # starter-model.md「書き出し方」
go run ./_cmd/build.go dist -starter <モデル>                                # _dist/ に zip を 2 つ
```

| zip | 中身 |
|---|---|
| `suteme-training-<版>_<OS>_<CPU>.zip` | 学習ツールの exe・`README.txt`・`LICENSE.txt`・`THIRD_PARTY_LICENSES.txt` |
| `suteme-starter-<版>.zip` | `starter/`（入門用モデルの 3 つのファイル）・`README.txt`・`LICENSE.txt` |

- **入門用モデルは、できた exe 自身に確かめさせる**（`-check-starter`・`training.CheckStarter`）。描いた盤だけの印が無い・
  記録に無いファイルがある・足りない・読めない・件数が記録と違う、のどれかなら、**zip を 1 つも書かずに止まる**
- **同じモデルを ikkyoku の `dist -model` にも渡すこと**（焼き込むものと、育てるときの土台をそろえる）
- **HEAD がその版のタグでないか、未コミットの変更があれば、名前に `-dev` が付く。** 公開するのは `-dev` の付かないものだけ。
  `deploy` でタグを打った直後に作る
- ⚠️ **`dist/` ではなく `_dist/`。** `dist/` は配布用の書き出し（手元の局面から作ったモデル）の行き先なので、
  配ってよいものと混ぜない
- 表記は `_cmd/licenses.go` が、できた exe に入っているものから毎回作る。文の無い依存が増えたら止まるので、
  元のリポジトリから写して `_cmd/licenses/` に置き、`extras` に並べる。使い方の文は `_cmd/release/*.txt`
- exe は cgo を切り、`-trimpath` で作る（手元のフォルダの名前や環境変数を残さない）。⚠️ **`go build` で作った exe を配らない**
- 作るのは動かした OS の分だけ。Windows でしか試していない。exe に署名は無い

**版はコードから `suteme.Version()` で読める**（ルートの `version.go` が `_cmd/version` を `go:embed` する）。
学習サーバはタブの右端に `suteme 0.2.7 (e8ba346)` の形で出す（`/api/version`。ローカル限定）。
- **`training` からは `_cmd/version` を直接埋め込めない**（`go:embed` はそのパッケージのディレクトリより下しか見ない）
  ので、ルートのパッケージで埋め込んで公開している
- リリースの間のコミットでも版は直前のリリースのままなので、**ビルド情報があればコミットを添える**
  （`go build` / `go install` したもの。未コミットの変更があれば「+変更あり」）。`go run` では付かない
