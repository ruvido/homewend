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

	"howett.net/plist"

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
func (m apertureMaster) is(path string) bool {
	if !strings.EqualFold(filepath.Base(path), m.name) {
		return false
	}
	if sizeOf(path) == m.size {
		return true
	}
	when, _, ok := cameraDate(path)
	return ok && !m.taken.IsZero() && when.Equal(m.taken)
}

// aperture3Preview is a preview read in an Aperture 3 library whose
// original is not in it: it comes in when the original is nowhere in the
// folder read (resolveAperture3), as the only copy.
type aperture3Preview struct {
	item   Item
	master apertureMaster
	kept   KeptFile
	marks  apertureMarks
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
	f.Apps = append(f.Apps, AppLibrary{Root: dir, App: Aperture})
	into := "aperture/" + filepath.Base(dir) + "-" + versions.id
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
			f.aperture3 = append(f.aperture3, aperture3Preview{
				item: Item{Path: path, Capture: o.capture, Albums: o.albums, Marks: o.marks.marks(),
					preview: &previewOf{o.apertureMaster, o.marks.rotation, o.marks.crop}},
				master: o.apertureMaster, kept: kept, marks: o.marks,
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
// size or date (apertureMaster.is). The others are kept with the library's
// files; an original found, given no marks, takes those of its version.
func (f *Folder) resolveAperture3() {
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
	for _, p := range f.aperture3 {
		found := slices.ContainsFunc(others[p.master.name], p.master.is)
		for _, i := range items[p.master.name] {
			if !p.master.is(f.Items[i].Path) {
				continue
			}
			found = true
			if f.Items[i].Marks == (AppMarks{}) && f.Items[i].later == nil {
				p.marks.give(&f.Items[i])
			}
		}
		if found {
			f.Kept = append(f.Kept, p.kept)
		} else {
			f.Items = append(f.Items, p.item)
		}
	}
	f.aperture3 = nil
}

// onlyPreview is whether path, an item of f, is an Aperture library's
// preview: the only copy of a photo.
func (f Folder) onlyPreview(path string) bool {
	lib, ok := f.appOf(path)
	part, _, _ := strings.Cut(relativeTo(lib.Root, path), "/")
	return ok && lib.App == Aperture && part == "Previews"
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
	crops, err := aperture3Crops(db)
	if err != nil {
		// Its crops are not worth its dates and albums.
		log.Printf("%s: its crops not read: %v", dir, err)
	}
	rows, err = db.Query(`SELECT v.modelId, v.uuid, v.projectUuid, v.imageDate, v.imageTimeZoneName, v.isInTrash,
		v.mainRating, v.isFlagged, v.rotation, v.isOriginal, v.masterWidth, v.masterHeight,
		m.uuid, m.fileName, m.imagePath, m.fileIsReference, m.fileSize, m.imageDate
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
		var date, taken sql.NullFloat64
		var trashed, referenced, flagged, original sql.NullBool
		var rating, rotation, width, height, size sql.NullInt64
		if err := rows.Scan(&id, &version, &project, &date, &zone, &trashed,
			&rating, &flagged, &rotation, &original, &width, &height,
			&master, &name, &path, &referenced, &size, &taken); err != nil {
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
		if o.marks.add(given); o.marks.version == version.String && crops[version.String] != nil {
			o.marks.crop = aperture3Crop(crops[version.String], float64(width.Int64), float64(height.Int64))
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

// aperture3Crops are the crops of an Aperture 3 library's versions whose
// only adjustment is a crop, by the version's id: the one this library
// draws as Aperture did. Its raw decoding is no adjustment: this library
// develops a raw file its own way.
func aperture3Crops(db *sql.DB) (map[string][]byte, error) {
	rows, err := db.Query(`SELECT versionUuid, name, data FROM RKImageAdjustment WHERE isEnabled = 1 AND name <> 'RKRawDecodeOperation'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	crops, others := map[string][]byte{}, map[string]bool{}
	for rows.Next() {
		var version, name sql.NullString
		var data []byte
		if err := rows.Scan(&version, &name, &data); err != nil {
			return nil, err
		}
		if name.String == "RKCropOperation" && crops[version.String] == nil {
			crops[version.String] = data
		} else {
			others[version.String] = true
		}
	}
	for version := range others {
		delete(crops, version)
	}
	return crops, rows.Err()
}

// aperture3Crop is the frame an Aperture 3 crop keeps of a picture of w by
// h px, x0, y0, x1, y1 in shares from its top left corner; nil when it is
// not read, or not on the picture. Aperture keeps it as an archived
// dictionary of its inputs, in px from the bottom left corner (measured
// against its previews).
func aperture3Crop(data []byte, w, h float64) *[4]float64 {
	var archive struct {
		Objects []any                `plist:"$objects"`
		Top     map[string]plist.UID `plist:"$top"`
	}
	if _, err := plist.Unmarshal(data, &archive); err != nil {
		return nil
	}
	at := func(v any) any {
		if u, ok := v.(plist.UID); ok && int(u) < len(archive.Objects) {
			return archive.Objects[u]
		}
		return v
	}
	dict := func(v any) map[string]any {
		d, _ := at(v).(map[string]any)
		keys, _ := d["NS.keys"].([]any)
		values, _ := d["NS.objects"].([]any)
		out := map[string]any{}
		for i := range min(len(keys), len(values)) {
			if k, ok := at(keys[i]).(string); ok {
				out[k] = at(values[i])
			}
		}
		return out
	}
	in := dict(dict(archive.Top["root"])["inputKeys"])
	num := func(key string) float64 {
		switch n := in[key].(type) {
		case float64:
			return n
		case uint64:
			return float64(n)
		case int64:
			return float64(n)
		}
		return math.NaN()
	}
	x, y, cw, ch := num("inputXOrigin"), num("inputYOrigin"), num("inputWidth"), num("inputHeight")
	if !(x >= 0 && y >= 0 && cw > 0 && ch > 0 && x+cw <= w && y+ch <= h) {
		return nil
	}
	return &[4]float64{x / w, (h - y - ch) / h, (x + cw) / w, (h - y) / h}
}
