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
	"math"
	"path/filepath"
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

// is whether the file at path is that original: of its name, and of its
// size, or taken at the same second when the size differs (a raw file
// developed, a photo edited elsewhere). A name alone is no proof: camera
// counters repeat, DSCF0001.JPG on every card.
//
// sized: it is of the very size.
func (m apertureMaster) is(path string) (is, sized bool) {
	if !strings.EqualFold(filepath.Base(path), m.name) {
		return false, false
	}
	if m.sized(sizeOf(path)) {
		return true, true
	}
	when, _, ok := cameraDate(path)
	return ok && !m.taken.IsZero() && when.Equal(m.taken), false
}

// sized is whether a file of bytes is of the original's very size.
func (m apertureMaster) sized(bytes int64) bool { return bytes == m.size }

// aperture3Preview is a preview read in an Aperture 3 library whose
// original is not in it: it comes in when the original is nowhere in the
// folder read (resolveAperture3), as the only copy.
type aperture3Preview struct {
	item   Item
	master apertureMaster
	kept   KeptFile
	marks  apertureMarks
	// film: it is a reference movie, which holds no pictures of its own: it
	// never comes in, with its original or without (Folder.Missing).
	film *movieFacts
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
		if o.managed != "" {
			byPath[o.managed] = o
		}
	}
	// What is counted is what is read: the originals here and the
	// previews of those elsewhere.
	of := len(byPath)
	for _, o := range versions.originals {
		if o.managed == "" {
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
				o.marks.give(&item)
			}
			f.Items = append(f.Items, item)
		case part == "Previews" && !strings.HasPrefix(entry.Name(), "thumb_"):
			o := versions.originals[filepath.Base(filepath.Dir(path))]
			if o == nil || o.trashed || o.managed != "" && exists(filepath.Join(dir, "Masters", filepath.FromSlash(o.managed))) {
				// A version unknown, or its original here: its preview is
				// Aperture's own, kept.
				f.Kept = append(f.Kept, kept)
				return nil
			}
			var film *movieFacts
			if m, ok := movieOf(path); ok && m.elsewhere {
				film = &m
			}
			f.aperture3 = append(f.aperture3, aperture3Preview{
				item: Item{Path: path, Capture: o.capture, Albums: o.albums, Marks: o.marks.marks(),
					preview: &previewOf{o.apertureMaster, o.marks.rotation, o.marks.look, o.marks.version}, described: o.marks.drawn()},
				master: o.apertureMaster, kept: kept, marks: o.marks, film: film,
			})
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
// size or date (apertureMaster.is), and its picture (glances.same). The
// others are kept with the library's files; an original found, given no
// marks, takes those of its version, and its albums. A reference movie is
// kept whatever is found: its original is told by its frame and length
// (movieFacts.filmOf), having no picture to compare, and one nowhere in the
// folder is missing.
func (f *Folder) resolveAperture3(ctx context.Context, hashes Hashes) {
	if len(f.aperture3) == 0 {
		return
	}
	items, others := map[string][]int{}, map[string][]string{}
	for i, item := range f.Items {
		name := strings.ToLower(filepath.Base(item.Path))
		items[name] = append(items[name], i)
	}
	for _, path := range f.Others {
		name := strings.ToLower(filepath.Base(path))
		others[name] = append(others[name], path)
	}
	// Those of its name and size or date, whether of the size, then their
	// pictures, seen at once.
	candidates := make([]map[string]bool, len(f.aperture3))
	var want []sight
	for n, p := range f.aperture3 {
		candidates[n] = map[string]bool{}
		paths := slices.Clone(others[p.master.name])
		for _, i := range items[p.master.name] {
			paths = append(paths, f.Items[i].Path)
		}
		for _, path := range paths {
			if p.film != nil {
				if p.film.filmOf(path, p.master) {
					candidates[n][path] = true
				}
				continue
			}
			if is, sized := p.master.is(path); is {
				candidates[n][path] = sized
				want = append(want, sight{path: p.item.Path}, sightOf(path, p.marks.look))
			}
		}
	}
	seen := hashes.glance(ctx, want, &f.compared, f.emit)
	for n, p := range f.aperture3 {
		is := func(path string) bool {
			sized, matched := candidates[n][path]
			return matched && (p.film != nil || seen.same(sight{path: p.item.Path}, sightOf(path, p.marks.look), sized))
		}
		found := slices.ContainsFunc(others[p.master.name], is)
		for _, i := range items[p.master.name] {
			if !is(f.Items[i].Path) {
				continue
			}
			found = true
			if f.Items[i].Marks == (AppMarks{}) && f.Items[i].later == nil {
				p.marks.give(&f.Items[i])
			}
			for _, album := range p.item.Albums {
				if !slices.Contains(f.Items[i].Albums, album) {
					f.Items[i].Albums = append(f.Items[i].Albums, album)
				}
			}
		}
		if found || p.film != nil {
			f.Kept = append(f.Kept, p.kept)
			if name := filepath.Base(p.item.Path); !found && !slices.Contains(f.Missing, name) {
				f.Missing = append(f.Missing, name)
			}
		} else {
			f.Items = append(f.Items, p.item)
		}
	}
	f.aperture3 = nil
}

// onlyPreview is whether path, an item of f, is the preview of an
// Apple app's library: the only copy of a photo.
func (f Folder) onlyPreview(path string) bool {
	lib, ok := f.appOf(path)
	part, _, _ := strings.Cut(relativeTo(lib.Root, path), "/")
	return ok && lib.App != GoogleTakeout && part == "Previews"
}

// aperture3Versions are an Aperture 3 library's originals by its versions'
// ids, and the database's own id.
type aperture3Versions struct {
	originals map[string]*aperture3Original
	id        string
}

// readAperture3DB reads the database of the Aperture 3 library at dir,
// read only: its originals, with the date of their first dated version and
// the albums and projects of all of them ("Project · Album"). Aperture's
// own albums and folders (Last Import, Trash) are its "magic" ones; a
// version in its Trash is none.
func readAperture3DB(dir string) ([]*aperture3Original, aperture3Versions, error) {
	v := aperture3Versions{originals: map[string]*aperture3Original{}}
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
		v.originals[version.String] = o
		given := apertureVersion{UUID: version.String, Rating: int(rating.Int64), Flagged: flagged.Bool, Original: original.Bool}
		if rotation.Valid {
			given.Rotation = new(int(rotation.Int64))
		}
		if o.marks.add(given); o.marks.version == version.String {
			d := words[id]
			// 0, 0 is where Aperture puts a photo with no place.
			if lat.Valid && lon.Valid && (lat.Float64 != 0 || lon.Float64 != 0) {
				d.Latitude, d.Longitude = &lat.Float64, &lon.Float64
			}
			d.Adjustments = adjustments[version.String]
			o.marks.look, d.Applied = apertureLook(d.Adjustments, float64(width.Int64), float64(height.Int64))
			o.marks.described = &d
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

// apertureLook is how an edit draws a version's adjustments on its file's
// picture of w by h px as its camera wrote it, before its own EXIF
// orientation (apertureMarks.drawnOn turns it upright); nil when there are
// none to; ok is false when one is on that no edit draws as Aperture did.
// Each was measured against Aperture's own previews of a library of 2013:
//
//   - Straighten (inputRotation, degrees anticlockwise) tilts the picture
//     and keeps of it the largest frame of its shape; the edit's tilt goes
//     by half degrees, the nearest is taken.
//   - Crop (inputXOrigin, inputYOrigin, inputWidth, inputHeight) keeps a
//     frame, in px from the bottom left corner of what the tilt drew: the
//     whole tilted picture, past its corners.
//   - Exposure (inputEV) is in stops, the edit's Exposure in quarters of a
//     hundredth of 4 stops; one that also recovers, brightens or sets the
//     black point is another curve.
//   - Black & White (RKChannelMixerOperation of inputType 6) is BlackWhite
//     with its light mixed of inputRValue, inputGValue and inputBValue
//     per cent of the linear R, G and B (29.9, 58.7 and 11.4 in most), not
//     of W's shares.
//
// Its raw decoding is no adjustment: this library develops a raw file its
// own way; nor is one that changes nothing (idle).
func apertureLook(adjustments []Adjustment, w, h float64) (*edit.Look, bool) {
	look, drawn := edit.Whole, false
	look.Aspect = w / h
	// The tilt's sine and cosine, none until a straighten.
	sin, cos := 0.0, 1.0
	cropped := false
	for _, a := range adjustments {
		if !a.On || rawDecoding[a.Name] || a.idle() {
			continue
		}
		drawn = true
		switch a.Name {
		case "RKStraightenCropOperation":
			tilt := a.input("inputRotation")
			if look.Angle = int(math.Round(-2 * tilt)); cropped || look.Angle < -90 || look.Angle > 90 {
				return nil, false
			}
			// The largest frame of the picture's shape the tilt keeps whole.
			sin, cos = math.Abs(math.Sin(tilt*math.Pi/180)), math.Cos(tilt*math.Pi/180)
			k := min(w/(w*cos+h*sin), h/(w*sin+h*cos))
			look.W, look.H = k, k
		case "RKCropOperation":
			x, y, cw, ch := a.input("inputXOrigin"), a.input("inputYOrigin"), a.input("inputWidth"), a.input("inputHeight")
			bw, bh := w*cos+h*sin, w*sin+h*cos
			if !(x >= 0 && y >= 0 && cw > 0 && ch > 0 && x+cw <= bw+0.5 && y+ch <= bh+0.5) {
				return nil, false
			}
			// Its centre from the tilted picture's, along the tilt, onto
			// the picture.
			dx, dy := x+cw/2-bw/2, bh/2-y-ch/2
			s, c := math.Sincos(math.Pi / 360 * float64(look.Angle))
			look.X, look.Y = (c*dx+s*dy)/w, (-s*dx+c*dy)/h
			look.W, look.H = cw/w, ch/h
			cropped = true
		case "RKExposureOperation":
			ev := a.input("inputEV")
			if a.exposesMore() || !(math.Abs(ev) <= 4) {
				return nil, false
			}
			look.Exposure = int(math.Round(25 * ev))
		case "RKChannelMixerOperation":
			look.Mix = [3]float64{a.input("inputRValue") / 100, a.input("inputGValue") / 100, a.input("inputBValue") / 100}
			if a.input("inputType") != 6 || look.Mix == ([3]float64{}) || !(max(math.Abs(look.Mix[0]), math.Abs(look.Mix[1]), math.Abs(look.Mix[2])) <= 2) {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	// A master of no size known: nothing is drawn on it.
	if drawn && !(w > 0 && h > 0) {
		return nil, false
	}
	if !drawn || look == (edit.Look{W: 1, H: 1, Aspect: look.Aspect}) {
		return nil, true
	}
	return &look, true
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
