package main

import (
	"image"
	"math"
	"math/rand/v2"

	"github.com/ShinteLab/core/sfen"
)

// wobbleAmp は字の輪郭をゆがめる幅（字の大きさに対する割合）。
const wobbleAmp = 0.035

// ss は描画の超解像倍率。
const ss = 2

func uni(r *rand.Rand, lo, hi float64) float64 { return lo + r.Float64()*(hi-lo) }
func chance(r *rand.Rand, p float64) bool      { return r.Float64() < p }

// woodTex は縦の木目を持つ板の色。
type woodTex struct {
	base    rgb
	profile []float64 // 横方向の明暗
	amp     float64   // 木目の揺れ幅
	freq    float64
	phase   float64
	slope   float64
}

func newWood(r *rand.Rand, base rgb, contrast float64) *woodTex {
	const n = 1024
	w := &woodTex{base: base, profile: make([]float64, n),
		amp: uni(r, 0, 6), freq: uni(r, 0.002, 0.012), phase: uni(r, 0, 7), slope: uni(r, -0.02, 0.02)}
	for range 120 + r.IntN(160) {
		pos, width := r.IntN(n), 1+r.IntN(5)
		if chance(r, 0.06) {
			width = 10 + r.IntN(50)
		}
		v := uni(r, -1, 0.7) * contrast
		if width > 8 {
			v *= 0.5
		}
		for i := range width {
			s := math.Sin(math.Pi * (float64(i) + 0.5) / float64(width))
			w.profile[(pos+i)%n] += v * s
		}
	}
	return w
}

func (w *woodTex) at(x, y float64) rgb {
	u := x + w.amp*math.Sin(y*w.freq+w.phase) + w.slope*y
	i := int(math.Floor(u))
	f := u - float64(i)
	n := len(w.profile)
	a := w.profile[((i%n)+n)%n]
	b := w.profile[(((i+1)%n)+n)%n]
	v := a + (b-a)*f
	// 暗い筋ほど赤みが残る
	return rgb{w.base.r * (1 + v*0.8), w.base.g * (1 + v), w.base.b * (1 + v*1.3)}
}

// boardColor は盤の地色（撮影のホワイトバランスの振れを含む）。
func boardColor(r *rand.Rand) rgb {
	var h, s, v float64
	switch r.IntN(6) {
	case 0: // 薄い生成り
		h, s, v = uni(r, 30, 46), uni(r, 0.08, 0.24), uni(r, 0.86, 0.97)
	case 1: // 黄
		h, s, v = uni(r, 43, 52), uni(r, 0.55, 0.85), uni(r, 0.88, 1)
	case 2: // 橙がかった茶
		h, s, v = uni(r, 25, 34), uni(r, 0.34, 0.6), uni(r, 0.76, 0.94)
	case 3: // 灰ベージュ
		h, s, v = uni(r, 34, 48), uni(r, 0.14, 0.32), uni(r, 0.56, 0.78)
	case 4: // くすんだ黄
		h, s, v = uni(r, 48, 62), uni(r, 0.5, 0.95), uni(r, 0.56, 0.78)
	default: // 一般的な榧色
		h, s, v = uni(r, 35, 45), uni(r, 0.35, 0.65), uni(r, 0.74, 0.95)
	}
	return hsv(h, s, v)
}

type scene struct {
	r    *rand.Rand
	lib  *fontLib
	c    *canvas
	face int

	cw, ch float64 // マスの大きさ（超解像）
	gx, gy float64 // 格子の左上
	// 盤全体のわずかな回転と台形歪み
	cos, sin, keyX, keyY float64
	center               vec
}

// warp は盤面座標を歪み込みのキャンバス座標にする。
func (s *scene) warp(x, y float64) vec {
	dx, dy := x-s.center.x, y-s.center.y
	nx := dx / (4.5 * s.cw)
	ny := dy / (4.5 * s.ch)
	dx, dy = dx*(1+s.keyX*ny), dy*(1+s.keyY*nx)
	return vec{s.center.x + dx*s.cos - dy*s.sin, s.center.y + dx*s.sin + dy*s.cos}
}

