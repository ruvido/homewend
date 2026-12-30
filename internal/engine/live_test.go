// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ruvido/homewend/internal/library"
)

// What is done to a Live Photo, from the window or from a phone that knows
// only its still, is done to its video too: it stays one tile.
func TestALivePhotoIsActedOnWhole(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	phone := Phone{ID: "p1", Name: "iPhone", Profile: "ron"}
	keys := map[string]library.Key{}
	for _, name := range []string{"IMG_1.HEIC", "IMG_1.MOV"} {
		if _, err := ReceivePhoto(context.Background(), phone, hashText(name), name, int64(len(name)), Day{}, strings.NewReader(name)); err != nil {
			t.Fatal(err)
		}
		keys[name] = library.Key{Hash: hashText(name), Profile: "ron"}
	}
	still, video := keys["IMG_1.HEIC"], keys["IMG_1.MOV"]
	tiles := func(view string) []GridPhoto {
		list, err := Photos(Settings{}, "", "", false, view, 0)
		if err != nil {
			t.Fatal(err)
		}
		return list.Photos
	}
	if grid := tiles(""); len(grid) != 1 || grid[0].Hash != still.Hash || grid[0].Live != video.Hash {
		t.Fatalf("grid %+v, want the still with its video", grid)
	}
	if videos := tiles(ViewVideos); len(videos) != 0 {
		t.Errorf("videos %+v, want none", videos)
	}
	if done, err := MarkOf(phone, library.Archived, []string{still.Hash}, true); err != nil || len(done) != 1 || done[0] != still.Hash {
		t.Fatalf("archived %v %v", done, err)
	}
	if grid, archive := tiles(""), tiles(ViewArchive); len(grid) != 0 || len(archive) != 1 || archive[0].Live != video.Hash {
		t.Errorf("grid %+v, archive %+v", grid, archive)
	}
	if done, err := Mark(library.Trashed, []library.Key{still}, true); err != nil || len(done) != 1 {
		t.Fatalf("trashed %v %v", done, err)
	}
	if trash := tiles(ViewTrash); len(trash) != 1 || trash[0].Live != video.Hash {
		t.Errorf("trash %+v", trash)
	}
	if done, err := Mark(library.Trashed, []library.Key{still}, false); err != nil || len(done) != 1 {
		t.Fatalf("restored %v %v", done, err)
	}
	if archive := tiles(ViewArchive); len(archive) != 1 || archive[0].Live != video.Hash {
		t.Errorf("restored to the archive %+v", archive)
	}
}

// A Live Photo whose files are gone is one missing photo, taken out whole;
// emptied from the Trash, it goes whole, and only its still is said.
func TestALivePhotoIsMissingAndEmptiedWhole(t *testing.T) {
	config(t)
	root := t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	phone := Phone{ID: "p1", Name: "iPhone", Profile: "ron"}
	keys := map[string]library.Key{}
	for _, name := range []string{"IMG_1.HEIC", "IMG_1.MOV", "IMG_2.HEIC", "IMG_2.MOV"} {
		if _, err := ReceivePhoto(context.Background(), phone, hashText(name), name, int64(len(name)), Day{}, strings.NewReader(name)); err != nil {
			t.Fatal(err)
		}
		keys[name] = library.Key{Hash: hashText(name), Profile: "ron"}
	}
	c, _, err := openLibrary()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"IMG_1.HEIC", "IMG_1.MOV"} {
		p, err := c.Photo(keys[name])
		if err == nil {
			err = os.Remove(filepath.Join(root, filepath.FromSlash(p.Path)))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	c.Close()
	if _, err := lookForMissing(root); err != nil {
		t.Fatal(err)
	}
	if o, err := LibraryOverview(Settings{}); err != nil || o.Missing[""] != 1 {
		t.Errorf("missing %v %v, want one", o.Missing, err)
	}
	if n, err := TakeOutMissing(nil, false); err != nil || n != 1 {
		t.Errorf("taken out %d %v, want one", n, err)
	}
	if list, err := Photos(Settings{}, "", "", false, "", 0); err != nil || len(list.Photos) != 1 || list.Photos[0].Live != keys["IMG_2.MOV"].Hash {
		t.Errorf("%+v %v, want IMG_2 alone", list, err)
	}
	if _, err := Mark(library.Trashed, []library.Key{keys["IMG_2.HEIC"]}, true); err != nil {
		t.Fatal(err)
	}
	if left, err := EmptyTrash([]library.Key{keys["IMG_2.HEIC"]}); err != nil || len(left) != 0 {
		t.Fatalf("left %v %v", left, err)
	}
	if c, _, err = openLibrary(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, name := range []string{"IMG_2.HEIC", "IMG_2.MOV"} {
		if _, here, err := c.Here(keys[name]); err != nil || here {
			t.Errorf("%s still here %v", name, err)
		}
	}
}
