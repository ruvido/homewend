// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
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
	f, err := ReadFolder(lib)
	if err != nil {
		t.Fatal(err)
	}
	if f.App != Aperture || len(f.Items) != 2 {
		t.Fatalf("app %q, %d items, want Aperture's 2 photos", f.App, len(f.Items))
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
		if !slices.ContainsFunc(f.Others, func(p string) bool { return strings.HasSuffix(p, kept) }) {
			t.Errorf("%s is not among the others", kept)
		}
	}
}

func TestAPlainFolderIsNoApertureLibrary(t *testing.T) {
	card := cameraCard(t)
	write(t, card, "ApertureData.xml", plistOf(""))
	if f, _ := ReadFolder(card); f.App != "" {
		t.Errorf("a card with an ApertureData.xml and no project is read as %q", f.App)
	}
}

func TestAnApertureLibraryComesInWholeAndKeepsItsFiles(t *testing.T) {
	lib := apertureLibrary(t)
	root := t.TempDir()
	done := importCard(t, lib, root, false)

	if done.Placed != 2 || len(done.LeftOut) != 0 {
		t.Fatalf("%+v, want both photos in, none left out", done)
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

	kept := filepath.Join(root, WorkDir, "metadata", "aperture", "Old Library.aplibrary")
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
	f, err := ReadFolder(lib)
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
		{Capture{}, FromEXIF, true, FromEXIF},
		{Capture{Source: FromGiven}, FromEXIF, true, FromGiven},
	} {
		if got := filedBy(c.known, camera, c.source, c.ok); got.Source != c.want {
			t.Errorf("%s with %s (%v): %s, want %s", c.known.Source, c.source, c.ok, got.Source, c.want)
		}
	}
}
