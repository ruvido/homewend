// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"context"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	// The zones the photos were taken in, wherever homewend runs: Windows
	// has no zone database of its own.
	_ "time/tzdata"

	"howett.net/plist"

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
// Every one of these files is a property list. Aperture 3 keeps the photos
// in Masters/ instead, which a plain folder import already takes.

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

// apertureVersion is what a version's file says of it.
type apertureVersion struct {
	UUID    string    `plist:"uuid"`
	Project string    `plist:"projectUuid"`
	Date    time.Time `plist:"imageDate"`
	Zone    string    `plist:"imageTimeZoneName"`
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

// isAperture is whether dir is an Aperture 1 or 2 library: its photos in
// projects at its top or in its folders, and its albums beside them.
func isAperture(dir string) bool {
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

// readAperture adds to f the photos of the Aperture library at dir, as
// items that carry what Aperture knew of them: the date it kept, for a photo
// whose camera wrote none, and the albums and project it is in. Every other
// file of it — its records, its previews and thumbnails, its hidden files —
// is kept beside the photos (Folder.Kept), never taken for a photo; only the
// caches it makes again are left. An Aperture 3 library's Masters, or a file
// Aperture referenced from its own folder, come in as photos, with no record.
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
		for _, v := range apertureVersions(photo) {
			if item.Capture.Source == NoDate && v.Date.After(cocoaZero) {
				item.Capture = apertureDate(v, zones)
			}
			for _, name := range slices.Concat(albums[v.UUID], albums[v.Project]) {
				if !slices.Contains(item.Albums, name) {
					item.Albums = append(item.Albums, name)
				}
			}
		}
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
			versions = append(versions, v)
		}
	}
	return versions
}

// apertureVersionOf reads the four keys a version's file is read for. A library
// holds one file per version, each mostly its picture's EXIF and edits:
// decoding them whole took most of the time of reading a library of ten
// thousand photos, so the XML ones Aperture 1 and 2 write are scanned for
// the top dictionary's keys only. Any other form is decoded whole.
func apertureVersionOf(data []byte) (apertureVersion, bool) {
	var v apertureVersion
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("<?xml")) {
		_, err := plist.Unmarshal(data, &v)
		return v, err == nil
	}
	depth, key := 0, ""
	for rest := data; ; {
		open := bytes.IndexByte(rest, '<')
		if open < 0 {
			return v, depth == 0
		}
		end := bytes.IndexByte(rest[open:], '>')
		if end < 0 {
			return v, false
		}
		tag := string(rest[open+1 : open+end])
		rest = rest[open+end+1:]
		if strings.HasSuffix(tag, "/") || strings.HasPrefix(tag, "?") || strings.HasPrefix(tag, "!") {
			continue
		}
		switch tag {
		case "dict", "array":
			depth++
			continue
		case "/dict", "/array":
			depth--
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

// An Aperture 3 library keeps the originals by the day and time of their
// import, and draws a preview of each version beside it, in a folder of
// that version (measured on two libraries of 2013 and 2014):
//
//	<library>.aplibrary/Masters/2013/08/15/20130815-130624/DSCF6758.JPG
//	<library>.aplibrary/Previews/2013/08/15/20130815-130624/<version>/DSCF6758.jpg
//	    and beside it thumb_DSCF6758.jpg, thumb_DSCF6758_face0.jpg
//
// A preview of a second version is named "DSCF6758 - Version 2.jpg". Its
// masks are in Masks/. A library whose originals were lost, or kept
// outside it, has its previews alone.

// apertureParts splits path, below root, at the Aperture library it is in,
// root itself perhaps: lib, the library's folder; part, the folder below the
// library (Masters, Previews…); rest, the path below part, with /.
func apertureParts(root, path string) (lib, part, rest string, ok bool) {
	parts := strings.Split(filepath.Base(root)+"/"+relativeTo(root, path), "/")
	for i := range len(parts) - 2 {
		if filepath.Ext(parts[i]) == ".aplibrary" {
			lib = filepath.Join(filepath.Dir(root), filepath.FromSlash(strings.Join(parts[:i+1], "/")))
			return lib, parts[i+1], strings.Join(parts[i+2:], "/"), true
		}
	}
	return "", "", "", false
}

// apertureMade is whether path, below root, is a picture an Aperture 3
// library made of its own: a thumbnail, a face, a mask; neither an
// original nor a preview of one.
func apertureMade(root, path string) bool {
	_, part, rest, ok := apertureParts(root, path)
	return ok && part != "Masters" && (part != "Previews" || strings.HasPrefix(filepath.Base(rest), "thumb_"))
}

// versionNumber is the " - Version 2" Aperture adds to the name of a preview of
// a version that is not the first.
var versionNumber = regexp.MustCompile(` - Version \d+$`)

// apertureKey is what an original in an Aperture library's Masters and a
// preview of it share, path below root: the library, the import's folder
// and the name, without its extension or a version's number. preview says
// it is a preview; "" is a file of neither.
func apertureKey(root, path string) (key string, preview bool) {
	lib, part, rest, ok := apertureParts(root, path)
	if !ok || part != "Masters" && part != "Previews" {
		return "", false
	}
	dir, name := filepath.Split(filepath.FromSlash(rest))
	if preview = part == "Previews"; preview {
		dir = filepath.Dir(filepath.Clean(dir))
	}
	name = versionNumber.ReplaceAllString(strings.TrimSuffix(name, filepath.Ext(name)), "")
	return lib + "\x00" + filepath.Clean(dir) + "\x00" + strings.ToLower(name), preview
}

// apertureOriginals are the originals in the Masters of the Aperture
// libraries in f, by apertureKey: a photo or any other file, a raw kind not
// read here too.
func apertureOriginals(f Folder) map[string]bool {
	keys := map[string]bool{}
	add := func(path string) {
		if key, preview := apertureKey(f.Root, path); key != "" && !preview {
			keys[key] = true
		}
	}
	for _, item := range f.Items {
		add(item.Path)
	}
	for _, path := range f.Others {
		add(path)
	}
	return keys
}
