package imaging_test

import (
	"bytes"
	"image"
	"math/rand"
	"testing"

	"github.com/ShinteLab/suteme/internal/imaging"
	"github.com/ShinteLab/suteme/internal/testutil"
)

// 全体を 1 回ぼかして写す近道が、範囲ごとにぼかし直すのと同じ答えを返すこと。
// 縁 2px は値が違うので、画像の端に接する範囲・小さい範囲も混ぜる
func TestBlurredGrayMatchesBoxBlur(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for name, img := range testutil.ImageVariants(t) {
		b := img.Bounds()
		// 輝度を先に作ってある範囲が、画像全体のときと一部だけのとき
		for _, area := range []image.Rectangle{b, b.Inset(20)} {
			p := imaging.WithGrayPlane(img, area)
			rects := []image.Rectangle{area, b, area.Inset(1), area.Inset(2), image.Rectangle{Min: area.Min, Max: area.Min.Add(image.Pt(5, 5))}}
			for range 60 {
				w, h := 1+rng.Intn(area.Dx()), 1+rng.Intn(area.Dy())
				if len(rects)%3 == 0 {
					w, h = 1+rng.Intn(8), 1+rng.Intn(8)
				}
				at := area.Min.Add(image.Pt(rng.Intn(area.Dx()-w+1), rng.Intn(area.Dy()-h+1)))
				rects = append(rects, image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))})
			}
			for _, r := range rects {
				got, want := imaging.BlurredGray(p, r), testutil.BoxBlurNaive(imaging.RGBAGray(img, r), 2)
				if got.Bounds() != want.Bounds() {
					t.Fatalf("%s %v: bounds %v, want %v", name, r, got.Bounds(), want.Bounds())
				}
				for y := r.Min.Y; y < r.Max.Y; y++ {
					g := got.Pix[got.PixOffset(r.Min.X, y):][:r.Dx()]
					if w := want.Pix[want.PixOffset(r.Min.X, y):][:r.Dx()]; !bytes.Equal(g, w) {
						t.Fatalf("%s %v: %d 行目が違う", name, r, y-r.Min.Y)
					}
				}
			}
		}
	}
}
