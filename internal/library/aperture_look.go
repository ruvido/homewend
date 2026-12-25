// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ruvido/homewend/internal/edit"
)

// apertureLook is how an edit draws a version's adjustments on its file's
// picture of w by h px as its camera wrote it, before its own EXIF
// orientation (apertureMarks.drawnOn turns it upright): nil when none
// changes the picture; Partly when one is on that no edit draws.
//
// The numbers were fitted on 130 versions of two libraries of 2013 and 2014,
// each against Aperture's own preview of it, and checked on 143 others: the
// mean difference went from 18 of 255 to 7 on the first, 17 to 7 on the
// others. Whether
// a version's look is near enough is asked of its own preview (asDrawn).
//
//   - Straighten (inputRotation, degrees anticlockwise) tilts the picture
//     and keeps of it the largest frame of its shape; the edit's tilt goes
//     by half degrees, the nearest is taken.
//   - Crop (inputXOrigin, inputYOrigin, inputWidth, inputHeight) keeps a
//     frame, in px from the bottom left corner of what the tilt drew: the
//     whole tilted picture, past its corners.
//   - What works on each channel alone, Aperture's black point, brightness,
//     contrast, curves, midtone contrast and levels, in its order, is the
//     edit's curves (apertureTones).
//   - Black & White (RKChannelMixerOperation of inputType 6) is BlackWhite
//     with its light mixed of inputRValue, inputGValue and inputBValue
//     per cent of the linear R, G and B (29.9, 58.7 and 11.4 in most), not
//     of W's shares.
//
// Its raw decoding is no adjustment: this library develops a raw file its
// own way; nor is one that changes nothing (idle).
func apertureLook(adjustments []Adjustment, w, h float64) *edit.Look {
	look := edit.Whole
	if look.Aspect = w / h; !(w > 0 && h > 0) {
		look.Aspect = 0
	}
	// The strength of its tools, 1 the most.
	var exposure, highlights, shadows, warmth, tint, vibrance, blackWhite, clarity, sharpen, vignette float64
	// The tilt's sine and cosine, none until a straighten.
	sin, cos := 0.0, 1.0
	cropped := false
	for _, a := range adjustments {
		if !a.On || rawDecoding[a.Name] || a.idle() {
			continue
		}
		switch a.Name {
		case "RKStraightenCropOperation":
			tilt := a.input("inputRotation")
			angle := math.Round(-2 * tilt)
			// A master of no size known: nothing is framed on it.
			if look.Aspect == 0 || cropped || !(math.Abs(angle) <= 90) {
				look.Partly = true
				continue
			}
			look.Angle = int(angle)
			// The largest frame of the picture's shape the tilt keeps whole.
			sin, cos = math.Abs(math.Sin(tilt*math.Pi/180)), math.Cos(tilt*math.Pi/180)
			k := min(w/(w*cos+h*sin), h/(w*sin+h*cos))
			look.W, look.H = k, k
		case "RKCropOperation":
			x, y, cw, ch := a.input("inputXOrigin"), a.input("inputYOrigin"), a.input("inputWidth"), a.input("inputHeight")
			bw, bh := w*cos+h*sin, w*sin+h*cos
			if look.Aspect == 0 || !(x >= 0 && y >= 0 && cw > 0 && ch > 0 && x+cw <= bw+0.5 && y+ch <= bh+0.5) {
				look.Partly = true
				continue
			}
			// Its centre from the tilted picture's, along the tilt, onto
			// the picture.
			dx, dy := x+cw/2-bw/2, bh/2-y-ch/2
			s, c := math.Sincos(math.Pi / 360 * float64(look.Angle))
			look.X, look.Y = (c*dx+s*dy)/w, (-s*dx+c*dy)/h
			look.W, look.H = cw/w, ch/h
			cropped = true
		case "RKWhiteBalanceOperation":
			byW, byT := a.whiteBalance()
			warmth, tint = warmth+byW, tint+byT
		case "RKExposureOperation":
			// Recovering brings the whole exposure down, and so its lights.
			exposure += 0.25 * (a.input("inputEV") - 0.465*a.input("inputRecoveryEV"))
		case "RKEnhanceOperation":
			vibrance += a.input("inputVibrancy")
			// Less saturated is part way to grey; more, more vivid.
			if s := a.saturation() - 1; s < 0 {
				blackWhite -= 0.9 * s
			} else {
				vibrance += s
			}
			clarity += 2 * a.input("inputDefinition")
			look.Partly = look.Partly || a.tinted()
		case "RKCurvesOperation", "RKLevelsOperation":
			// apertureTones.
		case "RKShadowHighlightOperation":
			shadows += 0.0075 * a.input("inputShadowAmount")
			highlights -= 0.01 * a.input("inputHighlightAmount")
		case "RKChannelMixerOperation":
			mix := [3]float64{a.input("inputRValue") / 100, a.input("inputGValue") / 100, a.input("inputBValue") / 100}
			if a.input("inputType") != 6 || mix == ([3]float64{}) || !(max(math.Abs(mix[0]), math.Abs(mix[1]), math.Abs(mix[2])) <= 2) {
				look.Partly = true
				continue
			}
			look.Mix = mix
		// How much is not measured: the previews are half the picture's
		// size, where neither shows (within 0.1 of 255 from none to 50).
		case "RKSharpenOperation":
			sharpen += 0.8 * a.input("inputIntensity")
		case "RKProSharpenOperation":
			sharpen += 0.4 * a.input("inputSharpness")
		case "RKVignetteOperation":
			// Its gamma kind leaves the lights alone, which Vignette does
			// not: nearest at less.
			strength := 0.6
			if a.input("inputType") == 1 {
				strength = 0.4
			}
			vignette += strength * a.input("inputIntensity") * math.Pow(max(a.input("inputRadius"), 0), 0.75)
			exposure -= 0.04 * a.input("inputIntensity")
		default:
			look.Partly = true
		}
	}
	curves, ok := apertureTones(adjustments)
	look.Curves = curves
	look.Partly = look.Partly || !ok
	if look.Mix != ([3]float64{}) {
		// The colours were gone after it, and the edit draws it first.
		warmth, tint, vibrance, blackWhite = 0, 0, 0, 0
	}
	for v, to := range map[*float64]*int{&exposure: &look.Exposure, &highlights: &look.Highlights, &shadows: &look.Shadows,
		&warmth: &look.Warmth, &tint: &look.Tint, &vibrance: &look.Vibrance, &blackWhite: &look.BlackWhite,
		&clarity: &look.Clarity, &sharpen: &look.Sharpen, &vignette: &look.Vignette} {
		if math.IsNaN(*v) {
			look.Partly = true // a setting that is no number
			continue
		}
		*to = int(math.Round(100 * min(max(*v, -1), 1)))
	}
	if look == (edit.Look{W: 1, H: 1, Aspect: look.Aspect}) {
		return nil
	}
	return &look
}

