// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ruvido/homewend/internal/edit"
)

// A mark is what a person set on a photo of their library, kept with when it
// was set and a number that grows with each, for a phone to hear of it and to
// say its own: the heart, and the edit.

// marksSchema is what keeps them. A heart is noted by the triggers, in the
// statement that sets it: nothing, not even a program from before marks, sets
// one and leaves it unnoted, or forgets or refiles a photo and leaves its
// mark. A photo with no mark, given the state it has, has none after.
//
// at is the computer's, in ms; the hearts there are have no time, 0. install
// and n are of the last phone's mark it took. The seq is taken from a counter
// that outlives the marks: deleted, its number is never another's. Every opening reads this text: it is short.
const marksSchema = `
CREATE TABLE catalog_id (id TEXT NOT NULL);
INSERT INTO catalog_id VALUES (lower(hex(randomblob(16))));
CREATE TABLE marks (
  profile TEXT NOT NULL,
  hash    TEXT NOT NULL,
  state   TEXT NOT NULL,
  value   INTEGER NOT NULL,
  at      INTEGER NOT NULL,
  seq     INTEGER NOT NULL,
  install TEXT NOT NULL DEFAULT '',
  n       INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (profile, hash, state)
) WITHOUT ROWID;
CREATE INDEX marks_by_seq ON marks(profile, seq);
CREATE TABLE mark_seqs (profile TEXT PRIMARY KEY, last INTEGER NOT NULL) WITHOUT ROWID;
INSERT INTO marks (profile, hash, state, value, at, seq)
  SELECT profile, hash, '` + string(Favorite) + `', 1, 0, ROW_NUMBER() OVER (PARTITION BY profile ORDER BY id)
  FROM library_photos WHERE ` + string(Favorite) + ` = 1;
INSERT INTO mark_seqs SELECT profile, MAX(seq) FROM marks GROUP BY profile;
CREATE TRIGGER mark_noted AFTER UPDATE OF ` + string(Favorite) + ` ON library_photos
WHEN NEW.` + string(Favorite) + ` <> OLD.` + string(Favorite) + ` OR EXISTS (SELECT 1 FROM marks WHERE profile = NEW.profile AND hash = NEW.hash) BEGIN
  INSERT INTO mark_seqs VALUES (NEW.profile, 1) ON CONFLICT DO UPDATE SET last = last + 1;
  INSERT INTO marks (profile, hash, state, value, at, seq)
    SELECT profile, NEW.hash, '` + string(Favorite) + `', NEW.` + string(Favorite) + `, CAST(unixepoch('subsec') * 1000 AS INTEGER), last
    FROM mark_seqs WHERE profile = NEW.profile
    ON CONFLICT DO UPDATE SET value = excluded.value, at = excluded.at, seq = excluded.seq;
END;
CREATE TRIGGER mark_refiled AFTER UPDATE OF profile ON library_photos
WHEN EXISTS (SELECT 1 FROM marks WHERE profile = OLD.profile AND hash = NEW.hash) BEGIN
  INSERT INTO mark_seqs VALUES (NEW.profile, 1) ON CONFLICT DO UPDATE SET last = last + 1;
  UPDATE marks SET profile = NEW.profile, seq = (SELECT last FROM mark_seqs WHERE profile = NEW.profile)
    WHERE profile = OLD.profile AND hash = NEW.hash;
END;
CREATE TRIGGER mark_forgotten AFTER DELETE ON library_photos BEGIN
  DELETE FROM marks WHERE profile = OLD.profile AND hash = OLD.hash;
END;
`

// editsSchema keeps the edits, under the marks' seqs and rules. They have a
// table of their own: an older program reads a mark's value as a number. A
// value is the JSON as it was said, NULL the photo as it came. Setting one
// takes a seq; a program from before edits that forgets a photo, or refiles
// it, does so to its edit.
const editsSchema = `
CREATE TABLE edits (
  profile TEXT NOT NULL,
  hash    TEXT NOT NULL,
  value   TEXT,
  at      INTEGER NOT NULL,
  seq     INTEGER NOT NULL,
  install TEXT NOT NULL DEFAULT '',
  n       INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (profile, hash)
);
CREATE INDEX edits_by_seq ON edits(profile, seq);
CREATE TRIGGER edit_noted AFTER UPDATE OF profile, value ON edits BEGIN
  INSERT INTO mark_seqs VALUES (NEW.profile, 1) ON CONFLICT DO UPDATE SET last = last + 1;
  UPDATE edits SET seq = (SELECT last FROM mark_seqs WHERE profile = NEW.profile)
    WHERE profile = NEW.profile AND hash = NEW.hash;
END;
CREATE TRIGGER edit_refiled AFTER UPDATE OF profile ON library_photos BEGIN
  UPDATE edits SET profile = NEW.profile WHERE profile = OLD.profile AND hash = NEW.hash;
END;
CREATE TRIGGER edit_forgotten AFTER DELETE ON library_photos BEGIN
  DELETE FROM edits WHERE profile = OLD.profile AND hash = OLD.hash;
END;
`

