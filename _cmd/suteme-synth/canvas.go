package main

import (
	"image"
	"image/draw"
	"math"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/vector"
)

type vec struct{ x, y float64 }

type rgb struct{ r, g, b float64 }

func (c rgb) mul(k float64) rgb { return rgb{c.r * k, c.g * k, c.b * k} }
func mix(a, b rgb, t float64) rgb {
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// hsv は h(度), s, v(0..1) を 0..255 の RGB にする。
func hsv(h, s, v float64) rgb {
	s, v = clamp(s, 0, 1), clamp(v, 0, 1)
	f := func(n float64) float64 {
		k := math.Mod(n+h/60+6, 6)
		return 255 * (v - v*s*math.Max(0, math.Min(math.Min(k, 4-k), 1)))
	}
	return rgb{f(5), f(3), f(1)}
}

// canvas は 0..255 の float32 RGB 画像。
type canvas struct {
	w, h int
	pix  []float32
}

func newCanvas(w, h int) *canvas { return &canvas{w, h, make([]float32, w*h*3)} }

// mask はキャンバス上の矩形領域のアルファ値。
type mask struct {
	x, y, w, h int
	a          []uint8
}

// path は閉じた輪郭の列。op: 0=MoveTo 1=LineTo 2=QuadTo 3=CubeTo
type pathSeg struct {
	op sfnt.SegmentOp
	p  [3]vec
}

type path []pathSeg

func polygon(pts ...vec) path {
	p := path{{op: sfnt.SegmentOpMoveTo, p: [3]vec{pts[0]}}}
	for _, v := range pts[1:] {
		p = append(p, pathSeg{op: sfnt.SegmentOpLineTo, p: [3]vec{v}})
	}
	return p
}

func nArgs(op sfnt.SegmentOp) int {
	switch op {
	case sfnt.SegmentOpQuadTo:
		return 2
	case sfnt.SegmentOpCubeTo:
		return 3
	}
	return 1
}

// rasterize は path を pad だけ余白を持ったマスクにする。
func rasterize(p path, pad int) mask {
	x0, y0, x1, y1 := 1e9, 1e9, -1e9, -1e9
	for _, s := range p {
		for _, v := range s.p[:nArgs(s.op)] {
			x0, y0 = math.Min(x0, v.x), math.Min(y0, v.y)
			x1, y1 = math.Max(x1, v.x), math.Max(y1, v.y)
		}
	}
	m := mask{x: int(math.Floor(x0)) - pad, y: int(math.Floor(y0)) - pad}
	m.w = int(math.Ceil(x1)) + pad - m.x + 1
	m.h = int(math.Ceil(y1)) + pad - m.y + 1
	z := vector.NewRasterizer(m.w, m.h)
	f := func(v vec) (float32, float32) { return float32(v.x - float64(m.x)), float32(v.y - float64(m.y)) }
	for _, s := range p {
		ax, ay := f(s.p[0])
		bx, by := f(s.p[1])
		cx, cy := f(s.p[2])
		switch s.op {
		case sfnt.SegmentOpMoveTo:
			z.ClosePath()
			z.MoveTo(ax, ay)
		case sfnt.SegmentOpLineTo:
			z.LineTo(ax, ay)
		case sfnt.SegmentOpQuadTo:
			z.QuadTo(ax, ay, bx, by)
		case sfnt.SegmentOpCubeTo:
			z.CubeTo(ax, ay, bx, by, cx, cy)
		}
	}
	z.ClosePath()
	dst := image.NewAlpha(image.Rect(0, 0, m.w, m.h))
	z.DrawOp = draw.Src
	z.Draw(dst, dst.Bounds(), image.Opaque, image.Point{})
	m.a = dst.Pix
	return m
}

// paint はマスクを alpha 倍して shader の色で塗る。
func (c *canvas) paint(m mask, alpha float64, shader func(x, y int) rgb) {
	for j := 0; j < m.h; j++ {
		y := m.y + j
		if y < 0 || y >= c.h {
			continue
		}
		for i := 0; i < m.w; i++ {
			a := m.a[j*m.w+i]
			x := m.x + i
			if a == 0 || x < 0 || x >= c.w {
				continue
			}
			t := float32(float64(a) / 255 * alpha)
			col := shader(x, y)
			o := (y*c.w + x) * 3
			c.pix[o] += (float32(col.r) - c.pix[o]) * t
			c.pix[o+1] += (float32(col.g) - c.pix[o+1]) * t
			c.pix[o+2] += (float32(col.b) - c.pix[o+2]) * t
		}
	}
}

func flat(col rgb) func(int, int) rgb { return func(int, int) rgb { return col } }

func (c *canvas) fill(p path, alpha float64, col rgb) { c.paint(rasterize(p, 0), alpha, flat(col)) }

func (c *canvas) rect(x0, y0, x1, y1 float64, alpha float64, col rgb) {
	if x1-x0 < 0.5 || y1-y0 < 0.5 {
		return
	}
	c.fill(polygon(vec{x0, y0}, vec{x1, y0}, vec{x1, y1}, vec{x0, y1}), alpha, col)
}

// boxBlur はマスクを半径 r の箱で 2 回ぼかす（影用）。
func (m mask) boxBlur(r int) mask {
	if r < 1 {
		return m
	}
	a := append([]uint8(nil), m.a...)
	line := make([]uint8, max(m.w, m.h))
	pass := func(start, stride, n int) {
		for i := range n {
			line[i] = a[start+i*stride]
		}
		sum := 0
		for i := 0; i < r && i < n; i++ {
			sum += int(line[i])
		}
		for i := range n {
			if i+r < n {
				sum += int(line[i+r])
			}
			if i-r-1 >= 0 {
				sum -= int(line[i-r-1])
			}
			a[start+i*stride] = uint8(sum / (2*r + 1))
		}
	}
	for range 2 {
		for y := range m.h {
			pass(y*m.w, 1, m.w)
		}
		for x := range m.w {
			pass(x, m.w, m.h)
		}
	}
	m.a = a
	return m
}

// weight は線を太らせる(k>0)・細らせる(k<0)。|k| はその画素数。
func (m mask) weight(k float64) mask {
	grow := k > 0
	k = math.Abs(k)
	for k > 0.01 {
		t := math.Min(k, 1)
		k -= t
		out := append([]uint8(nil), m.a...)
		for y := 1; y < m.h-1; y++ {
			for x := 1; x < m.w-1; x++ {
				i := y*m.w + x
				v := m.a[i]
				for _, n := range [4]int{i - 1, i + 1, i - m.w, i + m.w} {
					if grow {
						v = max(v, m.a[n])
					} else {
						v = min(v, m.a[n])
					}
				}
				out[i] = uint8(float64(m.a[i]) + (float64(v)-float64(m.a[i]))*t)
			}
		}
		m.a = out
	}
	return m
}

// downsample は ss×ss の面積平均で縮小する。
func (c *canvas) downsample(ss int) *canvas {
	d := newCanvas(c.w/ss, c.h/ss)
	inv := 1 / float32(ss*ss)
	for y := range d.h {
		for x := range d.w {
			o := (y*d.w + x) * 3
			for j := range ss {
				s := ((y*ss+j)*c.w + x*ss) * 3
				for range ss {
					d.pix[o] += c.pix[s]
					d.pix[o+1] += c.pix[s+1]
					d.pix[o+2] += c.pix[s+2]
					s += 3
				}
			}
			d.pix[o] *= inv
			d.pix[o+1] *= inv
			d.pix[o+2] *= inv
		}
	}
	return d
}

func (c *canvas) rgba() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, c.w, c.h))
	for i := range c.w * c.h {
		for k := range 3 {
			img.Pix[i*4+k] = uint8(clamp(float64(c.pix[i*3+k])+0.5, 0, 255))
		}
		img.Pix[i*4+3] = 255
	}
	return img
}
