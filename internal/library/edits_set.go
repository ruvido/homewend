// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"database/sql"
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
// none; fs.ErrNotExist for a photo the catalog lacks.
func (c *Catalog) EditOf(k Key, copy string) (value string, err error) {
	err = c.inTx(func(tx *sql.Tx) error {
		edits, err := markIn(tx, Edit, copy != "")
		if err != nil {
			return err
		}
		was, err := edits.of(k, copy)
		if err == nil && was.id == 0 {
			err = fs.ErrNotExist
		}
		value = was.value
		return err
	})
	return value, err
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
		if edit.Removes([]byte(v)) {
			values[i] = "null"
		}
	}
	_, shown, err := c.changeEdits(photos, func(i int, _ string, _ int) (string, bool) { return values[i], true })
	return shown, err
}

// Adjust gives photos, or their copies, the tools of a preset, each keeping
// its crop; a photo the computer turned keeps its turn in its edit. It says
// what each edit was, to put back, and how each is shown now. A video, or an
// edit this program cannot read, is left as it was.
func (c *Catalog) Adjust(photos []CopyKey, adjust map[string]int) (before []string, shown []Shown, err error) {
	return c.changeEdits(photos, func(_ int, was string, turn int) (string, bool) {
		if was == "null" && turn != 0 {
			var err error
			if was, err = turned(was, turn, 0); err != nil {
				return "", false
			}
		}
		out, err := edit.Adjusted([]byte(was), adjust)
		return string(out), err == nil
	})
}

// changeEdits gives each photo, or copy, the edit to makes of the one it has
// and its turn, when ok; one the catalog lacks is left out, and so is a video.
// It says what each was ("null" for none) and how each is shown now.
func (c *Catalog) changeEdits(photos []CopyKey, to func(i int, was string, turn int) (value string, ok bool)) (before []string, shown []Shown, err error) {
	before, shown = make([]string, len(photos)), make([]Shown, len(photos))
	err = c.inTx(func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		for i, p := range photos {
			var name string
			var turn int
			err := tx.QueryRow(`SELECT name, turn FROM library_photos WHERE hash = ? AND profile = ?`, p.Hash, p.Profile).Scan(&name, &turn)
			if errors.Is(err, sql.ErrNoRows) {
				before[i] = "null"
				continue
			} else if err != nil {
				return err
			}
			edits, err := markIn(tx, Edit, p.Copy != "")
			if err != nil {
				return err
			}
			was, err := edits.of(p.Key, p.Copy)
			if err != nil {
				return err
			}
			before[i] = was.value
			value, ok := to(i, was.value, turn)
			if !ok || IsVideo(name) {
				value = was.value
			} else if _, err := edits.give(p.Key, p.Copy, was, mark{value: value, at: now}); err != nil {
				return err
			}
			// A photo's own turn is drawn only while it has no edit.
			if value == "null" {
				shown[i] = Shown{Turn: turn}
			} else {
				shown[i] = Shown{Edit: EditDigest(value)}
			}
		}
		return nil
	})
	return before, shown, err
}
