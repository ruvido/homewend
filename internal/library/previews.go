// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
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
// look is nil when none is, or the app's is not one an edit draws. speaks:
// it is of the version the app showed the photo as, and its original is
// shown as it is; another version's gives it nothing. In the catalog it is
// the preview that was given a version's marks (marks_given).
type previewOf struct {
	apertureMaster
	rotation *int
	look     *edit.Look
	speaks   bool
	app      string // the app whose picture it is
}

// keptLook is a preview's look as the catalog keeps it, with the app's name:
// what a preview that stays beside its original is called by.
type keptLook struct {
	edit.Look
	App string `json:"app,omitempty"`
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
		data, err := json.Marshal(keptLook{*p.look, p.app})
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
	return nil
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

// pairs are the files of a folder that the library knows as previews and
// originals of each other, by path.
//
// Two are one photo when the original drawn as the app had it is the
// preview's picture (Hashes.asDrawn): the original takes the preview's place,
// or keeps it out. When they are not one, both are in, the original shown as
// far as an edit goes and the preview beside it. Either way the original has
// all that the app knew of the photo, whichever of the two came first.
type pairs struct {
	// arriving are the originals new to the library whose previews are in it.
	arriving map[string]*arriving
	// original is, of a new preview, its original in the library.
	original map[string]libraryOriginal
	// says is what the app's libraries said of a film that was not here when
	// they came in, of one that comes now; films, of those that they say now,
	// the ones the library has; missing, the names of the rest.
	says    map[string]Item
	films   []libraryFilm
	missing []string
	// given are the versions that gave their marks to a photo already
	// (keepGiven), by its hash.
	given map[string][]string
}

// arriving is an original new to the library, whose previews are there:
// speaks is the one it is shown as (previewOf.speaks); beside, that one is
// not one picture with it and stays; the rest go.
type arriving struct {
	speaks   libraryPreview
	beside   bool
	previews []libraryPreview
}

// libraryOriginal is the photo of the library that a new preview is of, and
// what the preview says of it, its look as an edit draws it there. beside:
// the two are not one picture, and the preview comes in too.
type libraryOriginal struct {
	Key
	path   string // of its file
	taken  time.Time
	of     previewOf
	beside bool
}

// libraryPreview is a photo of the library that came in as a preview.
type libraryPreview struct {
	Key
	of previewOf
}

// libraryFilm is a film of the library, and what an app says of it.
type libraryFilm struct {
	Key
	path string // of the app's reference movie
	says Item
}

// pairsOf finds the pairs of f's items in the library at root, of
// profile, any with none, by apertureMaster.is and their pictures
// (Hashes.picturesOf): a name alone is no proof. The library is read once
// for all of them.
func (c *Catalog) pairsOf(ctx context.Context, f Folder, root, profile string, hashes Hashes, emit progress.Func) (pairs, error) {
	p := pairs{arriving: map[string]*arriving{}, original: map[string]libraryOriginal{}, says: map[string]Item{}, given: map[string][]string{}}
	// A catalog not brought up to date, opened to be read, has none.
	kept := false
	if c != nil {
		var err error
		if kept, err = hasTable(c.db, "previews"); err != nil {
			return p, err
		}
	}
	if !kept {
		p.missing = missing(f.films)
		return p, nil
	}
	if err := p.findFilms(c, f, root, profile); err != nil {
		return p, err
	}
	// Those matched by their names, and what each pair is once their
	// pictures are seen to be one.
	type match struct {
		candidate
		of   previewOf
		pair func(v showing)
	}
	var matches []match
	add := func(preview, original string, of previewOf, erased bool, pair func(v showing)) {
		matches = append(matches, match{candidate{preview, original, of.apertureMaster, lookOr(of.look), erased}, of, pair})
	}
	originals, previews := map[string][]int{}, map[string][]int{}
	for i, item := range f.Items {
		if item.preview != nil {
			previews[item.preview.name] = append(previews[item.preview.name], i)
		} else {
			name := strings.ToLower(filepath.Base(item.Path))
			originals[name] = append(originals[name], i)
		}
	}
	if err := c.previewsNamed(slices.Collect(maps.Keys(originals)), profile, func(lp libraryPreview, file string) {
		for _, i := range originals[lp.of.name] {
			path := f.Items[i].Path
			if !lp.of.is(path) {
				continue
			}
			add(filepath.Join(root, filepath.FromSlash(file)), path, lp.of, false, func(v showing) {
				a := p.arriving[path]
				if a == nil {
					a = &arriving{}
					p.arriving[path] = a
				}
				lp := lp
				lp.of.look = v.look
				// The first that speaks, else the first.
				if len(a.previews) == 0 || lp.of.speaks && !a.speaks.of.speaks {
					a.speaks, a.beside = lp, v.beside
				}
				a.previews = append(a.previews, lp)
			})
		}
	}); err != nil {
		return p, err
	}
	if err := c.photosNamed(slices.Collect(maps.Keys(previews)), profile, func(k Key, name, file string, bytes int64, taken time.Time) {
		o := libraryOriginal{Key: k, path: filepath.Join(root, filepath.FromSlash(file)), taken: taken}
		for _, i := range previews[name] {
			item := f.Items[i]
			is, both := item.preview.recorded(bytes, taken)
			if !is {
				continue
			}
			add(item.Path, o.path, *item.preview, both && !exists(o.path), func(v showing) {
				if _, there := p.original[item.Path]; there {
					return
				}
				o := o
				o.of, o.beside = *item.preview, v.beside
				o.of.look = v.look
				p.original[item.Path] = o
			})
		}
	}); err != nil {
		return p, err
	}
	candidates := make([]candidate, len(matches))
	for i, m := range matches {
		candidates[i] = m.candidate
	}
	alike := hashes.picturesOf(ctx, candidates, &f.compared, emit)
	if err := ctx.Err(); err != nil {
		return p, err
	}
	matches = slices.DeleteFunc(matches, func(m match) bool { return !alike[m.candidate] })
	var drawings []drawing
	for _, m := range matches {
		if m.of.speaks {
			drawings = append(drawings, drawing{m.preview, m.original, m.of.marks()})
		}
	}
	drawn := hashes.asDrawn(ctx, drawings, &f.compared, emit)
	if err := ctx.Err(); err != nil {
		return p, err
	}
	for _, m := range matches {
		v, judged := drawn[[2]string{m.preview, m.original}]
		if !judged && m.of.look != nil {
			v.look = framing(*m.of.look)
		}
		m.pair(v)
	}
	if kept, err := hasTable(c.db, "marks_given"); err != nil || !kept {
		return p, err
	}
	rows, err := c.db.Query(`SELECT l.hash, g.version FROM marks_given g JOIN library_photos l ON l.id = g.photo WHERE l.profile = ?`, profile)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var hash, version string
		if err := rows.Scan(&hash, &version); err != nil {
			return p, err
		}
		p.given[hash] = append(p.given[hash], version)
	}
	return p, rows.Err()
}

