// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// putAll records photos in ron's library, from a camera unless said, at the
// paths given.
func putAll(t testing.TB, c *Catalog, photos ...Photo) {
	t.Helper()
	for _, p := range photos {
		p.Profile, p.Name = cmp.Or(p.Profile, "ron"), path.Base(p.Path)
		p.Origin = cmp.Or(p.Origin, OriginCamera)
		if err := c.Put(p); err != nil {
			t.Fatal(err)
		}
	}
}

// A Live Photo is one photo of the lists and the counts, its still, which
// names its video; what is not one stays two.
func TestALivePhotoIsOnePhoto(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 0)
	at := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	putAll(t, c,
		Photo{Hash: "still", Path: "ron/2024/05/IMG_1.HEIC", Taken: at},
		Photo{Hash: "video", Path: "ron/2024/05/IMG_1.MOV", Taken: at.Add(2 * time.Second)},
		// The same name an hour apart, in another folder, of another
		// library, from a chat, or a photo and a photo: not one.
		Photo{Hash: "far", Path: "ron/2024/05/IMG_2.JPG", Taken: at},
		Photo{Hash: "far-video", Path: "ron/2024/05/IMG_2.mp4", Taken: at.Add(time.Hour)},
		Photo{Hash: "other", Path: "ron/2024/06/IMG_1.mov", Taken: at},
		Photo{Hash: "sam", Path: "sam/2024/05/IMG_1.MOV", Profile: "sam", Taken: at},
		Photo{Hash: "chat", Path: "ron/2024/05/signal-2024-05-01-10-00-00-917.jpg", Origin: OriginSignal, Taken: at},
		Photo{Hash: "chat-video", Path: "ron/2024/05/signal-2024-05-01-10-00-00-917.mp4", Origin: OriginSignal, Taken: at},
		Photo{Hash: "png", Path: "ron/2024/05/IMG_3.PNG", Taken: at},
		Photo{Hash: "jpg", Path: "ron/2024/05/IMG_3.jpg", Taken: at},
	)
	if err := c.addAlbum("Trip", Key{"still", "ron"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.addAlbum("Trip", Key{"video", "ron"}, ""); err != nil {
		t.Fatal(err)
	}
	const shown = 9
	live := func(photos []Photo) bool {
		for _, p := range photos {
			if p.Hash == "video" || (p.Hash == "still") != (p.Live == "video") {
				return false
			}
		}
		return true
	}
	if page, err := c.Page(Filter{Grid: true}); err != nil || len(page) != shown || !live(page) {
		t.Errorf("%d photos %v, want %d, the still with its video: %+v", len(page), err, shown, page)
	}
	if few, err := c.Page(Filter{Grid: true, Limit: shown}); err != nil || len(few) != shown || !live(few) {
		t.Errorf("the first few: %+v %v", few, err)
	}
	if videos, err := c.Page(Filter{Video: true}); err != nil || len(videos) != 4 || !live(videos) {
		t.Errorf("videos %+v %v, want the four that are not a Live Photo's", videos, err)
	}
	if years, err := c.CountsByYear(nil); err != nil || years["2024"] != shown {
		t.Errorf("years %v %v, want %d", years, err, shown)
	}
	if albums, err := c.AlbumsByOwner(nil); err != nil || len(albums) != 1 || albums[0].Count != 1 {
		t.Errorf("albums %+v %v, want Trip of one", albums, err)
	}
	if n, err := c.Count(Filter{Profile: "ron"}); err != nil || n != shown-1 {
		t.Errorf("ron's %d %v, want %d", n, err, shown-1)
	}
	if latest, err := c.Latest(20, 0, ""); err != nil || len(latest) != shown || slices.ContainsFunc(latest, func(p Photo) bool { return p.Hash == "video" }) {
		t.Errorf("latest %+v %v", latest, err)
	}
	// Asked of the still, both; of the video alone, the video.
	if all, err := c.WithVideos([]Key{{"still", "ron"}, {"far", "ron"}}); err != nil || !slices.Equal(all, []Key{{"still", "ron"}, {"far", "ron"}, {"video", "ron"}}) {
		t.Errorf("%v %v", all, err)
	}
	if all, err := c.WithVideos([]Key{{"video", "ron"}}); err != nil || len(all) != 1 {
		t.Errorf("%v %v", all, err)
	}
	// Both given a heart, then archived: one in each list, and counted once.
	both := []Key{{"still", "ron"}, {"video", "ron"}}
	c.Mark(Favorite, both, true)
	c.Mark(Archived, both, true)
	if archived, _, favorite, videos, err := c.CountsByState(nil); err != nil || archived != 1 || favorite != 1 || videos != 4 {
		t.Errorf("archived %d, favorite %d, videos %d, %v; want 1, 1 and 4", archived, favorite, videos, err)
	}
	if page, err := c.Page(Filter{Archived: true}); err != nil || len(page) != 1 || page[0].Live != "video" {
		t.Errorf("%+v %v", page, err)
	}
	// One of the two given another state, by an older program: the pair
	// holds, wherever the still is.
	c.Mark(Archived, both[1:], false)
	if page, _ := c.Page(Filter{Grid: true}); len(page) != shown-1 || slices.ContainsFunc(page, func(p Photo) bool { return p.Hash == "video" }) {
		t.Errorf("%+v", page)
	}
}

// A phone's list has a Live Photo once, the still, which names its video;
// an older phone, which reads no "live", sees the photo alone.
func TestAPhoneListsALivePhotoOnce(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 0)
	at := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	putAll(t, c, Photo{Hash: hashed(1), Path: "ron/2024/05/IMG_1.JPG", Taken: at}, Photo{Hash: hashed(2), Path: "ron/2024/05/IMG_1.MP4", Taken: at})
	l, hashes, err := c.Listing("ron")
	if err != nil || len(l.Months) != 1 || l.Months[0].Count != 1 || len(hashes) != 1 {
		t.Fatalf("%+v %v %v", l, hashes, err)
	}
	tag, photos, err := c.Month("ron", "2024-05")
	var month []map[string]any
	if err == nil {
		err = json.Unmarshal(photos, &month)
	}
	if err != nil || tag != l.Months[0].Tag || len(month) != 1 || month[0]["hash"] != hashed(1) || month[0]["live"] != hashed(2) {
		t.Errorf("%s %v", photos, err)
	}
}

