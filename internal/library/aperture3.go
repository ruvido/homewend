// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/progress"
)

// An Aperture 3 library keeps its records in a database, the originals it
// manages by the day and time of their import, and a preview of each
// version in a folder named by the version's id (measured on two libraries
// of 2013 and 2014):
//
//	<library>.aplibrary/Database/apdb/Library.apdb
//	<library>.aplibrary/Masters/2013/08/15/20130815-130624/DSCF6758.JPG
//	<library>.aplibrary/Previews/2013/08/15/20130815-130624/<version id>/DSCF6758.jpg
//	    and beside it thumb_DSCF6758.jpg, thumb_DSCF6758_face0.jpg
//
// An original may also be referenced: left where it was, on another disk,
// the database keeping its name. Of those two libraries' 26,000 versions,
// most were: their originals are the camera folders beside the libraries.

// aperture3DB is where an Aperture 3 library keeps its records.
func aperture3DB(dir string) string { return filepath.Join(dir, "Database", "apdb", "Library.apdb") }

// aperture3Properties is where it keeps its versions' IPTC fields and the
// names of its places.
func aperture3Properties(dir string) string {
	return filepath.Join(dir, "Database", "apdb", "Properties.apdb")
}

// aperture3Original is an Aperture 3 library's original, as its database
// says: its name, lower case, and its path below Masters when the library
// manages it; with what its versions knew, the date and the albums.
type aperture3Original struct {
	apertureMaster
	managed string
	capture Capture
	albums  []string
	trashed bool // in Aperture's Trash: kept, not a photo
	marks   apertureMarks
}

// apertureMaster is an original as Aperture recorded it: its name, lower
// case, its size in bytes, and when it was taken, on the clock of where
// (zero when not known).
type apertureMaster struct {
	name  string
	size  int64
	taken time.Time
}

// is whether the file at path, of its name (originals), may be that original:
// of its size, or taken at the same second when the size differs (a raw file
// developed, a photo edited elsewhere). A name alone is no proof: camera
// counters repeat, DSCF0001.JPG on every card; and the picture has the last
// word (Hashes.picturesOf). For a file of another name see originals.of.
func (m apertureMaster) is(path string) bool {
	switch m.dated(path) {
	case sameSecond:
		return true
	case another:
		return m.sized(sizeOf(path)) && !isRaw(path)
	}
	return m.sized(sizeOf(path))
}

// renamed is whether the file at path has another name.
func (m apertureMaster) renamed(path string) bool {
	return !strings.EqualFold(filepath.Base(path), m.name)
}

// isRaw is whether path is a raw file, whose size says nothing: a camera's
// are all of one.
func isRaw(path string) bool { return kindOf(path) == "raw" }

// originals are files, by number, that may be an app's originals: by the
// names (lower case) it may know them by, and by size; with the masters the
// app knew (knew), by size.
type originals struct {
	named   map[string][]int
	sized   map[int64][]int
	names   map[int][]string
	masters map[int64][]apertureMaster
}

func newOriginals() originals {
	return originals{map[string][]int{}, map[int64][]int{}, map[int][]string{}, map[int64][]apertureMaster{}}
}

// add puts in the file i, of names and bytes.
func (o originals) add(i int, bytes int64, names ...string) {
	for _, name := range names {
		name = strings.ToLower(name)
		o.named[name], o.names[i] = append(o.named[name], i), append(o.names[i], name)
	}
	o.sized[bytes] = append(o.sized[bytes], i)
}

// knew has the app know m.
func (o originals) knew(m apertureMaster) { o.masters[m.size] = append(o.masters[m.size], m) }

