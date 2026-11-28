// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package raw

import (
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/tiff"
)

// IsTIFF says whether the file name is a TIFF, as film scanners write them.
func IsTIFF(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".tif" || ext == ".tiff"
}

// Prints says whether the file name is a film negative this app can print:
// a raw file it develops (Is), or a scanner's TIFF.
func Prints(name string) bool { return Is(name) || IsTIFF(name) }

// scan is the film negative scanned to the TIFF at path, decoded as a
// negative: its own RGB, 8 or 16 bits a sample, as 16; at half the size, a
// mean of 2×2 pixels, for mode NegativeHalf, as a RAF's half decode. A
// scanner's RGB is taken as it is, no matrix, and its encoding too: a power
// curve (a gamma) scales every density alike, which the bounds' normalising
// takes back.
func scan(path string, mode Mode) (*Image, *Meta, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	c, err := tiff.DecodeConfig(f)
	if err == nil && TooLarge(c.Width, c.Height) {
		err = fmt.Errorf("size %dx%d", c.Width, c.Height)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, nil, err
	}
	decoded, err := tiff.Decode(f)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	// Every picture x/image/tiff gives is one.
	src := decoded.(image.RGBA64Image)
	r := src.Bounds()
	step := 1
	if mode == NegativeHalf && r.Dx() > 1 && r.Dy() > 1 {
		step = 2
	}
	w, h := r.Dx()/step, r.Dy()/step
	img := &Image{Width: w, Height: h, Pix: make([]uint16, w*h*3)}
	for y := range h {
		for x := range w {
			var sum [3]int
			for dy := range step {
				for dx := range step {
					p := src.RGBA64At(r.Min.X+x*step+dx, r.Min.Y+y*step+dy)
					sum[0], sum[1], sum[2] = sum[0]+int(p.R), sum[1]+int(p.G), sum[2]+int(p.B)
				}
			}
			for ch := range 3 {
				img.Pix[(y*w+x)*3+ch] = uint16(sum[ch] / (step * step))
			}
		}
	}
	meta := &Meta{RGBCam: [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}
	return img, meta, nil
}
