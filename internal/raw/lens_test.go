// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package raw

import (
	"errors"
	"image"
	"math"
	"testing"
)

// lensed is the picture p as a camera drawing it with the lens k makes it.
func lensed(p *image.RGBA, k lens) *image.RGBA {
	b := p.Bounds()
	px := make([]float32, 0, b.Dx()*b.Dy()*3)
	for i := 0; i < len(p.Pix); i += 4 {
		px = append(px, float32(p.Pix[i]), float32(p.Pix[i+1]), float32(p.Pix[i+2]))
	}
	px = drawn(px, b.Dx(), b, k, 0)
	out := image.NewRGBA(b)
	for i := range len(px) / 3 {
		for c := range 3 {
			out.Pix[4*i+c] = byte(px[3*i+c] + 0.5)
		}
		out.Pix[4*i+3] = 255
	}
	return out
}

// The fit finds the lens a camera corrected and the shading it took away,
// and finds none where there is none.
func TestFitFindsTheLensAndTheShading(t *testing.T) {
	in := image.Rect(0, 0, 768, 512)
	for _, c := range []struct {
		k lens
		s shade
	}{{straight, shade{}}, {lens{0.97, -0.06, -0.04}, shade{0.5, -0.1}}} {
		img, meta, preview := synthetic(baseCurve, baseM, c.s, 768, 512)
		l, err := fit(img, in, lensed(preview, c.k), meta)
		if err != nil {
			t.Fatal(err)
		}
		for _, r2 := range []float64{0, 0.5, 1} {
			if d := math.Abs(l.lens.at(r2) - c.k.at(r2)); d > 0.004 {
				t.Errorf("lens %v at r² %g: %.4f off %v", l.lens, r2, d, c.k)
			}
			if d := math.Abs(math.Log(l.shade.gain(r2) / c.s.gain(r2))); d > 0.05 {
				t.Errorf("shade %v at r² %g: %.3f off %v", l.shade, r2, d, c.s)
			}
		}
	}
}

// A preview of another picture is no preview to fit to.
func TestFitRefusesAnotherPicture(t *testing.T) {
	img, meta, _ := synthetic(baseCurve, baseM, shade{}, 384, 256)
	other := image.NewRGBA(image.Rect(0, 0, 384, 256))
	for i := range other.Pix {
		other.Pix[i] = byte(i * 7919 % 251)
	}
	if _, err := fit(img, image.Rect(0, 0, 384, 256), other, meta); !errors.Is(err, ErrUnlike) {
		t.Errorf("fitted to another picture: %v", err)
	}
}
