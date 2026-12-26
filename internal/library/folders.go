// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// A phone's folders (docs/marks.md, "Phone folders") are the phone's, not the
// library's: two phones' "WhatsApp Images" are two folders. Their names and
// whether each is hidden are kept in phone_folders, under the marks' seqs; a
// photo in one is a row of extra_marks, its state "folder:<phone>/<id>".

// foldersSchema keeps what phones said of their folders. gone is not final:
// a later record with a name brings the folder back.
const foldersSchema = `
CREATE TABLE phone_folders (
  phone   TEXT NOT NULL,
  id      TEXT NOT NULL,
  profile TEXT NOT NULL,
  name    TEXT NOT NULL,
  hidden  INTEGER NOT NULL DEFAULT 0,
  gone    INTEGER NOT NULL DEFAULT 0,
  at      INTEGER NOT NULL,
  seq     INTEGER NOT NULL,
  install TEXT NOT NULL DEFAULT '',
  n       INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (phone, id)
) WITHOUT ROWID;
-- The hidden rule asks of each photo which accounts brought it: owners had no index by photo.
CREATE INDEX owners_by_photo ON owners(photo);
`

// folderState is how a phone says a photo's place in one of its folders,
// "folder:<id>"; the catalog keeps it as "folder:<phone>/<id>".
const folderState = "folder:"

// FolderRecord is what a phone did to one of its folders Ago ms before it said
// it: named it, renamed it, hid or showed it, or found it gone.
type FolderRecord struct {
	N      int64
	Folder string
	Name   *string
	Hidden *bool
	Gone   bool
	Ago    *int64
}

// PhoneSet is who the phones are, as the hidden rule needs them: the ids of
// those paired, and the names of all, unpaired too, whose backups older
// versions recorded as an import's, LocalSource and the name (moveBackups).
type PhoneSet struct {
	IDs, Names []string
}

// PhoneSource begins the source of the photos a phone backed up, followed by
// its name: under LocalSource, as a card's, but never an import's, whose
// name is a folder's or a card's and has no "/".
const PhoneSource = LocalSource + "phone/"

// MoveBackups gives the phones' backups that older versions recorded as an
// import's their own source. Done once, before this version records the first
// backup or folder (no phone source yet): an import made after is told from
// them, and none before is.
// shortcut: a folder imported before under a phone's very name is taken as
// its backups; nothing recorded tells them apart.
func (c *Catalog) MoveBackups() error {
	// Read first: a backup of thousands asks at every photo, and takes no write lock for it.
	if moved, err := phoneSourced(c.db); err != nil || moved {
		return err
	}
	return c.inTx(c.moveBackups)
}

// phoneSourced is whether any photo has a phone's own source yet.
func phoneSourced(q querier) (moved bool, err error) {
	err = q.QueryRowContext(context.Background(), `SELECT EXISTS (SELECT 1 FROM owners WHERE account GLOB ?)`, PhoneSource+"*").Scan(&moved)
	return moved, err
}

func (c *Catalog) moveBackups(tx *sql.Tx) error {
	moved, err := phoneSourced(tx)
	if err != nil || moved || len(c.Phones.Names) == 0 {
		return err
	}
	names, _ := json.Marshal(c.Phones.Names)
	_, err = tx.Exec(`UPDATE OR REPLACE owners SET account = ? || substr(account, ?)
		WHERE account IN (SELECT ? || value FROM json_each(?))`, PhoneSource, len(LocalSource)+1, LocalSource, string(names))
	return err
}

// isFolderID is whether id may name a folder: a MediaStore bucket id.
var isFolderID = regexp.MustCompile(`^-?[0-9]{1,20}$`).MatchString

// IsFolderMember is whether state says a photo's place in a phone's folder,
// as said or as kept.
func IsFolderMember(state State) bool { return strings.HasPrefix(string(state), folderState) }

// inFolderRow is the SQL that joins phone_folders f to the rows of
// extra_marks m that say a photo is in it.
const inFolderRow = `m.profile = f.profile AND m.state = '` + folderState + `' || f.phone || '/' || f.id AND m.value = 'true' AND m.copy = ''`

// folderMember is the state a photo in phone's folder id is kept under.
func folderMember(phone, id string) State { return State(folderState + phone + "/" + id) }