// A date given to a Live Photo is its video's too, here or by a phone.
func TestALivePhotoTakesADateWhole(t *testing.T) {
	t.Parallel()
	l := newTrashing(t)
	at := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	var still, video Key
	for k, f := range map[*Key]Photo{&still: {Path: "ron/2024/05/IMG_1.HEIC", Taken: at}, &video: {Path: "ron/2024/05/IMG_1.MOV", Taken: at.Add(2 * time.Second)}} {
		write(t, l.root, f.Path, []byte(f.Path))
		f.Hash, f.Profile, f.Name, f.Origin = mustHash(t, under(l.root, f.Path)), "ron", path.Base(f.Path), OriginCamera
		if err := l.c.Put(f); err != nil {
			t.Fatal(err)
		}
		*k = f.Key()
	}
	when := time.Date(2020, 3, 1, 9, 0, 0, 0, time.UTC)
	if n, err := GiveDates(l.root, l.c, []Key{still}, when); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	for k, want := range map[Key]time.Time{still: when, video: when} {
		p, err := l.c.Photo(k)
		if err != nil || !p.Taken.Equal(want) || path.Dir(p.Path) != "ron/2020/03" {
			t.Errorf("%s: %v at %s, %v; want %v", p.Name, p.Taken, p.Path, err, want)
		}
	}
	// A phone says a date of the still, the only one it lists.
	s, err := l.c.Shelf("ron")
	if err != nil {
		t.Fatal(err)
	}
	now := int64(0)
	a, err := l.c.Marks("ron", MarkQuestion{Shelf: s.ID, Install: "A", States: []State{Date}, Marks: []MarkAction{
		{N: 1, Hash: still.Hash, State: Date, Value: json.RawMessage(`{"taken":1715000000000,"zone":"+02:00"}`), Ago: &now},
	}}, time.Now().Add(time.Second))
	if err != nil || !slices.Equal(a.Dated, []Key{still, video}) || len(a.Said) != 1 {
		t.Errorf("%+v %v, want both dated and the still said", a, err)
	}
}

