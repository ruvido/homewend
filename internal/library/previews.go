// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
// preview's place (pairs.settle): importing a year at a time brings no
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
// look is nil when none is, or the app's is not one an edit draws. speaks:
// it is of the version the app showed the photo as, and its original is
// shown as it is; another version's gives it no edit.
type previewOf struct {
	apertureMaster
	rotation *int
	look     *edit.Look
	speaks   bool
	app      string // the app whose picture it is
	adjusted string // its adjustments (adjustedOf)
	// unknown: it came in before what its app drew in it was kept.
	unknown bool
}

// stands is whether the preview stays beside its original, a picture of its
// own, rather than go in the original's place. It goes only when it is
// certainly the same photo and holds nothing the original lacks: its app
// changed nothing in it, or an edit draws it all, held against the preview
// (v, of one that speaks). Another version of the photo, one that does not
// look like it (alike), or of which nothing is known, stays.
func (p previewOf) stands(v showing, alike bool) bool {
	if p.speaks {
		return p.unknown || v.beside
	}
	return p.unknown || p.look != nil || !alike
}

// keptLook is a preview's look as the catalog keeps it, with what goes with
// it (previewOf).
type keptLook struct {
	edit.Look
	App      string `json:"app,omitempty"`
	Other    bool   `json:"other,omitempty"` // it does not speak
	Adjusted string `json:"adjusted,omitempty"`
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
	// The whole picture for none: said, so it is not one from before this
	// program knew what its app drew ("").
	shown := edit.Whole
	if p.look != nil {
		shown = *p.look
	}
	look, err := json.Marshal(keptLook{shown, p.app, !p.speaks, p.adjusted})
	if err != nil {
		return err
	}
	if _, err := c.db.Exec(`INSERT OR REPLACE INTO previews (photo, name, bytes, taken, rotation, look)
		SELECT id, ?, ?, ?, ?, ? FROM library_photos WHERE hash = ? AND profile = ?`,
		p.name, p.size, taken, rotation, string(look), k.Hash, k.Profile); err != nil {
		return err
	}
	return nil
}

// pairs are the files of a folder that the library knows as previews and
// originals of each other, by path.
//
// Two are one photo when their pictures are (Hashes.picturesOf). Nothing is
// taken away on a likeness: the original takes a preview's place, or keeps it
// out, only when the preview holds nothing it has not (previewOf.stands);
// else both are in, the original shown as far as an edit goes and the
// preview beside it. Either way the original has all that the app knew of
// the photo, whichever of the two came first.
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
	// given are the versions that gave their marks to a photo already, by its
	// hash.
	given map[string][]versionSays
}

// arriving is an original new to the library, whose previews are there, those
// that speak first.
type arriving struct{ previews []libraryPreview }

// add puts lp with those of a: with none that speaks, the first does.
func (a *arriving) add(lp libraryPreview) {
	at := len(a.previews)
	if lp.of.speaks {
		for at > 0 && !a.previews[at-1].of.speaks {
			at--
		}
	}
	a.previews = slices.Insert(a.previews, at, lp)
}

// libraryOriginal is the photo of the library that a new preview is of, and
// what the preview says of it, its look as an edit draws it there. beside:
// the preview comes in too (previewOf.stands).
type libraryOriginal struct {
	Key
	path   string // of its file
	taken  time.Time
	of     previewOf
	beside bool
}