// spoken is state as a phone says it: a folder's without the phone.
func spoken(state State) State {
	if id, ok := strings.CutPrefix(string(state), folderState); ok {
		if _, id, scoped := strings.Cut(id, "/"); scoped {
			return State(folderState + id)
		}
	}
	return state
}

// ErrNoFolder is a folder no phone has.
var ErrNoFolder = errors.New("no such folder")

// applyFolders applies the records phone says of its folders, by rules 2 and
// 4 of marks: those without a time first, which only make a folder not known.
// It answers the folders there are after them; it keeps the records refused
// in BadFolders and those of folders never made in GoneFolders.
func (a *MarkAnswer) applyFolders(tx *sql.Tx, profile, phone, install string, records []FolderRecord, then time.Time) (known map[string]bool, err error) {
	known = map[string]bool{}
	ids, err := texts(tx.Query(`SELECT id FROM phone_folders WHERE phone = ?`, phone))
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		known[id] = true
	}
	for _, timed := range []bool{false, true} {
		for _, r := range records {
			if (r.Ago != nil) != timed {
				continue
			}
			var name string
			if r.Name != nil {
				name = strings.TrimSpace(*r.Name)
			}
			if !isFolderID(r.Folder) || r.Name != nil && (name == "" || len(name) > maxAlbumName) {
				a.badFolder(r.Folder)
				continue
			}
			var was struct {
				name         string
				hidden, gone bool
				at, n        int64
				install      string
			}
			switch err := tx.QueryRow(`SELECT name, hidden, gone, at, install, n FROM phone_folders WHERE phone = ? AND id = ?`, phone, r.Folder).
				Scan(&was.name, &was.hidden, &was.gone, &was.at, &was.install, &was.n); {
			case errors.Is(err, sql.ErrNoRows):
			case err != nil:
				return nil, err
			}
			is := mark{install: install, n: r.N}
			if timed {
				is.at = max(1, then.UnixMilli()-max(0, *r.Ago))
			}
			if !known[r.Folder] && r.Name == nil {
				continue // nothing to make it with
			}
			// Gone is not final: a name with no time makes it again.
			is, later := is.over(mark{at: was.at, install: was.install, n: was.n}, known[r.Folder] && !(was.gone && r.Name != nil))
			if !later {
				continue
			}
			if r.Name == nil {
				name = was.name
			}
			hidden := was.hidden
			if r.Hidden != nil {
				hidden = *r.Hidden
			}
			// Gone until a name says it is there again.
			gone := r.Gone || was.gone && r.Name == nil
			if _, err := tx.Exec(`INSERT INTO mark_seqs VALUES (?, 1) ON CONFLICT DO UPDATE SET last = last + 1`, profile); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO phone_folders (phone, id, profile, name, hidden, gone, at, install, n, seq)
				VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, (SELECT last FROM mark_seqs WHERE profile = ?3))`,
				phone, r.Folder, profile, name, hidden, gone, is.at, is.install, is.n); err != nil {
				return nil, err
			}
			known[r.Folder] = true
		}
	}
	for _, r := range records {
		if !known[r.Folder] && !slices.Contains(a.BadFolders, r.Folder) {
			a.goneFolder(r.Folder)
		}
	}
	return known, nil
}

func (a *MarkAnswer) badFolder(id string) {
	if !slices.Contains(a.BadFolders, id) {
		a.BadFolders = append(a.BadFolders, id)
	}
}

func (a *MarkAnswer) goneFolder(id string) {
	if !slices.Contains(a.GoneFolders, id) {
		a.GoneFolders = append(a.GoneFolders, id)
	}
}

// ShowFolder shows the photos of phone's folder id in All photos again, or
// hides them, as the phone's own record would: now, and of no install.
func (c *Catalog) ShowFolder(phone, id string, shown bool) error {
	return c.inTx(func(tx *sql.Tx) error {
		var profile string
		err := tx.QueryRow(`SELECT profile FROM phone_folders WHERE phone = ? AND id = ? AND NOT gone`, phone, id).Scan(&profile)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoFolder
		}
		if err != nil {
			return err
		}
		var a MarkAnswer
		hidden, now := !shown, int64(0)
		_, err = a.applyFolders(tx, profile, phone, "", []FolderRecord{{Folder: id, Hidden: &hidden, Ago: &now}}, time.Now())
		return err
	})
}

// DropPhone forgets the folders of phone and the photos said in them: a phone
// unpaired hides nothing.
func (c *Catalog) DropPhone(phone string) error {
	if kept, err := hasTable(c.db, "phone_folders"); err != nil || !kept {
		return err
	}
	return c.inTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM phone_folders WHERE phone = ?`, phone); err != nil {
			return err
		}
		// "/" + 1 is "0": every state of this phone, and no other's.
		_, err := tx.Exec(`DELETE FROM extra_marks WHERE state >= ? AND state < ?`, folderState+phone+"/", folderState+phone+"0")
		return err
	})
}

