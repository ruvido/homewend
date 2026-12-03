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
	return t.items(false), nil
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

// items are the photos of t, each with what Google says of it: its sidecar,
// its albums, and its date. later leaves the date to be read with the file
// (Item.dated), where reading it is told and can be stopped.
func (t takeoutFiles) items(later bool) []Item {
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
		item := Item{Path: file, Albums: albumOf(root, file), Sidecar: s.path, Shared: s.shared, Capture: Capture{Source: NoDate}}
		date := func(item Item) Item {
			item.Capture = DateOf(file, filepath.Base(dir), s.path)
			if c, ok := ofLivePhoto(item.Capture, file, s.of); ok {
				item.Capture, item.Shared = c, false
			}
			return item
		}
		if later {
			item.later = date
		} else {
			item = date(item)
		}
		items = append(items, item)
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
// folder the person chose (root): one of Photos' folders, its photos beside
// their sidecars, or Photos' folder itself, as Google lays it out: folders
// of photos and no deeper, most of them with their sidecars. Only the
// folder and its own folders are opened.
func isTakeout(dir, root string) bool {
	switch {
	case filepath.Base(filepath.Dir(dir)) == "Takeout":
		if paired(dir) {
			return true
		}
	case dir != root || filepath.Base(dir) == "Takeout" || exists(filepath.Join(dir, "Takeout")):
		return false
	case paired(dir):
		return true
	}
	entries, _ := os.ReadDir(dir)
	var folders, with int
	for _, e := range entries {
		if !e.IsDir() || isSystem(e.Name()) {
			continue
		}
		inside, _ := os.ReadDir(filepath.Join(dir, e.Name()))
		if slices.ContainsFunc(inside, func(f fs.DirEntry) bool { return f.IsDir() && !isSystem(f.Name()) }) {
			return false // Google's folders hold no folders
		}
		folders++
		if paired(filepath.Join(dir, e.Name())) {
			with++
		}
	}
	return with > 0 && with*2 >= folders
}

// paired is whether a photo or a video in dir has its sidecar beside it.
func paired(dir string) bool {
	entries, _ := os.ReadDir(dir)
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	return slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		return IsMedia(e.Name()) && slices.ContainsFunc(wholeNames(e.Name()), func(n string) bool { return names[n] })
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
	for _, item := range t.items(true) {
		if IsMedia(item.Path) {
			f.Items = append(f.Items, item)
		} else {
			f.Others = append(f.Others, item.Path)
		}
	}
	return nil
}