// whiteBalance is what a white balance is of Warmth and Tint. One by its
// temperature is in mired from 5000 K, a JPEG's own; one that Aperture made
// from a face moves the face's colour, which it kept, towards one skin's,
// and one from a face or a grey is then warmed as asked.
func (a Adjustment) whiteBalance() (warmth, tint float64) {
	const byGrey, byFace = 0, 1
	of := a.input("inputColorType")
	if a.Inputs["inputColorType"] == nil {
		of = -1
	}
	if auto, _ := a.Inputs["inputIsDefaults"].(bool); !auto {
		if k := a.input("inputTemperature"); k > 0 {
			warmth, tint = -0.0085*(1e6/k-190), 0.0145*a.input("inputTint")
		}
	} else if r, g, b, ok := a.colour("inputFaceColor"); ok && of == byFace {
		red, green, blue := math.Log(edit.Linear(r)), math.Log(edit.Linear(g)), math.Log(edit.Linear(b))
		yellow, greenish := red-blue, 2*green-red-blue
		warmth, tint = 0.38-0.65*yellow-0.09*greenish, 0.31-0.16*yellow+0.46*greenish
	}
	for key, by := range map[string]struct{ of, much float64 }{"inputFaceWarmth": {byFace, 0.25}, "inputGrayWarmth": {byGrey, 2.85}} {
		if _, there := a.Inputs[key]; there && of == by.of {
			warmth += by.much * (a.input(key) - 0.5)
		}
	}
	return warmth, tint
}

// colour is the colour a kept for key, as NSColor writes one: false for
// none, or black, which is none.
func (a Adjustment) colour(key string) (r, g, b float64, ok bool) {
	in, _ := a.Inputs[key].(map[string]any)
	text, _ := in["NSRGB"].(string)
	var c [3]float64
	fields := strings.Fields(text)
	if len(fields) < 3 {
		return 0, 0, 0, false
	}
	for i := range c {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil || !(v > 0 && v <= 1) {
			return 0, 0, 0, false
		}
		c[i] = v
	}
	return c[0], c[1], c[2], true
}

