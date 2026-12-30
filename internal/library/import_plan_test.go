// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// exifPhoto is the smallest file the date reader takes for a camera's JPEG:
// an EXIF block whose DateTimeOriginal is when, then bytes of its own.
func exifPhoto(when, body string) []byte {
	tiff := "II*\x00\x08\x00\x00\x00" + // little-endian TIFF, first IFD at 8
		"\x01\x00" + // one entry
		"\x03\x90\x02\x00\x14\x00\x00\x00\x1a\x00\x00\x00" + // DateTimeOriginal, ASCII, 20 bytes, at 26
		"\x00\x00\x00\x00" + // no next IFD
		when + "\x00"
	return []byte("\xff\xd8\xff\xe1\x00\x40Exif\x00\x00" + tiff + body)
}

// What a camera's card read on a Mac holds, measured 09/11: the photos under
// DCIM, the camera's own files beside them, and the Mac's in hidden folders.
func cameraCard(t *testing.T) string {
	card := t.TempDir()
	write(t, card, "DCIM/100_FUJI/DSCF0001.JPG", exifPhoto("2026:08:15 18:23:12", "one"))
	write(t, card, "DCIM/100_FUJI/DSCF0002.JPG", exifPhoto("2018:01:01 00:01:36", "two"))
	write(t, card, "DCIM/100_FUJI/DSCF0003.MOV", []byte("a video, no date the reader knows"))
	write(t, card, "DCIM/100_FUJI/._DSCF0001.JPG", []byte("the Mac's twin of a photo"))
	write(t, card, ".Spotlight-V100/Store-V2/store.db", []byte("the Mac's index"))
	write(t, card, "FWUP0013.DAT", []byte("firmware"))
	write(t, card, "FFDB/FFXFER.DAT", []byte("the camera's database"))
	return card
}

func TestAFolderListsItsMediaAndWhatElseIsThere(t *testing.T) {
	t.Parallel()
	card := cameraCard(t)
	folder, err := ReadFolder(context.Background(), card, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(folder.Items) != 3 {
		t.Errorf("%d photos and videos, want 3: %v", len(folder.Items), folder.Items)
	}
	want := []string{filepath.Join(card, "FFDB", "FFXFER.DAT"), filepath.Join(card, "FWUP0013.DAT")}
	if len(folder.Others) != len(want) || folder.Others[0] != want[0] || folder.Others[1] != want[1] {
		t.Errorf("others %v, want %v: the system's files are no one's", folder.Others, want)
	}
}

func TestThePlanCountsByYearAndFindsWhatIsAlreadyThere(t *testing.T) {
	t.Parallel()
	card := cameraCard(t)
	// The library already holds the photo of 2026, under another name.
	lib := t.TempDir()
	write(t, lib, "2026/08/renamed.jpg", []byte("the library's file"))
	catalog, err := OpenCatalog(filepath.Join(lib, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	hash, err := hashOf(filepath.Join(card, "DCIM", "100_FUJI", "DSCF0001.JPG"))
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.Put(Photo{Hash: hash, Path: "2026/08/renamed.jpg", Name: "renamed.jpg"}); err != nil {
		t.Fatal(err)
	}
	// And the card holds one photo twice.
	write(t, card, "DCIM/101_FUJI/DSCF0002.JPG", exifPhoto("2018:01:01 00:01:36", "two"))

	folder, err := ReadFolder(context.Background(), card, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), card, folder, catalog, PlanOptions{Root: lib}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.InLibrary != 1 {
		t.Errorf("%d already in the library, want 1: found by content, not name", plan.InLibrary)
	}
	if plan.Twins != 1 {
		t.Errorf("%d twins, want 1", plan.Twins)
	}
	if plan.Photos != 1 || plan.Videos != 1 {
		t.Errorf("%d photos and %d videos to copy, want 1 and 1", plan.Photos, plan.Videos)
	}
	// Each year with its months; the undated have none.
	want := []ImportYear{{Year: "2018", Photos: 1, Months: []ImportMonth{{Month: 1, Photos: 1}}}, {Year: "", Videos: 1}}
	if !reflect.DeepEqual(plan.Years, want) {
		t.Errorf("years %+v, want %+v: newest first, the undated last", plan.Years, want)
	}
	if len(plan.Others) != 2 || plan.Others[0].Name != "FFDB/" || plan.Others[1].Name != "FWUP0013.DAT" {
		t.Errorf("others %+v, want FFDB/ and FWUP0013.DAT, as at the card's top", plan.Others)
	}
}

func TestAnEmptyLibraryTakesEverything(t *testing.T) {
	t.Parallel()
	card := cameraCard(t)
	folder, err := ReadFolder(context.Background(), card, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), card, folder, nil, PlanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Photos != 2 || plan.Videos != 1 || plan.InLibrary != 0 {
		t.Errorf("plan %+v, want 2 photos, 1 video, none in the library", plan)
	}
}

// A card with one damaged file still says what the rest holds.
func TestAFileThatCannotBeReadIsPassedOver(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	if runtime.GOOS == "windows" {
		t.Skip("a mode takes no one's reading away")
	}
	card := cameraCard(t)
	locked := filepath.Join(card, "DCIM", "100_FUJI", "DSCF0009.JPG")
	write(t, card, "DCIM/100_FUJI/DSCF0009.JPG", exifPhoto("2026:08:16 10:00:00", "nine"))
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o644) })

	folder, err := ReadFolder(context.Background(), card, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), card, folder, nil, PlanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Unreadable != 1 || plan.Photos != 2 || plan.Videos != 1 {
		t.Errorf("plan %+v, want 1 unreadable and the other 3 counted", plan)
	}
}

