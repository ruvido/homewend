// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	// The zones the photos were taken in, wherever homewend runs: Windows
	// has no zone database of its own.
	_ "time/tzdata"

	"howett.net/plist"

	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/progress"
)

// Aperture is the app whose libraries readAperture reads.
const Aperture = "Aperture"

// An Aperture 1 or 2 library keeps each photo in a folder of its own, inside
// a project, itself perhaps inside folders:
//
//	<library>.aplibrary/<project>.approject/<date>.apimportgroup/<photo>/
//	    the original file, Info.apmaster, OriginalVersionInfo.apversion,
//	    Version-N.apversion, Thumbnails/, Previews/
//
// and its albums in ApertureData.xml, each listing the versions it holds.
// Every one of these files is a property list. Aperture 3 keeps them in a
// database instead (aperture3.go).

// apertureData is what ApertureData.xml says that a photo's folder does not:
// the albums, the projects and folders by name.
type apertureData struct {
	Albums []apertureAlbum `plist:"List of Albums"`
}

type apertureAlbum struct {
	ID     int      `plist:"AlbumId"`
	UUID   string   `plist:"uuid"`
	Name   string   `plist:"AlbumName"`
	Type   string   `plist:"Album Type"`
	Parent int      `plist:"Parent"`
	Keys   []string `plist:"KeyList"`
}

// apertureVersion is what a version's file says of it. Aperture 2 and 3
// write the same keys (read on a library of each); Aperture 2 has no flag.
// A file without them gives a photo no marks.
type apertureVersion struct {
	UUID    string    `plist:"uuid"`
	Project string    `plist:"projectUuid"`
	Date    time.Time `plist:"imageDate"`
	Zone    string    `plist:"imageTimeZoneName"`
	// Stars, -1 rejected; flagged; shown turned, clockwise degrees that count
	// the file's own orientation, nil when not said; the original's own
	// version, which Aperture does not show.
	Rating   int  `plist:"mainRating"`
	Flagged  bool `plist:"isFlagged"`
	Rotation *int `plist:"rotation"`
	Original bool `plist:"-"`
	// described: its keywords, IPTC fields, place and adjustments, nil
	// when it has none.
	described *Described
}

// apertureWords are the keys of a version's file read for its Described,
// below its top: whole dictionaries and arrays.
type apertureWords struct {
	Keywords    []string         `plist:"keywords"`
	IPTC        map[string]any   `plist:"iptcProperties"`
	EXIF        map[string]any   `plist:"exifProperties"`
	Adjustments []map[string]any `plist:"RKImageAdjustments"`
}

// describedOf is what w says of a version: its keywords, those in its
// IPTC fields too; its title, caption and other IPTC fields; where it was
// taken, from its EXIF; and its adjustments, each its operation's name
// and settings. The rest of its EXIF is the file's own.
func (w apertureWords) describedOf() *Described {
	d := Described{Keywords: w.Keywords}
	for key, v := range w.IPTC {
		d.addIPTC(key, v)
	}
	lat, latOK := w.EXIF["Latitude"].(float64)
	lon, lonOK := w.EXIF["Longitude"].(float64)
	if latOK && lonOK && (lat != 0 || lon != 0) {
		d.Latitude, d.Longitude = &lat, &lon
	}
	for _, a := range w.Adjustments {
		op, ok := a["imageOperationDictionary"].(map[string]any)
		if !ok {
			op = a // of a form not known: kept as it is
		}
		name, _ := op["RKImageOperationName"].(string)
		inputs := map[string]any{}
		for k, v := range op {
			if k != "RKImageOperationName" {
				inputs[k] = v
			}
		}
		d.Adjustments = append(d.Adjustments, Adjustment{Name: name, On: true, Inputs: inputs})
	}
	if d.Empty() {
		return nil
	}
	return &d
}

// apertureMarks is what the versions of a photo say a person set on it.
type apertureMarks struct {
	heart, rejected bool
	// The rotation of the version the photo is shown as, its id, and its
	// adjustments as an edit draws them, nil when there are none to draw
	// or one is not drawn.
	rotation *int
	version  string
	look     *edit.Look
	seen     bool // version is not the original's own
	// described: what that version says beyond its marks.
	described *Described
}