func (s *scene) quad(x0, y0, x1, y1 float64) path {
	return polygon(s.warp(x0, y0), s.warp(x1, y0), s.warp(x1, y1), s.warp(x0, y1))
}

// pieceStyle は盤 1 枚の駒一組の見た目。
type pieceStyle struct {
	body                 rgb
	ink, red             rgb
	inkAlpha             float64
	promotedRed          bool
	twoChars             bool
	oldGeneral           bool // 將
	oldDragon            bool // 竜
	width, height        float64
	shadow               float64
	shadowX, shadowY     float64
	edge                 float64
	edgeWidth            float64
	bevel                float64
	grain                *woodTex
	weight               float64
	scaleX, scaleY       float64
	rotJitter, posJitter float64
	shoulderW, shoulderH float64 // 肩の幅（底辺に対する割合）と、頭から肩までの高さ
	shear                float64 // 字の傾き
	first, second        textBox // 2 文字の駒の 1 文字目・2 文字目
	single, small        textBox // 1 文字の駒・崩し字の成駒
	wobble               [6]float64
	cursive              int     // 成駒の崩し字の書体（fontLib.cursive の番号。-1 なら使わない）
	toWidth              float64 // 2 文字の駒の「と」の幅（高さに対する割合）。実物は細長い

	text     bool    // 駒の形を描かず字だけを置く（text.go）
	textSize float64 // 字の大きさ（マスに対する割合）
	posY     float64 // 字の上下のずれ（マスに対する割合）
}

// textBox は字を収める枠（駒の幅・高さに対する割合）。u, v は中心。
type textBox struct{ u, v, w, h float64 }

func (b textBox) jitter(r *rand.Rand, k float64) textBox {
	return textBox{b.u + uni(r, -k, k)*0.5, b.v + uni(r, -k, k)*0.5, b.w * (1 + uni(r, -k, k)), b.h * (1 + uni(r, -k, k))}
}

