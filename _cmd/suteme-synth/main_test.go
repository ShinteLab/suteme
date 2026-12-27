package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShinteLab/core/sfen"
)

// fontsDir は環境変数 SUTEME_FONTS のディレクトリ。未指定ならフォントの要るテストは飛ばす。
func fontsDir(t *testing.T) string {
	d := os.Getenv("SUTEME_FONTS")
	if d == "" {
		t.Skip("SUTEME_FONTS が未指定")
	}
	return d
}

// 同じ seed なら並列度によらず同じ出力になる。
func TestDeterminism(t *testing.T) {
	fonts := fontsDir(t)
	a, b := t.TempDir(), t.TempDir()
	for _, c := range []config{
		{fontsDir: fonts, outDir: a, n: 6, seed: 7, style: "mix", workers: 1},
		{fontsDir: fonts, outDir: b, n: 6, seed: 7, style: "mix", workers: 4},
	} {
		if err := run(c); err != nil {
			t.Fatal(err)
		}
	}
	files, err := os.ReadDir(filepath.Join(a, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 7 {
		t.Fatalf("ファイル数 %d", len(files))
	}
	for _, f := range files {
		x, _ := os.ReadFile(filepath.Join(a, "data", f.Name()))
		y, _ := os.ReadFile(filepath.Join(b, "data", f.Name()))
		if !bytes.Equal(x, y) {
			t.Errorf("%s が一致しない", f.Name())
		}
	}
}

// history.json の SFEN は解析でき、駒数が描いた数と一致し、盤の座標は画像の内側。
func TestHistory(t *testing.T) {
	fonts := fontsDir(t)
	out := t.TempDir()
	const n, seed = 12, 3
	if err := run(config{fontsDir: fonts, outDir: out, n: n, seed: seed, style: "mix"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, "data", "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	var h historyData
	if err := json.Unmarshal(raw, &h); err != nil {
		t.Fatal(err)
	}
	if len(h.Entries) != n {
		t.Fatalf("エントリ数 %d", len(h.Entries))
	}
	lib, err := loadFonts(fonts)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range h.Entries {
		board, rest, _ := strings.Cut(e.SFEN, " ")
		if rest != "b - 1" {
			t.Errorf("%s: SFEN の後半 %q", e.ID, rest)
		}
		count := 0
		if err := sfen.ParseBoard(board, func(_, _, base int, _, _ bool) {
			if base == sfen.NotFound {
				t.Errorf("%s: 不明な駒", e.ID)
			}
			count++
		}); err != nil {
			t.Fatalf("%s: %v", e.ID, err)
		}
		_, _, pos := generate(lib, seed, i, "mix")
		if count != pos.count() || pos.sfen() != e.SFEN {
			t.Errorf("%s: 駒数 %d / %d", e.ID, count, pos.count())
		}
		f, err := os.Open(filepath.Join(out, "data", e.ID+".png"))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		b := e.BoardBounds
		if b == nil || b.X1 < 0 || b.Y1 < 0 || b.X2 <= b.X1 || b.Y2 <= b.Y1 || b.X2 > cfg.Width || b.Y2 > cfg.Height {
			t.Errorf("%s: 盤の座標 %+v (画像 %dx%d)", e.ID, b, cfg.Width, cfg.Height)
		}
	}
}

// 合成以外のエントリがある history.json は上書きしない。
func TestRefuseOverwrite(t *testing.T) {
	out := t.TempDir()
	path := filepath.Join(out, "data", "history.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := []byte(`{"entries":[{"id":"x","source":"ui"}]}`)
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(config{fontsDir: "unused", outDir: out, n: 1, style: "mix"}); err == nil {
		t.Fatal("エラーにならない")
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, orig) {
		t.Error("history.json が書き換わった")
	}
}

// 生成する局面は 81 マスに収まり、全駒種が現れる。
func TestPositions(t *testing.T) {
	seen := map[int]bool{}
	for i := range 200 {
		p := randomPosition(boardRand(1, i))
		if n := p.count(); n < 1 || n > 81 {
			t.Fatalf("駒数 %d", n)
		}
		for _, row := range p.cells {
			for _, pc := range row {
				if pc != nil {
					seen[pc.kind] = true
				}
			}
		}
	}
	if len(seen) != len(classes) {
		t.Errorf("駒種 %d", len(seen))
	}
}

// 文字だけの盤を足しても、ほかの盤の絵は変わらない（足す枚数を変えて比べられるように）。
func TestTextBoards(t *testing.T) {
	fonts := fontsDir(t)
	a, b := t.TempDir(), t.TempDir()
	const n, text = 5, 4
	base := config{fontsDir: fonts, outDir: a, n: n, seed: 7, style: "mix"}
	more := base
	more.outDir, more.text = b, text
	for _, c := range []config{base, more} {
		if err := run(c); err != nil {
			t.Fatal(err)
		}
	}
	files, err := filepath.Glob(filepath.Join(a, "data", "*.png"))
	if err != nil || len(files) != n {
		t.Fatalf("画像 %d 枚: %v", len(files), err)
	}
	for _, f := range files {
		x, _ := os.ReadFile(f)
		y, _ := os.ReadFile(filepath.Join(b, "data", filepath.Base(f)))
		if !bytes.Equal(x, y) {
			t.Errorf("%s が変わった", filepath.Base(f))
		}
	}
	if texts, _ := filepath.Glob(filepath.Join(b, "data", "synth-text-*.png")); len(texts) != text {
		t.Errorf("文字だけの盤 %d 枚", len(texts))
	}
}

// 文字だけの盤の字は、どの駒種にもある。
func TestTextLabel(t *testing.T) {
	r := boardRand(1, 0)
	for _, k := range classes {
		if textLabel(r, &pieceStyle{}, piece{kind: k}) == 0 {
			t.Errorf("駒種 %d の字が無い", k)
		}
	}
}