// add is v's: a heart for three stars or more or a flag, as any version
// has it, rejected as any is; shown as the first version a person saw, or
// else as the original's.
func (m *apertureMarks) add(v apertureVersion) {
	m.heart = m.heart || v.Rating >= 3 || v.Flagged
	m.rejected = m.rejected || v.Rating < 0
	if !m.seen && v.Rotation != nil {
		m.rotation, m.version, m.look, m.seen, m.described = v.Rotation, v.UUID, nil, !v.Original, v.described
	}
}

// marks are the heart, and archived for a photo rejected and given no
// heart: what a preview of it, which Aperture drew turned and cropped,
// takes.
func (m apertureMarks) marks() AppMarks {
	return AppMarks{Favorite: m.heart, Archived: m.rejected && !m.heart}
}

// adjusted tells its version's adjustments (adjustedOf).
func (m apertureMarks) adjusted() string {
	if m.described == nil {
		return ""
	}
	return adjustedOf(m.described.Adjustments)
}

// saying is the id of m's version with what it says: a library made from
// another has the same ids, and since then its own hearts and edits; so has
// one library brought in again after more work in its app.
func (m apertureMarks) saying() string {
	if m.version == "" {
		return ""
	}
	rotation := 0
	if m.rotation != nil {
		rotation = *m.rotation
	}
	return fmt.Sprintf("%s#%.8x", m.version, sha256.Sum256(fmt.Append(nil, m.heart, m.rejected, rotation, m.adjusted())))
}

// give gives item, the photo's own file, its marks, what its version says
// and its turn and adjustments, read when the file is.
func (m apertureMarks) give(item *Item) {
	item.Marks, item.version, item.adjusted = m.marks(), m.saying(), m.adjusted()
	if m.described != nil {
		d := *m.described
		item.described = &d
	}
	if m.rotation == nil || *m.rotation%90 != 0 {
		m.notDrawn(item)
		return
	}
	item.later = func(item Item) Item {
		look, turn, ok := m.drawnOn(item.Path)
		if !ok {
			m.notDrawn(&item)
			return item
		}
		item.Marks.Turn = turn
		if look == nil {
			return item
		}
		out, err := edit.Onto("{}", *look, turn)
		if err != nil {
			m.notDrawn(&item)
			return item
		}
		item.Marks.Edit, item.Marks.Turn = out, 0
		return item
	}
}

// unjudged is m before its look was held against the app's own picture, or
// with none to hold it against: only its frame and its turn are drawn, and
// the rest is kept for later.
func (m apertureMarks) unjudged() apertureMarks {
	whole := m.look == nil || !m.look.Tuned() && !m.look.Partly
	if m.look != nil {
		m.look = framing(*m.look)
	}
	m = m.shownAs(showing{look: m.look})
	if m.described != nil {
		m.described.Applied = whole
	}
	return m
}

// shownAs is m as v says it shows on its original: with the look an edit
// draws there, and nothing left undrawn, the app's own picture beside it.
func (m apertureMarks) shownAs(v showing) apertureMarks {
	m.look = v.look
	if m.described != nil {
		d := *m.described
		d.Applied = true
		m.described = &d
	}
	return m
}

// notDrawn says of item that its adjustments are not drawn, when it has
// some to draw.
func (m apertureMarks) notDrawn(item *Item) {
	if m.look != nil && item.described != nil {
		d := *item.described
		d.Applied = false
		item.described = &d
	}
}

