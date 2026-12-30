// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// record is an album's record; ago below -1 is no time.
func record(n int64, id string, name *string, gone bool, ago int64) AlbumRecord {
	r := AlbumRecord{N: n, Album: id, Name: name, Gone: gone}
	if ago >= -1 {
		r.Ago = &ago
	}
	return r
}

func called(name string) *string { return &name }

// importedAlbum is the album an import made of account's folder, with n photos.
func importedAlbum(account, folder string, n int) AlbumCount {
	return AlbumCount{importedAlbumID(account, folder), account, folder, folder, n}
}

// inAlbum are the photos the window shows in the album an import made of account's folder.
func inAlbum(t testing.TB, c *Catalog, account, folder string) []Key {
	t.Helper()
	keys, err := c.InAlbum(importedAlbumID(account, folder), nil)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// joins is photo i put in album id, or taken out of it.
func joins(n int64, i int, id string, in bool, ago int64) MarkAction {
	a := act(n, in, ago)
	a.Hash, a.State = hashed(i), State(memberState+id)
	return a
}

// albumsSay says records and marks to ron's shelf.
func albumsSay(t *testing.T, c *Catalog, install string, records []AlbumRecord, marks ...MarkAction) MarkAnswer {
	t.Helper()
	s, err := c.Shelf("ron")
	if err != nil {
		t.Fatal(err)
	}
	a, err := c.Marks("ron", MarkQuestion{Shelf: s.ID, Install: install, Albums: records, Marks: marks}, time.Now())
	if err != nil || a.Other {
		t.Fatalf("%+v %v", a, err)
	}
	return a
}

// listed is ron's list's albums, as "name count cover", and its tag.
func listedAlbums(t *testing.T, c *Catalog) (albums map[string]string, tag string) {
	t.Helper()
	l, _, err := c.Listing("ron")
	if err != nil {
		t.Fatal(err)
	}
	albums = map[string]string{}
	for _, a := range l.Albums {
		cover := "-"
		if a.Cover != "" {
			cover = a.Cover[60:]
		}
		albums[a.ID] = strings.Join([]string{a.Name, string(rune('0' + a.Count)), cover}, " ")
	}
	tag, _, err = l.Tag()
	if err != nil {
		t.Fatal(err)
	}
	return albums, tag
}

// dated gives photos 0 to n-1 of ron's a date each, the higher the newer.
func dated(t *testing.T, c *Catalog, n int) {
	t.Helper()
	for i := range n {
		if _, err := c.db.Exec(`UPDATE library_photos SET taken = ? WHERE hash = ?`, time.Date(2026, 11, 1+i, 0, 0, 0, 0, time.UTC).Unix(), hashed(i)); err != nil {
			t.Fatal(err)
		}
	}
}

const sea, lake = "0123456789abcdef0123456789abcdef", "ab"

// An album is made, renamed by the later, and only made by one with no time;
// one said twice is as once.
func TestAnAlbumsName(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 3)
	dated(t, c, 3)
	albumsSay(t, c, "A", []AlbumRecord{record(1, sea, called(" Sea "), false, 5000), record(2, lake, called("Lake"), false, noTime)},
		joins(3, 0, sea, true, 4000), joins(4, 1, sea, true, 4000))
	got, _ := listedAlbums(t, c)
	if got[sea] != "Sea 2 0001" || got[lake] != "Lake 0 -" {
		t.Fatalf("albums %v", got)
	}
	// Earlier than the name there is: kept out. Later, from another phone: renamed.
	albumsSay(t, c, "B", []AlbumRecord{record(1, sea, called("Old"), false, 9000)})
	albumsSay(t, c, "B", []AlbumRecord{record(2, sea, called("Seaside"), false, 1000)})
	// No time on one known: no rename.
	albumsSay(t, c, "C", []AlbumRecord{record(1, sea, called("Untimed"), false, noTime), record(2, lake, called("Pond"), false, noTime)})
	// Said again, however late: as once.
	albumsSay(t, c, "B", []AlbumRecord{record(2, sea, called("Again"), false, 0)})
	if got, _ := listedAlbums(t, c); got[sea] != "Seaside 2 0001" || got[lake] != "Lake 0 -" {
		t.Errorf("albums %v", got)
	}
}

