// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ruvido/homewend/internal/edit"
)

// What apps say of a photo is joined, whatever comes first: the same file may
// be in two of their libraries, or twice in one, a heart on the one and an
// edit on the other. Each version of an app speaks once (marks_given), again
// only when it says something else (apertureMarks.saying), and
// what the person changed since stays. A heart of any is a heart; an edit
// beats none; of two that differ the photo has one and a copy of it the other
// (joinLook).

// givenSchema keeps which app versions gave their marks to a photo, by the
// version's id.
const givenSchema = `
CREATE TABLE marks_given (
  photo   INTEGER NOT NULL REFERENCES library_photos(id),
  version TEXT NOT NULL,
  PRIMARY KEY (photo, version)
) WITHOUT ROWID;
CREATE TRIGGER marks_given_forgotten AFTER DELETE ON library_photos BEGIN
  DELETE FROM marks_given WHERE photo = OLD.id;
END;
`

// saidSchema keeps what each of those versions said: the edit and the turn,
// to tell what an app gave from what the person made, and its adjustments
// (adjustedOf), when the photo or a picture beside it shows them. And the
// other names a photo's very content came under: an app that knew it by one
// of them knew this photo.
const saidSchema = `
CREATE TABLE marks_said (
  photo    INTEGER NOT NULL REFERENCES library_photos(id),
  version  TEXT NOT NULL,
  edit     TEXT NOT NULL,    -- its JSON, '' none
  turn     INTEGER NOT NULL, -- quarters anticlockwise
  adjusted TEXT NOT NULL,
  PRIMARY KEY (photo, version)
) WITHOUT ROWID;
CREATE TABLE other_names (
  photo INTEGER NOT NULL REFERENCES library_photos(id),
  name  TEXT NOT NULL,
  PRIMARY KEY (photo, name)
) WITHOUT ROWID;
CREATE TRIGGER said_forgotten AFTER DELETE ON library_photos BEGIN
  DELETE FROM marks_said WHERE photo = OLD.id;
  DELETE FROM other_names WHERE photo = OLD.id;
END;
`

// versionSays is what a version gave a photo.
type versionSays struct {
	version  string
	look     AppMarks // its turn and edit alone
	adjusted string
}

// adjustedOf tells an app's adjustments from others: "" for those that change
// nothing.
func adjustedOf(list []Adjustment) string {
	if apertureLook(list, 0, 0) == nil {
		return ""
	}
	data, err := json.Marshal(slices.DeleteFunc(slices.Clone(list), func(a Adjustment) bool { return !a.On }))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))[:16]
}

// looks is the turn and the edit of m alone, an edit that changes nothing none.
func (m AppMarks) looks() AppMarks {
	if m.Edit != "" && edit.Removes([]byte(m.Edit)) {
		m.Edit = ""
	}
	return AppMarks{Turn: m.Turn, Edit: m.Edit}
}

// givenTo are the versions that gave their marks to each photo of profile, by
// its hash.
func (c *Catalog) givenTo(profile string) (map[string][]versionSays, error) {
	out := map[string][]versionSays{}
	for _, table := range []string{"marks_given", "marks_said"} {
		if kept, err := hasTable(c.db, table); err != nil || !kept {
			return out, err
		}
	}
	rows, err := c.db.Query(`SELECT l.hash, g.version, coalesce(s.edit, ''), coalesce(s.turn, 0), coalesce(s.adjusted, '')
		FROM marks_given g JOIN library_photos l ON l.id = g.photo
		LEFT JOIN marks_said s ON (s.photo, s.version) = (g.photo, g.version) WHERE l.profile = ? ORDER BY g.version`, profile)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var hash string
		var g versionSays
		if err := rows.Scan(&hash, &g.version, &g.look.Edit, &g.look.Turn, &g.adjusted); err != nil {
			return out, err
		}
		out[hash] = append(out[hash], g)
	}
	return out, rows.Err()
}

// givenBy is what item's version gives the photo it is of.
func (item Item) givenBy() versionSays {
	return versionSays{item.version, item.Marks.looks(), item.adjusted}
}

