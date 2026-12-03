// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// unpackedTakeout is a Takeout someone unpacked by hand into a folder of
// their own, beside other things: a screenshot with no date but its
// sidecar's, in a year folder; a photo of an album; Google's own files.
func unpackedTakeout(t *testing.T) (string, int64) {
	dir := t.TempDir()
	taken := time.Date(2019, 7, 14, 10, 30, 0, 0, time.UTC).Unix()
	gp := "Downloads/Takeout/Google Photos/"
	write(t, dir, gp+"Photos from 2019/Screenshot_1.png", []byte("a screenshot, no date inside"))
	sidecar(t, dir, gp+"Photos from 2019/Screenshot_1.png", taken)
	write(t, dir, gp+"Trip/IMG_0001.jpg", []byte("a photo of an album"))
	sidecar(t, dir, gp+"Trip/IMG_0001.jpg", taken)
	write(t, dir, gp+"Trip/metadata.json", []byte(`{"title":"Trip"}`))
	write(t, dir, "Downloads/Takeout/archive_browser.html", []byte("<html></html>"))
	write(t, dir, "Downloads/notes.txt", []byte("not a photo"))
	return dir, taken
}

func TestATakeoutUnpackedByHandIsReadAsATakeout(t *testing.T) {
	dir, taken := unpackedTakeout(t)
	f, err := ReadFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Apps) != 1 || f.Apps[0].App != GoogleTakeout || len(f.Items) != 2 {
		t.Fatalf("apps %v, %d items, want the Takeout's 2 photos", f.Apps, len(f.Items))
	}
	for _, item := range f.Items {
		if item.Sidecar == "" || item.Capture.Source != FromSidecar || !item.Capture.When.Equal(time.Unix(taken, 0)) {
			t.Errorf("%s: sidecar %q, dated %v by %s", filepath.Base(item.Path), item.Sidecar, item.Capture.When, item.Capture.Source)
		}
	}
	album := f.Items[slices.IndexFunc(f.Items, func(i Item) bool { return filepath.Base(i.Path) == "IMG_0001.jpg" })]
	if !slices.Equal(album.Albums, []string{"Trip"}) {
		t.Errorf("albums %q, want Trip", album.Albums)
	}
	if !slices.ContainsFunc(f.Others, func(p string) bool { return filepath.Base(p) == "metadata.json" }) {
		t.Error("Google's album file is not said among the others")
	}
}

func TestATakeoutUnpackedByHandComesInWithItsDatesAlbumsAndSidecars(t *testing.T) {
	dir, _ := unpackedTakeout(t)
	root := t.TempDir()
	done := importCard(t, dir, root, false)
	if done.Placed != 2 || len(done.LeftOut) != 0 {
		t.Fatalf("%+v, want both photos in, none left out", done)
	}
	// The screenshot by its sidecar's date, not undated nor left out as unsure.
	shot := filepath.Join(root, "ron", "2019", "07", "Screenshot_1.png")
	mustExist(t, shot)
	mustExist(t, filepath.Join(root, "ron", "albums", "Trip", "IMG_0001.jpg"))
	mustExist(t, filepath.Join(root, WorkDir, "metadata", "ron", "2019", "07", "Screenshot_1.png.json"))
	if _, err := os.Stat(filepath.Join(dir, "Downloads/Takeout/Google Photos/Trip/IMG_0001.jpg.supplemental-metadata.json")); err != nil {
		t.Errorf("the sidecar left its folder: %v", err)
	}
}

func TestAYearFolderGivesAYearAndNoMonth(t *testing.T) {
	dir, _ := unpackedTakeout(t)
	// No sidecar of its own: Google's folder says the year only.
	write(t, dir, "Downloads/Takeout/Google Photos/Photos from 2019/IMG_0002.jpg", []byte("no date of its own"))
	f, err := ReadFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(t.Context(), dir, f, nil, PlanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Years) != 1 || plan.Years[0].Year != "2019" || plan.Years[0].Photos != 3 {
		t.Fatalf("years %+v, want 3 photos in 2019", plan.Years)
	}
	for _, m := range plan.Years[0].Months {
		if m.Month == 1 {
			t.Errorf("months %+v: the year folder's photo is put in January", plan.Years[0].Months)
		}
	}
	root := t.TempDir()
	importCard(t, dir, root, false)
	mustExist(t, filepath.Join(root, "ron", "2019", "unknown-month", "IMG_0002.jpg"))
}
