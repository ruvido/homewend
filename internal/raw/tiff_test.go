// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package raw

import (
	"context"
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