func newPieceStyle(r *rand.Rand, real bool, board rgb, cw float64) pieceStyle {
	st := pieceStyle{
		width:      uni(r, 0.73, 0.78),
		height:     uni(r, 0.81, 0.88),
		oldGeneral: chance(r, 0.65),
		oldDragon:  chance(r, 0.35),
		scaleX:     uni(r, 0.85, 1.15),
		scaleY:     uni(r, 0.85, 1.12),
		inkAlpha:   1,
		red:        hsv(uni(r, -4, 12), uni(r, 0.75, 0.95), uni(r, 0.55, 0.85)),
	}
	st.shoulderW, st.shoulderH = uni(r, 0.7, 0.84), uni(r, 0.13, 0.2)
	st.first = textBox{0, -0.145, 0.56 * st.scaleX, 0.335 * math.Min(st.scaleY, 1.04)}
	st.second = textBox{0, 0.245, 0.62 * st.scaleX, 0.365 * math.Min(st.scaleY, 1.04)}
	st.single = textBox{0, 0.07, 0.66 * math.Min(st.scaleX, 1.1), 0.60 * st.scaleY}
	st.small = st.single
	st.cursive = -1
	for i := range st.wobble {
		st.wobble[i] = uni(r, -1, 1)
	}
	if real {
		// 実物の駒: 肩が狭い台形に近く、字は駒の面より一回り小さい。
		// 上下の字の大きさ・位置は書体と撮り方で変わるので、盤ごとに独立に振る
		st.shoulderW, st.shoulderH = uni(r, 0.6, 0.8), uni(r, 0.08, 0.17)
		st.shear = uni(r, -0.07, 0.07)
		// 2 文字の縦の長さは駒の高さの 7〜9 割、幅は 5〜7 割
		k := uni(r, 0.9, 1.1) // 字全体の大きさ
		st.first = textBox{uni(r, -0.04, 0.03), uni(r, -0.22, -0.13), k * uni(r, 0.46, 0.64), k * uni(r, 0.34, 0.42)}
		st.second = textBox{uni(r, -0.03, 0.04), uni(r, 0.2, 0.27), k * uni(r, 0.54, 0.74), k * uni(r, 0.34, 0.42)}
		st.single = textBox{uni(r, -0.03, 0.03), uni(r, 0, 0.1), k * uni(r, 0.6, 0.75), k * uni(r, 0.55, 0.7)}
		st.small = textBox{uni(r, -0.04, 0.04), uni(r, -0.03, 0.1), k * uni(r, 0.45, 0.7), k * uni(r, 0.4, 0.62)}
		st.twoChars = chance(r, 0.85)
		st.toWidth = uni(r, 0.4, 0.8)
		switch {
		case chance(r, 0.6): // 盤とほぼ同色
			k := uni(r, 0.91, 1.09)
			st.body = board.mul(k)
		case chance(r, 0.5): // 明るめ
			st.body = mix(board, rgb{255, 246, 215}, uni(r, 0.15, 0.55))
		default: // 濃いめ
			st.body = mix(board, rgb{150, 95, 40}, uni(r, 0.12, 0.4))
		}
		st.ink = hsv(uni(r, 10, 40), uni(r, 0.2, 0.75), uni(r, 0.06, 0.3))
		if chance(r, 0.12) { // 退色した紫灰
			st.ink = hsv(uni(r, 240, 320), uni(r, 0.1, 0.3), uni(r, 0.3, 0.5))
		}
		st.inkAlpha = uni(r, 0.75, 1)
		st.promotedRed = chance(r, 0.08)
		st.shadow = uni(r, 0.12, 0.5)
		a := uni(r, 0, 2*math.Pi)
		d := uni(r, 0.02, 0.07) * cw
		st.shadowX, st.shadowY = d*math.Cos(a), d*math.Abs(math.Sin(a))
		st.edge = uni(r, 0.12, 0.45)
		st.edgeWidth = uni(r, 0.012, 0.035) * cw
		st.bevel = uni(r, 0.03, 0.12)
		st.grain = newWood(r, st.body, uni(r, 0.02, 0.09))
		st.weight = uni(r, -0.5, 1.2) * cw / 130
		st.rotJitter, st.posJitter = 6, uni(r, 0.02, 0.07)
	} else {
		st.twoChars = chance(r, 0.25)
		switch r.IntN(4) {
		case 0, 1:
			st.body = mix(board, rgb{255, 248, 222}, uni(r, 0.45, 0.95))
		case 2:
			st.body = board.mul(uni(r, 0.92, 1.08))
		default:
			st.body = mix(board, hsv(uni(r, 22, 36), uni(r, 0.7, 0.95), uni(r, 0.55, 0.8)), uni(r, 0.5, 0.9))
		}
		st.ink = hsv(uni(r, 0, 40), uni(r, 0, 0.6), uni(r, 0.02, 0.2))
		st.promotedRed = chance(r, 0.6)
		if chance(r, 0.6) {
			st.shadow = uni(r, 0.15, 0.55)
			st.shadowX, st.shadowY = uni(r, 0.01, 0.06)*cw, uni(r, 0.02, 0.07)*cw
		}
		st.edge = uni(r, 0.3, 0.8)
		st.edgeWidth = uni(r, 0.01, 0.035) * cw
		if chance(r, 0.4) {
			st.bevel = uni(r, 0.03, 0.14)
		}
		st.grain = newWood(r, st.body, 0)
		if chance(r, 0.3) {
			st.grain = newWood(r, st.body, uni(r, 0.02, 0.08))
		}
		st.weight = uni(r, -0.2, 1.6) * cw / 130
		if chance(r, 0.3) {
			st.rotJitter, st.posJitter = 1.5, 0.015
		}
	}
	return st
}

var sizeFactor = map[int]float64{
	sfen.King: 1.0, sfen.Rook: 0.96, sfen.Bishop: 0.96, sfen.Gold: 0.92, sfen.Silver: 0.92,
	sfen.Knight: 0.88, sfen.Lance: 0.84, sfen.Pawn: 0.82,
	sfen.GrowthPawn: 0.82, sfen.GrowthLance: 0.84, sfen.GrowthKnight: 0.88, sfen.GrowthSilver: 0.92,
	sfen.GrowthBishop: 0.96, sfen.GrowthRook: 0.96,
}

