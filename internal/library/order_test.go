// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"image"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"howett.net/plist"

	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/progress"
)

// adjusted is an adjustment's data as Aperture 3 keeps it: its inputs, in a
// keyed archive.
func adjusted(t *testing.T, inputs map[string]float64) []byte {
	t.Helper()
	objects := []any{"$null", nil, "inputKeys", nil}
	var keys, values []any
	for _, name := range slices.Sorted(maps.Keys(inputs)) {
		keys, values = append(keys, plist.UID(len(objects))), append(values, inputs[name])
		objects = append(objects, name)
	}
	objects[1] = map[string]any{"NS.keys": []any{plist.UID(2)}, "NS.objects": []any{plist.UID(3)}}
	objects[3] = map[string]any{"NS.keys": keys, "NS.objects": values}
	data, err := plist.Marshal(map[string]any{"$archiver": "NSKeyedArchiver", "$version": 100000,
		"$top": map[string]any{"root": plist.UID(1)}, "$objects": objects}, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// drawnPreview is Aperture's preview of the photo of seed, looking as l.
func drawnPreview(t *testing.T, seed int, l edit.Look) []byte {
	t.Helper()
	img, err := drawnAs(scene(seed, 192, 128, 0, 0, 1, 1), l, 0)
	if err != nil {
		t.Fatal(err)
	}
	return jpegOf(t, img, 90)
}

// exposedBy is a look a third of a stop or more brighter.
func exposedBy(ev float64) edit.Look {
	return *apertureLook([]Adjustment{{Name: "RKExposureOperation", On: true, Inputs: map[string]any{"inputEV": ev}}}, 192, 128)
}

// originalsApart are an Aperture library whose originals are all elsewhere, in the
// camera's folder, each hearted, with a keyword and in the project's album:
//
//	DSCF7100  exposed: an edit draws it
//	DSCF7101  exposed, and dodged with a brush: it stays beside its original
//	DSCF7102  as it came, and turned
//	DSCF7103  two versions: the one shown exposed as DSCF7100, the other,
//	          whose preview is met first, much more: it stays beside
//	DSCF7104  exposed, Aperture's preview much darker than that
//	MVI_7105  a film, of which Aperture has a reference movie
//	DSCF7106  a photo twice in the camera's folder, under two names, both of
//	          which Aperture knew
//	DSCF7107  whose file has its preview's very name
//	DSCF7108  two versions: the one shown nothing like the photo, the other
//	          as it came
//	DSCF7109  straightened by a hair, less than an edit tilts
//	DSCF7110  turned, and with no keyword: Aperture said no word of it
//	DSCF7111  which Aperture knew twice, plain by its name, and hearted as
//	          f0178240.jpg, as a recovered card names it, which is nowhere
func originalsApart(t *testing.T) (library, camera string) {
	t.Helper()
	library, camera = t.TempDir(), t.TempDir()
	lib := aperture3Library(t, library)
	os.RemoveAll(filepath.Join(library, "fuji-x100"))
	// Of the fixture's own, only the managed original is left.
	os.RemoveAll(filepath.Join(lib, "Previews/2013"))
	db, err := sql.Open("sqlite", aperture3DB(lib))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO RKKeyword VALUES (9, 'k9', 'Harbour', NULL)`)
	version := 100
	add := func(master int, id string, original bool, rotation int, preview []byte, name string, adjustments map[string]map[string]float64) {
		version++
		exec(`INSERT INTO RKVersion VALUES (?, ?, ?, 'p', ?, 'GMT', ?, ?, 0, 5, 0, ?, 192, 128, NULL, NULL)`,
			version, id, fmt.Sprint("o", master), float64(400000000+master), original, version, rotation)
		if master != 7110 {
			exec(`INSERT INTO RKKeywordForVersion VALUES (?, ?, 9)`, version, version)
		}
		for name, inputs := range adjustments {
			exec(`INSERT INTO RKImageAdjustment (name, versionUuid, isEnabled, data) VALUES (?, ?, 1, ?)`, name, id, adjusted(t, inputs))
		}
		write(t, lib, "Previews/2013/09/05/20130905-100000/"+id+"/"+name, preview)
	}
	photo := func(n int) []byte {
		data := cameraPhoto(t, cocoaTime(float64(400000000+n)).Format("2006:01:02 15:04:05"), n)
		write(t, camera, fmt.Sprintf("fuji/DSCF%d.JPG", n), data)
		return data
	}
	master := func(n int, name string, size int) {
		exec(`INSERT INTO RKMaster VALUES (?, ?, ?, ?, 1, ?, ?)`, n, fmt.Sprint("o", n), name, "x/"+name, size, float64(400000000+n))
	}
	for n := 7100; n < 7105; n++ {
		master(n, fmt.Sprintf("DSCF%d.JPG", n), len(photo(n)))
	}
	brighter := map[string]map[string]float64{"RKExposureOperation": {"inputEV": 1}}
	add(7100, "w7100", true, 0, drawnPreview(t, 7100, exposedBy(1)), "DSCF7100.jpg", brighter)
	add(7101, "w7101", true, 0, drawnPreview(t, 7101, exposedBy(1)), "DSCF7101.jpg",
		map[string]map[string]float64{"RKExposureOperation": {"inputEV": 1}, "DGGNGDodgeOperation": {"inputExposure": 0.8}})
	add(7102, "w7102", true, 90, drawnPreview(t, 7102, edit.Whole), "DSCF7102.jpg", nil)
	add(7103, "w7103", false, 0, drawnPreview(t, 7103, exposedBy(1)), "DSCF7103.jpg", brighter)
	add(7103, "a7103", true, 0, drawnPreview(t, 7103, exposedBy(2.5)), "DSCF7103.jpg", map[string]map[string]float64{"RKExposureOperation": {"inputEV": 2.5}})
	add(7104, "w7104", true, 0, drawnPreview(t, 7104, exposedBy(-0.6)), "DSCF7104.jpg", brighter)
	twin := photo(7106)
	write(t, camera, "fuji/DSCF7106 1.JPG", twin)
	master(7106, "DSCF7106.JPG", len(twin))
	exec(`INSERT INTO RKMaster VALUES (7116, 'o7116', 'DSCF7106 1.JPG', 'x', 1, ?, ?)`, len(twin), float64(400000000+7106))
	add(7106, "w7106", true, 0, drawnPreview(t, 7106, edit.Whole), "DSCF7106.jpg", nil)
	add(7116, "w7116", true, 0, append(drawnPreview(t, 7106, edit.Whole), 0), "DSCF7106 1.jpg", nil)
	small := cameraPhoto(t, cocoaTime(400007107).Format("2006:01:02 15:04:05"), 7107)
	write(t, camera, "fuji/DSCF7107.jpg", small)
	master(7107, "DSCF7107.jpg", len(small))
	add(7107, "w7107", true, 0, drawnPreview(t, 7107, exposedBy(1)), "DSCF7107.jpg", brighter)
	master(7108, "DSCF7108.JPG", len(photo(7108)))
	add(7108, "w7108", false, 0, drawnPreview(t, 9999, edit.Whole), "DSCF7108.jpg", map[string]map[string]float64{"DGGNGBurnOperation": {"inputExposure": 1}})
	add(7108, "b7108", true, 0, drawnPreview(t, 7108, edit.Whole), "DSCF7108.jpg", nil)
	master(7109, "DSCF7109.JPG", len(photo(7109)))
	add(7109, "w7109", true, 0, drawnPreview(t, 7109, edit.Whole), "DSCF7109.jpg", map[string]map[string]float64{"RKStraightenCropOperation": {"inputRotation": 0.02}})
	master(7110, "DSCF7110.JPG", len(photo(7110)))
	add(7110, "w7110", true, 90, drawnPreview(t, 7110, edit.Whole), "DSCF7110.jpg", nil)
	recovered := len(photo(7111))
	master(7111, "f0178240.jpg", recovered)
	exec(`INSERT INTO RKMaster VALUES (7121, 'o7121', 'DSCF7111.JPG', 'x', 1, ?, ?)`, recovered, float64(400000000+7111))
	add(7111, "w7111", true, 0, drawnPreview(t, 7111, edit.Whole), "f0178240.jpg", nil)
	master(7105, "MVI_7105.MOV", 123456)
	add(7105, "w7105", true, 0, filmFile(1920, 1080, 7, false, 100, past), "MVI_7105.MOV", nil)
	write(t, camera, "canon/MVI_7105.MOV", filmFile(1920, 1080, 7, true, 100))
	return library, camera
}

// saidOf is what a library says of its photos, by their content: name and
// place, date, heart, archive, turn, edit, albums and words; and the names in
// its albums' folders.
func saidOf(t *testing.T, root string, c *Catalog) map[string]string {
	t.Helper()
	out := map[string]string{}
	rows, err := c.db.Query(`SELECT hash FROM library_photos WHERE out = 0`)
	if err != nil {
		t.Fatal(err)
	}
	var hashes []string
	for rows.Next() {
		var h string
		rows.Scan(&h)
		hashes = append(hashes, h)
	}
	rows.Close()
	for _, h := range hashes {
		k := Key{h, "ron"}
		p, err := c.Photo(k)
		if err != nil {
			t.Fatal(err)
		}
		value, turn, err := c.EditOf(k, "")
		if err != nil {
			t.Fatal(err)
		}
		albums, _, _ := c.About(k)
		slices.Sort(albums)
		d, _ := c.DescribedOf(k)
		out[p.Name] = fmt.Sprintf("%s %s heart %v archived %v turn %d edit %s albums %v keywords %v adjustments %d",
			p.Path, p.Taken.Format(time.DateTime), p.Favorite, p.Archived, turn, value, albums, d.Keywords, len(d.Adjustments))
		if !exists(filepath.Join(root, filepath.FromSlash(p.Path))) {
			out[p.Name] += " its file gone"
		}
	}
	filepath.WalkDir(filepath.Join(root, "ron", "albums"), func(path string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			out["album: "+relativeTo(root, path)] = "there"
		}
		return nil
	})
	return out
}

// A photo, its app's picture and what the app said of it are the same in the
// library whether its original and its app's library come together, one after
// the other, in either order, again, or stopped halfway and started again.
func TestTheOrderOfImportsIsNotSeen(t *testing.T) {
	t.Parallel()
	library, camera := originalsApart(t)
	both := t.TempDir()
	for _, dir := range []string{library, camera} {
		if err := os.CopyFS(filepath.Join(both, filepath.Base(dir)), os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
	}
	run := func(t *testing.T, steps []string, stop int, sent bool) map[string]string {
		t.Helper()
		root := t.TempDir()
		catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer catalog.Close()
		if stop > 0 {
			ctx, cancel := context.WithCancel(context.Background())
			f, err := ReadFolder(ctx, steps[0], nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			_, err = Import(ctx, f, root, catalog, Options{Profile: "ron", Import: "stopped", Account: LocalSource + "0"}, ImportOptions{Fits: func(int64) error { return nil }}, func(e progress.Event) {
				if e.Stage == progress.Filed {
					if n++; n == stop {
						cancel()
					}
				}
			})
			if err == nil {
				t.Fatalf("not stopped after %d", stop)
			}
			cancel()
		}
		for i, dir := range steps {
			if sent {
				gone := arriveIn(t, dir, root, catalog, false)
				if want := i == 0 && dir == library; (len(gone) == 1) != want {
					t.Errorf("step %d: missing %v", i, gone)
				}
				continue
			}
			plan, done := importInto(t, dir, root, fmt.Sprint(i), catalog)
			if plan.Photos+plan.Videos != done.Placed || plan.Unapplied != 0 || !slices.Equal(plan.MissingVideos, done.MissingVideos) {
				t.Errorf("step %d: the look %d and %d, missing %v; the copy %d, missing %v", i, plan.Photos, plan.Videos, plan.MissingVideos, done.Placed, done.MissingVideos)
			}
			// The film is missing until it is somewhere.
			if want := i == 0 && dir == library; (len(plan.MissingVideos) == 1) != want {
				t.Errorf("step %d: missing %v", i, plan.MissingVideos)
			}
		}
		return saidOf(t, root, catalog)
	}
	want := run(t, []string{both}, 0, false)
	// What it is to be: an edit where one draws the same, the app's picture
	// beside where none does, one heart a photo.
	for name, says := range map[string]string{
		"DSCF7100.JPG":            `heart true archived false turn 0 edit {"adjust":{"Exposure":25}`,
		"DSCF7101.JPG":            `heart true archived false turn 0 edit {"adjust":{"Exposure":25}`,
		"DSCF7101 (Aperture).jpg": `heart false archived false turn 0 edit null`,
		"DSCF7102.JPG":            `heart true archived false turn 3 edit null`,
		"DSCF7103.JPG":            `heart true archived false turn 0 edit {"adjust":{"Exposure":25}`,
		"DSCF7104.JPG":            `heart true archived false turn 0 edit null`,
		"DSCF7104 (Aperture).jpg": `heart false archived false turn 0 edit null`,
		"DSCF7107.jpg":            `heart true archived false turn 0 edit {"adjust":{"Exposure":25}`,
		"DSCF7108.JPG":            `heart true archived false turn 0 edit null`,
		"DSCF7108 (Aperture).jpg": `heart false archived false turn 0 edit null`,
		"DSCF7109.JPG":            `heart true archived false turn 0`,
		"DSCF7103 (Aperture).jpg": `heart false archived false turn 0 edit null`,
		"DSCF7111.JPG":            `heart true archived false turn 0 edit null`,
		"MVI_7105.MOV":            `ron/2013/09/MVI_7105.MOV 2013-09-04 17:05:05 heart true archived false turn 0 edit null albums [2013 · Trip] keywords [Harbour]`,
	} {
		if !strings.Contains(want[name], says) || !strings.Contains(want[name], "albums [2013 · Trip] keywords [Harbour]") {
			t.Errorf("%s is %q, want %s", name, want[name], says)
		}
	}
	photos := 0
	for name := range want {
		if !strings.HasPrefix(name, "album: ") {
			photos++
		}
	}
	if photos != 17 { // the managed original, and one of the twins
		t.Errorf("%d photos: %v", photos, slices.Sorted(maps.Keys(want)))
	}
	for name, v := range map[string]struct {
		steps []string
		stop  int
		sent  bool // from another computer
	}{
		"sent, both":                   {[]string{both}, 0, true},
		"sent, library, then camera":   {[]string{library, camera}, 0, true},
		"sent, camera, then library":   {[]string{camera, library}, 0, true},
		"sent, both, then each again":  {[]string{both, library, camera, both}, 0, true},
		"library, then camera":         {[]string{library, camera}, 0, false},
		"camera, then library":         {[]string{camera, library}, 0, false},
		"camera, then both":            {[]string{camera, both}, 0, false},
		"library, then both":           {[]string{library, both}, 0, false},
		"both, then each again":        {[]string{both, library, camera, both}, 0, false},
		"library, camera, library":     {[]string{library, camera, library}, 0, false},
		"both, stopped after 1":        {[]string{both}, 1, false},
		"both, stopped after 4":        {[]string{both}, 4, false},
		"both, stopped after 7":        {[]string{both}, 7, false},
		"library, stopped, and camera": {[]string{library, camera}, 3, false},
		"camera, stopped, and library": {[]string{camera, library}, 3, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := run(t, v.steps, v.stop, v.sent)
			for name := range maps.Keys(want) {
				if got[name] != want[name] {
					t.Errorf("%s\n is   %s\n want %s", name, got[name], want[name])
				}
			}
			for name := range got {
				if _, there := want[name]; !there {
					t.Errorf("%s is there: %s", name, got[name])
				}
			}
		})
	}
}

// What the person deleted stays out, the photo and its app's picture alike,
// whichever they deleted, and in whichever order the two come again.
func TestWhatIsDeletedStaysOutWithItsPreview(t *testing.T) {
	t.Parallel()
	library, camera := originalsApart(t)
	both := t.TempDir()
	for _, dir := range []string{library, camera} {
		if err := os.CopyFS(filepath.Join(both, filepath.Base(dir)), os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
	}
	original := hashAt(t, filepath.Join(camera, "fuji/DSCF7101.JPG"))
	preview := hashAt(t, filepath.Join(library, "aperture #2013 100%.aplibrary/Previews/2013/09/05/20130905-100000/w7101/DSCF7101.jpg"))
	for _, v := range []struct {
		first, gone string
		then        []string
	}{
		{camera, original, []string{library}},
		{camera, original, []string{both}},
		{library, preview, []string{camera}},
		{library, preview, []string{both}},
	} {
		for _, erased := range []bool{false, true} {
			root := t.TempDir()
			catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
			if err != nil {
				t.Fatal(err)
			}
			importInto(t, v.first, root, "0", catalog)
			k := Key{v.gone, "ron"}
			if _, err := catalog.Mark(Trashed, []Key{k}, true); err != nil {
				t.Fatal(err)
			}
			if erased {
				if left, _, err := EmptyTrash(root, filepath.Join(root, "catalog.db"), []Key{k}, math.MaxInt64, anyTurn, plainly, nil); err != nil || len(left) > 0 {
					t.Fatal(err)
				}
			}
			for i, dir := range v.then {
				plan, done := importInto(t, dir, root, fmt.Sprint(i+1), catalog)
				if plan.Photos+plan.Videos != done.Placed {
					t.Errorf("the look %d, the copy %d", plan.Photos+plan.Videos, done.Placed)
				}
			}
			for name, hash := range map[string]string{"the photo": original, "its preview": preview} {
				if h, err := Holds(catalog, root, Key{hash, "ron"}); err != nil || h.Known && !h.Out() {
					t.Errorf("%s first, erased %v, then %d: %s is in the library, %v", filepath.Base(v.first), erased, len(v.then), name, err)
				}
			}
			catalog.Close()
		}
	}
}

// What the person changed after an import is not given again: a heart taken
// away, a turn undone, an edit removed, one of their own; and a photo that was
// theirs before its app's library came keeps what they took away.
func TestAnAppGivesOnce(t *testing.T) {
	t.Parallel()
	library, camera := originalsApart(t)
	key := func(name string) Key { return Key{hashAt(t, filepath.Join(camera, name)), "ron"} }
	exposed, turned, film, wordless := key("fuji/DSCF7100.JPG"), key("fuji/DSCF7102.JPG"), key("canon/MVI_7105.MOV"), key("fuji/DSCF7110.JPG")
	for _, steps := range [][]string{{camera, library}, {library, camera}} {
		root := t.TempDir()
		catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer catalog.Close()
		for i, dir := range steps {
			importInto(t, dir, root, fmt.Sprint(i), catalog)
			if dir == camera && i == 0 {
				// Hearted by hand and thought better of, before Aperture's.
				for _, on := range []bool{true, false} {
					if _, err := catalog.Mark(Favorite, []Key{key("fuji/DSCF7104.JPG")}, on); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		if _, err := catalog.Mark(Favorite, []Key{exposed, turned, film, wordless}, false); err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.SetEdits([]CopyKey{{Key: exposed}}, []string{"null"}); err != nil {
			t.Fatal(err)
		}
		for _, k := range []Key{turned, wordless} {
			if _, _, err := catalog.Turn(k, "", 1); err != nil {
				t.Fatal(err)
			}
		}
		was := saidOf(t, root, catalog)
		for i, dir := range []string{library, camera, library} {
			if plan, _ := importInto(t, dir, root, fmt.Sprint("again ", i), catalog); plan.Hearts+plan.Turned+plan.Edited != 0 {
				t.Errorf("again, the look says %d hearts, %d turned, %d edited", plan.Hearts, plan.Turned, plan.Edited)
			}
		}
		for name, now := range saidOf(t, root, catalog) {
			if now != was[name] {
				t.Errorf("%s\n is  %s\n was %s", name, now, was[name])
			}
		}
		if p, _ := catalog.Photo(key("fuji/DSCF7104.JPG")); steps[0] == camera && p.Favorite {
			t.Error("a heart taken away before the app's library came was given back")
		}
	}
}

// An import killed once an original was in, before its preview there made way
// for it, is put right by the next one, which finds the original known.
func TestAnOriginalKilledBeforeItsPreviewWent(t *testing.T) {
	t.Parallel()
	library, camera := originalsApart(t)
	run := func(killed bool) map[string]string {
		root := t.TempDir()
		catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer catalog.Close()
		exec := func(q string) {
			t.Helper()
			if _, err := catalog.db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		importInto(t, library, root, "0", catalog)
		if killed {
			exec(`CREATE TABLE kept AS SELECT * FROM previews`)
			exec(`DELETE FROM previews`)
			importInto(t, camera, root, "1", catalog)
			exec(`INSERT INTO previews SELECT * FROM kept`)
			exec(`DROP TABLE kept`)
		}
		importInto(t, camera, root, "2", catalog)
		return saidOf(t, root, catalog)
	}
	want, got := run(false), run(true)
	for name := range want {
		if got[name] != want[name] {
			t.Errorf("%s\n is   %s\n want %s", name, got[name], want[name])
		}
	}
	for name := range got {
		if want[name] == "" {
			t.Errorf("%s is there: %s", name, got[name])
		}
	}
}

// Two of Aperture's libraries that knew the same photos: the first says how
// each is shown and has its picture beside it, whichever comes when.
func TestOneLibrarySpeaksForAPhoto(t *testing.T) {
	t.Parallel()
	first, camera := originalsApart(t)
	second, all := t.TempDir(), t.TempDir()
	name := "aperture #2013 100%.aplibrary"
	lib := filepath.Join(second, name)
	if err := os.CopyFS(lib, os.DirFS(filepath.Join(first, name))); err != nil {
		t.Fatal(err)
	}
	// The same but for its own ids, and its previews saved again.
	db, err := sql.Open("sqlite", aperture3DB(lib))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`UPDATE RKVersion SET uuid = 'z' || uuid`, `UPDATE RKImageAdjustment SET versionUuid = 'z' || versionUuid`, `UPDATE RKAdminData SET propertyValue = 'another'`} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	versions, _ := filepath.Glob(filepath.Join(lib, "Previews/*/*/*/*/*"))
	for _, dir := range versions {
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			data, _ := os.ReadFile(filepath.Join(dir, f.Name()))
			write(t, dir, f.Name(), append(data, 0))
		}
		if err := os.Rename(dir, filepath.Join(filepath.Dir(dir), "z"+filepath.Base(dir))); err != nil {
			t.Fatal(err)
		}
	}
	for i, dir := range []string{first, second, camera} {
		if err := os.CopyFS(filepath.Join(all, fmt.Sprint(i)), os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
	}
	run := func(steps ...string) map[string]string {
		root := t.TempDir()
		catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer catalog.Close()
		for i, dir := range steps {
			importInto(t, dir, root, fmt.Sprint(i), catalog)
		}
		return saidOf(t, root, catalog)
	}
	want := run(all)
	for i, steps := range [][]string{{first, second, camera}, {camera, first, second}, {first, camera, second}, {all, second, first}} {
		if got := run(steps...); !maps.Equal(got, want) {
			for name := range want {
				if got[name] != want[name] {
					t.Errorf("order %d: %s\n is   %s\n want %s", i, name, got[name], want[name])
				}
			}
			for name := range got {
				if want[name] == "" {
					t.Errorf("order %d: %s is there: %s", i, name, got[name])
				}
			}
		}
	}
}

// Two films of one name are two, and one that two libraries knew is one.
func TestMissingFilmsAreCountedEach(t *testing.T) {
	t.Parallel()
	a := film{master: apertureMaster{name: "mvi_0001.mov", size: 10}, path: "a/MVI_0001.MOV"}
	b := film{master: apertureMaster{name: "mvi_0001.mov", size: 20}, path: "b/MVI_0001.MOV"}
	again := film{master: a.master, path: "c/MVI_0001.MOV"}
	if got := missing([]film{a, b, again}); !slices.Equal(got, []string{"MVI_0001.MOV", "MVI_0001.MOV"}) {
		t.Errorf("missing %v", got)
	}
}

// A look is drawn on an original only once it was held against the preview:
// one that cannot be seen is framed and no more, the preview beside it; and
// what was found of one original is not another's of the same preview.
func TestNoLookIsDrawnUnseen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	look := exposedBy(1)
	look.W, look.H = 0.5, 0.5
	write(t, dir, "preview.jpg", drawnPreview(t, 1, look))
	write(t, dir, "same.jpg", cameraPhoto(t, "2013:08:15 12:00:00", 1))
	write(t, dir, "other.jpg", cameraPhoto(t, "2013:08:15 12:00:00", 2))
	write(t, dir, "unseen.jpg", []byte("no picture"))
	marks := apertureMarks{rotation: new(int), look: &look}
	var want []drawing
	for _, name := range []string{"same.jpg", "other.jpg", "unseen.jpg"} {
		want = append(want, drawing{filepath.Join(dir, "preview.jpg"), filepath.Join(dir, name), marks})
	}
	h := Hashes{}
	for range 2 { // seen, and as kept
		drawn := h.asDrawn(context.Background(), want, new(int), nil)
		for i, v := range []struct{ tuned, beside bool }{{true, false}, {false, true}, {false, true}} {
			got := drawn[[2]string{want[i].preview, want[i].original}]
			if got.look == nil || got.look.W != 0.5 || i != 1 && got.look.Tuned() != v.tuned || got.beside != v.beside {
				t.Errorf("%s: %+v beside %v, want tools %v, beside %v", filepath.Base(want[i].original), got.look, got.beside, v.tuned, v.beside)
			}
		}
	}
}

// said is what a library says of a photo, and how its preview looks.
type said struct {
	stars       int
	adjustments map[string]map[string]float64
	look        edit.Look
}

// twiceKnown are a camera's folder with one photo, DSCF7200.JPG, and for each
// of says an Aperture library that knew it, its version of an id of its own, or
// all of one, as libraries made one from another have them (oneID).
func twiceKnown(t *testing.T, oneID bool, says ...said) (camera string, libraries []string) {
	t.Helper()
	camera = t.TempDir()
	file := cameraPhoto(t, "2013:09:05 11:00:00", 7200)
	write(t, camera, "fuji/DSCF7200.JPG", file)
	for i, s := range says {
		dir := t.TempDir()
		lib := aperture3Library(t, dir)
		os.RemoveAll(filepath.Join(dir, "fuji-x100"))
		os.RemoveAll(filepath.Join(lib, "Previews/2013"))
		os.RemoveAll(filepath.Join(lib, "Masters"))
		db, err := sql.Open("sqlite", aperture3DB(lib))
		if err != nil {
			t.Fatal(err)
		}
		id := "v7200"
		if !oneID {
			id = fmt.Sprintf("%c7200", 'z'-i)
		}
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := db.Exec(q, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(`UPDATE RKAdminData SET propertyValue = ?`, fmt.Sprint(i))
		exec(`INSERT INTO RKMaster VALUES (7200, 'o7200', 'DSCF7200.JPG', 'x', 1, ?, ?)`, len(file), 400071600.0)
		exec(`INSERT INTO RKVersion VALUES (900, ?, 'o7200', 'p', 400071600, 'GMT', 0, 1, 0, ?, 0, 0, 192, 128, NULL, NULL)`, id, s.stars)
		for name, inputs := range s.adjustments {
			exec(`INSERT INTO RKImageAdjustment (name, versionUuid, isEnabled, data) VALUES (?, ?, 1, ?)`, name, id, adjusted(t, inputs))
		}
		db.Close()
		// Two libraries' previews are not one file, nor of one size.
		write(t, lib, "Previews/2013/09/05/20130905-100000/"+id+"/DSCF7200.jpg", append(drawnPreview(t, 7200, s.look), make([]byte, i+1)...))
		libraries = append(libraries, dir)
	}
	return camera, libraries
}

// openedAt is a new library and its catalog.
func openedAt(t *testing.T) (string, *Catalog) {
	t.Helper()
	root := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { catalog.Close() })
	return root, catalog
}

// Of one photo that two of an app's libraries knew, a heart or an edit of
// either is the photo's, in any order; of two edits that differ the photo has
// one, the same in any order, and a copy of it the other.
func TestWhatTwoLibrariesSayOfAPhotoIsJoined(t *testing.T) {
	t.Parallel()
	for _, oneID := range []bool{false, true} {
		t.Run(fmt.Sprintf("one id %v", oneID), func(t *testing.T) { t.Parallel(); whatTwoLibrariesSayIsJoined(t, oneID) })
	}
}

func whatTwoLibrariesSayIsJoined(t *testing.T, oneID bool) {
	brighter := map[string]map[string]float64{"RKExposureOperation": {"inputEV": 1}}
	dodged := map[string]map[string]float64{"DGGNGDodgeOperation": {"inputExposure": 0.8}}
	darker := map[string]map[string]float64{"RKExposureOperation": {"inputEV": -1}}
	for name, v := range map[string]struct {
		a, b           said
		copies, beside int
	}{
		"plain and hearted":  {said{}, said{stars: 5}, 0, 0},
		"plain and edited":   {said{}, said{adjustments: brighter, look: exposedBy(1)}, 0, 0},
		"hearted and edited": {said{stars: 5}, said{adjustments: brighter, look: exposedBy(1)}, 0, 0},
		"both edited":        {said{adjustments: darker, look: exposedBy(-1)}, said{adjustments: brighter, look: exposedBy(1)}, 1, 0},
		"plain and dodged":   {said{}, said{adjustments: dodged}, 0, 1},
		"both dodged alike":  {said{adjustments: dodged}, said{stars: 5, adjustments: dodged}, 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if v.a.look == (edit.Look{}) {
				v.a.look = edit.Whole
			}
			if v.b.look == (edit.Look{}) {
				v.b.look = edit.Whole
			}
			camera, libs := twiceKnown(t, oneID, v.a, v.b)
			both := t.TempDir()
			for i, dir := range append([]string{camera}, libs...) {
				if err := os.CopyFS(filepath.Join(both, fmt.Sprint(i)), os.DirFS(dir)); err != nil {
					t.Fatal(err)
				}
			}
			original := Key{hashAt(t, filepath.Join(camera, "fuji/DSCF7200.JPG")), "ron"}
			want := ""
			for _, steps := range [][]string{{both}, {camera, libs[0], libs[1]}, {camera, libs[1], libs[0]}, {libs[0], camera, libs[1]}, {libs[1], camera, libs[0]}, {libs[0], libs[1], camera}, {libs[1], libs[0], camera}} {
				root, catalog := openedAt(t)
				hearts, edited := 0, 0
				for i, dir := range append(steps, steps...) {
					plan, done := importInto(t, dir, root, fmt.Sprint(i), catalog)
					if plan.Photos != done.Placed || i >= len(steps) && plan.Photos+plan.Hearts+plan.Edited != 0 {
						t.Errorf("%d: the look says %d photos, %d hearts, %d edited; %d came", i, plan.Photos, plan.Hearts, plan.Edited, done.Placed)
					}
					hearts, edited = hearts+plan.Hearts, edited+plan.Edited
				}
				p, err := catalog.Photo(original)
				if err != nil {
					t.Fatal(err)
				}
				value, _, _ := catalog.EditOf(original, "")
				copies, err := catalog.CopyEdits(original)
				if err != nil {
					t.Fatal(err)
				}
				isEdited := v.b.look != edit.Whole
				if p.Favorite != (v.a.stars+v.b.stars > 0) || (value != "null") != isEdited || len(copies) != v.copies {
					t.Errorf("heart %v, edit %s, copies %v", p.Favorite, value, copies)
				}
				if got := fmt.Sprint(p.Favorite, value, copies); want == "" {
					want = got
				} else if got != want {
					t.Errorf("in another order\n is   %s\n want %s", got, want)
				}
				var in int
				catalog.db.QueryRow(`SELECT count(*) FROM library_photos WHERE name LIKE 'DSCF7200%' AND out = 0`).Scan(&in)
				if in != 1+v.beside {
					t.Errorf("%d photos, want one and %d pictures beside", in, v.beside)
				}
			}
		})
	}
}

// The frames of a burst are of one second and, raw, of one size: what an app
// says of the one is not the other's, and one whose original is not here
// comes in as its preview. Aperture knew a frame of the second, the size and
// the look of one that is here, by a name of its series; by any other, raw; or
// a JPEG by any other, and knew as many as could be it, or its picture is
// black, as every frame with the lens covered.
func TestABurstsFramesAreTwoPhotos(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]struct {
		here, known string
		more        string // known to Aperture too, and nowhere
		black       bool
		another     string // on the disk, of the same size, second and look
	}{
		"a series":               {here: "DSCF7300.JPG", known: "DSCF7299.JPG"},
		"a series, copied":       {here: "DSCF7300.JPG", known: "DSCF7299 copy.jpg"},
		"a phone's":              {here: "IMG_0001_BURST1.JPG", known: "IMG_0001_BURST2_COVER.jpg"},
		"both recovered":         {here: "f0154000.JPG", known: "f0154560.jpg"},
		"raw":                    {here: "DSCF7300.RAF", known: "f0154560.RAF"},
		"raw, of a series":       {here: "DSCF7300.RAF", known: "DSCF7299.RAF"},
		"another known":          {here: "DSCF7300.JPG", known: "f0154560.jpg", more: "IMG_0001.JPG"},
		"another here":           {here: "DSCF7300.JPG", known: "f0154560.jpg", another: "IMG_0001.JPG"},
		"nothing to see":         {here: "DSCF7300.JPG", known: "f0154560.jpg", black: true},
		"one photo, recovered":   {here: "DSCF7300.JPG", known: "f0154560.jpg"},
		"one photo, copied":      {here: "DSCF7300.JPG", known: "DSCF7300 (1).jpg"},
		"one photo, a takeout's": {here: "DSCF7300(1).JPG", known: "DSCF7300.jpg"},
		"one photo, kept here":   {here: "DSCF7300-2.JPG", known: "DSCF7300.jpg"},
		"one photo, three names": {here: "DSCF7300.JPG", known: "f0154560.jpg", more: "f0999999.jpg"},
	} {
		t.Run(name, func(t *testing.T) {
			camera, libs := twiceKnown(t, false, said{stars: 5, look: edit.Whole})
			lib := filepath.Join(libs[0], "aperture #2013 100%.aplibrary")
			old := filepath.Join(camera, "fuji/DSCF7200.JPG")
			data, err := os.ReadFile(old)
			if err != nil {
				t.Fatal(err)
			}
			preview, _ := filepath.Glob(filepath.Join(lib, "Previews/*/*/*/*/*/*"))
			if v.black {
				black := jpegOf(t, image.NewNRGBA(image.Rect(0, 0, 192, 128)), 90)
				data = withExif(black, "2013:09:05 11:00:00", black)
				if err := os.WriteFile(preview[0], black, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			os.Remove(old)
			data = append(data, 0)
			write(t, camera, "fuji/"+v.here, data)
			if v.another != "" {
				other := slices.Clone(data)
				other[len(other)-1] = 1
				write(t, camera, "fuji/"+v.another, other)
			}
			db, err := sql.Open("sqlite", aperture3DB(lib))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE RKMaster SET fileName = ?, fileSize = ? WHERE uuid = 'o7200'`, v.known, len(data)); err != nil {
				t.Fatal(err)
			}
			if v.more != "" {
				if _, err := db.Exec(`INSERT INTO RKMaster SELECT 7201, 'o7201', ?, imagePath, 1, fileSize, imageDate FROM RKMaster WHERE uuid = 'o7200'`, v.more); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`INSERT INTO RKVersion (modelId, uuid, masterUuid, isInTrash) VALUES (901, 'v7201', 'o7201', 0)`); err != nil {
					t.Fatal(err)
				}
			}
			db.Close()
			both := t.TempDir()
			for i, dir := range []string{camera, libs[0]} {
				if err := os.CopyFS(filepath.Join(both, fmt.Sprint(i)), os.DirFS(dir)); err != nil {
					t.Fatal(err)
				}
			}
			original, frame := Key{hashAt(t, filepath.Join(camera, "fuji", v.here)), "ron"}, Key{hashAt(t, preview[0]), "ron"}
			one := strings.HasPrefix(name, "one photo")
			for i, steps := range [][]string{{both}, {libs[0], camera}, {camera, libs[0]}} {
				if v.more != "" && !one && i == 1 {
					continue // the camera's folder does not say what Aperture knew
				}
				root, catalog := openedAt(t)
				for i, dir := range steps {
					importInto(t, dir, root, fmt.Sprint(i), catalog)
				}
				p, err := catalog.Photo(original)
				if err != nil || p.Favorite != one {
					t.Errorf("order %d: the photo here: heart %v, %v; want %v", i, p.Favorite, err, one)
				}
				if p, err := catalog.Photo(frame); one != (err != nil) || !one && !p.Favorite {
					t.Errorf("order %d: the one Aperture knew: heart %v, %v; one photo: %v", i, p.Favorite, err, one)
				}
			}
		})
	}
}

// A preview that is its original's very file, as Aperture may keep a small
// photo's, is that photo, never taken for one in its place.
func TestAPreviewThatIsItsOriginalStays(t *testing.T) {
	t.Parallel()
	camera, libs := twiceKnown(t, false, said{stars: 5, look: edit.Whole})
	file := filepath.Join(camera, "fuji/DSCF7200.JPG")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	preview, _ := filepath.Glob(filepath.Join(libs[0], "*/Previews/*/*/*/*/*/*"))
	if err := os.WriteFile(preview[0], data, 0o644); err != nil {
		t.Fatal(err)
	}
	want := ""
	for i, steps := range [][]string{{libs[0], camera}, {camera, libs[0]}} {
		root, catalog := openedAt(t)
		for i, dir := range steps {
			importInto(t, dir, root, fmt.Sprint(i), catalog)
		}
		says := saidOf(t, root, catalog)["DSCF7200.JPG"]
		if !strings.Contains(says, "heart true") || strings.Contains(says, "file gone") {
			t.Errorf("order %d: %q, want it in, hearted", i, says)
		}
		if want = cmp.Or(want, says); says != want {
			t.Errorf("order %d\n is   %s\n want %s", i, says, want)
		}
	}
}

// An original in Aperture's own folders that it shows as it came is so here,
// another version's picture beside it, whichever preview is met.
func TestAnotherVersionDoesNotSpeakForAManagedOriginal(t *testing.T) {
	t.Parallel()
	_, libs := twiceKnown(t, false, said{look: edit.Whole})
	lib := filepath.Join(libs[0], "aperture #2013 100%.aplibrary")
	data := cameraPhoto(t, "2013:09:05 11:00:00", 7200)
	write(t, lib, "Masters/2013/DSCF7200.JPG", data)
	db, err := sql.Open("sqlite", aperture3DB(lib))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE RKMaster SET fileIsReference = 0, imagePath = '2013/DSCF7200.JPG' WHERE uuid = 'o7200'`,
		`INSERT INTO RKVersion SELECT 901, 'b7200', masterUuid, projectUuid, imageDate, imageTimeZoneName, 0, 2, 0, 0, 0, 0, masterWidth, masterHeight, NULL, NULL FROM RKVersion WHERE modelId = 900`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO RKImageAdjustment (name, versionUuid, isEnabled, data) VALUES ('RKExposureOperation', 'b7200', 1, ?)`, adjusted(t, map[string]float64{"inputEV": 1})); err != nil {
		t.Fatal(err)
	}
	db.Close()
	write(t, lib, "Previews/2013/09/05/20130905-100000/b7200/DSCF7200 - Version 2.jpg", drawnPreview(t, 7200, exposedBy(1)))
	root, catalog := openedAt(t)
	importInto(t, libs[0], root, "0", catalog)
	says := saidOf(t, root, catalog)
	if !strings.Contains(says["DSCF7200.JPG"], "edit null") || says["DSCF7200 - Version 2 (Aperture).jpg"] == "" {
		t.Errorf("the original %q, the other version %q; want it as it came, and its picture", says["DSCF7200.JPG"], says["DSCF7200 - Version 2 (Aperture).jpg"])
	}
}

