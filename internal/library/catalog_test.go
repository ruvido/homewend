// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCountsByYear(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	put := func(hash string, taken time.Time) {
		if err := c.Put(Photo{Hash: hash, Path: hash, Name: hash, Taken: taken}); err != nil {
			t.Fatal(err)
		}
	}
	put("a", time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC))
	put("b", time.Date(2024, 9, 1, 0, 0, 0, 0, time.UTC))
	put("c", time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC))
	put("d", time.Time{})

	got, err := c.CountsByYear(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got["2024"] != 2 || got["2019"] != 1 || got[""] != 1 || len(got) != 3 {
		t.Fatalf("got %v", got)
	}
}

// Hiding a person leaves out the photos of their library, whatever brought
// them, and their albums; a photo of no profile yet is nobody's to hide.
func TestHiddenProfilesFilterThePhotos(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	y := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	for _, k := range []Key{{"a", "ann"}, {"b", "bo"}, {"c", ""}, {"d", "ann"}} {
		c.Put(Photo{Hash: k.Hash, Profile: k.Profile, Path: k.Profile + "/" + k.Hash, Name: k.Hash, Taken: y})
	}
	c.addOwner(Key{"d", "ann"}, "google/bo@x") // bo's account brought it to ann's library
	c.addAlbum("Trip", Key{"a", "ann"}, "google/ann@x")
	c.addAlbum("Kids", Key{"b", "bo"}, "google/bo@x")

	for _, x := range []struct {
		hidden []string
		want   int
		albums []AlbumCount
	}{
		{nil, 4, []AlbumCount{importedAlbum("google/bo@x", "Kids", 1), importedAlbum("google/ann@x", "Trip", 1)}},
		{[]string{"bo"}, 3, []AlbumCount{importedAlbum("google/ann@x", "Trip", 1)}},
		{[]string{"ann"}, 2, []AlbumCount{importedAlbum("google/bo@x", "Kids", 1)}},
		{[]string{"ann", "bo"}, 1, []AlbumCount{}},
	} {
		years, err := c.CountsByYear(x.hidden)
		if err != nil || years["2024"] != x.want {
			t.Errorf("%v hidden: %v %v, want %d", x.hidden, years, err, x.want)
		}
		if page, err := c.Page(Filter{Hidden: x.hidden}); err != nil || len(page) != x.want || slices.ContainsFunc(page, func(p Photo) bool { return slices.Contains(x.hidden, p.Profile) }) {
			t.Errorf("%v hidden: page %+v %v", x.hidden, page, err)
		}
		if albums, err := c.AlbumsByOwner(x.hidden); err != nil || !slices.Equal(albums, x.albums) {
			t.Errorf("%v hidden: albums %+v %v", x.hidden, albums, err)
		}
	}
}