// libraryPreview is a photo of the library that came in as a preview; beside:
// it stays beside its original (previewOf.stands).
type libraryPreview struct {
	Key
	of     previewOf
	beside bool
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
	p := pairs{arriving: map[string]*arriving{}, original: map[string]libraryOriginal{}, says: map[string]Item{}, given: map[string][]versionSays{}}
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
		pair func(v showing, alike bool)
	}
	var matches []match
	add := func(preview, original string, of previewOf, erased, renamed bool, pair func(v showing, alike bool)) {
		matches = append(matches, match{candidate{preview, original, of.apertureMaster, lookOr(of.look), erased, renamed}, of, pair})
	}
	files, previews := newOriginals(), []int{}
	for i, item := range f.Items {
		if item.preview != nil {
			previews = append(previews, i)
		} else {
			files.add(i, sizeOf(item.Path), filepath.Base(item.Path))
		}
	}
	type inLibrary struct {
		libraryPreview
		file string
	}
	var here []inLibrary
	if err := c.previews(profile, func(lp libraryPreview, file string) {
		here = append(here, inLibrary{lp, filepath.Join(root, filepath.FromSlash(file))})
		files.knew(lp.of.apertureMaster)
	}); err != nil {
		return p, err
	}
	for _, m := range f.masters {
		files.knew(m)
	}
	for _, lp := range here {
		pathOf := func(i int) string { return f.Items[i].Path }
		for _, i := range files.of(lp.of.apertureMaster,
			func(i int) bool { return lp.of.is(pathOf(i)) },
			func(i int) bool { return lp.of.dated(pathOf(i)) == sameSecond },
			func(i int) string { hash, _ := hashOf(pathOf(i)); return hash }) {
			path := pathOf(i)
			add(lp.file, path, lp.of, false, lp.of.renamed(path), func(v showing, alike bool) {
				a := p.arriving[path]
				if a == nil {
					a = &arriving{}
					p.arriving[path] = a
				}
				lp := lp.libraryPreview
				lp.of.look, lp.beside = v.look, lp.of.stands(v, alike)
				a.add(lp)
			})
		}
	}
	if len(previews) > 0 {
		type original struct {
			libraryOriginal
			bytes int64
		}
		var photos []original
		known := newOriginals()
		if err := c.knownPhotos(profile, func(k Key, names []string, file string, size int64, taken time.Time) {
			known.add(len(photos), size, names...)
			photos = append(photos, original{libraryOriginal{Key: k, path: filepath.Join(root, filepath.FromSlash(file)), taken: taken}, size})
		}); err != nil {
			return p, err
		}
		known.masters = files.masters
		for _, n := range previews {
			item := f.Items[n]
			for _, i := range known.of(item.preview.apertureMaster,
				func(i int) bool { return item.preview.recorded(photos[i].path, photos[i].bytes, photos[i].taken) },
				func(i int) bool { return photos[i].taken.Equal(item.preview.taken) },
				func(i int) string { return photos[i].Hash }) {
				o := photos[i]
				both := item.preview.sized(o.bytes) && o.taken.Equal(item.preview.taken)
				add(item.Path, o.path, *item.preview, both && !exists(o.path), !slices.Contains(known.names[i], item.preview.name), func(v showing, alike bool) {
					if _, there := p.original[item.Path]; there {
						return
					}
					o := o.libraryOriginal
					o.of, o.beside = *item.preview, item.preview.stands(v, alike)
					o.of.look = v.look
					p.original[item.Path] = o
				})
			}
		}
	}
	candidates := make([]candidate, len(matches))
	for i, m := range matches {
		candidates[i] = m.candidate
	}
	alike := hashes.picturesOf(ctx, candidates, &f.compared, emit)
	if err := ctx.Err(); err != nil {
		return p, err
	}
	one := onePhoto(alike)
	matches = slices.DeleteFunc(matches, func(m match) bool { return !one[originalOf{m.original, m.master}] })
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
		m.pair(v, alike[m.candidate])
	}
	var err error
	if p.given, err = c.givenTo(profile); err != nil {
		return p, err
	}
	// Of one version that two libraries had, one picture stands beside the
	// photo: the first, in the library or here.
	standing := map[string][]versionSays{}
	for _, n := range previews {
		o, paired := p.original[f.Items[n].Path]
		if !paired || !o.beside {
			continue
		}
		g := versionSays{version: f.Items[n].version, adjusted: o.of.adjusted}
		if g.shownBy(p.given[o.Hash], true) || g.shownBy(standing[o.Hash], true) {
			o.beside, o.of.adjusted, o.of.look = false, "", nil
			p.original[f.Items[n].Path] = o
			continue
		}
		standing[o.Hash] = append(standing[o.Hash], g)
	}
	return p, nil
}

// shownBy is whether a version of has, with the very adjustments of g, is
// shown already; itself: g's own is one, in another library.
func (g versionSays) shownBy(has []versionSays, itself bool) bool {
	return g.adjusted != "" && slices.ContainsFunc(has, func(o versionSays) bool { return o.adjusted == g.adjusted && (itself || o.version != g.version) })
}

