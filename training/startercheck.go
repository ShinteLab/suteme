package training

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// CheckStarter は dir が**そのまま配ってよい入門用モデル**（`ExportStarter` の一式）か確かめる。
// 配る zip を作る前に `_cmd/build.go starter` が呼ぶ（`suteme-training -check-starter`）。
//
//   - 記録（`ExportInfoFile`）に描いた盤だけの印がある
//   - 記録と、置いてあるファイルが過不足なく一致する（手元の学習データや前の版が混ざると一緒に配られる）
//   - 今の版で読めて、件数が記録と合う（別のモデルに記録だけ付け替えたもの・版の違うものを通さない）
//   - 帯の判定器の教師データもある（無いと盤が 1マス滑る）
//
// ⚠️ 見ているのは suteme が書いた記録なので、記録と中身をそろえて書き換えれば通る。
func CheckStarter(dir string) (ExportInfo, error) {
	var info ExportInfo
	b, err := os.ReadFile(filepath.Join(dir, ExportInfoFile))
	if err != nil {
		return info, fmt.Errorf("入門用モデルの記録がありません: %w", err)
	}
	if err := json.Unmarshal(b, &info); err != nil {
		return info, fmt.Errorf("入門用モデルの記録（%s）が壊れています: %w", ExportInfoFile, err)
	}
	if info.Source != synthSource {
		return info, fmt.Errorf("描いた盤だけのモデルではありません（%s の source が %q）。-export-starter で書き出したものだけを配れます",
			ExportInfoFile, info.Source)
	}

	want := append([]string{ExportInfoFile}, info.Files...)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return info, err
	}
	for _, e := range entries {
		i := slices.Index(want, e.Name())
		if i < 0 || e.IsDir() {
			return info, fmt.Errorf("記録に無いものが混じっています: %s", e.Name())
		}
		want = slices.Delete(want, i, i+1)
	}
	if len(want) > 0 {
		return info, fmt.Errorf("記録にあるファイルがありません: %s", want[0])
	}

	base, err := readPack(dir)
	if err != nil {
		return info, fmt.Errorf("今の版で読めません: %w", err)
	}
	if len(base.samples) != info.Samples {
		return info, fmt.Errorf("件数が記録と違います（中身 %d 件・記録 %d 件）", len(base.samples), info.Samples)
	}
	if len(base.strips) == 0 {
		return info, fmt.Errorf("盤の縁の判定データ（%s）がありません", stripFile)
	}
	return info, nil
}