// apertureTones are the adjustments that work on each channel alone, in the
// order Aperture draws them, as an edit's curves; not ok when a setting of
// one does not read. Aperture's curves and levels are of light encoded by 1/2.2, their
// points joined by a natural cubic.
func apertureTones(adjustments []Adjustment) (curves edit.Curves, ok bool) {
	ok = true
	on := func(name string) (of []Adjustment) {
		for _, a := range adjustments {
			if a.Name == name && a.On && !a.idle() {
				of = append(of, a)
			}
		}
		return of
	}
	number := func(a Adjustment, key string) float64 {
		v := a.input(key)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			ok = false
			return 0
		}
		return v
	}
	// What is done to each channel alone, and to all of them after it.
	var all func(float64) float64
	var own [3]func(float64) float64
	after := func(was, f func(float64) float64) func(float64) float64 {
		if was == nil {
			return f
		}
		return func(x float64) float64 { return f(was(x)) }
	}
	add := func(f func(float64) float64) { all = after(all, f) }
	points := func(a Adjustment, of func(a Adjustment, channel string) (xs, ys []float64), names [4]string) {
		var fs [4]func(float64) float64
		straight := true
		for i, name := range names {
			xs, ys := of(a, name)
			f, read := spline(xs, ys)
			if !read {
				ok = false
				return
			}
			fs[i] = f
			straight = straight && (i == 0 || slices.Equal(xs, ys))
		}
		if !straight {
			// Each channel's comes before that of all.
			for i, f := range fs[1:] {
				if all != nil {
					own[i] = after(own[i], all)
				}
				own[i] = after(own[i], f)
			}
			all = nil
		}
		add(fs[0])
	}
	for _, a := range on("RKExposureOperation") {
		if k := 0.00135 * number(a, "inputBias"); k != 0 {
			add(func(x float64) float64 { return edit.Encoded(max((edit.Linear(x)-k)/(1-k), 0)) })
		}
		if b := number(a, "inputBrightness"); b != 0 {
			add(func(x float64) float64 { return math.Pow(x, math.Exp2(-1.25*b)) })
		}
	}
	for _, a := range on("RKEnhanceOperation") {
		if c := number(a, "inputContrast"); c != 0 {
			add(func(x float64) float64 { return min(max((x-0.61)*(1+1.24*c)+0.61, 0), 1) })
		}
	}
	for _, a := range on("RKCurvesOperation") {
		points(a, Adjustment.curve, [4]string{"RGB", "red", "green", "blue"})
	}
	for _, a := range on("RKShadowHighlightOperation") {
		if much := number(a, "inputMidtoneContrast") / 41.228; much != 0 {
			// Measured at 41.228, the most in those libraries.
			xs := []float64{0, 34, 82, 130, 178, 226, 255}
			ys := slices.Clone(xs)
			for i, by := range []float64{0, -24, -18, -5, 6, 12, 0} {
				ys[i] = min(max(ys[i]+much*by, 0), 255) / 255
				xs[i] /= 255
			}
			f, _ := natural(xs, ys)
			add(func(x float64) float64 { return min(max(f(x), 0), 1) })
		}
	}
	for _, a := range on("RKLevelsOperation") {
		points(a, Adjustment.levels, [4]string{"RGB", "Red", "Green", "Blue"})
	}
	return edit.CurvesOf([4]func(float64) float64{all, own[0], own[1], own[2]}), ok
}

// curve are the points of a curves' channel, from 0 to 1: past 1 are the
// lights a raw file has and a picture does not.
func (a Adjustment) curve(channel string) (xs, ys []float64) {
	list, _ := a.Inputs[channel+"CurvePoints"].([]any)
	for _, p := range list {
		at, _ := p.(map[string]any)
		point := Adjustment{Inputs: at}
		if x, y := point.input("x"), point.input("y"); at != nil && x <= 1.0001 {
			xs, ys = append(xs, x), append(ys, y)
		}
	}
	return xs, ys
}

// levels are the points of a levels' channel: five values and where each
// goes.
func (a Adjustment) levels(channel string) (xs, ys []float64) {
	for _, at := range []string{"Black", "Shadow", "Mid", "Hilight", "White"} {
		if _, there := a.Inputs["input"+at+"Src"+channel]; !there {
			return nil, nil
		}
		xs = append(xs, a.input("input"+at+"Src"+channel))
		ys = append(ys, a.input("input"+at+"Dst"+channel))
	}
	return xs, ys
}

// spline is the curve Aperture draws through points of light encoded by
// 1/2.2, of sRGB's; false when they are not two or more, each past the one
// before. The first even stretch, and the last, are ends: past them it is
// even too, not swung into.
func spline(xs, ys []float64) (func(float64) float64, bool) {
	xs, ys = slices.Clone(xs), slices.Clone(ys)
	for i := 1; i < len(xs); {
		if xs[i] == xs[i-1] {
			// Two at one place are the later's.
			xs, ys = slices.Delete(xs, i-1, i), slices.Delete(ys, i-1, i)
			continue
		}
		i++
	}
	for len(xs) > 2 && ys[1] == ys[0] {
		xs, ys = xs[1:], ys[1:]
	}
	for n := len(xs); n > 2 && ys[n-1] == ys[n-2]; n-- {
		xs, ys = xs[:n-1], ys[:n-1]
	}
	f, ok := natural(xs, ys)
	if !ok {
		return nil, false
	}
	return func(x float64) float64 {
		return edit.Encoded(math.Pow(min(max(f(math.Pow(edit.Linear(x), 1/2.2)), 0), 1), 2.2))
	}, true
}