// A folder copied out of a Takeout is not read by Takeout's rules: a folder
// named for a year is not a date.
func TestAFolderNameIsNotADate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "Photos from 2019/IMG_1.jpg", []byte("no camera date"))
	folder, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// With no camera's date it is unsure, and comes in when ticked.
	choice := &Choice{In: []string{"Photos from 2019"}}
	plan, err := PlanImport(context.Background(), dir, folder, nil, PlanOptions{Asked: Asked{Choice: choice}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Years) != 1 || plan.Years[0].Year != "" {
		t.Errorf("years %+v, want only the undated", plan.Years)
	}
}

// Looking at the library before an import writes nothing into it.
func TestTheCatalogIsOnlyRead(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "catalog.db")
	catalog, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.Put(Photo{Hash: "h", Path: "2026/08/a.jpg", Name: "a.jpg"}); err != nil {
		t.Fatal(err)
	}
	catalog.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	look, err := OpenCatalogReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, known, err := look.PathOf(Key{Hash: "h"}); err != nil || !known {
		t.Errorf("known %v, %v: the photo should be found", known, err)
	}
	if err := look.Put(Photo{Hash: "x", Path: "x", Name: "x"}); err == nil {
		t.Error("a write went through a catalog opened to read")
	}
	look.Close()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the catalog changed while it was only looked at")
	}
	for _, beside := range []string{"-shm", "-wal", "-journal"} {
		if _, err := os.Stat(path + beside); err == nil {
			t.Errorf("%s left beside the catalog by a look", beside)
		}
	}
}

