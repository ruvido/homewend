// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package raw

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/image/tiff"
	"golang.org/x/image/tiff/lzw"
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
	decoded, err := DecodeTIFF(f)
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

// DecodeTIFF is the picture of the TIFF r holds. Aperture and Apple's own
// programs leave out, now and then, the code that ends a strip compressed
// by LZW, where the codes grow a bit wider: x/image/tiff reads on past the
// strip's last pixel and refuses the file, as it does 12 of the 19 of a
// library measured 23/12, all their pixels there. Such a file is read again
// with its strips decompressed here, each to its own size and no further.
func DecodeTIFF(r io.ReadSeeker) (image.Image, error) {
	img, err := tiff.Decode(r)
	if err == nil {
		return img, nil
	}
	if _, back := r.Seek(0, io.SeekStart); back != nil {
		return nil, err
	}
	data, read := io.ReadAll(r)
	if read != nil {
		return nil, err
	}
	plain, ok := unpacked(data)
	if !ok {
		return nil, err
	}
	return tiff.Decode(bytes.NewReader(plain))
}

// The tags of a TIFF unpacked reads (TIFF 6.0).
const (
	tagWidth           = 256
	tagHeight          = 257
	tagBits            = 258
	tagCompression     = 259
	tagStripOffsets    = 273
	tagSamples         = 277
	tagRowsPerStrip    = 278
	tagStripByteCounts = 279
	tagTileWidth       = 322
	tagTileHeight      = 323
	tagTileOffsets     = 324
	tagTileByteCounts  = 325

	compressionNone, compressionLZW = 1, 5
)

// unpacked is the TIFF data with its first picture's strips, or tiles,
// compressed by LZW, decompressed: after the file as it was, its directory
// pointing at them. False for any other TIFF, or one with a strip short.
func unpacked(data []byte) ([]byte, bool) {
	if len(data) < 8 {
		return nil, false
	}
	var order interface {
		binary.ByteOrder
		binary.AppendByteOrder
	} = binary.LittleEndian
	if data[0] == 'M' {
		order = binary.BigEndian
	}
	within := func(at, n uint64) bool { return at+n <= uint64(len(data)) }
	dir := uint64(order.Uint32(data[4:]))
	if !within(dir, 2) {
		return nil, false
	}
	count := uint64(order.Uint16(data[dir:]))
	if !within(dir+2, 12*count) {
		return nil, false
	}
	entries := map[uint16][]byte{}
	for i := range count {
		e := data[dir+2+12*i:][:12]
		entries[order.Uint16(e)] = e
	}
	// values are a tag's, of 16 or 32 bits; none when it has none.
	values := func(tag uint16) []uint64 {
		e := entries[tag]
		if e == nil {
			return nil
		}
		wide := map[uint16]uint64{3: 2, 4: 4}[order.Uint16(e[2:])]
		n := uint64(order.Uint32(e[4:]))
		from := e[8:]
		if wide*n > 4 {
			at := uint64(order.Uint32(e[8:]))
			if !within(at, wide*n) {
				return nil
			}
			from = data[at:]
		}
		if wide == 0 {
			return nil
		}
		out := make([]uint64, n)
		for i := range out {
			if wide == 2 {
				out[i] = uint64(order.Uint16(from[2*i:]))
			} else {
				out[i] = uint64(order.Uint32(from[4*i:]))
			}
		}
		return out
	}
	one := func(tag uint16, none uint64) uint64 {
		if v := values(tag); len(v) > 0 {
			return v[0]
		}
		return none
	}
	width, height := one(tagWidth, 0), one(tagHeight, 0)
	if one(tagCompression, compressionNone) != compressionLZW || width == 0 || height == 0 || TooLarge(int(width), int(height)) {
		return nil, false
	}
	pixel := one(tagSamples, 1) * one(tagBits, 1)
	offsetsAt, countsAt := uint16(tagStripOffsets), uint16(tagStripByteCounts)
	blockWidth, rows, tiled := width, min(one(tagRowsPerStrip, height), height), false
	if entries[tagTileWidth] != nil {
		offsetsAt, countsAt, tiled = tagTileOffsets, tagTileByteCounts, true
		blockWidth, rows = one(tagTileWidth, 0), one(tagTileHeight, 0)
	}
	offsets, counts := values(offsetsAt), values(countsAt)
	if rows == 0 || len(offsets) == 0 || len(offsets) != len(counts) || TooLarge(int(blockWidth), int(rows)) {
		return nil, false
	}
	out := slices.Clone(data)
	starts, sizes := make([]byte, 0, 4*len(offsets)), make([]byte, 0, 4*len(offsets))
	for i, at := range offsets {
		if !within(at, counts[i]) {
			return nil, false
		}
		of := rows
		if !tiled {
			if uint64(i)*rows >= height {
				return nil, false
			}
			of = min(rows, height-uint64(i)*rows)
		}
		block := make([]byte, (blockWidth*pixel+7)/8*of)
		if _, err := io.ReadFull(lzw.NewReader(bytes.NewReader(data[at:at+counts[i]]), lzw.MSB, 8), block); err != nil {
			return nil, false
		}
		starts, sizes = order.AppendUint32(starts, uint32(len(out))), order.AppendUint32(sizes, uint32(len(block)))
		out = append(out, block...)
	}
	// point has tag's entry in out say the values of list, 32 bits each.
	point := func(tag uint16, list []byte) {
		e := out[dir+2:]
		for order.Uint16(e) != tag {
			e = e[12:]
		}
		const long = 4
		order.PutUint16(e[2:], long)
		order.PutUint32(e[4:], uint32(len(list)/4))
		if len(list) == 4 {
			copy(e[8:12], list)
			return
		}
		order.PutUint32(e[8:], uint32(len(out)))
		out = append(out, list...)
	}
	point(tagCompression, order.AppendUint32(nil, compressionNone))
	point(offsetsAt, starts)
	point(countsAt, sizes)
	return out, true
}