// of are the files that may be m: those of its name that are (apertureMaster.is
// or recorded), of its very size alone when one is: another of the name and
// second is a copy made elsewhere, the app's own preview too. With none, the
// one renamed, an original an app knew twice (secondName): then is of its very
// size and second, a JPEG, whose size tells it from any other, and nothing
// else is or may be: no file of another content (content), no other of the
// app's of that size and second that is not here, unless by one more name of
// that file.
func (o originals) of(m apertureMaster, is, sameTime func(i int) bool, content func(i int) string) []int {
	var out, sized []int
	for _, i := range o.named[m.name] {
		if is(i) {
			out = append(out, i)
			if m.size > 0 && slices.Contains(o.sized[m.size], i) {
				sized = append(sized, i)
			}
		}
	}
	if len(sized) > 0 {
		return sized
	}
	if len(out) > 0 || m.size <= 0 || m.taken.IsZero() {
		return out
	}
	for _, i := range o.sized[m.size] {
		if !sameTime(i) {
			continue
		}
		second := func(name string) bool {
			return slices.ContainsFunc(o.names[i], func(its string) bool { return secondName(name, its) })
		}
		if !second(m.name) || slices.ContainsFunc(o.masters[m.size], func(other apertureMaster) bool {
			return other.name != m.name && len(o.named[other.name]) == 0 && (other.taken.IsZero() || other.taken.Equal(m.taken)) && !second(other.name)
		}) {
			return nil
		}
		out = append(out, i)
	}
	if len(out) > 1 {
		first := content(out[0])
		if first == "" || slices.ContainsFunc(out[1:], func(i int) bool { return content(i) != first }) {
			return nil
		}
	}
	return out
}

// secondName is whether a JPEG called a may be the one called b under another
// name: one of the two as a program that recovers cards names what it finds,
// f and its place, or as a copy made of the other in its folder: by a file
// manager, by a takeout, name(1), or by the library, name-2. The frames of a
// burst are named neither way.
func secondName(a, b string) bool {
	if !isJPEG(a) || !isJPEG(b) {
		return false
	}
	stem := func(name string) string { return strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name))) }
	a, b = stem(a), stem(b)
	copied := func(a, b string) bool { return copySuffix.ReplaceAllString(a, "") == b && a != b }
	return recovered.MatchString(a) != recovered.MatchString(b) || copied(a, b) || copied(b, a)
}

var (
	recovered  = regexp.MustCompile(`^f[0-9]{7,}$`)
	copySuffix = regexp.MustCompile(`( [0-9]+|-[0-9]+| ?\([0-9]+\)| copy( [0-9]+)?)$`)
)

func isJPEG(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".jpg" || ext == ".jpeg"
}

// moment is what the date of a file says beside the original's.
type moment int

const (
	notSaid moment = iota // one of the two is not known
	sameSecond
	another
)

// recorded is is of a photo of the library, of the original's name, as the
// catalog says it: its file, its bytes and when it was taken.
func (m apertureMaster) recorded(path string, bytes int64, taken time.Time) bool {
	return !m.taken.IsZero() && taken.Equal(m.taken) || m.sized(bytes) && !(isRaw(path) && m.dated(path) == another)
}

// dated is whether the file at path was taken when the original was, by what
// its camera wrote.
func (m apertureMaster) dated(path string) moment {
	when, _, ok := cameraDate(path)
	switch {
	case !ok || m.taken.IsZero():
		return notSaid
	case when.Equal(m.taken):
		return sameSecond
	}
	return another
}

// sized is whether a file of bytes is of the original's very size.
func (m apertureMaster) sized(bytes int64) bool { return m.size > 0 && bytes == m.size }

// aperture3Preview is a preview read in an Aperture 3 library whose
// original is not in it, or is shown there otherwise than as its file:
// resolveAperture3 says whether it comes in.
type aperture3Preview struct {
	path string
	kept KeptFile
	of   *aperture3Original
	// marks are what its own version says, of the photo's versions the one
	// this is the picture of.
	marks apertureMarks
	// original: the path of its original in the library's own Masters; ""
	// when that is elsewhere, to be found.
	original string
	// film: it is a reference movie, which holds no pictures of its own: it
	// never comes in, with its original or without (Folder.films).
	film *movieFacts
}

// item is p as a photo of its own. speaks: it is what its original is shown
// as; another version's picture gives it no edit.
func (p aperture3Preview) item(app string, speaks bool) Item {
	m := p.marks
	m.heart, m.rejected = p.of.marks.heart, p.of.marks.rejected
	of := previewOf{apertureMaster: p.of.apertureMaster, rotation: p.marks.rotation, look: p.marks.look, speaks: speaks, app: app, adjusted: m.adjusted()}
	return Item{Path: p.path, Capture: p.of.capture, Albums: p.of.albums, Marks: m.marks(), preview: &of, described: m.drawn(), version: m.saying(), adjusted: of.adjusted}
}

