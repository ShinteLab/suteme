# インストールと初回起動

GitHub の [Releases](https://github.com/ShinteLab/suteme/releases) で、次の 2 つを別々に配布しています。どちらも zip で、インストーラはありません。

| 名前 | 何か | zip |
|---|---|---|
| 学習ツール（suteme-training） | 盤面の読み取りを育てる。画面はブラウザに出る | `suteme-training-<版>_windows_amd64.zip` |
| 入門用モデル | 最初の土台になる学習データ | `suteme-starter-<番号>.zip` |

学習ツールの版と入門用モデルの番号は別のものです。それぞれ、いちばん新しいものを使ってください。
Releases には 2 つが混ざって並びます。入門用モデルのほうは「入門用モデル 1」のような名前です。

- 起動のしかたと置き場所は、zip の中の `README.txt` に書いてあります
- 育て方は、ikkyoku の[「盤面の読み取りを自分で育てる」](https://github.com/ShinteLab/ikkyoku/blob/main/_docs/grow-model.md)を見てください

## Windows

学習ツールには発行元の署名がありません。そのため、初めて起動するときに Windows に止められることがあります。ファイルは壊れていません。

zip を**展開する前に**、zip のプロパティの「全般」の下にある「許可する」にチェックを入れて「OK」を押しておくと、警告は出ません。
PowerShell なら `Unblock-File .\suteme-training-*.zip` でも同じです。

そのまま起動して「Windows によって PC が保護されました」（SmartScreen）と出たときは、「詳細情報」→「実行」を押してください。

Windows 11 の「スマート アプリ コントロール」がオンのときは、署名の無いアプリはブロックされ、上の手順では起動できません。

## Windows 以外

zip は配布していません。[Go](https://go.dev/dl/)（1.26 以降）があれば、次で入れられます。Windows 以外では試していません。

```sh
go install github.com/ShinteLab/suteme/_cmd/suteme-training@latest
```