// extraSchema keeps the marks an older program must not read: a copy's heart
// and edit, the date a person gave, a copy's tombstone. It reads marks and
// edits by (profile, hash) alone, and would say a copy's as its photo's. Under
// the same seqs and rules, by (profile, hash, copy, state), copy "" the
// photo itself; value is the JSON as said, NULL for null. due: a date said
// and not yet given to its photo, which waits for the library's turn. restored is when a
// photo last left the Trash, in ms: a phone empties none restored since it
// saw it there. Noted by triggers, an older program's Restore too.
const extraSchema = `
CREATE TABLE extra_marks (
  profile TEXT NOT NULL,
  hash    TEXT NOT NULL,
  copy    TEXT NOT NULL,
  state   TEXT NOT NULL,
  value   TEXT,
  at      INTEGER NOT NULL,
  seq     INTEGER NOT NULL,
  install TEXT NOT NULL DEFAULT '',
  n       INTEGER NOT NULL DEFAULT 0,
  due     INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (profile, hash, copy, state)
);
CREATE INDEX extra_marks_by_seq ON extra_marks(profile, seq);
CREATE TRIGGER extra_mark_noted AFTER UPDATE OF profile, value ON extra_marks BEGIN
  INSERT INTO mark_seqs VALUES (NEW.profile, 1) ON CONFLICT DO UPDATE SET last = last + 1;
  UPDATE extra_marks SET seq = (SELECT last FROM mark_seqs WHERE profile = NEW.profile)
    WHERE profile = NEW.profile AND hash = NEW.hash AND copy = NEW.copy AND state = NEW.state;
END;
CREATE TRIGGER extra_mark_refiled AFTER UPDATE OF profile ON library_photos BEGIN
  UPDATE extra_marks SET profile = NEW.profile WHERE profile = OLD.profile AND hash = NEW.hash;
END;
CREATE TRIGGER extra_mark_forgotten AFTER DELETE ON library_photos BEGIN
  DELETE FROM extra_marks WHERE profile = OLD.profile AND hash = OLD.hash;
END;
ALTER TABLE library_photos ADD COLUMN restored INTEGER NOT NULL DEFAULT 0;
CREATE TRIGGER restore_noted AFTER UPDATE OF trashed ON library_photos WHEN OLD.trashed = 1 AND NEW.trashed = 0 BEGIN
  UPDATE library_photos SET restored = CAST(unixepoch('subsec') * 1000 AS INTEGER) WHERE id = NEW.id;
END;
`

// The states a phone says besides the heart: an edit, in a table of its own;
// a date given, {"taken": <unix ms>, "zone": "+01:00"} or null for the
// file's own; and whether a copy is there, false its tombstone.
const (
	Edit State = "edit"
	Date State = "date"
	Copy State = "copy"
)

// extra is whether the mark of state on copy is kept in extra_marks.
func extra(state State, copy string) bool {
	return copy != "" || state == Date || state == Copy || IsMember(state) || IsCover(state) || IsFolderMember(state)
}

// noMark is the value of a state with no mark: a copy is there until its
// tombstone.
func noMark(state State) string {
	switch {
	case state == Favorite, IsFolderMember(state), IsCover(state):
		return "false"
	case state == Copy:
		return "true"
	}
	return "null"
}

var (
	// ErrNotMarks is a question that is not one of marks.
	ErrNotMarks = errors.New("not a question of marks")
	// ErrNoMarks is a catalog that cannot be written: it takes no marks, or is
	// from before them and could not be given any.
	ErrNoMarks = errors.New("the library cannot be written")
)

// maxMarks is how many marks a question says and an answer has, and
// maxInstall how long an install's id is: it is kept on every row. An answer's
// marks take maxPage bytes at most, when they are more than one: each takes
// markBytes and its own.
const (
	maxMarks   = 500
	maxInstall = 128
	maxPage    = 256 << 10
	markBytes  = len(`{"hash":"","copy":"","state":"","value":},`)
)

// Shelf is a library's marks as a phone names them: the catalog and the
// library as one id, and its last seq.
type Shelf struct {
	ID     string `json:"shelf"`
	Cursor int64  `json:"cursor"`
}