// film is a video an Aperture 3 library knew, of which it has a reference
// movie: how it is known, and what its version says of it.
type film struct {
	facts  movieFacts
	master apertureMaster
	path   string // of the reference movie
	says   Item
}

// readAperture3 adds to f the photos of the Aperture 3 library at dir: the
// originals in its Masters, dated and in their albums as its database
// says, and the previews whose original is outside it, to be resolved
// once the whole folder is read. Every other file of the library is kept,
// as an Aperture 1 or 2 library's are. A database that cannot be read
// leaves the Masters as photos with no record, as a damaged
// ApertureData.xml does an Aperture 1 or 2 library's: one library does
// not stop a disk's import.
func (f *Folder) readAperture3(ctx context.Context, dir string) error {
	originals, versions, err := readAperture3DB(dir)
	if err != nil {
		log.Printf("%s: its records not read, its originals come in with none: %v", dir, err)
		originals, versions = nil, aperture3Versions{}
	}
	app := appleLibraries[filepath.Ext(dir)]
	f.Apps = append(f.Apps, AppLibrary{Root: dir, App: app})
	into := strings.ReplaceAll(strings.ToLower(app), " ", "-") + "/" + filepath.Base(dir) + "-" + versions.id
	byPath := map[string]*aperture3Original{}
	for _, o := range originals {
		f.masters = append(f.masters, o.apertureMaster)
		if o.managed != "" {
			byPath[o.managed] = o
		}
	}
	// What is counted is what is read: the originals here and the
	// previews of those elsewhere.
	of := len(byPath)
	for _, v := range versions.known {
		if v.of.managed == "" {
			of++
		}
	}
	n := 0
	return filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			if path == dir {
				return err
			}
			f.Unreadable++
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		rel := relativeTo(dir, path)
		kept := KeptFile{Path: path, As: into + "/" + rel, Size: sizeOf(path)}
		part, below, _ := strings.Cut(rel, "/")
		switch {
		case !IsMedia(path) || apertureOwn(rel) && part != "Previews" || isSystem(entry.Name()):
			f.Kept = append(f.Kept, kept)
			return nil
		case part == "Masters":
			item := Item{Path: path, Capture: Capture{Source: NoDate}}
			if o := byPath[below]; o != nil {
				if o.trashed {
					f.Kept = append(f.Kept, kept)
					return nil
				}
				item.Capture, item.Albums = o.capture, o.albums
				o.marks.unjudged().give(&item)
			}
			f.Items = append(f.Items, item)
		case part == "Previews" && !strings.HasPrefix(entry.Name(), "thumb_"):
			v := versions.known[filepath.Base(filepath.Dir(path))]
			original := ""
			if v != nil && v.of.managed != "" {
				if original = filepath.Join(dir, "Masters", filepath.FromSlash(v.of.managed)); !exists(original) {
					original = ""
				}
			}
			if v == nil || v.of.trashed || original != "" && v.marks.look == nil {
				// A version unknown, or its original here and shown as it
				// is: its preview is Aperture's own, kept.
				f.Kept = append(f.Kept, kept)
				return nil
			}
			p := aperture3Preview{path: path, kept: kept, of: v.of, marks: v.marks, original: original}
			if m, ok := movieOf(path); ok && m.elsewhere {
				p.film = &m
			}
			f.aperture3 = append(f.aperture3, p)
		default:
			f.Kept = append(f.Kept, kept)
			return nil
		}
		n++
		f.emit.Emit(progress.Event{Stage: progress.Catalog, N: n, Of: max(n, of)})
		return nil
	})
}

