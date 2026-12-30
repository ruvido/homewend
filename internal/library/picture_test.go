// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/progress"
)

// scene is a picture of its own for each seed: a few soft waves of light,
// at w by h, drawn as the part x0, y0 to x1, y1 (shares) of the whole.
func scene(seed, w, h int, x0, y0, x1, y1 float64) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			u, v := x0+(x1-x0)*(float64(x)+0.5)/float64(w), y0+(y1-y0)*(float64(y)+0.5)/float64(h)
			l := 0.0
			for k := 1; k <= 3; k++ {
				f := float64((seed*7+k*3)%5 + 1)
				l += math.Sin(f*u*math.Pi*2+float64(seed*k)) * math.Cos(float64(k+seed%3)*v*math.Pi*2+float64(k))
			}
			c := uint8(128 + 40*l)
			img.Set(x, y, color.RGBA{c, uint8(int(c) * 3 / 4), uint8(255 - int(c)/2), 255})
		}
	}
	return img
}

func jpegOf(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// cameraPhoto is a photo as a camera writes it: its picture of seed at 3:2,
// its date in its EXIF, and there the small JPEG of it, 160 by 120 between
// black bars.
func cameraPhoto(t *testing.T, when string, seed int) []byte {
	t.Helper()
	return misthumbed(t, when, seed, seed)
}

// misthumbed is cameraPhoto, the small JPEG in it of another scene, thumb.
func misthumbed(t *testing.T, when string, seed, thumbSeed int) []byte {
	t.Helper()
	small := image.NewRGBA(image.Rect(0, 0, 160, 120))
	for y := range 120 {
		for x := range 160 {
			small.Set(x, y, color.Black)
		}
	}
	pic := scene(thumbSeed, 160, 106, 0, 0, 1, 1)
	for y := range 106 {
		for x := range 160 {
			small.Set(x, y+7, pic.At(x, y))
		}
	}
	return withExif(jpegOf(t, scene(seed, 192, 128, 0, 0, 1, 1), 90), when, jpegOf(t, small, 80))
}

// withExif is the JPEG whole with the date when and the small JPEG thumb in it.
func withExif(whole []byte, when string, thumb []byte) []byte {
	le := binary.LittleEndian
	entry := func(tag, kind uint16, count, value uint32) []byte {
		e := make([]byte, 12)
		le.PutUint16(e, tag)
		le.PutUint16(e[2:], kind)
		le.PutUint32(e[4:], count)
		le.PutUint32(e[8:], value)
		return e
	}
	// IFD0 at 8: the date; IFD1 after it: where the small JPEG is.
	const ifd1, date = 8 + 2 + 12 + 4, 8 + 2 + 12 + 4 + 2 + 2*12 + 4
	tiff := []byte("II*\x00\x08\x00\x00\x00\x01\x00")
	tiff = append(tiff, entry(0x9003, 2, 20, date)...)
	tiff = le.AppendUint32(tiff, ifd1)
	tiff = append(tiff, 2, 0)
	tiff = append(tiff, entry(0x0201, 4, 1, date+20)...)
	tiff = append(tiff, entry(0x0202, 4, 1, uint32(len(thumb)))...)
	tiff = le.AppendUint32(tiff, 0)
	tiff = append(append(tiff, when+"\x00"...), thumb...)
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xff, 0xd8, 0xff, 0xe1}
	out = binary.BigEndian.AppendUint16(out, uint16(len(app1)+2))
	return append(append(out, app1...), whole[2:]...)
}

// appPreview is an app's preview of the photo of seed: its picture
// smaller, compressed again, and the part x0, y0 to x1, y1 of it.
func appPreview(t *testing.T, seed int, x0, y0, x1, y1 float64) []byte {
	t.Helper()
	return jpegOf(t, scene(seed, int(144*(x1-x0)), int(96*(y1-y0)), x0, y0, x1, y1), 60)
}

