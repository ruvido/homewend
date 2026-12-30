// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"maps"
	"slices"
	"testing"
	"time"
)

const pixel, tablet = "phone-1", "phone-2"

// folderRecord is a folder's record; ago below -1 is no time.
func folderRecord(n int64, id string, name *string, hidden *bool, gone bool, ago int64) FolderRecord {
	r := FolderRecord{N: n, Folder: id, Name: name, Hidden: hidden, Gone: gone}
	if ago >= -1 {
		r.Ago = &ago
	}
	return r
}

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

// filed is photo i put in folder id, or taken out of it, as a phone says it.
func filed(n int64, i int, id string, in bool, ago int64) MarkAction {
	a := act(n, in, ago)
	a.Hash, a.State = hashed(i), State(folderState+id)
	return a
}

// foldersSay says folder records and marks to ron's shelf, from phone.
func foldersSay(t *testing.T, c *Catalog, phone, install string, records []FolderRecord, marks ...MarkAction) MarkAnswer {
	t.Helper()
	s, err := c.Shelf("ron")
	if err != nil {
		t.Fatal(err)
	}
	a, err := c.Marks("ron", MarkQuestion{Shelf: s.ID, Install: install, Folders: records, Marks: marks, Phone: phone}, time.Now())
	if err != nil || a.Other {
		t.Fatalf("%+v %v", a, err)
	}
	return a
}

// folderRow is phone's folder id as kept: its name, hidden and gone.
func folderRow(t *testing.T, c *Catalog, phone, id string) (name string, hidden, gone bool) {
	t.Helper()
	if err := c.db.QueryRow(`SELECT name, hidden, gone FROM phone_folders WHERE phone = ? AND id = ?`, phone, id).Scan(&name, &hidden, &gone); err != nil {
		t.Fatal(err)
	}
	return name, hidden, gone
}

// broughtBy says photos of ron's library came under account.
func broughtBy(t *testing.T, c *Catalog, account string, photos ...int) {
	t.Helper()
	for _, i := range photos {
		if _, err := c.db.Exec(`INSERT INTO owners (account, photo) SELECT ?, id FROM library_photos WHERE hash = ? AND profile = 'ron'`, account, hashed(i)); err != nil {
			t.Fatal(err)
		}
	}
}

// hiddenOf are the photos All photos leaves out, by number.
func hiddenOf(t *testing.T, c *Catalog) []int {
	t.Helper()
	set, err := c.phoneHidden()
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	for i := range 10 {
		if set.keys[Key{hashed(i), "ron"}] {
			out = append(out, i)
		}
	}
	return out
}

