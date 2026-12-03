// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"cmp"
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
	t, err := readTakeoutFiles(root)
	if err != nil {
		return nil, err
	}
	return t.items(), nil
}

// takeoutFiles are a Takeout's files: those of the photos, and Google's
// own (sidecars, album records, its index).
type takeoutFiles struct {
	root       string
	media, own []string
	unreadable int
}

// readTakeoutFiles lists the files under root in a stable order, so that two
// runs place the same photo in the same place and suffix collisions the same
// way. What a system wrote for itself (a Mac's ._ twins, .Trashes) is not
// listed. A file or folder that cannot be read is counted and passed over;
// err is the first, for the download, which reads only what it unpacked.
func readTakeoutFiles(root string) (t takeoutFiles, err error) {
	t.root = root
	walked := walk(root, func(werr error) {
		t.unreadable++
		err = cmp.Or(err, werr)
	}, func(path string, entry fs.DirEntry) error {
		if entry.IsDir() {
			return nil
		}
		if googles(entry.Name()) {
			t.own = append(t.own, path)
		} else {
			t.media = append(t.media, path)
		}
		return nil
	})
	sort.Strings(t.media)
	return t, cmp.Or(walked, err)
}

// googles is whether name is one of Google's own files, not a photo's.
func googles(name string) bool {
	return strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".html")
}

// items are the photos of t, each with what Google says of it.
func (t takeoutFiles) items() []Item {
	root, files := t.root, t.media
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
	return items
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

// GoogleTakeout is the app whose export readTakeout reads.
const GoogleTakeout = "Google Takeout"

// isTakeout is whether dir is Google Photos' folder of a Takeout unpacked
// by hand, as PhotosFolder knows it in the zips: its name is in the
// account's language, so it is known by what it holds, photos with their
// sidecars beside them. Looked for in a folder of Takeout's own, or in the
// folder the person chose (root): Photos' folder, or one of its folders.
// Only the folder and its own folders are opened: Photos keeps its photos
// one level down, by album and year.
func isTakeout(dir, root string) bool {
	inTakeout := filepath.Base(filepath.Dir(dir)) == "Takeout"
	if !inTakeout && (dir != root || filepath.Base(dir) == "Takeout" || exists(filepath.Join(dir, "Takeout"))) {
		return false
	}
	if paired(dir) {
		return true
	}
	entries, _ := os.ReadDir(dir)
	return slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		return e.IsDir() && !isSystem(e.Name()) && paired(filepath.Join(dir, e.Name()))
	})
}

// paired is whether a photo or a video in dir has its sidecar beside it.
func paired(dir string) bool {
	entries, _ := os.ReadDir(dir)
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	return slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		return IsMedia(e.Name()) && slices.ContainsFunc(sidecarNames(e.Name()), func(n string) bool { return names[n] })
	})
}

// readTakeout adds to f the photos of a Takeout's Google Photos folder,
// unpacked by hand, as a download reads them: each with its sidecar's date,
// its albums, its sidecar kept beside it. Google's own files, and what is no
// photo, stay where they are, as a folder's others.
func (f *Folder) readTakeout(dir string) error {
	t, err := readTakeoutFiles(dir)
	f.Apps = append(f.Apps, AppLibrary{Root: dir, App: GoogleTakeout})
	f.Unreadable += t.unreadable
	if err != nil && t.unreadable == 0 {
		f.Unreadable++ // the folder itself
	}
	f.Others = append(f.Others, t.own...)
	for _, item := range t.items() {
		if IsMedia(item.Path) {
			f.Items = append(f.Items, item)
		} else {
			f.Others = append(f.Others, item.Path)
		}
	}
	return nil
}