// drawnOn is the look of m's version as an edit draws it on the file at
// path, upright by the file's own EXIF orientation (nil when there is
// none to draw), and the quarter turns anticlockwise that show the file as
// Aperture did. Aperture's rotation counts that orientation, and its
// adjustments are of the picture as the camera wrote it, before it: a
// crop's frame of a photo shown upright is as long as the sensor, measured
// on a library of 2013. Not ok with no rotation, or a file mirrored,
// Aperture's turn of which is not known.
func (m apertureMarks) drawnOn(path string) (look *edit.Look, turn int, ok bool) {
	if m.rotation == nil || *m.rotation%90 != 0 {
		return nil, 0, false
	}
	upright, ok := map[int]int{1: 0, 6: 1, 3: 2, 8: 3}[Orientation(path)] // quarters clockwise
	if !ok {
		return nil, 0, false
	}
	turn = ((upright-*m.rotation/90)%4 + 4) % 4
	if m.look != nil {
		l := m.look.Turned(upright)
		look = &l
	}
	return look, turn, true
}

// The kinds of ApertureData.xml's albums, as Aperture 1.5 writes them: those
// a person made, and the projects and folders that name them. The others are
// the app's own (the library's smart albums by rating or by year, its top).
const (
	apAlbum   = "1"
	apSmart   = "2"
	apProject = "4"
	apFolder  = "6"
	apFolder2 = "7"
	apBook    = "8"
	apWeb     = "9"
)

// apertureReader is the reader of dir when it is an Aperture library, nil
// when it is none: of Aperture 3, known by its database; of Aperture 1 or
// 2, by its photos in projects at its top or in its folders, and its albums
// beside them. iPhoto from 9.3 and Photos 1 keep theirs in the same
// database as Aperture 3, and are read as it is.
func (f *Folder) apertureReader(dir string) func(context.Context, string) error {
	if _, apple := appleLibraries[filepath.Ext(dir)]; apple && exists(aperture3DB(dir)) {
		return f.readAperture3
	}
	if isAperture12(dir) {
		return f.readAperture
	}
	return nil
}

// isAperture12 is whether dir is an Aperture 1 or 2 library.
func isAperture12(dir string) bool {
	if !exists(filepath.Join(dir, "ApertureData.xml")) {
		return false
	}
	found := false
	filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		switch {
		case err != nil || !e.IsDir():
			return nil
		case strings.HasSuffix(e.Name(), ".approject"):
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// readAperture adds to f the photos of the Aperture 1 or 2 library at dir, as
// items that carry what Aperture knew of them: the date it kept, for a photo
// whose camera wrote none, and the albums and project it is in. Every other
// file of it — its records, its previews and thumbnails, its hidden files —
// is kept beside the photos (Folder.Kept), never taken for a photo; only the
// caches it makes again are left. A file Aperture referenced from its own
// folder comes in as a photo, with no record.
func (f *Folder) readAperture(ctx context.Context, dir string) error {
	f.Apps = append(f.Apps, AppLibrary{Root: dir, App: Aperture})
	albums := apertureAlbums(filepath.Join(dir, "ApertureData.xml"))
	into := apertureKept(dir)
	zones := map[string]*time.Location{}
	// Its records are minutes to read from a cold disk: counted first by
	// their names alone, they are said N of Of as they are read.
	of := 0
	if err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err == nil && !entry.IsDir() && apertureMedia(path, relativeTo(dir, path)) {
			of++
		}
		return nil
	}); err != nil {
		return err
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
		photo := filepath.Dir(path)
		if !apertureMedia(path, rel) {
			if slices.Contains(apertureCaches, strings.ToLower(filepath.Ext(path))) {
				f.Others = append(f.Others, path)
			} else {
				f.Kept = append(f.Kept, KeptFile{Path: path, As: into + "/" + rel, Size: sizeOf(path)})
			}
			return nil
		}
		item := Item{Path: path, Capture: Capture{Source: NoDate}}
		var marks apertureMarks
		for _, v := range apertureVersions(photo) {
			marks.add(v)
			if item.Capture.Source == NoDate && v.Date.After(cocoaZero) {
				item.Capture = apertureDate(v, zones)
			}
			for _, name := range slices.Concat(albums[v.UUID], albums[v.Project]) {
				if !slices.Contains(item.Albums, name) {
					item.Albums = append(item.Albums, name)
				}
			}
		}
		marks.give(&item)
		f.Items = append(f.Items, item)
		n++
		f.emit.Emit(progress.Event{Stage: progress.Catalog, N: n, Of: max(n, of)})
		return nil
	})
}

