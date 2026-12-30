// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
)

// importEnded waits for the import going on to end, and is where it stands.
func importEnded(t *testing.T, im *Importing) ImportState {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for im.State().Running {
		if time.Now().After(deadline) {
			t.Fatal("the import did not end")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return im.State()
}

// The window's import: a look at the card, then the copy, the plan kept
// beside what came in for the screen that shows both.
func TestTheWindowPlansThenImports(t *testing.T) {
	config(t)
	root := t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(t.TempDir(), "card")
	if err := os.MkdirAll(filepath.Join(card, "DCIM"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"DSCF0001.JPG", "DSCF0002.JPG"} {
		if err := os.WriteFile(filepath.Join(card, "DCIM", name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var im Importing
	if now := im.Now(); now != nil {
		t.Errorf("before any: %+v", now)
	}
	if err := im.Plan(ImportAsk{Dir: card, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	s := importEnded(t, &im)
	if s.Error != "" || s.Plan == nil || s.Plan.Photos != 2 {
		t.Fatalf("plan: %+v", s)
	}
	if now := im.Now(); now == nil || now.Doing != "ready" || now.Name != s.Top {
		t.Errorf("read, not copied: %+v", now)
	}
	// The card and the library share the test's disk: a link is offered,
	// and the probe that found it out is not left behind.
	if !s.CanLink {
		t.Error("a folder on the library's disk is not offered a link")
	}
	if probes, _ := filepath.Glob(filepath.Join(root, ".homewend", "link-probe-*")); len(probes) > 0 {
		t.Errorf("probes left: %v", probes)
	}
	if err := im.Import(ImportAsk{Dir: card, Profile: "../out"}); !errors.Is(err, ErrBadProfile) {
		t.Errorf("a profile outside the library: %v", err)
	}
	if err := im.Import(ImportAsk{Dir: card, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	if err := im.Import(ImportAsk{Dir: card, Profile: "ron"}); err != nil && !errors.Is(err, ErrImportRunning) {
		t.Errorf("a second import while one runs: %v", err)
	}
	s = importEnded(t, &im)
	if s.Error != "" || s.Imported == nil || s.Imported.Placed != 2 {
		t.Fatalf("import: %+v", s)
	}
	if now := im.Now(); now != nil {
		t.Errorf("copied: %+v", now)
	}
	if s.Plan == nil || s.Plan.Photos != 2 {
		t.Errorf("the plan of the same card was not kept: %+v", s.Plan)
	}
}

// A tick in the window is counted from the look before, at once, with no
// file read again: the window does not freeze on a folder of thousands. A
// look for another person reads again.
func TestATickIsCountedAtOnce(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	card := t.TempDir()
	for _, name := range []string{"DSCF0001.JPG", "DSCF0002.JPG"} {
		if err := os.MkdirAll(filepath.Join(card, "DCIM"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(card, "DCIM", name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var im Importing
	if err := im.Plan(ImportAsk{Dir: card, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	importEnded(t, &im)
	// Gone after the look: a look again would not count it.
	if err := os.Remove(filepath.Join(card, "DCIM", "DSCF0002.JPG")); err != nil {
		t.Fatal(err)
	}
	out := ImportAsk{Dir: card, Profile: "ron", Recount: true, Asked: library.Asked{Choice: &library.Choice{Out: []string{"DCIM"}}}}
	if err := im.Plan(out); err != nil {
		t.Fatal(err)
	}
	if s := im.State(); s.Running || s.Plan == nil || s.Plan.Photos != 0 || s.Choice == nil {
		t.Fatalf("ticked out: %+v, want it counted at once, none in", s)
	}
	if err := im.Plan(ImportAsk{Dir: card, Profile: "ron", Recount: true}); err != nil {
		t.Fatal(err)
	}
	if s := im.State(); s.Running || s.Plan.Photos != 2 {
		t.Errorf("ticked in: %+v, want both, as the look read them", s.Plan)
	}
	// A folder named that is no group is said, as a look says it.
	if err := im.Plan(ImportAsk{Dir: card, Profile: "ron", Recount: true, Asked: library.Asked{Choice: &library.Choice{In: []string{"nowhere"}}}}); err != nil {
		t.Fatal(err)
	}
	if s := im.State(); s.Running || s.Error == "" {
		t.Errorf("a folder that is no group: %+v", s)
	}
	// A look asked, not a recount, reads the card again: what changed on
	// it is seen. So does a recount for another person.
	if err := im.Plan(ImportAsk{Dir: card, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	if s := importEnded(t, &im); s.Plan == nil || s.Plan.Photos != 1 {
		t.Errorf("a look again: %+v, want the card read again", s.Plan)
	}
	if err := im.Plan(ImportAsk{Dir: card, Profile: "ann", Recount: true}); err != nil {
		t.Fatal(err)
	}
	if s := importEnded(t, &im); s.Plan == nil || s.Plan.Photos != 1 {
		t.Errorf("another person's look: %+v, want the card read again", s.Plan)
	}
}

// A card gone is named, for the screen that waits for it to come back.
func TestTheWindowNamesACardTakenOut(t *testing.T) {
	var gone, space ImportState
	if importProblem(FolderGoneError{Dir: "/media/card"}, &gone); gone.Problem != "taken-out" {
		t.Errorf("problem %q", gone.Problem)
	}
	if importProblem(NoSpaceError{Need: 5, Free: 1}, &space); space.Problem != "no-space" || space.Need != 5 {
		t.Errorf("problem %q, need %d", space.Problem, space.Need)
	}
}

// Files that are not a takeout's photos are named, for the screen to say
// what to choose instead: the one that is no part, by its name.
func TestTheWindowNamesFilesThatAreNoTakeout(t *testing.T) {
	var s, denied ImportState
	if importProblem(&fs.PathError{Op: "mkdir", Path: "/library", Err: fs.ErrPermission}, &denied); denied.Problem != "no-permission" {
		t.Errorf("denied: problem %q", denied.Problem)
	}
	if importProblem(ErrNoPhotos, &s); s.Problem != "no-photos" {
		t.Errorf("problem %q", s.Problem)
	}
	s.failed(NotAPartError{Path: filepath.Join("downloads", "notes.txt")})
	if s.Problem != "not-a-part" || s.Name != "notes.txt" {
		t.Errorf("%+v", s)
	}
}

// A copy waiting for its card, ended by the person, is stopped: the card,
// or another with its name, coming back does not carry it on.
func TestEndingACopyWaitingForItsCardStopsIt(t *testing.T) {
	im := Importing{state: ImportState{ImportAsk: ImportAsk{Dir: "/media/EOS_DIGITAL"}, Kind: "import", Problem: "taken-out", Error: "taken out"}}
	<-im.Stop()
	s := im.State()
	if s.Problem != "" || s.Error != "" || !s.Stopped {
		t.Errorf("after the end: %+v", s)
	}
}

// A stop is heard while a card is read, between two files.
func TestALookAtACardStops(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	card := t.TempDir()
	for i := range 50 {
		if err := os.WriteFile(filepath.Join(card, fmt.Sprintf("IMG_%04d.JPG", i)), []byte{byte(i)}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, err := PlanImport(ctx, card, library.PlanOptions{Profile: "ron"}, func(e progress.Event) {
		if e.N == 3 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err %v, want the look stopped", err)
	}
}

// A card taken out while it is read is said as taken out, not as a plan of
// unreadable files; and one already gone when asked for, too.
func TestACardTakenOutWhileReadIsSaid(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(t.TempDir(), "card")
	if err := os.MkdirAll(card, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		if err := os.WriteFile(filepath.Join(card, fmt.Sprintf("IMG_%04d.JPG", i)), []byte{byte(i)}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := PlanImport(context.Background(), card, library.PlanOptions{Profile: "ron"}, func(e progress.Event) {
		if e.N == 3 {
			os.RemoveAll(card)
		}
	})
	var gone FolderGoneError
	if !errors.As(err, &gone) {
		t.Errorf("taken out while read: %v", err)
	}
	if _, err := PlanImport(context.Background(), card, library.PlanOptions{Profile: "ron"}, nil); !errors.As(err, &gone) {
		t.Errorf("gone before: %v", err)
	}
	if _, err := Import(context.Background(), card, "ron", "", library.ImportOptions{}, nil); !errors.As(err, &gone) {
		t.Errorf("gone before the copy: %v", err)
	}
}

// Carried on with the card still out, a copy stays a card's, and what came
// in before it went out is still what the screen shows, kept as the same
// import.
func TestACopyCarriedOnWithTheCardOutKeepsWhatCameIn(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "EOS_DIGITAL")
	before := &library.Imported{Placed: 300}
	im := Importing{state: ImportState{ImportAsk: ImportAsk{Dir: gone}, Kind: "import", Card: true, Imported: before, Problem: "taken-out", Error: "taken out", Record: "eos"}}
	if err := im.Import(ImportAsk{Dir: gone, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	s := importEnded(t, &im)
	if s.Problem != "taken-out" || !s.Card {
		t.Errorf("state %+v, want a card still taken out", s)
	}
	if now := im.Now(); now == nil || now.Doing != "waiting" {
		t.Errorf("its card out: %+v", now)
	}
	if s.Imported == nil || s.Imported.Placed != 300 {
		t.Errorf("came in: %+v, want the 300 from before", s.Imported)
	}
	if s.Record != "eos" {
		t.Errorf("kept as %q, want the import carried on", s.Record)
	}
	// A new look at it has no plan but its own.
	im.state.Plan = &library.ImportPlan{Photos: 7}
	if err := im.Plan(ImportAsk{Dir: gone, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	if s := importEnded(t, &im); s.Plan != nil {
		t.Errorf("an old plan shown for a new look: %+v", s.Plan)
	}
}

// A photo of the card looked at has its thumbnail; a path the look did not
// read has none, whatever it names.
func TestTheWindowShowsACardsPhotosSmall(t *testing.T) {
	config(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	card := t.TempDir()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 64, 48)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(card, "DCIM"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(card, "DCIM", "IMG_0001.JPG"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	var im Importing
	if err := im.Plan(ImportAsk{Dir: card, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	if s := importEnded(t, &im); s.Plan == nil || len(s.Plan.Files) != 1 || s.Plan.Files[0].Path != "DCIM/IMG_0001.JPG" {
		t.Fatalf("files: %+v", s.Plan)
	}
	path, err := im.Thumbnail(context.Background(), "DCIM/IMG_0001.JPG")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("no thumbnail made: %v", err)
	}
	// The look did not read it whole: read for its thumbnail, once.
	if len(im.read) != 1 {
		t.Errorf("read for the thumbnail: %v, want the photo once", im.read)
	}
	// Through a link to the folder, as a home on Fedora Silverblue or a
	// Mac's /tmp is, the same photo is found.
	via := filepath.Join(t.TempDir(), "via")
	if err := os.Symlink(card, via); err != nil {
		t.Fatal(err)
	}
	if err := im.Plan(ImportAsk{Dir: via, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	importEnded(t, &im)
	if _, err := im.Thumbnail(context.Background(), "DCIM/IMG_0001.JPG"); err != nil {
		t.Errorf("through a link: %v", err)
	}
	for _, other := range []string{"../../etc/passwd", "DCIM/IMG_0002.JPG"} {
		if _, err := im.Thumbnail(context.Background(), other); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v, want none", other, err)
		}
	}
}

// The copy counts what came in by month, as the window shows it.
func TestTheWindowCountsACopyByMonth(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(t.TempDir(), "card")
	if err := os.MkdirAll(filepath.Join(card, "DCIM"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A.JPG", "B.JPG"} {
		if err := os.WriteFile(filepath.Join(card, "DCIM", name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var im Importing
	given := []library.Redate{{Names: []string{"A.JPG"}, When: time.Date(2025, 9, 14, 10, 0, 0, 0, time.UTC)}}
	if err := im.Import(ImportAsk{Asked: library.Asked{Redates: given}, Dir: card, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	s := importEnded(t, &im)
	if s.Filed["2025"][9] != 1 || s.Filed[""][0] != 1 {
		t.Errorf("filed %v, want one in 2025-09 and one undated", s.Filed)
	}
}

func TestTheVideosFiledAreCountedByYear(t *testing.T) {
	var s ImportState
	s.record(progress.Event{Stage: progress.Filed, Name: "2024", N: 5})
	s.record(progress.Event{Stage: progress.Filed, Name: "2024", N: 5, Note: "video"})
	s.record(progress.Event{Stage: progress.Filed, Name: "2024", N: 5, Note: "raw"})
	if s.Filed["2024"][5] != 3 || s.FiledVideos["2024"] != 1 {
		t.Errorf("filed %v, videos %v: want 3 in May 2024, 1 of them a video", s.Filed, s.FiledVideos)
	}
}

// What a copy brought is its own new photos: not one already in the
// library, not one that came from elsewhere meanwhile.
func TestArrivedAreTheCopysOwn(t *testing.T) {
	config(t)
	root := t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	write := func(card, name, body string) {
		if err := os.MkdirAll(filepath.Join(card, "DCIM"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(card, "DCIM", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := filepath.Join(t.TempDir(), "laptop")
	write(before, "A.JPG", "a")
	if _, err := Import(context.Background(), before, "ron", "", library.ImportOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	var im Importing
	if list, err := im.Arrived(6); err != nil || len(list.Photos) != 0 {
		t.Fatalf("before any copy: %+v, %v", list, err)
	}
	card := filepath.Join(t.TempDir(), "camera")
	write(card, "A.JPG", "a")
	write(card, "B.JPG", "b")
	if err := im.Import(ImportAsk{Dir: card, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	importEnded(t, &im)
	catalog, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	catalog.Put(library.Photo{Hash: "phone", Profile: "ron", Path: "ron/phone.jpg", Name: "phone.jpg"})
	catalog.Close()
	list, err := im.Arrived(6)
	if err != nil || len(list.Photos) != 1 || list.Photos[0].Name != "B.JPG" {
		t.Errorf("arrived %+v, %v; want B.JPG alone", list, err)
	}
}

func TestPlanImportCountsBothApertureComparisonsTogether(t *testing.T) {
	config(t)
	root, card := t.TempDir(), t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	writePhoto := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("photo"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writePhoto(filepath.Join(card, "first.jpg"))
	writePhoto(filepath.Join(root, "ron", "second.jpg"))
	if err := os.MkdirAll(filepath.Dir(catalogPath(root)), 0o755); err != nil {
		t.Fatal(err)
	}
	catalog, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	err = catalog.Put(library.Photo{Hash: "second", Profile: "ron", Path: "ron/second.jpg", Name: "second.jpg", Bytes: 5})
	catalog.Close()
	if err != nil {
		t.Fatal(err)
	}

	aperture := filepath.Join(card, "Trip.aplibrary")
	writePhoto(filepath.Join(aperture, "Previews", "v1", "first.jpg"))
	writePhoto(filepath.Join(aperture, "Previews", "v2", "second.jpg"))
	dbDir := filepath.Join(aperture, "Database", "apdb")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dbDir, "Library.apdb"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE RKAdminData (propertyName, propertyValue);
		CREATE TABLE RKFolder (uuid, name, parentFolderUuid, isMagic);
		CREATE TABLE RKAlbum (modelId, name, folderUuid, albumSubclass, isMagic);
		CREATE TABLE RKAlbumVersion (versionId, albumId);
		CREATE TABLE RKMaster (uuid, fileName, imagePath, fileIsReference, fileSize, imageDate);
		CREATE TABLE RKVersion (modelId, uuid, projectUuid, imageDate, imageTimeZoneName,
			isInTrash, mainRating, isFlagged, rotation, isOriginal, masterWidth,
			masterHeight, masterUuid, versionNumber);
		INSERT INTO RKMaster VALUES ('m1', 'first.jpg', '', 1, 5, NULL),
			('m2', 'second.jpg', '', 1, 5, NULL);
		INSERT INTO RKVersion (modelId, uuid, isOriginal, masterUuid, versionNumber)
			VALUES (1, 'v1', 1, 'm1', 1), (2, 'v2', 1, 'm2', 1);
	`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}

	var counts [][2]int
	_, err = PlanImport(t.Context(), card, library.PlanOptions{Profile: "ron"}, func(e progress.Event) {
		if e.Stage == progress.Compare {
			counts = append(counts, [2]int{e.N, e.Of})
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]int{{1, 2}, {2, 2}, {3, 4}, {4, 4}}
	if !slices.Equal(counts, want) {
		t.Errorf("picture counts = %v, want %v", counts, want)
	}
}

func TestAnAppsRecordsArePartOfALookOnly(t *testing.T) {
	look := ImportState{Kind: "plan"}
	look.record(progress.Event{Stage: progress.Catalog, N: 3, Of: 10})
	if look.Catalogued != 10 || look.Stage != progress.Catalog || look.N != 3 {
		t.Errorf("a look's records: %+v", look)
	}
	// Its pictures compared are a step of their own, its records kept.
	look.record(progress.Event{Stage: progress.Compare, N: 8, Of: 8})
	if look.Catalogued != 10 || look.Stage != progress.Compare || look.N != 8 || look.Compared != 8 {
		t.Errorf("a look's pictures compared: %+v", look)
	}
	copying := ImportState{Kind: "import"}
	copying.record(progress.Event{Stage: progress.Catalog, N: 3, Of: 10})
	copying.record(progress.Event{Stage: progress.Compare, N: 3, Of: 10})
	if copying.Catalogued != 0 || copying.Stage != "" {
		t.Errorf("a copy's records counted: %+v", copying)
	}
}

func TestTheKeptFilesReplaceThePhotosCount(t *testing.T) {
	s := ImportState{Kind: "import"}
	s.record(progress.Event{Stage: progress.Copy, N: 1, Of: 1, Name: "B.JPG", Done: 5, Total: 5})
	s.record(progress.Event{Stage: progress.Keep, N: 1, Of: 40})
	if s.Stage != progress.Keep || s.N != 1 || s.Of != 40 || s.Name != "" || s.Done != 0 || s.Total != 0 {
		t.Errorf("after the photos: %+v", s)
	}
}

// A zip that does not open is named, and so is a photo the folder lost, or
// has twice, since it was looked at.
func TestTheWindowNamesTheFileThatStopsAnImport(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	zip := filepath.Join(t.TempDir(), "takeout-002.zip")
	if err := os.WriteFile(zip, []byte("cut short"), 0o644); err != nil {
		t.Fatal(err)
	}
	var im Importing
	if err := im.Takeout(ImportAsk{Zips: []string{zip}, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	if s := importEnded(t, &im); s.Problem != "damaged" || s.Name != "takeout-002.zip" {
		t.Errorf("damaged: %q %q", s.Problem, s.Name)
	}
	for problem, err := range map[string]error{
		"unknown-name":   library.UnknownNameError{Name: "DCIM/IMG_1.JPG"},
		"ambiguous-name": library.AmbiguousNameError{Name: "DCIM/IMG_1.JPG"},
	} {
		var s ImportState
		s.failed(err)
		if s.Problem != problem || s.Name != "DCIM/IMG_1.JPG" {
			t.Errorf("%s: %q %q", problem, s.Problem, s.Name)
		}
	}
}