// natural is the natural cubic spline through points, even past its ends.
func natural(xs, ys []float64) (func(float64) float64, bool) {
	n := len(xs)
	if n < 2 || len(ys) != n || slices.ContainsFunc(append(slices.Clone(xs), ys...), func(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) }) {
		return nil, false
	}
	for i := 1; i < n; i++ {
		if !(xs[i] > xs[i-1]) {
			return nil, false
		}
	}
	// Its second derivatives, 0 at the ends: a tridiagonal system.
	bend, up := make([]float64, n), make([]float64, n)
	for i := 1; i < n-1; i++ {
		before, after := xs[i]-xs[i-1], xs[i+1]-xs[i]
		p := 2*(before+after) - before*up[i-1]
		up[i] = after / p
		bend[i] = (6*((ys[i+1]-ys[i])/after-(ys[i]-ys[i-1])/before) - before*bend[i-1]) / p
	}
	for i := n - 2; i > 0; i-- {
		bend[i] -= up[i] * bend[i+1]
	}
	return func(x float64) float64 {
		x = min(max(x, xs[0]), xs[n-1])
		k := 0
		for k < n-2 && x > xs[k+1] {
			k++
		}
		h := xs[k+1] - xs[k]
		a, b := (xs[k+1]-x)/h, (x-xs[k])/h
		return a*ys[k] + b*ys[k+1] + ((a*a*a-a)*bend[k]+(b*b*b-b)*bend[k+1])*h*h/6
	}, true
}

// idle is whether a changes nothing, as Aperture leaves an adjustment that
// was opened and not moved.
func (a Adjustment) idle() bool {
	// All 0, but for what rounding leaves.
	zero := func(keys ...string) bool {
		return !slices.ContainsFunc(keys, func(k string) bool { return !(math.Abs(a.input(k)) < 1e-6) })
	}
	// Every number whose name ends in one of ends.
	zeros := func(ends ...string) bool {
		for key := range a.Inputs {
			if slices.ContainsFunc(ends, func(end string) bool { return strings.HasSuffix(key, end) }) && !zero(key) {
				return false
			}
		}
		return len(a.Inputs) > 0
	}
	same := func(of func(Adjustment, string) (xs, ys []float64), channels ...string) bool {
		return !slices.ContainsFunc(channels, func(c string) bool {
			xs, ys := of(a, c)
			return len(xs) < 2 || xs[0] > 0 || xs[len(xs)-1] < 1 || !slices.EqualFunc(xs, ys, func(x, y float64) bool { return math.Abs(x-y) < 1e-6 })
		})
	}
	none := func(key string) bool {
		list, is := a.Inputs[key].([]any)
		return is && len(list) == 0
	}
	switch a.Name {
	case "RKStraightenCropOperation":
		return zero("inputRotation")
	case "RKExposureOperation":
		return zero("inputEV", "inputRecoveryEV", "inputBrightness", "inputBias")
	case "RKEnhanceOperation":
		return math.Abs(a.saturation()-1) < 1e-6 && zero("inputContrast", "inputDefinition", "inputVibrancy") && !a.tinted()
	case "RKCurvesOperation":
		return same(Adjustment.curve, "RGB", "red", "green", "blue")
	case "RKLevelsOperation":
		return same(Adjustment.levels, "RGB", "Red", "Green", "Blue")
	case "RKShadowHighlightOperation":
		return zero("inputShadowAmount", "inputHighlightAmount", "inputMidtoneContrast")
	case "RKSharpenOperation", "RKVignetteOperation":
		return zero("inputIntensity")
	case "RKColorOperation":
		return zeros("Saturation", "Luminance", "HueShift")
	case "DGiPhotoEffectsOperation":
		return zeros("Intensity", "Type")
	case "DGChromaticAberrationOperation":
		return zeros("")
	case "RKRetouchOperation":
		return none("inputStrokes")
	case "RKDustRemovalOperation", "RKRedEyeOperation":
		return none("inputSpots")
	}
	return false
}

// saturation is an enhance's: 1 leaves it, and is what it has when it says
// none.
func (a Adjustment) saturation() float64 {
	if _, there := a.Inputs["inputSaturation"]; !there {
		return 1
	}
	return a.input("inputSaturation")
}

// tinted is whether an enhance moves its tint wheels, which no edit has.
func (a Adjustment) tinted() bool {
	for key := range a.Inputs {
		if strings.HasSuffix(key, "Offset") && !(math.Abs(a.input(key)) < 1e-6) {
			return true
		}
	}
	return false
}
