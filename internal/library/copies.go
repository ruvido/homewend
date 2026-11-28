// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/ruvido/homewend/internal/edit"
)

// CopyKey is a photo, or one of its copies: a second edit of the same file,
// with its own heart and its own tombstone (docs/edit.md, "Copies").
type CopyKey struct {
	Key
	Copy string `json:"copy,omitempty"` // "" the photo itself
}

// aCopy is a copy there is, and what it is shown with.
type aCopy struct {
	CopyKey
	favorite bool
	edit     sql.NullString
}

// liveCopies are the copies there are, those with a mark and no tombstone,
// by profile, hash and copy; where narrows them, on extra_marks' columns.
func (c *Catalog) liveCopies(where string, args ...any) ([]aCopy, error) {
	kept, err := hasTable(c.db, "extra_marks")
	if err != nil || !kept {
		return nil, err
	}
	rows, err := c.db.Query(`SELECT profile, hash, copy, max(state = '`+string(Favorite)+`' AND value = 'true'),
		max(CASE WHEN state = '`+string(Edit)+`' THEN value END)
		FROM extra_marks WHERE copy <> ''`+where+` GROUP BY profile, hash, copy
		HAVING NOT max(state = '`+string(Copy)+`' AND value = 'false') ORDER BY profile, hash, copy`, args...)
	if err != nil {
		return nil, fmt.Errorf("reading the catalog: %w", err)
	}
	defer rows.Close()
	var all []aCopy
	for rows.Next() {
		var k aCopy
		if err := rows.Scan(&k.Profile, &k.Hash, &k.Copy, &k.favorite, &k.edit); err != nil {
			return nil, err
		}
		all = append(all, k)
	}
	return all, rows.Err()
}

// CopyEdits are the edits of the live copies of the photo k.
func (c *Catalog) CopyEdits(k Key) ([]string, error) {
	all, err := c.liveCopies(` AND profile = ? AND hash = ?`, k.Profile, k.Hash)
	var edits []string
	for _, k := range all {
		if k.edit.Valid {
			edits = append(edits, k.edit.String)
		}
	}
	return edits, err
}

// withCopies puts after each photo its copies; favorite, those with a heart
// alone, the photos that came only for a copy's left out.
func (c *Catalog) withCopies(photos []Photo, favorite bool) ([]Photo, error) {
	all, err := c.liveCopies("")
	if err != nil {
		return photos, err
	}
	of := map[Key][]aCopy{}
	for _, k := range all {
		if !favorite || k.favorite {
			of[k.Key] = append(of[k.Key], k)
		}
	}
	out := make([]Photo, 0, len(photos)+len(all))
	for _, p := range photos {
		if !favorite || p.Favorite {
			out = append(out, p)
		}
		for _, k := range of[p.Key()] {
			q := p
			q.Copy, q.Favorite, q.Edit, q.Newer = k.Copy, k.favorite, "", false
			if k.edit.Valid {
				q.show(digestOf(k.edit.String))
			}
			out = append(out, q)
		}
	}
	return out, nil
}

// heartedCopies is the SQL of the copies with a heart there are, by
// profile and hash; copyHearted, of the photos that have one.
const (
	heartedCopies = `SELECT h.profile, h.hash FROM extra_marks h WHERE h.copy <> '' AND h.state = '` + string(Favorite) + `' AND h.value = 'true'
		AND NOT EXISTS (SELECT 1 FROM extra_marks t WHERE (t.profile, t.hash, t.copy, t.state, t.value) = (h.profile, h.hash, h.copy, '` + string(Copy) + `', 'false'))`
	copyHearted = `(profile, hash) IN (` + heartedCopies + `)`
)

// MakeCopies makes a copy of each photo or copy of, with the edit it is shown
// with, and says the copies made: none of a photo not in its library.
func (c *Catalog) MakeCopies(of []CopyKey) (made []CopyKey, err error) {
	err = c.inTx(func(tx *sql.Tx) error {
		made = []CopyKey{}
		there, err := markIn(tx, Copy, true)
		if err != nil {
			return err
		}
		edits, err := markIn(tx, Edit, true)
		if err != nil {
			return err
		}
		originals, err := markIn(tx, Edit, false)
		if err != nil {
			return err
		}
		for _, k := range of {
			var name string
			var turn int
			err := tx.QueryRow(`SELECT name, turn FROM library_photos WHERE hash = ? AND profile = ? AND out = 0`, k.Hash, k.Profile).Scan(&name, &turn)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			} else if err != nil {
				return err
			}
			from := originals
			if k.Copy != "" {
				from = edits
			}
			its, err := from.of(k.Key, k.Copy)
			if err != nil {
				return err
			}
			value := its.value
			if !its.on() && turn != 0 && !IsVideo(name) && k.Copy == "" {
				// Its turn is the photo's, not the file's: the copy keeps it in its edit.
				if value, err = turned(`null`, turn, 0); err != nil {
					return err
				}
			}
			at := time.Now().UnixMilli()
			one := CopyKey{k.Key, rand.Text()}
			for _, set := range []struct {
				m     marker
				value string
			}{{there, "true"}, {edits, value}} {
				was, err := set.m.of(one.Key, one.Copy)
				if err != nil {
					return err
				}
				if set.value != "null" {
					if _, err := set.m.give(one.Key, one.Copy, was, mark{value: set.value, at: at}); err != nil {
						return err
					}
				}
			}
			made = append(made, one)
		}
		return nil
	})
	return made, err
}

// MarkCopies gives copies a heart or takes it (Favorite), or deletes them
// (Copy, not on): a tombstone, the file and the photo stay.
func (c *Catalog) MarkCopies(state State, copies []CopyKey, on bool) error {
	return c.inTx(func(tx *sql.Tx) error {
		m, err := markIn(tx, state, true)
		if err != nil {
			return err
		}
		for _, k := range copies {
			was, err := m.of(k.Key, k.Copy)
			if err != nil {
				return err
			}
			if was.in {
				if _, err := m.give(k.Key, k.Copy, was, mark{value: strconv.FormatBool(on), at: time.Now().UnixMilli()}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// turned is the edit value turned a quarter more anticlockwise quarters
// times; with none, from the file as it is, which a turn of fileTurn shows
// as the photo is: a copy's edit says which way up it is.
func turned(value string, fileTurn, quarters int) (string, error) {
	data := []byte(value)
	if value == "null" {
		data, quarters = []byte(`{"adjust":{},"tools":2}`), fileTurn+quarters
	}
	var err error
	for range quarters % 4 {
		if data, err = edit.TurnLeft(data); err != nil {
			return "", err
		}
	}
	return string(data), nil
}
