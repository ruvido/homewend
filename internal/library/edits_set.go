// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/ruvido/homewend/internal/edit"
)

// Shown is how a photo is shown after its edit changed: the quarter turns the
// computer gave it, drawn while it has no edit, and its edit's digest.
type Shown struct {
	Turn int    `json:"turn"`
	Edit string `json:"edit,omitempty"`
}

// EditOf is the edit of a photo, or of its copy, as its JSON, "null" for
// none, and the quarter turns the computer gave the photo, drawn while it has
// none; fs.ErrNotExist for a photo the catalog lacks.
func (c *Catalog) EditOf(k Key, copy string) (value string, turn int, err error) {
	err = c.inTx(func(tx *sql.Tx) error {
		row, err := newEditor(tx).change(CopyKey{k, copy}, 0, nil)
		if err == nil && !row.found {
			err = fs.ErrNotExist
		}
		value, turn = row.before, row.turn
		return err
	})
	return value, turn, err
}

// Version is an edit a photo or a copy had, and since when, in Unix ms.
type Version struct {
	At    int64           `json:"at"`
	Value json.RawMessage `json:"value"`
}

// Versions are the versions of a photo, or of its copy, oldest first.
func (c *Catalog) Versions(k Key, copy string) ([]Version, error) {
	rows, err := c.db.Query(`SELECT at, value FROM edit_versions WHERE profile = ? AND hash = ? AND copy = ? ORDER BY at, rowid`, k.Profile, k.Hash, copy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Version{}
	for rows.Next() {
		var v Version
		var value string
		if err := rows.Scan(&v.At, &value); err != nil {
			return nil, err
		}
		v.Value = json.RawMessage(value)
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetEdits gives photos, or their copies, the edits made in the window, each
// value its JSON or null, and says how each is shown now; a phone hears of
// them. One this program does not draw is refused, and none is given.
func (c *Catalog) SetEdits(photos []CopyKey, values []string) ([]Shown, error) {
	if len(values) != len(photos) {
		return nil, errors.New("an edit for each photo is needed")
	}
	for i, v := range values {
		if _, err := edit.Parse([]byte(v)); err != nil {
			return nil, fmt.Errorf("the edit of %s: %w", photos[i].Hash, err)
		}
	}
	shown := make([]Shown, len(photos))
	err := c.inTx(func(tx *sql.Tx) error {
		ed, now := newEditor(tx), time.Now().UnixMilli()
		for i, p := range photos {
			row, err := ed.change(p, now, func(string, int) (string, bool) { return values[i], true })
			if err != nil {
				return err
			}
			shown[i] = row.shown
		}
		return nil
	})
	return shown, err
}

// Adjust gives photos, or their copies, the tools and curves of a preset,
// each keeping its crop; a photo the computer turned keeps its turn in its
// edit. It says how each is shown now, and, to put back with SetEdits, those
// it changed and what their edits were. A video, or an edit this program
// cannot read, is left as it was.
func (c *Catalog) Adjust(photos []CopyKey, preset edit.Preset) (shown []Shown, changed []CopyKey, before []string, err error) {
	shown = make([]Shown, len(photos))
	err = c.inTx(func(tx *sql.Tx) error {
		ed, now := newEditor(tx), time.Now().UnixMilli()
		for i, p := range photos {
			row, err := ed.change(p, now, func(was string, turn int) (string, bool) {
				if was == "null" && turn != 0 {
					if edit.Removes(presetAlone(preset)) {
						return was, false // nothing to give: the turn is drawn as it is
					}
					var err error
					if was, err = turned(was, turn, 0); err != nil {
						return "", false
					}
				}
				out, err := edit.Adjusted([]byte(was), preset)
				return string(out), err == nil
			})
			if err != nil {
				return err
			}
			shown[i] = row.shown
			if row.given {
				changed, before = append(changed, p), append(before, row.before)
			}
		}
		return nil
	})
	return shown, changed, before, err
}

// editor reads and gives the edits of photos and copies in one write, its
// two markers prepared once.
type editor struct {
	tx      *sql.Tx
	markers map[bool]*marker
}

func newEditor(tx *sql.Tx) *editor { return &editor{tx: tx, markers: map[bool]*marker{}} }

// editRow is a photo's edit changed, or not.
type editRow struct {
	found, video, given bool
	before              string // its edit as it was, "null" for none
	turn                int    // the computer's turn
	shown               Shown
}

// change gives the photo p, or its copy, the edit `to` makes of the one it has
// and its turn, when ok; with no to, it only reads. A video is left as it is.
// An edit that changes nothing is none, as edit.md asks writers to say.
func (e *editor) change(p CopyKey, now int64, to func(was string, turn int) (value string, ok bool)) (row editRow, err error) {
	var name string
	err = e.tx.QueryRow(`SELECT name, turn FROM library_photos WHERE hash = ? AND profile = ?`, p.Hash, p.Profile).Scan(&name, &row.turn)
	if errors.Is(err, sql.ErrNoRows) {
		return editRow{before: "null"}, nil
	} else if err != nil {
		return row, err
	}
	row.found, row.video = true, IsVideo(name)
	m := e.markers[p.Copy != ""]
	if m == nil {
		made, err := markIn(e.tx, Edit, p.Copy != "")
		if err != nil {
			return row, err
		}
		m = &made
		e.markers[p.Copy != ""] = m
	}
	was, err := m.of(p.Key, p.Copy)
	if err != nil {
		return row, err
	}
	row.before = was.value
	value := was.value
	if to != nil && !row.video {
		if v, ok := to(was.value, row.turn); ok {
			if edit.Removes([]byte(v)) {
				v = "null"
			}
			if row.given, err = m.give(p.Key, p.Copy, was, mark{value: v, at: now}); err != nil {
				return row, err
			}
			if row.given {
				value = v
			}
		}
	}
	// A photo's own turn is drawn only while it has no edit drawn here: one
	// by a newer program is kept, and the photo shown as it came, turned.
	if digest := EditDigest(value); digest != "" {
		row.shown = Shown{Edit: digest}
	} else {
		row.shown = Shown{Turn: row.turn}
	}
	return row, nil
}

// presetAlone is the preset as an edit of its own; nil when it is not one.
func presetAlone(preset edit.Preset) []byte {
	out, _ := edit.Adjusted(nil, preset)
	return out
}

// versionsSchema keeps the versions of each photo and copy: every edit it was
// given, here or by a phone, with its time, oldest first. They are this
// computer's own history and never said to a phone (edit.md, "Syncing"). The
// edits there are become the first (firstVersions).
const versionsSchema = `
CREATE TABLE edit_versions (
  profile TEXT NOT NULL,
  hash    TEXT NOT NULL,
  copy    TEXT NOT NULL,
  at      INTEGER NOT NULL,
  value   TEXT NOT NULL
);
CREATE INDEX edit_versions_of ON edit_versions(profile, hash, copy, at);
CREATE TRIGGER edit_versions_refiled AFTER UPDATE OF profile ON library_photos BEGIN
  UPDATE edit_versions SET profile = NEW.profile WHERE profile = OLD.profile AND hash = NEW.hash;
END;
CREATE TRIGGER edit_versions_forgotten AFTER DELETE ON library_photos BEGIN
  DELETE FROM edit_versions WHERE profile = OLD.profile AND hash = OLD.hash;
END;
`

// firstVersions makes the edits there are the first versions, by the rule of
// those given later.
func firstVersions(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT profile, hash, '', at, value FROM edits WHERE value IS NOT NULL
		UNION ALL SELECT profile, hash, copy, at, value FROM extra_marks WHERE state = '` + string(Edit) + `' AND value IS NOT NULL`)
	if err != nil {
		return err
	}
	type row struct {
		profile, hash, copy, value string
		at                         int64
	}
	var keep []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.profile, &r.hash, &r.copy, &r.at, &r.value); err != nil {
			rows.Close()
			return err
		}
		if _, ok := versionOf(r.value, r.at); ok {
			keep = append(keep, r)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, r := range keep {
		if _, err := tx.Exec(`INSERT INTO edit_versions (profile, hash, copy, at, value) VALUES (?, ?, ?, ?, ?)`, r.profile, r.hash, r.copy, r.at, r.value); err != nil {
			return err
		}
	}
	return nil
}
