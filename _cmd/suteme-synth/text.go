package main

import (
	"math"
	"math/rand/v2"

	"github.com/ShinteLab/core/sfen"
)

// 駒の形を描かず、字だけを置く盤（将棋ソフトの盤面表示・棋書の図面）。
//
// 駒の形がある盤と違い、字は枠に合わせて引き伸ばさず、フォントの字の大きさと位置のまま置く。
// 「と」が小さく細い・字がマスの中心から少しずれる、という見た目がそのまま特徴になるため。

// textSeed は文字だけの盤の乱数を、ほかの盤と分けるための値。
// 分けてあるので、文字だけの盤を足しても、ほかの盤の絵は 1 画素も変わらない。
const textSeed = 0x8ebc6af09c88c6e3

// newTextStyle は文字だけの盤の字の見た目。
func newTextStyle(r *rand.Rand, board rgb, cw float64) pieceStyle {
	st := pieceStyle{
		text:      true,
		textSize:  uni(r, 0.62, 0.92),
		posY:      uni(r, -0.03, 0.05),
		cursive:   -1,
		inkAlpha:  uni(r, 0.75, 1),
		ink:       hsv(uni(r, 0, 40), uni(r, 0, 0.5), uni(r, 0, 0.18)),
		red:       hsv(uni(r, -4, 12), uni(r, 0.75, 0.95), uni(r, 0.55, 0.85)),
		oldDragon: chance(r, 0.35),
		weight:    uni(r, -0.2, 1) * cw / 130,
		body:      board,
	}
	st.promotedRed = chance(r, 0.35)
	return st
}

// textLabel は駒に書く 1 文字。
func textLabel(r *rand.Rand, st *pieceStyle, pc piece) rune {
	switch pc.kind {
	case sfen.King:
		if chance(r, 0.5) {
			return '王'
		}
		return '玉'
	case sfen.GrowthRook:
		if st.oldDragon {
			return '竜'
		}
		return '龍'
	}
	return map[int]rune{
		sfen.Pawn: '歩', sfen.Lance: '香', sfen.Knight: '桂', sfen.Silver: '銀', sfen.Gold: '金', sfen.Bishop: '角', sfen.Rook: '飛',
		sfen.GrowthPawn: 'と', sfen.GrowthLance: '杏', sfen.GrowthKnight: '圭', sfen.GrowthSilver: '全', sfen.GrowthBishop: '馬',
	}[pc.kind]
}

// drawText は字だけの駒を center（盤面座標）に描く。
func (s *scene) drawText(st *pieceStyle, pc piece, center vec, scale float64) {
	g, ok := s.lib.glyph(s.face, textLabel(s.r, st, pc))
	if !ok {
		return
	}
	sign := 1.0
	if !pc.black {
		sign = -1
	}
	local := func(u, v float64) vec { return s.warp(center.x+sign*u, center.y+sign*v) }
	ink := st.ink
	if pc.kind >= sfen.GrowthPawn && st.promotedRed {
		ink = st.red
	}
	// 字の枠（em）の中心をマスの中心に置く。和文フォントの枠は、基準線の下 0.12 から上 0.88 まで
	k := st.textSize * math.Min(s.cw, s.ch) * scale / glyphPpem
	u := ((g.minX+g.maxX)/2 - 0.5*glyphPpem) * k
	v := ((g.minY+g.maxY)/2 + 0.38*glyphPpem) * k
	s.drawGlyph(g, st, u, v+st.posY*s.ch, (g.maxX-g.minX)*k, (g.maxY-g.minY)*k, local, st.weight, st.inkAlpha, ink)
}
