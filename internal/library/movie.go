// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/abema/go-mp4"
)

// Aperture's preview of a video is often a QuickTime reference movie: tracks
// that describe a film whose pictures are in another file, the original.
// Without that file it plays nothing.

// movieFacts are what an MP4's or a MOV's records say of it.
type movieFacts struct {
	width, height int // of its picture, 0 when it says none
	length        time.Duration
	// elsewhere: its pictures and sound are in another file.
	elsewhere bool
}

// movieOf reads the records of the movie at path; false for any other file.
// Its media are elsewhere when every one of its data references says they
// are not in this file (the flag of a dref's entry: ISO/IEC 14496-12, 8.7.2,
// and QuickTime's own alis), or its samples all start past the file's end.
func movieOf(path string) (movieFacts, bool) {
	file, err := os.Open(path)
	if err != nil {
		return movieFacts{}, false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return movieFacts{}, false
	}
	trak := mp4.BoxPath{mp4.BoxTypeMoov(), mp4.BoxTypeTrak()}
	in := func(types ...mp4.BoxType) mp4.BoxPath { return append(trak[:2:2], types...) }
	stbl := []mp4.BoxType{mp4.BoxTypeMdia(), mp4.BoxTypeMinf(), mp4.BoxTypeStbl()}
	boxes, err := mp4.ExtractBoxes(file, nil, []mp4.BoxPath{
		in(mp4.BoxTypeTkhd()),
		in(mp4.BoxTypeMdia(), mp4.BoxTypeMinf(), mp4.BoxTypeDinf(), mp4.BoxTypeDref()),
		in(append(stbl[:3:3], mp4.BoxTypeStco())...),
		in(append(stbl[:3:3], mp4.BoxTypeCo64())...),
	})
	if err != nil || len(boxes) == 0 {
		return movieFacts{}, false
	}
	m := movieFacts{length: VideoLength(path)}
	here, past, inside := false, false, false
	for _, b := range boxes {
		size := b.Size - b.HeaderSize
		if _, err := b.SeekToPayload(file); err != nil || size > maxMovieBox {
			return movieFacts{}, false
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(file, data); err != nil {
			return movieFacts{}, false
		}
		switch b.Type {
		case mp4.BoxTypeTkhd():
			// The size is its last two numbers, in 1/65536 of a px.
			if n := len(data); n >= 8 && m.width == 0 {
				m.width, m.height = int(binary.BigEndian.Uint32(data[n-8:])>>16), int(binary.BigEndian.Uint32(data[n-4:])>>16)
			}
		case mp4.BoxTypeDref():
			// Version, flags and a count, then each reference: its size, its
			// kind, its version and its flags.
			for at := 8; at+12 <= len(data); {
				here = here || data[at+11]&mp4.UrlSelfContained != 0
				n := int(binary.BigEndian.Uint32(data[at:]))
				if n < 12 {
					break
				}
				at += n
			}
		default:
			wide := 4
			if b.Type == mp4.BoxTypeCo64() {
				wide = 8
			}
			for at := 8; at+wide <= len(data); at += wide {
				from := uint64(binary.BigEndian.Uint32(data[at:]))
				if wide == 8 {
					from = binary.BigEndian.Uint64(data[at:])
				}
				if from >= uint64(info.Size()) {
					past = true
				} else {
					inside = true
				}
			}
		}
	}
	m.elsewhere = !here || past && !inside
	return m, true
}

// maxMovieBox is the longest list of a movie read: hours of film are a few
// MB of it.
const maxMovieBox = 64 << 20

// filmOf is whether the video at path is the film the reference movie m of
// master describes: of its name, and of the size the app kept, or of m's
// frame and length, within the second an app may round.
func (m movieFacts) filmOf(path string, master apertureMaster) bool {
	if !strings.EqualFold(filepath.Base(path), master.name) {
		return false
	}
	if master.sized(sizeOf(path)) {
		return true
	}
	film, ok := movieOf(path)
	return ok && !film.elsewhere && m.width > 0 && film.width == m.width && film.height == m.height &&
		m.length > 0 && (film.length-m.length).Abs() <= time.Second
}
