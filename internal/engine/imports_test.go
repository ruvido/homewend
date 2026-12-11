// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/takeout"
)

// folderOf makes a folder named name holding files in its DCIM, each its
// own content.
func folderOf(t *testing.T, name string, files ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(dir, "DCIM"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, "DCIM", f), []byte("content of "+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// An import is kept with the photos it placed, and only those: what a
// second one finds in the library already is not its own, and one that
// placed nothing is not listed.
func TestAnImportKeepsThePhotosItPlaced(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(context.Background(), folderOf(t, "Corsica", "a.jpg", "b.jpg", "c.mov"), "ron", "corsica", library.ImportOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	// a.jpg again, under another name: the same photo.
	second := folderOf(t, "Later", "d.jpg")
	if err := os.WriteFile(filepath.Join(second, "DCIM", "a-copy.jpg"), []byte("content of a.jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(context.Background(), second, "ron", "later", library.ImportOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(context.Background(), second, "ron", "again", library.ImportOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	list, err := Imports()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("listed %+v, want the two that placed photos", list)
	}
	later, first := list[0], list[1]
	if later.ID != "later" || later.Name != "Later" || later.Photos != 1 || later.Videos != 0 || !later.Ended {
		t.Errorf("newest %+v, want Later's one photo, ended", later)
	}
	if first.Name != "Corsica" || first.Kind != library.ImportFolder || first.Photos != 2 || first.Videos != 1 {
		t.Errorf("first %+v, want Corsica's 2 photos and 1 video", first)
	}

	s, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	shown, err := Photos(s, "", library.ImportPlace+"later", false, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(shown.Photos) != 1 || shown.Photos[0].Name != "d.jpg" {
		t.Errorf("later shows %+v, want d.jpg alone", shown.Photos)
	}
}

// A takeout downloaded before imports were kept is recorded once asked
// for, with the photos its manifest names in its profile.
func TestATakeoutDownloadedBeforeIsListed(t *testing.T) {
	config(t)
	root := t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	fetchOne(t, root, "job")
	// As an older version left it: the photo, no record.
	db, err := sql.Open("sqlite", catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM imports; DELETE FROM import_photos`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 {
		list, err := Imports()
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].ID != "job" || list[0].Kind != library.ImportTakeout || list[0].Photos != 1 || !list[0].Ended {
			t.Fatalf("listed %+v, want the takeout and its photo", list)
		}
	}
}

func TestATakeoutKeepsOnlyWhatItPlaced(t *testing.T) {
	config(t)
	root := t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	fetchOne(t, root, "first")
	fetchOne(t, root, "again")
	list, err := Imports()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "again" || list[0].Photos != 0 || list[1].ID != "first" || list[1].Photos != 1 {
		t.Fatalf("listed %+v, want the photo the first's alone", list)
	}
}

// fetchOne downloads into root a takeout of job with onePhoto, for ron.
func fetchOne(t *testing.T, root, job string) {
	t.Helper()
	manifest, part := onePhoto(t)
	served := &host{files: map[string][]byte{"part-001.zip": part, "manifest.zip": manifest}}
	f := Fetch{
		Target: takeout.Target{Job: job, User: "1"},
		Export: takeout.Export{
			Job:      job,
			Created:  time.Now(),
			Bytes:    int64(len(part)),
			Parts:    []takeout.Part{{Index: 0, Filename: "part-001.zip", Size: int64(len(part))}},
			Manifest: takeout.Part{Index: 1, Filename: "manifest.zip", Size: int64(len(manifest))},
		},
		Library: root,
		Profile: "ron",
	}
	if _, err := f.Run(context.Background(), served, nil); err != nil {
		t.Fatal(err)
	}
}
