// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/progress"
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
	t.Parallel()
	dir, taken := unpackedTakeout(t)
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Apps) != 1 || f.Apps[0].App != GoogleTakeout || len(f.Items) != 2 {
		t.Fatalf("apps %v, %d items, want the Takeout's 2 photos", f.Apps, len(f.Items))
	}
	for _, item := range f.Items {
		// Listed, not read: the date comes with the file's reading.
		if item.Capture.Source != NoDate {
			t.Errorf("%s dated while the folder was listed", filepath.Base(item.Path))
		}
		item = item.dated()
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
	t.Parallel()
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
	t.Parallel()
	dir, _ := unpackedTakeout(t)
	// No sidecar of its own: Google's folder says the year only.
	write(t, dir, "Downloads/Takeout/Google Photos/Photos from 2019/IMG_0002.jpg", []byte("no date of its own"))
	f, err := ReadFolder(context.Background(), dir, nil, nil)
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

func TestATakeoutUnpackedOnAMacBringsNoSystemFiles(t *testing.T) {
	t.Parallel()
	dir, _ := unpackedTakeout(t)
	gp := "Downloads/Takeout/Google Photos/"
	write(t, dir, gp+"Trip/._IMG_0001.jpg", []byte("a Mac's twin"))
	write(t, dir, gp+".Trashes/501/X.jpg", []byte("a Mac's trash"))
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Items) != 2 {
		t.Errorf("%d items, want the 2 photos only", len(f.Items))
	}
}

func TestAFolderOfATakeoutThatCannotBeReadIsPassedOver(t *testing.T) {
	t.Parallel()
	// A mode of 0 hides nothing from root, nor on Windows, which keeps no
	// such bits.
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("a file cannot be made unreadable here")
	}
	dir, _ := unpackedTakeout(t)
	locked := filepath.Join(dir, "Downloads/Takeout/Google Photos/Locked")
	write(t, locked, "A.jpg", []byte("unreadable"))
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o755)
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil || len(f.Items) != 2 || f.Unreadable != 1 {
		t.Errorf("%d items, %d unreadable, err %v: want 2 photos and the folder counted", len(f.Items), f.Unreadable, err)
	}
}

func TestATakeoutPartOfAlbumsOnlyIsATakeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	taken := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC).Unix()
	write(t, dir, "takeout-002/Takeout/Google Photos/Trip2/D.jpg", []byte("an album's photo"))
	sidecar(t, dir, "takeout-002/Takeout/Google Photos/Trip2/D.jpg", taken)
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Items) != 1 || f.Items[0].dated().Capture.Source != FromSidecar || !slices.Equal(f.Items[0].Albums, []string{"Trip2"}) {
		t.Errorf("%+v, want D.jpg dated by its sidecar, in Trip2", f.Items)
	}
}

func TestAYearFolderChosenAloneIsATakeout(t *testing.T) {
	t.Parallel()
	dir, taken := unpackedTakeout(t)
	year := filepath.Join(dir, "Downloads/Takeout/Google Photos/Photos from 2019")
	f, err := ReadFolder(context.Background(), year, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Items) != 1 || !f.Items[0].dated().Capture.When.Equal(time.Unix(taken, 0)) {
		t.Errorf("%+v, want the screenshot dated by its sidecar", f.Items)
	}
}

func TestAFolderNamedLikeGooglesIsNotATakeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "Pictures/Photos from 2019/a.jpg", exifPhoto("2019:05:05 10:00:00", "a"))
	write(t, dir, "Pictures/Photos from 2019/notes.json", []byte("{}"))
	write(t, dir, "Pictures/Family/2015/x.jpg", exifPhoto("2015:01:01 10:00:00", "x"))
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Apps) != 0 {
		t.Errorf("read as %v", f.Apps)
	}
}

func TestTheEndSaysNoMonthForAYearFolder(t *testing.T) {
	t.Parallel()
	dir, _ := unpackedTakeout(t)
	write(t, dir, "Downloads/Takeout/Google Photos/Photos from 2019/IMG_0002.jpg", []byte("no date of its own"))
	root := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var months []int
	emit := func(e progress.Event) {
		if e.Stage == progress.Filed && e.Name == "2019" {
			months = append(months, e.N)
		}
	}
	if _, err := Import(t.Context(), f, root, catalog, Options{Profile: "ron"}, ImportOptions{Fits: func(int64) error { return nil }}, emit); err != nil {
		t.Fatal(err)
	}
	slices.Sort(months)
	if !slices.Equal(months, []int{0, 7, 7}) {
		t.Errorf("months %v, want the year folder's photo in none and two in July", months)
	}
}

