// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"encoding/binary"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestAFoldersNameSaysItsDate(t *testing.T) {
	for _, c := range []struct {
		folder string
		want   time.Time
		source DateSource
	}{
		{"import/20140217 ipod", day(2014, 2, 17), FromFolderDay},
		{"2014/2014-12-28_wedding/best", day(2014, 12, 28), FromFolderDay},
		{"trip 17.02.2014", day(2014, 2, 17), FromFolderDay},
		{"19620714 honeymoon", day(1962, 7, 14), FromFolderDay},
		{"scans/2014", day(2014, 1, 1), FromFolderYear},
		{"20140217 ipod/2013", day(2013, 1, 1), FromFolderYear},
		{"2014/import", day(2014, 1, 1), FromFolderYear},
		{"03-04-2014", time.Time{}, NoDate},
		{"20141399", time.Time{}, NoDate},
		{"120140217", time.Time{}, NoDate},
		{"2099", time.Time{}, NoDate},
		{"fuji-x100", time.Time{}, NoDate},
	} {
		when, source, _ := folderDate(c.folder)
		if !when.Equal(c.want) || source != c.source {
			t.Errorf("%s: %v %s, want %v %s", c.folder, when, source, c.want, c.source)
		}
	}
}

func TestADayBeforeWordsInANameIsRead(t *testing.T) {
	for name, want := range map[string]time.Time{
		"20141228-wedding-1562.jpg": day(2014, 12, 28),
		"2014-12-28 wedding.jpg":    day(2014, 12, 28),
		"20141228.jpg":              day(2014, 12, 28),
		"20141328-wedding.jpg":      {},
		"201412281.jpg":             {},
	} {
		if when, source, ok := nameDate(name); !when.Equal(want) || ok != (source == FromNameDay) || ok == want.IsZero() {
			t.Errorf("%s: %v %s %v, want %v", name, when, source, ok, want)
		}
	}
}

// saved writes a file last written at noon of its day.
func saved(t *testing.T, dir, name, body string, on time.Time) {
	t.Helper()
	write(t, dir, name, []byte(body))
	noon := time.Date(on.Year(), on.Month(), on.Day(), 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(dir, name), noon, noon); err != nil {
		t.Fatal(err)
	}
}

// undatedFolders are the kinds of folders of photos with no camera's date.
func undatedFolders(t *testing.T) string {
	dir := filepath.Join(t.TempDir(), "archive")
	write(t, dir, "2014/20140217 ipod/IMG_0042.JPG", exifPhoto("2014:02:13 07:38:41", "dated"))
	saved(t, dir, "2014/20140217 ipod/IMG_0039.PNG", "a", day(2014, 2, 7))
	saved(t, dir, "2014/20140217 ipod/IMG_0051.PNG", "b", day(2014, 2, 13))
	saved(t, dir, "wedding/20141228-wedding-1.jpg", "c", day(2017, 8, 3))
	saved(t, dir, "wedding/20141229-wedding-2.jpg", "d", day(2017, 8, 4))
	saved(t, dir, "scans/1998/SCAN_1.jpg", "e", day(2020, 1, 2))
	saved(t, dir, "scans/1998/SCAN_2.jpg", "f", day(2020, 1, 2))
	saved(t, dir, "misc/one.jpg", "g", day(2020, 1, 2))
	saved(t, dir, "misc/two.jpg", "h", day(1970, 1, 1))
	return dir
}

