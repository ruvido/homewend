// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/progress"
)

// A year of an Aperture library whose referenced original DSCF7001.JPG is
// kept with another year: its library brings the preview (rejected, so
// archived; turned 270° in Aperture; in the album Best), the other year
// the original. It returns the two folders and the preview's path.
func yearsApart(t *testing.T) (library, camera, preview string) {
	t.Helper()
	library, camera = t.TempDir(), t.TempDir()
	lib := aperture3Library(t, library)
	original := cameraPhoto(t, "2013:09:02 10:00:00", 7001)
	write(t, camera, "fuji/DSCF7001.JPG", original)
	db, err := sql.Open("sqlite", aperture3DB(lib))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Its version has a keyword, and an exposure opened and not moved.
	for _, s := range []string{
		fmt.Sprintf(`UPDATE RKMaster SET fileSize = %d WHERE uuid = 'm5'`, len(original)),
		`INSERT INTO RKKeyword VALUES (4, 'k4', 'Harbour', NULL)`,
		`INSERT INTO RKKeywordForVersion VALUES (3, 6, 4)`,
		`INSERT INTO RKImageAdjustment (name, versionUuid, isEnabled, adjIndex) VALUES ('RKExposureOperation', 'v6', 1, 1)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return library, camera, filepath.Join(lib, "Previews/2013/09/02/20130902-100000/v6/DSCF7001.jpg")
}

// importInto imports dir into the library at root as the import id, after
// a look at it, and returns both.
func importInto(t *testing.T, dir, root, id string, catalog *Catalog) (ImportPlan, Imported) {
	t.Helper()
	f, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	look, err := LookAt(context.Background(), dir, f, catalog, PlanOptions{Profile: "ron", Root: root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := look.Plan(Asked{})
	if err != nil {
		t.Fatal(err)
	}
	done, err := Import(context.Background(), f, root, catalog, Options{Profile: "ron", Import: id, Account: LocalSource + id}, ImportOptions{Fits: func(int64) error { return nil }}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return plan, done
}

func hashAt(t *testing.T, path string) string {
	t.Helper()
	hash, err := hashOf(path)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

// Imported a year at a time, a photo comes in once: its original, met
// later, takes the place of its preview, with all the preview had, and the
// look before says so. The person's turn adds to Aperture's; an edit of the
// preview is moved onto the original as Aperture showed it.
func TestTheOriginalTakesItsPreviewsPlace(t *testing.T) {
	t.Parallel()
	const edited = `{"adjust":{"Exposure":10},"tools":2}`
	for _, by := range []string{"turn", "edit"} {
		t.Run(by, func(t *testing.T) {
			library, camera, previewFile := yearsApart(t)
			// The edit's original has its preview's very name: what any
			// disk that ignores case (macOS, Windows) sees for the turn's.
			name := "DSCF7001.JPG"
			if by == "edit" {
				name = filepath.Base(previewFile)
				if err := os.Rename(filepath.Join(camera, "fuji/DSCF7001.JPG"), filepath.Join(camera, "fuji", name)); err != nil {
					t.Fatal(err)
				}
			}
			root := t.TempDir()
			catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer catalog.Close()
			importInto(t, library, root, "2013", catalog)
			preview := Key{hashAt(t, previewFile), "ron"}
			p, err := catalog.Photo(preview)
			if err != nil || !p.Archived {
				t.Fatalf("the preview %+v, %v: want it in, archived", p, err)
			}
			if d, err := catalog.DescribedOf(preview); err != nil || !slices.Equal(d.Keywords, []string{"Harbour"}) || len(d.Adjustments) != 1 {
				t.Errorf("the preview says %+v, %v: want its keyword and its exposure", d, err)
			}
			if _, err := catalog.Mark(Favorite, []Key{preview}, true); err != nil {
				t.Fatal(err)
			}
			if by == "turn" {
				_, _, err = catalog.Turn(preview, "", 1)
			} else {
				_, err = catalog.SetEdits([]CopyKey{{Key: preview}}, []string{edited})
			}
			if err != nil {
				t.Fatal(err)
			}
			var before int
			catalog.db.QueryRow(`SELECT COUNT(*) FROM library_photos`).Scan(&before)
			// The turn's preview is in its album as a copy by a suffixed name,
			// as on a disk with no hard links where another photo held its own.
			if by == "turn" {
				dir := filepath.Join(root, "ron", "albums", "2013 · Trip · Best")
				if err := os.Remove(filepath.Join(dir, filepath.Base(p.Path))); err != nil {
					t.Fatal(err)
				}
				if _, err := copyFile(filepath.Join(root, filepath.FromSlash(p.Path)), filepath.Join(dir, "DSCF7001-2.jpg"), nil); err != nil {
					t.Fatal(err)
				}
			}

			plan, done := importInto(t, camera, root, "2014", catalog)
			if plan.Replaced != 1 || plan.Photos != 1 || plan.Unapplied != 0 || plan.Beside != 0 {
				t.Errorf("the look says %d replace their previews, %d photos, %d with edits not drawn; want 1, 1, 0", plan.Replaced, plan.Photos, plan.Unapplied)
			}
			if done.Placed != 1 || done.Replaced != 1 {
				t.Errorf("the copy placed %d, replaced %d; want 1, 1", done.Placed, done.Replaced)
			}
			var after int
			catalog.db.QueryRow(`SELECT COUNT(*) FROM library_photos`).Scan(&after)
			if after != before {
				t.Errorf("%d photos in the library, were %d: the original came in as a second copy", after, before)
			}
			if _, known, _ := catalog.PathOf(preview); known {
				t.Error("the preview is still in the library")
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p.Path))); !os.IsNotExist(err) {
				t.Errorf("the preview's file is still there: %v", err)
			}
			original := Key{hashAt(t, filepath.Join(camera, "fuji", name)), "ron"}
			o, err := catalog.Photo(original)
			if err != nil || !o.Favorite || !o.Archived {
				t.Fatalf("the original %+v, %v: want its preview's heart and archive", o, err)
			}
			if d, err := catalog.DescribedOf(original); err != nil || !slices.Equal(d.Keywords, []string{"Harbour"}) || len(d.Adjustments) != 1 {
				t.Errorf("the original says %+v, %v: want the preview's keyword and its exposure", d, err)
			}
			albums, err := catalog.AlbumsOf(original)
			if err != nil || !slices.Contains(albums, "2013 · Trip · Best") {
				t.Errorf("the original's albums %v, %v; want the preview's", albums, err)
			}
			album := filepath.Join(root, "ron", "albums", "2013 · Trip · Best")
			mustExist(t, filepath.Join(album, name))
			if names, _ := os.ReadDir(album); len(names) != 1 {
				t.Errorf("the album holds %v, want the original alone", names)
			}
			var imports []string
			rows, err := catalog.db.Query(`SELECT import FROM import_photos WHERE photo = (SELECT id FROM library_photos WHERE hash = ? AND profile = 'ron') ORDER BY import`, original.Hash)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var id string
				rows.Scan(&id)
				imports = append(imports, id)
			}
			rows.Close()
			if !slices.Equal(imports, []string{"2013", "2014"}) {
				t.Errorf("the original is of the imports %v, want both", imports)
			}
			// Aperture turned it a quarter clockwise: one anticlockwise to
			// show it upright, and the person's one more.
			value, turn, err := catalog.EditOf(original, "")
			if err != nil {
				t.Fatal(err)
			}
			want, wantTurn := "null", 2
			if by == "edit" {
				want, _ = edit.Onto(edited, edit.Whole, 1)
				wantTurn = 1
			}
			if value != want || turn != wantTurn {
				t.Errorf("the original's edit %s, turn %d; want %s, %d", value, turn, want, wantTurn)
			}
			var remembered int
			catalog.db.QueryRow(`SELECT COUNT(*) FROM previews`).Scan(&remembered)
			if remembered != 1 {
				t.Errorf("%d previews remembered, want the library's other lost original's", remembered)
			}
		})
	}
}

// Imported the other way round, the original first, the preview stays out
// as the photo the library has; and a preview the person put in the Trash
// keeps its original out too.
func TestAPreviewOfAnOriginalInIsThatOriginal(t *testing.T) {
	t.Parallel()
	t.Run("original first", func(t *testing.T) {
		library, camera, previewFile := yearsApart(t)
		root := t.TempDir()
		catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer catalog.Close()
		importInto(t, camera, root, "2014", catalog)
		plan, done := importInto(t, library, root, "2013", catalog)
		if plan.InLibrary != 1 || done.InLibrary != 1 {
			t.Errorf("in the library: the look says %d, the copy %d; want the original, 1", plan.InLibrary, done.InLibrary)
		}
		if _, known, _ := catalog.PathOf(Key{hashAt(t, previewFile), "ron"}); known {
			t.Error("the preview came in beside its original")
		}
		albums, _ := catalog.AlbumsOf(Key{hashAt(t, filepath.Join(camera, "fuji/DSCF7001.JPG")), "ron"})
		if !slices.Contains(albums, "2013 · Trip · Best") {
			t.Errorf("the original's albums %v, want the preview's", albums)
		}
		// Its marks and Aperture's turn, as coming in after it.
		original := Key{hashAt(t, filepath.Join(camera, "fuji/DSCF7001.JPG")), "ron"}
		o, err := catalog.Photo(original)
		_, turn, _ := catalog.EditOf(original, "")
		if err != nil || !o.Archived || turn != 1 {
			t.Errorf("the original archived %v, turned %d (%v); want the preview's archive and Aperture's quarter", o.Archived, turn, err)
		}
	})
	// Original then library, or library then original replacing its
	// preview: the same library again gives nothing the person took back.
	for _, cameraFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("library again, camera first %v", cameraFirst), func(t *testing.T) {
			library, camera, _ := yearsApart(t)
			db, err := sql.Open("sqlite", aperture3DB(filepath.Join(library, "aperture #2013 100%.aplibrary")))
			if err != nil {
				t.Fatal(err)
			}
			// Four stars: a heart, and no longer archived.
			if _, err := db.Exec(`UPDATE RKVersion SET mainRating = 4 WHERE uuid = 'v6'`); err != nil {
				t.Fatal(err)
			}
			db.Close()
			root := t.TempDir()
			catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer catalog.Close()
			var plan ImportPlan
			if cameraFirst {
				importInto(t, camera, root, "2014", catalog)
				plan, _ = importInto(t, library, root, "2013", catalog)
			} else {
				importInto(t, library, root, "2013", catalog)
				importInto(t, camera, root, "2014", catalog)
				plan.Turned = 1
			}
			original := Key{hashAt(t, filepath.Join(camera, "fuji/DSCF7001.JPG")), "ron"}
			o, err := catalog.Photo(original)
			_, turn, _ := catalog.EditOf(original, "")
			if err != nil || !o.Favorite || turn != 1 || plan.Turned != 1 {
				t.Fatalf("hearted %v, turned %d (%v); the look counts %d turned: want the preview's heart and turn", o.Favorite, turn, err, plan.Turned)
			}
			// The person takes the heart away and turns it back: the same
			// library again gives neither, and its look counts neither.
			if _, err := catalog.Mark(Favorite, []Key{original}, false); err != nil {
				t.Fatal(err)
			}
			if _, _, err := catalog.Turn(original, "", 3); err != nil {
				t.Fatal(err)
			}
			plan, _ = importInto(t, library, root, "2013 again", catalog)
			o, err = catalog.Photo(original)
			_, turn, _ = catalog.EditOf(original, "")
			if err != nil || o.Favorite || turn != 0 || plan.Hearts != 0 || plan.Turned != 0 {
				t.Errorf("again: hearted %v, turned %d (%v); the look counts %d hearts, %d turned: want none", o.Favorite, turn, err, plan.Hearts, plan.Turned)
			}
		})
	}
	t.Run("preview in the Trash", func(t *testing.T) {
		library, camera, previewFile := yearsApart(t)
		root := t.TempDir()
		catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer catalog.Close()
		importInto(t, library, root, "2013", catalog)
		if _, err := catalog.Mark(Trashed, []Key{{hashAt(t, previewFile), "ron"}}, true); err != nil {
			t.Fatal(err)
		}
		plan, done := importInto(t, camera, root, "2014", catalog)
		if plan.Photos != 0 || plan.Replaced != 0 || done.Placed != 0 {
			t.Errorf("the look brings %d, replacing %d; the copy placed %d: want the original out with its preview", plan.Photos, plan.Replaced, done.Placed)
		}
	})
}

// A preview its app drew with a brush no edit has is no copy of its original,
// nor the other way round: together, or one after the other in either order,
// both are in the library, the original as an edit shows it, the preview named
// for its app, of the same moment, with one heart for the two. Any of it
// imported again adds nothing.
func TestAPreviewNoEditDrawsIsBesideItsOriginal(t *testing.T) {
	t.Parallel()
	for _, order := range []string{"together", "library first", "camera first"} {
		t.Run(order, func(t *testing.T) {
			library, camera, previewFile := yearsApart(t)
			db, err := sql.Open("sqlite", aperture3DB(filepath.Join(library, "aperture #2013 100%.aplibrary")))
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range []string{
				`UPDATE RKVersion SET mainRating = 5, imageDate = 399801600, imageTimeZoneName = 'GMT' WHERE uuid = 'v6'`,
				`INSERT INTO RKImageAdjustment (name, versionUuid, isEnabled, adjIndex) VALUES ('DGGNGDodgeOperation', 'v6', 1, 2)`,
			} {
				if _, err := db.Exec(s); err != nil {
					t.Fatal(err)
				}
			}
			db.Close()
			var steps []string
			switch order {
			case "together":
				if err := os.Rename(filepath.Join(camera, "fuji"), filepath.Join(library, "fuji")); err != nil {
					t.Fatal(err)
				}
				camera, steps = library, []string{library}
			case "library first":
				steps = []string{library, camera}
			default:
				steps = []string{camera, library}
			}
			root := t.TempDir()
			catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer catalog.Close()
			// The others of the fixture have hearts too: only these two count.
			beside, replaced, unapplied := 0, 0, 0
			for i, dir := range steps {
				plan, done := importInto(t, dir, root, fmt.Sprint(i), catalog)
				beside, replaced, unapplied = beside+plan.Beside, replaced+done.Replaced, unapplied+plan.Unapplied
				if plan.Photos != done.Placed {
					t.Errorf("the look brings %d, the copy %d", plan.Photos, done.Placed)
				}
			}
			original := Key{hashAt(t, filepath.Join(camera, "fuji/DSCF7001.JPG")), "ron"}
			preview := Key{hashAt(t, previewFile), "ron"}
			check := func(when string) {
				t.Helper()
				o, err := catalog.Photo(original)
				p, err2 := catalog.Photo(preview)
				if err != nil || err2 != nil {
					t.Fatalf("%s: the original %v, the preview %v: want both in", when, err, err2)
				}
				if o.Favorite == p.Favorite {
					t.Errorf("%s: hearts %v and %v, want one", when, o.Favorite, p.Favorite)
				}
				// Aperture turned it: the original is shown so, the preview is.
				_, turn, _ := catalog.EditOf(original, "")
				if _, its, _ := catalog.EditOf(preview, ""); turn != 1 || its != 0 {
					t.Errorf("%s: turned %d and %d, want 1 and 0", when, turn, its)
				}
				if order != "library first" && (p.Name != "DSCF7001 (Aperture).jpg" || p.Favorite) {
					t.Errorf("%s: the preview is %s, heart %v", when, p.Name, p.Favorite)
				}
				if order != "library first" && !o.Taken.Equal(p.Taken) {
					t.Errorf("%s: taken %v and %v", when, o.Taken, p.Taken)
				}
			}
			check(order)
			if want := map[bool]int{false: 1, true: 0}[order == "library first"]; beside != want || replaced != 0 || unapplied != 0 {
				t.Errorf("%d beside, %d replaced, %d for later; want %d, 0, 0", beside, replaced, unapplied, want)
			}
			for i, dir := range steps {
				if plan, done := importInto(t, dir, root, fmt.Sprint("again ", i), catalog); plan.Photos != 0 || done.Placed != 0 || plan.Hearts != 0 {
					t.Errorf("again, %d and %d come in, %d hearts", plan.Photos, done.Placed, plan.Hearts)
				}
			}
			check("again")
		})
	}
}

// A catalog from before the marks given are kept gets their table, once.
func TestMarksGivenAreKeptInAnOlderCatalog(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "catalog.db")
	c, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	olderAt(t, path, previewsSince, `DROP TRIGGER marks_given_forgotten; DROP TABLE marks_given`)
	c, err = OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var version int
	if kept, err := hasTable(c.db, "marks_given"); err != nil || !kept {
		t.Fatalf("no table of the marks given: %v", err)
	}
	if err := c.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != saidSince {
		t.Errorf("version %d %v", version, err)
	}
}

// A catalog whose previews were made by their draft, with a crop and no
// look, gets the look: the phone's backup reads it.
func TestPreviewsOfTheDraftGetTheirLook(t *testing.T) {
	t.Parallel()
	for _, version := range []int{editsSince, givenSince} {
		t.Run(fmt.Sprint(version), func(t *testing.T) { previewsOfTheDraftGetTheirLook(t, version) })
	}
}

func previewsOfTheDraftGetTheirLook(t *testing.T, version int) {
	path := filepath.Join(t.TempDir(), "catalog.db")
	c, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	olderAt(t, path, version, `DROP INDEX previews_by_name; ALTER TABLE previews DROP COLUMN look; ALTER TABLE previews ADD COLUMN crop TEXT NOT NULL DEFAULT ''; CREATE INDEX previews_by_name ON previews(name)`)
	c, err = OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var look bool
	if err := c.db.QueryRow(`SELECT ` + previewsLook).Scan(&look); err != nil || !look {
		t.Fatalf("previews without look: %v", err)
	}
	if _, err := c.db.Exec(`SELECT v.look FROM previews v`); err != nil {
		t.Error(err)
	}
	// One whose links are still to be found keeps its version until they are.
	want := saidSince
	if version == editsSince {
		want = editsSince
	}
	var now int
	if err := c.db.QueryRow(`PRAGMA user_version`).Scan(&now); err != nil || now != want {
		t.Errorf("version %d %v, want %d", now, err, want)
	}
}

// The pictures a look compares are one count: those of a library's
// previews with their originals in the folder, then, counted on, those of
// its previews with their originals in the library.
func TestALooksPicturesComparedAreOneCount(t *testing.T) {
	t.Parallel()
	library, camera, _ := yearsApart(t)
	var told []progress.Event
	emit := func(e progress.Event) {
		if e.Stage == progress.Compare {
			told = append(told, e)
		}
	}
	// Its original in the folder: its pictures seen, a count of their own.
	both := t.TempDir()
	if err := os.Rename(library, filepath.Join(both, "library")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(camera, filepath.Join(both, "camera")); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFolder(context.Background(), both, nil, emit)
	n := f.compared
	if err != nil || n == 0 || len(told) != n || told[n-1] != (progress.Event{Stage: progress.Compare, N: n, Of: n}) {
		t.Fatalf("in the folder: %d compared, told %+v (%v); want %[1]d of %[1]d", n, told, err)
	}
	// Its original in the library: counted on from those.
	root := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	importInto(t, filepath.Join(both, "camera"), root, "2014", catalog)
	f, err = ReadFolder(context.Background(), filepath.Join(both, "library"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.compared, told = n, nil
	if _, err := LookAt(context.Background(), f.Root, f, catalog, PlanOptions{Profile: "ron", Root: root}, emit); err != nil {
		t.Fatal(err)
	}
	if len(told) != 2 || told[0] != (progress.Event{Stage: progress.Compare, N: n + 1, Of: n + 2}) || told[1] != (progress.Event{Stage: progress.Compare, N: n + 2, Of: n + 2}) {
		t.Errorf("in the library: told %+v, want %d and %d of %[3]d", told, n+1, n+2)
	}
}