// The date of a photo whose camera wrote none is its app's, on one clock in
// any order, when the app keeps no time zone too.
func TestTheAppsDateIsOneInAnyOrder(t *testing.T) {
	was := time.Local
	time.Local = time.FixedZone("", 2*3600)
	defer func() { time.Local = was }()
	for _, zone := range []string{"GMT", ""} {
		camera, libs := twiceKnown(t, false, said{look: edit.Whole})
		file := jpegOf(t, scene(7200, 192, 128, 0, 0, 1, 1), 90) // no EXIF
		write(t, camera, "fuji/DSCF7200.JPG", file)
		db, err := sql.Open("sqlite", aperture3DB(filepath.Join(libs[0], "aperture #2013 100%.aplibrary")))
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{fmt.Sprintf(`UPDATE RKMaster SET fileSize = %d WHERE uuid = 'o7200'`, len(file)), `UPDATE RKVersion SET imageTimeZoneName = '` + zone + `' WHERE modelId = 900`} {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		db.Close()
		both := t.TempDir()
		for i, dir := range []string{camera, libs[0]} {
			if err := os.CopyFS(filepath.Join(both, fmt.Sprint(i)), os.DirFS(dir)); err != nil {
				t.Fatal(err)
			}
		}
		want := ""
		for i, steps := range [][]string{{both}, {libs[0], camera}, {camera, libs[0]}} {
			root, catalog := openedAt(t)
			for i, dir := range steps {
				importInto(t, dir, root, fmt.Sprint(i), catalog)
			}
			says := saidOf(t, root, catalog)["DSCF7200.JPG"]
			if want = cmp.Or(want, says); says != want || !strings.HasPrefix(says, "ron/2013/09/") {
				t.Errorf("zone %q, order %d\n is   %s\n want %s", zone, i, says, want)
			}
		}
	}
}

// An app's picture of another version, or one of which nothing is known,
// stays when the original comes, and with it the edit a person made on it.
func TestNoPictureGoesThatTheOriginalHasNot(t *testing.T) {
	t.Parallel()
	library, camera := originalsApart(t)
	at := func(version, name string) Key {
		return Key{hashAt(t, filepath.Join(library, "aperture #2013 100%.aplibrary/Previews/2013/09/05/20130905-100000", version, name)), "ron"}
	}
	const own = `{"adjust":{"Contrast":30},"tools":2}`
	t.Run("another version", func(t *testing.T) {
		root, catalog := openedAt(t)
		importInto(t, library, root, "0", catalog)
		other, original := at("a7103", "DSCF7103.jpg"), Key{hashAt(t, filepath.Join(camera, "fuji/DSCF7103.JPG")), "ron"}
		if _, err := catalog.SetEdits([]CopyKey{{Key: other}}, []string{own}); err != nil {
			t.Fatal(err)
		}
		importInto(t, camera, root, "1", catalog)
		if value, _, err := catalog.EditOf(other, ""); err != nil || value != own {
			t.Errorf("the other version's picture: %s, %v; want it in, edited", value, err)
		}
		if value, _, err := catalog.EditOf(original, ""); err != nil || !strings.Contains(value, `"Exposure":25`) {
			t.Errorf("the original's edit %s, %v; want its version's", value, err)
		}
	})
	t.Run("before versions were kept", func(t *testing.T) {
		root, catalog := openedAt(t)
		importInto(t, library, root, "0", catalog)
		for _, q := range []string{`DELETE FROM marks_given`, `DELETE FROM marks_said`, `UPDATE previews SET look = ''`} {
			if _, err := catalog.db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		// One dodged, as its app's words say; one with no words at all.
		dodged, wordless := at("w7101", "DSCF7101.jpg"), at("w7110", "DSCF7110.jpg")
		_, done := importInto(t, camera, root, "1", catalog)
		for _, k := range []Key{dodged, wordless} {
			if _, err := catalog.Photo(k); err != nil {
				t.Errorf("a picture was taken away: %v", err)
			}
		}
		if done.Placed != 12 {
			t.Errorf("%d came in, want the 12 of the camera", done.Placed)
		}
	})
}

// A run killed at any step of an original's coming in is finished by the next:
// one heart, each picture named for what it is, what the person did still
// there.
func TestAKillLosesNothingOfThePreviews(t *testing.T) {
	t.Parallel()
	library, camera := originalsApart(t)
	lib := filepath.Join(library, "aperture #2013 100%.aplibrary/Previews/2013/09/05/20130905-100000")
	run := func(t *testing.T, kill string) map[string]string {
		t.Helper()
		root, catalog := openedAt(t)
		importInto(t, library, root, "0", catalog)
		// The person's own, on a picture that goes and on one that stays.
		for _, file := range []string{"w7102/DSCF7102.jpg", "w7101/DSCF7101.jpg"} {
			if _, err := catalog.SetEdits([]CopyKey{{Key: Key{hashAt(t, filepath.Join(lib, file)), "ron"}}}, []string{`{"adjust":{"Contrast":30},"tools":2}`}); err != nil {
				t.Fatal(err)
			}
		}
		if kill != "" {
			if _, err := catalog.db.Exec(kill); err != nil {
				t.Fatal(err)
			}
			f, err := ReadFolder(context.Background(), camera, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Import(context.Background(), f, root, catalog, Options{Profile: "ron", Import: "killed", Account: LocalSource + "1"}, ImportOptions{Fits: func(int64) error { return nil }}, nil); err == nil {
				t.Fatalf("not stopped by %s", kill)
			}
			if _, err := catalog.db.Exec(`DROP TRIGGER killed`); err != nil {
				t.Fatal(err)
			}
		}
		importInto(t, camera, root, "1", catalog)
		return saidOf(t, root, catalog)
	}
	want := run(t, "")
	if !strings.Contains(want["DSCF7102.JPG"], `"Contrast":30`) || !strings.Contains(want["DSCF7101 (Aperture).jpg"], `"Contrast":30`) {
		t.Fatalf("the person's edits: %s, %s", want["DSCF7102.JPG"], want["DSCF7101 (Aperture).jpg"])
	}
	name := func(n int) string {
		return fmt.Sprintf(`(SELECT hash FROM library_photos WHERE id = NEW.photo) = '%s'`, hashAt(t, filepath.Join(camera, fmt.Sprintf("fuji/DSCF%d.JPG", n))))
	}
	for at, on := range map[string]string{
		"the first original in, before its preview speaks": `BEFORE INSERT ON marks_given WHEN ` + name(7101),
		"before a preview that goes speaks":                `BEFORE INSERT ON marks_given WHEN ` + name(7102),
		"the original in, before it has the person's edit": `BEFORE INSERT ON edits WHEN NEW.hash = '` + hashAt(t, filepath.Join(camera, "fuji/DSCF7102.JPG")) + `'`,
		"before a preview goes":                            `BEFORE DELETE ON library_photos`,
		"before a preview's heart is the original's":       `BEFORE UPDATE OF favorite ON library_photos WHEN NEW.favorite = 0`,
		"before a picture beside is renamed":               `BEFORE UPDATE OF path ON library_photos WHEN NEW.name LIKE '%(Aperture)%'`,
		"before a picture beside is no preview":            `BEFORE DELETE ON previews WHEN EXISTS (SELECT 1 FROM library_photos WHERE id = OLD.photo AND name LIKE '%(Aperture)%')`,
	} {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			got := run(t, `CREATE TRIGGER killed `+on+` BEGIN SELECT RAISE(ABORT, 'killed'); END`)
			for name := range want {
				if got[name] != want[name] {
					t.Errorf("%s\n is   %s\n want %s", name, got[name], want[name])
				}
			}
			for name := range got {
				if want[name] == "" {
					t.Errorf("%s is there: %s", name, got[name])
				}
			}
		})
	}
}

// A date the person gave a preview is its original's too, whether the preview
// goes or stays beside it.
func TestADateGivenToAPreviewIsItsOriginals(t *testing.T) {
	t.Parallel()
	library, camera := originalsApart(t)
	root, catalog := openedAt(t)
	importInto(t, library, root, "0", catalog)
	day := time.Date(1999, 5, 4, 12, 0, 0, 0, time.UTC)
	for _, n := range []int{7101, 7102} {
		preview := Key{hashAt(t, filepath.Join(library, fmt.Sprintf("aperture #2013 100%%.aplibrary/Previews/2013/09/05/20130905-100000/w%d/DSCF%[1]d.jpg", n))), "ron"}
		if err := refile(root, catalog, preview, "", Capture{When: day, Source: FromGiven, clock: true}, Options{Profile: "ron"}); err != nil {
			t.Fatal(err)
		}
	}
	importInto(t, camera, root, "1", catalog)
	for name, says := range saidOf(t, root, catalog) {
		if (strings.HasPrefix(name, "DSCF7101") || strings.HasPrefix(name, "DSCF7102")) && !strings.Contains(says, "ron/1999/05/"+name+" 1999-05-04 12:00:00") {
			t.Errorf("%s: %s, want the day given", name, says)
		}
	}
}

// A photo deleted for good stays out when its app's library, which knew it by
// a second name alone, comes by itself.
func TestADeletedPhotoStaysOutByItsSecondName(t *testing.T) {
	t.Parallel()
	camera, libs := twiceKnown(t, false, said{stars: 5, look: edit.Whole})
	db, err := sql.Open("sqlite", aperture3DB(filepath.Join(libs[0], "aperture #2013 100%.aplibrary")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE RKMaster SET fileName = 'f0154560.jpg' WHERE uuid = 'o7200'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	root, catalog := openedAt(t)
	importInto(t, camera, root, "0", catalog)
	k := Key{hashAt(t, filepath.Join(camera, "fuji/DSCF7200.JPG")), "ron"}
	if _, err := catalog.Mark(Trashed, []Key{k}, true); err != nil {
		t.Fatal(err)
	}
	if left, _, err := EmptyTrash(root, filepath.Join(root, "catalog.db"), []Key{k}, math.MaxInt64, anyTurn, plainly, nil); err != nil || len(left) > 0 {
		t.Fatal(err)
	}
	if plan, done := importInto(t, libs[0], root, "1", catalog); plan.Photos != 0 || done.Placed != 0 {
		t.Errorf("the look brings %d, the copy %d; want none", plan.Photos, done.Placed)
	}
}

// A copy of an app's preview among the camera's files, of the original's name
// and second, takes none of what is the original's.
func TestACopyOfThePreviewIsNotTheOriginal(t *testing.T) {
	t.Parallel()
	camera, libs := twiceKnown(t, false, said{stars: 5, look: edit.Whole})
	preview, _ := filepath.Glob(filepath.Join(libs[0], "*/Previews/*/*/*/*/*/*"))
	data, err := os.ReadFile(preview[0])
	if err != nil {
		t.Fatal(err)
	}
	data = withExif(data, "2013:09:05 11:00:00", data)
	if err := os.WriteFile(preview[0], data, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, camera, "exported/DSCF7200.jpg", data) // read before fuji
	original := Key{hashAt(t, filepath.Join(camera, "fuji/DSCF7200.JPG")), "ron"}
	root, catalog := openedAt(t)
	importInto(t, camera, root, "0", catalog)
	importInto(t, libs[0], root, "1", catalog)
	p, err := catalog.Photo(original)
	albums, _, _ := catalog.About(original)
	if err != nil || !p.Favorite || len(albums) == 0 {
		t.Errorf("the original: heart %v, albums %v, %v; want both", p.Favorite, albums, err)
	}
}
