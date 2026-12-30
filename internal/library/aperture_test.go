// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/color"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"howett.net/plist"

	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/progress"
)

// plistOf is an XML property list of a dictionary: its keys and values as
// they are written between <dict> and </dict>.
func plistOf(body string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>` + body + `</dict></plist>`)
}

// apertureVersionFile is a version's record: its uuid, its project's, and
// the date Aperture kept, an instant, with the zone it was taken in.
func apertureVersionFile(uuid, project, date, zone string) []byte {
	return plistOf(`<key>uuid</key><string>` + uuid + `</string>
<key>projectUuid</key><string>` + project + `</string>
<key>imageDate</key><date>` + date + `</date>
<key>imageTimeZoneName</key><string>` + zone + `</string>`)
}

// apertureLibrary is an Aperture 1.5 library as it is laid out: a project
// in a folder, holding a scan with no camera's date (two versions, in an
// album of the project) and a camera's photo, each in a folder of its own
// with its records, thumbnails and previews; the library's albums, its
// hidden files and a project's caches beside them.
func apertureLibrary(t *testing.T) string {
	lib := filepath.Join(t.TempDir(), "Old Library.aplibrary")
	group := "Holidays.approject/2006-04-11 @ 092239 PM - 1.apimportgroup"
	write(t, lib, group+"/SCAN0001/SCAN0001.jpg", []byte("a scan, no date inside"))
	write(t, lib, group+"/SCAN0001/Info.apmaster", plistOf(`<key>name</key><string>SCAN0001</string>`))
	write(t, lib, group+"/SCAN0001/OriginalVersionInfo.apversion", apertureVersionFile("v-scan", "p-holidays", "2006-04-11T20:30:00Z", "Europe/Rome"))
	write(t, lib, group+"/SCAN0001/Version-1.apversion", apertureVersionFile("v-scan-edit", "p-holidays", "2006-04-11T20:30:00Z", "Europe/Rome"))
	write(t, lib, group+"/SCAN0001/SCAN0001.jpg.apfile", plistOf(`<key>name</key><string>SCAN0001.jpg</string>`))
	write(t, lib, group+"/SCAN0001/Thumbnails/SCAN0001.jpg", []byte("Aperture's thumbnail"))
	write(t, lib, group+"/SCAN0001/Previews/SCAN0001.jpg", []byte("Aperture's preview of the edit"))
	write(t, lib, group+"/IMG_0001/IMG_0001.JPG", exifPhoto("2007:12:24 23:30:00", "a camera's photo"))
	write(t, lib, group+"/IMG_0001/Info.apmaster", plistOf(`<key>name</key><string>IMG_0001</string>`))
	write(t, lib, group+"/IMG_0001/OriginalVersionInfo.apversion", apertureVersionFile("v-camera", "p-holidays", "2001-01-01T00:00:00Z", "Europe/Rome"))
	write(t, lib, "Holidays.approject/AP.Thumbnails/0.thumbnails", []byte("a cache Aperture makes again"))
	write(t, lib, ".db-112", []byte("Aperture's database"))
	write(t, lib, "ApertureData.xml", plistOf(`<key>List of Albums</key><array>
<dict><key>AlbumId</key><integer>1</integer><key>AlbumName</key><string>Aperture</string><key>Album Type</key><string>98</string></dict>
<dict><key>AlbumId</key><integer>2</integer><key>AlbumName</key><string>Five stars</string><key>Album Type</key><string>3</string><key>Parent</key><integer>1</integer>
  <key>KeyList</key><array><string>v-scan</string></array></dict>
<dict><key>AlbumId</key><integer>3</integer><key>uuid</key><string>p-holidays</string><key>AlbumName</key><string>Holidays </string><key>Album Type</key><string>4</string><key>Parent</key><integer>1</integer></dict>
<dict><key>AlbumId</key><integer>4</integer><key>AlbumName</key><string>Best/print</string><key>Album Type</key><string>1</string><key>Parent</key><integer>3</integer>
  <key>KeyList</key><array><string>v-scan-edit</string></array></dict>
</array>`))
	return lib
}

func TestAnApertureLibraryIsReadAsApertureKeptIt(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	f, err := ReadFolder(context.Background(), lib, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.Apps, []AppLibrary{{Root: lib, App: Aperture}}) || len(f.Items) != 2 {
		t.Fatalf("apps %q, %d items, want Aperture's 2 photos", f.Apps, len(f.Items))
	}
	scan := f.Items[slices.IndexFunc(f.Items, func(i Item) bool { return strings.HasSuffix(i.Path, "SCAN0001.jpg") })]
	// 20:30 UTC is 22:30 in Rome, in April: the clock where it was taken.
	want := time.Date(2006, 4, 11, 22, 30, 0, 0, time.UTC)
	if !scan.Capture.When.Equal(want) || scan.Capture.Source != FromApp || scan.Capture.Kind() != DateGuessed {
		t.Errorf("scan dated %v by %s (%s), want %v by the app, guessed", scan.Capture.When, scan.Capture.Source, scan.Capture.Kind(), want)
	}
	// The project, and the album of its edit under it; never the app's own
	// smart albums.
	if !slices.Equal(scan.Albums, []string{"Holidays", "Holidays · Best-print"}) {
		t.Errorf("albums %q", scan.Albums)
	}
	for _, kept := range []string{"Previews/SCAN0001.jpg", "Thumbnails/SCAN0001.jpg", ".db-112", "Version-1.apversion"} {
		if !slices.ContainsFunc(f.Kept, func(k KeptFile) bool { return strings.HasSuffix(filepath.ToSlash(k.Path), kept) }) {
			t.Errorf("%s is not kept", kept)
		}
	}
	// Aperture's date for a photo it never dated is no date.
	camera := f.Items[slices.IndexFunc(f.Items, func(i Item) bool { return strings.HasSuffix(i.Path, "IMG_0001.JPG") })]
	if camera.Capture.Source != NoDate {
		t.Errorf("a date of 2001-01-01T00:00:00Z is taken for %s", camera.Capture.Source)
	}
}

func TestALibraryInsideTheFolderIsReadAsAperture(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	pictures := filepath.Dir(lib)
	write(t, pictures, "loose.jpg", exifPhoto("2010:05:01 10:00:00", "a photo beside the library"))
	f, err := ReadFolder(context.Background(), pictures, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.Apps, []AppLibrary{{Root: lib, App: Aperture}}) || len(f.Items) != 3 {
		t.Fatalf("apps %q, %d items, want the library's 2 photos and the loose one", f.Apps, len(f.Items))
	}
	groups, err := classify(f, func(string) bool { return true }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups {
		if g.Kind != Photos {
			t.Errorf("group %s is %s, want photos", g.Folder, g.Kind)
		}
	}
}

func TestAPlainFolderIsNoApertureLibrary(t *testing.T) {
	t.Parallel()
	card := cameraCard(t)
	write(t, card, "ApertureData.xml", plistOf(""))
	if f, _ := ReadFolder(context.Background(), card, nil, nil); len(f.Apps) != 0 {
		t.Errorf("a card with an ApertureData.xml and no project is read as %q", f.Apps)
	}
}

func TestAnApertureLibraryComesInWholeAndKeepsItsFiles(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	root := t.TempDir()
	done := importCard(t, lib, root, false)

	if done.Placed != 2 || len(done.LeftOut) != 0 || done.Kept == 0 {
		t.Fatalf("%+v, want both photos in, none left out, Aperture's files kept", done)
	}
	// The camera's date wins over Aperture's; the scan takes Aperture's.
	mustExist(t, filepath.Join(root, "ron", "2007", "12", "IMG_0001.JPG"))
	scan := filepath.Join(root, "ron", "2006", "04", "SCAN0001.jpg")
	mustExist(t, scan)
	mustExist(t, filepath.Join(root, "ron", "albums", "Holidays · Best-print", "SCAN0001.jpg"))
	mustExist(t, filepath.Join(root, "ron", "albums", "Holidays", "IMG_0001.JPG"))

	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	hash, _ := hashOf(scan)
	p, err := catalog.Photo(Key{hash, "ron"})
	if err != nil || p.Source != FromApp || p.Kind != DateGuessed {
		t.Errorf("the scan is %s, %s (%v), want the app's guessed date", p.Source, p.Kind, err)
	}

	kept := filepath.Join(root, WorkDir, "metadata", filepath.FromSlash(apertureKept(lib)))
	mustExist(t, filepath.Join(kept, "ApertureData.xml"))
	mustExist(t, filepath.Join(kept, ".db-112"))
	mustExist(t, filepath.Join(kept, "Holidays.approject/2006-04-11 @ 092239 PM - 1.apimportgroup/SCAN0001/Previews/SCAN0001.jpg"))
	if exists(filepath.Join(kept, "Holidays.approject/AP.Thumbnails/0.thumbnails")) {
		t.Error("a cache Aperture makes again was kept")
	}
}

func TestPhotosAlreadyInTakeTheirAlbums(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	root := t.TempDir()
	// The camera's photo brought in first from a plain folder, with no album.
	plain := t.TempDir()
	data, err := os.ReadFile(filepath.Join(lib, "Holidays.approject/2006-04-11 @ 092239 PM - 1.apimportgroup/IMG_0001/IMG_0001.JPG"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, plain, "IMG_0001.JPG", data)
	if done := importCard(t, plain, root, false); done.Placed != 1 {
		t.Fatalf("%+v, want the photo in", done)
	}

	done := importCard(t, lib, root, false)
	if done.Placed != 1 || done.InLibrary != 1 {
		t.Fatalf("%+v, want the scan in and the camera's photo known", done)
	}
	mustExist(t, filepath.Join(root, "ron", "albums", "Holidays", "IMG_0001.JPG"))
}

func TestADryRunDatesAsTheCopyDoes(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	f, err := ReadFolder(context.Background(), lib, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), lib, f, nil, PlanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var years []string
	for _, y := range plan.Years {
		years = append(years, y.Year)
	}
	slices.Sort(years)
	if plan.Photos != 2 || !slices.Equal(years, []string{"2006", "2007"}) {
		t.Errorf("%d photos in %q, want 2 in 2006 and 2007", plan.Photos, years)
	}
}

func TestTheFileDateBeatsOnlyAGuess(t *testing.T) {
	t.Parallel()
	app := Capture{When: time.Date(2006, 1, 1, 0, 0, 0, 0, time.UTC), Source: FromApp}
	camera := time.Date(2007, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		known  Capture
		source DateSource
		ok     bool
		want   DateSource
	}{
		{app, FromEXIF, true, FromEXIF}, // the camera's over a guess
		{app, FromName, true, FromApp},  // a guess does not replace a guess
		{app, FromEXIF, false, FromApp}, // nothing read
		{Capture{Source: NoDate}, FromName, true, FromName},
		{Capture{Source: FromGiven}, FromEXIF, true, FromGiven},
	} {
		if got := filedBy(c.known, camera, c.source, c.ok); got.Source != c.want {
			t.Errorf("%s with %s (%v): %s, want %s", c.known.Source, c.source, c.ok, got.Source, c.want)
		}
	}
}

func TestTwoLibrariesOfOneNameKeepApart(t *testing.T) {
	t.Parallel()
	a, b := apertureLibrary(t), apertureLibrary(t)
	write(t, b, "ApertureData.xml", plistOf(`<key>List of Albums</key><array></array>`))
	if apertureKept(a) == apertureKept(b) {
		t.Errorf("both kept in %s", apertureKept(a))
	}
}

func TestAKeptFileThatCannotBeReadIsPassedOver(t *testing.T) {
	t.Parallel()
	// A mode of 0 hides nothing from root, nor on Windows, which keeps no
	// such bits.
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("a file cannot be made unreadable here")
	}
	lib := apertureLibrary(t)
	locked := filepath.Join(lib, ".db-112")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o644)
	done := importCard(t, lib, t.TempDir(), false)
	if done.Placed != 2 || done.Unreadable != 1 {
		t.Errorf("%+v, want both photos in and one file unreadable", done)
	}
}

func TestTwoPhotosOfOneNameAreBothInTheAlbum(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "a/IMG_0001.JPG", []byte("one camera's"))
	write(t, root, "b/IMG_0001.JPG", []byte("another's"))
	album := filepath.Join(root, "albums", "Trip", "IMG_0001.JPG")
	for _, src := range []string{"a", "b", "a"} {
		if _, err := linkInto(filepath.Join(root, src, "IMG_0001.JPG"), album); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(album))
	if len(entries) != 2 {
		t.Errorf("%d in the album, want both photos once", len(entries))
	}
}

func TestApertureMastersAreOneGroup(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	write(t, lib, "Masters/2010/01/01/a.jpg", exifPhoto("2010:01:01 10:00:00", "a"))
	write(t, lib, "Masters/2010/01/02/b.jpg", exifPhoto("2010:01:02 10:00:00", "b"))
	f, err := ReadFolder(context.Background(), lib, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := classify(f, func(string) bool { return true }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, g := range groups {
		names = append(names, g.Folder)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{".", "Holidays.approject"}) {
		t.Errorf("groups %q, want the project and the library", names)
	}
}

// A version's file is read for its own keys only: the same names in its
// EXIF or edits below do not count, and a control character in them, which
// a strict reader refuses, does not lose the photo its date.
func TestAVersionIsReadByItsOwnKeys(t *testing.T) {
	t.Parallel()
	data := plistOf(`<key>RKImageAdjustments</key><array><dict><key>uuid</key><string>an-edit</string></dict></array>
<key>exifProperties</key><dict><key>imageDate</key><date>1999-01-01T00:00:00Z</date><key>Maker</key><string>` + "\x01" + `</string></dict>
<key>isOriginalVersion</key><true/>
<key>uuid</key><string>v-1</string>
<key>projectUuid</key><string>p-1</string>
<key>imageDate</key><date>2005-10-03T11:57:25Z</date>
<key>imageTimeZoneName</key><string>America/Port-au-Prince</string>
<key>name</key><string>Tom &amp; Jerry</string>
<key>mainRating</key><integer>-1</integer>
<key>isFlagged</key><true/>
<key>rotation</key><integer>270</integer>`)
	v, ok := apertureVersionOf(data)
	want := apertureVersion{UUID: "v-1", Project: "p-1", Date: time.Date(2005, 10, 3, 11, 57, 25, 0, time.UTC), Zone: "America/Port-au-Prince",
		Rating: -1, Flagged: true, Rotation: new(270)}
	if !ok || v.Rotation == nil || *v.Rotation != *want.Rotation {
		t.Fatalf("read %+v, %v; want %+v", v, ok, want)
	}
	// Its edits are kept as they are; its EXIF has no place.
	if d := v.described; d == nil || len(d.Adjustments) != 1 || d.Adjustments[0].Inputs["uuid"] != "an-edit" || d.Latitude != nil {
		t.Fatalf("it says %+v", d)
	}
	if v.Rotation, want.Rotation, v.described = nil, nil, nil; v != want {
		t.Fatalf("read %+v; want %+v", v, want)
	}
	if _, ok := apertureVersionOf(data[:len(data)/2]); ok {
		t.Error("a file cut short is read as whole")
	}
}

// An Aperture 2 version's file, as one of a library of 2009 has it (photos in
// .approject folders, every record "version" 74): the same keys as Aperture
// 3's at its top, nested ones of the same names below, a colour label of -1
// beside the rating, and no flag, which Aperture 2 did not have. The rating
// and the rotation are set here; that library's are all 0.
func TestAnAperture2VersionIsReadByItsKeys(t *testing.T) {
	t.Parallel()
	data := plistOf(`<key>RKImageAdjustments</key><array><dict><key>imageOperationDictionary</key><dict>
<key>RKImageOperationClassName</key><string>RKRawDecodeOperation</string><key>RKImageOperationName</key><string>RKRawDecodeOperation</string>
<key>RKRawDecodeOperationRawOptions</key><dict><key>bamt</key><real>1</real></dict></dict>
<key>index</key><integer>0</integer><key>version</key><integer>74</integer></dict></array>
<key>colorLabelIndex</key><integer>-1</integer>
<key>exifProperties</key><dict><key>ImageDate</key><date>2008-07-04T18:34:52Z</date><key>CaptureDayOfMonth</key><real>4</real>
<key>Latitude</key><real>37.4</real><key>Longitude</key><real>-122.1</real></dict>
<key>iptcProperties</key><dict><key>Keywords</key><string>Cars, Racing</string><key>Caption/Abstract</key><string>The &amp; last lap</string></dict>
<key>keywords</key><array><string>Cars</string><string>Racing</string></array>
<key>fileName</key><string>CRW_0001 - 2008-07-04 at 11-34-52.CRW</string>
<key>imageDate</key><date>2008-07-04T18:34:52Z</date>
<key>imageTimeZoneName</key><string>America/Los_Angeles</string>
<key>mainRating</key><integer>%s</integer>
<key>projectUuid</key><string>74ombbeaTDWnbB4jNVeTJQ</string>
<key>rotation</key><integer>90</integer>
<key>uuid</key><string>DAfizze7RJa/pqI8HJdrsg</string>
<key>version</key><integer>74</integer>
<key>versionNumber</key><integer>1</integer>`)
	for rating, want := range map[string]AppMarks{"0": {}, "4": {Favorite: true}, "-1": {Archived: true}} {
		v, ok := apertureVersionOf([]byte(strings.Replace(string(data), "%s", rating, 1)))
		if !ok || v.UUID != "DAfizze7RJa/pqI8HJdrsg" || v.Project != "74ombbeaTDWnbB4jNVeTJQ" || v.Zone != "America/Los_Angeles" ||
			!v.Date.Equal(time.Date(2008, 7, 4, 18, 34, 52, 0, time.UTC)) || v.Rotation == nil || *v.Rotation != 90 || v.Flagged {
			t.Fatalf("rating %s: read %+v, %v", rating, v, ok)
		}
		// What it says beyond its marks, read below its top.
		if d := v.described; d == nil || !slices.Equal(d.Keywords, []string{"Cars", "Racing"}) || d.Caption != "The & last lap" ||
			d.Latitude == nil || *d.Latitude != 37.4 || *d.Longitude != -122.1 || len(d.Adjustments) != 1 ||
			d.Adjustments[0].Name != "RKRawDecodeOperation" || d.Unapplied() {
			t.Fatalf("rating %s: says %+v", rating, d)
		}
		var m apertureMarks
		if m.add(v); m.marks() != want {
			t.Errorf("rating %s: marks %+v, want %+v", rating, m.marks(), want)
		}
	}
}

// An adjustment of an Aperture 2 version's file in that library's shape,
// with the name and settings Aperture 3 keeps for it (no library of
// Aperture 1 or 2 with one was at hand): an exposure of 0 EV changes
// nothing, one of half a stop is kept to be drawn later.
func TestAnAperture2ExposureOf0EVIsNoEdit(t *testing.T) {
	t.Parallel()
	for ev, unapplied := range map[string]bool{"0": false, "0.5": true} {
		v, ok := apertureVersionOf(plistOf(`<key>RKImageAdjustments</key><array><dict><key>imageOperationDictionary</key><dict>
<key>RKImageOperationClassName</key><string>RKExposureOperation</string><key>RKImageOperationName</key><string>RKExposureOperation</string>
<key>inputEV</key><real>` + ev + `</real><key>inputRecoveryEV</key><real>0</real><key>inputBrightness</key><real>0</real><key>inputBias</key><real>0</real></dict>
<key>index</key><integer>1</integer><key>version</key><integer>74</integer></dict></array>
<key>uuid</key><string>v-1</string><key>rotation</key><integer>0</integer>`))
		if d := v.described; !ok || d == nil || len(d.Adjustments) != 1 || d.Unapplied() != unapplied {
			t.Errorf("%s EV: says %+v, %v; want unapplied %v", ev, d, ok, unapplied)
		}
	}
}

// A stop asked for while a library is being read ends the read.
func TestReadingALibraryStops(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadFolder(ctx, apertureLibrary(t), nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("read on after a stop: %v", err)
	}
}

func TestTheKeptFilesAreCountedOnceThePhotosAreIn(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	root := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	folder, err := ReadFolder(context.Background(), lib, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var events []progress.Event
	emit := func(e progress.Event) {
		if e.Stage == progress.Copy || e.Stage == progress.Keep {
			events = append(events, e)
		}
	}
	done, err := Import(context.Background(), folder, root, catalog, Options{Profile: "ron"}, ImportOptions{Fits: func(int64) error { return nil }}, emit)
	if err != nil {
		t.Fatal(err)
	}
	// After the last photo's copy, one before the kept files, then one for each.
	first := slices.IndexFunc(events, func(e progress.Event) bool { return e.Stage == progress.Keep })
	of := len(folder.Kept)
	if first < 0 || of == 0 || done.Kept != of {
		t.Fatalf("no kept file counted: %d of %d kept", done.Kept, of)
	}
	keep := events[first:]
	if len(keep) != of+1 {
		t.Fatalf("%d events after the photos, want %d", len(keep), of+1)
	}
	for i, e := range keep {
		if e.Stage != progress.Keep || e.N != i || e.Of != of {
			t.Fatalf("event %d is %+v, want %s %d of %d", i, e, progress.Keep, i, of)
		}
	}
}

// aperture3Library writes an Aperture 3 library in dir, with the database
// Aperture keeps (its tables cut to the columns read), and beside it a
// camera folder holding one of the originals the library referenced. Its
// name holds what a URI would read otherwise.
func aperture3Library(t *testing.T, dir string) string {
	t.Helper()
	lib := filepath.Join(dir, "aperture #2013 100%.aplibrary")
	imp := "2013/08/15/20130815-130624"
	write(t, lib, "Masters/"+imp+"/DSCF6758.JPG", exifPhoto("2013:08:15 12:00:00", "a managed original"))
	write(t, lib, "Masters/"+imp+"/DSCF6759.CRW", []byte("a managed original of a kind not read"))
	write(t, lib, "Masters/"+imp+"/DSCF6761.JPG", exifPhoto("2013:08:15 12:01:00", "an original put in Aperture's Trash"))
	write(t, lib, "Previews/"+imp+"/v7/DSCF6761.jpg", []byte("its preview"))
	write(t, lib, "Previews/"+imp+"/v1/DSCF6758.jpg", []byte("its preview"))
	write(t, lib, "Previews/"+imp+"/v2/DSCF6758 - Version 2.jpg", []byte("its second version's preview"))
	write(t, lib, "Previews/"+imp+"/v3/DSCF6759.jpg", []byte("the raw's preview"))
	write(t, lib, "Previews/2013/09/01/20130901-100000/v4/DSCF6760.jpg", []byte("a preview, its managed original lost"))
	// The previews of originals elsewhere are their pictures: one is known
	// by its picture too.
	write(t, lib, "Previews/2013/09/02/20130902-100000/v5/DSCF7000.jpg", appPreview(t, 7000, 0, 0, 1, 1))
	write(t, lib, "Previews/2013/09/02/20130902-100000/v6/DSCF7001.jpg", appPreview(t, 7001, 0, 0, 1, 1))
	write(t, lib, "Previews/2013/09/02/20130902-100000/v6/thumb_DSCF7001.jpg", []byte("Aperture's thumbnail"))
	write(t, lib, "Previews/2013/09/03/20130903-100000/v9/other.jpg", []byte("a preview of no version the database knows"))
	write(t, lib, "Masks/g/mask.png", []byte("a brush's mask"))
	referenced := cameraPhoto(t, "2013:09:02 10:00:00", 7000)
	write(t, dir, "fuji-x100/DSCF7000.JPG", referenced)
	if err := os.MkdirAll(filepath.Join(lib, "Database", "apdb"), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", aperture3DB(lib))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// 2013-09-01 10:00 in Rome, as seconds from 2001 (cocoaZero).
	date := time.Date(2013, 9, 1, 8, 0, 0, 0, time.UTC).Sub(cocoaZero).Seconds()
	for _, s := range []string{
		`CREATE TABLE RKAdminData (modelId integer primary key, propertyArea varchar, propertyName varchar, propertyValue varchar)`,
		`INSERT INTO RKAdminData VALUES (4, 'database', 'databaseUuid', 'ccJ7BOZbTBCZE5')`,
		`CREATE TABLE RKFolder (modelId integer primary key, uuid varchar, folderType integer, name varchar, parentFolderUuid varchar, isMagic integer)`,
		`INSERT INTO RKFolder VALUES (1, 'top', 1, 'Projects', '', 1), (2, 'f', 1, '2013', 'top', 0), (3, 'p', 2, 'Trip', 'f', 0)`,
		`CREATE TABLE RKAlbum (modelId integer primary key, uuid varchar, albumType integer, albumSubclass integer, name varchar, folderUuid varchar, isMagic integer)`,
		`INSERT INTO RKAlbum VALUES (1, 'a', 1, 3, 'Best', 'p', 0), (2, 'lastImportAlbum', 1, 3, 'Last Import', 'top', 1)`,
		`CREATE TABLE RKAlbumVersion (modelId integer primary key, versionId integer, albumId integer)`,
		`INSERT INTO RKAlbumVersion VALUES (1, 6, 1), (2, 6, 2)`,
		`CREATE TABLE RKMaster (modelId integer primary key, uuid varchar, fileName varchar, imagePath varchar, fileIsReference integer, fileSize integer, imageDate timestamp)`,
		fmt.Sprintf(`INSERT INTO RKMaster VALUES
			(1, 'm1', 'DSCF6758.JPG', '`+imp+`/DSCF6758.JPG', 0, 0, 0),
			(2, 'm2', 'DSCF6759.CRW', '`+imp+`/DSCF6759.CRW', 0, 0, 0),
			(3, 'm3', 'DSCF6760.JPG', '2013/09/01/20130901-100000/DSCF6760.JPG', 0, 0, 0),
			(4, 'm4', 'DSCF7000.JPG', 'Users/someone/Pictures/fuji x100/DSCF7000.JPG', 1, %d, 0),
			(5, 'm5', 'DSCF7001.JPG', 'Users/someone/Pictures/fuji x100/DSCF7001.JPG', 1, 0, 0),
			(6, 'm6', 'DSCF6761.JPG', '`+imp+`/DSCF6761.JPG', 0, 0, 0)`, len(referenced)),
		// The managed original's version a person saw has four stars, a
		// quarter turn clockwise and a crop; the lost original's is
		// flagged, the referenced one's has five stars; the gone one's is
		// rejected, and turned too.
		`CREATE TABLE RKVersion (modelId integer primary key, uuid varchar, masterUuid varchar, projectUuid varchar, imageDate timestamp, imageTimeZoneName varchar, isOriginal integer, versionNumber integer, isInTrash integer,
			mainRating integer, isFlagged integer, rotation integer, masterWidth integer, masterHeight integer, exifLatitude decimal, exifLongitude decimal)`,
		fmt.Sprintf(`INSERT INTO RKVersion VALUES
			(1, 'v1', 'm1', 'p', 0, '', 1, 1, 0, 0, 0, 90, 100, 50, NULL, NULL),
			(2, 'v2', 'm1', 'p', 0, '', 0, 2, 0, 4, 0, 90, 100, 50, 38.1, 13.36),
			(3, 'v3', 'm2', 'p', 0, '', 1, 1, 0, 0, 0, 0, 100, 50, NULL, NULL),
			(4, 'v4', 'm3', 'p', %f, 'Europe/Rome', 1, 1, 0, 0, 1, 0, 100, 50, 0, 0),
			(5, 'v5', 'm4', 'p', 0, '', 1, 1, 0, 5, 0, 0, 100, 50, NULL, NULL),
			(6, 'v6', 'm5', 'p', 0, '', 1, 1, 0, -1, 0, 270, 100, 50, NULL, NULL),
			(7, 'v7', 'm6', 'p', 0, '', 1, 1, 1, 5, 0, 0, 100, 50, NULL, NULL)`, date),
		// The version a person saw has two keywords and a place; its
		// title, caption and byline are beside the database.
		`CREATE TABLE RKKeyword (modelId integer primary key, uuid varchar, name varchar, parentId integer)`,
		`INSERT INTO RKKeyword VALUES (1, 'k1', 'Personal', NULL), (2, 'k2', 'Family', 1), (3, 'k3', 'Beach', 1)`,
		`CREATE TABLE RKKeywordForVersion (modelId integer primary key, versionId integer, keywordId integer)`,
		`INSERT INTO RKKeywordForVersion VALUES (1, 2, 2), (2, 2, 3)`,
		`CREATE TABLE RKPlaceForVersion (modelId integer primary key, versionId integer, placeId integer)`,
		`INSERT INTO RKPlaceForVersion VALUES (1, 2, 1), (2, 2, 3)`,
		`CREATE TABLE RKImageAdjustment (modelId integer primary key, uuid varchar, name varchar, versionUuid varchar, maskUuid varchar, adjIndex integer, isEnabled integer, data blob, dbVersion integer)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	// A crop of 40 by 20 px, 10 from the left and 5 from the bottom; the
	// raw decoding beside it is none of the photo's edits.
	if _, err := db.Exec(`INSERT INTO RKImageAdjustment (name, versionUuid, isEnabled, data) VALUES
		('RKCropOperation', 'v2', 1, ?), ('RKRawDecodeOperation', 'v2', 1, x'00')`, apertureCropData(t, 10, 5, 40, 20)); err != nil {
		t.Fatal(err)
	}
	props, err := sql.Open("sqlite", aperture3Properties(lib))
	if err != nil {
		t.Fatal(err)
	}
	defer props.Close()
	for _, s := range []string{
		`CREATE TABLE RKIptcProperty (modelId integer primary key, versionId integer, propertyKey varchar, stringId integer)`,
		`INSERT INTO RKIptcProperty VALUES (1, 2, 'ObjectName', 1), (2, 2, 'Caption/Abstract', 2), (3, 2, 'Byline', 3), (4, 2, 'Keywords', 4)`,
		`CREATE TABLE RKUniqueString (modelId integer primary key, stringProperty varchar)`,
		`INSERT INTO RKUniqueString VALUES (1, 'Dawn'), (2, 'Swimming before breakfast'), (3, 'Someone'), (4, 'Beach, Sea')`,
		`CREATE TABLE RKPlace (modelId integer primary key, uuid varchar, defaultName varchar, type integer)`,
		`INSERT INTO RKPlace VALUES (1, 'pl1', 'Italia', 1), (3, 'pl3', 'Sicilia', 2)`,
	} {
		if _, err := props.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return lib
}

// A file of the original's name is the original only when Aperture would
// say so: of its size, or, its size other, taken at the same second (a
// photo edited elsewhere). Another camera's photo of that name is not: the
// preview of the original lost comes in.
func TestAnOriginalIsKnownByItsSizeOrDate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lib := aperture3Library(t, dir)
	db, err := sql.Open("sqlite", aperture3DB(lib))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// 10:00 in Rome on 3 September 2013, the two originals' date.
	at := time.Date(2013, 9, 3, 8, 0, 0, 0, time.UTC).Sub(cocoaZero).Seconds()
	for _, s := range []string{
		fmt.Sprintf(`INSERT INTO RKMaster VALUES (7, 'm7', 'DSCF0001.JPG', 'x/DSCF0001.JPG', 1, 1000, %[1]f), (8, 'm8', 'DSCF0002.JPG', 'x/DSCF0002.JPG', 1, 1000, %[1]f)`, at),
		`INSERT INTO RKVersion VALUES (8, 'v10', 'm7', 'p', 0, 'Europe/Rome', 1, 1, 0, 0, 0, 0, 100, 50, NULL, NULL), (9, 'v11', 'm8', 'p', 0, 'Europe/Rome', 1, 1, 0, 0, 0, 0, 100, 50, NULL, NULL)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	write(t, lib, "Previews/2013/09/03/20130903-100000/v10/DSCF0001.jpg", []byte("the preview of a photo lost"))
	write(t, lib, "Previews/2013/09/03/20130903-100000/v11/DSCF0002.jpg", appPreview(t, 2, 0, 0, 1, 1))
	write(t, dir, "other-camera/DSCF0001.JPG", exifPhoto("2015:01:01 09:00:00", "another camera's photo of the same name"))
	write(t, dir, "edited/DSCF0002.JPG", cameraPhoto(t, "2013:09:03 10:00:00", 2))
	// Of the same name, size and date, another picture is no original.
	write(t, lib, "Previews/2013/09/03/20130903-100000/v10/DSCF0001.jpg", appPreview(t, 1, 0, 0, 1, 1))
	write(t, dir, "twin/DSCF0001.JPG", cameraPhoto(t, "2013:09:03 10:00:00", 9))
	folder, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	in := func(path string) bool {
		return slices.ContainsFunc(folder.Items, func(i Item) bool { return strings.HasSuffix(filepath.ToSlash(i.Path), path) })
	}
	if !in("v10/DSCF0001.jpg") || !in("other-camera/DSCF0001.JPG") {
		t.Error("a photo of the same name, size and date other, kept out the preview of the original lost")
	}
	if in("v11/DSCF0002.jpg") || !in("edited/DSCF0002.JPG") {
		t.Error("the original, edited elsewhere and taken at the same second, did not keep its preview out")
	}
}

// apertureCropData is a crop's data as Aperture 3 keeps it: its inputs, in
// px from the bottom left corner, in a keyed archive.
func apertureCropData(t *testing.T, x, y, w, h float64) []byte {
	t.Helper()
	data, err := plist.Marshal(map[string]any{
		"$archiver": "NSKeyedArchiver", "$version": 100000, "$top": map[string]any{"root": plist.UID(1)},
		"$objects": []any{"$null",
			map[string]any{"NS.keys": []any{plist.UID(2), plist.UID(3)}, "NS.objects": []any{plist.UID(4), true}},
			"inputKeys", "enabled",
			map[string]any{"NS.keys": []any{plist.UID(5), plist.UID(6), plist.UID(7), plist.UID(8)}, "NS.objects": []any{x, y, w, h}},
			"inputXOrigin", "inputYOrigin", "inputWidth", "inputHeight",
		},
	}, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// An Aperture 3 library is read as its database says: its originals from
// Masters, dated and in their albums, and the preview of a version whose
// original is nowhere in the folder as the only copy of the photo. An
// original referenced from the camera folder beside the library comes in
// from there, its preview kept with the library's other files. Chosen
// itself, the library has its referenced originals outside: their previews
// come in.
func TestAnAperture3LibraryIsReadByItsDatabase(t *testing.T) {
	t.Parallel()
	for _, whole := range []bool{false, true} {
		t.Run(fmt.Sprint("the library itself: ", whole), func(t *testing.T) {
			dir := t.TempDir()
			lib := aperture3Library(t, dir)
			if whole {
				dir = lib
			}
			folder, err := ReadFolder(context.Background(), dir, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			items := map[string]Item{}
			for _, item := range folder.Items {
				items[filepath.ToSlash(relativeTo(lib, item.Path))] = item
			}
			want := []string{"Masters/2013/08/15/20130815-130624/DSCF6758.JPG", "Previews/2013/09/01/20130901-100000/v4/DSCF6760.jpg", "Previews/2013/09/02/20130902-100000/v6/DSCF7001.jpg"}
			if whole {
				want = append(want, "Previews/2013/09/02/20130902-100000/v5/DSCF7000.jpg")
			} else {
				want = append(want, "../fuji-x100/DSCF7000.JPG")
			}
			if len(items) != len(want) {
				t.Errorf("items %v, want %v", slices.Collect(maps.Keys(items)), want)
			}
			for _, w := range want {
				if _, ok := items[w]; !ok {
					t.Errorf("%s did not come in", w)
				}
			}
			lost := items["Previews/2013/09/01/20130901-100000/v4/DSCF6760.jpg"]
			if lost.Capture.Source != FromApp || lost.Capture.Local(Options{}.location()).Format(time.DateTime) != "2013-09-01 10:00:00" {
				t.Errorf("the lost original's preview dated %+v, want Aperture's, 10:00 in Rome", lost.Capture)
			}
			if got := items["Previews/2013/09/02/20130902-100000/v6/DSCF7001.jpg"].Albums; !slices.Equal(got, []string{"2013 · Trip · Best", "2013 · Trip"}) {
				t.Errorf("albums %v, want the album a person made and the project, under their folder, not Aperture's own", got)
			}
			// The managed original: four stars, and turned and cropped by an
			// edit; the previews, drawn so already, only their heart or
			// their rejection.
			managed := items["Masters/2013/08/15/20130815-130624/DSCF6758.JPG"].dated()
			cropped, err := edit.Onto("{}", edit.Look{X: -0.2, Y: 0.2, W: 0.4, H: 0.4, Aspect: 2}, 3)
			if err != nil {
				t.Fatal(err)
			}
			if want := (AppMarks{Favorite: true, Edit: cropped}); managed.Marks != want {
				t.Errorf("the managed original's marks %+v, want %+v", managed.Marks, want)
			}
			// What its version says beyond them, its crop drawn.
			if d := managed.described; d == nil || d.Title != "Dawn" || d.Caption != "Swimming before breakfast" ||
				!slices.Equal(d.Keywords, []string{"Beach", "Family", "Sea"}) || d.Place != "Sicilia, Italia" ||
				d.Latitude == nil || *d.Latitude != 38.1 || *d.Longitude != 13.36 || d.Fields["Byline"] != "Someone" ||
				len(d.Adjustments) != 2 || d.Adjustments[0].Inputs["inputWidth"] != 40.0 || !d.Applied || d.Unapplied() {
				t.Errorf("the managed original says %+v", d)
			}
			// Aperture's 0, 0 is no place.
			if d := items["Previews/2013/09/01/20130901-100000/v4/DSCF6760.jpg"].described; d != nil && d.Latitude != nil {
				t.Errorf("the lost original's preview is placed at %v, %v", *d.Latitude, *d.Longitude)
			}
			// The referenced original takes its heart beside the library, or
			// else its preview.
			referenced := "../fuji-x100/DSCF7000.JPG"
			if whole {
				referenced = "Previews/2013/09/02/20130902-100000/v5/DSCF7000.jpg"
			}
			for path, want := range map[string]AppMarks{
				"Previews/2013/09/01/20130901-100000/v4/DSCF6760.jpg": {Favorite: true},
				"Previews/2013/09/02/20130902-100000/v6/DSCF7001.jpg": {Archived: true},
				referenced: {Favorite: true},
			} {
				if got := items[path].dated().Marks; got != want {
					t.Errorf("%s: marks %+v, want %+v", path, got, want)
				}
			}
			for _, kept := range []string{"v1/DSCF6758.jpg", "v3/DSCF6759.jpg", "Masters/2013/08/15/20130815-130624/DSCF6761.JPG", "v7/DSCF6761.jpg", "thumb_DSCF7001.jpg", "v9/other.jpg", "DSCF6759.CRW", "mask.png", "Library.apdb"} {
				if !slices.ContainsFunc(folder.Kept, func(k KeptFile) bool { return strings.HasSuffix(filepath.ToSlash(k.Path), kept) }) {
					t.Errorf("%s not kept with the library", kept)
				}
			}
			look, err := LookAt(context.Background(), dir, folder, nil, PlanOptions{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := look.Plan(Asked{})
			if err != nil {
				t.Fatal(err)
			}
			var group ImportGroup
			for _, g := range plan.Groups {
				if g.Mark == Aperture {
					group = g
				}
			}
			previews := 2
			if whole {
				previews = 3
			}
			if group.Kind != Photos || !group.In || group.OnlyHere != previews {
				t.Errorf("the library's group %+v, want Aperture's photos, in, %d only copies", group, previews)
			}
			if plan.Photos != len(want) {
				t.Errorf("%d photos, want %d", plan.Photos, len(want))
			}
			if plan.Hearts != 3 || plan.Archived != 1 || plan.Turned != 0 || plan.Edited != 1 {
				t.Errorf("the plan says %d hearts, %d archived, %d turned, %d edited; want 3, 1, 0, 1", plan.Hearts, plan.Archived, plan.Turned, plan.Edited)
			}
			root := t.TempDir()
			catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer catalog.Close()
			done, err := Import(context.Background(), folder, root, catalog, Options{Profile: "ron"}, ImportOptions{Fits: func(int64) error { return nil }}, nil)
			if err != nil || done.Placed != len(want) {
				t.Errorf("copied %d, %v; want %d", done.Placed, err, len(want))
			}
			hash, _ := hashOf(filepath.Join(lib, "Masters/2013/08/15/20130815-130624/DSCF6758.JPG"))
			value, _, err := catalog.EditOf(Key{hash, "ron"}, "")
			if p, _ := catalog.Photo(Key{hash, "ron"}); err != nil || !p.Favorite || value != cropped {
				t.Errorf("in the library the managed original has a heart %v, the edit %s (%v); want a heart, %s", p.Favorite, value, err, cropped)
			}
			if d, err := catalog.DescribedOf(Key{hash, "ron"}); err != nil || d.Title != "Dawn" || len(d.Keywords) != 3 || len(d.Adjustments) != 2 {
				t.Errorf("in the library the managed original says %+v, %v", d, err)
			}
			// A search finds it by them.
			page, err := catalog.Page(Filter{})
			if i := slices.IndexFunc(page, func(p Photo) bool { return p.Hash == hash }); err != nil || i < 0 || page[i].Words != "Dawn Swimming before breakfast Sicilia, Italia Beach Family Sea" {
				t.Errorf("listed with words %v", err)
			}
		})
	}
}

// An Aperture 3 library whose database does not read is still read: its
// Masters as photos with no record, its previews kept, the rest of the
// folder as ever.
func TestAnAperture3LibraryWithADamagedDatabase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lib := aperture3Library(t, dir)
	write(t, lib, "Database/apdb/Library.apdb", []byte("not a database"))
	folder, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range folder.Items {
		got = append(got, filepath.ToSlash(relativeTo(dir, item.Path)))
	}
	slices.Sort(got)
	want := []string{
		path.Join(filepath.Base(lib), "Masters/2013/08/15/20130815-130624/DSCF6758.JPG"),
		path.Join(filepath.Base(lib), "Masters/2013/08/15/20130815-130624/DSCF6761.JPG"),
		"fuji-x100/DSCF7000.JPG",
	}
	if !slices.Equal(got, want) {
		t.Errorf("items %v, want %v", got, want)
	}
	if len(folder.Apps) != 1 || !slices.ContainsFunc(folder.Kept, func(k KeptFile) bool { return strings.HasSuffix(k.Path, "DSCF7001.jpg") }) {
		t.Errorf("apps %v, the previews not kept with the library", folder.Apps)
	}
}

// iPhoto from 9.3 and Photos 1 keep their library in Aperture 3's
// database: one is read as Aperture's is, and named by its own app.
func TestAnIPhotoLibraryIsReadAsAperture3s(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"iPhoto Library.photolibrary", "Photos Library.photoslibrary"} {
		dir := t.TempDir()
		lib := filepath.Join(dir, name)
		if err := os.Rename(aperture3Library(t, dir), lib); err != nil {
			t.Fatal(err)
		}
		folder, err := ReadFolder(context.Background(), dir, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		app := appleLibraries[filepath.Ext(name)]
		if !slices.Equal(folder.Apps, []AppLibrary{{Root: lib, App: app}}) {
			t.Errorf("%s: apps %v", name, folder.Apps)
		}
		var got []string
		for _, item := range folder.Items {
			got = append(got, filepath.ToSlash(relativeTo(lib, item.Path)))
		}
		slices.Sort(got)
		// As TestAnAperture3LibraryIsReadByItsDatabase: the original its
		// records know, the previews of those lost, one found outside.
		want := []string{"../fuji-x100/DSCF7000.JPG", "Masters/2013/08/15/20130815-130624/DSCF6758.JPG", "Previews/2013/09/01/20130901-100000/v4/DSCF6760.jpg", "Previews/2013/09/02/20130902-100000/v6/DSCF7001.jpg"}
		if !slices.Equal(got, want) {
			t.Errorf("%s: items %v, want %v", name, got, want)
		}
		into := map[string]string{"iPhoto": "iphoto/", "Apple Photos": "apple-photos/"}[app]
		if !slices.ContainsFunc(folder.Kept, func(k KeptFile) bool { return strings.HasPrefix(k.As, into+name+"-") }) {
			t.Errorf("%s: its own files not kept under %s", name, into)
		}
	}
}

// An Aperture 1 or 2 photo comes in with what its versions say: a heart
// for three stars, the turn of the version a person saw counted from the
// file's own orientation; one rejected, archived. A version that says
// nothing of them gives none.
func TestAperturePhotosComeInWithTheirMarks(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	group := "Holidays.approject/2006-04-11 @ 092239 PM - 1.apimportgroup"
	version := func(uuid, marks string) []byte {
		return plistOf(`<key>uuid</key><string>` + uuid + `</string><key>projectUuid</key><string>p-holidays</string><key>imageDate</key><date>2006-04-11T20:30:00Z</date>` + marks)
	}
	write(t, lib, group+"/SCAN0001/OriginalVersionInfo.apversion", version("v-scan", `<key>rotation</key><integer>0</integer>`))
	write(t, lib, group+"/SCAN0001/Version-1.apversion", version("v-scan-edit", `<key>mainRating</key><integer>3</integer><key>rotation</key><integer>90</integer>`))
	write(t, lib, group+"/IMG_0001/OriginalVersionInfo.apversion", version("v-camera", `<key>mainRating</key><integer>-1</integer>`))

	f, err := ReadFolder(context.Background(), lib, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), lib, f, nil, PlanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Hearts != 1 || plan.Archived != 1 || plan.Turned != 1 || plan.Edited != 0 {
		t.Errorf("the plan says %d hearts, %d archived, %d turned, %d edited; want 1, 1, 1, 0", plan.Hearts, plan.Archived, plan.Turned, plan.Edited)
	}
	root := t.TempDir()
	importCard(t, lib, root, false)
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	for name, want := range map[string]Photo{
		"2006/04/SCAN0001.jpg": {Favorite: true, Turn: 3}, // a quarter clockwise
		"2007/12/IMG_0001.JPG": {Archived: true},
	} {
		hash, _ := hashOf(filepath.Join(root, "ron", name))
		p, err := catalog.Photo(Key{hash, "ron"})
		if err != nil || p.Favorite != want.Favorite || p.Archived != want.Archived || p.Turn != want.Turn {
			t.Errorf("%s: heart %v, archived %v, turn %d (%v); want %+v", name, p.Favorite, p.Archived, p.Turn, err, want)
		}
	}
	// The heart is noted for the phones as one given here.
	var noted int
	if err := catalog.db.QueryRow(`SELECT COUNT(*) FROM marks WHERE state = ? AND value = 1`, string(Favorite)).Scan(&noted); err != nil || noted != 1 {
		t.Errorf("%d hearts noted (%v), want 1", noted, err)
	}
}

// Aperture's adjustments are an edit's tools (apertureLook), on a picture of
// 100 by 50 px, Partly when one on is none an edit has.
func TestApertureAdjustmentsAreDrawnWhenAnEditCan(t *testing.T) {
	t.Parallel()
	crop := func(x, y, w, h float64) Adjustment {
		return Adjustment{Name: "RKCropOperation", On: true, Inputs: map[string]any{"inputXOrigin": x, "inputYOrigin": y, "inputWidth": w, "inputHeight": h}}
	}
	tilt := Adjustment{Name: "RKStraightenCropOperation", On: true, Inputs: map[string]any{"inputRotation": 2.3}}
	exposure := func(inputs map[string]any) Adjustment {
		return Adjustment{Name: "RKExposureOperation", On: true, Inputs: inputs}
	}
	raw := Adjustment{Name: "RKRawDecodeOperation", On: true}
	mixer := func(kind uint64, r, g, b float32) Adjustment {
		return Adjustment{Name: "RKChannelMixerOperation", On: true, Inputs: map[string]any{"inputType": kind, "inputRValue": r, "inputGValue": g, "inputBValue": b}}
	}
	// 2.3° anticlockwise is -5 half degrees; the largest 2:1 frame it keeps.
	sin, cos := math.Sin(2.3*math.Pi/180), math.Cos(2.3*math.Pi/180)
	k := 50 / (100*sin + 50*cos)
	// A crop after it is of the whole tilted picture, centred along the tilt.
	bw, bh := 100*cos+50*sin, 100*sin+50*cos
	dx, dy := 30+10-bw/2, bh/2-20-10
	s5, c5 := math.Sincos(math.Pi / 360 * -5)
	cropped := edit.Look{X: -0.2, Y: 0.2, W: 0.4, H: 0.4, Aspect: 2}
	whole := edit.Look{W: 1, H: 1, Aspect: 2}
	// with is a look, changed.
	with := func(l edit.Look, change func(l *edit.Look)) *edit.Look { change(&l); return &l }
	partly := func(l *edit.Look) { l.Partly = true }
	on := func(name string, inputs map[string]any) Adjustment {
		return Adjustment{Name: name, On: true, Inputs: inputs}
	}
	for _, c := range []struct {
		name        string
		adjustments []Adjustment
		want        *edit.Look
	}{
		{"none", nil, nil},
		{"only the raw decoded", []Adjustment{raw}, nil},
		{"a crop, from the bottom left", []Adjustment{raw, crop(10, 5, 40, 20)}, &cropped},
		{"a crop past the picture's edge", []Adjustment{crop(70, 5, 40, 20)}, with(whole, partly)},
		{"a crop turned off", []Adjustment{{Name: "RKCropOperation", Inputs: map[string]any{"inputWidth": 10.0}}}, nil},
		{"straightened", []Adjustment{tilt}, &edit.Look{W: k, H: k, Aspect: 2, Angle: -5}},
		{"straightened, then cropped", []Adjustment{tilt, crop(30, 20, 20, 20)},
			&edit.Look{X: (c5*dx + s5*dy) / 100, Y: (-s5*dx + c5*dy) / 50, W: 0.2, H: 0.4, Aspect: 2, Angle: -5}},
		{"cropped, then straightened", []Adjustment{crop(10, 5, 40, 20), tilt}, with(cropped, partly)},
		{"a stop brighter", []Adjustment{exposure(map[string]any{"inputEV": 1.0, "inputRecoveryEV": 0.0, "inputBrightness": 0.0})}, with(whole, func(l *edit.Look) { l.Exposure = 25 })},
		{"brighter and recovered", []Adjustment{exposure(map[string]any{"inputEV": 1.0, "inputRecoveryEV": 0.5})}, with(whole, func(l *edit.Look) { l.Exposure = 19 })},
		{"a brush, and a crop", []Adjustment{crop(10, 5, 40, 20), on("DGGNGDodgeOperation", map[string]any{"inputExposure": 0.8})}, with(cropped, partly)},
		{"curves that do not read", []Adjustment{on("RKCurvesOperation", nil)}, with(whole, partly)},
		{"tones that are no numbers", []Adjustment{exposure(map[string]any{"inputBias": "dark", "inputBrightness": true}), on("RKEnhanceOperation", map[string]any{"inputContrast": math.Inf(1)}),
			on("RKShadowHighlightOperation", map[string]any{"inputMidtoneContrast": math.NaN()})}, with(whole, partly)},
		{"a setting that is no number", []Adjustment{exposure(map[string]any{"inputEV": "bright"})}, with(whole, partly)},
		{"more vivid, sharper", []Adjustment{on("RKEnhanceOperation", map[string]any{"inputSaturation": 1.0, "inputVibrancy": 0.2, "inputDefinition": 0.1}), on("RKProSharpenOperation", map[string]any{"inputSharpness": 0.5})},
			with(whole, func(l *edit.Look) { l.Vibrance, l.Clarity, l.Sharpen = 20, 20, 20 })},
		{"less saturated", []Adjustment{on("RKEnhanceOperation", map[string]any{"inputSaturation": 0.5})}, with(whole, func(l *edit.Look) { l.BlackWhite = 45 })},
		{"a tint wheel", []Adjustment{on("RKEnhanceOperation", map[string]any{"inputSaturation": 1.0, "inputGrayUOffset": 0.1})}, with(whole, partly)},
		{"shadows and a vignette", []Adjustment{on("RKShadowHighlightOperation", map[string]any{"inputShadowAmount": 20.0}), on("RKVignetteOperation", map[string]any{"inputIntensity": 0.5, "inputRadius": 1.0})},
			with(whole, func(l *edit.Look) { l.Shadows, l.Vignette, l.Exposure = 15, 30, -2 })},
		{"cooler, by its temperature", []Adjustment{on("RKWhiteBalanceOperation", map[string]any{"inputTemperature": 4000.0, "inputTint": 10.0})}, with(whole, func(l *edit.Look) { l.Warmth, l.Tint = -51, 15 })},
		{"a white balance of its own", []Adjustment{on("RKWhiteBalanceOperation", map[string]any{"inputTemperature": 5000.0, "inputIsDefaults": true, "inputColorType": uint64(2)})}, nil},
		// As Aperture keeps them, in single precision.
		{"0 EV alone", []Adjustment{exposure(map[string]any{"inputEV": float32(0), "inputRecoveryEV": float32(0), "inputBrightness": float32(0), "inputBias": float32(0)})}, nil},
		{"opened and not moved", []Adjustment{on("RKShadowHighlightOperation", map[string]any{"inputShadowAmount": 0.0}), on("RKCurvesOperation", curvesOf(nil)),
			on("RKColorOperation", map[string]any{"inputRedsHueShift": 0.0, "inputRedsHueBase": 120.0}), on("RKRetouchOperation", map[string]any{"inputStrokes": []any{}})}, nil},
		{"black and white, its white balance gone with the colours", []Adjustment{mixer(6, 29.9, 58.7, 11.4), on("RKWhiteBalanceOperation", map[string]any{"inputTemperature": 4000.0})},
			with(whole, func(l *edit.Look) { l.Mix = [3]float64{0.299, 0.587, 0.114} })},
		{"another mix", []Adjustment{mixer(5, 29.9, 58.7, 11.4)}, with(whole, partly)},
		{"black and white of nothing", []Adjustment{mixer(6, 0, 0, 0)}, with(whole, partly)},
	} {
		got := apertureLook(c.adjustments, 100, 50)
		if got == nil || c.want == nil {
			if got != c.want {
				t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
			}
			continue
		}
		// The frame and the mix near, the rest the same.
		g, w := *got, *c.want
		if math.Abs(g.X-w.X)+math.Abs(g.Y-w.Y)+math.Abs(g.W-w.W)+math.Abs(g.H-w.H)+math.Abs(g.Mix[0]-w.Mix[0])+math.Abs(g.Mix[1]-w.Mix[1])+math.Abs(g.Mix[2]-w.Mix[2]) < 1e-6 {
			g.X, g.Y, g.W, g.H, g.Mix = w.X, w.Y, w.W, w.H, w.Mix
		}
		if g != w {
			t.Errorf("%s: %+v, want %+v", c.name, *got, w)
		}
	}
	// On a master of no size known nothing is framed.
	if got := apertureLook([]Adjustment{crop(10, 5, 40, 20)}, 0, 0); got == nil || *got != (edit.Look{W: 1, H: 1, Partly: true}) {
		t.Errorf("no size: %+v", got)
	}
}

// curvesOf is a curves' inputs, straight but for the points given by channel.
func curvesOf(points map[string][][2]float64) map[string]any {
	inputs := map[string]any{"gamma": 1 / 2.2}
	for _, channel := range []string{"RGB", "red", "green", "blue"} {
		list := []any{}
		at := points[channel]
		if at == nil {
			at = [][2]float64{{0, 0}, {1, 1}}
		}
		// Its last point is past the picture's white.
		for _, p := range append(at, [2]float64{5, 5}) {
			list = append(list, map[string]any{"x": p[0], "y": p[1], "editable": false})
		}
		inputs[channel+"CurvePoints"] = list
	}
	return inputs
}

// What Aperture did to each channel alone is one edit's curves, in its order:
// its curves, each channel's before that of all, then its levels, of light
// encoded by 1/2.2; the first point of an even stretch is no end.
func TestApertureTonesAreCurves(t *testing.T) {
	t.Parallel()
	levels := map[string]any{}
	for _, channel := range []string{"RGB", "Red", "Green", "Blue"} {
		for i, at := range []string{"Black", "Shadow", "Mid", "Hilight", "White"} {
			levels["input"+at+"Src"+channel], levels["input"+at+"Dst"+channel] = float64(i)/4, float64(i)/4
		}
	}
	levels["inputWhiteSrcRGB"], levels["inputHilightSrcRGB"], levels["inputMidSrcRGB"], levels["inputShadowSrcRGB"] = 0.8, 0.6, 0.4, 0.2
	curves := curvesOf(map[string][][2]float64{"RGB": {{0, 0}, {0.1, 0}, {0.9, 1}}, "blue": {{0, 0.2}, {1, 1}}})
	look := apertureLook([]Adjustment{{Name: "RKCurvesOperation", On: true, Inputs: curves}, {Name: "RKLevelsOperation", On: true, Inputs: levels}}, 100, 50)
	if look == nil || look.Partly {
		t.Fatalf("%+v", look)
	}
	data, err := edit.Onto("{}", *look, 0)
	if err != nil {
		t.Fatal(err)
	}
	e, err := edit.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 256, 1))
	for x := range 256 {
		img.SetNRGBA(x, 0, color.NRGBA{uint8(x), uint8(x), uint8(x), 255})
	}
	got := edit.Draw(img, e)
	to := func(x float64) float64 { return math.Pow(edit.Linear(x), 1/2.2) }
	from := func(y float64) float64 { return 255 * edit.Encoded(math.Pow(min(max(y, 0), 1), 2.2)) }
	for x := range 256 {
		all := min(max((to(float64(x)/255)-0.1)/0.8, 0), 1)
		grey, blue := from(all/0.8), from((0.2+0.8*to(float64(x)/255)-0.1)/0.8/0.8)
		c := got.NRGBAAt(x, 0)
		if math.Abs(float64(c.R)-grey) > 3 || c.R != c.G || math.Abs(float64(c.B)-blue) > 4 {
			t.Fatalf("%d is %v, want %.0f and blue %.0f", x, c, grey, blue)
		}
	}
}

// A photo of an Aperture library met first as a plain file beside it takes
// the marks of the library's copy, its twin.
func TestATwinGivesItsMarks(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	pictures := filepath.Dir(lib)
	group := "Holidays.approject/2006-04-11 @ 092239 PM - 1.apimportgroup"
	write(t, lib, group+"/IMG_0001/OriginalVersionInfo.apversion", plistOf(`<key>uuid</key><string>v-camera</string><key>mainRating</key><integer>-1</integer>`))
	data, err := os.ReadFile(filepath.Join(lib, group, "IMG_0001/IMG_0001.JPG"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, pictures, "A camera/IMG_0001.JPG", data)

	f, err := ReadFolder(context.Background(), pictures, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.Items[0].Path, "A camera") {
		t.Fatalf("the plain file is not met first: %s", f.Items[0].Path)
	}
	plan, err := PlanImport(context.Background(), pictures, f, nil, PlanOptions{}, nil)
	if err != nil || plan.Archived != 1 || plan.Twins != 1 {
		t.Errorf("the plan says %d archived of %d twins (%v), want 1 of 1", plan.Archived, plan.Twins, err)
	}
	root := t.TempDir()
	importCard(t, pictures, root, false)
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	hash, _ := hashOf(filepath.Join(pictures, "A camera/IMG_0001.JPG"))
	if p, err := catalog.Photo(Key{hash, "ron"}); err != nil || !p.Archived {
		t.Errorf("the photo is archived %v (%v), want archived by its twin", p.Archived, err)
	}
}

// oriented is a JPEG of the EXIF orientation o.
func oriented(t *testing.T, o uint16) []byte {
	t.Helper()
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(o), byte(o >> 8), 0, 0, 0, 0, 0, 0}
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	body := jpegOf(t, scene(1, 48, 32, 0, 0, 1, 1), 80)
	out := []byte{0xff, 0xd8, 0xff, 0xe1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)}
	return append(append(out, app1...), body[2:]...)
}

// Aperture's adjustments are of the picture as the camera wrote it, before
// its EXIF orientation, and its rotation counts that orientation: on a file
// turned upright by it, the frame turns with the picture and only the
// person's turn is left (measured on a library of 2013: a crop as long as
// the sensor on a photo shown upright).
func TestApertureAdjustmentsAreOfTheFileBeforeItsOrientation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "plain.jpg", oriented(t, 1))
	write(t, dir, "upright.jpg", oriented(t, 8)) // shown a quarter anticlockwise
	look := edit.Look{X: 0.1, Y: -0.05, W: 0.5, H: 0.6, Aspect: 1.5, Angle: 3}
	for _, c := range []struct {
		file     string
		rotation int
		want     edit.Look
		turn     int
	}{
		{"plain.jpg", 0, look, 0},
		{"plain.jpg", 270, look, 1},
		{"upright.jpg", 270, look.Turned(3), 0},
		{"upright.jpg", 0, look.Turned(3), 3},
	} {
		m := apertureMarks{rotation: new(c.rotation), look: &look}
		got, turn, ok := m.drawnOn(filepath.Join(dir, c.file))
		if !ok || got == nil || *got != c.want || turn != c.turn {
			t.Errorf("%s, rotated %d: %+v, turned %d (%v); want %+v, %d", c.file, c.rotation, got, turn, ok, c.want, c.turn)
		}
	}
}