// A gone album is gone for good: no name, member or import brings it back,
// and its photos stay.
func TestAGoneAlbumIsKept(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 2)
	k := Key{hashed(0), "ron"}
	if err := c.addAlbum("Trip", k, "google/a"); err != nil {
		t.Fatal(err)
	}
	trip := importedAlbumID("google/a", "Trip")
	if got, _ := listedAlbums(t, c); got[trip] != "Trip 1 0000" {
		t.Fatalf("imported %v", got)
	}
	a := albumsSay(t, c, "A", []AlbumRecord{record(1, trip, nil, true, 60000), record(2, trip, called("Back"), false, 0)}, joins(3, 1, trip, true, 0))
	if !slices.Equal(a.GoneAlbums, []string{trip}) || len(a.Said) != 0 || len(a.BadAlbums) != 0 {
		t.Errorf("answer %+v", a)
	}
	if err := c.addAlbum("Trip", k, "google/a"); err != nil {
		t.Fatal(err)
	}
	if err := c.addAlbum("Trip", Key{hashed(1), "ron"}, "google/a"); err != nil {
		t.Fatal(err)
	}
	if got, _ := listedAlbums(t, c); len(got) != 0 {
		t.Errorf("after an import again %v", got)
	}
	if _, here, err := c.Here(k); err != nil || !here {
		t.Errorf("its photo: %v %v", here, err)
	}
	// A gone said of an album never made is kept too.
	albumsSay(t, c, "A", []AlbumRecord{record(4, sea, nil, true, noTime)})
	if a := albumsSay(t, c, "B", []AlbumRecord{record(1, sea, called("Sea"), false, noTime)}); !slices.Equal(a.GoneAlbums, []string{sea}) {
		t.Errorf("never made, then gone: %+v", a)
	}
}

// A record that is none is refused alone, and not told gone: the phone keeps
// the album; a member of an album never made is told so; both of this call only.
func TestBadAndGoneAlbums(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 1)
	long := strings.Repeat("a", 65)
	a := albumsSay(t, c, "A", []AlbumRecord{
		record(1, "ABC", called("Upper"), false, 0),
		record(2, long, called("Long"), false, 0),
		record(3, "", called("None"), false, 0),
		record(4, "cd", called("   "), false, 0),
		record(5, "ef", called(strings.Repeat("é", 101)), false, 0),
		record(6, sea, called(strings.Repeat("x", 200)), false, 0),
	}, joins(7, 0, lake, true, 0), joins(8, 0, sea, true, 0))
	if !slices.Equal(a.BadAlbums, []string{"ABC", long, "", "cd", "ef"}) || !slices.Equal(a.GoneAlbums, []string{lake}) {
		t.Errorf("bad %v gone %v", a.BadAlbums, a.GoneAlbums)
	}
	if want := []Mark{{hashed(0), "", State(memberState + sea), json.RawMessage("true")}}; !slices.EqualFunc(a.Said, want, sameMark) {
		t.Errorf("said %+v", a.Said)
	}
	if a := albumsSay(t, c, "A", nil); len(a.BadAlbums) != 0 || len(a.GoneAlbums) != 0 {
		t.Errorf("of another call: %+v", a)
	}
}

func sameMark(a, b Mark) bool {
	return a.Hash == b.Hash && a.Copy == b.Copy && a.State == b.State && string(a.Value) == string(b.Value)
}