// BenchmarkPageWithLive is the window's list of 100,000, one in twenty a
// Live Photo's video.
func BenchmarkPageWithLive(b *testing.B) {
	c, _ := marking(b, 0)
	err := c.inTx(func(tx *sql.Tx) error {
		for i := range 100_000 {
			name := fmt.Sprint("IMG_", i, ".HEIC")
			if i%20 == 1 {
				name = fmt.Sprint("IMG_", i-1, ".MOV")
			}
			if _, err := tx.Exec(`INSERT INTO library_photos (hash, profile, path, name, taken, bytes, source, kind, origin) VALUES (?, 'ron', ?, ?, ?, 1, '', '', 'camera')`,
				hashed(i), "ron/2024/05/"+name, name, 1_700_000_000+i/2*60); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		photos, err := c.Page(Filter{Grid: true})
		if err != nil || len(photos) != 95_000 {
			b.Fatal(len(photos), err)
		}
	}
}

// A catalog of an older program has its pairs found once, as it is opened;
// one of a pair an older program deletes leaves the other alone, and what it
// puts in is its own photo.
func TestOlderCatalogsLivePhotosArePaired(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "catalog.db")
	olderAt(t, path, negativesSince, schema+marksSchema+editsSchema+extraSchema+negativesSchema+`
		INSERT INTO library_photos (hash, profile, path, name, bytes, taken, source, kind, origin) VALUES
		('still', 'ron', 'ron/2024/05/IMG_1.HEIC', 'IMG_1.HEIC', 1, 1714557600, '', '', 'camera'),
		('video', 'ron', 'ron/2024/05/IMG_1.MOV', 'IMG_1.MOV', 1, 1714557601, '', '', 'camera')`)
	shown := func(want int) {
		t.Helper()
		c, err := OpenCatalog(path)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		page, err := c.Page(Filter{Grid: true})
		if err != nil || len(page) != want || want == 1 && page[0].Live != "video" {
			t.Errorf("%+v %v, want %d", page, err, want)
		}
	}
	shown(1)
	// An older program deletes the video, then puts it back.
	for _, step := range []struct {
		sql  string
		want int
	}{
		{`DELETE FROM library_photos WHERE hash = 'video'`, 1},
		{`INSERT INTO library_photos (hash, profile, path, name, bytes, taken, source, kind, origin)
			VALUES ('video', 'ron', 'ron/2024/05/IMG_1.MOV', 'IMG_1.MOV', 1, 1714557601, '', '', 'camera')`, 2},
	} {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(step.sql); err != nil {
			t.Fatal(err)
		}
		db.Close()
		c, err := OpenCatalog(path)
		if err != nil {
			t.Fatal(err)
		}
		page, err := c.Page(Filter{Grid: true})
		c.Close()
		if err != nil || len(page) != step.want || slices.ContainsFunc(page, func(p Photo) bool { return p.Live != "" }) {
			t.Errorf("%s: %+v %v, want %d photos, none Live", step.sql, page, err, step.want)
		}
	}
}

// A still has one video: a second of its name is a video of its own, and
// one moved away stays its still's.
func TestAStillHasOneVideo(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 0)
	at := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	putAll(t, c,
		Photo{Hash: "still", Path: "ron/2024/05/IMG_1.HEIC", Taken: at},
		Photo{Hash: "video", Path: "ron/2024/05/IMG_1.MOV", Taken: at},
		Photo{Hash: "other", Path: "ron/2024/05/IMG_1.mp4", Taken: at},
	)
	if _, err := c.db.Exec(`UPDATE library_photos SET path = 'ron/2024/05/IMG_1-2.MOV' WHERE hash = 'video'`); err != nil {
		t.Fatal(err)
	}
	c.Mark(Archived, []Key{{"still", "ron"}, {"video", "ron"}}, true)
	if page, err := c.Page(Filter{Grid: true}); err != nil || len(page) != 1 || page[0].Hash != "other" {
		t.Errorf("grid %+v %v, want the second video alone", page, err)
	}
	if page, err := c.Page(Filter{Archived: true}); err != nil || len(page) != 1 || page[0].Live != "video" {
		t.Errorf("archive %+v %v, want the still with its video", page, err)
	}
}

