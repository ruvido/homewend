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
	"github.com/ruvido/homewend/internal/progress"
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

// givenSchema keeps which app versions gave their marks to a photo that
// was in already, by the version's id: given once, what the person changed
// since stays (previewGives).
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

// previewOf is what a preview stands for: its original, and the turn and
// look the app showed it with, which the preview's picture has drawn in;
// look is nil when none is, or the app's is not one an edit draws. version
// is the app's id of the version it shows, "" when not known (keepGiven).
type previewOf struct {
	apertureMaster
	rotation *int
	look     *edit.Look
	version  string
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
	if _, err := c.exec(`INSERT OR REPLACE INTO previews (photo, name, bytes, taken, rotation, look)
		SELECT id, ?, ?, ?, ?, ? FROM library_photos WHERE hash = ? AND profile = ?`,
		p.name, p.size, taken, rotation, look, k.Hash, k.Profile); err != nil {
		return err
	}
	return c.keepGiven(k, p.version)
}

// keepGiven keeps that the version's marks reached the photo k: in with
// them as a preview, or given to it as its original (previewGives). The
// original that replaces the preview takes it over.
func (c *Catalog) keepGiven(k Key, version string) error {
	if version == "" {
		return nil
	}
	_, err := c.exec(`INSERT OR IGNORE INTO marks_given (photo, version) SELECT id, ? FROM library_photos WHERE hash = ? AND profile = ?`,
		version, k.Hash, k.Profile)
	return err
}

// pairs are the files of a folder the library knows as previews and
// originals of each other, by path: an original whose previews are in the
// library (replaces), and a preview whose original is (original). Two that
// are not one picture when the original is drawn as the app had it
// (Hashes.asDrawn) stay two photos: an original new to the library is shown
// as its preview there says (shows), and a new preview comes in beside its
// original there (beside), which takes its marks and what an edit draws of
// its look. given are the versions that gave their marks to a photo
// already, by its hash and the version (keepGiven), read once when there is
// a preview of an original in.
type pairs struct {
	replaces map[string][]libraryPreview
	original map[string]libraryOriginal
	shows    map[string]libraryPreview
	beside   map[string]libraryOriginal
	given    map[[2]string]bool
}

// libraryOriginal is a photo of the library a new preview is of, and what
// the preview says of it.
type libraryOriginal struct {
	Key
	of    previewOf
	taken time.Time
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
func (c *Catalog) pairsOf(ctx context.Context, f Folder, root, profile string, hashes Hashes, emit progress.Func) (pairs, error) {
	p := pairs{replaces: map[string][]libraryPreview{}, original: map[string]libraryOriginal{}, shows: map[string]libraryPreview{}, beside: map[string]libraryOriginal{}}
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
		of                previewOf
		key               *Key // of the preview, when it is the library's
		pair              func(of previewOf, beside bool)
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
				path := f.Items[i].Path
				if is, sized := lp.of.is(path); is {
					matches = append(matches, match{sight{path: filepath.Join(root, filepath.FromSlash(file))}, sightOf(path, lp.of.look), sized, lp.of, &lp.Key, func(of previewOf, beside bool) {
						if beside {
							p.shows[path] = libraryPreview{lp.Key, of}
						} else {
							p.replaces[path] = append(p.replaces[path], lp)
						}
					}})
				}
			}
		}
		if err := rows.Err(); err != nil {
			return p, err
		}
	}
	if len(masters) > 0 {
		if err := c.originalsOf(f, masters, root, profile, previews, func(preview, original sight, sized bool, o libraryOriginal) {
			matches = append(matches, match{preview, original, sized, o.of, nil, func(of previewOf, beside bool) {
				o.of = of
				if beside {
					p.beside[preview.path] = o
				} else {
					p.original[preview.path] = o
				}
			}})
		}); err != nil {
			return p, err
		}
	}
	var want []sight
	for _, m := range matches {
		want = append(want, m.preview, m.original)
	}
	seen := hashes.glance(ctx, want, &f.compared, emit)
	if err := ctx.Err(); err != nil {
		return p, err
	}
	var drawings []drawing
	matched := matches[:0]
	for _, m := range matches {
		is, alike := seen.match(m.preview, m.original, m.sized, m.of.look)
		if !is {
			continue
		}
		if m.of.look == nil && m.key != nil {
			// One in before this program drew what its app did says so.
			d, err := c.DescribedOf(*m.key)
			if err != nil {
				return p, err
			}
			if d.Unapplied() {
				m.of.look = &edit.Look{W: 1, H: 1, Partly: true}
			}
		}
		drawings = append(drawings, drawing{m.preview.path, m.original.path, m.of.marks(), alike})
		matched = append(matched, m)
	}
	drawn := hashes.asDrawn(ctx, drawings, &f.compared, emit)
	if err := ctx.Err(); err != nil {
		return p, err
	}
	for _, m := range matched {
		v := drawn[m.preview.path]
		m.of.look = v.look
		m.pair(m.of, v.beside)
	}
	if len(p.original)+len(p.beside) == 0 {
		return p, nil
	}
	p.given = map[[2]string]bool{}
	// A catalog not brought up to date, opened to be read, has none.
	if kept, err := hasTable(c.db, "marks_given"); err != nil || !kept {
		return p, err
	}
	rows, err := c.db.Query(`SELECT l.hash, g.version FROM marks_given g JOIN library_photos l ON l.id = g.photo WHERE l.profile = ?`, profile)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var given [2]string
		if err := rows.Scan(&given[0], &given[1]); err != nil {
			return p, err
		}
		p.given[given] = true
	}
	return p, rows.Err()
}

