// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package edit

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// The curves of an edit, by their names in its JSON: the one of the three
// channels, then each channel's own, drawn after it.
var curveNames = [4]string{"all", "red", "green", "blue"}

// MaxCurvePoints is the most points a curve has.
const MaxCurvePoints = 16

// points are a curve's, n of them, in and out from 0 to 255, in ever
// farther to the right; none is the straight line, which changes nothing.
type points struct {
	n  int
	at [MaxCurvePoints][2]uint8
}

// parseCurves reads the field curves. A straight one is none.
func parseCurves(raw json.RawMessage) (curves [4]points, err error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return curves, errors.New("edit: curves is not an object")
	}
	for i, name := range curveNames {
		raw, there := fields[name]
		if !there {
			continue
		}
		var list [][]int
		if err := json.Unmarshal(raw, &list); err != nil {
			return curves, fmt.Errorf("edit: the points of curve %s are not pairs of integers", name)
		}
		if curves[i], err = newPoints(list); err != nil {
			return curves, fmt.Errorf("edit: curve %s: %w", name, err)
		}
	}
	return curves, nil
}

func newPoints(list [][]int) (points, error) {
	if len(list) < 2 || len(list) > MaxCurvePoints {
		return points{}, fmt.Errorf("not 2 to %d points", MaxCurvePoints)
	}
	p := points{n: len(list)}
	straight := true
	for i, at := range list {
		if len(at) != 2 || min(at[0], at[1]) < 0 || max(at[0], at[1]) > 255 {
			return points{}, errors.New("a point is not two integers from 0 to 255")
		}
		if i > 0 && at[0] <= list[i-1][0] {
			return points{}, errors.New("a point is not to the right of the one before")
		}
		p.at[i] = [2]uint8{uint8(at[0]), uint8(at[1])}
		straight = straight && at[0] == at[1]
	}
	if straight && list[0][0] == 0 && list[p.n-1][0] == 255 {
		return points{}, nil
	}
	return p, nil
}

// curveTable is a curve at every 1/255, 0 to 1.
type curveTable [256]float64

// table is the curve through p: a cubic between each two points, its slope
// at each held to those either side so that it never goes past them
// (Steffen, Astronomy and Astrophysics 239, 1990), and even outside the
// ends (edit.md, "Curves").
func (p points) table() *curveTable {
	t := new(curveTable)
	if p.n == 0 {
		for i := range t {
			t[i] = float64(i) / 255
		}
		return t
	}
	x := func(i int) float64 { return float64(p.at[i][0]) }
	y := func(i int) float64 { return float64(p.at[i][1]) }
	last := p.n - 1
	var rise, slope [MaxCurvePoints]float64
	for i := range last {
		rise[i] = (y(i+1) - y(i)) / (x(i+1) - x(i))
	}
	for i := 1; i < last; i++ {
		a, b := x(i)-x(i-1), x(i+1)-x(i)
		if rise[i-1]*rise[i] > 0 {
			mean := (rise[i-1]*b + rise[i]*a) / (a + b)
			slope[i] = math.Copysign(min(2*math.Abs(rise[i-1]), 2*math.Abs(rise[i]), math.Abs(mean)), mean)
		}
	}
	slope[0], slope[last] = rise[0], rise[0]
	if last > 1 {
		slope[0], slope[last] = (3*rise[0]-slope[1])/2, (3*rise[last-1]-slope[last-1])/2
	}
	k := 0
	for i := range t {
		at := min(max(float64(i), x(0)), x(last))
		for k < last-1 && at > x(k+1) {
			k++
		}
		h := x(k+1) - x(k)
		u := (at - x(k)) / h
		v := 1 - u
		t[i] = (v*v*(1+2*u)*y(k) + u*u*(3-2*u)*y(k+1) + h*u*v*(v*slope[k]-u*slope[k+1])) / 255
	}
	return t
}

// at reads the curve at e, 0 to 1, straight from one entry to the next.
func (t *curveTable) at(e float64) float64 {
	e = min(max(e, 0), 1) * 255
	i := min(int(e), 254)
	return t[i] + (t[i+1]-t[i])*(e-float64(i))
}
