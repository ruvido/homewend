// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package raw

import (
	"image"
	"math"
)

// lens is how a camera drew its picture from the sensor's, correcting its
// lens's distortion in the JPEG and not in the raw data, as most compacts,
// phones and mirrorless bodies do: the point p of the picture, from the
// middle in half diagonals at distance r, is the sensor's at
// p·(k0 + k1 r² + k2 r⁴).
type lens [3]float64

var straight = lens{1, 0, 0}

func (k lens) at(r2 float64) float64 { return k[0] + (k[1]+k[2]*r2)*r2 }

// lensOf is the lens that lays lin on jpg, both w×h, linear and encoded:
// straight unless another moves some point by lensMin of the half diagonal
// and matches clearly better. ok is false when none matches as a camera's
// picture of its raw data does: a preview of a picture since cropped or
// stitched, as a DNG a program wrote.
func lensOf(lin, jpg []float32, w, h int) (k lens, ok bool) {
	// At half the size, as log luminance, blurred: the tone curve keeps the
	// correlation, and the blur lets a guess far off still see the way.
	hw, hh := w/2, h/2
	half := func(p []float32, encoded bool) []float32 {
		out := make([]float32, hw*hh)
		for y := range hh {
			for x := range hw {
				var sum float32
				for _, i := range [4]int{(2*y*w + 2*x) * 3, (2*y*w + 2*x + 1) * 3, ((2*y+1)*w + 2*x) * 3, ((2*y+1)*w + 2*x + 1) * 3} {
					r, g, b := p[i], p[i+1], p[i+2]
					if encoded {
						r, g, b = decoded(r), decoded(g), decoded(b)
					}
					sum += 0.2126*r + 0.7152*g + 0.0722*b
				}
				out[y*hw+x] = float32(math.Log(float64(sum/4) + 1e-3))
			}
		}
		gauss(out, make([]float32, len(out)), hw, hh, 1.5)
		return out
	}
	a, b := half(lin, false), half(jpg, true)
	cx, cy := float64(hw)/2, float64(hh)/2
	diagonal := (cx*cx + cy*cy)
	score := func(k lens) float64 {
		var n, sa, sb, saa, sbb, sab float64
		for y := 0; y < hh; y += 2 {
			dy := float64(y) + 0.5 - cy
			for x := 0; x < hw; x += 2 {
				dx := float64(x) + 0.5 - cx
				f := k.at((dx*dx + dy*dy) / diagonal)
				sx, sy := cx+dx*f-0.5, cy+dy*f-0.5
				if sx < 0 || sy < 0 || sx > float64(hw-1) || sy > float64(hh-1) {
					continue
				}
				va, vb := float64(bilinear(a, hw, sx, sy)), float64(b[y*hw+x])
				n, sa, sb, saa, sbb, sab = n+1, sa+va, sb+vb, saa+va*va, sbb+vb*vb, sab+va*vb
			}
		}
		if n < 100 {
			return -1
		}
		return (sab - sa*sb/n) / math.Sqrt(max((saa-sa*sa/n)*(sbb-sb*sb/n), 1e-12))
	}
	best, top := straight, score(straight)
	still := top
	step := lens{0.02, 0.04, 0.04}
	for range 7 {
		for moved := true; moved; {
			moved = false
			for i := range 3 {
				for _, sign := range [2]float64{-1, 1} {
					k := best
					k[i] += sign * step[i]
					if k[0] < 0.7 || k[0] > 1.3 || math.Abs(k[1]) > 0.5 || math.Abs(k[2]) > 0.5 {
						continue
					}
					if s := score(k); s > top {
						best, top, moved = k, s, true
					}
				}
			}
		}
		for i := range step {
			step[i] /= 2
		}
	}
	far := max(math.Abs(best.at(0)-1), math.Abs(best.at(0.25)-1), math.Abs(best.at(1)-1))
	if far < lensMin || 1-top > lensGain*(1-still) {
		return straight, still >= lensMatch
	}
	return best, top >= lensMatch
}

// lensMin and lensGain are what a lens must move and how much closer it must
// bring the pictures to be used; lensMatch, the least a camera's own match:
// 0.93 to 0.996 on nine raw files of six makes (28/11/2026), 0.08 to 0.68 for
// a stitched panorama's DNG.
const lensMin, lensGain, lensMatch = 0.004, 0.8, 0.85

func decoded(v float32) float32 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return float32(math.Pow((float64(v)+0.055)/1.055, 2.4))
}

func bilinear(p []float32, w int, x, y float64) float32 {
	x0, y0 := int(x), int(y)
	fx, fy := float32(x-float64(x0)), float32(y-float64(y0))
	x1, y1 := x0+1, y0+1
	if x1 >= w {
		x1 = x0
	}
	if y1*w >= len(p) {
		y1 = y0
	}
	top := p[y0*w+x0] + (p[y0*w+x1]-p[y0*w+x0])*fx
	bottom := p[y1*w+x0] + (p[y1*w+x1]-p[y1*w+x0])*fx
	return top + (bottom-top)*fy
}

// drawn is frame of src, a picture stride pixels wide of three samples each,
// as the camera draws it with the lens k: each pixel from the four nearest
// of the sensor's, the edges held.
func drawn[T uint16 | float32](src []T, stride int, frame image.Rectangle, k lens, cores int) []T {
	w, h := frame.Dx(), frame.Dy()
	out := make([]T, w*h*3)
	// An integer sample is rounded, not cut.
	round := 0.0
	if _, ok := any(out).([]uint16); ok {
		round = 0.5
	}
	rows := len(src) / 3 / stride
	cx, cy := float64(w)/2, float64(h)/2
	diagonal := cx*cx + cy*cy
	strips := (h + stripRows - 1) / stripRows
	parallel(strips, cores, func(s int, _ *buffers) {
		for y := s * stripRows; y < min(h, (s+1)*stripRows); y++ {
			dy := float64(y) + 0.5 - cy
			for x := range w {
				dx := float64(x) + 0.5 - cx
				f := k.at((dx*dx + dy*dy) / diagonal)
				sx := min(max(float64(frame.Min.X)+cx+dx*f-0.5, 0), float64(stride-1))
				sy := min(max(float64(frame.Min.Y)+cy+dy*f-0.5, 0), float64(rows-1))
				x0, y0 := int(sx), int(sy)
				x1, y1 := min(x0+1, stride-1), min(y0+1, rows-1)
				fx, fy := sx-float64(x0), sy-float64(y0)
				o := (y*w + x) * 3
				for c := range 3 {
					p00, p01 := float64(src[(y0*stride+x0)*3+c]), float64(src[(y0*stride+x1)*3+c])
					p10, p11 := float64(src[(y1*stride+x0)*3+c]), float64(src[(y1*stride+x1)*3+c])
					top, bottom := p00+(p01-p00)*fx, p10+(p11-p10)*fx
					out[o+c] = T(top + (bottom-top)*fy + round)
				}
			}
		}
	})
	return out
}