// label は駒に書く文字（1 文字か縦 2 文字）。
func (st *pieceStyle) label(r *rand.Rand, pc piece) string {
	general, dragon := "将", "龍"
	if st.oldGeneral {
		general = "將"
	}
	if st.oldDragon {
		dragon = "竜"
	}
	two := func(a, b string) string {
		if st.twoChars {
			return a
		}
		return b
	}
	king := "玉"
	if !pc.black && chance(r, 0.7) || pc.black && chance(r, 0.15) {
		king = "王"
	}
	// 崩し字の成駒はフォントに無いので、字形の近いものを混ぜる。
	// 1 文字の盤（CG・大盤）は 杏圭全 が普通なので、そちらを主にする
	cursive := func(one, alt, full string) string {
		x := r.Float64()
		switch {
		case st.twoChars && x < 0.15:
			return full
		case st.twoChars && x < 0.75, !st.twoChars && x < 0.1:
			return alt
		}
		return one
	}
	switch pc.kind {
	case sfen.Pawn:
		return two("歩兵", "歩")
	case sfen.Lance:
		return two("香車", "香")
	case sfen.Knight:
		return two("桂馬", "桂")
	case sfen.Silver:
		return two("銀"+general, "銀")
	case sfen.Gold:
		return two("金"+general, "金")
	case sfen.Bishop:
		return two("角行", "角")
	case sfen.Rook:
		return two("飛車", "飛")
	case sfen.King:
		return two(king+general, king)
	case sfen.GrowthPawn:
		return "と"
	case sfen.GrowthLance:
		return cursive("杏", "仝", "成香")
	case sfen.GrowthKnight:
		return cursive("圭", string([]rune("今令")[r.IntN(2)]), "成桂")
	case sfen.GrowthSilver:
		return cursive("全", "全", "成銀")
	case sfen.GrowthBishop:
		return two(dragon+"馬", "馬")
	case sfen.GrowthRook:
		return two(dragon+"王", dragon)
	}
	return ""
}

// cursiveLabel は崩し字の書体で書く成駒の字。行書・草書の 金 が、実物の成香・成桂・成銀の崩しに近い。
// 3 つは同じ「金」の崩しで、崩し方が強い順に 香・桂・銀 なので、字形の違う字を当てて分ける。
func cursiveLabel(r *rand.Rand, st *pieceStyle, kind int, text []rune) []rune {
	pick := func(s string) []rune { c := []rune(s); return c[r.IntN(len(c)):][:1] }
	switch kind {
	case sfen.GrowthLance:
		return pick("仝杏")
	case sfen.GrowthKnight:
		return pick("今令圭")
	case sfen.GrowthSilver:
		return pick("全金")
	case sfen.GrowthBishop:
		if st.twoChars {
			return []rune{pick("龍龙竜")[0], pick("馬马")[0]}
		}
		return pick("馬马")
	case sfen.GrowthRook:
		if st.twoChars {
			return []rune{pick("龍龙竜")[0], '王'}
		}
		return pick("龍龙竜")
	}
	return text
}