// resolveAperture3 takes in, of the previews of the folder's Aperture 3
// libraries, those whose original is nowhere in the folder: in their
// library's Masters or anywhere outside the libraries, by its name and its
// size or date (apertureMaster.is), and its picture (Hashes.picturesOf). An
// original found takes what its version says, the marks and the albums, and
// is shown as an edit draws it (Hashes.asDrawn); its preview is kept with
// the library's files, or comes in beside it when no edit draws what the app
// did (previewOf.stands). Of several versions' previews one speaks: the
// version the app showed, or the first here. A reference movie is kept whatever is found: its
// original is told by its frame and length (movieFacts.filmOf), having no
// picture to compare, and one nowhere in the folder is f.films'.
func (f *Folder) resolveAperture3(ctx context.Context, hashes Hashes) {
	if len(f.aperture3) == 0 {
		return
	}
	// The items, and after them the files that are none.
	files := make([]string, 0, len(f.Items)+len(f.Others))
	for _, item := range f.Items {
		files = append(files, item.Path)
	}
	files = append(files, f.Others...)
	known := newOriginals()
	for i, path := range files {
		known.add(i, sizeOf(path), filepath.Base(path))
	}
	for _, m := range f.masters {
		known.knew(m)
	}
	speaker := map[*aperture3Original]int{}
	for n, p := range f.aperture3 {
		shown := p.marks.version == p.of.marks.version
		// Of an original that is here with nothing to draw, no preview came
		// this far but another version's: it speaks for itself.
		if _, there := speaker[p.of]; shown || !there && p.original == "" {
			speaker[p.of] = n
		}
	}
	speaks := func(n int) bool {
		first, there := speaker[f.aperture3[n].of]
		return there && first == n
	}
	var candidates []candidate
	candidateOf := func(p aperture3Preview, path string) candidate {
		return candidate{preview: p.path, original: path, master: p.of.apertureMaster, look: lookOr(p.marks.look), renamed: p.of.renamed(path)}
	}
	may := make([][]int, len(f.aperture3)) // the files each one's original may be
	for n, p := range f.aperture3 {
		if p.original != "" || p.film != nil {
			may[n] = known.named[p.of.name]
			continue
		}
		may[n] = known.of(p.of.apertureMaster,
			func(i int) bool { return p.of.is(files[i]) },
			func(i int) bool { return p.of.dated(files[i]) == sameSecond },
			func(i int) string { hash, _ := hashOf(files[i]); return hash })
		for _, i := range may[n] {
			candidates = append(candidates, candidateOf(p, files[i]))
		}
	}
	alike := hashes.picturesOf(ctx, candidates, &f.compared, f.emit)
	one := onePhoto(alike)
	// The items each preview's original is, and those to hold it against.
	its := make([][]int, len(f.aperture3))
	found := make([]bool, len(f.aperture3))
	var drawings []drawing
	for n, p := range f.aperture3 {
		is := func(path string) bool {
			switch {
			case p.original != "":
				return path == p.original
			case p.film != nil:
				return p.film.filmOf(path, p.of.apertureMaster)
			}
			return one[originalOf{path, p.of.apertureMaster}]
		}
		found[n] = p.original != ""
		for _, i := range may[n] {
			if !is(files[i]) {
				continue
			}
			found[n] = true
			if i < len(files)-len(f.Others) {
				its[n] = append(its[n], i)
			}
		}
		if len(its[n]) > 0 && speaks(n) && p.film == nil {
			drawings = append(drawings, drawing{p.path, f.Items[its[n][0]].Path, p.marks})
		}
	}
	drawn := hashes.asDrawn(ctx, drawings, &f.compared, f.emit)
	// The pictures beside each photo, by its path: one of each version.
	standing := map[string][]versionSays{}
	var pictures []Item
	for n, p := range f.aperture3 {
		item := p.item(f.appNamed(p.path), speaks(n))
		switch {
		case p.film != nil && !found[n]:
			f.Kept = append(f.Kept, p.kept)
			if item.version != "" {
				f.films = append(f.films, film{facts: *p.film, master: p.of.apertureMaster, path: p.path, says: item})
			}
			continue
		case !found[n]:
			f.Items = append(f.Items, item)
			continue
		}
		beside := false
		if len(its[n]) > 0 {
			first := &f.Items[its[n][0]]
			v, judged := drawn[[2]string{p.path, first.Path}]
			g := versionSays{version: item.version, adjusted: item.adjusted}
			beside = p.film == nil && item.preview.stands(v, p.original != "" || alike[candidateOf(p, first.Path)])
			if beside && g.shownBy(standing[first.Path], true) {
				beside, g.adjusted, judged, v = false, "", true, showing{}
			}
			if beside {
				standing[first.Path] = append(standing[first.Path], g)
				taken, _, _ := cameraDate(first.Path)
				pictures = append(pictures, item.besideIts(f.appNamed(p.path), first.Path, taken))
			}
			marks := p.marks
			marks.heart, marks.rejected = p.of.marks.heart, p.of.marks.rejected
			if judged {
				marks = marks.shownAs(v)
			}
			for _, i := range its[n] {
				f.Items[i].says(marks, item, g.adjusted, p.original != "" && speaks(n))
			}
		}
		if !beside {
			f.Kept = append(f.Kept, p.kept)
		}
	}
	f.Items, f.aperture3 = append(f.Items, pictures...), nil
}

