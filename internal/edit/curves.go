// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package edit

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
)

// Curves are those of an edit: the one of the three channels, then each
// channel's own, which is drawn before it. Two that draw the same are equal with ==,
// and the zero ones are straight, which change nothing.
type Curves [4]points

// curveNames are their names in an edit's JSON.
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
func parseCurves(raw json.RawMessage) (curves Curves, err error) {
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

// MarshalJSON writes the curves as an edit has them, the straight ones left
// out.
func (c Curves) MarshalJSON() ([]byte, error) {
	fields := map[string][][2]int{}
	for i, p := range c {
		for _, at := range p.at[:p.n] {
			fields[curveNames[i]] = append(fields[curveNames[i]], [2]int{int(at[0]), int(at[1])})
		}
	}
	return json.Marshal(fields)
}

func (c *Curves) UnmarshalJSON(data []byte) (err error) {
	*c, err = parseCurves(data)
	return err
}

// CurvesOf are the curves that draw what fs do of light, 0 to 1: of all the
// channels, then of red, green and blue; nil is straight.
func CurvesOf(fs [4]func(x float64) float64) (c Curves) {
	for i, f := range fs {
		if f != nil {
			c[i] = through(f)
		}
	}
	return c
}

// then is c, and what next draws after it.
func (c Curves) then(next Curves) Curves {
	switch {
	case c == (Curves{}):
		return next
	case next == (Curves{}):
		return c
	}
	in := func(ps ...points) func(float64) float64 {
		var tables []*curveTable
		for _, p := range ps {
			tables = append(tables, p.table())
		}
		return func(x float64) float64 {
			for _, t := range tables {
				x = t.at(x)
			}
			return x
		}
	}
	var fs [4]func(float64) float64
	if next[1] == (points{}) && next[2] == (points{}) && next[3] == (points{}) {
		// Nothing between the two of all the channels.
		c[0] = through(in(c[0], next[0]))
		return c
	}
	for i := 1; i < 4; i++ {
		fs[i] = in(c[i], c[0], next[i], next[0])
	}
	return CurvesOf(fs)
}

// through are the points of a curve that draws what f does, within 1 of 255
// or as near as MaxCurvePoints go: its ends, where f stops being even, and
// then a point where it is farthest, until it is near everywhere.
func through(f func(x float64) float64) points {
	var want [256]float64
	for i := range want {
		want[i] = 255 * min(max(f(float64(i)/255), 0), 1)
	}
	first, last := 0, 255
	for first < 254 && math.Abs(want[first+1]-want[0]) < 0.25 {
		first++
	}
	for last > first+1 && math.Abs(want[last-1]-want[255]) < 0.25 {
		last--
	}
	in := []int{first, last}
	for {
		list := make([][]int, len(in))
		for i, x := range in {
			list[i] = []int{x, round(want[x])}
		}
		p, err := newPoints(list)
		if err != nil {
			panic(err) // in rises, and want is held to 0 to 255
		}
		table, far, off := p.table(), -1, 1.0
		for i, w := range want {
			if d := math.Abs(255*table[i] - w); d > off && !slices.Contains(in, i) {
				far, off = i, d
			}
		}
		if far < 0 || len(in) == MaxCurvePoints {
			return p
		}
		in = append(in, far)
		slices.Sort(in)
	}
}
