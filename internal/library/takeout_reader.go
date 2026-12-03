// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// ReadTakeout lists the media of an unpacked Takeout as items for Organize.
//
// Everything that is Takeout's own convention lives here and not in the
// organiser: the sidecar JSON, "Photos from 2019" being a year and not an
// album, every other folder being an album.
func ReadTakeout(root string) ([]Item, error) {
	files, err := mediaFiles(root)
	if err != nil {
		return nil, err
	}
	folders := map[string][]string{}
	for _, file := range files {
		dir := filepath.Dir(file)
		folders[dir] = append(folders[dir], filepath.Base(file))
	}
	sidecars := map[string]map[string]pairing{}
	for dir, media := range folders {
		sidecars[dir] = sidecarsOf(dir, media)
	}
	items := make([]Item, 0, len(files))
	for _, file := range files {
		dir := filepath.Dir(file)
		s := sidecars[dir][filepath.Base(file)]
		capture := DateOf(file, filepath.Base(dir), s.path)
		if c, ok := ofLivePhoto(capture, file, s.of); ok {
			capture, s.shared = c, false
		}
		items = append(items, Item{
			Path:    file,
			Capture: capture,
			Albums:  albumOf(root, file),
			Sidecar: s.path,
			Shared:  s.shared,
		})
	}
	return items, nil
}

// albumOf returns the album a file sits in, or none when it is in a year folder.
//
// Takeout's layout is Takeout/Google Photos/<folder>/<file>, where <folder> is
// either "Photos from 2019" or an album name.
func albumOf(srcDir, file string) []string {
	relative, err := filepath.Rel(srcDir, file)
	if err != nil {
		return nil
	}
	parts := strings.Split(filepath.ToSlash(relative), "/")
	if len(parts) < 2 {
		return nil
	}
	folder := parts[len(parts)-2]
	if folder == "" || yearFolder.MatchString(folder) {
		return nil
	}
	return []string{folder}
}

// mediaFiles lists every non-sidecar file under dir, in a stable order so that
// two runs place the same photo in the same place and suffix collisions the
// same way.
func mediaFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".html") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	sort.Strings(files)
	return files, err
}

// GoogleTakeout is the app whose export readTakeout reads.
const GoogleTakeout = "Google Takeout"

// isTakeout is whether dir is the Google Photos folder of a Takeout: Google
// files the photos of no album under "Photos from <year>" there, each with
// its sidecar. A folder of that name with no sidecar is a person's own.
func isTakeout(dir string) bool {
	entries, _ := os.ReadDir(dir)
	return slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		if !e.IsDir() || !yearFolder.MatchString(e.Name()) {
			return false
		}
		inside, _ := os.ReadDir(filepath.Join(dir, e.Name()))
		return slices.ContainsFunc(inside, func(f fs.DirEntry) bool { return strings.HasSuffix(f.Name(), ".json") })
	})
}

// readTakeout adds to f the photos of a Takeout's Google Photos folder,
// unpacked by hand, as a download reads them (ReadTakeout): each with its
// sidecar's date, its albums, its sidecar kept beside it. The sidecars and
// Google's other files stay where they are, as a folder's others.
func (f *Folder) readTakeout(dir string) error {
	items, err := ReadTakeout(dir)
	if err != nil {
		return err
	}
	f.Apps = append(f.Apps, AppLibrary{Root: dir, App: GoogleTakeout})
	for _, item := range items {
		if IsMedia(item.Path) {
			f.Items = append(f.Items, item)
		} else {
			f.Others = append(f.Others, item.Path)
		}
	}
	// ReadTakeout passes over Google's own files: they are said all the same.
	return filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && (strings.HasSuffix(path, ".json") || strings.HasSuffix(path, ".html")) {
			f.Others = append(f.Others, path)
		}
		return nil
	})
}