// previews gives to each the photos of the library, of profile, any with
// none, that came in as previews, and their files below the library.
func (c *Catalog) previews(profile string, each func(lp libraryPreview, file string)) error {
	known, adjustments := `0`, `''`
	for table, of := range map[string]*string{"marks_given": &known, "described": &adjustments} {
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
	rows, err := c.db.Query(`SELECT l.hash, l.profile, l.path, v.name, v.bytes, v.taken, v.rotation, v.look, `+known+`, `+adjustments+`
		FROM previews v JOIN library_photos l ON l.id = v.photo
		WHERE ?1 = '' OR l.profile = ?1 ORDER BY v.photo`, profile)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var lp libraryPreview
		var taken, rotation sql.NullInt64
		var look, file, adjusted string
		var known bool
		if err := rows.Scan(&lp.Hash, &lp.Profile, &file, &lp.of.name, &lp.of.size, &taken, &rotation, &look, &known, &adjusted); err != nil {
			return err
		}
		if taken.Valid {
			lp.of.taken = time.Unix(taken.Int64, 0).UTC()
		}
		if rotation.Valid {
			lp.of.rotation = new(int(rotation.Int64))
		}
		lp.of.app, lp.of.speaks = Aperture, true
		var list []Adjustment
		json.Unmarshal([]byte(adjusted), &list)
		lp.of.adjusted = adjustedOf(list)
		var kept keptLook
		switch {
		case look != "" && json.Unmarshal([]byte(look), &kept) == nil:
			lp.of.app, lp.of.speaks, lp.of.adjusted = cmp.Or(kept.App, Aperture), !kept.Other, cmp.Or(kept.Adjusted, lp.of.adjusted)
			if kept.Look != edit.Whole {
				lp.of.look = &kept.Look
			}
		case lp.of.adjusted != "":
			// One in before this program drew what its app did.
			lp.of.look = &edit.Look{W: 1, H: 1, Partly: true}
		default:
			lp.of.unknown = !known
		}
		each(lp, file)
	}
	return rows.Err()
}

