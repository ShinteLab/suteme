package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	"math"
	"math/rand/v2"

	xdraw "golang.org/x/image/draw"
)

// degrade は撮影・配信で起きる劣化（階調・ぼけ・縮小・雑音・JPEG）を掛ける。
func degrade(r *rand.Rand, c *canvas, real bool) *image.RGBA {
	// 階調: 明るさ・コントラスト・ガンマ。ときどき低コントラストや露出過多
	contrast, bright, gamma := uni(r, 0.85, 1.15), uni(r, -15, 15), uni(r, 0.85, 1.18)
	switch x := r.Float64(); {
	case x < 0.08:
		contrast = uni(r, 0.55, 0.8)
	case x < 0.14:
		bright, gamma = uni(r, 20, 45), uni(r, 0.7, 0.9)
	}
	var lut [1025]float32
	for i := range lut {
		v := math.Pow(float64(i)/1024, gamma) * 255
		lut[i] = float32((v-160)*contrast + 160 + bright)
	}
	for i, v := range c.pix {
		c.pix[i] = lut[int(clamp(float64(v)/255, 0, 1)*1024)]
	}

	maxSigma := 0.7
	if real {
		maxSigma = 1.4
	}
	if chance(r, 0.75) {
		blur(c, r.Float64()*r.Float64()*maxSigma+r.Float64()*0.3*maxSigma/1.4)
	}
	img := c.rgba()
	if chance(r, 0.3) {
		k := uni(r, 0.55, 0.9)
		small := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(c.w)*k)), max(1, int(float64(c.h)*k))))
		xdraw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
		xdraw.CatmullRom.Scale(img, img.Bounds(), small, small.Bounds(), draw.Src, nil)
	}
	noise := 0.0
	if real {
		noise = uni(r, 0, 5)
	} else if chance(r, 0.3) {
		noise = uni(r, 0, 2)
	}
	if noise > 0 {
		for i := 0; i < len(img.Pix); i += 4 {
			n := r.NormFloat64() * noise
			for k := range 3 {
				img.Pix[i+k] = uint8(clamp(float64(img.Pix[i+k])+n+0.5, 0, 255))
			}
		}
	}
	if real || chance(r, 0.6) {
		q := 45 + r.IntN(51)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err == nil {
			if dec, err := jpeg.Decode(&buf); err == nil {
				draw.Draw(img, img.Bounds(), dec, image.Point{}, draw.Src)
			}
		}
	}
	return img
}

// blur は分離型のガウスぼかし。
func blur(c *canvas, sigma float64) {
	if sigma < 0.25 {
		return
	}
	rad := int(math.Ceil(sigma * 2.5))
	k := make([]float32, 2*rad+1)
	sum := float32(0)
	for i := range k {
		d := float64(i - rad)
		k[i] = float32(math.Exp(-d * d / (2 * sigma * sigma)))
		sum += k[i]
	}
	for i := range k {
		k[i] /= sum
	}
	line := make([]float32, max(c.w, c.h)*3)
	pass := func(start, stride, n int) {
		for i := range n {
			copy(line[i*3:i*3+3], c.pix[start+i*stride:])
		}
		for i := range n {
			var a, b, d float32
			for j, w := range k {
				p := min(n-1, max(0, i+j-rad)) * 3
				a += line[p] * w
				b += line[p+1] * w
				d += line[p+2] * w
			}
			o := start + i*stride
			c.pix[o], c.pix[o+1], c.pix[o+2] = a, b, d
		}
	}
	for y := range c.h {
		pass(y*c.w*3, 3, c.w)
	}
	for x := range c.w {
		pass(x*3, c.w*3, c.h)
	}
}