// apertureMedia is whether path, rel below an Aperture library, is one of
// its photos: what the count before its read and the read both take.
func apertureMedia(path, rel string) bool {
	return IsMedia(path) && !apertureOwn(rel)
}

// apertureOwn is whether rel, below an Aperture library, is a file of
// Aperture's own though a picture: a preview or a thumbnail it drew, or in
// a hidden folder.
func apertureOwn(rel string) bool {
	parts := strings.Split(rel, "/")
	for _, dir := range parts[:len(parts)-1] {
		if dir == "Previews" || dir == "Thumbnails" || isSystem(dir) {
			return true
		}
	}
	return isSystem(parts[len(parts)-1])
}

// cocoaZero is the first instant of 2001 in UTC, where Apple's dates count
// from: a date there is one never set.
var cocoaZero = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

// apertureDate is a version's date as a clock: Aperture keeps the instant
// and the zone of where it was taken. With no zone it knows, the instant is
// moved into the library's zone when filed (Capture.Local). zones keeps the
// zones read: a library of ten thousand photos has a handful.
func apertureDate(v apertureVersion, zones map[string]*time.Location) Capture {
	c := Capture{When: v.Date.UTC(), Source: FromApp}
	zone, ok := zones[v.Zone]
	if !ok {
		zone, _ = time.LoadLocation(v.Zone)
		zones[v.Zone] = zone
	}
	if v.Zone != "" && zone != nil {
		c.When, c.clock = asClock(v.Date.In(zone)), true
	}
	return c
}

// apertureVersions are the versions of the photo in folder, the original
// first: its date is the one the others were made from.
func apertureVersions(folder string) []apertureVersion {
	names, _ := filepath.Glob(filepath.Join(folder, "*.apversion"))
	slices.SortFunc(names, func(a, b string) int {
		return strings.Compare(versionRank(a), versionRank(b))
	})
	var versions []apertureVersion
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		if v, ok := apertureVersionOf(data); ok {
			// Its file says it, whatever keys it has.
			v.Original = versionRank(name) == ""
			versions = append(versions, v)
		}
	}
	return versions
}

// apertureVersionOf reads the keys a version's file is read for. A library
// holds one file per version, each mostly its picture's EXIF and edits:
// decoding them whole took most of the time of reading a library of ten
// thousand photos, so the XML ones Aperture 1 and 2 write are scanned for
// the top dictionary's keys only. Any other form is decoded whole.
func apertureVersionOf(data []byte) (apertureVersion, bool) {
	var v apertureVersion
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("<?xml")) {
		var w apertureWords
		if _, err := plist.Unmarshal(data, &v); err != nil {
			return v, false
		}
		if _, err := plist.Unmarshal(data, &w); err == nil {
			v.described = w.describedOf()
		}
		return v, true
	}
	// The few keys read below the top, each read whole where it is.
	var w apertureWords
	words := map[string]any{"keywords": &w.Keywords, "iptcProperties": &w.IPTC, "exifProperties": &w.EXIF, "RKImageAdjustments": &w.Adjustments}
	var from []byte
	depth, key := 0, ""
	for rest := data; ; {
		open := bytes.IndexByte(rest, '<')
		if open < 0 {
			v.described = w.describedOf()
			return v, depth == 0
		}
		end := bytes.IndexByte(rest[open:], '>')
		if end < 0 {
			return v, false
		}
		tag := string(rest[open+1 : open+end])
		at := rest[open:]
		rest = rest[open+end+1:]
		if depth == 1 && (tag == "true/" || tag == "false/") {
			if key == "isFlagged" {
				v.Flagged = tag == "true/"
			}
			key = ""
			continue
		}
		if strings.HasSuffix(tag, "/") || strings.HasPrefix(tag, "?") || strings.HasPrefix(tag, "!") {
			continue
		}
		switch tag {
		case "dict", "array":
			if depth == 1 && words[key] != nil {
				from = at
			}
			depth++
			continue
		case "/dict", "/array":
			if depth--; depth == 1 && from != nil {
				// The EXIF is read for where it was taken alone. A value
				// that does not read is none: the rest still is.
				if value := from[:len(from)-len(rest)]; key != "exifProperties" || bytes.Contains(value, []byte("<key>Latitude</key>")) {
					plist.Unmarshal([]byte(`<plist version="1.0">`+string(value)+`</plist>`), words[key])
				}
				from, key = nil, ""
			}
			continue
		}
		if depth != 1 || strings.HasPrefix(tag, "/") {
			continue
		}
		next := bytes.IndexByte(rest, '<')
		if next < 0 {
			return v, false
		}
		text := html.UnescapeString(string(rest[:next]))
		if tag == "key" {
			key = text
			continue
		}
		switch key {
		case "uuid":
			v.UUID = text
		case "projectUuid":
			v.Project = text
		case "imageTimeZoneName":
			v.Zone = text
		case "imageDate":
			if t, err := time.Parse(time.RFC3339, text); err == nil {
				v.Date = t
			}
		case "mainRating":
			v.Rating, _ = strconv.Atoi(strings.TrimSpace(text))
		case "rotation":
			if n, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
				v.Rotation = &n
			}
		}
		key = ""
	}
}