// A photo two people have is one tile: the counts take it once, in a year,
// an album and each state; one person's copy archived is in both lists.
func TestAPhotoOfTwoIsCountedOnce(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	y := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	for _, k := range []Key{{"a", "ann"}, {"a", "bo"}, {"b", "ann"}, {"b", "bo"}} {
		if err := c.Put(Photo{Hash: k.Hash, Profile: k.Profile, Path: k.Profile + "/" + k.Hash, Name: k.Hash, Taken: y}); err != nil {
			t.Fatal(err)
		}
		c.addAlbum("Trip", k, "")
	}
	for _, k := range []Key{{"a", "ann"}, {"a", "bo"}, {"b", "bo"}} {
		if _, err := c.Mark(Favorite, []Key{k}, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Mark(Archived, []Key{{"b", "bo"}}, true); err != nil {
		t.Fatal(err)
	}
	if years, err := c.CountsByYear(nil); err != nil || years["2024"] != 2 {
		t.Errorf("years %v %v, want 2", years, err)
	}
	if archived, trashed, favorite, _, err := c.CountsByState(nil); err != nil || archived != 1 || trashed != 0 || favorite != 2 {
		t.Errorf("states %d %d %d %v, want 1 0 2", archived, trashed, favorite, err)
	}
	if albums, err := c.AlbumsByOwner(nil); err != nil || len(albums) != 1 || albums[0].Count != 2 {
		t.Errorf("albums %+v %v, want one of 2", albums, err)
	}
}

func TestLatestAndAbout(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, h := range []string{"a", "b", "c"} {
		c.Put(Photo{Hash: h, Path: h, Name: h})
	}
	c.addAlbum("Trip", Key{Hash: "b"}, "ann@x")
	c.addOwner(Key{Hash: "b"}, "ann@x")
	latest, err := c.Latest(2, 0, "")
	if err != nil || len(latest) != 2 || latest[0].Hash != "c" || latest[1].Hash != "b" {
		t.Fatalf("latest %+v, %v", latest, err)
	}
	// The same photo in another library, recorded long before, follows it.
	c.Put(Photo{Hash: "c", Path: "sam/c", Name: "c", Profile: "sam"})
	c.Put(Photo{Hash: "d", Path: "d", Name: "d"})
	latest, err = c.Latest(2, 0, "")
	if err != nil || len(latest) != 3 || latest[0].Hash != "d" || latest[1].Key() != (Key{Hash: "c", Profile: "sam"}) || latest[2].Key() != (Key{Hash: "c"}) {
		t.Fatalf("latest with a copy %+v, %v", latest, err)
	}
	// It says what the viewer does: when it was taken, how that is known and
	// its heart.
	taken := time.Date(2014, 6, 8, 16, 51, 23, 0, time.UTC)
	c.Put(Photo{Hash: "e", Path: "e", Name: "e", Taken: taken, Source: FromName})
	if _, err := c.Mark(Favorite, []Key{{Hash: "e"}}, true); err != nil {
		t.Fatal(err)
	}
	if latest, err = c.Latest(1, 0, ""); err != nil || len(latest) != 1 || !latest[0].Taken.Equal(taken) || latest[0].Source != FromName || !latest[0].Favorite {
		t.Errorf("latest %+v, %v; want its date, %v, and its heart", latest, err, taken)
	}
	albums, accounts, err := c.About(Key{Hash: "b"})
	if err != nil || len(albums) != 1 || albums[0] != "Trip" || len(accounts) != 1 || accounts[0] != "ann@x" {
		t.Fatalf("about: %v %v %v", albums, accounts, err)
	}
}

func TestATurnIsKeptAndComesRound(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Put(Photo{Hash: "a", Path: "a", Name: "a"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 2, 3, 0, 1} {
		if got, _, err := c.Turn(Key{Hash: "a"}, "", 1); err != nil || got != want {
			t.Fatalf("turned to %d, %v; want %d", got, err, want)
		}
	}
	// Put again, as an import that finds it does: the turn stays.
	if err := c.Put(Photo{Hash: "a", Path: "a", Name: "a"}); err != nil {
		t.Fatal(err)
	}
	if page, err := c.Page(Filter{}); err != nil || len(page) != 1 || page[0].Turn != 1 {
		t.Fatalf("%+v, %v: want one photo turned once", page, err)
	}
	if _, _, err := c.Turn(Key{Hash: "nope"}, "", 1); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("an unknown photo turned: %v", err)
	}
}

// An archived photo leaves the grid and the years, stays in its albums and
// in the archive, and only its profile's folder archives it.
func TestAnArchivedPhoto(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	taken := time.Date(2020, 5, 1, 0, 0, 0, 0, time.UTC)
	for _, h := range []string{"a", "b"} {
		if err := c.Put(Photo{Hash: h, Profile: "ron", Path: "ron/" + h, Name: h, Taken: taken}); err != nil {
			t.Fatal(err)
		}
	}
	c.addAlbum("Trip", Key{"a", "ron"}, "")
	if done, _ := c.Mark(Archived, []Key{{"a", "ann"}}, true); len(done) != 0 {
		t.Errorf("another profile archived %v", done)
	}
	for range 2 { // twice: archiving is idempotent
		if done, err := c.Mark(Archived, []Key{{"a", "ron"}, {"zz", "ron"}}, true); err != nil || len(done) != 1 {
			t.Fatalf("archived %v %v, want a", done, err)
		}
	}
	grid, _ := c.Page(Filter{Grid: true})
	album, _ := c.Page(Filter{Only: inAlbum(t, c, "", "Trip")})
	archive, _ := c.Page(Filter{Archived: true})
	years, _ := c.CountsByYear(nil)
	if every, _ := c.Page(Filter{}); len(every) != 2 { // Relayout's: every photo
		t.Errorf("every photo: %v", every)
	}
	if len(grid) != 1 || grid[0].Hash != "b" || len(album) != 1 || len(archive) != 1 || archive[0].Hash != "a" || years["2020"] != 1 {
		t.Errorf("grid %v album %v archive %v years %v", grid, album, archive, years)
	}
	if done, _ := c.Mark(Archived, []Key{{"a", "ron"}}, false); len(done) != 1 {
		t.Errorf("unarchived %v", done)
	}
	if grid, _ := c.Page(Filter{Grid: true}); len(grid) != 2 {
		t.Errorf("back: %v", grid)
	}
}

// The Favorites are the photos with a heart of the profiles shown, archived
// ones too, those in the Trash not; the counts of the states are their lists'.
func TestTheFavorites(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	empty := func(what string) {
		if a, tr, f, _, err := c.CountsByState(nil); a != 0 || tr != 0 || f != 0 || err != nil {
			t.Errorf("%s: %d %d %d %v", what, a, tr, f, err)
		}
	}
	empty("no photo")
	keys := map[string]Key{}
	for i, h := range []string{"a", "b", "c", "d", "e"} {
		k := Key{h, "ann"}
		if h == "a" || h == "c" {
			k.Profile = "ron"
		}
		keys[h] = k
		taken := time.Date(2020, 5, 1+i, 0, 0, 0, 0, time.UTC)
		if err := c.Put(Photo{Hash: h, Profile: keys[h].Profile, Path: keys[h].Profile + "/" + h, Name: h, Taken: taken}); err != nil {
			t.Fatal(err)
		}
	}
	empty("no state")
	for state, hashes := range map[State]string{Favorite: "abcd", Archived: "bce", Trashed: "ce"} {
		for _, h := range hashes {
			if done, err := c.Mark(state, []Key{keys[string(h)]}, true); err != nil || len(done) != 1 {
				t.Fatalf("%s %c: %v %v", state, h, done, err)
			}
		}
	}
	for _, x := range []struct {
		hidden []string
		want   string
	}{
		{nil, "dba"},
		{[]string{"ann"}, "a"},
		{[]string{"ron"}, "db"},
		{[]string{"ann", "ron"}, ""},
	} {
		page, err := c.Page(Filter{Favorite: true, Hidden: x.hidden})
		got := ""
		for _, p := range page {
			got += p.Hash
		}
		if err != nil || got != x.want {
			t.Errorf("favorites with %v hidden: %q %v, want %q", x.hidden, got, err, x.want)
		}
		archived, trashed, favorite, _, err := c.CountsByState(x.hidden)
		if err != nil {
			t.Fatal(err)
		}
		for i, f := range []Filter{{Archived: true}, {Trashed: true}, {Favorite: true}} {
			f.Hidden = x.hidden
			if n, err := c.Count(f); err != nil || n != []int{archived, trashed, favorite}[i] {
				t.Errorf("%+v: list %d %v, counts %d %d %d", f, n, err, archived, trashed, favorite)
			}
		}
	}
}

// A photo in the Trash is in no list, not even its album, and is held as
// deleted: no import and no phone brings it in again; restored, it is back.
func TestAPhotoInTheTrash(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, WorkDir), 0o755); err != nil {
		t.Fatal(err)
	}
	c, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, h := range []string{"a", "b"} {
		if err := c.Put(Photo{Hash: h, Profile: "ron", Path: "ron/" + h, Name: h}); err != nil {
			t.Fatal(err)
		}
	}
	c.addAlbum("Trip", Key{"a", "ron"}, "")
	if done, err := c.Mark(Trashed, []Key{{"a", "ron"}}, true); err != nil || len(done) != 1 {
		t.Fatalf("trashed %v %v", done, err)
	}
	every, _ := c.Page(Filter{})
	album, _ := c.Page(Filter{Only: inAlbum(t, c, "", "Trip")})
	albums, _ := c.AlbumsByOwner(nil)
	if len(every) != 1 || len(album) != 0 || len(albums) != 0 {
		t.Errorf("every %v album %v albums %v", every, album, albums)
	}
	// Its file is still there: in the Trash, not deleted, and not missing.
	if h, err := Holds(c, root, Key{"a", "ron"}); err != nil || !h.Known || h.Deleted || !h.Trashed {
		t.Errorf("held %+v %v, want it in the Trash", h, err)
	}
	// A heart is kept through the Trash, and by a second record of the photo.
	if done, err := c.Mark(Favorite, []Key{{"a", "ron"}}, true); err != nil || len(done) != 1 {
		t.Fatalf("favorite %v %v", done, err)
	}
	if err := c.Put(Photo{Hash: "a", Profile: "ron", Path: "ron/a", Name: "a"}); err != nil {
		t.Fatal(err)
	}
	if p, err := c.Photo(Key{"a", "ron"}); err != nil || !p.Favorite {
		t.Errorf("%+v %v, want its heart", p, err)
	}
	if gone, _ := Missing(filepath.Join(root, "catalog.db"), root); len(gone) != 1 || gone[0].Hash != "b" {
		t.Errorf("missing %v, want b only", gone)
	}
	c.Mark(Trashed, []Key{{"a", "ron"}}, false)
	if every, _ := c.Page(Filter{}); len(every) != 2 {
		t.Errorf("restored: %v", every)
	}
}