// knownPhotos gives to each the photos of the library, of profile, any with
// none, no previews themselves, in the order they came: each the names its
// content came under, the library's first, its file below the library, its
// bytes and when it was taken, zero not known.
func (c *Catalog) knownPhotos(profile string, each func(k Key, names []string, file string, bytes int64, taken time.Time)) error {
	others := `''`
	if kept, err := hasTable(c.db, "other_names"); err != nil {
		return err
	} else if kept {
		others = `coalesce((SELECT group_concat(n.name, '/') FROM other_names n WHERE n.photo = l.id), '')`
	}
	rows, err := c.db.Query(`SELECT hash, profile, path, name, `+others+`, bytes, taken FROM library_photos l
		WHERE (?1 = '' OR profile = ?1) AND id NOT IN (SELECT photo FROM previews) ORDER BY id`, profile)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k Key
		var name, more, file string
		var bytes int64
		var taken sql.NullInt64
		if err := rows.Scan(&k.Hash, &k.Profile, &file, &name, &more, &bytes, &taken); err != nil {
			return err
		}
		var when time.Time
		if taken.Valid {
			when = time.Unix(taken.Int64, 0).UTC()
		}
		names := []string{name}
		if more != "" {
			names = append(names, strings.Split(more, "/")...)
		}
		each(k, names, file, bytes, when)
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
	if item.Capture.yields(says.Capture) {
		item.Capture = says.Capture
	}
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
// profile, any with none, that are still in it: beside, those that stay
// beside it, and those it replaces, which hold nothing it will not have. One
// of a version that another's picture shows already goes too; one with a
// person's edit that is not the original's, or that cannot be, stays.
func (p pairs) here(catalog *Catalog, root, profile, path, hash string) (beside, replaced []libraryPreview, err error) {
	a := p.arriving[path]
	if a == nil {
		return nil, nil, nil
	}
	var standing []versionSays
	for _, lp := range a.previews {
		if profile != "" && lp.Profile != profile {
			continue
		}
		h, err := Holds(catalog, root, lp.Key)
		if err != nil {
			return nil, nil, err
		}
		if !h.Known || h.Out() || lp.Hash == hash {
			continue // or it is the original's own file (settle)
		}
		look, err := catalog.lookOf(lp.Key)
		if err != nil {
			return nil, nil, err
		}
		own := look != (AppMarks{})
		if !lp.beside && own {
			moves, err := catalog.carryEdit(Key{}, path, lp, nil)
			if err != nil {
				return nil, nil, err
			}
			lp.beside = !lp.of.speaks || !moves
		}
		g := versionSays{version: lp.Hash, adjusted: lp.of.adjusted}
		if of := p.given[lp.Hash]; len(of) > 0 {
			g.version = of[0].version
		}
		// Its own may be said and it not yet beside, in a run that was killed.
		if lp.beside && !own && (g.shownBy(p.given[hash], false) || g.shownBy(standing, true)) {
			lp.beside, lp.of.adjusted, lp.of.look = false, "", nil
		}
		if lp.beside {
			beside, standing = append(beside, lp), append(standing, g)
		} else {
			replaced = append(replaced, lp)
		}
	}
	return beside, replaced, nil
}

// settle has the original into, in the library, which came from the file at
// path, take what its previews there say of it, those in p's: each gives it
// what its app's version said (giveKnown) and what the person did, and stays
// beside it or goes. Each step is as good done twice: a run killed in the
// middle is finished by the next, which finds the original known. fresh: it
// came now. It says whether previews went.
func (p pairs) settle(root string, catalog *Catalog, into Key, path string, fresh bool, opt Options) (replaced bool, err error) {
	if a := p.arriving[path]; a != nil && slices.ContainsFunc(a.previews, func(lp libraryPreview) bool { return lp.Key == into }) {
		// Its preview is the original's very file: it is a photo as any.
		if _, err := catalog.db.Exec(`DELETE FROM previews WHERE photo = (SELECT id FROM library_photos WHERE hash = ? AND profile = ?)`, into.Hash, into.Profile); err != nil {
			return false, err
		}
		photo, err := catalog.Photo(into)
		if err != nil {
			return false, err
		}
		if err := recall(root, catalog, photo, filepath.Base(path), photo.capture(), opt); err != nil {
			return false, err
		}
	}
	beside, gone, err := p.here(catalog, root, opt.Profile, path, into.Hash)
	if err != nil || len(beside)+len(gone) == 0 {
		return false, err
	}
	original, err := catalog.Photo(into)
	if err != nil {
		return false, err
	}
	// Its name is free again once the previews leave it; a stop before that
	// had left it the suffix.
	name := filepath.Base(path)
	if !fresh && unsuffixed(original.Name, name) != name {
		name = ""
	}
	its := original.capture()
	for _, lp := range slices.Concat(gone, beside) {
		d, err := catalog.DescribedOf(lp.Key)
		if err != nil {
			return false, err
		}
		says := Item{Path: path, described: &d, version: lp.Hash, adjusted: lp.of.adjusted}
		if lp.of.speaks {
			says.Marks = lp.of.showOn(Item{Path: path}).Marks.looks()
		}
		// By its version's id, or its own for one in before those were kept.
		if of := p.given[lp.Hash]; len(of) > 0 {
			says.version = of[0].version
		}
		if err := catalog.giveKnown(into, says, root, p.given, opt); err != nil {
			return false, err
		}
		if !lp.beside {
			if _, err := catalog.carryEdit(into, path, lp, p.given[into.Hash]); err != nil {
				return false, err
			}
		}
		// A date the person gave the one is the other's too, and the app's is
		// that of an original whose camera wrote none.
		preview, err := catalog.Photo(lp.Key)
		if err != nil {
			return false, err
		}
		app := Capture{When: preview.Taken, Source: FromApp, clock: true}
		switch {
		case preview.Source == FromGiven && its.Source != FromGiven:
			its = preview.capture()
		case (preview.Source == FromApp || preview.Source.certain()) && its.yields(app):
			its = app
		}
	}
	for _, lp := range beside {
		if err := standBeside(root, catalog, into, lp, its, opt); err != nil {
			return false, err
		}
	}
	if err := replacePreviews(root, catalog, into, gone, opt); err != nil {
		return false, err
	}
	// The original may have come while its preview held the name.
	if original, err = catalog.Photo(into); err != nil {
		return false, err
	}
	return len(gone) > 0, recall(root, catalog, original, name, its, opt)
}

// replacePreviews puts the original into, in the library, in the place of the
// previews of it the library had: it takes their hearts, archive, albums,
// sources, the imports they came with and what phones said of them. The
// previews and their files go.
func replacePreviews(root string, catalog *Catalog, into Key, previews []libraryPreview, opt Options) error {
	if len(previews) == 0 {
		return nil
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
	// The previews' names leave the albums before the original's names
	// come: on a disk that ignores case (macOS, Windows) DSCF7001.jpg holds
	// the name DSCF7001.JPG, and the original would get a suffix.
	in := entries{}
	for _, p := range gone {
		in.leave(root, p, albums)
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

// carrySaid gives the original into what its preview from has in the library:
// the heart, archived, the albums, and the versions that said it.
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
	// One taken away from it stays away.
	if its.on() && !was.on() && was.at == 0 {
		if _, err := marks.give(into, "", was, its); err != nil {
			return err
		}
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
// person made of the preview stays on it. its is the original's date. It is
// a preview until all is done: a run killed before finds it one again.
func standBeside(root string, catalog *Catalog, into Key, lp libraryPreview, its Capture, opt Options) error {
	if err := catalog.inTx(func(tx *sql.Tx) error {
		if err := carrySaid(tx, lp.Key, into); err != nil {
			return err
		}
		heart, err := markIn(tx, Favorite, false)
		if err != nil {
			return err
		}
		was, err := heart.of(lp.Key, "")
		if err != nil || !was.on() {
			return err
		}
		_, err = heart.give(lp.Key, "", was, mark{value: "false", at: time.Now().UnixMilli()})
		return err
	}); err != nil {
		return err
	}
	preview, err := catalog.Photo(lp.Key)
	if err != nil {
		return err
	}
	// Its name says what it is, and its date is its own camera's, or else its
	// original's.
	item := Item{Path: unsuffixed(preview.Name, lp.of.name), beside: lp.of.app}
	if preview.Source.certain() || its.When.IsZero() {
		its = preview.capture()
	} else if its.Source != FromGiven {
		its.Source = FromApp
	}
	if err := recall(root, catalog, preview, item.name(), its, opt); err != nil {
		return err
	}
	_, err = catalog.db.Exec(`DELETE FROM previews WHERE photo = (SELECT id FROM library_photos WHERE hash = ? AND profile = ?)`, lp.Hash, lp.Profile)
	return err
}

// recall has the photo p of the library called name, of the date its, where
// that is free (destination), and its names in its albums with it.
func recall(root string, catalog *Catalog, p Photo, name string, its Capture, opt Options) error {
	albums, _, err := catalog.About(p.Key())
	if err != nil {
		return err
	}
	if (name == "" || name == p.Name) && its.When.Equal(p.Taken) {
		return fileKnownInAlbums(p.Key(), albums, root, catalog, opt)
	}
	entries{}.leave(root, p, albums)
	if err := refile(root, catalog, p.Key(), name, its, opt); err != nil {
		return err
	}
	return fileKnownInAlbums(p.Key(), albums, root, catalog, opt)
}

// unsuffixed is name, a file's in the library, without the suffix it took there
// when another held its name: an app's preview is called as its original,
// original, or as a version of it.
func unsuffixed(name, original string) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	at := strings.LastIndexByte(stem, '-')
	if at < 0 || strings.Trim(stem[at+1:], "0123456789") != "" || strings.EqualFold(stem, strings.TrimSuffix(original, filepath.Ext(original))) {
		return name
	}
	return stem[:at] + ext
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
// the marks, shown as the app did when it speaks, the albums and the words.
func (o libraryOriginal) said(item Item) Item {
	of := Item{Path: o.path, Albums: item.Albums, Marks: item.Marks, described: item.described}
	if o.of.speaks {
		of = o.of.showOn(of)
	}
	of.Capture, of.version, of.adjusted = item.Capture, item.version, o.of.adjusted
	return of
}

// marks are what p says of its version's turn and look.
func (p previewOf) marks() apertureMarks { return apertureMarks{rotation: p.rotation, look: p.look} }