// previewsNamed gives to each the photos of the library, of profile, any with
// none, that came in as previews of originals of names (lower case), and
// their files below the library. One that no version's marks were given to
// speaks for its original when none of the others does (pairsOf).
func (c *Catalog) previewsNamed(names []string, profile string, each func(lp libraryPreview, file string)) error {
	list, err := json.Marshal(names)
	if err != nil {
		return err
	}
	speaks, adjustments := `0`, `''`
	for table, of := range map[string]*string{"marks_given": &speaks, "described": &adjustments} {
		kept, err := hasTable(c.db, table)
		if err != nil {
			return err
		}
		if kept {
			*of = map[string]string{
				"marks_given": `EXISTS (SELECT 1 FROM marks_given WHERE photo = l.id)`,
				"described":   `coalesce((SELECT adjustments FROM described WHERE photo = l.id), '')`}[table]
		}
	}
	rows, err := c.db.Query(`SELECT l.hash, l.profile, l.path, v.name, v.bytes, v.taken, v.rotation, v.look, `+speaks+`, `+adjustments+`
		FROM previews v JOIN library_photos l ON l.id = v.photo
		WHERE (?1 = '' OR l.profile = ?1) AND v.name IN (SELECT value FROM json_each(?2)) ORDER BY v.photo`, profile, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var lp libraryPreview
		var taken, rotation sql.NullInt64
		var look, file, adjusted string
		if err := rows.Scan(&lp.Hash, &lp.Profile, &file, &lp.of.name, &lp.of.size, &taken, &rotation, &look, &lp.of.speaks, &adjusted); err != nil {
			return err
		}
		if taken.Valid {
			lp.of.taken = time.Unix(taken.Int64, 0).UTC()
		}
		if rotation.Valid {
			lp.of.rotation = new(int(rotation.Int64))
		}
		if look != "" {
			var kept keptLook
			if err := json.Unmarshal([]byte(look), &kept); err == nil {
				lp.of.look, lp.of.app = &kept.Look, cmp.Or(kept.App, Aperture)
			}
		} else if adjusted != "" {
			// One in before this program drew what its app did says so.
			var list []Adjustment
			if json.Unmarshal([]byte(adjusted), &list) == nil && apertureLook(list, 0, 0) != nil {
				lp.of.look, lp.of.app = &edit.Look{W: 1, H: 1, Partly: true}, Aperture
			}
		}
		each(lp, file)
	}
	return rows.Err()
}