// A folder is made by a name, renamed by the later, only made by one with no
// time, and refused alone when its id or name is none; one gone comes back
// with a name. The same id of two phones is two folders.
func TestAPhonesFolders(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 2)
	a := foldersSay(t, c, pixel, "A", []FolderRecord{
		folderRecord(1, "-42", called(" WhatsApp Images "), nil, false, 5000),
		folderRecord(2, "abc", called("Bad"), nil, false, 0),
		folderRecord(3, "7", called("  "), nil, false, 0),
		folderRecord(4, "9", nil, yes(), false, 0), // no name, not known: nothing
	}, filed(5, 0, "-42", true, 4000), filed(6, 1, "9", true, 4000), filed(7, 1, "x1", true, 0))
	if !slices.Equal(a.BadFolders, []string{"x1", "abc", "7"}) || !slices.Equal(a.GoneFolders, []string{"9"}) {
		t.Fatalf("bad %v gone %v", a.BadFolders, a.GoneFolders)
	}
	// Said back as the phone says it.
	if len(a.Said) != 1 || a.Said[0].State != "folder:-42" || string(a.Said[0].Value) != "true" {
		t.Fatalf("said %+v", a.Said)
	}
	if name, hidden, _ := folderRow(t, c, pixel, "-42"); name != "WhatsApp Images" || hidden {
		t.Fatalf("made %q %v", name, hidden)
	}
	// Earlier: kept out; later: renamed and hidden; no time on one known: nothing.
	foldersSay(t, c, pixel, "B", []FolderRecord{folderRecord(1, "-42", called("Old"), yes(), false, 9000)})
	foldersSay(t, c, pixel, "B", []FolderRecord{folderRecord(2, "-42", called("WhatsApp"), yes(), false, 1000)})
	foldersSay(t, c, pixel, "C", []FolderRecord{folderRecord(1, "-42", called("Untimed"), no(), false, noTime)})
	// Said again, however late: as once.
	foldersSay(t, c, pixel, "B", []FolderRecord{folderRecord(2, "-42", called("Again"), no(), false, 0)})
	if name, hidden, _ := folderRow(t, c, pixel, "-42"); name != "WhatsApp" || !hidden {
		t.Fatalf("now %q %v", name, hidden)
	}
	// Another phone's -42 is another folder.
	foldersSay(t, c, tablet, "T", []FolderRecord{folderRecord(1, "-42", called("Camera"), nil, false, 0)})
	if name, hidden, _ := folderRow(t, c, tablet, "-42"); name != "Camera" || hidden {
		t.Fatalf("the tablet's %q %v", name, hidden)
	}
	// Gone, then named again: back.
	foldersSay(t, c, pixel, "B", []FolderRecord{folderRecord(3, "-42", nil, nil, true, 0)})
	if _, _, gone := folderRow(t, c, pixel, "-42"); !gone {
		t.Fatal("not gone")
	}
	foldersSay(t, c, pixel, "B", []FolderRecord{folderRecord(4, "-42", nil, no(), false, 0)})
	if _, _, gone := folderRow(t, c, pixel, "-42"); !gone {
		t.Fatal("back without a name")
	}
	foldersSay(t, c, pixel, "B", []FolderRecord{folderRecord(5, "-42", called("WhatsApp"), nil, false, 0)})
	if _, hidden, gone := folderRow(t, c, pixel, "-42"); gone || hidden {
		t.Fatalf("back: gone %v hidden %v", gone, hidden)
	}
	// Gone, a name with no time (a phone installed again) brings it back too.
	foldersSay(t, c, pixel, "B", []FolderRecord{folderRecord(6, "-42", nil, nil, true, 0)})
	foldersSay(t, c, pixel, "D", []FolderRecord{folderRecord(1, "-42", called("WhatsApp"), nil, false, noTime)})
	if _, _, gone := folderRow(t, c, pixel, "-42"); gone {
		t.Fatal("not back with no time")
	}
	// A question without a phone says no folder.
	s, _ := c.Shelf("ron")
	if a, err := c.Marks("ron", MarkQuestion{Shelf: s.ID, Install: "A", Marks: []MarkAction{filed(9, 0, "-42", false, 0)}}, time.Now()); err != nil || len(a.Said) != 0 {
		t.Fatalf("%+v %v", a, err)
	}
}

// Albums, folders and marks are 500 records a call together.
func TestFolderRecordsAreCounted(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 1)
	s, _ := c.Shelf("ron")
	q := MarkQuestion{Shelf: s.ID, Install: "A", Phone: pixel, Folders: make([]FolderRecord, 250), Marks: make([]MarkAction, 251)}
	if _, err := c.Marks("ron", q, time.Now()); err != ErrNotMarks {
		t.Fatalf("501 records: %v", err)
	}
}