// originalsOf finds the library's photos of the names of masters, no
// previews themselves, of the size or date the previews of f (by name,
// previews) say: each given to match, as two sights, whether of the size,
// its key, and that preview.
func (c *Catalog) originalsOf(f Folder, masters []string, root, profile string, previews map[string][]int, match func(preview, original sight, sized bool, o libraryOriginal)) error {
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
			o := libraryOriginal{Key: k, of: *item.preview}
			if taken.Valid {
				o.taken = time.Unix(taken.Int64, 0).UTC()
			}
			if sized := m.sized(bytes); sized || taken.Valid && !m.taken.IsZero() && taken.Int64 == m.taken.Unix() {
				match(sight{path: item.Path}, sightOf(filepath.Join(root, filepath.FromSlash(file)), item.preview.look), sized, o)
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
				`INSERT OR IGNORE INTO marks_given SELECT ?1, version FROM marks_given WHERE photo = (SELECT id FROM library_photos WHERE hash = ?2 AND profile = ?3)`,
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
	// The previews' names leave the albums before the original's names
	// come: on a disk that ignores case (macOS, Windows) DSCF7001.jpg holds
	// the name DSCF7001.JPG, and the original would get a suffix.
	in := entries{}
	for _, p := range gone {
		file := filepath.Join(root, filepath.FromSlash(p.Path))
		for _, album := range albums {
			// Under the preview's own profile, which a look over all of them
			// may not be; never through a link, to a copy kept elsewhere.
			dir := filepath.ToSlash(filepath.Join(p.Profile, "albums", album))
			if direct(root, dir+"/x") != nil {
				continue
			}
			for _, entry := range in.ofPhoto(under(root, dir), file, p) {
				os.Remove(entry)
			}
		}
	}
	if err := new(Organized).fileInAlbums(filepath.Join(root, filepath.FromSlash(home)), into, albums, root, catalog, opt); err != nil {
		return err
	}
	for _, p := range gone {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(p.Path))); err != nil && !errors.Is(err, os.ErrNotExist) {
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
		look := edit.Whole
		l, quarters, _ := lp.of.marks().drawnOn(path)
		if l != nil {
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

// takeGiven has the photo into take what marks from, a preview of it, was
// given: the versions that gave them give nothing again.
func (c *Catalog) takeGiven(into, from Key) error {
	_, err := c.exec(`INSERT OR IGNORE INTO marks_given SELECT o.id, g.version FROM marks_given g
		JOIN library_photos p ON p.id = g.photo JOIN library_photos o ON o.hash = ? AND o.profile = ?
		WHERE p.hash = ? AND p.profile = ?`, into.Hash, into.Profile, from.Hash, from.Profile)
	return err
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
	p.marks().give(&item)
	item = item.dated()
	item.Marks.Favorite, item.Marks.Archived = marks.Favorite, marks.Archived
	return item
}

// previewGives are the marks p, a preview with marks m, gives the photo k
// of the library at root, its original: as the app showed it (showOn),
// those it has not (newMarks); none when its version gave them already
// (pairs.given).
func (c *Catalog) previewGives(k Key, root string, p *previewOf, m AppMarks, given map[[2]string]bool) (AppMarks, error) {
	if p.version != "" && given[[2]string{k.Hash, p.version}] {
		return AppMarks{}, nil
	}
	file, _, err := c.PathOf(k)
	if err != nil {
		return AppMarks{}, err
	}
	return c.newMarks(k, p.showOn(Item{Path: filepath.Join(root, filepath.FromSlash(file)), Marks: m}).Marks)
}

// givePreview gives the photo k what its preview p, with marks m, gives it
// (previewGives), and keeps that p's version gave them, in given too: a
// second copy of its library in the same folder gives nothing again.
func (c *Catalog) givePreview(k Key, root string, p *previewOf, m AppMarks, given map[[2]string]bool) error {
	marks, err := c.previewGives(k, root, p, m, given)
	if err != nil {
		return err
	}
	if err := c.setMarks(k, marks); err != nil {
		return err
	}
	if p.version != "" {
		given[[2]string{k.Hash, p.version}] = true
	}
	return c.keepGiven(k, p.version)
}

// marks are what p says of its version's turn and look.
func (p previewOf) marks() apertureMarks { return apertureMarks{rotation: p.rotation, look: p.look} }
