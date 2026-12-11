// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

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
	lib := apertureLibrary(t)
	f, err := ReadFolder(context.Background(), lib, nil)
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
	lib := apertureLibrary(t)
	pictures := filepath.Dir(lib)
	write(t, pictures, "loose.jpg", exifPhoto("2010:05:01 10:00:00", "a photo beside the library"))
	f, err := ReadFolder(context.Background(), pictures, nil)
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
	card := cameraCard(t)
	write(t, card, "ApertureData.xml", plistOf(""))
	if f, _ := ReadFolder(context.Background(), card, nil); len(f.Apps) != 0 {
		t.Errorf("a card with an ApertureData.xml and no project is read as %q", f.Apps)
	}
}

func TestAnApertureLibraryComesInWholeAndKeepsItsFiles(t *testing.T) {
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
	lib := apertureLibrary(t)
	f, err := ReadFolder(context.Background(), lib, nil)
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
	a, b := apertureLibrary(t), apertureLibrary(t)
	write(t, b, "ApertureData.xml", plistOf(`<key>List of Albums</key><array></array>`))
	if apertureKept(a) == apertureKept(b) {
		t.Errorf("both kept in %s", apertureKept(a))
	}
}

func TestAKeptFileThatCannotBeReadIsPassedOver(t *testing.T) {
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
	lib := apertureLibrary(t)
	write(t, lib, "Masters/2010/01/01/a.jpg", exifPhoto("2010:01:01 10:00:00", "a"))
	write(t, lib, "Masters/2010/01/02/b.jpg", exifPhoto("2010:01:02 10:00:00", "b"))
	f, err := ReadFolder(context.Background(), lib, nil)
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
	data := plistOf(`<key>RKImageAdjustments</key><array><dict><key>uuid</key><string>an-edit</string></dict></array>
<key>exifProperties</key><dict><key>imageDate</key><date>1999-01-01T00:00:00Z</date><key>Maker</key><string>` + "\x01" + `</string></dict>
<key>isOriginalVersion</key><true/>
<key>uuid</key><string>v-1</string>
<key>projectUuid</key><string>p-1</string>
<key>imageDate</key><date>2005-10-03T11:57:25Z</date>
<key>imageTimeZoneName</key><string>America/Port-au-Prince</string>
<key>name</key><string>Tom &amp; Jerry</string>`)
	v, ok := apertureVersionOf(data)
	want := apertureVersion{UUID: "v-1", Project: "p-1", Date: time.Date(2005, 10, 3, 11, 57, 25, 0, time.UTC), Zone: "America/Port-au-Prince"}
	if !ok || v != want {
		t.Fatalf("read %+v, %v; want %+v", v, ok, want)
	}
	if _, ok := apertureVersionOf(data[:len(data)/2]); ok {
		t.Error("a file cut short is read as whole")
	}
}

// A stop asked for while a library is being read ends the read.
func TestReadingALibraryStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadFolder(ctx, apertureLibrary(t), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("read on after a stop: %v", err)
	}
}

