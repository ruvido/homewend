// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"
)

// importsSchema keeps every import: a takeout, a folder, a card, an app's
// library; and the photos each placed, those it found in already left out.
// An import's photos are read by its id alone, never by a look at the
// whole library.
const importsSchema = `
CREATE TABLE imports (
  id      TEXT PRIMARY KEY,
  kind    TEXT NOT NULL,
  name    TEXT NOT NULL,
  source  TEXT NOT NULL,
  profile TEXT NOT NULL,
  at      INTEGER NOT NULL, -- unix milliseconds: two imports a second apart keep their order
  ended   INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
CREATE TABLE import_photos (
  import TEXT NOT NULL,
  photo  INTEGER NOT NULL REFERENCES library_photos(id),
  PRIMARY KEY (import, photo)
) WITHOUT ROWID;
CREATE INDEX import_photos_by_photo ON import_photos(photo);
`

// What an import brought in from.
const (
	ImportTakeout  = "takeout" // Google's, downloaded here or by hand
	ImportFolder   = "folder"
	ImportCard     = "card"
	ImportAperture = "aperture"
)

// ImportRecord is one import as the list of imports shows it.
type ImportRecord struct {
	// ID is a takeout's job, a takeout downloaded by hand's "zips/<key>",
	// a random one for a folder or a card.
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Name is a card's or a folder's; "" of a takeout from Google, which
	// its account's list names.
	Name string `json:"name"`
	// Source is where it came from: a folder's path, a takeout's account
	// ("google/<address>"), "" when not known.
	Source  string    `json:"source"`
	Profile string    `json:"profile"`
	At      time.Time `json:"at"`
	// Ended: it came to its end, not stopped or cut short.
	Ended bool `json:"ended"`
	// What of what it placed its photos show (Filter.Import): none in the
	// Trash, a Live Photo once.
	Photos int `json:"photos"`
	Videos int `json:"videos"`
}

// Record keeps r, once: one kept already is left as it is, its date
// the first run's. Kept new, the files of r's profile named in had become
// its own: what its runs brought before imports were kept, found by name as
// Verify finds them (Manifest.Names): a file of that name placed by
// another import is taken for its own, one renamed on a clash is missed.
// An import with no id is not kept.
func (c *Catalog) Record(r ImportRecord, had map[string]bool) error {
	if r.ID == "" {
		return nil
	}
	return c.inTx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT OR IGNORE INTO imports (id, kind, name, source, profile, at, ended) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			r.ID, r.Kind, r.Name, r.Source, r.Profile, r.At.UnixMilli(), r.Ended)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			// Recorded first from what a download left, without its account.
			_, err := tx.Exec(`UPDATE imports SET source = ? WHERE id = ? AND source = ''`, r.Source, r.ID)
			return err
		}
		if len(had) == 0 {
			return nil
		}
		list, err := json.Marshal(slices.Collect(maps.Keys(had)))
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT OR IGNORE INTO import_photos (import, photo)
			SELECT ?, id FROM library_photos WHERE profile = ? AND name IN (SELECT value FROM json_each(?))`,
			r.ID, r.Profile, string(list))
		return err
	})
}

// EndImport says the import id came to its end.
func (c *Catalog) EndImport(id string) error {
	_, err := c.db.Exec(`UPDATE imports SET ended = 1 WHERE id = ?`, id)
	return err
}

// Imports are the imports kept, newest first: a download from Google
// always, as Google lists it whatever it placed (it alone has no name);
// another only once it placed a photo.
func (c *Catalog) Imports() ([]ImportRecord, error) {
	list := []ImportRecord{}
	if kept, err := hasTable(c.db, "imports"); err != nil || !kept {
		return list, err
	}
	rows, err := c.db.Query(`SELECT i.id, i.kind, i.name, i.source, i.profile, i.at, i.ended, COALESCE(s.n, 0), COALESCE(s.videos, 0)
		FROM imports i LEFT JOIN (SELECT m.import, COUNT(*) AS n, SUM(`+aVideo+`) AS videos
		  FROM import_photos m JOIN library_photos ON id = m.photo
		  WHERE NOT `+away+` AND `+c.still("library_photos")+` GROUP BY m.import) s ON s.import = i.id
		WHERE (i.kind = ? AND i.name = '') OR EXISTS (SELECT 1 FROM import_photos WHERE import = i.id)
		ORDER BY i.at DESC, i.id`, ImportTakeout)
	if err != nil {
		return nil, fmt.Errorf("reading the imports: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r ImportRecord
		var at int64
		if err := rows.Scan(&r.ID, &r.Kind, &r.Name, &r.Source, &r.Profile, &at, &r.Ended, &r.Photos, &r.Videos); err != nil {
			return nil, err
		}
		r.At = time.UnixMilli(at)
		r.Photos -= r.Videos
		list = append(list, r)
	}
	return list, rows.Err()
}

// ImportPlace is how a list of photos is asked for an import's,
// "import:<id>", as a phone's folder is asked "folder:<phone>/<id>".
const ImportPlace = "import:"
