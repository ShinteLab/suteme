# 版上げ・リリース（suteme）

`_cmd/build.go` の使い方と、版の持ち方。

**版は 2 つある。** 片方を上げても、もう片方は変わらない。

| | 版の置き場所 | タグ | 公開するもの |
|---|---|---|---|
| suteme（ライブラリと学習ツール） | `_cmd/version`（`X.Y.Z`） | `vX.Y.Z` | `suteme-training-<版>_windows_amd64.zip` |
| 入門用モデル | `_cmd/starter-model/version`（1 からの通し番号） | `starter-v<番号>` | `suteme-starter-<番号>.zip` |

## 公開する（GitHub Actions。2026-12-26）

**学習ツール**（`.github/workflows/release.yml`。流れは prokishi と同じ）:

1. 手元の `features` で `go run ./_cmd/build.go versionup`（版上げとコミットだけ）をして push する。
   ⚠️ **`deploy` は使わない** —— 手元でタグを打って push すると、マージのときに「もうあるタグ」になり、リリースが作られない
2. main 向けの PR に **`release` のラベル**を付けてマージする。Actions がマージのコミットにタグを打ち、zip を作り、リリースの下書きを作る
3. 下書きを見て公開する

- ラベルが無ければタグだけ打つ。版が上がっていなければ何もしない（docs だけの PR など）
- 打ってあるタグをあとからリリースするときは、Actions の画面から `Release` をタグを指定して動かす
  （⚠️ Actions を入れる前の v0.7.0 までのタグでは動かない）

**入門用モデル**（`.github/workflows/starter.yml`。**手で動かすだけ**。マージでは動かない）:

1. モデルを変えたら `_cmd/starter-model/version` を 1 上げて main に入れる（下の「入門用モデルの版」）
2. Actions の画面から `Starter model` を main で動かす。盤を描くところから作り、リリースの下書きを作る
3. 下書きを見て公開する（タグは公開したときに GitHub が打つ）。
   ⚠️ **「Set as the latest release」のチェックを外すこと**（最新は学習ツールのほうにしておく）

使う側（ikkyoku）は、どの番号のモデルを焼き込むかを自分で決める。**先にモデルを公開しないと、ikkyoku のリリースが作れない。**

## 版上げ・リリース（`_cmd/build.go`）

**suteme の版は `_cmd/version` が唯一の正**（中身は `0.2.6` のような `X.Y.Z` だけ）。
版上げもタグ打ちも手でやらず、`_cmd/build.go` 1 本でやる（ikkyoku と同じ wails3 スキルの標準の形。
コマンドの名前と動きをそろえてある。標準ライブラリだけで書く）:

```
go run ./_cmd/build.go version -all    # 今の版・タグの有無・上がる先（引数なしは今の版だけ、-next は次の版だけ）
go run ./_cmd/build.go deploy          # 手元だけで出すとき: check → 版上げ → コミット → v+版のタグ（zip を公開しないリリース）
go run ./_cmd/build.go deploy minor    # minor を上げて出す（major・1.2.3 も）
go run ./_cmd/build.go versionup       # 版上げとコミットだけ（タグは打たない。**Actions で公開するときはこれ**。minor・major・1.2.3 も）
go run ./_cmd/build.go check           # go.mod に replace が無いか・go build ./... が通るか
```

- 引数なしの版上げは、`v`+今の版のタグがあれば patch +1、無ければ（まだ出していなければ）今の版のまま
- **push はしない。** `deploy` が最後に `git push origin <ブランチ> vX.Y.Z` を表示するので、それを手で流す
  （push の前に使う側から取りに行かないこと。親の AGENTS.md）
- コミットするのは `_cmd/version` だけ（`chore: suteme X.Y.Z`）。タグは最後に打つので、途中で失敗してもタグは残らない
- 未コミットの変更があると `deploy` は止まる（`check` で見たものとタグの中身をそろえるため。追跡していないファイルは見ない）
- 直前のリリースのあと何もコミットしていなければ何もしない（同じ中身で patch だけ上がるのを防ぐ。版や `minor` を書けば出せる）
- 上げた先のタグがすでにあれば止まる（`_cmd/version` とタグがずれている。版を書いて出す）
- 標準の `sync` / `audit` / `ldflags` は無い（Wails のアプリもビルド情報のファイルも無いため）

### 手元に入れる（`install`）

```
go run ./_cmd/build.go install [-dest <フォルダ>]
```

学習ツール（`suteme-training`）をビルドして、手元のフォルダに exe だけを置く。版は上げない。
入れる先は **git に入れない `_cmd/local.env`** に書く（`-dest` でその場だけ変えられる。どちらも無ければビルドの前に止まる）:

