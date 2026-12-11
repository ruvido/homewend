// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/gen2brain/jpegn"

	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/progress"
)

// A name and a size or a date say which original an app's preview is of;
// before one takes the other's place, or keeps it out, their pictures are
// compared too: a camera's counter repeats, and another photo of the same
// name, size or second must never replace one. Each is seen small, as a
// grey grid, and the two grids correlated: a tone, a black and white or a
// recompression leaves them alike, another photo does not.
//
// Cheap by design: only pairs a name already matched are compared; an
// original is seen by the small JPEG its camera wrote in it, never decoded
// whole; a preview by Aperture's thumbnail of it, or decoded small.

// glanceSide is the side of the grey grid a picture is seen as.
const glanceSide = 16

// glanceNear is the least correlation of two glances of one photo.
// Measured 11/12 on two Aperture libraries' 9,675 name matches: 8,878 pass,
// the rest crops and black and whites the app drew (they come in beside
// their original, nothing replaced); 9,359 previews against another
// match's original, none above 0.84.
const glanceNear = 0.9

// glance is a picture seen as a grey grid, row by row, its mean taken
// away and its length made one: alike is then their product.
type glance [glanceSide * glanceSide]float32

// sight is a picture to glance at: an app's preview, or an original as
// the app framed it (look; all of it with none).
type sight struct {
	path     string
	original bool
	look     edit.Look
}

// sightOf is the sight of the original at path, framed by look.
func sightOf(path string, look *edit.Look) sight {
	s := sight{path: path, original: true}
	if look != nil {
		s.look = *look
	}
	return s
}

// glances are sights seen; one whose picture is not read is not there.
type glances map[sight]glance

// glance sees the sights of want, on every core at once, and keeps them in
// h: a look again does not see them twice. emit hears each seen, N of Of,
// counted on from seenBefore, the pictures the look saw before, which grows
// by those seen here: one count for the whole look.
func (h Hashes) glance(ctx context.Context, want []sight, seenBefore *int, emit progress.Func) glances {
	seen := glances{}
	todo := map[sight]bool{}
	for _, s := range want {
		if g, ok, kept := h.glanced(s); kept {
			if ok {
				seen[s] = g
			}
		} else {
			todo[s] = true
		}
	}
	type result struct {
		s  sight
		g  glance
		ok bool
	}
	next, results := make(chan sight), make(chan result)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for s := range next {
				r := result{s: s}
				if s.original {
					r.g, r.ok = originalGlance(s.path, s.look)
				} else {
					r.g, r.ok = previewGlance(s.path)
				}
				results <- r
			}
		})
	}
	go func() {
		defer close(next)
		for s := range todo {
			if ctx.Err() != nil {
				return
			}
			next <- s
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()
	from, n := *seenBefore, 0
	*seenBefore += len(todo)
	for r := range results {
		if r.ok {
			seen[r.s] = r.g
		}
		h.keepGlance(r.s, r.g, r.ok)
		n++
		emit.Emit(progress.Event{Stage: progress.Compare, N: from + n, Of: from + len(todo)})
	}
	return seen
}

// keptGlance is a glance kept in Hashes, and whether its picture was read.
type keptGlance struct {
	g  glance
	ok bool
}

// glanced is the glance h kept of s, and whether its picture was read;
// kept: h has one, of the file as it is and of s's look.
func (h Hashes) glanced(s sight) (g glance, ok, kept bool) {
	k, there := h[s.path]
	if !there {
		return glance{}, false, false
	}
	seen, there := k.glances[s.look]
	if !there {
		return glance{}, false, false
	}
	if info, err := os.Stat(s.path); err != nil || info.Size() != k.size || !info.ModTime().Equal(k.mod) {
		return glance{}, false, false
	}
	return seen.g, seen.ok, true
}

// keepGlance keeps in h the glance of s: a look again sees no picture
// twice, a cropped original's either.
func (h Hashes) keepGlance(s sight, g glance, ok bool) {
	if h == nil {
		return
	}
	info, err := os.Stat(s.path)
	if err != nil {
		return
	}
	k, there := h[s.path]
	if !there || info.Size() != k.size || !info.ModTime().Equal(k.mod) {
		k = readHash{size: info.Size(), mod: info.ModTime()}
	}
	if k.glances == nil {
		k.glances = map[edit.Look]keptGlance{}
	}
	k.glances[s.look] = keptGlance{g, ok}
	h[s.path] = k
}

// same is whether the preview's picture is of the photo the original is:
// the two seen, alike within glanceNear, the original turned any quarter,
// as the app may have shown it. Two that are not alike are kept apart. An
// original with no small picture to see (a video, a PNG, a TIFF) is its
// preview's only when it is of the very size the app kept: sized; its
// name and second alone are no proof.
func (seen glances) same(preview, original sight, sized bool) bool {
	p, ok := seen[preview]
	o, ok2 := seen[original]
	if !ok || !ok2 {
		return sized
	}
	for range 4 {
		if p.alike(o) >= glanceNear {
			return true
		}
		o = o.turned()
	}
	return false
}

// previewGlance is the glance of an app's preview: of the thumbnail
// Aperture drew of it beside it, thumb_<name>, a tenth of its bytes, when
// that is read; else of the preview.
func previewGlance(path string) (glance, bool) {
	if g, ok := jpegGlance(filepath.Join(filepath.Dir(path), "thumb_"+filepath.Base(path))); ok {
		return g, true
	}
	return jpegGlance(path)
}

// jpegGlance is the glance of the JPEG at path, decoded as small as leaves
// a few pixels to each cell.
func jpegGlance(path string) (glance, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return glance{}, false
	}
	size, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return glance{}, false
	}
	scale := 1
	for scale < 8 && min(size.Width, size.Height)/(scale*2) >= 4*glanceSide {
		scale *= 2
	}
	img, err := jpegn.Decode(bytes.NewReader(data), &jpegn.Options{ScaleDenom: scale})
	if err != nil {
		return glance{}, false
	}
	return glanceOf(img, image.Rectangle{}), true
}

