// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package edit

import (
	"encoding/json"
	"errors"
	"math"
)

// Framed is the edit data, its JSON ("" or null for none), with a crop that
// keeps the frame r (x0, y0, x1, y1 in shares of the picture upright) of a
// photo the computer turned quarters anticlockwise; and the crop written and
// the one it replaced, "" for none. ok is false, and data is left as it is,
// when its own crop frames, tilts or mirrors the photo already, or it is
// not read here.
func Framed(data string, r [4]float64, quarters int) (out, crop, before string, ok bool) {
	fields := map[string]json.RawMessage{"adjust": json.RawMessage("{}"), "tools": json.RawMessage("2")}
	turns := turnsOf(quarters) // the frame keeps the photo as it is shown
	if data != "" && data != "null" {
		if _, err := Parse([]byte(data)); err != nil || json.Unmarshal([]byte(data), &fields) != nil {
			return data, "", "", false
		}
		if raw, there := fields["crop"]; there {
			c, err := parseCrop(raw)
			if err != nil || c.angle != 0 || c.flip || c.w < 0.999 || c.h < 0.999 {
				return data, "", "", false
			}
			turns, before = c.turns, string(raw)
		}
	}
	// A turn the computer gave is the edit's once it has one: what is put
	// back keeps it, or the photo is shown sideways.
	if before == "" && turns != 0 {
		whole, err := cropOf(turns, 0, 0, 1, 1)
		if err != nil {
			return data, "", "", false
		}
		before = string(whole)
	}
	// The frame as of the photo upright, then turned with it, clockwise.
	x, y, w, h := (r[0]+r[2])/2-0.5, (r[1]+r[3])/2-0.5, r[2]-r[0], r[3]-r[1]
	for range turns {
		x, y, w, h = -y, x, h, w
	}
	frame, err := cropOf(turns, x, y, w, h)
	if err != nil {
		return data, "", "", false
	}
	fields["crop"] = frame
	whole, err := json.Marshal(fields)
	if err != nil {
		return data, "", "", false
	}
	return string(whole), string(frame), before, true
}

// cropOf is the JSON of a crop that turns, and keeps the frame of centre x, y
// (from the middle) and size w, h, in shares.
func cropOf(turns int, x, y, w, h float64) ([]byte, error) {
	f32 := func(v float64) float64 { return float64(float32(v)) }
	return json.Marshal(map[string]any{"turns": turns, "flip": false, "angle": 0,
		"x": f32(x), "y": f32(y), "w": f32(w), "h": f32(h), "shape": "Free"})
}

// Unframed is the edit data with the crop added by Framed put back to
// before, while it is still the one added: one the person changed since is
// theirs. An edit that is then nothing, or only the turn of a photo the
// computer turned quarters, is null.
func Unframed(data, added, before string, quarters int) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(data), &fields) != nil || fields == nil {
		return data
	}
	now, err := parseCrop(fields["crop"])
	if was, err2 := parseCrop(json.RawMessage(added)); err != nil || err2 != nil || now != was {
		return data
	}
	delete(fields, "crop")
	if before != "" {
		fields["crop"] = json.RawMessage(before)
	}
	out, err := json.Marshal(fields)
	if err != nil {
		return data
	}
	if Removes(out) {
		return "null"
	}
	// Only the computer's turn left: the photo is that turn with no edit.
	if c, err := parseCrop(fields["crop"]); err == nil && c == (crop{turns: turnsOf(quarters), w: 1, h: 1}) {
		delete(fields, "crop")
		if rest, err := json.Marshal(fields); err == nil && Removes(rest) {
			return "null"
		}
	}
	return string(out)
}

// turnsOf are the crop's clockwise turns that show a photo as the computer
// turned it, quarters anticlockwise.
func turnsOf(quarters int) int { return ((-quarters)%4 + 4) % 4 }

// Look is how another app showed a file's picture, as far as an edit draws
// it: the part kept, its centre from the middle and its size in shares of
// the picture, tilted Angle half degrees clockwise about that centre; its
// tools, as an edit's; its curves; and in black and white when Mix, the
// shares of R, G and B in its light, is not zero. Aspect is the picture's
// width over its height, which a tilt needs.
type Look struct {
	X          float64    `json:"x"`
	Y          float64    `json:"y"`
	W          float64    `json:"w"`
	H          float64    `json:"h"`
	Aspect     float64    `json:"aspect,omitempty"`
	Angle      int        `json:"angle,omitempty"`
	Exposure   int        `json:"exposure,omitempty"`
	Highlights int        `json:"highlights,omitempty"`
	Shadows    int        `json:"shadows,omitempty"`
	Warmth     int        `json:"warmth,omitempty"`
	Tint       int        `json:"tint,omitempty"`
	Vibrance   int        `json:"vibrance,omitempty"`
	BlackWhite int        `json:"blackWhite,omitempty"`
	Clarity    int        `json:"clarity,omitempty"`
	Sharpen    int        `json:"sharpen,omitempty"`
	Vignette   int        `json:"vignette,omitempty"`
	Curves     Curves     `json:"curves,omitzero"`
	Mix        [3]float64 `json:"mix,omitzero"`
	// Partly: the app did more to the picture than the rest of l says.
	Partly bool `json:"partly,omitempty"`
}