// Shelf is the marks' of profile.
func (c *Catalog) Shelf(profile string) (Shelf, error) {
	var s Shelf
	var id string
	err := c.db.QueryRow(`SELECT id, COALESCE((SELECT last FROM mark_seqs WHERE profile = ?), 0) FROM catalog_id`, profile).Scan(&id, &s.Cursor)
	if err != nil {
		// Asked only now: every other catalog has them.
		var version int
		if c.db.QueryRow(`PRAGMA user_version`).Scan(&version) == nil && version < marksSince {
			err = ErrNoMarks
		}
		return s, err
	}
	sum := sha256.Sum256([]byte(id + "/" + profile))
	s.ID = hex.EncodeToString(sum[:16])
	return s, nil
}

// Differs is whether a phone that knows profile's shelf id up to after has
// something to hear of states: another shelf, a seq not reached, or a mark.
func (c *Catalog) Differs(profile, id string, after int64, states []State) (bool, error) {
	s, err := c.Shelf(profile)
	if err != nil || s.ID != id || s.Cursor <= after {
		return err == nil && (s.ID != id || s.Cursor < after), err
	}
	heard, err := c.heard(states)
	if err != nil || heard == "" {
		return false, err
	}
	var some bool
	err = c.db.QueryRow(`SELECT EXISTS (`+heard+`)`, profile, after, s.Cursor).Scan(&some)
	return some, err
}

// heard is the SQL of the marks of states, those known here: of a profile,
// from after a seq to one.
func (c *Catalog) heard(states []State) (string, error) {
	const of = ` WHERE profile = ?1 AND seq > ?2 AND seq <= ?3`
	var parts []string
	if asks(states, Favorite) {
		parts = append(parts, `SELECT hash, '', '`+string(Favorite)+`', iif(value, 'true', 'false'), seq AS seq FROM marks`+of)
	}
	// Not where nothing can be written: those catalogs may lack them.
	kept, err := hasTable(c.db, "edits")
	if err != nil {
		return "", err
	}
	if kept && asks(states, Edit) {
		parts = append(parts, `SELECT hash, '', '`+string(Edit)+`', COALESCE(value, 'null'), seq AS seq FROM edits`+of)
	}
	if kept, err = hasTable(c.db, "extra_marks"); err != nil {
		return "", err
	}
	var asked []string
	for _, s := range []State{Favorite, Edit, Date, Copy} {
		if asks(states, s) {
			asked = append(asked, `'`+string(s)+`'`)
		}
	}
	if kept && len(asked) > 0 {
		parts = append(parts, `SELECT hash, copy, state, COALESCE(value, 'null'), seq AS seq FROM extra_marks`+of+` AND state IN (`+strings.Join(asked, ", ")+`)`)
	}
	return strings.Join(parts, ` UNION ALL `), nil
}

// asks is whether a phone asks of state: one that names none is from before
// edits.
func asks(states []State, state State) bool {
	return slices.Contains(states, state) || len(states) == 0 && state == Favorite
}

// Edits are the edits of the photos that have one; those of only, nil being all.
func (c *Catalog) Edits(only []Key) (map[Key]string, error) {
	kept, err := hasTable(c.db, "edits") // not where nothing can be written
	if err != nil || !kept {
		return nil, err
	}
	query, args := `SELECT hash, profile, value FROM edits WHERE value IS NOT NULL`, []any(nil)
	if only != nil {
		list, _ := json.Marshal(only)
		query += ` AND (hash, profile) IN (SELECT value ->> 'hash', value ->> 'profile' FROM json_each(?))`
		args = append(args, string(list))
	}
	rows, err := c.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	edits := map[Key]string{}
	for rows.Next() {
		var k Key
		var value string
		if err := rows.Scan(&k.Hash, &k.Profile, &value); err != nil {
			return nil, err
		}
		edits[k] = value
	}
	return edits, rows.Err()
}

// digests are what the edits met are here: to name one, and read whether it is
// drawn here, takes longer than all else a list does with it.
// shortcut: never forgotten, some 300 bytes each; bounded if ever met as memory.
var digests sync.Map

// drawn is what an edit is here: the name of one this program draws, or
// newer, one made with tools it does not know.
type drawn struct {
	name  string
	newer bool
}

// EditDigest names the edit that value, its JSON, is, when it is one this
// program draws; "" is none, or one to be kept and not drawn. Two libraries'
// equal ones have one name.
func EditDigest(value string) string { return digestOf(value).name }

func digestOf(value string) drawn {
	if d, known := digests.Load(value); known {
		return d.(drawn)
	}
	var d drawn
	_, err := edit.Parse([]byte(value))
	if err == nil && value != "null" {
		sum := sha256.Sum256([]byte(value))
		d.name = hex.EncodeToString(sum[:12])
	}
	d.newer = errors.Is(err, edit.ErrNewer)
	// Its own: value may be a piece of all the edits.
	digests.Store(strings.Clone(value), d)
	return d
}