// originalGlance is the glance of an original, from the small JPEG its
// camera wrote in it, its bars cut, and drawn as look frames and tilts it:
// not ok for one with none; the zero look is all of it.
func originalGlance(path string, look edit.Look) (glance, bool) {
	// FlashPix's, a Fuji's, read only when the EXIF has none.
	data := exifThumbnail(path)
	if data == nil {
		data = flashPixThumbnail(path)
	}
	img, err := jpegn.Decode(bytes.NewReader(data))
	if data == nil || err != nil {
		return glance{}, false
	}
	// A camera's is 4:3: its picture between black bars, of whatever shape.
	b := picturedIn(img)
	if b.Dx() < glanceSide || b.Dy() < glanceSide {
		return glance{}, false
	}
	if look == (edit.Look{}) {
		return glanceOf(img, b), true
	}
	framed, err := edit.Onto("{}", look, 0)
	if err != nil {
		return glance{}, false
	}
	e, err := edit.Parse([]byte(framed))
	if err != nil {
		return glance{}, false
	}
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return glance{}, false
	}
	drawn := edit.Draw(sub.SubImage(b), e)
	if drawn.Rect.Dx() < glanceSide || drawn.Rect.Dy() < glanceSide {
		return glance{}, false
	}
	return glanceOf(drawn, image.Rectangle{}), true
}

// glanceOf is the glance of img within r, all of it when r is empty: each
// cell its pixels' mean luma.
func glanceOf(img image.Image, r image.Rectangle) glance {
	if r.Empty() {
		r = img.Bounds()
	}
	var g glance
	w, h := r.Dx(), r.Dy()
	if w < glanceSide || h < glanceSide {
		return g
	}
	var sum [len(g)]float64
	var n [len(g)]int
	for y := range h {
		row := y * glanceSide / h * glanceSide
		for x := range w {
			i := row + x*glanceSide/w
			sum[i] += lumaAt(img, r.Min.X+x, r.Min.Y+y)
			n[i]++
		}
	}
	mean := 0.0
	for i := range sum {
		sum[i] /= float64(n[i])
		mean += sum[i]
	}
	mean /= float64(len(sum))
	length := 0.0
	for i := range sum {
		sum[i] -= mean
		length += sum[i] * sum[i]
	}
	if length = math.Sqrt(length); length > 0 {
		for i := range sum {
			g[i] = float32(sum[i] / length)
		}
	}
	return g
}

// lumaAt is the luma of img at x, y: read from the plane a JPEG decodes to.
func lumaAt(img image.Image, x, y int) float64 {
	switch m := img.(type) {
	case *image.YCbCr:
		return float64(m.Y[m.YOffset(x, y)])
	case *image.Gray:
		return float64(m.Pix[m.PixOffset(x, y)])
	case *image.NRGBA:
		p := m.Pix[m.PixOffset(x, y):][:3:3]
		return float64(color.GrayModel.Convert(color.NRGBA{p[0], p[1], p[2], 255}).(color.Gray).Y)
	}
	return float64(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y)
}

// turned is g turned a quarter anticlockwise.
func (g glance) turned() glance {
	var t glance
	for y := range glanceSide {
		for x := range glanceSide {
			t[(glanceSide-1-x)*glanceSide+y] = g[y*glanceSide+x]
		}
	}
	return t
}

// alike is the correlation of g and o, 1 for one picture.
func (g glance) alike(o glance) float64 {
	s := 0.0
	for i := range g {
		s += float64(g[i]) * float64(o[i])
	}
	return s
}

// picturedIn is the part of img inside the black bars around it, if any:
// as many rows, or columns, all black on each side, within a pixel. A
// photo's own dark edge is on one side only, and stays.
func picturedIn(img image.Image) image.Rectangle {
	b := img.Bounds()
	black := func(x0, y0, x1, y1 int) bool {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if lumaAt(img, x, y) > barBlack {
					return false
				}
			}
		}
		return true
	}
	// How many lines from an edge are black: line(i) is the i-th.
	bar := func(n int, line func(i int) bool) int {
		i := 0
		for i < n/2 && line(i) {
			i++
		}
		return i
	}
	top := bar(b.Dy(), func(i int) bool { return black(b.Min.X, b.Min.Y+i, b.Max.X, b.Min.Y+i+1) })
	bottom := bar(b.Dy(), func(i int) bool { return black(b.Min.X, b.Max.Y-1-i, b.Max.X, b.Max.Y-i) })
	if top > 0 && bottom > 0 && max(top-bottom, bottom-top) <= 1 {
		// A pixel either side of a bar's edge is of both.
		b.Min.Y, b.Max.Y = b.Min.Y+top+1, b.Max.Y-bottom-1
	}
	left := bar(b.Dx(), func(i int) bool { return black(b.Min.X+i, b.Min.Y, b.Min.X+i+1, b.Max.Y) })
	right := bar(b.Dx(), func(i int) bool { return black(b.Max.X-1-i, b.Min.Y, b.Max.X-i, b.Max.Y) })
	if left > 0 && right > 0 && max(left-right, right-left) <= 1 {
		b.Min.X, b.Max.X = b.Min.X+left+1, b.Max.X-right-1
	}
	return b
}

// barBlack is the brightest a black bar is, JPEG's noise included (as
// package thumb measured its own: 33 the brightest of 38).
const barBlack = 40
