package main

import (
	"math/rand/v2"
	"strings"

	"github.com/ShinteLab/core/sfen"
)

// piece は盤上の 1 枚。kind は core/sfen の駒コード、black は先手（画像の下側）。
type piece struct {
	kind  int
	black bool
}

// position は rank=0 が上段、file=0 が左端（SFEN の記述順）の盤。
type position struct {
	cells [9][9]*piece
}

func (p *position) count() int {
	n := 0
	for r := range p.cells {
		for f := range p.cells[r] {
			if p.cells[r][f] != nil {
				n++
			}
		}
	}
	return n
}

func (p *position) sfen() string {
	board := sfen.FormatBoard(func(rank, file int) string {
		pc := p.cells[rank][file]
		if pc == nil {
			return ""
		}
		s := sfen.Letter(pc.kind)
		if !pc.black {
			s = strings.ToLower(s)
		}
		if pc.kind >= sfen.GrowthPawn {
			s = "+" + s
		}
		return s
	})
	return board + " b - 1"
}

const startBoard = "lnsgkgsnl/1r5b1/ppppppppp/9/9/9/PPPPPPPPP/1B5R1/LNSGKGSNL"

var classes = []int{
	sfen.Pawn, sfen.Lance, sfen.Knight, sfen.Silver, sfen.Gold, sfen.Bishop, sfen.Rook, sfen.King,
	sfen.GrowthPawn, sfen.GrowthLance, sfen.GrowthKnight, sfen.GrowthSilver, sfen.GrowthBishop, sfen.GrowthRook,
}

func promote(kind int) int {
	switch kind {
	case sfen.Pawn:
		return sfen.GrowthPawn
	case sfen.Lance:
		return sfen.GrowthLance
	case sfen.Knight:
		return sfen.GrowthKnight
	case sfen.Silver:
		return sfen.GrowthSilver
	case sfen.Rook:
		return sfen.GrowthRook
	case sfen.Bishop:
		return sfen.GrowthBishop
	}
	return kind
}

// randomPosition は半分を「初形を崩した局面」、残りを「駒種を均した無作為配置」にする。
// 学習用なので合法性は問わない。
func randomPosition(r *rand.Rand) position {
	if r.IntN(2) == 0 {
		return shuffledStart(r)
	}
	return balancedRandom(r)
}

func shuffledStart(r *rand.Rand) position {
	var p position
	if err := sfen.ParseBoard(startBoard, func(rank, file, base int, black, _ bool) {
		p.cells[rank][file] = &piece{base, black}
	}); err != nil {
		panic(err)
	}
	moves := r.IntN(80)
	for range moves {
		rank, file := r.IntN(9), r.IntN(9)
		pc := p.cells[rank][file]
		if pc == nil {
			continue
		}
		step := 1 + r.IntN(2)
		if !pc.black {
			step = -step
		}
		if r.IntN(5) == 0 {
			step = -step
		}
		nr, nf := rank-step, file+r.IntN(5)-2
		if nr < 0 || nr > 8 || nf < 0 || nf > 8 {
			continue
		}
		if t := p.cells[nr][nf]; t != nil && (t.black == pc.black || r.IntN(3) != 0) {
			continue
		}
		if ((pc.black && nr <= 2) || (!pc.black && nr >= 6)) && r.IntN(2) == 0 {
			pc.kind = promote(pc.kind)
		}
		p.cells[nr][nf], p.cells[rank][file] = pc, nil
	}
	return p
}

func balancedRandom(r *rand.Rand) position {
	var p position
	n := 25 + r.IntN(21)
	squares := r.Perm(81)[:n]
	var bag []int
	for _, sq := range squares {
		if len(bag) == 0 {
			// 成駒は 3 回に 1 回だけ袋に入れる。均等にすると、実際には盤の数 % しか無い成駒が
			// 学習データの半分近くを占め、普通の駒が成駒へ引き寄せられる
			for _, i := range r.Perm(len(classes)) {
				if classes[i] >= sfen.GrowthPawn && r.IntN(3) != 0 {
					continue
				}
				bag = append(bag, classes[i])
			}
		}
		p.cells[sq/9][sq%9] = &piece{bag[0], r.IntN(2) == 0}
		bag = bag[1:]
	}
	return p
}
