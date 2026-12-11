// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ruvido/homewend/internal/edit"
)

// previewsSchema keeps the photos that came in as an app's preview, the
// only copy then, and the original each stands for, as the app recorded it:
// its name (lower case), size and clock, and the app's turn and look of it.
// When that original comes in later, from another folder, it takes the
// preview's place (replacePreview): importing a year at a time brings no
// photo twice.
const previewsSchema = `
CREATE TABLE previews (
  photo    INTEGER PRIMARY KEY REFERENCES library_photos(id),
  name     TEXT NOT NULL,
  bytes    INTEGER NOT NULL,
  taken    INTEGER,             -- unix seconds of the clock, NULL not known
  rotation INTEGER,             -- degrees clockwise, NULL none
  look     TEXT NOT NULL DEFAULT '' -- edit.Look of the original's picture, '' none drawn
);
CREATE INDEX previews_by_name ON previews(name);
CREATE TRIGGER preview_forgotten AFTER DELETE ON library_photos BEGIN
  DELETE FROM previews WHERE photo = OLD.id;
END;
`

// previewOf is what a preview stands for: its original, and the turn and
// look the app showed it with, which the preview's picture has drawn in;
// look is nil when none is, or the app's is not one an edit draws.
type previewOf struct {
	apertureMaster
	rotation *int
	look     *edit.Look
}

// notePreview keeps that the photo k came in as a preview of p.
func (c *Catalog) notePreview(k Key, p previewOf) error {
	var taken, rotation any
	if !p.taken.IsZero() {
		taken = p.taken.Unix()
	}
	if p.rotation != nil {
		rotation = *p.rotation
	}
	look := ""
	if p.look != nil {
		data, err := json.Marshal(p.look)
		if err != nil {
			return err
		}
		look = string(data)
	}
	_, err := c.exec(`INSERT OR REPLACE INTO previews (photo, name, bytes, taken, rotation, look)
		SELECT id, ?, ?, ?, ?, ? FROM library_photos WHERE hash = ? AND profile = ?`,
		p.name, p.size, taken, rotation, look, k.Hash, k.Profile)
	return err
}

// pairs are the files of a folder the library knows as previews and
// originals of each other, by path: an original whose previews are in the
// library (replaces), and a preview whose original is (original).
type pairs struct {
	replaces map[string][]libraryPreview
	original map[string]Key
}

// libraryPreview is a photo of the library that came in as a preview.
type libraryPreview struct {
	Key
	of previewOf
}

