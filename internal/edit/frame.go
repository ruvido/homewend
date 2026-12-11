// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package edit

import (
	"encoding/json"
	"errors"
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

// Onto is the edit data, made on a picture that was the frame r (x0, y0, x1,
// y1 in shares of the file's picture) of a file turned quarters
// anticlockwise, as an edit of that file: what a person did to a preview
// another app drew, given to its original. Its crop is of the picture
// shown, so it keeps its place inside the frame; the frame turns with the
// file, mirrored first when the crop mirrors. An edit with no crop takes
// one that shows the frame as the preview was. A tilt keeps its angle.
func Onto(data string, r [4]float64, quarters int) (string, error) {
	if _, err := Parse([]byte(data)); err != nil {
		return "", err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &fields); err != nil || fields == nil {
		return "", errors.New("edit: no edit to move")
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
	// The file mirrored, then turned: its turn goes the other way.
	turns := (c.turns + turnsOf(quarters)) & 3
	if c.flip {
		turns = (c.turns - turnsOf(quarters)) & 3
		r[0], r[2] = 1-r[2], 1-r[0]
	}
	x, y, w, h := (r[0]+r[2])/2-0.5, (r[1]+r[3])/2-0.5, r[2]-r[0], r[3]-r[1]
	for range turns {
		x, y, w, h = -y, x, h, w
	}
	frame := map[string]any{"turns": turns, "flip": c.flip, "angle": c.angle, "shape": shape,
		"x": float64(float32(x + float64(c.x)*w)), "y": float64(float32(y + float64(c.y)*h)),
		"w": float64(float32(w * float64(c.w))), "h": float64(float32(h * float64(c.h)))}
	var err error
	if fields["crop"], err = json.Marshal(frame); err != nil {
		return "", err
	}
	out, err := json.Marshal(fields)
	return string(out), err
}