// A second look at the same card, with dates given, reads no file again: a
// file's content is taken from the first look while it has not changed.
// The files are listed with their camera's dates.
func TestASecondLookReadsNothingAgain(t *testing.T) {
	t.Parallel()
	card := cameraCard(t)
	folder, err := ReadFolder(context.Background(), card, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	hashes := Hashes{}
	plan, err := PlanImport(context.Background(), card, folder, nil, PlanOptions{Hashes: hashes}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(hashes) != 3 || len(plan.Files) != 3 {
		t.Fatalf("%d read, %d listed; want the 3 photos and video", len(hashes), len(plan.Files))
	}
	one := ImportFile{Path: "DCIM/100_FUJI/DSCF0001.JPG", Taken: time.Date(2026, 8, 15, 18, 23, 12, 0, time.UTC)}
	if !slices.ContainsFunc(plan.Files, func(f ImportFile) bool { return f.Path == one.Path && f.Taken.Equal(one.Taken) }) {
		t.Errorf("files %+v, want %+v among them", plan.Files, one)
	}
	// The library holds what the first look said one file is: the second
	// look finds it there without reading the file.
	path := filepath.Join(card, "DCIM", "100_FUJI", "DSCF0001.JPG")
	known := hashes[path]
	known.hash, known.guessed = "said by the first look", false
	hashes[path] = known
	lib := t.TempDir()
	write(t, lib, "2026/08/DSCF0001.JPG", []byte("the library's file"))
	catalog, err := OpenCatalog(filepath.Join(lib, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	if err := catalog.Put(Photo{Hash: known.hash, Path: "2026/08/DSCF0001.JPG", Name: "DSCF0001.JPG"}); err != nil {
		t.Fatal(err)
	}
	plan, err = PlanImport(context.Background(), card, folder, catalog, PlanOptions{Hashes: hashes, Root: lib}, nil)
	if err != nil || plan.InLibrary != 1 {
		t.Errorf("second look: %d in the library, %v; want the one the first look read", plan.InLibrary, err)
	}
}

// What stays out is named ten at most; the rest are counted.
func TestWhatStaysOutIsNamedTenAtMost(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for i := range 12 {
		write(t, dir, fmt.Sprintf("doc%02d.pdf", i), []byte("not a photo"))
	}
	folder, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), dir, folder, nil, PlanOptions{}, nil)
	if err != nil || len(plan.Others) != MaxOthers || plan.OthersMore != 2 || plan.OtherFiles != 12 {
		t.Errorf("%d named, %d more, %d files, %v; want %d, 2 and all 12", len(plan.Others), plan.OthersMore, plan.OtherFiles, err, MaxOthers)
	}
}

// A look reads whole only the files that could be a photo of the library:
// of a size one has. One of the library's name and size is taken for it
// unread, two files of the folder of a size for twins by their ends; both
// are said estimated.
func TestALookReadsOnlyWhatCouldBeAnother(t *testing.T) {
	t.Parallel()
	card := t.TempDir()
	write(t, card, "DCIM/alone.jpg", exifPhoto("2026:08:15 18:23:12", "a photo no other is"))
	write(t, card, "DCIM/in.jpg", exifPhoto("2026:08:16 10:00:00", "in the library"))
	write(t, card, "DCIM/same-size.jpg", exifPhoto("2026:08:17 10:00:00", "of a library size"))
	write(t, card, "DCIM/twin-1.jpg", exifPhoto("2026:08:18 10:00:00", "twice"))
	write(t, card, "DCIM/twin-2.jpg", exifPhoto("2026:08:18 10:00:00", "twice"))
	lib := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(lib, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	size := func(name string) int64 {
		info, err := os.Stat(filepath.Join(card, "DCIM", name))
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	for _, p := range []Photo{
		{Hash: "in-hash", Path: "2026/08/in.jpg", Name: "in.jpg", Bytes: size("in.jpg")},
		{Hash: "other-hash", Path: "2026/08/other.jpg", Name: "other.jpg", Bytes: size("same-size.jpg")},
	} {
		write(t, lib, p.Path, []byte("the library's file"))
		if err := catalog.Put(p); err != nil {
			t.Fatal(err)
		}
	}
	folder, err := ReadFolder(context.Background(), card, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	hashes := Hashes{}
	plan, err := PlanImport(context.Background(), card, folder, catalog, PlanOptions{Root: lib, Hashes: hashes}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]reading{"alone.jpg": readNone, "in.jpg": readNone, "same-size.jpg": readWhole, "twin-1.jpg": readEnds, "twin-2.jpg": readEnds} {
		k := hashes[filepath.Join(card, "DCIM", name)]
		read := readNone
		switch {
		case strings.HasPrefix(k.hash, "ends:"):
			read = readEnds
		case k.hash != "" && !k.guessed:
			read = readWhole
		}
		if read != want {
			t.Errorf("%s read %d, want %d", name, read, want)
		}
	}
	if plan.InLibrary != 1 || plan.Estimated != 2 || plan.Twins != 1 || plan.Photos != 3 {
		t.Errorf("in %d, estimated %d, twins %d, to copy %d; want 1, 2, 1, 3", plan.InLibrary, plan.Estimated, plan.Twins, plan.Photos)
	}
	// A file not read whole is no content to show a thumbnail by.
	if hash, ok := hashes.Hash(filepath.Join(card, "DCIM", "in.jpg")); !ok || hash != "" {
		t.Errorf("a guess given as content: %q %v", hash, ok)
	}
}

// What a look guessed is not kept for the next: after the copy, a look
// again, as for dates given, finds the photos in the library.
func TestALookAfterTheCopyFindsThePhotosIn(t *testing.T) {
	t.Parallel()
	card := cameraCard(t)
	root := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	folder, err := ReadFolder(context.Background(), card, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	hashes := Hashes{}
	opt := PlanOptions{Profile: "ron", Root: root, Hashes: hashes}
	if _, err := PlanImport(context.Background(), card, folder, catalog, opt, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(context.Background(), folder, root, catalog, Options{Profile: "ron"}, ImportOptions{Hashes: hashes, Fits: func(int64) error { return nil }}, nil); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), card, folder, catalog, opt, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.InLibrary != 3 || plan.Photos+plan.Videos != 0 {
		t.Errorf("after the copy: %d in, %d to copy; want 3 and none", plan.InLibrary, plan.Photos+plan.Videos)
	}
}

// A camera's photo whose picture was glanced at first, its name matching an
// app's preview, still has its camera's date: a folder of them is photos,
// not unsure.
func TestAGlancedPhotoKeepsItsCameraDate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "fuji-x100/DSCF0001.JPG", exifPhoto("2012:06:07 11:49:05", "one"))
	path := filepath.Join(dir, "fuji-x100", "DSCF0001.JPG")
	h := Hashes{}
	h.keepGlance(sight{path: path, original: true}, glance{}, false)
	facts, err := h.facts(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, source, _ := h.dateOf(path); !facts.dated || source != FromEXIF {
		t.Fatalf("dated %v, from %q after a glance; want its camera's date", facts.dated, source)
	}
}