// lookOr is look, or the zero one for none.
func lookOr(look *edit.Look) edit.Look {
	if look == nil {
		return edit.Look{}
	}
	return *look
}

// union is list with those of more it has not.
func union(list, more []string) []string {
	for _, s := range more {
		if !slices.Contains(list, s) {
			list = append(slices.Clip(list), s)
		}
	}
	return list
}

// onlyPreview is whether item, one of f's, is the preview of an Apple app's
// library with no original beside it: the only copy of a photo.
func (f Folder) onlyPreview(item Item) bool {
	lib, ok := f.appOf(item.Path)
	part, _, _ := strings.Cut(relativeTo(lib.Root, item.Path), "/")
	return ok && item.beside == "" && lib.App != GoogleTakeout && part == "Previews"
}

// aperture3Versions are an Aperture 3 library's versions by their ids, and
// the database's own id.
type aperture3Versions struct {
	known map[string]*aperture3Version
	id    string
}

// aperture3Version is a version of an original: its own turn, look and
// words, whatever version the app showed the photo as.
type aperture3Version struct {
	of    *aperture3Original
	marks apertureMarks
}

// readAperture3DB reads the database of the Aperture 3 library at dir,
// read only: its originals, with the date of their first dated version and
// the albums and projects of all of them ("Project · Album"). Aperture's
// own albums and folders (Last Import, Trash) are its "magic" ones; a
// version in its Trash is none.
func readAperture3DB(dir string) ([]*aperture3Original, aperture3Versions, error) {
	v := aperture3Versions{known: map[string]*aperture3Version{}}
	db, err := sql.Open("sqlite", catalogDSN(aperture3DB(dir), "mode=ro&immutable=1"))
	if err != nil {
		return nil, v, err
	}
	defer db.Close()
	var uuid sql.NullString
	if err := db.QueryRow(`SELECT propertyValue FROM RKAdminData WHERE propertyName = 'databaseUuid'`).Scan(&uuid); err != nil && err != sql.ErrNoRows {
		return nil, v, err
	}
	v.id = fmt.Sprintf("%x", sha256.Sum256([]byte(uuid.String)))[:12]
	folders, err := aperture3Folders(db)
	if err != nil {
		return nil, v, err
	}
	albums := map[int64][]string{}
	rows, err := db.Query(`SELECT av.versionId, a.name, a.folderUuid FROM RKAlbumVersion av JOIN RKAlbum a ON a.modelId = av.albumId WHERE a.albumSubclass = 3 AND a.isMagic = 0`)
	if err != nil {
		return nil, v, err
	}
	for rows.Next() {
		var id int64
		var name, folder sql.NullString
		if err := rows.Scan(&id, &name, &folder); err != nil {
			rows.Close()
			return nil, v, err
		}
		if name := albumName(name.String); name != "" {
			if in := folders[folder.String]; in != "" {
				name = in + " · " + name
			}
			albums[id] = append(albums[id], name)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, v, err
	}
	adjustments, err := aperture3Adjustments(db)
	if err != nil {
		// Its adjustments are not worth its dates and albums.
		log.Printf("%s: its adjustments not read: %v", dir, err)
	}
	words, err := aperture3Words(db, dir)
	if err != nil {
		log.Printf("%s: its keywords, captions and places not read: %v", dir, err)
	}
	// Where it was taken, of a library that keeps it.
	place := `NULL, NULL`
	var located bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM pragma_table_info('RKVersion') WHERE name = 'exifLatitude')`).Scan(&located); err != nil {
		return nil, v, err
	}
	if located {
		place = `v.exifLatitude, v.exifLongitude`
	}
	rows, err = db.Query(`SELECT v.modelId, v.uuid, v.projectUuid, v.imageDate, v.imageTimeZoneName, v.isInTrash,
		v.mainRating, v.isFlagged, v.rotation, v.isOriginal, v.masterWidth, v.masterHeight,
		m.uuid, m.fileName, m.imagePath, m.fileIsReference, m.fileSize, m.imageDate,
		` + place + `
		FROM RKVersion v JOIN RKMaster m ON m.uuid = v.masterUuid
		ORDER BY v.isOriginal DESC, v.versionNumber`)
	if err != nil {
		return nil, v, err
	}
	defer rows.Close()
	byMaster := map[string]*aperture3Original{}
	var originals []*aperture3Original
	zones := map[string]*time.Location{}
	for rows.Next() {
		var id int64
		var version, project, zone, master, name, path sql.NullString
		var date, taken, lat, lon sql.NullFloat64
		var trashed, referenced, flagged, original sql.NullBool
		var rating, rotation, width, height, size sql.NullInt64
		if err := rows.Scan(&id, &version, &project, &date, &zone, &trashed,
			&rating, &flagged, &rotation, &original, &width, &height,
			&master, &name, &path, &referenced, &size, &taken, &lat, &lon); err != nil {
			return nil, v, err
		}
		o := byMaster[master.String]
		if o == nil {
			// Trashed until a version of it is not.
			o = &aperture3Original{apertureMaster: apertureMaster{name: strings.ToLower(name.String), size: size.Int64}, capture: Capture{Source: NoDate}, trashed: true}
			// Its own date, on the clock of its first version's zone: the
			// camera's, as the file says it.
			if c := apertureDate(apertureVersion{Date: cocoaTime(taken.Float64), Zone: zone.String}, zones); taken.Valid && c.clock {
				o.taken = c.When
			}
			if !referenced.Bool {
				o.managed = filepath.ToSlash(path.String)
			}
			byMaster[master.String] = o
			originals = append(originals, o)
		}
		if trashed.Bool {
			continue
		}
		o.trashed = false
		given := apertureVersion{UUID: version.String, Rating: int(rating.Int64), Flagged: flagged.Bool, Original: original.Bool}
		if rotation.Valid {
			given.Rotation = new(int(rotation.Int64))
		}
		d := words[id]
		// 0, 0 is where Aperture puts a photo with no place.
		if lat.Valid && lon.Valid && (lat.Float64 != 0 || lon.Float64 != 0) {
			d.Latitude, d.Longitude = &lat.Float64, &lon.Float64
		}
		d.Adjustments = adjustments[version.String]
		own := apertureMarks{rotation: given.Rotation, version: version.String, described: &d,
			look: apertureLook(d.Adjustments, float64(width.Int64), float64(height.Int64))}
		v.known[version.String] = &aperture3Version{o, own}
		if o.marks.add(given); o.marks.version == version.String {
			o.marks.look, o.marks.described = own.look, own.described
		}
		if when := cocoaTime(date.Float64); o.capture.Source == NoDate && date.Valid && when.After(cocoaZero) {
			o.capture = apertureDate(apertureVersion{Date: when, Zone: zone.String}, zones)
		}
		for _, name := range append(albums[id], folders[project.String]) {
			if name != "" && !slices.Contains(o.albums, name) {
				o.albums = append(o.albums, name)
			}
		}
	}
	return originals, v, rows.Err()
}

// cocoaTime is a date as Apple's databases keep it, seconds from cocoaZero.
func cocoaTime(seconds float64) time.Time {
	return cocoaZero.Add(time.Duration(seconds * float64(time.Second)))
}

// aperture3Folders are the names of an Aperture 3 library's projects and
// the folders they are in, by id: each under its folder ("Trip · Day one").
func aperture3Folders(db *sql.DB) (map[string]string, error) {
	rows, err := db.Query(`SELECT uuid, name, parentFolderUuid FROM RKFolder WHERE isMagic = 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type folder struct{ name, parent string }
	byID := map[string]folder{}
	for rows.Next() {
		var id, name, parent sql.NullString
		if err := rows.Scan(&id, &name, &parent); err != nil {
			return nil, err
		}
		byID[id.String] = folder{albumName(name.String), parent.String}
	}
	names := map[string]string{}
	for id, f := range byID {
		name := f.name
		for depth, up := 0, byID[f.parent]; up.name != "" && depth < 16; depth, up = depth+1, byID[up.parent] {
			name = up.name + " · " + name
		}
		names[id] = name
	}
	return names, rows.Err()
}