// drawPiece は center（盤面座標）に駒を描く。angle は時計回りのラジアン。
func (s *scene) drawPiece(st *pieceStyle, pc piece, center vec, angle, scale float64) {
	if st.text {
		s.drawText(st, pc, center, scale)
		return
	}
	r := s.r
	k := sizeFactor[pc.kind]
	w := st.width * s.cw * k * scale * uni(r, 0.97, 1.03)
	h := st.height * s.ch * (1 - (1-k)*0.75) * scale * uni(r, 0.97, 1.03)
	if !pc.black {
		angle += math.Pi
	}
	cos, sin := math.Cos(angle), math.Sin(angle)
	local := func(u, v float64) vec {
		return s.warp(center.x+u*cos-v*sin, center.y+u*sin+v*cos)
	}
	outline := func(inset float64) path {
		hw, hh := w/2-inset, h/2-inset
		return polygon(local(0, -hh), local(hw*st.shoulderW, -hh+h*st.shoulderH), local(hw, hh),
			local(-hw, hh), local(-hw*st.shoulderW, -hh+h*st.shoulderH))
	}
	body := outline(0)
	bm := rasterize(body, int(0.12*s.cw)+2)
	if st.shadow > 0 {
		sm := bm.boxBlur(int(uni(r, 0.01, 0.045) * s.cw))
		sm.x += int(st.shadowX * scale)
		sm.y += int(st.shadowY * scale)
		s.c.paint(sm, st.shadow, flat(rgb{45, 28, 10}))
	}
	c0 := s.warp(center.x, center.y)
	ou, ov := uni(r, 0, 1000), uni(r, 0, 1000)
	light := uni(r, -1, 1) * st.bevel * 0.6
	tone := uni(r, 0.96, 1.04)
	shade := func(extra float64) func(int, int) rgb {
		return func(x, y int) rgb {
			dx, dy := float64(x)-c0.x, float64(y)-c0.y
			u, v := dx*cos+dy*sin, -dx*sin+dy*cos
			col := st.grain.at((u+ou)/ss*2, (v+ov)/ss)
			return col.mul(tone + extra + light*u/w*2)
		}
	}
	// 縁 → 面の順に塗り、残った外周が側面に見える
	s.c.paint(bm, 1, func(x, y int) rgb { return shade(0)(x, y).mul(1 - st.edge) })
	if st.bevel > 0 {
		s.c.paint(rasterize(outline(st.edgeWidth), 0), 1, shade(st.bevel))
		s.c.paint(rasterize(outline(st.edgeWidth+0.04*s.cw), 0), 1, shade(0))
	} else {
		s.c.paint(rasterize(outline(st.edgeWidth), 0), 1, shade(0))
	}

	ink := st.ink
	if pc.kind >= sfen.GrowthPawn && st.promotedRed {
		ink = st.red
	}
	text := []rune(st.label(r, pc))
	var alt *typeface
	if st.cursive >= 0 && pc.kind >= sfen.GrowthLance {
		alt = &s.lib.cursive[st.cursive]
		text = cursiveLabel(r, st, pc.kind, text)
	}
	boxes := []textBox{st.single}
	switch {
	case len(text) == 2:
		boxes = []textBox{st.first, st.second}
	case st.twoChars: // 2 文字の駒の成駒（と・崩し字）は小さく細い
		boxes = []textBox{st.small}
	}
	for i, ch := range text {
		g, ok := s.lib.glyph(s.face, ch)
		if alt != nil {
			if a, found := alt.glyph(ch); found {
				g, ok = a, true
			}
		}
		if !ok {
			continue
		}
		b := boxes[i].jitter(r, 0.05)
		if ch == 'と' && st.toWidth > 0 {
			b.w = b.h * h * st.toWidth / w
		}
		weight := st.weight
		if ch == 'と' && !st.twoChars { // CG の「と」は太く大きい。細いかな書体は太らせる
			weight = math.Max(weight, 0) + uni(r, 0.5, 2)*s.cw/130
		}
		s.drawGlyph(g, st, b.u*w, b.v*h, b.w*w, b.h*h, local, weight, st.inkAlpha*uni(r, 0.92, 1), ink)
	}
}

// drawGlyph は字の外接矩形を幅 bw・高さ bh に合わせ、駒の座標系の (u, v) に置く。
//
// **輪郭をなだらかにゆがめて、書き手の違いを足す**（wobble。盤 1 枚の中では同じゆがみ）。
// 筆文字のフォントは数が少なく、そのままでは「その書体」しか覚えないため。
func (s *scene) drawGlyph(g glyph, st *pieceStyle, u, v, bw, bh float64, local func(u, v float64) vec, weight, alpha float64, ink rgb) {
	gw, gh := g.maxX-g.minX, g.maxY-g.minY
	kx, ky := bw/gw, bh/gh
	// 「一」のような扁平・細長い字が引き伸ばされ過ぎないようにする
	kx, ky = math.Min(kx, ky*1.6), math.Min(ky, kx*1.6)
	cx, cy := (g.minX+g.maxX)/2, (g.minY+g.maxY)/2
	p := make(path, len(g.segs))
	for i, seg := range g.segs {
		p[i].op = seg.Op
		for j := range nArgs(seg.Op) {
			x, y := (fix(seg.Args[j].X)-cx)/gw, (fix(seg.Args[j].Y)-cy)/gh // -0.5..0.5
			q := &st.wobble
			x, y = x+wobbleAmp*(q[0]*math.Sin(5*y+3*q[1])+q[2]*x*y*2)-st.shear*y,
				y+wobbleAmp*(q[3]*math.Sin(5*x+3*q[4])+q[5]*x*x*2)
			p[i].p[j] = local(u+x*gw*kx, v+y*gh*ky)
		}
	}
	m := rasterize(p, 3)
	if weight != 0 {
		m = m.weight(weight)
	}
	s.c.paint(m, alpha, flat(ink))
}

