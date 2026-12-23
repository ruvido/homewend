// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package raw

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/image/tiff"
)

// A scanner's TIFF is a negative as a RAF decoded as one is: 16 bits stay
// 16, no matrix, and the same bounds. Saved 8-bit with a gamma, as scanners
// also do, it prints as the linear 16-bit one does.
func TestATIFFScanPrints(t *testing.T) {
	want := Bounds{Base: [3]float64{1.27, 1.27, 1.67}, White: [3]float64{2.01, 2.14, 2.58}}
	const w, h = 400, 300
	neg := negativeOf(w, h, want, scene(w, h))
	wide := image.NewRGBA64(image.Rect(0, 0, w, h))
	narrow := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		p := neg.Pix[3*i:]
		wide.SetRGBA64(i%w, i/w, color.RGBA64{p[0], p[1], p[2], 0xffff})
		gamma := func(v uint16) uint8 { return uint8(math.Round(255 * math.Pow(float64(v)/65535, 1/2.2))) }
		narrow.SetRGBA(i%w, i/w, color.RGBA{gamma(p[0]), gamma(p[1]), gamma(p[2]), 255})
	}
	dir := t.TempDir()
	printOf := func(name string, m image.Image) (*image.RGBA, *Image) {
		t.Helper()
		path := filepath.Join(dir, name)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := tiff.Encode(f, m, &tiff.Options{Compression: tiff.Deflate}); err != nil {
			t.Fatal(err)
		}
		f.Close()
		if half, _, err := Develop(context.Background(), path, NegativeHalf, false); err != nil || half.Width != w/2 || half.Height != h/2 {
			t.Fatalf("at half the size: %v", err)
		}
		img, meta, err := Develop(context.Background(), path, Negative, false)
		if err != nil {
			t.Fatal(err)
		}
		b, _, err := Analyse(img, meta)
		if err != nil {
			t.Fatal(err)
		}
		return Positive(img, meta, b, 0), img
	}
	sixteen, img := printOf("scan.TIF", wide)
	if !slices.Equal(img.Pix, neg.Pix) {
		t.Error("the 16-bit scan is not read as written")
	}
	eight, _ := printOf("scan8.tiff", narrow)
	var off float64
	for i := range sixteen.Pix {
		off += math.Abs(float64(sixteen.Pix[i]) - float64(eight.Pix[i]))
	}
	// The white band and the greys, as from the RAF (TestNegativeRoundTrip).
	if off /= float64(len(sixteen.Pix)); off > 2 {
		t.Errorf("the 8-bit scan prints %.1f of 255 off the 16-bit one", off)
	}
	if p := sixteen.RGBAAt(w/2, h*9/10-5); p.R < 250 || p.G < 250 || p.B < 250 {
		t.Errorf("white prints %v", p)
	}
}

// lzwTIFF is an RGB TIFF of w by h px, in strips of rows, compressed by LZW
// with no code to end a strip: after its last pixel comes one that is none.
func lzwTIFF(order interface {
	binary.ByteOrder
	binary.AppendByteOrder
}, w, h, rows int, pix []byte) []byte {
	head := []byte("II")
	if order.String() == binary.BigEndian.String() {
		head = []byte("MM")
	}
	out := order.AppendUint32(order.AppendUint16(head, 42), 0)
	var offsets, counts []byte
	for y := 0; y < h; y += rows {
		strip := pix[3*w*y : 3*w*min(y+rows, h)]
		var bits []bool
		code := func(c int) {
			for b := 8; b >= 0; b-- {
				bits = append(bits, c>>b&1 == 1)
			}
		}
		for i, v := range strip {
			if i%200 == 0 {
				code(256) // clear: the codes stay 9 bits wide
			}
			code(int(v))
		}
		code(511)
		packed := make([]byte, (len(bits)+7)/8)
		for i, on := range bits {
			if on {
				packed[i/8] |= 128 >> (i % 8)
			}
		}
		offsets, counts = order.AppendUint32(offsets, uint32(len(out))), order.AppendUint32(counts, uint32(len(packed)))
		out = append(out, packed...)
	}
	entry := func(tag, kind uint16, values []byte, n int) []byte {
		e := order.AppendUint32(order.AppendUint16(order.AppendUint16(nil, tag), kind), uint32(n))
		if len(values) > 4 {
			at := len(out)
			out = append(out, values...)
			return order.AppendUint32(e, uint32(at))
		}
		return append(e, append(values, 0, 0)[:4]...)
	}
	short := func(v uint16) []byte { return order.AppendUint16(nil, v) }
	strips := len(offsets) / 4
	entries := [][]byte{
		entry(tagWidth, 3, short(uint16(w)), 1), entry(tagHeight, 3, short(uint16(h)), 1),
		entry(tagBits, 3, slices.Concat(short(8), short(8), short(8)), 3), entry(tagCompression, 3, short(compressionLZW), 1),
		entry(262, 3, short(2), 1), entry(tagStripOffsets, 4, offsets, strips), entry(tagSamples, 3, short(3), 1),
		entry(tagRowsPerStrip, 3, short(uint16(rows)), 1), entry(tagStripByteCounts, 4, counts, strips),
	}
	order.PutUint32(out[4:], uint32(len(out)))
	out = order.AppendUint16(out, uint16(len(entries)))
	out = append(out, bytes.Join(entries, nil)...)
	return order.AppendUint32(out, 0)
}

// A TIFF whose strips do not end their LZW codes is read all the same: every
// pixel is there. One with a strip short is refused.
func TestATIFFWithNoEndOfItsStrips(t *testing.T) {
	const w, h = 5, 7
	pix := make([]byte, 3*w*h)
	for i := range pix {
		pix[i] = byte(7 * i)
	}
	type both interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}
	for _, order := range []both{binary.LittleEndian, binary.BigEndian} {
		for _, rows := range []int{1, 3, h} {
			data := lzwTIFF(order, w, h, rows, pix)
			if _, err := tiff.Decode(bytes.NewReader(data)); err == nil {
				t.Fatal("x/image/tiff reads it: nothing is left to try")
			}
			img, err := DecodeTIFF(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("%v, %d rows a strip: %v", order, rows, err)
			}
			for i := range w * h {
				if c := color.NRGBAModel.Convert(img.At(i%w, i/w)).(color.NRGBA); c != (color.NRGBA{pix[3*i], pix[3*i+1], pix[3*i+2], 255}) {
					t.Fatalf("%v, %d rows a strip, px %d: %v", order, rows, i, c)
				}
			}
		}
	}
	// A strip of 2 rows' pixels said to be of 3.
	short := lzwTIFF(binary.LittleEndian, w, 2, 2, pix[:3*w*2])
	at := binary.LittleEndian.Uint32(short[4:])
	for i := range 9 {
		if e := short[int(at)+2+12*i:]; binary.LittleEndian.Uint16(e) == tagHeight || binary.LittleEndian.Uint16(e) == tagRowsPerStrip {
			e[8] = 3
		}
	}
	if _, err := DecodeTIFF(bytes.NewReader(short)); err == nil {
		t.Error("a TIFF with a strip short is read")
	}
}
