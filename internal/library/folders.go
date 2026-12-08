// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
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

// PhoneSet is who the paired phones are, as the hidden rule needs them: their
// ids, and the accounts the photos they backed up were brought in under,
// those of the phones unpaired too.
type PhoneSet struct {
	IDs, Accounts []string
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
// phone then name; gone ones are not.
func (c *Catalog) folders(s scope) ([]FolderCount, error) {
	out := []FolderCount{}
	if kept, err := hasTable(c.db, "phone_folders"); err != nil || !kept || len(c.Phones.IDs) == 0 {
		return out, err
	}
	of, args := s("f.profile")
	ids, _ := json.Marshal(c.Phones.IDs)
	rows, err := c.db.Query(`SELECT f.phone, f.id, f.name, f.hidden, COUNT(p.id) FROM phone_folders f
		LEFT JOIN extra_marks m ON `+inFolderRow+`
		LEFT JOIN library_photos p ON p.profile = m.profile AND p.hash = m.hash AND `+c.listed("p")+`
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

// FoldersShown are the folders of the paired phones of the libraries not hidden.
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

// phoneHidden are the photos of the libraries keep keeps that All photos
// leaves out: each phone that says a folder for it says a hidden one, and
// nothing else brought it, no import, no Takeout, no other library showing
// it. Worked out over every library, so that the window and a phone agree;
// few, read by the folders' members. where, of library_photos with its
// arguments after, narrows the photos looked at: a month's.
func (c *Catalog) phoneHidden(keep func(profile string) bool, where string, args ...any) (map[Key]bool, error) {
	hidden := map[Key]bool{}
	if kept, err := hasTable(c.db, "phone_folders"); err != nil || !kept || len(c.Phones.IDs) == 0 {
		return hidden, err
	}
	ids, _ := json.Marshal(c.Phones.IDs)
	if where != "" {
		where = ` AND m.hash IN (SELECT hash FROM library_photos WHERE 1` + where + `)`
	}
	keys, err := keysOf(c.db.Query(`SELECT m.hash, m.profile FROM phone_folders f JOIN extra_marks m
		ON `+inFolderRow+`
		WHERE NOT f.gone AND f.phone IN (SELECT value FROM json_each(?))`+where+`
		GROUP BY m.profile, m.hash HAVING MIN(f.hidden) = 1`, append([]any{string(ids)}, args...)...))
	if err != nil || len(keys) == 0 {
		return hidden, err
	}
	list, _ := json.Marshal(keys)
	accounts, _ := json.Marshal(c.Phones.Accounts)
	// Brought by something else than a phone: an account not a phone's, or
	// none known (recorded before sources were kept).
	others, err := keysOf(c.db.Query(`SELECT p.hash, p.profile FROM library_photos p
		WHERE (p.hash, p.profile) IN (SELECT value ->> 'hash', value ->> 'profile' FROM json_each(?1))
		AND (NOT EXISTS (SELECT 1 FROM owners o WHERE o.photo = p.id)
		  OR EXISTS (SELECT 1 FROM owners o WHERE o.photo = p.id AND o.account NOT IN (SELECT value FROM json_each(?2))))`, string(list), string(accounts)))
	if err != nil {
		return nil, err
	}
	hashes := map[string]bool{}
	for _, k := range keys {
		hidden[k], hashes[k.Hash] = true, true
	}
	for _, k := range others {
		delete(hidden, k)
	}
	// Another library showing it shows it.
	all, _ := json.Marshal(slices.Collect(maps.Keys(hashes)))
	copies, err := keysOf(c.db.Query(`SELECT hash, profile FROM library_photos p WHERE hash IN (SELECT value FROM json_each(?)) AND `+c.listed("p"), string(all)))
	if err != nil {
		return nil, err
	}
	shown := map[string]bool{}
	for _, k := range copies {
		if !hidden[k] {
			shown[k.Hash] = true
		}
	}
	for k := range hidden {
		if shown[k.Hash] || !keep(k.Profile) {
			delete(hidden, k)
		}
	}
	return hidden, nil
}

// phoneHiddenShown are the photos of the libraries not hidden that All
// photos leaves out (phoneHidden).
func (c *Catalog) phoneHiddenShown(hidden []string) (map[Key]bool, error) {
	return c.phoneHidden(func(p string) bool { return !slices.Contains(hidden, p) }, "")
}

// notPhoneHidden is the SQL a count of All photos adds to its WHERE, of the
// table t, and its arguments: the photos phoneHiddenShown leaves out.
func (c *Catalog) notPhoneHidden(t string, hidden []string) (string, []any, error) {
	keys, err := c.phoneHiddenShown(hidden)
	if err != nil || len(keys) == 0 {
		return "", nil, err
	}
	list, _ := json.Marshal(slices.Collect(maps.Keys(keys)))
	return ` AND (` + t + `.hash, ` + t + `.profile) NOT IN (SELECT value ->> 'hash', value ->> 'profile' FROM json_each(?))`, []any{string(list)}, nil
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