// A member is timed as a heart, said back as one, and never heard: the list
// tells of it.
func TestAMemberIsAMark(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 2)
	dated(t, c, 2)
	albumsSay(t, c, "A", []AlbumRecord{record(1, sea, called("Sea"), false, noTime)}, joins(2, 0, sea, true, noTime), joins(3, 1, sea, true, noTime))
	_, before := listedAlbums(t, c)
	a := albumsSay(t, c, "A", nil, joins(4, 1, sea, false, 1000), joins(5, 0, sea, false, noTime), heartOf(6, 0))
	want := []Mark{{hashed(1), "", State(memberState + sea), json.RawMessage("false")}, {hashed(0), "", State(memberState + sea), json.RawMessage("true")}, heart(0)}
	if !slices.EqualFunc(a.Said, want, sameMark) {
		t.Errorf("said %+v", a.Said)
	}
	if !slices.EqualFunc(a.Marks, []Mark{heart(0)}, sameMark) {
		t.Errorf("heard %+v", a.Marks)
	}
	got, after := listedAlbums(t, c)
	if got[sea] != "Sea 1 0000" || after == before {
		t.Errorf("albums %v, tag moved %v", got, after != before)
	}
	// Emptied, it stays.
	albumsSay(t, c, "A", nil, joins(7, 0, sea, false, 0))
	if got, _ := listedAlbums(t, c); got[sea] != "Sea 0 -" {
		t.Errorf("emptied %v", got)
	}
	_, photos, err := c.Month("ron", "2026-11")
	if err != nil || strings.Contains(string(photos), sea) {
		t.Errorf("month %s %v", photos, err)
	}
}

func heartOf(n int64, i int) MarkAction {
	a := act(n, true, 0)
	a.Hash = hashed(i)
	return a
}

// albums and marks together are 500 at most.
func TestAtMost500Records(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 1)
	s, _ := c.Shelf("ron")
	records := make([]AlbumRecord, 300)
	for i := range records {
		records[i] = record(int64(i), sea, called("Sea"), false, 0)
	}
	marks := make([]MarkAction, 201)
	for i := range marks {
		marks[i] = heartOf(int64(1000+i), 0)
	}
	if _, err := c.Marks("ron", MarkQuestion{Shelf: s.ID, Install: "A", Albums: records, Marks: marks}, time.Now()); err != ErrNotMarks {
		t.Errorf("501: %v", err)
	}
	if _, err := c.Marks("ron", MarkQuestion{Shelf: s.ID, Install: "A", Albums: records, Marks: marks[1:]}, time.Now()); err != nil {
		t.Errorf("500: %v", err)
	}
}

// The albums the imports made are the library's, under the ids of their
// accounts and folders, with the photos the window shows in them; a phone
// takes one out, and an import again leaves it out.
func TestImportedAlbums(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 3)
	dated(t, c, 3)
	for _, in := range []struct {
		folder, account string
		photo           int
	}{{"Trip", "google/a", 0}, {"Trip", "google/a", 1}, {"Trip", "google/b", 2}, {"Loose", "", 2}} {
		if err := c.addAlbum(in.folder, Key{hashed(in.photo), "ron"}, in.account); err != nil {
			t.Fatal(err)
		}
	}
	window, err := c.AlbumsByOwner(nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := listedAlbums(t, c)
	if len(got) != len(window) {
		t.Errorf("the window's %+v, the list's %v", window, got)
	}
	for _, w := range window {
		if g := got[importedAlbumID(w.Account, w.Name)]; !strings.HasPrefix(g, w.Name+" "+string(rune('0'+w.Count))+" ") || !strings.HasSuffix(g, "0002") {
			t.Errorf("%+v listed %q", w, g)
		}
	}
	trip := importedAlbumID("google/a", "Trip")
	a := albumsSay(t, c, "A", nil, joins(1, 0, trip, true, noTime), joins(2, 2, trip, false, 0))
	if want := []Mark{{hashed(0), "", State(memberState + trip), json.RawMessage("true")}, {hashed(2), "", State(memberState + trip), json.RawMessage("false")}}; !slices.EqualFunc(a.Said, want, sameMark) {
		t.Errorf("said %+v", a.Said)
	}
	if err := c.addAlbum("Trip", Key{hashed(2), "ron"}, "google/a"); err != nil {
		t.Fatal(err)
	}
	if got, _ := listedAlbums(t, c); got[trip] != "Trip 2 0001" {
		t.Errorf("after the import again %v", got)
	}
}