// aperture3Adjustments are the adjustments of an Aperture 3 library's
// versions, by the version's id, in Aperture's order, each with its
// settings: those off too, which Aperture keeps to turn back on.
func aperture3Adjustments(db *sql.DB) (map[string][]Adjustment, error) {
	rows, err := db.Query(`SELECT versionUuid, name, isEnabled, data FROM RKImageAdjustment ORDER BY versionUuid, adjIndex`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Adjustment{}
	for rows.Next() {
		var version, name sql.NullString
		var on sql.NullBool
		var data []byte
		if err := rows.Scan(&version, &name, &on, &data); err != nil {
			return nil, err
		}
		a := Adjustment{Name: name.String, On: on.Bool}
		if archive, root, ok := unarchive(data); ok {
			a.Inputs, _ = archive.value(root["inputKeys"], 0).(map[string]any)
		}
		out[version.String] = append(out[version.String], a)
	}
	return out, rows.Err()
}

// aperture3Words are the keywords, title, caption, other IPTC fields and
// places of an Aperture 3 library's versions, by the version's row: the
// keywords and places in its records, the fields and the places' names
// beside them (aperture3Properties), which an older library may lack.
func aperture3Words(db *sql.DB, dir string) (map[int64]Described, error) {
	out := map[int64]Described{}
	rows, err := db.Query(`SELECT kv.versionId, k.name FROM RKKeywordForVersion kv JOIN RKKeyword k ON k.modelId = kv.keywordId ORDER BY kv.versionId, k.name`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id int64
		var name sql.NullString
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return out, err
		}
		if d := out[id]; name.String != "" {
			d.Keywords = append(d.Keywords, name.String)
			out[id] = d
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	if !exists(aperture3Properties(dir)) {
		return out, nil
	}
	props, err := sql.Open("sqlite", catalogDSN(aperture3Properties(dir), "mode=ro&immutable=1"))
	if err != nil {
		return out, err
	}
	defer props.Close()
	rows, err = props.Query(`SELECT p.versionId, p.propertyKey, s.stringProperty FROM RKIptcProperty p JOIN RKUniqueString s ON s.modelId = p.stringId`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id int64
		var key, value sql.NullString
		if err := rows.Scan(&id, &key, &value); err != nil {
			rows.Close()
			return out, err
		}
		if value.String == "" {
			continue
		}
		d := out[id]
		d.addIPTC(key.String, value.String)
		out[id] = d
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	names := map[int64]string{}
	kinds := map[int64]int64{}
	rows, err = props.Query(`SELECT modelId, defaultName, type FROM RKPlace`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id int64
		var name sql.NullString
		var kind sql.NullInt64
		if err := rows.Scan(&id, &name, &kind); err != nil {
			rows.Close()
			return out, err
		}
		names[id], kinds[id] = name.String, kind.Int64
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows, err = db.Query(`SELECT versionId, placeId FROM RKPlaceForVersion`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	places := map[int64][]int64{}
	for rows.Next() {
		var id, place int64
		if err := rows.Scan(&id, &place); err != nil {
			return out, err
		}
		places[id] = append(places[id], place)
	}
	for id, in := range places {
		// The smallest place first: a city before its country.
		slices.SortFunc(in, func(a, b int64) int { return int(kinds[b] - kinds[a]) })
		var parts []string
		for _, p := range in {
			if names[p] != "" {
				parts = append(parts, names[p])
			}
		}
		d := out[id]
		d.Place = strings.Join(parts, ", ")
		out[id] = d
	}
	return out, rows.Err()
}

// drawn is what the version says, of its preview: Aperture drew its
// adjustments in it.
func (m apertureMarks) drawn() *Described {
	if m.described == nil {
		return nil
	}
	d := *m.described
	d.Applied = true
	return &d
}