func TestAYearFolderPhotoShowsNoDay(t *testing.T) {
	t.Parallel()
	dir, _ := unpackedTakeout(t)
	write(t, dir, "Downloads/Takeout/Google Photos/Photos from 2019/IMG_0002.jpg", []byte("no date of its own"))
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(t.Context(), dir, f, nil, PlanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range plan.Files {
		if filepath.Base(file.Path) == "IMG_0002.jpg" && !file.Taken.IsZero() {
			t.Errorf("the year folder's photo shows the day %v", file.Taken)
		}
	}
}

func TestAGooglePhotosFolderThatCannotBeReadIsSaid(t *testing.T) {
	t.Parallel()
	// A mode of 0 hides nothing from root, nor on Windows, which keeps no
	// such bits.
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("a file cannot be made unreadable here")
	}
	dir, _ := unpackedTakeout(t)
	gp := filepath.Join(dir, "Downloads/Takeout/Google Photos")
	if err := os.Chmod(gp, 0o300); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(gp, 0o755)
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil || f.Unreadable == 0 {
		t.Errorf("%d unreadable, err %v: want the folder counted", f.Unreadable, err)
	}
}

func TestATakeoutInAnotherLanguageIsATakeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	taken := time.Date(2021, 3, 4, 5, 6, 7, 0, time.UTC).Unix()
	write(t, dir, "Takeout/Google Foto/Foto del 2021/IMG_1.jpg", []byte("a photo"))
	sidecar(t, dir, "Takeout/Google Foto/Foto del 2021/IMG_1.jpg", taken)
	write(t, dir, "Takeout/Drive/notes.pdf", []byte("not Photos"))
	for _, chosen := range []string{dir, filepath.Join(dir, "Takeout"), filepath.Join(dir, "Takeout/Google Foto")} {
		f, err := ReadFolder(context.Background(), chosen, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(f.Apps) != 1 || len(f.Items) != 1 || f.Items[0].dated().Capture.Source != FromSidecar {
			t.Errorf("%s: apps %v, items %+v, want the photo dated by its sidecar", chosen, f.Apps, f.Items)
		}
	}
}

func TestPixelSidecarsCutShortAreFound(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Google cuts a sidecar's name to 51 characters.
	write(t, dir, "Takeout/Google Photos/Photos from 2023/PXL_20230101_123456789.jpg", []byte("a Pixel's photo"))
	writeJSON(t, dir, "Takeout/Google Photos/Photos from 2023/PXL_20230101_123456789.jpg.supplemental-metad.json", 1672570000)
	f, err := ReadFolder(context.Background(), filepath.Join(dir, "Takeout/Google Photos"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Apps) != 1 || len(f.Items) != 1 || f.Items[0].dated().Capture.Source != FromSidecar {
		t.Errorf("apps %v, items %+v, want the Pixel's photo dated by its cut sidecar", f.Apps, f.Items)
	}
}

func TestAFolderWithOnePairedAlbumIsNotATakeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "Wedding/IMG_1.jpg", []byte("a photo"))
	write(t, dir, "Wedding/IMG_1.jpg.json", []byte("{}"))
	write(t, dir, "myapp/package.json", []byte("{}"))
	write(t, dir, "myapp/assets/icon.png", []byte("an icon"))
	write(t, dir, "Holiday 2019/day1/DSC_1.jpg", exifPhoto("2019:08:01 10:00:00", "d"))
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Apps) != 0 {
		t.Errorf("read as %v", f.Apps)
	}
}

func TestTheLookAndTheCopyDateATakeoutAlike(t *testing.T) {
	t.Parallel()
	dir, _ := unpackedTakeout(t)
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(t.Context(), dir, f, nil, PlanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	looked := map[string]time.Time{}
	for _, file := range plan.Files {
		looked[filepath.Base(file.Path)] = file.Taken
	}
	root := t.TempDir()
	importCard(t, dir, root, false)
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	for _, item := range f.Items {
		hash, _ := hashOf(item.Path)
		p, err := catalog.Photo(Key{hash, "ron"})
		name := filepath.Base(item.Path)
		if err != nil || looked[name].IsZero() || !p.Taken.Equal(looked[name]) {
			t.Errorf("%s: the look says %v, the copy filed %v (%v)", name, looked[name], p.Taken, err)
		}
	}
}
