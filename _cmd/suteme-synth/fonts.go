package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// realWeights は実物風の盤で使うフォントの重み（筆文字を強く優先する）。
var realWeights = map[string]float64{
	"YujiSyuku-Regular":        12,
	"YujiBoku-Regular":         10,
	"YujiMai-Regular":          8,
	"KaiseiTokumin-Bold":       2.5,
	"KaiseiTokumin-ExtraBold":  2.5,
	"ZenAntique-Regular":       3,
	"NewTegomin-Regular":       3,
	"HinaMincho-Regular":       2,
	"ShipporiMincho-ExtraBold": 3,
	"ZenOldMincho-Bold":        3,
}

type typeface struct {
	name string
	font *sfnt.Font
}

type fontLib struct {
	faces   []typeface // 駒の字に使う書体
	cursive []typeface // 成駒の崩し字にだけ使う行書・草書（中国語の書体。日本の字形が揃わない）
}

// cursiveNames は成駒の崩し字にだけ使う書体。
var cursiveNames = map[string]bool{
	"MaShanZheng-Regular": true, "LiuJianMaoCao-Regular": true, "LongCang-Regular": true, "ZhiMangXing-Regular": true,
}

// loadFonts は dir の .ttf を名前順に読む。
// 可変フォント（名前に [wght] などを含むもの）は既定インスタンスが極細になることがあるので使わない。
func loadFonts(dir string) (*fontLib, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.ttf"))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	lib := &fontLib{}
	for _, p := range paths {
		name := strings.TrimSuffix(filepath.Base(p), ".ttf")
		if strings.Contains(name, "[") {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		f, err := sfnt.Parse(b)
		if err != nil {
			fmt.Fprintf(os.Stderr, "suteme-synth: %s を読み飛ばします: %v\n", p, err)
			continue
		}
		if cursiveNames[name] {
			lib.cursive = append(lib.cursive, typeface{name, f})
			continue
		}
		lib.faces = append(lib.faces, typeface{name, f})
	}
	if len(lib.faces) == 0 {
		return nil, errors.New("使える .ttf がありません: " + dir)
	}
	return lib, nil
}

// pick は盤 1 枚で使うフォント（駒の一組）を選ぶ。
func (l *fontLib) pick(r *rand.Rand, real bool) int {
	weight := func(i int) float64 {
		if !real {
			return 1
		}
		if w, ok := realWeights[l.faces[i].name]; ok {
			return w
		}
		return 0.15
	}
	total := 0.0
	for i := range l.faces {
		total += weight(i)
	}
	x := r.Float64() * total
	for i := range l.faces {
		if x -= weight(i); x < 0 {
			return i
		}
	}
	return len(l.faces) - 1
}

// glyph は輪郭と外接矩形（y は下向き）。
type glyph struct {
	segs                   sfnt.Segments
	minX, minY, maxX, maxY float64
}

const glyphPpem = 256

// glyph は face のフォントから c の輪郭を取る。無ければ他のフォントから順に探す。
func (l *fontLib) glyph(face int, c rune) (glyph, bool) {
	for k := range l.faces {
		if g, ok := l.faces[(face+k)%len(l.faces)].glyph(c); ok {
			return g, true
		}
	}
	return glyph{}, false
}

// glyph は輪郭を取る。その字が無ければ false。
func (t typeface) glyph(c rune) (glyph, bool) {
	var buf sfnt.Buffer
	gi, err := t.font.GlyphIndex(&buf, c)
	if err != nil || gi == 0 {
		return glyph{}, false
	}
	segs, err := t.font.LoadGlyph(&buf, gi, fixed.I(glyphPpem), nil)
	if err != nil || len(segs) == 0 {
		return glyph{}, false
	}
	g := glyph{segs: append(sfnt.Segments(nil), segs...)}
	b := segs.Bounds()
	g.minX, g.minY = fix(b.Min.X), fix(b.Min.Y)
	g.maxX, g.maxY = fix(b.Max.X), fix(b.Max.Y)
	return g, g.maxX > g.minX && g.maxY > g.minY
}

func fix(v fixed.Int26_6) float64 { return float64(v) / 64 }
