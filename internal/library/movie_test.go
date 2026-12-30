// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func be32(values ...uint32) []byte {
	var out []byte
	for _, v := range values {
		out = binary.BigEndian.AppendUint32(out, v)
	}
	return out
}

// filmFile is a small QuickTime movie of w by h, seconds long. here: its one
// data reference says its media are in the file; else an alias to another.
// Its chunks start at from.
func filmFile(w, h, seconds uint32, here bool, from ...uint32) []byte {
	ref := box("alis", be32(0), []byte("another file"))
	if here {
		ref = box("url ", be32(1))
	}
	return slices.Concat(box("ftyp", []byte("qt  "), be32(0)),
		box("moov",
			box("mvhd", be32(0, 0, 0, 600, 600*seconds), make([]byte, 80)),
			box("trak",
				box("tkhd", be32(0), make([]byte, 72), be32(w<<16, h<<16)),
				box("mdia", box("minf", box("dinf", box("dref", be32(0, 1), ref)), box("stbl", box("stco", be32(0, uint32(len(from))), be32(from...))))))),
		box("mdat", make([]byte, 64)))
}

// past is a place past the end of any film of a test.
const past = 1 << 20

func TestAReferenceMovieIsKnownByWhatIsInIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, v := range map[string]struct {
		data      []byte
		elsewhere bool
	}{
		"its own media":               {filmFile(1920, 1080, 7, true, 100), false},
		"an alias to another file":    {filmFile(1920, 1080, 7, false, 100, past), true},
		"an alias, its samples in it": {filmFile(1920, 1080, 7, false, 100, 120), false},
		"its own media, cut short":    {filmFile(1920, 1080, 7, true, 100, past), false},
		"samples past its end":        {filmFile(1920, 1080, 7, true, past), true},
	} {
		write(t, dir, name+".mov", v.data)
		m, ok := movieOf(filepath.Join(dir, name+".mov"))
		if want := (movieFacts{1920, 1080, 7 * time.Second, v.elsewhere}); !ok || m != want {
			t.Errorf("%s: %+v %v, want %+v", name, m, ok, want)
		}
	}
	write(t, dir, "no.mov", []byte("no movie"))
	if _, ok := movieOf(filepath.Join(dir, "no.mov")); ok {
		t.Error("a file that is no movie is one")
	}
}

// Aperture's reference movie of a video never comes in: the video it is of,
// in the folder, by its name, frame and length, takes its version's heart and
// albums; one nowhere in the folder is said, and its movie kept.
func TestAReferenceMovieIsNoVideo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lib := aperture3Library(t, dir)
	db, err := sql.Open("sqlite", aperture3DB(lib))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, name := range []string{"MVI_0001.MOV", "MVI_0002.MOV"} {
		id := 20 + i
		for _, s := range []string{
			fmt.Sprintf(`INSERT INTO RKMaster VALUES (%d, 'film%[1]d', '%s', 'x/%[2]s', 1, 123456, 0)`, id, name),
			fmt.Sprintf(`INSERT INTO RKVersion VALUES (%d, 'cut%[1]d', 'film%[1]d', 'p', 0, 'Europe/Rome', 1, 1, 0, 5, 0, 0, 1920, 1080, NULL, NULL)`, id),
		} {
			if _, err := db.Exec(s); err != nil {
				t.Fatal(err)
			}
		}
		write(t, lib, fmt.Sprintf("Previews/2013/09/03/20130903-100000/cut%d/%s", id, name), filmFile(1920, 1080, 7, false, 100, past))
	}
	write(t, dir, "canon/MVI_0001.MOV", filmFile(1920, 1080, 7, true, 100))
	// Of the name alone: a longer film, and one of another frame.
	write(t, dir, "canon/MVI_0002.MOV", filmFile(1920, 1080, 30, true, 100))
	write(t, dir, "phone/MVI_0002.MOV", filmFile(640, 480, 7, true, 100))
	folder, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var films []string
	for _, item := range folder.Items {
		if !IsVideo(item.Path) {
			continue
		}
		at := filepath.ToSlash(relativeTo(dir, item.Path))
		films = append(films, at)
		if its := at == "canon/MVI_0001.MOV"; item.Marks.Favorite != its || slices.Contains(item.Albums, "2013 · Trip") != its {
			t.Errorf("%s: heart %v, albums %v", at, item.Marks.Favorite, item.Albums)
		}
	}
	if len(films) != 3 {
		t.Errorf("videos in: %v", films)
	}
	if !slices.Equal(missing(folder.films), []string{"MVI_0002.MOV"}) {
		t.Errorf("missing: %v", missing(folder.films))
	}
	kept := 0
	for _, k := range folder.Kept {
		if IsVideo(k.Path) {
			kept++
		}
	}
	if kept != 2 {
		t.Errorf("%d reference movies kept, want 2", kept)
	}
	plan, err := PlanImport(context.Background(), dir, folder, nil, PlanOptions{}, nil)
	if err != nil || !slices.Equal(plan.MissingVideos, missing(folder.films)) {
		t.Errorf("the plan says %v %v", plan.MissingVideos, err)
	}
}