// FolderCount is a phone's folder as the window lists it: its photos, those
// a list has.
type FolderCount struct {
	Phone  string `json:"phone"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Hidden bool   `json:"hidden"`
	Count  int    `json:"count"`
}

// Folders are the folders of the paired phones of the libraries of s, by
// phone then name; gone ones are not, nor those with no photo a list has.
func (c *Catalog) folders(s scope) ([]FolderCount, error) {
	out := []FolderCount{}
	if kept, err := hasTable(c.db, "phone_folders"); err != nil || !kept || len(c.Phones.IDs) == 0 {
		return out, err
	}
	of, args := s("f.profile")
	ids, _ := json.Marshal(c.Phones.IDs)
	rows, err := c.db.Query(`SELECT f.phone, f.id, f.name, f.hidden, COUNT(p.id) FROM phone_folders f
		JOIN extra_marks m ON `+inFolderRow+`
		JOIN library_photos p ON p.profile = m.profile AND p.hash = m.hash AND `+c.listed("p")+`
		WHERE NOT f.gone AND f.phone IN (SELECT value FROM json_each(?)) AND `+of+`
		GROUP BY f.phone, f.id ORDER BY f.phone, f.name, f.id`, append([]any{string(ids)}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f FolderCount
		if err := rows.Scan(&f.Phone, &f.ID, &f.Name, &f.Hidden, &f.Count); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FoldersShown are the folders, with photos, of the paired phones of the
// libraries not hidden.
func (c *Catalog) FoldersShown(hidden []string) ([]FolderCount, error) {
	return c.folders(notHidden(hidden))
}

// FolderPlace is the phone and folder place names, "folder:<phone>/<id>",
// as a list is asked for it: the state its photos are kept under.
func FolderPlace(place string) (phone, id string, ok bool) {
	rest, ok := strings.CutPrefix(place, folderState)
	if !ok {
		return "", "", false
	}
	return strings.Cut(rest, "/")
}

// InFolder are the photos said to be in phone's folder id: none, of a folder
// not there. Some may be in the Trash, which a page leaves out.
func (c *Catalog) InFolder(phone, id string) ([]Key, error) {
	if kept, err := hasTable(c.db, "phone_folders"); err != nil || !kept {
		return []Key{}, err
	}
	return keysOf(c.db.Query(`SELECT m.hash, m.profile FROM phone_folders f JOIN extra_marks m ON `+inFolderRow+`
		WHERE f.phone = ? AND f.id = ? AND NOT f.gone`, phone, id))
}

// hiddenSet is what phoneHidden works out: the photos All photos leaves out,
// and their ids as a JSON array, for a count to leave them out by.
type hiddenSet struct {
	keys map[Key]bool
	ids  string
}

// hiddenKept is the last hiddenSet worked out, and of what: the catalog as
// written and the phones paired. The overview, the grid, a search and the
// phones' lists all ask it, again and again while nothing changes. Held while
// one is worked out, so that two asking at once wait for one answer.
var hiddenKept struct {
	sync.Mutex
	written Written
	phones  string
	set     hiddenSet
}

// phoneHidden are the photos All photos leaves out: each phone that says a
// folder for one says a hidden one, and only phones brought it, no import,
// no Takeout, no other library showing it. Worked out over every library,
// so that the window and a phone agree, once for each write of the catalog.
func (c *Catalog) phoneHidden() (hiddenSet, error) {
	if kept, err := hasTable(c.db, "phone_folders"); err != nil || !kept || len(c.Phones.IDs) == 0 {
		return hiddenSet{}, err
	}
	written, err := c.Written()
	list, _ := json.Marshal(c.Phones.IDs)
	phones := string(list)
	hiddenKept.Lock()
	defer hiddenKept.Unlock()
	if err == nil && hiddenKept.written == written && hiddenKept.phones == phones {
		return hiddenKept.set, nil
	}
	set, werr := c.workOutHidden(phones)
	if werr != nil {
		return hiddenSet{}, werr
	}
	// One whose state cannot be read is not kept: nothing would say it changed.
	if err == nil {
		hiddenKept.written, hiddenKept.phones, hiddenKept.set = written, phones, set
	}
	return set, nil
}

// workOutHidden is phoneHidden of the paired phones, a JSON array, read
// from the catalog. Few photos, read by the folders' members.
func (c *Catalog) workOutHidden(phones string) (hiddenSet, error) {
	set := hiddenSet{keys: map[Key]bool{}}
	rows, err := c.db.Query(`WITH said AS (
		  SELECT p.id, p.hash FROM phone_folders f JOIN extra_marks m ON `+inFolderRow+`
		  JOIN library_photos p ON p.hash = m.hash AND p.profile = m.profile
		  WHERE NOT f.gone AND f.phone IN (SELECT value FROM json_each(?))
		  GROUP BY p.id HAVING MIN(f.hidden) = 1),
		-- Brought by phones alone; none known (recorded before sources were kept) is not.
		alone AS (SELECT * FROM said s WHERE EXISTS (SELECT 1 FROM owners o WHERE o.photo = s.id)
		  AND NOT EXISTS (SELECT 1 FROM owners o WHERE o.photo = s.id AND o.account NOT GLOB '`+PhoneSource+`*'))
		SELECT p.id, p.hash, p.profile FROM alone a JOIN library_photos p ON p.id = a.id
		-- Another library showing it shows it.
		WHERE NOT EXISTS (SELECT 1 FROM library_photos q WHERE q.hash = a.hash AND q.id NOT IN (SELECT id FROM alone) AND `+c.listed("q")+`)`, phones)
	if err != nil {
		return set, err
	}
	defer rows.Close()
	all := []int64{}
	for rows.Next() {
		var id int64
		var k Key
		if err := rows.Scan(&id, &k.Hash, &k.Profile); err != nil {
			return set, err
		}
		set.keys[k] = true
		all = append(all, id)
	}
	list, _ := json.Marshal(all)
	set.ids = string(list)
	return set, rows.Err()
}

// notPhoneHidden is the SQL a count of All photos adds to its WHERE, of the
// table t, and its arguments: the photos phoneHidden leaves out.
func (c *Catalog) notPhoneHidden(t string) (string, []any, error) {
	set, err := c.phoneHidden()
	if err != nil || len(set.keys) == 0 {
		return "", nil, err
	}
	return ` AND ` + t + `.id NOT IN (SELECT value FROM json_each(?))`, []any{set.ids}, nil
}

// keysOf reads rows of a hash and a profile.
func keysOf(rows *sql.Rows, err error) ([]Key, error) {
	keys := []Key{}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k Key
		if err := rows.Scan(&k.Hash, &k.Profile); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// ListedFolder is one of a phone's own folders, as its list says it.
type ListedFolder struct {
	Folder string `json:"folder"`
	Hidden bool   `json:"hidden"`
}

// PhoneFolders are the folders each phone of profile's library has, by
// phone; gone ones are not.
func (c *Catalog) PhoneFolders(profile string) (map[string][]ListedFolder, error) {
	by := map[string][]ListedFolder{}
	if kept, err := hasTable(c.db, "phone_folders"); err != nil || !kept {
		return by, err
	}
	rows, err := c.db.Query(`SELECT phone, id, hidden FROM phone_folders WHERE profile = ? AND NOT gone ORDER BY phone, id`, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var phone string
		var f ListedFolder
		if err := rows.Scan(&phone, &f.Folder, &f.Hidden); err != nil {
			return nil, err
		}
		by[phone] = append(by[phone], f)
	}
	return by, rows.Err()
}