// render は局面を画像にし、格子の外枠の座標を返す。labels は段・筋の数字だけに使う乱数。
func render(r, labels *rand.Rand, lib *fontLib, pos position, real, text bool) (*image.RGBA, boardBounds) {
	// マスの幅（出力画素）は 45..85 が中心
	cw := uni(r, 45, 85)
	if chance(r, 0.1) {
		cw = uni(r, 35, 105)
	}
	ratio := uni(r, 1.05, 1.14)
	if !real && chance(r, 0.4) {
		ratio = 1
	}
	cw = math.Round(cw)
	ch := cw * ratio

	margin := func() float64 {
		if chance(r, 0.3) {
			return uni(r, 0, 0.3)
		}
		return uni(r, 0.2, 2.2)
	}
	ml, mr, mt, mb := margin(), margin(), margin(), margin()
	// 外枠の線が欠けないよう最低限の余白は残す
	left := math.Max(3, ml*cw)
	top := math.Max(3, mt*ch)
	wid := int(left + 9*cw + math.Max(3, mr*cw))
	hei := int(top + 9*ch + math.Max(3, mb*ch))

	s := &scene{r: r, lib: lib, c: newCanvas(wid*ss, hei*ss),
		cw: cw * ss, ch: ch * ss, gx: left * ss, gy: top * ss}
	s.face = lib.pick(r, real)
	s.center = vec{s.gx + 4.5*s.cw, s.gy + 4.5*s.ch}
	angle := 0.0
	if real && chance(r, 0.6) || chance(r, 0.1) {
		angle = uni(r, -0.45, 0.45) * math.Pi / 180
		s.keyX, s.keyY = uni(r, -0.004, 0.004), uni(r, -0.004, 0.004)
	}
	s.cos, s.sin = math.Cos(angle), math.Sin(angle)

	board := boardColor(r)
	if !real && chance(r, 0.15) {
		board = hsv(uni(r, 0, 60), uni(r, 0, 0.12), uni(r, 0.6, 0.9))
	}
	if text && chance(r, 0.3) { // 棋書の図面のような白い地
		board = hsv(uni(r, 0, 60), uni(r, 0, 0.05), uni(r, 0.93, 1))
	}
	s.background(board)

	// 盤の板
	ex := func() float64 {
		if real {
			return uni(r, 0.2, 0.6)
		}
		return uni(r, 0.02, 0.5)
	}
	bx0, by0 := s.gx-ex()*s.cw, s.gy-ex()*s.ch
	bx1, by1 := s.gx+(9+ex())*s.cw, s.gy+(9+ex())*s.ch
	contrast := uni(r, 0.015, 0.1)
	if !real && chance(r, 0.6) {
		contrast = 0
	}
	wood := newWood(r, board, contrast)
	gradA := uni(r, -0.1, 0.1)
	gradB := uni(r, -0.1, 0.1)
	if !real && chance(r, 0.5) {
		gradA, gradB = 0, 0
	}
	grad := func(x, y int) float64 {
		return 1 + gradA*(float64(x)-s.center.x)/(9*s.cw) + gradB*(float64(y)-s.center.y)/(9*s.ch)
	}
	s.c.paint(rasterize(s.quad(bx0, by0, bx1, by1), 0), 1, func(x, y int) rgb {
		return wood.at(float64(x)/ss, float64(y)/ss).mul(grad(x, y))
	})

	// 直前の指し手などの強調
	if !real && chance(r, 0.4) {
		tint := []rgb{{120, 190, 255}, {255, 235, 80}, {255, 140, 40}}[r.IntN(3)]
		a := uni(r, 0.25, 0.65)
		for range 1 + r.IntN(2) {
			f, k := float64(r.IntN(9)), float64(r.IntN(9))
			s.c.fill(s.quad(s.gx+f*s.cw, s.gy+k*s.ch, s.gx+(f+1)*s.cw, s.gy+(k+1)*s.ch), a, tint)
		}
	}

	// 罫線と星
	line := board.mul(uni(r, 0.2, 0.7))
	if !real && chance(r, 0.1) {
		line = mix(board, rgb{255, 255, 255}, uni(r, 0.4, 0.8))
	}
	lw := uni(r, 0.9, 2.1) * ss
	outer := lw
	if chance(r, 0.4) {
		outer = lw * uni(r, 1.2, 2.2)
	}
	lineAlpha := uni(r, 0.55, 1)
	for i := range 10 {
		t := lw
		if i == 0 || i == 9 {
			t = outer
		}
		x := s.gx + float64(i)*s.cw
		y := s.gy + float64(i)*s.ch
		s.c.fill(s.quad(x-t/2, s.gy-outer/2, x+t/2, s.gy+9*s.ch+outer/2), lineAlpha, line)
		s.c.fill(s.quad(s.gx-outer/2, y-t/2, s.gx+9*s.cw+outer/2, y+t/2), lineAlpha, line)
	}
	dot := uni(r, 0.03, 0.065) * s.cw
	for _, f := range []float64{3, 6} {
		for _, k := range []float64{3, 6} {
			var pts []vec
			for i := range 12 {
				a := float64(i) * math.Pi / 6
				pts = append(pts, s.warp(s.gx+f*s.cw+dot*math.Cos(a), s.gy+k*s.ch+dot*math.Sin(a)))
			}
			s.c.fill(polygon(pts...), lineAlpha, line)
		}
	}

	s.coordinates(labels, board)

	st := newPieceStyle(r, real, board, s.cw)
	if len(lib.cursive) > 0 && chance(r, 0.55) {
		st.cursive = r.IntN(len(lib.cursive))
	}
	if text {
		st = newTextStyle(r, board, s.cw)
	}
	for rank := range 9 {
		for file := range 9 {
			pc := pos.cells[rank][file]
			if pc == nil {
				continue
			}
			jit := st.rotJitter
			if real && chance(r, 0.04) {
				jit = 12
			}
			center := vec{
				s.gx + (float64(file)+0.5+uni(r, -st.posJitter, st.posJitter))*s.cw,
				s.gy + (float64(rank)+0.5+uni(r, -st.posJitter, st.posJitter))*s.ch,
			}
			s.drawPiece(&st, *pc, center, uni(r, -jit, jit)*math.Pi/180, 1)
		}
	}
	s.stands(&st, board, bx0, bx1)

	// 全体の照明むら
	if real {
		lx, ly := uni(r, -0.12, 0.12), uni(r, -0.12, 0.12)
		for y := range s.c.h {
			for x := range s.c.w {
				k := float32(1 + lx*(float64(x)/float64(s.c.w)-0.5) + ly*(float64(y)/float64(s.c.h)-0.5))
				o := (y*s.c.w + x) * 3
				s.c.pix[o] *= k
				s.c.pix[o+1] *= k
				s.c.pix[o+2] *= k
			}
		}
	}

	img := degrade(r, s.c.downsample(ss), real)

	tl := s.warp(s.gx, s.gy)
	tr := s.warp(s.gx+9*s.cw, s.gy)
	bl := s.warp(s.gx, s.gy+9*s.ch)
	br := s.warp(s.gx+9*s.cw, s.gy+9*s.ch)
	px := func(v float64, limit int) int { return max(0, min(limit, int(math.Round(v/ss)))) }
	return img, boardBounds{
		X1: px((tl.x+bl.x)/2, wid), Y1: px((tl.y+tr.y)/2, hei),
		X2: px((tr.x+br.x)/2, wid), Y2: px((bl.y+br.y)/2, hei),
	}
}
