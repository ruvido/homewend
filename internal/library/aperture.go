// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"howett.net/plist"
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

// readAperture lists an Aperture library's photos as items that carry what
// Aperture knew of them: the date it kept, for a photo whose camera wrote
// none, and the albums and project it is in. Its previews and thumbnails,
// and every file of its own, are the folder's others: kept with the photos
// (keepApertureFiles), never taken for photos.
func readAperture(dir string) (Folder, error) {
	f := Folder{Root: dir, App: Aperture}
	albums := apertureAlbums(filepath.Join(dir, "ApertureData.xml"))
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == dir {
				return err
			}
			f.Unreadable++
			return nil
		}
		if entry.IsDir() {
			if path != dir && isSystem(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		// Aperture's own hidden files are its records too: kept, as others.
		photo := filepath.Dir(path)
		if isSystem(entry.Name()) || !IsMedia(path) || !exists(filepath.Join(photo, "Info.apmaster")) {
			f.Others = append(f.Others, path)
			return nil
		}
		item := Item{Path: path, Capture: Capture{Source: NoDate}}
		for _, v := range apertureVersions(photo) {
			if item.Capture.Source == NoDate && !v.Date.IsZero() {
				item.Capture = apertureDate(v)
			}
			for _, name := range slices.Concat(albums.of[v.UUID], albums.of[v.Project]) {
				if !slices.Contains(item.Albums, name) {
					item.Albums = append(item.Albums, name)
				}
			}
		}
		f.Items = append(f.Items, item)
		return nil
	})
	return f, err
}

// apertureDate is a version's date as a clock: Aperture keeps the instant
// and the zone of where it was taken. With no zone it known, the instant is
// moved into the library's zone when filed (Capture.Local).
func apertureDate(v apertureVersion) Capture {
	c := Capture{When: v.Date.UTC(), Source: FromApp}
	if zone, err := time.LoadLocation(v.Zone); v.Zone != "" && err == nil {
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
		var v apertureVersion
		if _, err := plist.Unmarshal(data, &v); err == nil {
			versions = append(versions, v)
		}
	}
	return versions
}

func versionRank(path string) string {
	if filepath.Base(path) == "OriginalVersionInfo.apversion" {
		return ""
	}
	return filepath.Base(path)
}

// apertureNames are the albums of a library, by the versions and the
// projects they hold.
type apertureNames struct{ of map[string][]string }

// apertureAlbums reads the albums of the library whose ApertureData.xml is
// at path: each by its name, under the project or folder it is in
// ("Trip · Day one"). A library whose file is missing or damaged has its
// photos come in with no album: they are not lost for it.
func apertureAlbums(path string) apertureNames {
	names := apertureNames{of: map[string][]string{}}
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
		if key != "" && name != "" && !slices.Contains(names.of[key], name) {
			names.of[key] = append(names.of[key], name)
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

// albumName is an album's name as a folder of the library can hold it.
func albumName(name string) string {
	name = strings.TrimSpace(strings.NewReplacer("/", "-", "\\", "-").Replace(name))
	if name == "." || name == ".." {
		return ""
	}
	return name
}

// apertureProject is the project folder that path, below an Aperture
// library, is in: "." when none.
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

// keepApertureFiles copies what an Aperture library holds besides its
// photos — its records of each photo, its albums, the previews of its edits
// — into the library's metadata folder, as they were: what the library does
// not read yet is not lost. A file already there, the same size, is not
// copied again.
func keepApertureFiles(f Folder, root string) error {
	if f.App != Aperture {
		return nil
	}
	into := filepath.Join(root, WorkDir, "metadata", "aperture", filepath.Base(f.Root))
	for _, path := range f.Others {
		if slices.Contains(apertureCaches, strings.ToLower(filepath.Ext(path))) {
			continue
		}
		dst := filepath.Join(into, filepath.FromSlash(relativeTo(f.Root, path)))
		if info, err := os.Stat(dst); err == nil && info.Size() == sizeOf(path) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if _, err := copyFile(path, dst, nil); err != nil {
			return err
		}
	}
	return nil
}