// fewEdits is up to how many photos' edits are looked for one by one.
const fewEdits = 500

// giveEdits gives photos, of a list, the edits they are shown with. What is
// read is the edits there are, as one row: a list without any
// pays for none.
func (c *Catalog) giveEdits(photos []Photo) error {
	names := map[Key]drawn{}
	if len(photos) <= fewEdits {
		keys := make([]Key, len(photos))
		for i, p := range photos {
			keys[i] = p.Key()
		}
		edits, err := c.Edits(keys)
		if err != nil {
			return err
		}
		for k, value := range edits {
			names[k] = digestOf(value)
		}
	} else {
		kept, err := hasTable(c.db, "edits") // not where nothing can be written
		if err != nil || !kept {
			return err
		}
		// No JSON has a 0 in it.
		rows, err := c.db.Query(`SELECT COALESCE(group_concat(profile || char(0) || hash || char(0) || value, char(0)), '') FROM edits NOT INDEXED WHERE value IS NOT NULL`)
		if err != nil {
			return err
		}
		defer rows.Close()
		var keys []Key
		var values []string
		for rows.Next() {
			k, all := Key{}, ""
			if err := rows.Scan(&all); err != nil {
				return err
			}
			for all != "" {
				var value string
				k.Profile, all, _ = strings.Cut(all, "\x00")
				k.Hash, all, _ = strings.Cut(all, "\x00")
				value, all, _ = strings.Cut(all, "\x00")
				keys, values = append(keys, k), append(values, value)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		// Read the first time, they are the slowest part: on every core.
		got := make([]drawn, len(values))
		var wg sync.WaitGroup
		for from := 0; from < len(values); from += 1000 {
			wg.Go(func() {
				for i := from; i < min(from+1000, len(values)); i++ {
					got[i] = digestOf(values[i])
				}
			})
		}
		wg.Wait()
		names = make(map[Key]drawn, len(keys))
		for i, k := range keys {
			names[k] = got[i]
		}
	}
	if len(names) == 0 {
		return nil
	}
	for i := range photos {
		if photos[i].Copy == "" {
			photos[i].show(names[photos[i].Key()])
		}
	}
	return nil
}

// show gives p the edit d it is shown with: a video has none.
func (p *Photo) show(d drawn) {
	if IsVideo(p.Name) {
		return
	}
	if d.name != "" {
		p.Edit, p.Turn = d.name, 0
	}
	p.Newer = d.newer
}

// MarkQuestion is what a phone says and asks: its own marks, then what
// changed after a seq of the shelf it knows.
type MarkQuestion struct {
	Shelf   string
	After   int64
	Install string
	States  []State // it speaks of no other
	Albums  []AlbumRecord
	Folders []FolderRecord
	Marks   []MarkAction
	// Phone is who asks: its folders are its own.
	Phone string `json:"-"`
}

// MarkAction is what a person did on the phone Ago ms before it was said; with
// no Ago, nobody knows when. N counts the install's actions.
type MarkAction struct {
	N     int64
	Hash  string
	Copy  string // "" the photo itself
	State State
	Value json.RawMessage // a state this program does not know has its own
	Ago   *int64
}

// MarkAnswer is what the library answers.
type MarkAnswer struct {
	Shelf
	// Other: the shelf asked of is another, or was another time's: nothing was applied.
	Other bool   `json:"other"`
	More  bool   `json:"more"`
	Said  []Mark `json:"said"`
	Marks []Mark `json:"marks"`
	// Unknown are the photos said that the library does not have.
	Unknown []string `json:"unknown"`
	// Refused count the edits and dates said that are none.
	Refused []int64 `json:"refused"`
	// BadAlbums are the albums of records refused, GoneAlbums those said that
	// are gone or were never made.
	BadAlbums  []string `json:"badAlbums"`
	GoneAlbums []string `json:"goneAlbums"`
	// BadFolders and GoneFolders are the same of a phone's folders.
	BadFolders  []string `json:"badFolders"`
	GoneFolders []string `json:"goneFolders"`
	// Dated are the photos whose date mark won: due, to be given in the
	// library's turn (GiveDueDates).
	Dated []Key `json:"-"`
}

// Mark is a photo's state in its library.
type Mark struct {
	Hash  string          `json:"hash"`
	Copy  string          `json:"copy,omitempty"`
	State State           `json:"state"`
	Value json.RawMessage `json:"value"`
}

// check is whether the question is one.
func (q MarkQuestion) check() error {
	said := len(q.Marks) + len(q.Albums) + len(q.Folders)
	if q.After < 0 || said > maxMarks || len(q.Install) > maxInstall || said > 0 && q.Install == "" {
		return ErrNotMarks
	}
	for _, r := range q.Albums {
		if r.N < 0 {
			return ErrNotMarks
		}
	}
	for _, r := range q.Folders {
		if r.N < 0 {
			return ErrNotMarks
		}
	}
	for _, m := range q.Marks {
		sum, err := hex.DecodeString(m.Hash)
		if err != nil || len(sum) != sha256.Size || m.Hash != strings.ToLower(m.Hash) || m.N < 0 || m.State == "" || len(m.Copy) > maxInstall ||
			(m.State == Favorite || m.State == Copy || IsMember(m.State) || IsCover(m.State) || IsFolderMember(m.State)) && string(m.Value) != "true" && string(m.Value) != "false" {
			return ErrNotMarks
		}
	}
	return nil
}

// Marks answers, for the library of profile, a question received at the
// computer's time then: each mark said applied by when it was made, then what
// changed. A plain question takes no lock to write.
func (c *Catalog) Marks(profile string, q MarkQuestion, then time.Time) (MarkAnswer, error) {
	a := MarkAnswer{Said: []Mark{}, Marks: []Mark{}, Unknown: []string{}, Refused: []int64{}, BadAlbums: []string{}, GoneAlbums: []string{}, BadFolders: []string{}, GoneFolders: []string{}}
	if err := q.check(); err != nil {
		return a, err
	}
	var err error
	if a.Shelf, err = c.Shelf(profile); err != nil {
		return a, err
	}
	a.Other = q.Shelf != a.ID && (q.Shelf != "" || len(q.Marks)+len(q.Albums)+len(q.Folders) > 0) || q.After > a.Cursor
	if a.Other {
		a.Cursor = 0
		return a, nil
	}
	var known []MarkAction
	for _, m := range q.Marks {
		if !asks(q.States, m.State) && !IsMember(m.State) && !IsCover(m.State) && !IsFolderMember(m.State) {
			continue
		}
		switch m.State {
		case Edit:
			if _, err := edit.Parse(m.Value); err != nil && !errors.Is(err, edit.ErrNewer) {
				a.Refused = append(a.Refused, m.N)
				continue
			}
			if edit.Removes(m.Value) {
				m.Value = json.RawMessage("null")
			}
		case Date:
			// A copy has its photo's date.
			if m.Copy != "" {
				continue
			}
			if !isDate(m.Value) {
				a.Refused = append(a.Refused, m.N)
				continue
			}
		case Copy:
			if m.Copy == "" {
				continue
			}
		case Favorite:
		default:
			// A folder's photo is the asking phone's; a copy is in none.
			if id, folder := strings.CutPrefix(string(m.State), folderState); folder {
				switch {
				case q.Phone == "" || m.Copy != "":
					continue
				case !isFolderID(id):
					a.badFolder(id)
					continue
				}
				m.State = folderMember(q.Phone, id)
				break
			}
			// A copy is in no album, nor its cover.
			if !IsMember(m.State) && !IsCover(m.State) || m.Copy != "" {
				continue
			}
		}
		known = append(known, m)
	}
	if len(known) > 0 || len(q.Albums) > 0 || len(q.Folders) > 0 {
		// A Live Photo's video takes its still's date: a phone knows only the still.
		var dated []Key
		for _, m := range known {
			if m.State == Date {
				dated = append(dated, Key{m.Hash, profile})
			}
		}
		videos, err := c.videosOf(dated)
		if err != nil {
			return a, err
		}
		if err := c.inTx(func(tx *sql.Tx) error {
			return a.apply(c, tx, profile, q.Install, q.Albums, known, then, videos, q.Phone, q.Folders)
		}); unwritable(err) {
			return a, ErrNoMarks
		} else if err != nil {
			// No table for them: it could not be given one.
			for _, table := range []string{"edits", "extra_marks", "albums", "phone_folders"} {
				if kept, has := hasTable(c.db, table); has == nil && !kept {
					err = ErrNoMarks
				}
			}
			return a, err
		}
		// Those just applied are heard too.
		if a.Shelf, err = c.Shelf(profile); err != nil {
			return a, err
		}
	}
	heard, err := c.heard(q.States)
	if err != nil || heard == "" {
		return a, err
	}
	// Up to the last seq read above: one that comes meanwhile is the next
	// answer's.
	rows, err := c.db.Query(heard+` ORDER BY seq LIMIT ?4`, profile, q.After, a.Cursor, maxMarks+1)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	last, size := q.After, 0
	for rows.Next() {
		var m Mark
		var seq int64
		if err := rows.Scan(&m.Hash, &m.Copy, &m.State, (*[]byte)(&m.Value), &seq); err != nil {
			return a, err
		}
		size += markBytes + len(m.Hash) + len(m.Copy) + len(m.State) + len(m.Value)
		if len(a.Marks) == maxMarks || size > maxPage && len(a.Marks) > 0 {
			a.More, a.Cursor = true, last
			break
		}
		last = seq
		a.Marks = append(a.Marks, m)
	}
	return a, rows.Err()
}

// apply applies the records of albums an install says, and of phone's
// folders, then its marks, those without a time first, and says what the
// library then holds of each photo; a date given to a still is its video's
// too, of videos. A photo is put in, or taken out of, only an album or a
// folder there is.
func (a *MarkAnswer) apply(c *Catalog, tx *sql.Tx, profile, install string, records []AlbumRecord, marks []MarkAction, then time.Time, videos map[Key]string, phone string, folders []FolderRecord) error {
	var shelf shelfAlbums
	var members []string
	for _, m := range marks {
		if id, of := albumOfMark(m.State); of {
			members = append(members, id)
		}
	}
	if len(records)+len(members) > 0 {
		var albums map[string]string
		var err error
		if shelf, albums, err = a.applyAlbums(c, tx, profile, install, records, members, then); err != nil {
			return err
		}
		marks = slices.DeleteFunc(slices.Clone(marks), func(m MarkAction) bool {
			id, of := albumOfMark(m.State)
			if _, there := albums[id]; of && !there {
				a.goneAlbum(id)
				return true
			}
			return false
		})
	}
	if phone != "" && (len(folders) > 0 || slices.ContainsFunc(marks, func(m MarkAction) bool { return IsFolderMember(m.State) })) {
		if err := c.moveBackups(tx); err != nil {
			return err
		}
		known, err := a.applyFolders(tx, profile, phone, install, folders, then)
		if err != nil {
			return err
		}
		scope := folderState + phone + "/"
		marks = slices.DeleteFunc(slices.Clone(marks), func(m MarkAction) bool {
			id, folder := strings.CutPrefix(string(m.State), scope)
			if folder && !known[id] {
				a.goneFolder(id)
			}
			return folder && !known[id]
		})
	}
	in := map[markerOf]marker{}
	for _, m := range marks {
		of := markerOf{m.State, extra(m.State, m.Copy)}
		if _, ok := in[of]; ok {
			continue
		}
		var err error
		if in[of], err = markIn(tx, m.State, of.extra); err != nil {
			return err
		}
		if IsMember(m.State) {
			by := in[of]
			by.imported = shelf.imported
			in[of] = by
		}
	}
	for _, timed := range []bool{false, true} {
		for _, m := range marks {
			if (m.Ago != nil) != timed {
				continue
			}
			k, by := Key{m.Hash, profile}, in[markerOf{m.State, extra(m.State, m.Copy)}]
			was, err := by.of(k, m.Copy)
			if err != nil {
				return err
			}
			if !was.in {
				continue
			}
			is := mark{value: string(m.Value), install: install, n: m.N}
			if timed {
				// Never 0, which is no time, and never later than now.
				is.at = max(1, then.UnixMilli()-max(0, *m.Ago))
			}
			given, err := by.give(k, m.Copy, was, is)
			if err != nil {
				return err
			}
			if given && m.State == Date {
				if err := due(tx, k); err != nil {
					return err
				}
				a.Dated = append(a.Dated, k)
				if video, ok := videos[k]; ok && m.Copy == "" {
					v := Key{video, profile}
					was, err := by.of(v, "")
					if err != nil {
						return err
					}
					if given, err := by.give(v, "", was, is); err != nil {
						return err
					} else if given {
						if err := due(tx, v); err != nil {
							return err
						}
						a.Dated = append(a.Dated, v)
					}
				}
			}
		}
	}
	answered, unknown := map[[3]string]bool{}, map[string]bool{}
	for _, m := range marks {
		if one := [3]string{m.Hash, m.Copy, string(m.State)}; unknown[m.Hash] || answered[one] {
			continue
		} else {
			answered[one] = true
		}
		is, err := in[markerOf{m.State, extra(m.State, m.Copy)}].of(Key{m.Hash, profile}, m.Copy)
		if err != nil {
			return err
		}
		if is.in {
			a.Said = append(a.Said, Mark{m.Hash, m.Copy, spoken(m.State), json.RawMessage(is.value)})
		} else {
			unknown[m.Hash] = true
			a.Unknown = append(a.Unknown, m.Hash)
		}
	}
	return nil
}

// isDate is whether value is a date as a phone says it, or null.
func isDate(value json.RawMessage) bool {
	if string(value) == "null" {
		return true
	}
	_, err := dateOf(string(value))
	return err == nil
}

// mark is a mark as the catalog keeps it, of the photo id, which is in its
// library or kept out of it.
type mark struct {
	id      int64
	in      bool
	value   string // its JSON
	at      int64
	install string
	n       int64
}

// over is is, a record of an album or a folder (at 0 for one with no time),
// as it is written over was, and whether it is, by rules 2 and 4: said
// before by its install, or later than it, it is not; with no time it only
// makes one not known. One with no time, or the window's, keeps was's
// install and counter, as its marks do (give).
func (is mark) over(was mark, known bool) (mark, bool) {
	applies := !(is.install != "" && is.install == was.install && is.n <= was.n) &&
		!(is.at == 0 && known) &&
		!(is.at != 0 && is.at < was.at && was.at <= time.Now().UnixMilli())
	if is.at == 0 || is.install == "" {
		is.install, is.n = was.install, was.n
	}
	return is, applies
}

// on is whether there is a heart, an edit, a date, a copy.
func (m mark) on() bool { return m.value != "false" && m.value != "null" }

// markerOf names a marker: a state, in extra_marks or not.
type markerOf struct {
	state State
	extra bool
}

// marker reads and sets the marks of one state in one write, each of its
// queries prepared once for the hundreds a phone says. One of extra_marks
// names a copy as well.
type marker struct {
	find, begin, set, sign *sql.Stmt
	// An edit's: the last version, and a new one.
	last, keep *sql.Stmt
	// An album's: the albums an import filed each photo in.
	imported map[Key][]string
	markerOf
}

func markIn(tx *sql.Tx, state State, extra bool) (marker, error) {
	m := marker{markerOf: markerOf{state, extra}}
	of := `m.profile = p.profile AND m.hash = p.hash`
	table, value := `marks`, `iif(p.`+string(state)+`, 'true', 'false')`
	begin, set := `marks (profile, hash, state, value, at, seq) VALUES (?, ?, '`+string(state)+`', 0, 0, 0)`, setting(state)
	where := `profile = ? AND hash = ?`
	switch {
	case extra:
		of += ` AND m.copy = ?3 AND m.state = '` + string(state) + `'`
		table, value = `extra_marks`, `COALESCE(m.value, '`+noMark(state)+`')`
		if IsMember(state) {
			// Said, or else as an import filed it: shelfAlbums.of, for one row.
			value = `COALESCE(m.value, ?4)`
		}
		begin = `extra_marks (profile, hash, copy, state, at, seq) VALUES (?, ?, ?, '` + string(state) + `', 0, 0)`
		where += ` AND copy = ? AND state = '` + string(state) + `'`
		set = `UPDATE extra_marks SET value = ? WHERE ` + where
	case state == Edit:
		table, value = `edits`, `COALESCE(m.value, 'null')`
		begin, set = `edits (profile, hash, at, seq) VALUES (?, ?, 0, 0)`,
			`UPDATE edits SET value = ? WHERE (profile, hash) = (SELECT profile, hash FROM library_photos WHERE id = ?)`
	}
	queries := map[**sql.Stmt]string{
		&m.find: `SELECT p.id, p.out = 0, ` + value + `, COALESCE(m.at, 0), COALESCE(m.install, ''), COALESCE(m.n, 0)
			FROM library_photos p LEFT JOIN ` + table + ` m ON ` + of + `
			WHERE p.hash = ?1 AND p.profile = ?2`,
		&m.begin: `INSERT OR IGNORE INTO ` + begin,
		&m.set:   set,
		&m.sign:  `UPDATE ` + table + ` SET at = ?, install = ?, n = ? WHERE ` + where,
	}
	if state == Edit {
		queries[&m.last] = `SELECT value FROM edit_versions WHERE profile = ? AND hash = ? AND copy = ? ORDER BY at DESC, rowid DESC LIMIT 1`
		queries[&m.keep] = `INSERT INTO edit_versions (profile, hash, copy, at, value) VALUES (?, ?, ?, ?, ?)`
	}
	var err error
	for into, query := range queries {
		if *into, err = tx.Prepare(query); err != nil {
			return m, err
		}
	}
	return m, nil
}

// keyOf is what names the row of k's mark on copy: its copy only in extra_marks.
func (m marker) keyOf(k Key, copy string) []any {
	if m.extra {
		return []any{k.Profile, k.Hash, copy}
	}
	return []any{k.Profile, k.Hash}
}

// of is the mark of the photo k, or of its copy; with none, or no photo, no
// time and no value.
func (m marker) of(k Key, copy string) (mark, error) {
	var is mark
	args := []any{k.Hash, k.Profile}
	if m.extra {
		args = append(args, copy)
	}
	if id, member := strings.CutPrefix(string(m.state), memberState); member {
		args = append(args, fmt.Sprint(slices.Contains(m.imported[k], id)))
	}
	err := m.find.QueryRow(args...).Scan(&is.id, &is.in, &is.value, &is.at, &is.install, &is.n)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return is, err
}

// give makes the photo k, or its copy, marked was, marked is, when is is the
// last of the two: by its time, the same time being the new one's; one with no
// time only adds, to what has none. One of the same install that is no newer
// was applied already. given is whether it did.
func (m marker) give(k Key, copy string, was, is mark) (given bool, err error) {
	if is.install != "" && is.install == was.install && is.n <= was.n {
		return false, nil
	}
	if is.at == 0 && (!is.on() || was.on() || was.at != 0) {
		return false, nil
	}
	// The clock was ahead as a later one was set: it is not believed. Now, not
	// when the question came: one set here meanwhile is.
	if is.at != 0 && is.at < was.at && was.at <= time.Now().UnixMilli() {
		return false, nil
	}
	// One with no time is counted nowhere: said before a timed one, it must
	// not keep that out.
	if is.install == "" || is.at == 0 {
		is.install, is.n = was.install, was.n
	}
	key := m.keyOf(k, copy)
	// An off where there was no mark is one too.
	if _, err := m.begin.Exec(key...); err != nil {
		return false, err
	}
	switch {
	case m.extra:
		_, err = m.set.Exec(append([]any{sql.NullString{String: is.value, Valid: is.value != "null"}}, key...)...)
	case m.state == Edit:
		_, err = m.set.Exec(sql.NullString{String: is.value, Valid: is.on()}, was.id)
	default:
		_, err = m.set.Exec(is.on(), was.id)
	}
	if err != nil {
		return false, err
	}
	if _, err = m.sign.Exec(append([]any{is.at, is.install, is.n}, key...)...); err != nil {
		return false, err
	}
	if m.state == Edit {
		err = m.version(k, copy, is)
	}
	return err == nil, err
}

// versionOf is the edit value, given at at, when it is a version: one this
// program draws, not none, with a time.
func versionOf(value string, at int64) (edit.Edit, bool) {
	e, err := edit.Parse([]byte(value))
	return e, err == nil && !e.None() && at != 0
}

// version keeps the edit given as a version of the photo k, or of its copy,
// unless it draws as the last one did: none, a newer program's, or one heard
// with no time are not versions.
func (m marker) version(k Key, copy string, is mark) error {
	e, ok := versionOf(is.value, is.at)
	if !ok {
		return nil
	}
	var last string
	switch err := m.last.QueryRow(k.Profile, k.Hash, copy).Scan(&last); {
	case err == nil:
		if was, err := edit.Parse([]byte(last)); err == nil && was == e {
			return nil
		}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	_, err := m.keep.Exec(k.Profile, k.Hash, copy, is.at, is.value)
	return err
}

// setting is the SQL that sets state on a photo, or clears it, by its id; a
// mark is noted with it.
func setting(state State) string {
	return `UPDATE library_photos SET ` + string(state) + ` = ? WHERE id = ?`
}

// due says k's date mark is still to be given to it.
func due(tx *sql.Tx, k Key) error {
	_, err := tx.Exec(`UPDATE extra_marks SET due = 1 WHERE profile = ? AND hash = ? AND copy = '' AND state = '`+string(Date)+`'`, k.Profile, k.Hash)
	return err
}

// carryExtra gives the photo into what k has in extra_marks, each mark when it
// is the later: a photo filed into a library that has it already.
func carryExtra(tx *sql.Tx, k, into Key) error {
	type one struct {
		copy  string
		state State
	}
	var all []one
	rows, err := tx.Query(`SELECT copy, state FROM extra_marks WHERE profile = ? AND hash = ?`, k.Profile, k.Hash)
	if err != nil {
		return err
	}
	for rows.Next() {
		var o one
		if err := rows.Scan(&o.copy, &o.state); err != nil {
			rows.Close()
			return err
		}
		all = append(all, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, o := range all {
		marks, err := markIn(tx, o.state, true)
		if err != nil {
			return err
		}
		its, err := marks.of(k, o.copy)
		if err != nil {
			return err
		}
		was, err := marks.of(into, o.copy)
		if err != nil {
			return err
		}
		given, err := marks.give(into, o.copy, was, its)
		if err == nil && given && o.state == Date && o.copy == "" {
			err = due(tx, into)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