// adjust are l's tools, as an edit has them.
func (l Look) adjust() [toolCount]int {
	return [toolCount]int{exposure: l.Exposure, highlights: l.Highlights, shadows: l.Shadows, warmth: l.Warmth, tint: l.Tint,
		vibrance: l.Vibrance, blackWhite: l.BlackWhite, clarity: l.Clarity, sharpen: l.Sharpen, vignette: l.Vignette}
}

// Framed is l's frame and tilt alone.
func (l Look) Framed() Look {
	return Look{X: l.X, Y: l.Y, W: l.W, H: l.H, Aspect: l.Aspect, Angle: l.Angle}
}

// Tuned is whether l has more to draw than its frame.
func (l Look) Tuned() bool {
	framed := l.Framed()
	framed.Partly = l.Partly
	return l != framed
}

// Whole is the picture as it is.
var Whole = Look{W: 1, H: 1}

// Turned is l of the picture turned quarters clockwise: its frame turns
// with it, its tilt and tones stay.
func (l Look) Turned(quarters int) Look {
	for range quarters & 3 {
		l.X, l.Y, l.W, l.H, l.Aspect = -l.Y, l.X, l.H, l.W, 1/l.Aspect
	}
	return l
}

// Onto is the edit data, made on a picture that was the look l of a file
// turned quarters anticlockwise, as an edit of that file: what a person
// did to a preview another app drew, given to its original, or "{}" for
// none, the app's look itself. Its crop is of the picture shown, so it
// keeps its place inside the look's frame and tilts with it; the frame
// turns with the file, mirrored first when the crop mirrors. The tools add
// up, as an exposure's stops do, and its curves are drawn after the look's.
func Onto(data string, l Look, quarters int) (string, error) {
	var fields map[string]json.RawMessage
	if data == "{}" {
		fields = map[string]json.RawMessage{"adjust": json.RawMessage("{}"), "tools": json.RawMessage("2")}
	} else if _, err := Parse([]byte(data)); err != nil {
		return "", err
	} else if err := json.Unmarshal([]byte(data), &fields); err != nil || fields == nil {
		return "", errors.New("edit: no edit to move")
	}
	if l.Angle != 0 && !(l.Aspect > 0) {
		return "", errors.New("edit: a tilt with no aspect")
	}
	c := crop{w: 1, h: 1}
	shape := json.RawMessage(`"Free"`)
	if raw, there := fields["crop"]; there {
		var err error
		if c, err = parseCrop(raw); err != nil {
			return "", err
		}
		if c == (crop{}) {
			c = crop{w: 1, h: 1}
		}
		var f map[string]json.RawMessage
		if json.Unmarshal(raw, &f) == nil && f["shape"] != nil {
			shape = f["shape"]
		}
	}
	// The file mirrored, then turned: its turn and its tilt go the other way.
	turns := (c.turns + turnsOf(quarters)) & 3
	if c.flip {
		turns = (c.turns - turnsOf(quarters)) & 3
		l.X, l.Angle = -l.X, -l.Angle
	}
	l = l.Turned(turns)
	x, y, w, h, aspect, angle := l.X, l.Y, l.W, l.H, l.Aspect, l.Angle
	// The crop's centre, measured along the tilted frame, on the picture.
	dx, dy := float64(c.x)*w, float64(c.y)*h
	if angle != 0 {
		sin, cos := math.Sincos(math.Pi / 360 * float64(angle))
		dx *= aspect
		dx, dy = (cos*dx+sin*dy)/aspect, -sin*dx+cos*dy
	}
	if angle += c.angle; angle < -90 || angle > 90 {
		return "", errors.New("edit: tilted past the most a crop tilts")
	}
	frame := map[string]any{"turns": turns, "flip": c.flip, "angle": angle, "shape": shape,
		"x": float64(float32(x + dx)), "y": float64(float32(y + dy)),
		"w": float64(float32(w * float64(c.w))), "h": float64(float32(h * float64(c.h)))}
	var err error
	if fields["crop"], err = json.Marshal(frame); err != nil {
		return "", err
	}
	if tools := l.adjust(); tools != [toolCount]int{} || l.Mix != ([3]float64{}) {
		adjust := map[string]json.RawMessage{}
		if err := json.Unmarshal(fields["adjust"], &adjust); err != nil {
			return "", err
		}
		for tool, its := range tools {
			if its == 0 {
				continue
			}
			name := toolNames[tool]
			v, _ := integer(adjust[name])
			if adjust[name], err = json.Marshal(min(max(v+its, lowest(tool)), 100)); err != nil {
				return "", err
			}
		}
		// The picture was grey already: the edit's own BlackWhite on it
		// did nothing, and its mix is the look's.
		if l.Mix != ([3]float64{}) {
			adjust["BlackWhite"] = json.RawMessage("100")
			mix := [3]float64{}
			for i, v := range l.Mix {
				mix[i] = float64(float32(v))
			}
			if fields["mix"], err = json.Marshal(mix); err != nil {
				return "", err
			}
		}
		if fields["adjust"], err = json.Marshal(adjust); err != nil {
			return "", err
		}
	}
	if l.Curves != (Curves{}) {
		var own Curves
		if raw, there := fields["curves"]; there {
			if own, err = parseCurves(raw); err != nil {
				return "", err
			}
		}
		if fields["curves"], err = json.Marshal(l.Curves.then(own)); err != nil {
			return "", err
		}
	}
	out, err := json.Marshal(fields)
	return string(out), err
}