// keepGiven keeps that g's marks reached the photo k.
func (c *Catalog) keepGiven(k Key, g versionSays) error {
	if g.version == "" {
		return nil
	}
	return c.inTx(func(tx *sql.Tx) error {
		const of = ` FROM library_photos WHERE hash = ? AND profile = ?`
		if _, err := tx.Exec(`INSERT OR IGNORE INTO marks_said (photo, version, edit, turn, adjusted) SELECT id, ?, ?, ?, ?`+of,
			g.version, g.look.Edit, g.look.Turn, g.adjusted, k.Hash, k.Profile); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT OR IGNORE INTO marks_given (photo, version) SELECT id, ?`+of, g.version, k.Hash, k.Profile)
		return err
	})
}

// keepName keeps that the photo k came under name too, when its own is another.
func (c *Catalog) keepName(k Key, name string) error {
	_, err := c.db.Exec(`INSERT OR IGNORE INTO other_names (photo, name)
		SELECT id, ?1 FROM library_photos WHERE hash = ?2 AND profile = ?3 AND lower(name) <> ?1`, strings.ToLower(name), k.Hash, k.Profile)
	return err
}

// lookOf is how the photo k is shown: its edit, or its turn with none.
func (c *Catalog) lookOf(k Key) (AppMarks, error) {
	value, turn, err := c.EditOf(k, "")
	if value != "null" {
		return AppMarks{Edit: value}, err
	}
	return AppMarks{Turn: turn}, err
}

// joinLook is what the turn or edit look, of an app's version, does to the photo
// k that is shown as now, by has gave their marks already: set, the photo is
// shown so; copied, the edit a copy of it is to have, "" none.
//
// The photo's own edit is the first version's, by its id, so that the order
// they come in is not seen; an edit goes before a turn alone. What the person
// made is no version's, and stays the photo's own. One given before by any
// version, and since taken away, does not come back.
func joinLook(version string, look, now AppMarks, has []versionSays) (set bool, copied string) {
	if look == (AppMarks{}) {
		return false, ""
	}
	said, by := false, (*versionSays)(nil)
	for _, g := range has {
		if g.look == look || look.Edit != "" && g.look.Edit == look.Edit {
			return false, ""
		}
		if g.look != (AppMarks{}) {
			said = true
			if by == nil && (g.look == now || now.Edit != "" && g.look.Edit == now.Edit) {
				by = &g
			}
		}
	}
	switch {
	case look == now || look.Edit != "" && look.Edit == now.Edit:
		return false, ""
	case now == (AppMarks{}) && !said:
		return true, ""
	case look.Edit == "":
		return by != nil && by.look.Edit == "" && version < by.version, ""
	case by != nil && by.look.Edit == "":
		return true, ""
	case by != nil && version < by.version:
		return true, now.Edit
	}
	return false, look.Edit
}

// show has the photo k shown as look, now as now, and a copy of it with the
// edit copied, unless one has it.
func (c *Catalog) show(k Key, set bool, look, now AppMarks, copied string) error {
	if copied != "" {
		has, err := c.CopyEdits(k)
		if err != nil {
			return err
		}
		if !slices.Contains(has, copied) {
			made, err := c.MakeCopies([]CopyKey{{Key: k}})
			if err != nil {
				return err
			}
			if _, err := c.SetEdits(made, slices.Repeat([]string{copied}, len(made))); err != nil {
				return err
			}
		}
	}
	switch {
	case !set:
		return nil
	case look.Edit != "":
		_, err := c.SetEdits([]CopyKey{{Key: k}}, []string{look.Edit})
		return err
	}
	_, _, err := c.Turn(k, "", (look.Turn-now.Turn+4)%4)
	return err
}

// yields is whether the date an app kept, app, is better than its: a camera's
// or a person's stands, and one the person left with none.
func (its Capture) yields(app Capture) bool {
	return app.Source == FromApp && its.Source != FromApp && its.Source != LeftUndated && !its.Source.certain()
}

// joining is what item, a photo k already in the library, gives it of what an
// app says: the marks it has not, and how it comes to be shown.
type joining struct {
	marks     AppMarks // the heart and archived alone
	look, now AppMarks
	set       bool
	copied    string
}

// any is j's marks as a look counts them.
func (j joining) any() AppMarks {
	if j.set || j.copied != "" {
		j.marks.Turn, j.marks.Edit = j.look.Turn, j.look.Edit
	}
	return j.marks
}

func (c *Catalog) gives(k Key, item Item, has []versionSays) (j joining, err error) {
	if item.version == "" || slices.ContainsFunc(has, func(g versionSays) bool { return g.version == item.version }) {
		return j, nil
	}
	if j.marks, err = c.newMarks(k, AppMarks{Favorite: item.Marks.Favorite, Archived: item.Marks.Archived}); err != nil {
		return j, err
	}
	if j.look = item.Marks.looks(); j.look == (AppMarks{}) {
		return j, nil
	}
	// An id alone is of a program that did not keep what was given.
	id, _, _ := strings.Cut(item.version, "#")
	if slices.ContainsFunc(has, func(g versionSays) bool { return g.version == id }) {
		return j, nil
	}
	if len(has) == 0 {
		// One that came with its app's words before the versions were kept:
		// the person may have taken its turn away since.
		if d, err := c.DescribedOf(k); err != nil || !d.Empty() {
			return j, err
		}
	}
	if j.now, err = c.lookOf(k); err != nil {
		return j, err
	}
	j.set, j.copied = joinLook(item.version, j.look, j.now, has)
	return j, nil
}

// giveKnown gives the photo k, in the library at root, what its source says
// of it: the marks of an app's version, once (gives), the albums, what the
// app knew of it, and the date it kept to one whose camera wrote none.
func (c *Catalog) giveKnown(k Key, item Item, root string, givenTo map[string][]versionSays, opt Options) error {
	if h, err := Holds(c, root, k); err != nil || !h.Known || h.Out() {
		return err
	}
	j, err := c.gives(k, item, givenTo[k.Hash])
	if err != nil {
		return err
	}
	if err := c.setMarks(k, j.marks); err != nil {
		return err
	}
	if err := c.show(k, j.set, j.look, j.now, j.copied); err != nil {
		return err
	}
	if err := fileKnownInAlbums(k, item.Albums, root, c, opt); err != nil {
		return err
	}
	if err := c.noteDescribed(k, item.described); err != nil {
		return err
	}
	if item.version == "" {
		return nil
	}
	if slices.ContainsFunc(givenTo[k.Hash], func(g versionSays) bool { return g.version == item.version }) {
		return nil
	}
	p, err := c.Photo(k)
	if err != nil {
		return err
	}
	if app := item.Capture; p.capture().yields(app) {
		app.When, app.clock = app.Local(opt.location()), true
		if err := recall(root, c, p, "", app, opt); err != nil {
			return err
		}
	}
	givenTo[k.Hash] = append(givenTo[k.Hash], item.givenBy())
	return c.keepGiven(k, item.givenBy())
}

// carryEdit gives the original into, at path, the turn or edit a person gave
// its preview p: the app's turn and crop are drawn in the preview's picture,
// so the edit is moved onto them. One the person gave the original stays, and
// a copy of it has the preview's. ok, asked with no original to give it to
// (into zero): whether the edit can be moved; a newer program's cannot.
func (c *Catalog) carryEdit(into Key, path string, p libraryPreview, has []versionSays) (ok bool, err error) {
	value, turn, err := c.EditOf(p.Key, "")
	if err != nil || value == "null" && turn == 0 {
		return true, err
	}
	app := p.of.showOn(Item{Path: path}).Marks.looks()
	look := AppMarks{Turn: (app.Turn + turn) % 4}
	switch {
	case value != "null":
		drawn := edit.Whole
		l, quarters, _ := p.of.marks().drawnOn(path)
		if l != nil {
			drawn = *l
		}
		if look.Edit, err = edit.Onto(value, drawn, quarters); err != nil {
			return false, nil
		}
	case app.Edit != "":
		if look.Edit, err = turned(app.Edit, 0, turn); err != nil {
			return false, nil
		}
	}
	if into == (Key{}) {
		return true, nil
	}
	now, err := c.lookOf(into)
	if err != nil || now == look || look.Edit != "" && now.Edit == look.Edit {
		return true, err
	}
	// As it came, or as an app has it: the person's goes before both.
	if now == (AppMarks{}) || slices.ContainsFunc(has, func(g versionSays) bool { return g.look == now || now.Edit != "" && g.look.Edit == now.Edit }) {
		return true, c.show(into, true, look, now, "")
	}
	if look.Edit == "" {
		if look.Edit, err = turned("null", look.Turn, 0); err != nil {
			return false, nil
		}
	}
	return true, c.show(into, false, look, now, look.Edit)
}