// A profile's photos are those in its folder, by its exact name.
func TestTheProfilesPhotos(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, p := range []string{"ron/a", "ron/2020/b", "Ron/c", "ronald/d", "ron"} {
		profile, _, _ := strings.Cut(p, "/")
		if p == "ron" {
			profile = ""
		}
		if err := c.Put(Photo{Hash: p, Profile: profile, Path: p, Name: p}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := c.Count(Filter{Profile: "ron"}); err != nil || n != 2 {
		t.Errorf("%d %v, want 2", n, err)
	}
}

// The library's bytes by kind: photos, raw files, videos, the Trash's too.
func TestBytesByKind(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, p := range []Photo{{Hash: "a", Path: "ron/a.jpg", Name: "a.jpg", Bytes: 10}, {Hash: "b", Path: "ron/b.dng", Name: "b.dng", Bytes: 100},
		{Hash: "c", Path: "ron/c.mp4", Name: "c.mp4", Bytes: 1000}, {Hash: "d", Path: "ron/d.heic", Name: "d.heic", Bytes: 5}} {
		if err := c.Put(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Mark(Trashed, []Key{{"d", ""}}, true); err != nil {
		t.Fatal(err)
	}
	by, err := c.BytesByKind()
	if err != nil || by[""] != 15 || by["raw"] != 100 || by["video"] != 1000 {
		t.Errorf("%v %v", by, err)
	}
}

// Changes moves when the catalog is written, through the catalog's own pool
// or from a second catalog opened on the same file, as another process
// would; opening the catalog and reading it do not move it, or a screen that
// follows Changes would read the library again forever. A catalog gone, its
// disk ejected, moves it once and then holds.
func TestChangesFollowEveryWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.db")
	c, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	last := Changes(path)
	step := func(what string, moves bool) {
		t.Helper()
		// The clock of a file's time may be coarse: the next write is later.
		time.Sleep(20 * time.Millisecond)
		n := Changes(path)
		if (n != last) != moves {
			t.Fatalf("%s: Changes went from %q to %q", what, last, n)
		}
		last = n
	}

	other, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.CountsByYear(nil); err != nil {
		t.Fatal(err)
	}
	other.Close()
	step("opened and read", false)

	if err := c.Put(Photo{Hash: "a", Profile: "ron", Path: "ron/2026/11/a.jpg", Name: "a.jpg"}); err != nil {
		t.Fatal(err)
	}
	step("a photo put", true)
	step("nothing done", false)

	other, err = OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Mark(Archived, []Key{{"a", "ron"}}, true); err != nil {
		t.Fatal(err)
	}
	other.Close()
	step("a photo archived by another catalog", true)

	c.Close()
	step("the last one closed", false)
	if c, err = OpenCatalog(path); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CountsByYear(nil); err != nil {
		t.Fatal(err)
	}
	c.Close()
	step("opened, read and closed alone", false)

	os.Remove(path)
	step("the catalog gone", true)
	step("still gone", false)
}

// walMode says whether the catalog at path is in WAL mode. Only with none
// of it open here.
func walMode(t *testing.T, path string) bool {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	return walHeader(path)
}

// inWAL leaves at a new path a catalog as an older version did when its
// terminal was closed: in WAL mode, its one photo in the -wal alone, no -shm.
func inWAL(t *testing.T) string {
	t.Helper()
	return leftInWAL(t, olderSchema+`INSERT INTO photos (hash, path, name, bytes, taken, source, kind, origin) VALUES ('late', '2026/08/late.jpg', 'late.jpg', 1, 1, '', '', '')`)
}

func leftInWAL(t *testing.T, make string) string {
	t.Helper()
	dir := t.TempDir()
	open := filepath.Join(dir, "open.db")
	db, err := sql.Open("sqlite", "file:"+open+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(make); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "catalog.db")
	for _, end := range []string{"", "-wal"} {
		b, err := os.ReadFile(open + end)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+end, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !walMode(t, path) {
		t.Fatal("not in WAL mode: nothing is tried")
	}
	return path
}

// A catalog an older version, or another system, left in WAL mode opens on
// every system with all it holds, and is kept as every other from then on.
func TestACatalogLeftInWALIsOpened(t *testing.T) {
	for name, open := range map[string]func(string) (*Catalog, error){"to write": OpenCatalog, "to look": OpenCatalogReadOnly} {
		t.Run(name, func(t *testing.T) {
			path := inWAL(t)
			c, err := open(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, known, err := c.PathOf(Key{Hash: "late"}); err != nil || !known {
				t.Errorf("known %v, %v: the row in the -wal is lost", known, err)
			}
			c.Close()
			if walMode(t, path) || exists(path+"-wal") || exists(path+"-shm") {
				t.Error("still in WAL mode")
			}
		})
	}
}

// The window opens the catalog for several requests at once, the first time
// after an update too, when it is still in WAL mode.
func TestACatalogInWALIsOpenedByManyAtOnce(t *testing.T) {
	path := inWAL(t)
	errs := make(chan error)
	for i := range 8 {
		go func() {
			c, err := OpenCatalog(path)
			if err == nil {
				err = c.Put(Photo{Hash: fmt.Sprint(i), Path: fmt.Sprint(i), Name: "a"})
				c.Close()
			}
			errs <- err
		}()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	c, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if n, err := c.Count(Filter{}); err != nil || n != 9 {
		t.Errorf("%d photos, %v, want 9", n, err)
	}
}

// Two catalogs on one file write and a third reads, all at once: none is
// turned away, and a look never sees half a write.
func TestWritersAndAReaderWaitForEachOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.db")
	first, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	first.Close()
	const each = 40
	errs := make(chan error)
	for w := range 2 {
		go func() {
			c, err := OpenCatalog(path)
			for i := 0; err == nil && i < each; i++ {
				err = c.Put(Photo{Hash: fmt.Sprint(w, "-", i), Path: fmt.Sprint(w, "-", i), Name: "a"})
			}
			if c != nil {
				c.Close()
			}
			errs <- err
		}()
	}
	go func() {
		var err error
		for i := 0; err == nil && i < each; i++ {
			var c *Catalog
			if c, err = OpenCatalogReadOnly(path); err == nil {
				_, err = c.Page(Filter{})
				c.Close()
			}
		}
		errs <- err
	}()
	for range 3 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	c, err := OpenCatalogReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if n, err := c.Count(Filter{}); err != nil || n != 2*each {
		t.Errorf("%d photos, %v, want %d", n, err, 2*each)
	}
}

// importPause is how long an import lets go of the catalog between two files:
// nine in ten pauses of one were longer, with photos of 100 KB (Linux, SSD,
// 24/11). One that writes without a pause leaves others to chance.
const importPause = 8 * time.Millisecond

// A second process on the same library, as a command in a terminal while the
// window imports: both write, and open the catalog again and again as pages
// do. No row is lost and the catalog is whole.
func TestTwoProcessesWriteTheSameCatalog(t *testing.T) {
	const each = 300
	write := func(path, name string) error {
		c, err := OpenCatalog(path)
		if err != nil {
			return err
		}
		defer c.Close()
		for i := range each {
			hash := fmt.Sprint(name, i)
			if err := c.Put(Photo{Hash: hash, Path: hash, Name: "a"}); err != nil {
				return err
			}
			if _, err := c.Mark(Archived, []Key{{hash, ""}}, true); err != nil {
				return err
			}
			time.Sleep(importPause)
		}
		return nil
	}
	// Pages open and close the catalog while the same process writes it: a
	// lock let go by a closing would let the other process in mid-write.
	work := func(path, name string) error {
		done := make(chan error, 1)
		go func() { done <- write(path, name) }()
		for {
			select {
			case err := <-done:
				return err
			case <-time.After(5 * time.Millisecond):
			}
			c, err := OpenCatalog(path)
			if err != nil {
				return err
			}
			_, err = c.Page(Filter{})
			c.Close()
			if err == nil {
				err = look(path)
			}
			if err != nil {
				return err
			}
		}
	}
	if path := os.Getenv("HOMEWEND_TEST_CATALOG"); path != "" {
		if err := work(path, "b"); err != nil {
			t.Fatal(err)
		}
		return
	}
	path := filepath.Join(t.TempDir(), "catalog.db")
	c, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	other := exec.Command(os.Args[0], "-test.run=^TestTwoProcessesWriteTheSameCatalog$")
	other.Env = append(os.Environ(), "HOMEWEND_TEST_CATALOG="+path)
	var said bytes.Buffer
	other.Stdout, other.Stderr = &said, &said
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	if err := work(path, "a"); err != nil {
		t.Error(err)
	}
	if err := other.Wait(); err != nil {
		t.Errorf("the other process: %v\n%s", err, said.String())
	}
	if c, err = OpenCatalog(path); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var whole string
	if err := c.db.QueryRow(`PRAGMA integrity_check`).Scan(&whole); err != nil || whole != "ok" {
		t.Errorf("integrity %q, %v", whole, err)
	}
	var n, archived int
	if err := c.db.QueryRow(`SELECT COUNT(*), SUM(archived) FROM library_photos`).Scan(&n, &archived); err != nil || n != 2*each || archived != 2*each {
		t.Errorf("%d photos, %d archived, %v, want %d of each", n, archived, err, 2*each)
	}
}

// A catalog's connections stay open while another opening of this process
// has it, and the last one done closes them: one closed sooner takes the
// others' locks with it (opened).
func TestTheLastOpeningClosesTheCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.db")
	w, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := OpenCatalogReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	// Pages at once: more connections than a pool keeps idle by default.
	var pages sync.WaitGroup
	for range 4 {
		pages.Go(func() {
			if _, err := r.Page(Filter{}); err != nil {
				t.Error(err)
			}
		})
	}
	pages.Wait()
	r.Close()
	r.Close() // a second time ends no one else's
	if s := r.db.Stats(); s.OpenConnections == 0 || s.MaxIdleClosed > 0 {
		t.Errorf("%d connections closed while the catalog is still open here", s.MaxIdleClosed)
	}
	w.Close()
	if n := r.db.Stats().OpenConnections + w.db.Stats().OpenConnections; n != 0 {
		t.Errorf("%d connections left open", n)
	}
	opened.Lock()
	defer opened.Unlock()
	if opened.users[path] != 0 || opened.pools[path] != nil {
		t.Errorf("%d openings, %d pools left", opened.users[path], len(opened.pools[path]))
	}
}

func look(path string) error {
	c, err := OpenCatalogReadOnly(path)
	if err != nil {
		return err
	}
	defer c.Close()
	_, _, err = c.PathOf(Key{Hash: "late"})
	return err
}

// On a read-only share a catalog in WAL mode can be looked at when its -wal
// holds nothing, and is refused, not read short, when it holds rows. One from
// before libraries cannot be brought up to date there, and is refused.
func TestALookWhereNothingCanBeWritten(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("a mode takes no one's writing away")
	}
	now := schema + fmt.Sprintf(`INSERT INTO library_photos (hash, profile, path, name, bytes, taken, source, kind, origin) VALUES ('late', '', '2026/08/late.jpg', 'late.jpg', 1, 1, '', '', ''); PRAGMA user_version = %d`, linksSince)
	for name, c := range map[string]struct {
		rows, older bool
	}{"nothing in the -wal": {}, "rows in the -wal": {rows: true}, "from before libraries": {older: true}} {
		t.Run(name, func(t *testing.T) {
			path := ""
			if c.older {
				path = inWAL(t)
			} else {
				path = leftInWAL(t, now)
			}
			dir := filepath.Dir(path)
			if !c.rows {
				// Its rows in the catalog, then back in WAL mode, no -wal.
				db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
					t.Fatal(err)
				}
				db.Close()
			}
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o700) })
			err := look(path)
			if (c.rows || c.older) != (err != nil) {
				t.Errorf("looked: %v", err)
			}
		})
	}
}