// The window reads the albums as the phone does: one made there, renamed,
// emptied of a photo an import filed, or deleted, is so here too.
func TestTheWindowSeesAPhonesAlbums(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 2)
	if err := c.addAlbum("Trip", Key{hashed(0), "ron"}, "google/a"); err != nil {
		t.Fatal(err)
	}
	trip := importedAlbumID("google/a", "Trip")
	albumsSay(t, c, "A", []AlbumRecord{record(1, sea, called("Sea"), false, 9000)}, joins(2, 1, sea, true, 9000), joins(3, 0, trip, false, 9000))
	window := func() []AlbumCount {
		t.Helper()
		list, err := c.AlbumsByOwner(nil)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if got, want := window(), []AlbumCount{{sea, "", "Sea", "", 1}, importedAlbum("google/a", "Trip", 0)}; !slices.Equal(got, want) {
		t.Errorf("window %+v, want %+v", got, want)
	}
	if keys, err := c.InAlbum(sea, nil); err != nil || !slices.Equal(keys, []Key{{hashed(1), "ron"}}) || len(inAlbum(t, c, "google/a", "Trip")) != 0 {
		t.Errorf("in Sea %v %v", keys, err)
	}
	if names, err := c.AlbumsOf(Key{hashed(1), "ron"}); err != nil || !slices.Equal(names, []string{"Sea"}) {
		t.Errorf("the viewer's %v %v", names, err)
	}
	albumsSay(t, c, "A", []AlbumRecord{record(4, sea, called("Seaside"), false, 0), record(5, trip, nil, true, 0)})
	if got := window(); len(got) != 1 || got[0].Name != "Seaside" {
		t.Errorf("renamed, and Trip gone: %+v", got)
	}
	if keys, _ := c.InAlbum(trip, nil); len(keys) != 0 {
		t.Errorf("in a gone album %v", keys)
	}
}

// A call of albums alone on a shelf not named is another's, as one of marks.
func TestAlbumsAloneOnNoShelf(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 1)
	a, err := c.Marks("ron", MarkQuestion{Install: "A", Albums: []AlbumRecord{record(1, sea, called("Sea"), false, 0)}}, time.Now())
	if err != nil || !a.Other || a.Cursor != 0 {
		t.Errorf("%+v %v", a, err)
	}
	if got, _ := listedAlbums(t, c); len(got) != 0 {
		t.Errorf("applied: %v", got)
	}
}

// A catalog of version 12 with albums opens as 13 with the same albums, in
// the window and on the phone.
func TestAlbumsOfACatalogBefore(t *testing.T) {
	t.Parallel()
	c, path := marking(t, 2)
	dated(t, c, 2)
	for i, in := range []struct{ folder, account string }{{"Trip", "google/a"}, {"Loose", ""}} {
		if err := c.addAlbum(in.folder, Key{hashed(i), "ron"}, in.account); err != nil {
			t.Fatal(err)
		}
	}
	c.Close()
	olderAt(t, path, versionsSince, `DROP TABLE albums; DROP INDEX extra_marks_members; DROP INDEX photos_away`)
	c, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var version int
	if err := c.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != saidSince {
		t.Fatalf("version %d %v", version, err)
	}
	trip, loose := importedAlbumID("google/a", "Trip"), importedAlbumID("", "Loose")
	if got, _ := c.AlbumsByOwner(nil); !slices.Equal(got, []AlbumCount{importedAlbum("", "Loose", 1), importedAlbum("google/a", "Trip", 1)}) {
		t.Errorf("window %+v", got)
	}
	if got, _ := listedAlbums(t, c); got[trip] != "Trip 1 0000" || got[loose] != "Loose 1 0001" {
		t.Errorf("phone %v", got)
	}
	// And it takes what a phone says.
	albumsSay(t, c, "A", []AlbumRecord{record(1, trip, called("Holiday"), false, 0)})
	if got, _ := listedAlbums(t, c); got[trip] != "Holiday 1 0000" {
		t.Errorf("renamed %v", got)
	}
}