// A photo is out of All photos when every phone that says a folder for it
// says a hidden one, and nothing else brought it; gone, unpaired or shown
// again, a folder hides nothing.
func TestPhotosOfHiddenFolders(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 5)
	c.Phones = PhoneSet{IDs: []string{pixel, tablet}, Names: []string{"Pixel", "Tablet"}}
	broughtBy(t, c, PhoneSource+"Pixel", 0, 1, 2, 3, 4)
	broughtBy(t, c, "google/someone@example.com", 2)
	addPhotos(t, c, "ann", 4) // ann has 0 to 3 too
	if _, err := c.db.Exec(`UPDATE library_photos SET trashed = 1 WHERE profile = 'ann' AND hash IN (?, ?, ?)`, hashed(0), hashed(1), hashed(2)); err != nil {
		t.Fatal(err)
	}
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(1, "1", called("WhatsApp Images"), yes(), false, 0), folderRecord(2, "2", called("Camera"), nil, false, 0)},
		filed(3, 0, "1", true, 0), filed(4, 1, "1", true, 0), filed(5, 2, "1", true, 0), filed(6, 3, "1", true, 0), filed(7, 4, "1", true, 0))
	// 1 is in a folder of the tablet that is not hidden; 2 came from Takeout
	// too; 3 is in ann's library.
	foldersSay(t, c, tablet, "T", []FolderRecord{folderRecord(1, "5", called("Download"), nil, false, 0)}, filed(2, 1, "5", true, 0))
	if got := hiddenOf(t, c); !slices.Equal(got, []int{0, 4}) {
		t.Fatalf("hidden %v", got)
	}
	// The grid keeps them for search, marked; an album's list does not mark them.
	page, err := c.Page(Filter{Grid: true})
	if err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, p := range page {
		if p.Hidden {
			marked++
		}
	}
	if marked != 2 || len(page) != 6 {
		t.Fatalf("%d of %d marked", marked, len(page))
	}
	// Out of the years: ron's 1, 2, 3 and ann's 3 (a photo of two, once).
	if years, err := c.CountsByYear(nil); err != nil || years[""] != 3 {
		t.Fatalf("by year %v %v", years, err)
	}
	// Moved to another folder: the old one false, the new one true.
	foldersSay(t, c, pixel, "P", nil, filed(8, 4, "1", false, 0), filed(9, 4, "2", true, 0))
	if got := hiddenOf(t, c); !slices.Equal(got, []int{0}) {
		t.Fatalf("after the move %v", got)
	}
	// The window shows it again: no install, so the phone's next counter still counts.
	if err := c.ShowFolder(pixel, "1", true); err != nil {
		t.Fatal(err)
	}
	if got := hiddenOf(t, c); len(got) != 0 {
		t.Fatalf("shown again %v", got)
	}
	// A hide the phone made before the window's show loses; a later one wins.
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(10, "1", nil, yes(), false, 60000)})
	if got := hiddenOf(t, c); len(got) != 0 {
		t.Fatalf("an older hide %v", got)
	}
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(11, "1", nil, yes(), false, 0)})
	if got := hiddenOf(t, c); !slices.Equal(got, []int{0}) {
		t.Fatalf("a later hide %v", got)
	}
	// Gone, it hides nothing.
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(12, "1", nil, nil, true, 0)})
	if got := hiddenOf(t, c); len(got) != 0 {
		t.Fatalf("gone %v", got)
	}
	if err := c.ShowFolder(pixel, "1", true); err != ErrNoFolder {
		t.Fatalf("a gone folder shown: %v", err)
	}
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(13, "1", called("WhatsApp Images"), nil, false, 0)})
	if got := hiddenOf(t, c); !slices.Equal(got, []int{0}) {
		t.Fatalf("back %v", got)
	}
	// Not paired: nothing; unpaired: its folders are dropped.
	c.Phones.IDs = []string{tablet}
	if got := hiddenOf(t, c); len(got) != 0 {
		t.Fatalf("not paired %v", got)
	}
	c.Phones.IDs = []string{pixel, tablet}
	if err := c.DropPhone(pixel); err != nil {
		t.Fatal(err)
	}
	if got := hiddenOf(t, c); len(got) != 0 {
		t.Fatalf("dropped %v", got)
	}
	folders, err := c.FoldersShown(nil)
	if err != nil || len(folders) != 1 || folders[0].Phone != tablet || folders[0].Count != 1 {
		t.Fatalf("folders %+v %v", folders, err)
	}
	if keys, err := c.InFolder(tablet, "5"); err != nil || len(keys) != 1 || keys[0].Hash != hashed(1) {
		t.Fatalf("in the folder %v %v", keys, err)
	}
}

