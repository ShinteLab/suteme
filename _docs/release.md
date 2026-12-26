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
- 標準の `sync` / `install` / `dist` / `audit` / `ldflags` は無い（Wails のアプリもビルド情報のファイルも無いため）

**版はコードから `suteme.Version()` で読める**（ルートの `version.go` が `_cmd/version` を `go:embed` する）。
学習サーバはタブの右端に `suteme 0.2.7 (e8ba346)` の形で出す（`/api/version`。ローカル限定）。
- **`training` からは `_cmd/version` を直接埋め込めない**（`go:embed` はそのパッケージのディレクトリより下しか見ない）
  ので、ルートのパッケージで埋め込んで公開している
- リリースの間のコミットでも版は直前のリリースのままなので、**ビルド情報があればコミットを添える**
  （`go build` / `go install` したもの。未コミットの変更があれば「+変更あり」）。`go run` では付かない
