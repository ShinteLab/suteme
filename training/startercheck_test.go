package training

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 配る zip に入れてよいのは、描いた盤だけの、そろっていて読めるモデルだけ。
//
// ⚠️ **ここが緩むと、中継やゲームの画面から作った学習データを公開しうる**（`_cmd/build.go starter` の関門）。
func TestCheckStarter(t *testing.T) {
	remove := func(name string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	write := func(name, body string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	replace := func(old, new string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			b, err := os.ReadFile(filepath.Join(dir, ExportInfoFile))
			if err != nil {
				t.Fatal(err)
			}
			s := strings.Replace(string(b), old, new, 1)
			if s == string(b) {
				t.Fatalf("記録に %q が無い: %s", old, b)
			}
			write(ExportInfoFile, s)(t, dir)
		}
	}
	for _, tt := range []struct {
		name  string
		spoil func(*testing.T, string)
		want  string // 止まる理由に出る語。空なら通る
	}{
		{"書き出したまま", nil, ""},
		{"記録が無い", remove(ExportInfoFile), "記録がありません"},
		{"記録が壊れている", write(ExportInfoFile, "{"), "壊れています"},
		{"出所の印が無い（手元の局面から作ったもの）", replace(`"source": "synth"`, `"source": ""`), "描いた盤だけのモデルではありません"},
		{"圧縮しない学習データが残っている", write("training_data_v11.bin", "x"), "training_data_v11.bin"},
		{"下のフォルダがある", func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, "data"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, "data"},
		{"帯が無い", remove("strip_data_v1.bin.gz"), "strip_data_v1.bin.gz"},
		{"件数が合わない（別のモデルに記録だけ付けた）", replace(`"samples": 60`, `"samples": 61`), "件数が記録と違います"},
		{"中身が読めない", write("training_data_v11.bin.gz", "x"), "読めません"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			placeStarter(t, true)
			if tt.spoil != nil {
				tt.spoil(t, starterDir)
			}
			info, err := CheckStarter(starterDir)
			if tt.want == "" {
				if err != nil || info.Samples != 60 {
					t.Fatalf("通るはず: %v（%+v）", err, info)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("%q で止まるはず: %v", tt.want, err)
			}
		})
	}
}