// The window lists a folder while some of its photos are in the lists: named
// alone it is not there, its first photo brings it, its last in the Trash
// takes it away. The phone reads all of its own, empty ones too.
func TestAFolderWithNoPhotosIsNotListed(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 1)
	c.Phones = PhoneSet{IDs: []string{pixel}}
	listed := func(want ...string) {
		t.Helper()
		folders, err := c.FoldersShown(nil)
		var got []string
		for _, f := range folders {
			got = append(got, f.ID)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("listed %v, not %v: %v", got, want, err)
		}
		if own, err := c.PhoneFolders("ron"); err != nil || len(own[pixel]) != 2 {
			t.Fatalf("the phone's own %v %v", own, err)
		}
	}
	trash := func(trashed bool) {
		t.Helper()
		if _, err := c.db.Exec(`UPDATE library_photos SET trashed = ?`, trashed); err != nil {
			t.Fatal(err)
		}
	}
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(1, "1", called("Signal"), nil, false, 0), folderRecord(2, "2", called("Signal"), yes(), false, 0)})
	listed()
	foldersSay(t, c, pixel, "P", nil, filed(3, 0, "2", true, 0))
	listed("2")
	trash(true)
	listed()
	trash(false)
	listed("2")
}

// The phone's list says each photo hidden, and the folders of the phone that
// asks; a folder shown from the window changes its tag.
func TestTheListSaysHidden(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 2)
	c.Phones = PhoneSet{IDs: []string{pixel, tablet}, Names: []string{"Pixel"}}
	broughtBy(t, c, PhoneSource+"Pixel", 0, 1)
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(1, "1", called("Screenshots"), yes(), false, 0)}, filed(2, 0, "1", true, 0))
	listOf := func() (string, []ListedFolder) {
		l, _, err := c.Listing("ron")
		if err != nil {
			t.Fatal(err)
		}
		base, _, err := l.Tag()
		if err != nil {
			t.Fatal(err)
		}
		by, err := c.PhoneFolders("ron")
		if err != nil {
			t.Fatal(err)
		}
		tag, _ := WithFolders(base, by[pixel])
		return tag, by[tablet]
	}
	before, theTablets := listOf()
	if theTablets != nil {
		t.Fatalf("the tablet's %v", theTablets)
	}
	_, photos, err := c.Month("ron", undatedMonth)
	if err != nil || bytes.Count(photos, []byte(`"hidden":true`)) != 1 {
		t.Fatalf("month %s %v", photos, err)
	}
	if err := c.ShowFolder(pixel, "1", true); err != nil {
		t.Fatal(err)
	}
	after, _ := listOf()
	if after == before {
		t.Fatal("the tag did not move")
	}
	by, _ := c.PhoneFolders("ron")
	if want := []ListedFolder{{"1", false}}; !slices.Equal(by[pixel], want) || len(slices.Collect(maps.Keys(by))) != 1 {
		t.Fatalf("folders %v", by)
	}
}

// A library renamed takes its phones' folders with it.
func TestFoldersFollowARename(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 1)
	c.Phones = PhoneSet{IDs: []string{pixel}}
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(1, "1", called("Camera"), nil, false, 0)}, filed(2, 0, "1", true, 0))
	if err := c.renameProfile(t.TempDir(), Renaming{From: "ron", To: "ronald"}); err != nil {
		t.Fatal(err)
	}
	folders, err := c.FoldersShown(nil)
	if by, _ := c.PhoneFolders("ronald"); err != nil || len(folders) != 1 || folders[0].Count != 1 || len(by[pixel]) != 1 {
		t.Fatalf("%+v %v %v", folders, by, err)
	}
}

