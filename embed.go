package suteme

// 認識器を**ファイル以外から**渡すための口（`PredictorFrom` / `OrientMatcherFrom` は internal/recognize、
// `StripJudgeFrom` は internal/detect にあり、窓口は recognize_api.go / detect_api.go）。
//
// **suteme はライブラリで、配布物はアプリのバイナリ。** 既定の探索
// （`LoadPredictor` / `defaultStripJudge` / `defaultOrientMatcher`）は
// カレントか実行ファイルの横を見るので、**そのままだと「モデルはファイルで
// 添える」形に固定される**。使う側が `go:embed` で自分のバイナリに
// 埋め込みたい（ikkyoku のような Wails3 アプリでは実行ファイル 1 つで
// 配りたい）ときに、置き場所の約束を持ち込まずに渡せるようにする。
//
//	//go:embed model/training_data_v10.bin
//	var modelData []byte
//
//	//go:embed model/strip_data_v1.bin
//	var stripData []byte
//
//	func init() {
//		p, err := suteme.PredictorFrom(bytes.NewReader(modelData), "embed:v10")
//		if err != nil { log.Fatal(err) }
//		suteme.SetPredictor(p)
//		if j, err := suteme.StripJudgeFrom(bytes.NewReader(stripData), "embed:v1"); err == nil {
//			suteme.SetStripJudge(j)
//		}
//	}
//
// `embed.FS` から渡す場合も同じで、`fsys.Open(name)` が返す `io.Reader` を
// そのまま渡せばよい（`fs.FS` 専用の口は用意しない）。
//
// **name は観測用のラベル**（`Debug` の "<- ここ" に出る。`Result.Debug`）。
// 埋め込むと元のファイル名が残らないので、**どの版を焼き込んだのかを
// 名乗らせる**ための引数。空文字でもよい。
