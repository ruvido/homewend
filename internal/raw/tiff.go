// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package raw

import (
	"errors"
	"fmt"
	"image"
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
// negative: its own RGB, 8 or 16 bits a sample, as 16. A scanner's RGB is
// taken as it is, no matrix, and its encoding too: a power curve (a gamma)
// scales every density alike, which the bounds' normalising takes back.
// Whole at every size: no helper to decode it at half.
func scan(path string) (*Image, *Meta, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	c, err := tiff.DecodeConfig(f)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	// As the helper refuses: a header that lies is not given the memory.
	if float64(c.Width)*float64(c.Height) > 200e6 {
		return nil, nil, fmt.Errorf("%s: size %dx%d", filepath.Base(path), c.Width, c.Height)
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil, nil, err
	}
	decoded, err := tiff.Decode(f)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	src, ok := decoded.(image.RGBA64Image)
	if !ok {
		return nil, nil, errors.New("negative: a TIFF with no colours")
	}
	r := src.Bounds()
	img := &Image{Width: r.Dx(), Height: r.Dy(), Pix: make([]uint16, r.Dx()*r.Dy()*3)}
	i := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			p := src.RGBA64At(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = p.R, p.G, p.B
			i += 3
		}
	}
	meta := &Meta{RGBCam: [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}
	return img, meta, nil
}