// A catalog a draft of the pairs was given (version 10) has its triggers and
// its column of ids replaced, and its pairs found again.
func TestADraftOfThePairsIsReplaced(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "catalog.db")
	olderAt(t, path, 10, schema+marksSchema+editsSchema+extraSchema+negativesSchema+`
		ALTER TABLE library_photos ADD COLUMN live INTEGER;
		CREATE INDEX photos_by_live ON library_photos(live) WHERE live IS NOT NULL;
		CREATE TRIGGER live_changed AFTER UPDATE OF path ON library_photos BEGIN SELECT 1; END;
		INSERT INTO library_photos (hash, profile, path, name, bytes, taken, source, kind, origin, live) VALUES
		('still', 'ron', 'ron/2024/05/IMG_1.HEIC', 'IMG_1.HEIC', 1, 1714557600, '', '', 'camera', 1),
		('video', 'ron', 'ron/2024/05/IMG_1.MOV', 'IMG_1.MOV', 1, 1714557601, '', '', 'camera', 1)`)
	c, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if page, err := c.Page(Filter{Grid: true}); err != nil || len(page) != 1 || page[0].Live != "video" {
		t.Errorf("%+v %v", page, err)
	}
	var left int
	if err := c.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('live_changed', 'photos_by_live')`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d of the draft left %v", left, err)
	}
}

// Two files of one name that nothing dates are one.
func TestAnUndatedLivePhotoIsOne(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 0)
	putAll(t, c, Photo{Hash: "video", Path: "ron/undated/IMG_1.MOV"}, Photo{Hash: "still", Path: "ron/undated/IMG_1.HEIC"})
	if page, err := c.Page(Filter{Grid: true}); err != nil || len(page) != 1 || page[0].Live != "video" {
		t.Errorf("%+v %v", page, err)
	}
}

// A Live Photo shared into another library is one there too; one of its
// files moved to another library alone leaves the pair, and is shown.
func TestALivePhotoInAnotherLibrary(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 0)
	at := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	putAll(t, c, Photo{Hash: "still", Path: "ron/2024/05/IMG_1.HEIC", Taken: at}, Photo{Hash: "video", Path: "ron/2024/05/IMG_1.MOV", Taken: at})
	err := c.inTx(func(tx *sql.Tx) error {
		for _, f := range []struct{ hash, path string }{{"still", "ann/2024/05/IMG_1.HEIC"}, {"video", "ann/2024/05/IMG_1.MOV"}} {
			if _, err := share(tx, Key{f.hash, "ron"}, "ann", f.path, nil, func(string) bool { return false }); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if page, err := c.Page(Filter{Profile: "ann"}); err != nil || len(page) != 1 || page[0].Live != "video" {
		t.Errorf("ann's %+v %v", page, err)
	}
	if err := c.refile(Key{"video", "ron"}, "sam", "sam/2024/05/IMG_1.MOV", false); err != nil {
		t.Fatal(err)
	}
	if page, err := c.Page(Filter{Profile: "ron"}); err != nil || len(page) != 1 || page[0].Live != "" {
		t.Errorf("ron's %+v %v, want the still alone", page, err)
	}
	if page, err := c.Page(Filter{Profile: "sam"}); err != nil || len(page) != 1 || page[0].Hash != "video" {
		t.Errorf("sam's %+v %v, want the video", page, err)
	}
}
