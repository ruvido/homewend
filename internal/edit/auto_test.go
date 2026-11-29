// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package edit

import (
	"image"
	"image/color"
	"math"
	"testing"
)

// hills is a photo's light as hills: where, how wide, how many of the px.
func hills(h ...[3]float64) (out [256]int) {
	for i := range out {
		s := 0.0
		for _, hill := range h {
			d := (float64(i)/255 - hill[0]) / hill[1]
			s += hill[2] / hill[1] * math.Exp(-d*d/2) * 10_000
		}
		out[i] = int(s)
	}
	return out
}

// The phone's own cases, so both set the same tools for one photo.
func TestAuto(t *testing.T) {
	in := func(a map[string]int, tool string, lo, hi int) {
		t.Helper()
		if v := a[tool]; v < lo || v > hi {
			t.Errorf("%s %d, want %d to %d: %v", tool, v, lo, hi, a)
		}
	}
	dark := Auto(hills([3]float64{0.15, 0.08, 1}))
	in(dark, "Exposure", 11, 38)
	in(Auto(hills([3]float64{0.8, 0.08, 1})), "Exposure", -20, -1)
	flat := Auto(hills([3]float64{0.45, 0.06, 1}))
	in(flat, "Exposure", 0, 0)
	in(flat, "Contrast", 11, 100)
	in(flat, "Whites", 31, 100)
	in(flat, "Blacks", -100, -31)
	night := Auto(hills([3]float64{0.03, 0.03, 0.95}, [3]float64{0.9, 0.05, 0.05}))
	in(night, "Exposure", -100, 15)
	in(night, "Shadows", -100, 12)
	in(night, "Contrast", 0, 0)
	snow := Auto(hills([3]float64{0.92, 0.04, 0.9}, [3]float64{0.3, 0.1, 0.1}))
	in(snow, "Exposure", -20, 100)
	in(snow, "Highlights", 0, 0)
	var even [256]int
	for i := range even {
		even[i] = 100
	}
	good := Auto(even)
	in(good, "Exposure", 0, 0)
	in(good, "Contrast", 0, 0)
	for tool := range good {
		in(good, tool, -15, 15)
	}
	var one [256]int
	one[40] = 1000
	for _, nothing := range []map[string]int{Auto([256]int{}), Auto(one)} {
		for tool, v := range nothing {
			if v != 0 {
				t.Errorf("%s %d from nothing to go by", tool, v)
			}
		}
	}
	for i := range 21 {
		if a := Auto(hills([3]float64{float64(i) / 20, 0.1, 1})); len(a) != 6 {
			t.Errorf("%v: not the six light tools", a)
		}
	}
}

// Lightness reads what the crop keeps: the right half of a photo dark on
// the left and light on the right.
func TestLightness(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	for y := range 50 {
		for x := range 100 {
			v := uint8(40)
			if x >= 50 {
				v = 200
			}
			img.SetNRGBA(x, y, color.NRGBA{v, v, v, 255})
		}
	}
	whole := Lightness(img, Edit{})
	if whole[40] != 256*128 || whole[200] != 256*128 {
		t.Errorf("whole: %d at 40, %d at 200", whole[40], whole[200])
	}
	e, err := Parse([]byte(`{"adjust":{},"tools":2,"crop":{"turns":0,"flip":false,"angle":0,"x":0.25,"y":0,"w":0.5,"h":1,"shape":"Free"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if right := Lightness(img, e); right[200] != 256*256 {
		t.Errorf("the right half: %d at 200", right[200])
	}
}
