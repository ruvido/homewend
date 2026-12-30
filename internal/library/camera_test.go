// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// The camera is the make and the model, the make once; a short text is in
// its entry, and nothing that cannot be shown comes out.
func TestTheCameraAPhotoNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ maker, model, want string }{
		{"FUJIFILM\x00", "X-T3\x00", "FUJIFILM X-T3"},
		{"Canon\x00", "Canon EOS R6\x00", "Canon EOS R6"},
		{"DJI\x00", "FC3170\x00", "DJI FC3170"},
		{"\x00", "\x00", ""},
		{"Canon\x00junk\x01\x1b\x00", "R\x1b[1mX\xff\x00", "Canon R[1mX"},
	} {
		le := binary.LittleEndian
		tiff := append([]byte("II*\x00"), 8, 0, 0, 0)
		tiff = le.AppendUint16(tiff, 2)
		after := []byte{}
		for i, s := range []string{c.maker, c.model} {
			tiff = le.AppendUint16(tiff, uint16(0x010f+i))
			tiff = le.AppendUint16(tiff, 2)
			tiff = le.AppendUint32(tiff, uint32(len(s)))
			if len(s) <= 4 {
				tiff = append(tiff, append([]byte(s), 0, 0, 0, 0)[:4]...)
				continue
			}
			tiff = le.AppendUint32(tiff, uint32(38+len(after)))
			after = append(after, s...)
		}
		tiff = append(le.AppendUint32(tiff, 0), after...)
		path := filepath.Join(t.TempDir(), "a.jpg")
		if err := os.WriteFile(path, append([]byte("\xff\xd8\xff\xe1\x00\x00Exif\x00\x00"), tiff...), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, _ := CameraOf(path); got != c.want {
			t.Errorf("%q %q: %q, want %q", c.maker, c.model, got, c.want)
		}
	}
}

// How a photo was taken is read beside its camera, from its Exif directory.
func TestHowAPhotoWasTaken(t *testing.T) {
	t.Parallel()
	camera, shot := CameraOf(filepath.Join("testdata", "shot.jpg"))
	if want := (Shot{FNumber: 2.8, Exposure: 1.0 / 250, ISO: 400, Focal: 23}); camera != "FUJIFILM X-T3" || shot != want {
		t.Errorf("%q %+v, want FUJIFILM X-T3 %+v", camera, shot, want)
	}
}

// Some writers give ISO as a LONG, and the exposure and the aperture as
// signed rationals: they are read alike.
func TestHowAPhotoWasTakenInOtherTypes(t *testing.T) {
	t.Parallel()
	le := binary.LittleEndian
	entry := func(b []byte, tag, kind uint16, value uint32) []byte {
		return le.AppendUint32(le.AppendUint32(le.AppendUint16(le.AppendUint16(b, tag), kind), 1), value)
	}
	// IFD0 at 8, pointing at the Exif directory at 26; its rationals at 68.
	tiff := append([]byte("II*\x00"), 8, 0, 0, 0)
	tiff = entry(le.AppendUint16(tiff, 1), tagExifIFD, 4, 26)
	tiff = le.AppendUint32(tiff, 0)
	tiff = le.AppendUint16(tiff, 3)
	tiff = entry(tiff, tagISO, 4, 3200)
	tiff = entry(tiff, tagExposureTime, 10, 68)
	tiff = entry(tiff, tagFNumber, 10, 76)
	tiff = le.AppendUint32(tiff, 0)
	for _, v := range []uint32{1, 60, 56, 10} {
		tiff = le.AppendUint32(tiff, v)
	}
	path := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(path, append([]byte("\xff\xd8\xff\xe1\x00\x00Exif\x00\x00"), tiff...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, shot := CameraOf(path); shot != (Shot{ISO: 3200, Exposure: 1.0 / 60, FNumber: 5.6}) {
		t.Errorf("%+v, want ISO 3200, 1/60, f/5.6", shot)
	}
}