// A photo said to be in an album and since forgotten counts nowhere.
func TestAForgottenMemberIsNotCounted(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 3)
	albumsSay(t, c, "A", []AlbumRecord{record(1, sea, called("Sea"), false, 0)}, joins(2, 0, sea, true, 0), joins(3, 1, sea, true, 0), joins(4, 2, sea, true, 0))
	if err := c.TakeOut([]Key{{hashed(1), "ron"}}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Mark(Trashed, []Key{{hashed(2), "ron"}}, true); err != nil {
		t.Fatal(err)
	}
	if got, err := c.AlbumsByOwner(nil); err != nil || !slices.Equal(got, []AlbumCount{{sea, "", "Sea", "", 1}}) {
		t.Errorf("window %+v %v", got, err)
	}
	if got, _ := listedAlbums(t, c); got[sea] != "Sea 1 0000" {
		t.Errorf("phone %v", got)
	}
}

// Two libraries with a folder of one name, from two accounts, are two albums,
// each with its own photos; a photo both have, taken out of an album of one
// account in both, is out once.
func TestTwoLibrariesOneFolderName(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 0)
	addPhotos(t, c, "ann", 2)
	addPhotos(t, c, "bo", 3)
	for _, in := range []struct {
		folder, account, profile string
		photo                    int
	}{{"Holidays", "google/ann", "ann", 0}, {"Holidays", "google/bo", "bo", 1}, {"Holidays", "google/bo", "bo", 2},
		{"Trip", "google/x", "ann", 0}, {"Trip", "google/x", "ann", 1}, {"Trip", "google/x", "bo", 0}} {
		if err := c.addAlbum(in.folder, Key{hashed(in.photo), in.profile}, in.account); err != nil {
			t.Fatal(err)
		}
	}
	trip := importedAlbumID("google/x", "Trip")
	for _, profile := range []string{"ann", "bo"} {
		s, _ := c.Shelf(profile)
		if _, err := c.Marks(profile, MarkQuestion{Shelf: s.ID, Install: "A", Marks: []MarkAction{joins(1, 0, trip, false, 0)}}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	got, err := c.AlbumsByOwner(nil)
	want := []AlbumCount{importedAlbum("google/ann", "Holidays", 1), importedAlbum("google/bo", "Holidays", 2), importedAlbum("google/x", "Trip", 1)}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("window %+v %v, want %+v", got, err, want)
	}
}

// A catalog made at version 13 before the index of the photos no list has
// still lists its albums.
func TestAlbumsWithoutTheAwayIndex(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 2)
	albumsSay(t, c, "A", []AlbumRecord{record(1, sea, called("Sea"), false, 0)}, joins(2, 0, sea, true, 0), joins(3, 1, sea, true, 0))
	if _, err := c.Mark(Trashed, []Key{{hashed(1), "ron"}}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.Exec(`DROP INDEX photos_away`); err != nil {
		t.Fatal(err)
	}
	if got, err := c.AlbumsByOwner(nil); err != nil || !slices.Equal(got, []AlbumCount{{sea, "", "Sea", "", 1}}) {
		t.Errorf("window %+v %v", got, err)
	}
}