// The look says where each folder's undated photos take their dates from,
// and the copy files them so, each photo by its own.
func TestPhotosWithNoCameraDateTakeOneAsChosen(t *testing.T) {
	proposed := map[string]string{"2014/20140217 ipod": DateFromSaved, "wedding": DateFromName, "scans/1998": DateFromFolder, "misc": DateFromNone}
	for name, c := range map[string]struct {
		asked map[string]string
		want  map[string]string // name → its folder in the library
		dated map[string]int
	}{
		"as proposed": {nil, map[string]string{
			"IMG_0042.JPG": "2014/02", "IMG_0039.PNG": "2014/02", "20141228-wedding-1.jpg": "2014/12",
			"SCAN_1.jpg": "1998/unknown-month", "one.jpg": "undated",
		}, map[string]int{DateFromSaved: 2, DateFromName: 2, DateFromFolder: 2}},
		"as chosen": {map[string]string{"2014/20140217 ipod": DateFromFolder, "wedding": DateFromNone, "scans/1998": "1999-05-06T00:00:00Z", "misc": DateFromSaved}, map[string]string{
			"IMG_0042.JPG": "2014/02", "IMG_0039.PNG": "2014/02", "20141228-wedding-1.jpg": "undated",
			"SCAN_1.jpg": "1999/05", "one.jpg": "2020/01",
		}, map[string]int{DateFromFolder: 2, DateFromSaved: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			f, err := ReadFolder(t.Context(), undatedFolders(t), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer catalog.Close()
			asked := Asked{Dating: c.asked}
			plan, err := PlanImport(t.Context(), f.Root, f, catalog, PlanOptions{Asked: asked, Profile: "ann", Root: root}, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, g := range plan.Groups {
				want := proposed[g.Folder]
				if from, ok := c.asked[g.Folder]; ok {
					want = from
				}
				if g.Dating == nil || g.Dating.From != want || g.Dating.Undated > 2 {
					t.Errorf("%s: %+v, want from %q", g.Folder, g.Dating, want)
				}
			}
			if !maps.Equal(plan.Dated, c.dated) {
				t.Errorf("dated %v, want %v", plan.Dated, c.dated)
			}
			if _, err := Import(t.Context(), f, root, catalog, Options{Profile: "ann"}, ImportOptions{Asked: asked, Fits: func(int64) error { return nil }}, nil); err != nil {
				t.Fatal(err)
			}
			for name, folder := range c.want {
				mustExist(t, filepath.Join(root, "ann", folder, name))
			}
			// The plan counted the years the copy filled.
			years, err := catalog.CountsByYear(nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, y := range plan.Years {
				if years[y.Year] != y.Photos {
					t.Errorf("%q: %d filed, the look said %d", y.Year, years[y.Year], y.Photos)
				}
			}
			// A date the person left out is not taken from the name later.
			if left, err := NamedPhotos(catalog); err != nil || len(left) != 0 {
				t.Errorf("%d photos to date by name again, %v", len(left), err)
			}
			undated, err := catalog.Page(Filter{NoDate: true})
			if err != nil {
				t.Fatal(err)
			}
			only, err := catalog.CountYearOnly(nil)
			if err != nil || len(undated) != years[""]+only {
				t.Errorf("%d among the undated, want %d and %d of a year alone, %v", len(undated), years[""], only, err)
			}
		})
	}
}

func TestASourceOfDatesThatIsNoneIsSaid(t *testing.T) {
	f, err := ReadFolder(t.Context(), undatedFolders(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var bad BadDatingError
	if _, err := PlanImport(t.Context(), f.Root, f, nil, PlanOptions{Asked: Asked{Dating: map[string]string{"misc": "luck"}}}, nil); !errors.As(err, &bad) {
		t.Errorf("a source of dates that is none: %v", err)
	}
	var unknown UnknownGroupError
	if _, err := PlanImport(t.Context(), f.Root, f, nil, PlanOptions{Asked: Asked{Dating: map[string]string{"nowhere": DateFromName}}}, nil); !errors.As(err, &unknown) {
		t.Errorf("a folder that is none: %v", err)
	}
}

// An editor writes a TIFF's directories after its pixels, and what they
// point at.
func TestATIFFSaysItsDateAfterItsPixels(t *testing.T) {
	for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		b := []byte("II")
		if order == binary.BigEndian {
			b = []byte("MM")
		}
		const pixels = 3 << 20
		b = order.AppendUint32(order.AppendUint16(b, 42), 8+pixels)
		b = append(b, bytes.Repeat([]byte{7}, pixels)...)
		at := uint32(len(b))
		entry := func(tag, kind uint16, count, value uint32) {
			b = order.AppendUint16(order.AppendUint16(b, tag), kind)
			b = order.AppendUint32(order.AppendUint32(b, count), value)
		}
		exif := at + 2 + 2*12 + 4
		text := exif + 2 + 2*12 + 4
		b = order.AppendUint16(b, 2)
		entry(0x0110, 2, 5, text+20)
		entry(tagExifIFD, 4, 1, exif)
		b = order.AppendUint32(b, 0)
		b = order.AppendUint16(b, 2)
		entry(tagDateTimeOriginal, 2, 20, text)
		entry(tagFNumber, 5, 1, text+25)
		b = order.AppendUint32(b, 0)
		b = append(b, "2013:04:06 13:51:50\x00X100\x00"...)
		b = order.AppendUint32(order.AppendUint32(b, 28), 10)
		dir := t.TempDir()
		write(t, dir, "DSCF4888.tiff", b)
		path := filepath.Join(dir, "DSCF4888.tiff")
		when, source, ok := cameraDate(path)
		if !ok || source != FromEXIF || !when.Equal(time.Date(2013, 4, 6, 13, 51, 50, 0, time.UTC)) {
			t.Errorf("%v: %v %s %v", order, when, source, ok)
		}
		if camera, shot := CameraOf(path); camera != "X100" || shot.FNumber != 2.8 {
			t.Errorf("%v: camera %q, f/%v", order, camera, shot.FNumber)
		}
	}
}

// A date for all of a folder is for its photos that come in: one the
// library has keeps the date it has there.
func TestOneDateForAllLeavesThePhotosTheLibraryHas(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "scans")
	saved(t, dir, "a.jpg", "a", day(2020, 1, 2))
	root := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	bring := func(asked Asked) Imported {
		t.Helper()
		f, err := ReadFolder(t.Context(), dir, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := PlanImport(t.Context(), dir, f, catalog, PlanOptions{Asked: asked, Profile: "ann", Root: root}, nil)
		if err != nil {
			t.Fatal(err)
		}
		done, err := Import(t.Context(), f, root, catalog, Options{Profile: "ann"}, ImportOptions{Asked: asked, Fits: func(int64) error { return nil }}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Redated != done.Redated || plan.Photos != done.Placed {
			t.Errorf("the look said %d in and %d moved, the copy did %d and %d", plan.Photos, plan.Redated, done.Placed, done.Redated)
		}
		return done
	}
	bring(Asked{Redates: []Redate{{Names: []string{"a.jpg"}, When: day(1985, 6, 7)}}})
	saved(t, dir, "b.jpg", "b", day(2020, 1, 2))
	f, err := ReadFolder(t.Context(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(t.Context(), dir, f, catalog, PlanOptions{Profile: "ann", Root: root}, nil)
	if err != nil || plan.Groups[0].Dating == nil || plan.Groups[0].Dating.Undated != 1 {
		t.Errorf("%+v, %v: want one photo to date, the other being in", plan.Groups[0].Dating, err)
	}
	if done := bring(Asked{Dating: map[string]string{".": "1999-05-06"}}); done.Redated != 0 {
		t.Errorf("%d moved to the date for all", done.Redated)
	}
	mustExist(t, filepath.Join(root, "ann/1985/06/a.jpg"))
	mustExist(t, filepath.Join(root, "ann/1999/05/b.jpg.xmp"))
	if plan, err = PlanImport(t.Context(), dir, f, catalog, PlanOptions{Profile: "ann", Root: root}, nil); err != nil || plan.Groups[0].Dating != nil {
		t.Errorf("%+v, %v: a date asked with every photo in", plan.Groups[0].Dating, err)
	}
}

// 1 January at midnight is both a day in a name and a year alone.
func TestAYearAloneIsAfterItsDays(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for name, source := range map[string]DateSource{"a": FromFolderYear, "b": FromNameDay, "c": FromFolder} {
		if err := c.Put(Photo{Hash: name, Path: name, Name: name, Taken: day(2014, 1, 1), Source: source}); err != nil {
			t.Fatal(err)
		}
	}
	for _, limit := range []int{0, 500} {
		all, err := c.Page(Filter{Year: "2014", Limit: limit})
		if err != nil || len(all) != 3 || all[0].Name != "b" || all[1].Name != "a" || all[2].Name != "c" {
			t.Errorf("limit %d: %v, %v", limit, all, err)
		}
	}
}