// The videos are a list of their own, archived ones too, as the favorites.
func TestTheVideos(t *testing.T) {
	c, _ := marking(t, 0)
	if _, err := c.db.Exec(`INSERT INTO library_photos (hash, profile, path, name, bytes, source, kind, origin, archived, trashed) VALUES
		('a', 'ron', 'a', 'A.MP4', 1, '', '', '', 1, 0), ('b', 'ron', 'b', 'b.mov', 1, '', '', '', 0, 1), ('c', 'ron', 'c', 'c.jpg', 1, '', '', '', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	page, err := c.Page(Filter{Video: true})
	if err != nil || len(page) != 1 || page[0].Hash != "a" {
		t.Errorf("%+v %v", page, err)
	}
	if _, _, _, videos, err := c.CountsByState(nil); err != nil || videos != 1 {
		t.Errorf("%d videos, %v", videos, err)
	}
}

// Every way the catalog is opened, a read, a write and a commit that find
// another process at it wait as long as an opening does, never turned away
// before (#28, #105): SQLite gives no turn to the longest waiter.
func TestWhoFindsTheCatalogTakenWaitsAsAnOpening(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.db")
	for _, open := range []func(string) (*Catalog, error){OpenCatalog, OpenCatalogReadOnly} {
		c, err := open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		var ms int64
		if err := c.db.QueryRow(`PRAGMA busy_timeout`).Scan(&ms); err != nil || ms != busyWait.Milliseconds() {
			t.Errorf("waits %d ms, %v, want %v", ms, err, busyWait)
		}
	}
	c, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// Another process's lock: its own connection, held 300 ms.
	other, err := sql.Open("sqlite", catalogDSN(path, "_txlock=exclusive"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	for what, do := range map[string]func() error{
		"write": func() error { return c.Put(Photo{Hash: "a", Path: "a", Name: "a"}) },
		"read":  func() error { _, err := c.Page(Filter{}); return err },
	} {
		tx, err := other.Begin()
		if err != nil {
			t.Fatal(err)
		}
		go func() { time.Sleep(300 * time.Millisecond); tx.Rollback() }()
		if err := do(); err != nil {
			t.Errorf("%s turned away: %v", what, err)
		}
	}
}

// A catalog found up to date is not looked at again, unless another file was
// put in its place: that one is prepared as a new one.
func TestACatalogReplacedIsPreparedAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.db")
	for range 2 {
		c, err := OpenCatalog(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := upToDate.Load(path); !ok || !c.lives {
			t.Fatalf("up to date %v, lives %v", ok, c.lives)
		}
		c.Close()
	}
	os.Remove(path)
	c, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var n int
	if err := c.db.QueryRow(`SELECT count(*) FROM library_photos`).Scan(&n); err != nil {
		t.Fatalf("the new catalog was not prepared: %v", err)
	}
}

// What the library's files take is said by kind, a photo two people have
// once, one in the Trash still, one taken out no more.
func TestUsedByKind(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, p := range []Photo{
		{Hash: "a", Name: "a.jpg", Path: "ron/a", Profile: "ron", Bytes: 1}, {Hash: "a", Name: "a.jpg", Path: "ann/a", Profile: "ann", Bytes: 1},
		{Hash: "b", Name: "b.HEIC", Path: "b", Bytes: 10}, {Hash: "c", Name: "c.RAF", Path: "c", Bytes: 100}, {Hash: "d", Name: "d.MOV", Path: "d", Bytes: 1000},
	} {
		if err := c.Put(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Mark(Trashed, []Key{{Hash: "b"}}, true); err != nil {
		t.Fatal(err)
	}
	if u, err := c.Used(); err != nil || u != (Used{Photos: 11, Raw: 100, Videos: 1000}) {
		t.Errorf("%+v %v", u, err)
	}
}
