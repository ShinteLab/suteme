package recognize

import (
	"os"
	"testing"
)

// TestMain は向き照合データ（`orient_data_v3.bin`）の自動探索を止める。
//
// **カレントにファイルがあるかで結果が変わってはいけない**（ルートの suteme_test.go と同じ）。
// 入れて測りたいテストは `SetOrientMatcher` で明示すること。
func TestMain(m *testing.M) {
	SetOrientMatcher(nil)
	os.Exit(m.Run())
}