// changed applies what the window did, and says the albums' ids.
func changed(t *testing.T, c *Catalog, changes ...AlbumChange) []string {
	t.Helper()
	ids, err := c.ChangeAlbums(changes, nil)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func ron(i int) Key { return Key{hashed(i), "ron"} }

// What the window does to albums a phone's list shows, as one of its own:
// made, filled, emptied of one, moved, renamed and deleted; the photos stay.
func TestTheWindowChangesAlbums(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 3)
	dated(t, c, 3)
	ids := changed(t, c, AlbumChange{Name: called(" Sea "), In: []Key{ron(0), ron(1)}}, AlbumChange{Name: called("Lake")})
	s, l := ids[0], ids[1]
	if !isAlbumID(s) || len(s) != 32 || s == l {
		t.Fatalf("ids %v", ids)
	}
	_, before := listedAlbums(t, c)
	changed(t, c, AlbumChange{ID: s, In: []Key{ron(2)}, Out: []Key{ron(0)}})
	got, after := listedAlbums(t, c)
	if got[s] != "Sea 2 0002" || got[l] != "Lake 0 -" || after == before {
		t.Fatalf("albums %v, tag moved %v", got, after != before)
	}
	// A move: out of one, into the other, in one write.
	changed(t, c, AlbumChange{ID: s, Out: []Key{ron(2)}}, AlbumChange{ID: l, In: []Key{ron(2)}})
	changed(t, c, AlbumChange{ID: l, Name: called("Pond")})
	if got, _ := listedAlbums(t, c); got[s] != "Sea 1 0001" || got[l] != "Pond 1 0002" {
		t.Errorf("moved and renamed %v", got)
	}
	if keys, err := c.InAlbum(l, nil); err != nil || !slices.Equal(keys, []Key{ron(2)}) {
		t.Errorf("the window's Pond %v %v", keys, err)
	}
	// A phone's later rename wins over the window's, and the window's later over the phone's.
	albumsSay(t, c, "A", []AlbumRecord{record(1, l, called("Lake again"), false, 0)})
	if got, _ := listedAlbums(t, c); got[l] != "Lake again 1 0002" {
		t.Errorf("the phone's rename %v", got)
	}
	changed(t, c, AlbumChange{ID: l, Name: called("Pond")}, AlbumChange{ID: l, Name: called("Pool")})
	if got, _ := listedAlbums(t, c); got[l] != "Pool 1 0002" {
		t.Errorf("the window's again %v", got)
	}
	// A phone that said a photo in before hears the window took it out.
	if a := albumsSay(t, c, "A", nil, joins(2, 1, s, true, noTime)); !slices.EqualFunc(a.Said, []Mark{{hashed(1), "", State(memberState + s), json.RawMessage("true")}}, sameMark) {
		t.Errorf("said %+v", a.Said)
	}
	changed(t, c, AlbumChange{ID: s, Gone: true})
	if got, _ := listedAlbums(t, c); len(got) != 1 {
		t.Errorf("deleted %v", got)
	}
	if a := albumsSay(t, c, "A", nil, joins(3, 1, s, true, 0)); !slices.Equal(a.GoneAlbums, []string{s}) {
		t.Errorf("a phone puts a photo in it: %+v", a)
	}
	for i := range 3 {
		if _, here, err := c.Here(ron(i)); err != nil || !here {
			t.Errorf("photo %d: %v %v", i, here, err)
		}
	}
}