func TestTheKeptFilesAreCountedOnceThePhotosAreIn(t *testing.T) {
	lib := apertureLibrary(t)
	root := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	folder, err := ReadFolder(context.Background(), lib, nil)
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

// An Aperture 3 library, as two real ones are laid out: originals by the
// time of their import in Masters, a preview of each version in Previews,
// in a folder of that version, beside Aperture's thumbnails and faces; the
// originals of some lost.
func aperture3Library(t *testing.T, dir string) string {
	lib := filepath.Join(dir, "aperture-2013.aplibrary")
	imp := "2013/08/15/20130815-130624"
	write(t, lib, "Masters/"+imp+"/DSCF6758.JPG", exifPhoto("2013:08:15 12:00:00", "an original"))
	write(t, lib, "Masters/"+imp+"/DSCF6759.CRW", []byte("an original of a kind not read"))
	write(t, lib, "Previews/"+imp+"/v1/DSCF6758.jpg", []byte("a preview of an original"))
	write(t, lib, "Previews/"+imp+"/v2/DSCF6758 - Version 2.jpg", []byte("a preview of its second version"))
	write(t, lib, "Previews/"+imp+"/v3/DSCF6759.jpg", []byte("a preview of that original"))
	write(t, lib, "Previews/"+imp+"/v4/DSCF6760.jpg", []byte("a preview, its original lost"))
	write(t, lib, "Previews/"+imp+"/v4/thumb_DSCF6760.jpg", []byte("Aperture's thumbnail"))
	write(t, lib, "Previews/"+imp+"/v4/thumb_DSCF6760_face0.jpg", []byte("a face Aperture found"))
	write(t, lib, "Previews/2013/09/01/20130901-100000/v5/DSCF6758.jpg", []byte("another import's photo of the same name, its original lost"))
	write(t, lib, "Masks/g/mask.png", []byte("a brush's mask"))
	write(t, lib, "Database/apdb/Library.apdb", []byte("Aperture's database"))
	return lib
}

// The previews of an Aperture 3 library whose original is in its Masters
// stay out, as copies; those whose original is lost are the only copy and
// come in, unless the library is chosen out. Its thumbnails, faces and masks
// are no photos. The library chosen itself, or a folder holding it, alike.
func TestAnApertureLibrarysOnlyPreviewsComeIn(t *testing.T) {
	for _, whole := range []bool{false, true} {
		t.Run(fmt.Sprint("the library itself: ", whole), func(t *testing.T) {
			dir := t.TempDir()
			lib := aperture3Library(t, dir)
			if whole {
				dir = lib
			}
			folder, err := ReadFolder(context.Background(), dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(folder.Items) != 6 {
				t.Errorf("%d items, want the original and the five previews", len(folder.Items))
			}
			look, err := LookAt(context.Background(), dir, folder, nil, PlanOptions{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := look.Plan(Asked{})
			if err != nil {
				t.Fatal(err)
			}
			at := relativeTo(dir, lib)
			var previews ImportGroup
			for _, g := range plan.Groups {
				if g.Folder == at {
					previews = g
				}
			}
			if previews.Kind != Previews || previews.Mark != Aperture || previews.In || previews.Originals != 3 || previews.OnlyHere != 2 {
				t.Fatalf("the library's group %+v, want Aperture's previews, 3 with their original, 2 the only copy", previews)
			}
			only := map[string]bool{}
			for _, f := range plan.Files {
				if f.Only {
					only[path.Base(f.Path)] = f.In
				}
			}
			if len(only) != 2 || !only["DSCF6760.jpg"] || !only["DSCF6758.jpg"] {
				t.Errorf("only copies %v, want the lost originals' previews, in", only)
			}
			if plan.Photos != 3 {
				t.Errorf("%d photos, want the original and the two only copies", plan.Photos)
			}
			if len(plan.LeftOut) != 1 || plan.LeftOut[0].Files != 3 {
				t.Errorf("left out %+v, want the 3 previews with an original", plan.LeftOut)
			}
			// Chosen out, none of it; ticked, all of it; picked, those picked.
			for _, c := range []struct {
				choice Choice
				photos int
			}{
				{Choice{Out: []string{at}}, 1},
				{Choice{In: []string{at}}, 6},
				{Choice{Out: []string{at}, Pick: []string{path.Join(at, "Previews/2013/08/15/20130815-130624/v1/DSCF6758.jpg")}}, 2},
			} {
				if plan, err := look.Plan(Asked{Choice: &c.choice}); err != nil || plan.Photos != c.photos {
					t.Errorf("%+v: %d photos, %v; want %d", c.choice, plan.Photos, err, c.photos)
				}
			}
			// The copy brings what the look said.
			root := t.TempDir()
			catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer catalog.Close()
			done, err := Import(context.Background(), folder, root, catalog, Options{Profile: "ron"}, ImportOptions{Fits: func(int64) error { return nil }}, nil)
			if err != nil || done.Placed != 3 {
				t.Errorf("copied %d, %v; want 3", done.Placed, err)
			}
		})
	}
}
