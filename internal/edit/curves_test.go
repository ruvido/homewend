// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package edit

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"
)

// docs/edit.md, "Test vectors", "Curves".
var curveInputs = []int{0, 20, 40, 60, 80, 100, 128, 150, 180, 230, 255}

var curveVectors = []struct {
	points string
	want   []float64
}{
	{`[[0,0],[69,51],[184,209],[255,255]]`, []float64{0, 12.602, 26.404, 42.606, 62.971, 89.769, 133.127, 167.050, 205.124, 241.838, 255}},
	{`[[0,20],[128,128],[255,235]]`, []float64{20, 36.881, 53.761, 70.639, 87.515, 104.387, 128, 146.546, 171.826, 213.944, 235}},
	{`[[40,0],[220,255]]`, []float64{0, 0, 0, 28.333, 56.667, 85, 124.667, 155.833, 198.333, 255, 255}},
	{`[[0,255],[255,0]]`, []float64{255, 235, 215, 195, 175, 155, 127, 105, 75, 25, 0}},
	{`[[30,40],[90,200],[120,60],[240,60]]`, []float64{40, 40, 79.630, 150, 193.704, 163.704, 60, 60, 60, 60, 60}},
}

func parsed(t *testing.T, data string) Edit {
	t.Helper()
	e, err := Parse([]byte(data))
	if err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	return e
}

func TestCurveVectors(t *testing.T) {
	for _, v := range curveVectors {
		table := parsed(t, `{"adjust":{},"tools":2,"curves":{"all":`+v.points+`}}`).curves[0].table()
		for i, in := range curveInputs {
			if got := 255 * table[in]; math.Abs(got-v.want[i]) > 0.001 {
				t.Errorf("%s at %d: %.3f, want %.3f", v.points, in, got, v.want[i])
			}
		}
	}
}

func TestCurveColours(t *testing.T) {
	const all, blue = `"all":[[0,0],[69,51],[184,209],[255,255]]`, `"blue":[[0,20],[128,128],[255,235]]`
	const three = all + `,"red":[[40,0],[220,255]],` + blue
	in := colours(t, colourInputs)
	src := filled(len(in), 1, func(x, _ int) color.NRGBA { return in[x] })
	for _, v := range []struct{ adjust, curves, want string }{
		{"", all, "0,0,0 43,26,13 116,116,116 113,152,133 225,178,141 63,120,236 242,43,205 255,255,255"},
		{"", blue, "0,0,20 60,40,37 117,117,119 115,140,128 204,158,132 80,120,206 230,60,172 255,255,235"},
		{"", three, "0,0,13 18,26,24 103,116,118 99,152,133 243,178,140 40,120,226 255,43,196 255,255,245"},
		{`"Exposure":25`, three, "0,0,13 46,41,31 195,182,175 191,216,192 255,229,198 92,188,239 255,69,229 255,255,245"},
	} {
		got := Draw(src, parsed(t, `{"adjust":{`+v.adjust+`},"tools":2,"curves":{`+v.curves+`}}`))
		for i, want := range colours(t, v.want) {
			near(t, fmt.Sprintf("%s %s of %v", v.adjust, v.curves, in[i]), got.NRGBAAt(i, 0), want, 1)
		}
	}
}

// The curves come after Shadows to Blacks and before Clarity and the rest: an
// edit with both is the one's picture under the other's.
func TestCurvesInTheOrder(t *testing.T) {
	const curves = `"curves":{"all":[[0,0],[69,51],[184,209],[255,255]],"red":[[40,0],[220,255]]}`
	src := scene(64, 48)
	for _, v := range []struct{ first, then, both string }{
		{`"adjust":{"Shadows":60,"Contrast":30}`, `"adjust":{},` + curves, `"adjust":{"Shadows":60,"Contrast":30},` + curves},
		{`"adjust":{},` + curves, `"adjust":{"Vibrance":50,"BlackWhite":30}`, `"adjust":{"Vibrance":50,"BlackWhite":30},` + curves},
	} {
		draw := func(img image.Image, fields string) *image.NRGBA {
			return Draw(img, parsed(t, `{"tools":2,`+fields+`}`))
		}
		got, want := draw(src, v.both), draw(draw(src, v.first), v.then)
		for y := range 48 {
			for x := range 64 {
				near(t, v.both, got.NRGBAAt(x, y), want.NRGBAAt(x, y), 4)
			}
		}
	}
}