// A preview is of its original when their pictures are one: smaller,
// compressed again, cropped as the app framed it, turned; never another
// photo of the same name.
func TestAPreviewIsOfItsOriginalByItsPicture(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "DSCF0001.JPG", cameraPhoto(t, "2013:08:15 12:00:00", 1))
	write(t, dir, "other/DSCF0001.JPG", cameraPhoto(t, "2013:08:15 12:00:00", 2))
	write(t, dir, "preview.jpg", appPreview(t, 1, 0, 0, 1, 1))
	write(t, dir, "cropped.jpg", appPreview(t, 1, 0.2, 0.3, 0.6, 0.7))
	upright, turned := scene(1, 144, 96, 0, 0, 1, 1), image.NewRGBA(image.Rect(0, 0, 96, 144))
	for y := range 144 {
		for x := range 96 {
			// A quarter clockwise: the original's top on the right.
			turned.Set(x, y, upright.At(y, 95-x))
		}
	}
	write(t, dir, "turned.jpg", jpegOf(t, turned, 60))
	// Framed tilted, as Aperture's straighten and crop draw it.
	tilt := edit.Look{X: 0.05, Y: -0.05, W: 0.55, H: 0.55, Aspect: 1.5, Angle: 50}
	framed, err := edit.Onto("{}", tilt, 0)
	if err != nil {
		t.Fatal(err)
	}
	e, err := edit.Parse([]byte(framed))
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "tilted.jpg", jpegOf(t, edit.Draw(upright, e), 60))
	level := tilt
	level.Angle = 0
	// What cannot be seen is told by its size and its second: a raw of a
	// kind not read here, 900 bytes each, as uncompressed ones are.
	noPicture := append(exifPhoto("2013:08:15 12:00:00", "no picture"), make([]byte, 400)...)
	write(t, dir, "DSCF0009.JPG", noPicture)
	write(t, dir, "IMG_0001.PNG", []byte("a screenshot"))
	at := func(when string) time.Time { w, _ := time.Parse(time.DateTime, when); return w }
	original, other := filepath.Join(dir, "DSCF0001.JPG"), filepath.Join(dir, "other/DSCF0001.JPG")
	unseen, png := filepath.Join(dir, "DSCF0009.JPG"), filepath.Join(dir, "IMG_0001.PNG")
	for _, c := range []struct {
		preview, original string
		look              edit.Look
		sized             bool
		taken             string
		same              bool
	}{
		{"preview.jpg", original, edit.Look{}, false, "", true},
		// Not alike: of the very size, look and all, kept apart.
		{"preview.jpg", other, edit.Look{}, true, "2013-08-15 12:00:00", false},
		{"preview.jpg", other, edit.Look{W: 1, H: 1, Vignette: 40, Partly: true}, true, "2013-08-15 12:00:00", false},
		{"turned.jpg", original, edit.Look{}, false, "", true},
		{"cropped.jpg", original, edit.Look{X: -0.1, Y: 0, W: 0.4, H: 0.4}, false, "", true},
		{"cropped.jpg", original, edit.Look{}, false, "", false},
		{"tilted.jpg", original, tilt, false, "", true},
		{"tilted.jpg", original, level, false, "", false},
		{"preview.jpg", unseen, edit.Look{}, true, "2013-08-15 12:00:00", true},
		{"preview.jpg", unseen, edit.Look{}, true, "2009-08-15 12:00:00", false},
		{"preview.jpg", unseen, edit.Look{}, false, "2013-08-15 12:00:00", false},
		{"preview.jpg", png, edit.Look{}, true, "2013-08-15 12:00:00", true},
		{"preview.jpg", png, edit.Look{}, false, "", false},
	} {
		master := apertureMaster{name: strings.ToLower(filepath.Base(c.original))}
		if c.sized {
			master.size = sizeOf(c.original)
		}
		if c.taken != "" {
			master.taken = at(c.taken)
		}
		pair := candidate{filepath.Join(dir, c.preview), c.original, master, c.look, false, false}
		if got := (Hashes{}).picturesOf(context.Background(), []candidate{pair}, new(int), nil)[pair]; got != c.same {
			t.Errorf("%s of %s, look %+v, sized %v, taken %s: same %v, want %v", c.preview, c.original, c.look, c.sized, c.taken, got, c.same)
		}
	}
}

// A camera's small picture that is not the photo (cut short, or dark at its
// bars) does not decide: the pictures themselves do.
func TestAPoorThumbnailIsNotTheLastWord(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "DSCF0001.JPG", misthumbed(t, "2013:08:15 12:00:00", 1, 2))
	write(t, dir, "preview.jpg", appPreview(t, 1, 0, 0, 1, 1))
	pair := candidate{preview: filepath.Join(dir, "preview.jpg"), original: filepath.Join(dir, "DSCF0001.JPG"), master: apertureMaster{name: "dscf0001.jpg"}}
	if !(Hashes{}).picturesOf(context.Background(), []candidate{pair}, new(int), nil)[pair] {
		t.Error("the photo of a preview is not known by its own picture")
	}
}

// A picture seen once, whole or framed, is not seen again while its file
// is the same: a look again costs nothing more.
func TestAPictureIsSeenOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "DSCF0001.JPG", cameraPhoto(t, "2013:08:15 12:00:00", 1))
	path := filepath.Join(dir, "DSCF0001.JPG")
	h := Hashes{}
	s := sight{path: path, original: true}
	cropped := sight{path: path, original: true, look: edit.Look{X: -0.1, W: 0.5, H: 0.5, Aspect: 1.5, Angle: 8}}
	var told []progress.Event
	// The look's count runs on from the pictures it compared before.
	seen := 3
	h.glance(context.Background(), []sight{s, cropped}, &seen, func(e progress.Event) { told = append(told, e) })
	if len(told) != 2 || told[1] != (progress.Event{Stage: progress.Compare, N: 5, Of: 5}) || seen != 5 {
		t.Errorf("its progress %+v, %d seen; want 5 of 5 compared", told, seen)
	}
	for _, s := range []sight{s, cropped} {
		kept, ok := h[path].glances[s]
		if !ok || !kept.ok {
			t.Fatalf("its glance with %v not kept", s.look)
		}
		// Seen from what was kept: a changed glance there is what is used.
		kept.g[0] = 9
		h[path].glances[s] = kept
		if g := h.glance(context.Background(), []sight{s}, new(int), func(e progress.Event) { t.Errorf("seen again: %+v", e) })[s]; g[0] != 9 {
			t.Errorf("seen again with %v", s.look)
		}
	}
	// A file changed is seen again.
	write(t, dir, "DSCF0001.JPG", cameraPhoto(t, "2013:08:15 12:00:00", 2))
	if g := h.glance(context.Background(), []sight{s}, new(int), nil)[s]; g[0] == 9 {
		t.Error("a changed file's old glance used")
	}
}