// photosNamed gives to each the photos of the library, of profile, any with
// none, of names (lower case), no previews themselves: each its name, its
// file below the library, its bytes and when it was taken, zero not known.
func (c *Catalog) photosNamed(names []string, profile string, each func(k Key, name, file string, bytes int64, taken time.Time)) error {
	if len(names) == 0 {
		return nil
	}
	list, err := json.Marshal(names)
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
		var name, file string
		var bytes int64
		var taken sql.NullInt64
		if err := rows.Scan(&k.Hash, &k.Profile, &file, &name, &bytes, &taken); err != nil {
			return err
		}
		var when time.Time
		if taken.Valid {
			when = time.Unix(taken.Int64, 0).UTC()
		}
		each(k, name, file, bytes, when)
	}
	return rows.Err()
}

// saying is item with what an app's library, in already, said of it.
func (p pairs) saying(item Item) Item {
	says, is := p.says[item.Path]
	if !is || item.version != "" {
		return item
	}
	item = item.dated()
	item.Marks, item.version, item.described = item.Marks.with(says.Marks), says.version, cmp.Or(item.described, says.described)
	item.Albums = union(item.Albums, says.Albums)
	return item
}

// held is what the library holds of the file at path, its content hash, as
// the pairs say: a preview kept out by its original in the library is that
// original. What the person deleted stays out, and what is of it: a new
// preview of an original in the Trash or deleted, and a new original whose
// previews are all so. Else what Holds says.
func (p pairs) held(catalog *Catalog, root, profile, path, hash string) (string, Held, error) {
	o, paired := p.original[path]
	if paired && !o.beside {
		h, err := Holds(catalog, root, Key{o.Hash, profile})
		return o.Hash, h, err
	}
	h, err := Holds(catalog, root, Key{hash, profile})
	if err != nil || h.Known {
		return hash, h, err
	}
	var of []Key
	if paired {
		of = append(of, o.Key)
	}
	if a := p.arriving[path]; a != nil {
		for _, lp := range a.previews {
			of = append(of, lp.Key)
		}
	}
	if len(of) == 0 {
		return hash, h, nil
	}
	var out Held
	for _, k := range of {
		was, err := Holds(catalog, root, Key{k.Hash, profile})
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

// here are those of the previews of the original at path, in the library of
// profile, any with none, that are still in it: beside, the one that stays
// beside it, and those it replaces.
func (p pairs) here(catalog *Catalog, root, profile, path string) (beside *libraryPreview, replaced []libraryPreview, err error) {
	a := p.arriving[path]
	if a == nil {
		return nil, nil, nil
	}
	for _, lp := range a.previews {
		if profile != "" && lp.Profile != profile {
			continue
		}
		h, err := Holds(catalog, root, lp.Key)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case !h.Known || h.Out():
		case a.beside && lp.Key == a.speaks.Key:
			beside = &lp
		default:
			replaced = append(replaced, lp)
		}
	}
	return beside, replaced, nil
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
		for _, lp := range previews {
			if err := carrySaid(tx, lp.Key, into); err != nil {
				return err
			}
			if err := carryExtra(tx, lp.Key, into); err != nil {
				return err
			}
			for _, q := range []string{
				`INSERT OR IGNORE INTO owners SELECT f.account, o.id FROM owners f, library_photos o` + ofTwo,
				`INSERT OR IGNORE INTO import_photos SELECT f.import, o.id FROM import_photos f, library_photos o` + ofTwo,
			} {
				if _, err := tx.Exec(q, lp.Hash, lp.Profile, into.Hash, into.Profile); err != nil {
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
		in.leave(root, p, albums)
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

// ofTwo is the end of a query that copies what the photo ?1 of the profile ?2
// has, f, to the photo o, ?3 of the profile ?4.
const ofTwo = ` WHERE f.photo = (SELECT id FROM library_photos WHERE hash = ?1 AND profile = ?2) AND o.hash = ?3 AND o.profile = ?4`

// carrySaid gives the original into what its preview from has in the library
// of what an app says of a photo: the heart, archived, the words, the albums,
// and which version said it (keepGiven).
func carrySaid(tx *sql.Tx, from, into Key) error {
	if _, err := tx.Exec(`UPDATE library_photos AS t SET archived = max(t.archived, f.archived)
		FROM library_photos AS f WHERE f.hash = ? AND f.profile = ? AND t.hash = ? AND t.profile = ?`, from.Hash, from.Profile, into.Hash, into.Profile); err != nil {
		return err
	}
	marks, err := markIn(tx, Favorite, false)
	if err != nil {
		return err
	}
	its, err := marks.of(from, "")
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
	if err := carryDescribed(tx, from, into); err != nil {
		return err
	}
	for _, q := range []string{
		`INSERT OR IGNORE INTO album_members (album, photo) SELECT f.album, o.id FROM album_members f, library_photos o` + ofTwo,
		`INSERT OR IGNORE INTO marks_given (photo, version) SELECT o.id, f.version FROM marks_given f, library_photos o` + ofTwo,
	} {
		if _, err := tx.Exec(q, from.Hash, from.Profile, into.Hash, into.Profile); err != nil {
			return err
		}
	}
	return nil
}

// standBeside has the preview lp of the library, in as its photo's only
// copy, beside the original into, which has come: a picture of its own, as it
// is when the two come together (Item.besideIts). What the app said of the
// photo is the original's, the heart too, as the person left it; an edit a
// person made of the preview stays on it.
func standBeside(root string, catalog *Catalog, into Key, lp libraryPreview, opt Options) error {
	preview, err := catalog.Photo(lp.Key)
	if err != nil {
		return err
	}
	albums, _, err := catalog.About(lp.Key)
	if err != nil {
		return err
	}
	if err := catalog.inTx(func(tx *sql.Tx) error {
		if err := carrySaid(tx, lp.Key, into); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM previews WHERE photo = (SELECT id FROM library_photos WHERE hash = ? AND profile = ?)`, lp.Hash, lp.Profile)
		return err
	}); err != nil {
		return err
	}
	if preview.Favorite {
		if _, err := catalog.Mark(Favorite, []Key{lp.Key}, false); err != nil {
			return err
		}
	}
	original, err := catalog.Photo(into)
	if err != nil {
		return err
	}
	// Its name says what it is, and its date is its own camera's, or else its
	// original's; its names in the albums go with it.
	entries{}.leave(root, preview, albums)
	item := Item{Path: preview.Path, beside: lp.of.app}
	its := Capture{When: preview.Taken, Source: preview.Source, Origin: preview.Origin, clock: true}
	if !original.Taken.IsZero() && !preview.Source.certain() {
		its.When, its.Source = original.Taken, FromApp
	}
	if err := refile(root, catalog, lp.Key, item.name(), its, opt); err != nil {
		return err
	}
	for _, k := range []Key{into, lp.Key} {
		if err := fileKnownInAlbums(k, albums, root, catalog, opt); err != nil {
			return err
		}
	}
	return nil
}

// leave takes the photo p's names out of the folders of albums, below root.
func (in entries) leave(root string, p Photo, albums []string) {
	file := filepath.Join(root, filepath.FromSlash(p.Path))
	for _, album := range albums {
		// Under the photo's own profile, which a look over all of them may
		// not be; never through a link, to a copy kept elsewhere.
		dir := filepath.ToSlash(filepath.Join(p.Profile, "albums", album))
		if direct(root, dir+"/x") != nil {
			continue
		}
		for _, entry := range in.ofPhoto(under(root, dir), file, p) {
			os.Remove(entry)
		}
	}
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

// said is what the preview, item, says of o, its original in the library:
// the marks, shown as the app did, the albums and the words.
func (o libraryOriginal) said(item Item) Item {
	of := Item{Path: o.path, Albums: item.Albums}
	if item.version == "" {
		return of // another version speaks
	}
	of.Marks, of.described = item.Marks, item.described
	of = o.of.showOn(of)
	of.version = item.version
	return of
}

// gives are the marks that item, a photo k already in the library, gives it
// of what an app says: those it has not (newMarks), once. A version that
// gave its marks already, or another of the same photo, gives none
// (pairs.given): what the person changed since stays. Nor is one shown
// anew that came with the app's words before the versions were kept.
func (c *Catalog) gives(k Key, item Item, given map[string][]string) (AppMarks, error) {
	if item.version == "" || len(given[k.Hash]) > 0 {
		return AppMarks{}, nil
	}
	m, err := c.newMarks(k, item.Marks)
	if err != nil || m == (AppMarks{}) {
		return m, err
	}
	d, err := c.DescribedOf(k)
	if !d.Empty() {
		m = AppMarks{Favorite: m.Favorite}
	}
	return m, err
}

// giveKnown gives the photo k, in the library at root, what its source says
// of it: the marks of an app's version, once (gives), the albums, and what
// the app knew of it, when the library knows nothing yet.
func (c *Catalog) giveKnown(k Key, item Item, root string, given map[string][]string, opt Options) error {
	if h, err := Holds(c, root, k); err != nil || !h.Known || h.Out() {
		return err
	}
	marks, err := c.gives(k, item, given)
	if err != nil {
		return err
	}
	if err := c.setMarks(k, marks); err != nil {
		return err
	}
	if err := fileKnownInAlbums(k, item.Albums, root, c, opt); err != nil {
		return err
	}
	if err := c.noteDescribed(k, item.described); err != nil {
		return err
	}
	if item.version != "" {
		given[k.Hash] = append(given[k.Hash], item.version)
	}
	return c.keepGiven(k, item.version)
}

// marks are what p says of its version's turn and look.
func (p previewOf) marks() apertureMarks { return apertureMarks{rotation: p.rotation, look: p.look} }