func versionRank(path string) string {
	if filepath.Base(path) == "OriginalVersionInfo.apversion" {
		return ""
	}
	return filepath.Base(path)
}

// apertureAlbums reads the albums of the library whose ApertureData.xml is
// at path, by the versions and the projects they hold: each by its name, under the project or folder it is in
// ("Trip · Day one"). A library whose file is missing or damaged has its
// photos come in with no album: they are not lost for it.
func apertureAlbums(path string) map[string][]string {
	names := map[string][]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return names
	}
	var d apertureData
	if _, err := plist.Unmarshal(data, &d); err != nil {
		return names
	}
	byID := map[int]apertureAlbum{}
	for _, a := range d.Albums {
		byID[a.ID] = a
	}
	var nameOf func(a apertureAlbum, depth int) string
	nameOf = func(a apertureAlbum, depth int) string {
		name := albumName(a.Name)
		parent, ok := byID[a.Parent]
		if !ok || depth > 16 || !slices.Contains([]string{apProject, apFolder, apFolder2}, parent.Type) {
			return name
		}
		return nameOf(parent, depth+1) + " · " + name
	}
	add := func(key, name string) {
		if key != "" && name != "" && !slices.Contains(names[key], name) {
			names[key] = append(names[key], name)
		}
	}
	for _, a := range d.Albums {
		switch a.Type {
		case apProject:
			// A project lists no versions: they name it.
			add(a.UUID, nameOf(a, 0))
		case apAlbum, apSmart, apBook, apWeb:
			name := nameOf(a, 0)
			for _, k := range a.Keys {
				add(k, name)
			}
		}
	}
	return names
}

// albumName is an album's name as a folder of the library can hold it, on
// this system.
func albumName(name string) string {
	name = strings.TrimSpace(strings.NewReplacer("/", "-", "\\", "-").Replace(name))
	if name == "" || name == "." || name == ".." {
		return ""
	}
	return fileName(name)
}

// apertureProject is the project folder that rel, a path below the folder
// imported, is in: "." when none.
func apertureProject(rel string) string {
	parts := strings.Split(rel, "/")
	for i := len(parts) - 2; i >= 0; i-- {
		if strings.HasSuffix(parts[i], ".approject") {
			return strings.Join(parts[:i+1], "/")
		}
	}
	return "."
}

// apertureCaches are the files Aperture makes again from the photos, its
// thumbnails of a whole project: not worth their gigabytes.
var apertureCaches = []string{".thumbnails", ".minis", ".tinies"}

// apertureKept is where the files of the Aperture library at dir are kept,
// below the library's metadata folder: by its name and its record of
// albums, so that two libraries of one name keep apart, and the same one
// imported again goes where it went.
func apertureKept(dir string) string {
	id, _ := hashOf(filepath.Join(dir, "ApertureData.xml"))
	return "aperture/" + filepath.Base(dir) + "-" + id[:min(len(id), 12)]
}
