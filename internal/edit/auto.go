// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package edit

import (
	"image"
	"math"
)

// Auto is the light tools for a photo, as the phone's Auto sets them, from
// how many of its px are of each light (Lightness): its middle brought towards
// the middle, its ends to black and white, a flat one given contrast, deep
// shadows and burnt lights softened. A night stays one, snow stays white.
// Each of the six light tools is there, 0 where it is not worth setting: what
// Auto gives takes their place, whatever they were.
func Auto(light [256]int) map[string]int {
	all := 0
	for _, n := range light {
		all += n
	}
	out := map[string]int{"Exposure": 0, "Contrast": 0, "Highlights": 0, "Shadows": 0, "Whites": 0, "Blacks": 0}
	if all == 0 {
		return out
	}
	// at is the light that share of the px are under.
	at := func(share float64) float64 {
		left := int(float64(all) * share)
		for i, n := range light {
			if left -= n; left < 0 {
				return float64(i) / 255
			}
		}
		return 1
	}
	low, high, middle := at(0.005), at(0.995), at(0.5)
	// One flat colour says nothing of its light.
	if high-low < 0.02 {
		return out
	}
	night := middle < 0.15 && at(0.98) > 0.6
	stops := 0.0
	if math.Abs(middle-0.45) > 0.12 {
		// Half the way, and not past where its lights would burn.
		wanted := math.Log2(Linear(0.45)/Linear(max(middle, 0.02))) * 0.5
		room := max(math.Log2(Linear(1.1)/Linear(max(at(0.95), 0.05))), 0)
		most := 1.5
		if night {
			most = 0.6
		}
		stops = min(min(max(wanted, -0.8), most), room)
	}
	stopsTool := round(stops / 4 * 100)
	// What a light becomes under the tools so far, as the green channel shows it.
	under := func(tools ...int) func(x float64) float64 {
		var v [toolCount]float64
		v[exposure], v[blacks], v[whites] = float64(tools[0])/100, float64(tools[1])/100, float64(tools[2])/100
		t := newTones(v)
		return func(x float64) float64 { return t.curve(t.exposed(1, int(math.Floor(x*255+0.5)))) }
	}
	exposed := under(stopsTool, 0, 0)
	black, white := 0.0, 0.0
	if !night {
		black = min(max((exposed(low)-0.02)*0.8, 0), 0.1)
		white = min(max((0.98-exposed(high))*0.8, 0), 0.1)
	}
	blackTool, whiteTool := round(-black/0.2*100), round(white/0.2*100)
	then := under(stopsTool, blackTool, whiteTool)
	spread := then(at(0.9)) - then(at(0.1))
	dark, burnt := 0, 0
	for i, n := range light {
		if x := then(float64(i) / 255); x < 0.15 {
			dark += n
		} else if x > 0.92 {
			burnt += n
		}
	}
	darkShare, burntShare := float64(dark)/float64(all), float64(burnt)/float64(all)
	contrast, highlights := min(max((0.45-spread)*90, 0), 35), -min(max((burntShare-0.06)*200, 0), 45)
	shadows := min(max((darkShare-0.2)*80, 0), 40)
	if night {
		contrast, shadows = 0, shadows*0.3
	}
	// A light photo's lights are meant.
	if middle > 0.75 {
		highlights = 0
	}
	for name, v := range map[string]float64{"Exposure": float64(stopsTool), "Contrast": contrast, "Highlights": highlights,
		"Shadows": shadows, "Whites": float64(whiteTool), "Blacks": float64(blackTool)} {
		// Less than 4 is not worth setting.
		if v := min(max(round(v), -100), 100); v >= 4 || v <= -4 {
			out[name] = v
		}
	}
	return out
}

// round is half up, as the phone's.
func round(x float64) int { return int(math.Floor(x + 0.5)) }

// Lightness counts the px of what e keeps of img, upright and in sRGB, by
// their light, on a grid of 256 by 256: what Auto reads.
func Lightness(img image.Image, e Edit) [256]int {
	src := pixels(img)
	var out [256]int
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if w == 0 || h == 0 {
		return out
	}
	f := newFrame(e.crop, w, h)
	const grid = 256
	for j := range grid {
		for i := range grid {
			x, y := f.back((float64(i)+0.5)/grid*float64(f.w), (float64(j)+0.5)/grid*float64(f.h))
			px := min(max(int(x), 0), w-1)
			py := min(max(int(y), 0), h-1)
			p := src.Pix[py*src.Stride+4*px:][:3:3]
			out[min(max(round(float64(Light(float32(p[0]), float32(p[1]), float32(p[2])))), 0), 255)]++
		}
	}
	return out
}