// A folder imported under a phone's name is an import: its photos show. The
// backups older versions recorded so are the phone's once its first folder
// is said, and an import after is not.
func TestAnImportNamedLikeAPhone(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 3)
	c.Phones = PhoneSet{IDs: []string{pixel}, Names: []string{"Pixel"}}
	broughtBy(t, c, LocalSource+"Pixel", 0, 1) // backed up by an older version
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(1, "1", called("WhatsApp Images"), yes(), false, 0)},
		filed(2, 0, "1", true, 0), filed(3, 1, "1", true, 0), filed(4, 2, "1", true, 0))
	if got := hiddenOf(t, c); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("the older backups %v", got)
	}
	// A folder called Pixel imported now: its photos show, the phone's stay hidden;
	// the move is not done again.
	broughtBy(t, c, LocalSource+"Pixel", 1, 2)
	broughtBy(t, c, PhoneSource+"Pixel", 2)
	if err := c.MoveBackups(); err != nil {
		t.Fatal(err)
	}
	if got := hiddenOf(t, c); !slices.Equal(got, []int{0}) {
		t.Fatalf("after the import %v", got)
	}
}

// A catalog whose phone said its folders before backups had their own
// source moves them all the same, at the next backup or folder said.
func TestBackupsMoveAfterFolders(t *testing.T) {
	t.Parallel()
	c, _ := marking(t, 2)
	broughtBy(t, c, LocalSource+"Pixel", 0, 1)
	foldersSay(t, c, pixel, "P", []FolderRecord{folderRecord(1, "1", called("Screenshots"), yes(), false, 0)}, filed(2, 0, "1", true, 0))
	c.Phones = PhoneSet{IDs: []string{pixel}, Names: []string{"Pixel"}}
	if got := hiddenOf(t, c); len(got) != 0 {
		t.Fatalf("before the move %v", got)
	}
	if err := c.MoveBackups(); err != nil {
		t.Fatal(err)
	}
	if got := hiddenOf(t, c); !slices.Equal(got, []int{0}) {
		t.Fatalf("after the move %v", got)
	}
}

// BenchmarkHiddenFolder is the window on a library of 100,000 photos whose
// phone hides a folder of 10,000: the set worked out once after a write, the
// overview's counts, a grid load and a month of the phone's list.
func BenchmarkHiddenFolder(b *testing.B) {
	c, _ := marking(b, 100_000)
	c.Phones = PhoneSet{IDs: []string{pixel}, Names: []string{"Pixel"}}
	for _, q := range []string{
		`INSERT INTO owners (account, photo) SELECT '` + PhoneSource + `Pixel', id FROM library_photos`,
		`INSERT INTO phone_folders (phone, id, profile, name, hidden, at, seq) VALUES ('` + pixel + `', '1', 'ron', 'WhatsApp Images', 1, 1, 1)`,
		`INSERT INTO extra_marks (profile, hash, copy, state, value, at, seq) SELECT profile, hash, '', '` + folderState + pixel + `/1', 'true', 0, id FROM library_photos LIMIT 10000`,
	} {
		if _, err := c.db.Exec(q); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("worked out", func(b *testing.B) {
		for b.Loop() {
			if set, err := c.workOutHidden(`["` + pixel + `"]`); err != nil || len(set.keys) != 10_000 {
				b.Fatal(len(set.keys), err)
			}
		}
	})
	b.Run("overview", func(b *testing.B) {
		for b.Loop() {
			years, err := c.CountsByYear(nil)
			if err == nil {
				_, err = c.CountedAgain(nil)
			}
			if err != nil || years[""] != 90_000 {
				b.Fatal(years, err)
			}
		}
	})
	b.Run("grid", func(b *testing.B) {
		for b.Loop() {
			if _, err := c.Page(Filter{Grid: true}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("month", func(b *testing.B) {
		for b.Loop() {
			if _, _, err := c.Month("ron", undatedMonth); err != nil {
				b.Fatal(err)
			}
		}
	})
}