func TestCurvesRead(t *testing.T) {
	plain := parsed(t, `{"adjust":{"Warmth":5},"tools":2}`)
	for _, same := range []string{`{}`, `{"all":[[0,0],[255,255]]}`, `{"red":[[0,0],[90,90],[255,255]]}`, `{"later":1}`} {
		if e := parsed(t, `{"adjust":{"Warmth":5},"tools":2,"curves":`+same+`}`); e != plain {
			t.Errorf("curves %s are not none", same)
		}
	}
	if e := parsed(t, `{"adjust":{},"tools":2,"curves":{"all":[[10,10],[255,255]]}}`); e.None() {
		t.Error("a curve that starts at 10 is none")
	}
	for _, bad := range []string{`null`, `[]`, `{"all":null}`, `{"all":[[0,0]]}`, `{"all":[[0,0],[0,9]]}`, `{"all":[[9,0],[4,9]]}`,
		`{"all":[[0,0],[256,9]]}`, `{"all":[[-1,0],[25,9]]}`, `{"all":[[0,0.5],[25,9]]}`, `{"all":[[0],[25,9]]}`, `{"all":[[0,0,0],[25,9]]}`,
		`{"all":[[0,0],[1,1],[2,2],[3,3],[4,4],[5,5],[6,6],[7,7],[8,8],[9,9],[10,10],[11,11],[12,12],[13,13],[14,14],[15,15],[16,16]]}`} {
		if _, err := Parse([]byte(`{"adjust":{},"tools":2,"curves":` + bad + `}`)); err == nil {
			t.Errorf("curves %s are read", bad)
		}
	}
	const curves = `"curves":{"all":[[0,30],[255,255]]}`
	if !Removes([]byte(`{"adjust":{},"tools":2,"curves":{"all":[[0,0],[255,255]]}}`)) || Removes([]byte(`{"adjust":{},"tools":2,`+curves+`}`)) {
		t.Error("only straight curves are the photo as it came")
	}
	// Turned, they stay; back where it began, the crop goes.
	turned := []byte(`{"adjust":{},"tools":2,` + curves + `}`)
	for range 4 {
		var err error
		if turned, err = TurnLeft(turned); err != nil {
			t.Fatal(err)
		}
	}
	if string(turned) != `{"adjust":{},"curves":{"all":[[0,30],[255,255]]},"tools":2}` {
		t.Errorf("turned round: %s", turned)
	}
	// A preset's curves take the place of a photo's; one with none takes them off.
	for preset, want := range map[string]string{"": `{"adjust":{},"tools":2}`, `{"red":[[0,9],[255,255]]}`: `{"adjust":{},"curves":{"red":[[0,9],[255,255]]},"tools":2}`} {
		p := Preset{}
		if preset != "" {
			p.Curves = []byte(preset)
		}
		if got, err := Adjusted([]byte(`{"adjust":{"Warmth":5},"tools":2,`+curves+`}`), p); err != nil || string(got) != want {
			t.Errorf("preset %s: %s %v", preset, got, err)
		}
	}
}

// A look's curves are written with few points and read back the same, and the
// person's own come after them.
func TestCurvesOfALook(t *testing.T) {
	shape := func(x float64) float64 { return min(max((x-0.1)*1.3-0.1*math.Sin(9*x), 0), 1) }
	dark := func(x float64) float64 { return x * x }
	c := CurvesOf([4]func(float64) float64{shape, nil, nil, dark})
	if c[0].n > 12 || c[1].n != 0 {
		t.Errorf("%d points for all, %d for red", c[0].n, c[1].n)
	}
	off := func(p points, f func(float64) float64) (most float64) {
		for i, v := range p.table() {
			most = max(most, 255*math.Abs(v-f(float64(i)/255)))
		}
		return most
	}
	if a, b := off(c[0], shape), off(c[3], dark); a > 1.6 || b > 1.6 {
		t.Errorf("off by %.2f and %.2f of 255", a, b)
	}
	data, err := c.MarshalJSON()
	var back Curves
	if err != nil || back.UnmarshalJSON(data) != nil || back != c {
		t.Errorf("%s read back %+v", data, back)
	}
	look := Look{W: 1, H: 1, Aspect: 1.5, Vibrance: 20, Curves: c}
	src := scene(40, 30)
	draw := func(img image.Image, data string) *image.NRGBA { return Draw(img, parsed(t, data)) }
	for _, own := range []string{`{"all":[[0,20],[255,240]]}`, `{"green":[[0,0],[90,130],[255,255]]}`} {
		edited := `{"adjust":{},"tools":2,"curves":` + own + `}`
		curved := Look{W: 1, H: 1, Aspect: 1.5, Curves: c}
		first, _ := Onto("{}", curved, 0)
		both, err := Onto(edited, curved, 0)
		if err != nil {
			t.Fatal(err)
		}
		got, want := draw(src, both), draw(draw(src, first), edited)
		for y := range 30 {
			for x := range 40 {
				near(t, own, got.NRGBAAt(x, y), want.NRGBAAt(x, y), 5)
			}
		}
	}
	if out, err := Onto(`{"adjust":{"Vibrance":90},"tools":2}`, look, 0); err != nil || parsed(t, out).adjust[vibrance] != 100 || parsed(t, out).curves != c {
		t.Errorf("%s %v", out, err)
	}
}
