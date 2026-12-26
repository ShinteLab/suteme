package main

import (
	"math"
	"math/rand/v2"
)

// 周囲に置く文字の素材（実在の人名・番組名は使わない）
var noiseText = []rune("先手後番残り時間評価値解説中継次の一手秒読み投了検討戦型第局目0123456789:.%+-ABCDEFGHIJKLMNOPQRSTUVWXYZあいうえおかきくけこ")

func randomColor(r *rand.Rand) rgb {
	switch r.IntN(4) {
	case 0: // 暗い UI
		return hsv(uni(r, 0, 360), uni(r, 0, 0.5), uni(r, 0.03, 0.3))
	case 1: // 明るい地
		return hsv(uni(r, 0, 360), uni(r, 0, 0.15), uni(r, 0.75, 1))
	case 2: // 木の色
		return hsv(uni(r, 15, 45), uni(r, 0.3, 0.8), uni(r, 0.2, 0.75))
	}
	return hsv(uni(r, 0, 360), uni(r, 0.1, 0.9), uni(r, 0.2, 0.95))
}

// background は盤の外側（単色・盤枠の木・暗い UI と、無作為な矩形や文字）を描く。
func (s *scene) background(board rgb) {
	r, c := s.r, s.c
	base := randomColor(r)
	var wood *woodTex
	if chance(r, 0.35) {
		base = board.mul(uni(r, 0.35, 0.85))
		wood = newWood(r, base, uni(r, 0.03, 0.14))
	}
	g := uni(r, -0.2, 0.2)
	for y := range c.h {
		for x := range c.w {
			col := base
			if wood != nil {
				col = wood.at(float64(x)/ss, float64(y)/ss)
			}
			col = col.mul(1 + g*(float64(y)/float64(c.h)-0.5))
			o := (y*c.w + x) * 3
			c.pix[o], c.pix[o+1], c.pix[o+2] = float32(col.r), float32(col.g), float32(col.b)
		}
	}
	if chance(r, 0.25) {
		return
	}
	w, h := float64(c.w), float64(c.h)
	// 盤に隠れる位置は後で上書きされる
	for range r.IntN(14) {
		x, y := uni(r, -0.1, 1)*w, uni(r, -0.1, 1)*h
		c.rect(x, y, x+uni(r, 0.2, 4)*s.cw, y+uni(r, 0.05, 1.2)*s.ch, uni(r, 0.5, 1), randomColor(r))
	}
	for range r.IntN(16) {
		x, y := uni(r, 0, 1)*w, uni(r, 0, 1)*h
		size := uni(r, 0.2, 0.7) * s.cw
		col := randomColor(r)
		for range 1 + r.IntN(8) {
			if x >= w {
				break
			}
			if gl, ok := s.lib.glyph(s.face, noiseText[r.IntN(len(noiseText))]); ok {
				ox, oy := x, y
				s.drawGlyph(gl, &pieceStyle{}, 0, 0, size*0.9, size, func(u, v float64) vec { return vec{ox + u, oy + v} }, 0, 1, col)
			}
			x += size
		}
	}
}

// coordinates は盤の右に段、上に筋の数字を、マスと同じ間隔で書く（6 割の盤）。
//
// **帯の判定器（盤の縁か外か）のための絵。** 中継の大盤やアプリは盤と同じ色の地に数字が並び、
// これを見たことのない判定器は数字の列を盤の 1 列と読んで、枠を 1 マス滑らせる。
func (s *scene) coordinates(r *rand.Rand, board rgb) {
	if !chance(r, 0.6) {
		return
	}
	size := uni(r, 0.2, 0.42) * s.cw
	dx, dy := uni(r, 0.25, 0.6)*s.cw, uni(r, 0.25, 0.6)*s.ch
	ink := board.mul(uni(r, 0.1, 0.6))
	if chance(r, 0.2) {
		ink = rgb{240, 240, 240}
	}
	ranks, files := []rune("一二三四五六七八九"), []rune("987654321")
	if chance(r, 0.2) {
		ranks = []rune("123456789")
	}
	put := func(ch rune, x, y float64) {
		if gl, ok := s.lib.glyph(s.face, ch); ok {
			s.drawGlyph(gl, &pieceStyle{}, 0, 0, size*0.9, size, func(u, v float64) vec { return s.warp(x+u, y+v) }, 0, 1, ink)
		}
	}
	for i := range 9 {
		at := float64(i) + 0.5
		put(ranks[i], s.gx+9*s.cw+dx, s.gy+at*s.ch)
		put(files[i], s.gx+at*s.cw, s.gy-dy)
	}
}

// stands は左右の余白に駒台と数枚の駒を置く。
func (s *scene) stands(st *pieceStyle, board rgb, bx0, bx1 float64) {
	r := s.r
	type side struct {
		lo, hi float64
		black  bool
		y      float64
	}
	sides := []side{
		{0, bx0 - 0.08*s.cw, false, s.gy},
		{bx1 + 0.08*s.cw, float64(s.c.w), true, s.gy + 5.8*s.ch},
	}
	for _, sd := range sides {
		avail := sd.hi - sd.lo
		if avail < 0.9*s.cw || !chance(r, 0.55) {
			continue
		}
		width := math.Min(avail, uni(r, 1.2, 2.2)*s.cw)
		x0 := sd.lo
		if !sd.black {
			x0 = sd.hi - width
		}
		height := uni(r, 1.6, 3.2) * s.ch
		col := board.mul(uni(r, 0.6, 1.05))
		s.c.rect(x0, sd.y, x0+width, sd.y+height, 1, col)
		for range r.IntN(5) {
			kind := classes[r.IntN(7)]
			center := vec{x0 + uni(r, 0.4, math.Max(0.41, width/s.cw-0.4))*s.cw, sd.y + uni(r, 0.5, height/s.ch-0.5)*s.ch}
			s.drawPiece(st, piece{kind, sd.black}, center, uni(r, -0.1, 0.1), uni(r, 0.85, 1))
		}
	}
}