// An album an import made changes as any; one made for photos of two
// libraries is made in both, and an empty one in each library shown.
func TestTheWindowChangesAnImportsAlbum(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 2)
	addPhotos(t, c, "ann", 1)
	dated(t, c, 2)
	if err := c.addAlbum("Trip", ron(0), "google/a"); err != nil {
		t.Fatal(err)
	}
	trip := importedAlbumID("google/a", "Trip")
	changed(t, c, AlbumChange{ID: trip, Name: called("Greece"), In: []Key{ron(1)}})
	if got, _ := listedAlbums(t, c); got[trip] != "Greece 2 0001" {
		t.Errorf("imported %v", got)
	}
	both := changed(t, c, AlbumChange{Name: called("Both"), In: []Key{ron(0), {hashed(0), "ann"}}})[0]
	empty := changed(t, c, AlbumChange{Name: called("Empty")})[0]
	for _, p := range []string{"ron", "ann"} {
		for _, id := range []string{both, empty} {
			if _, there, err := c.albumName(c.db, p, id); err != nil || !there {
				t.Errorf("%s %s: %v %v", p, id, there, err)
			}
		}
	}
	for _, bad := range []AlbumChange{{Name: called("  ")}, {}, {ID: both, Name: called(strings.Repeat("x", 201))}} {
		if _, err := c.ChangeAlbums([]AlbumChange{{ID: both, In: []Key{ron(1)}}, bad}, nil); err != ErrBadAlbum {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if keys, _ := c.InAlbum(both, nil); len(keys) != 2 {
		t.Errorf("applied with a bad name: %v", keys)
	}
	// One person's copy taken out leaves the other's in (W3).
	changed(t, c, AlbumChange{ID: both, Out: []Key{ron(0)}})
	if keys, _ := c.InAlbum(both, nil); !slices.Equal(keys, []Key{{hashed(0), "ann"}}) {
		t.Errorf("ron's copy out: %v", keys)
	}
	if ids, err := c.ChangeAlbums([]AlbumChange{{Name: called("Ron's")}}, []string{"ann"}); err != nil {
		t.Fatal(err)
	} else if _, there, _ := c.albumName(c.db, "ann", ids[0]); there {
		t.Error("made in a library not shown")
	}
}

// covers is photo i made album id's cover.
func covers(n int64, i int, id string, ago int64) MarkAction {
	a := act(n, true, ago)
	a.Hash, a.State = hashed(i), State(coverState+id)
	return a
}

// A photo made the cover is the cover, by the phone or the window, the later
// of two; once it leaves the album, the newest is again. An album not there
// takes no cover.
func TestAnAlbumsCover(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 3)
	dated(t, c, 3)
	s := changed(t, c, AlbumChange{Name: called("Sea"), In: []Key{ron(0), ron(1), ron(2)}})[0]
	if got, _ := listedAlbums(t, c); got[s] != "Sea 3 0002" {
		t.Fatalf("newest %v", got)
	}
	_, before := listedAlbums(t, c)
	if a := albumsSay(t, c, "A", nil, covers(1, 0, s, 0)); !slices.EqualFunc(a.Said, []Mark{{hashed(0), "", State(coverState + s), json.RawMessage("true")}}, sameMark) {
		t.Errorf("said %+v", a.Said)
	}
	if got, after := listedAlbums(t, c); got[s] != "Sea 3 0000" || after == before {
		t.Errorf("the phone's cover %v, tag moved %v", got, after != before)
	}
	changed(t, c, AlbumChange{ID: s, Cover: []Key{ron(1)}})
	if got, _ := listedAlbums(t, c); got[s] != "Sea 3 0001" {
		t.Errorf("the window's cover %v", got)
	}
	// Undone: the one before is again.
	changed(t, c, AlbumChange{ID: s, Cover: []Key{ron(1)}, Uncover: true})
	if got, _ := listedAlbums(t, c); got[s] != "Sea 3 0000" {
		t.Errorf("undone %v", got)
	}
	changed(t, c, AlbumChange{ID: s, Cover: []Key{ron(1)}})
	// Said again of photo 0, it is the later.
	albumsSay(t, c, "A", nil, covers(2, 0, s, 0))
	if got, _ := listedAlbums(t, c); got[s] != "Sea 3 0000" {
		t.Errorf("again %v", got)
	}
	chosen := func() bool {
		l, _, err := c.Listing("ron")
		if err != nil {
			t.Fatal(err)
		}
		return l.Albums[0].Chosen
	}
	if !chosen() {
		t.Error("a cover made is not said chosen")
	}
	changed(t, c, AlbumChange{ID: s, Out: []Key{ron(0)}})
	if got, _ := listedAlbums(t, c); got[s] != "Sea 2 0002" || chosen() {
		t.Errorf("out of it %v, chosen %v", got, chosen())
	}
	if a := albumsSay(t, c, "A", nil, covers(3, 1, lake, 0)); !slices.Equal(a.GoneAlbums, []string{lake}) {
		t.Errorf("no such album %+v", a)
	}
}