```
DEPLOY_DEST=D:/Program Files/suteme
```

- worktree でも動く（`_cmd/local.env` が無ければ本体のチェックアウトのものを読む）
- **止めるのは、入れる先の exe を使っているものだけ**（Windows。学習の途中でも止まる）。別の場所から動かしている
  サーバは名前が同じでも止めない。入れたあとの起動はしない
- ⚠️ **サービスや別のユーザーが動かしている exe は止められない**ので、エラーで止まる（前の exe は残る）。先にサービスを止める

### 配る zip を作る（`dist`・`starter`。2026-12-26）

公開する zip は Actions が作る。手元で動かすのは試すときだけ（同じコマンドなので同じものができる）:

```
go run ./_cmd/build.go dist                      # 学習ツール
go run ./_cmd/build.go starter [-fonts <フォルダ>]   # 入門用モデル（フォントを取る → 盤を描く → 書き出す → 確かめる）
```

| zip | 中身 |
|---|---|
| `suteme-training-<版>_<OS>_<CPU>.zip` | 学習ツールの exe・`README.txt`・`LICENSE.txt`・`THIRD_PARTY_LICENSES.txt` |
| `suteme-starter-<番号>.zip` | `starter/`（入門用モデルの 3 つのファイル）・`README.txt`・`LICENSE.txt` |

- **入門用モデルは、できた学習ツール自身に確かめさせる**（`-check-starter`・`training.CheckStarter`）。描いた盤だけの印が無い・
  記録に無いファイルがある・足りない・読めない・件数が記録と違う、のどれかなら、**zip を書かずに止まる**
- **名前に `-dev` が付いたものは公開しない。** 付くのは、学習ツールは HEAD がその版のタグでないか未コミットの変更があるとき、
  入門用モデルはその番号のタグがもうあるか未コミットの変更があるとき
- フォントは毎回 170MB ほど取ってくる。`-fonts` にフォルダを渡すと、そこに置いて次から使い回す（ハッシュは毎回見る）
- ⚠️ **`dist/` ではなく `_dist/`。** `dist/` は配布用の書き出し（手元の局面から作ったモデル）の行き先なので、
  配ってよいものと混ぜない
- 表記は `_cmd/licenses.go` が、できた exe に入っているものから毎回作る。文の無い依存が増えたら止まるので、
  元のリポジトリから写して `_cmd/licenses/` に置き、`extras` に並べる。使い方の文は `_cmd/release/*.txt`
- exe は cgo を切り、`-trimpath` で作る（手元のフォルダの名前や環境変数を残さない）。⚠️ **`go build` で作った exe を配らない**
- 作るのは動かした OS の分だけ。Windows でしか試していない。exe に署名は無い

**版はコードから `suteme.Version()` で読める**（ルートの `version.go` が `_cmd/version` を `go:embed` する）。
学習サーバはタブの右端に `suteme 0.2.7 (3297fc2)` の形で出す（`/api/version`。ローカル限定）。
- **`training` からは `_cmd/version` を直接埋め込めない**（`go:embed` はそのパッケージのディレクトリより下しか見ない）
  ので、ルートのパッケージで埋め込んで公開している
- リリースの間のコミットでも版は直前のリリースのままなので、**ビルド情報があればコミットを添える**
  （`go build` / `go install` したもの。未コミットの変更があれば「+変更あり」）。`go run` では付かない

### 入門用モデルの版（2026-12-26）

**`_cmd/starter-model/version` が唯一の正**（`1` のような番号だけ）。番号はモデルの記録（`export.json` の `version`）にも入る。

suteme の版と分けたのは、**モデルが変わらないのに番号だけ上がるのを避けるため**。学習ツールの直しのたびに
同じ中身のモデルが別の番号で増えると、どれを使えばよいのか分からず、ikkyoku も焼き込むものを選べない。

次のどれかを変えたら上げる。⚠️ **上げ忘れても止まらない**（番号が同じなら Actions が断るが、変えたことには気づけない）:

- 作り方（`_cmd/build.go` の `starterBoards`・`starterSeed`・`starterKeep`）とフォント（`_cmd/starter-model/fonts.txt`）
- 盤の描き方（`_cmd/suteme-synth/`）、駒の切り出しと特徴の取り方・間引き方（`training/starter.go` など）
- **学習データのファイル形式**（`training_data_v11.bin` の番号）。このときは古いモデルが新しい学習ツールで読めなくなるので、
  モデルも同時に公開する

同じ番号からは同じ中身ができる（記録の日時を除く。2026-12-26 に、版を分ける前に手元で作ったものと一致することを確かめた）。
フォントは google/fonts のコミットと SHA-256 で固定してある。