// pairsOf finds the pairs of f's items in the library at root, of
// profile, any with none, by apertureMaster.is and their pictures
// (glances.same, seen once in hashes): a name alone is no proof. The
// library is read once for all of them.
func (c *Catalog) pairsOf(ctx context.Context, f Folder, root, profile string, hashes Hashes) (pairs, error) {
	p := pairs{replaces: map[string][]libraryPreview{}, original: map[string]Key{}}
	if c == nil {
		return p, nil
	}
	// A catalog not brought up to date, opened to be read, has none.
	if kept, err := hasTable(c.db, "previews"); err != nil || !kept {
		return p, err
	}
	// Those matched by their names, and what each pair is once their
	// pictures are seen to be one.
	type match struct {
		preview, original sight
		sized             bool // of the size the app kept
		pair              func()
	}
	var matches []match
	originals, previews := map[string][]int{}, map[string][]int{}
	var names, masters []string
	for i, item := range f.Items {
		if item.preview != nil {
			previews[item.preview.name] = append(previews[item.preview.name], i)
			masters = append(masters, item.preview.name)
		} else {
			name := strings.ToLower(filepath.Base(item.Path))
			originals[name] = append(originals[name], i)
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		list, err := json.Marshal(names)
		if err != nil {
			return p, err
		}
		rows, err := c.db.Query(`SELECT l.hash, l.profile, l.path, v.name, v.bytes, v.taken, v.rotation, v.look
			FROM previews v JOIN library_photos l ON l.id = v.photo
			WHERE (?1 = '' OR l.profile = ?1) AND v.name IN (SELECT value FROM json_each(?2)) ORDER BY v.photo`, profile, string(list))
		if err != nil {
			return p, err
		}
		defer rows.Close()
		for rows.Next() {
			var lp libraryPreview
			var taken, rotation sql.NullInt64
			var look, file string
			if err := rows.Scan(&lp.Hash, &lp.Profile, &file, &lp.of.name, &lp.of.size, &taken, &rotation, &look); err != nil {
				return p, err
			}
			if taken.Valid {
				lp.of.taken = time.Unix(taken.Int64, 0).UTC()
			}
			if rotation.Valid {
				lp.of.rotation = new(int(rotation.Int64))
			}
			if look != "" {
				lp.of.look = new(edit.Look)
				if err := json.Unmarshal([]byte(look), lp.of.look); err != nil {
					lp.of.look = nil
				}
			}
			for _, i := range originals[lp.of.name] {
				if path := f.Items[i].Path; lp.of.is(path) {
					matches = append(matches, match{sight{path: filepath.Join(root, filepath.FromSlash(file))}, sightOf(path, lp.of.look), sizeOf(path) == lp.of.size, func() {
						p.replaces[path] = append(p.replaces[path], lp)
					}})
				}
			}
		}
		if err := rows.Err(); err != nil {
			return p, err
		}
	}
	if len(masters) > 0 {
		if err := c.originalsOf(f, masters, root, profile, previews, func(preview, original sight, sized bool, k Key) {
			matches = append(matches, match{preview, original, sized, func() { p.original[preview.path] = k }})
		}); err != nil {
			return p, err
		}
	}
	var want []sight
	for _, m := range matches {
		want = append(want, m.preview, m.original)
	}
	seen := hashes.glance(ctx, want, nil)
	if err := ctx.Err(); err != nil {
		return p, err
	}
	for _, m := range matches {
		if seen.same(m.preview, m.original, m.sized) {
			m.pair()
		}
	}
	return p, nil
}

// originalsOf finds the library's photos of the names of masters, no
// previews themselves, of the size or date the previews of f (by name,
// previews) say: each given to match, as two sights, whether of the size,
// and its key.
func (c *Catalog) originalsOf(f Folder, masters []string, root, profile string, previews map[string][]int, match func(preview, original sight, sized bool, k Key)) error {
	list, err := json.Marshal(masters)
	if err != nil {
		return err
	}
	rows, err := c.db.Query(`SELECT hash, profile, path, lower(name), bytes, taken FROM library_photos
		WHERE (?1 = '' OR profile = ?1) AND lower(name) IN (SELECT value FROM json_each(?2)) AND id NOT IN (SELECT photo FROM previews)`, profile, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k Key
		var file, name string
		var bytes int64
		var taken sql.NullInt64
		if err := rows.Scan(&k.Hash, &k.Profile, &file, &name, &bytes, &taken); err != nil {
			return err
		}
		for _, i := range previews[name] {
			item := f.Items[i]
			m := item.preview.apertureMaster
			if bytes == m.size || taken.Valid && !m.taken.IsZero() && taken.Int64 == m.taken.Unix() {
				match(sight{path: item.Path}, sightOf(filepath.Join(root, filepath.FromSlash(file)), item.preview.look), bytes == m.size, k)
			}
		}
	}
	return rows.Err()
}

// held is what the library holds of the file at path, its content hash, as
// the pairs say: a preview whose original the library has is that
// original; an original whose previews are all out of it, in the Trash or
// deleted, is out as they are, so that deleting a preview keeps its
// original out too. Else what Holds says.
func (p pairs) held(catalog *Catalog, root, profile, path, hash string) (string, Held, error) {
	if k, ok := p.original[path]; ok {
		h, err := Holds(catalog, root, Key{k.Hash, profile})
		return k.Hash, h, err
	}
	h, err := Holds(catalog, root, Key{hash, profile})
	if err != nil || h.Known || h.Elsewhere != "" || len(p.replaces[path]) == 0 {
		return hash, h, err
	}
	var out Held
	for _, lp := range p.replaces[path] {
		was, err := Holds(catalog, root, Key{lp.Hash, profile})
		if err != nil {
			return hash, h, err
		}
		if !was.Out() {
			return hash, h, nil
		}
		out = was
	}
	return hash, out, nil
}

// replacing are the previews of the library of profile, any with none,
// the original at path replaces: those still in it.
func (p pairs) replacing(catalog *Catalog, root, profile, path string) ([]libraryPreview, error) {
	var in []libraryPreview
	for _, lp := range p.replaces[path] {
		if profile != "" && lp.Profile != profile {
			continue
		}
		h, err := Holds(catalog, root, lp.Key)
		if err != nil {
			return nil, err
		}
		if h.Known && !h.Out() {
			in = append(in, lp)
		}
	}
	return in, nil
}

// replacePreviews puts the original into, just placed from the file at
// path, in the place of the previews of it the library had: it takes
// their hearts, archive, albums (on the disk too), sources, the imports
// they came with and what phones said of them; and the person's edit of
// the first one edited, moved onto the original as the app had framed and
// turned it (edit.Onto). The previews and their files go.
func replacePreviews(root string, catalog *Catalog, into Key, path string, previews []libraryPreview, opt Options) error {
	if len(previews) == 0 {
		return nil
	}
	if err := carryEdit(catalog, into, path, previews); err != nil {
		return err
	}
	var gone []Photo
	var albums []string
	for _, lp := range previews {
		p, err := catalog.Photo(lp.Key)
		if err != nil {
			return err
		}
		in, _, err := catalog.About(lp.Key)
		if err != nil {
			return err
		}
		gone, albums = append(gone, p), append(albums, in...)
	}
	err := catalog.inTx(func(tx *sql.Tx) error {
		var id int64
		if err := tx.QueryRow(`SELECT id FROM library_photos WHERE hash = ? AND profile = ?`, into.Hash, into.Profile).Scan(&id); err != nil {
			return err
		}
		for _, lp := range previews {
			if _, err := tx.Exec(`UPDATE library_photos AS t SET archived = max(t.archived, f.archived)
				FROM library_photos AS f WHERE t.id = ? AND f.hash = ? AND f.profile = ?`, id, lp.Hash, lp.Profile); err != nil {
				return err
			}
			marks, err := markIn(tx, Favorite, false)
			if err != nil {
				return err
			}
			its, err := marks.of(lp.Key, "")
			if err != nil {
				return err
			}
			was, err := marks.of(into, "")
			if err != nil {
				return err
			}
			if its.on() && !was.on() {
				if _, err := marks.give(into, "", was, its); err != nil {
					return err
				}
			}
			if err := carryExtra(tx, lp.Key, into); err != nil {
				return err
			}
			if err := carryDescribed(tx, lp.Key, into); err != nil {
				return err
			}
			for _, q := range []string{
				`INSERT OR IGNORE INTO owners SELECT account, ?1 FROM owners WHERE photo = (SELECT id FROM library_photos WHERE hash = ?2 AND profile = ?3)`,
				`INSERT OR IGNORE INTO album_members SELECT album, ?1 FROM album_members WHERE photo = (SELECT id FROM library_photos WHERE hash = ?2 AND profile = ?3)`,
				`INSERT OR IGNORE INTO import_photos SELECT import, ?1 FROM import_photos WHERE photo = (SELECT id FROM library_photos WHERE hash = ?2 AND profile = ?3)`,
			} {
				if _, err := tx.Exec(q, id, lp.Hash, lp.Profile); err != nil {
					return err
				}
			}
			if err := takeOut(tx, lp.Key, false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// The catalog first: a stop here leaves the previews' files behind,
	// never the original without what they had.
	home, _, err := catalog.PathOf(into)
	if err != nil {
		return err
	}
	if err := new(Organized).fileInAlbums(filepath.Join(root, filepath.FromSlash(home)), into, albums, root, catalog, opt); err != nil {
		return err
	}
	for _, p := range gone {
		file := filepath.Join(root, filepath.FromSlash(p.Path))
		for _, album := range albums {
			// Under the preview's own profile, which a look over all of them may not be.
			if link := filepath.Join(profileRoot(root, Options{Profile: p.Profile}), "albums", album, filepath.Base(file)); linked(link, file) {
				os.Remove(link)
			}
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// carryEdit gives the original into, at path, the turn or edit a person
// gave the first of its previews that has one: the app's turn and crop are
// drawn in the preview's picture, so the edit is moved onto them.
func carryEdit(catalog *Catalog, into Key, path string, previews []libraryPreview) error {
	for _, lp := range previews {
		value, turn, err := catalog.EditOf(lp.Key, "")
		if err != nil {
			return err
		}
		if value == "null" && turn == 0 {
			continue
		}
		if value == "null" {
			_, _, err = catalog.Turn(into, "", turn)
			return err
		}
		quarters, _, _ := (apertureMarks{rotation: lp.of.rotation}).turnOf(path)
		look := edit.Whole
		if l := lp.of.lookOn(path); l != nil {
			look = *l
		}
		moved, err := edit.Onto(value, look, quarters)
		if err != nil {
			// One this program cannot read is a newer one's: the app's
			// turn and crop stay, which show the photo as it was.
			return nil
		}
		_, err = catalog.SetEdits([]CopyKey{{Key: into}}, []string{moved})
		return err
	}
	return nil
}

// showOn is item, the original of the preview p, shown as the app showed
// it: given the turn and look drawn in the preview, when it has no turn or
// edit of its own; its heart and archive kept.
func (p previewOf) showOn(item Item) Item {
	item = item.dated()
	if item.Marks.Turn != 0 || item.Marks.Edit != "" {
		return item
	}
	marks := item.Marks
	(apertureMarks{rotation: p.rotation, look: p.look}).give(&item)
	item = item.dated()
	item.Marks.Favorite, item.Marks.Archived = marks.Favorite, marks.Archived
	return item
}

// lookOn is the app's look of the original at path, as an edit draws it
// on that file; nil when none is, or the file's own orientation leaves it
// unmeasured (apertureMarks.give).
func (p previewOf) lookOn(path string) *edit.Look {
	if p.look == nil {
		return nil
	}
	if _, o, ok := (apertureMarks{rotation: p.rotation}).turnOf(path); !ok || o != 1 {
		return nil
	}
	return p.look
}

// unappliedOn is whether the original at path, put in the place of
// previews, comes in without the app's adjustments drawn: those of the
// first preview the app said anything of, as carryDescribed gives it.
func (c *Catalog) unappliedOn(previews []libraryPreview, path string) (bool, error) {
	for _, lp := range previews {
		d, err := c.DescribedOf(lp.Key)
		if err != nil {
			return false, err
		}
		if d.Empty() {
			continue
		}
		d.Applied = lp.of.lookOn(path) != nil
		return d.Unapplied(), nil
	}
	return false, nil
}
