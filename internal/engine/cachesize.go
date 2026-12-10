// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// cacheBudget is the most the pictures made only when a photo is looked at
// take on disk together: about 4,000 previews, or 100 RAFs developed whole.
var cacheBudget int64 = 2 << 30

// boundedDirs are the cache's folders kept to cacheBudget. Thumbnails, a
// phone's small copies and RAFs developed at 2560 are not: the grids and the
// library's development make one for every photo, and would make again at
// once what was deleted.
// shortcut: those three grow with the library (some 15 KB, 13 KB and 2.5 MB
// a photo), bounded only if a library's size makes them matter.
func boundedDirs() []string {
	return slices.DeleteFunc(cacheDirs(), func(dir string) bool { return !boundedDir(dir) })
}

// boundedDir is whether the cache's folder dir is one of the boundedDirs:
// told by its name, as a picture looked at is, with no folder read.
func boundedDir(dir string) bool {
	return dir == previewsDir.name || dir == phonePreviewsDir.name || dir == developedDir(true) || holdsScreens(dir)
}

// cacheSize is what the bounded folders hold, counted once a run (for the
// cache counted in) and then added to as pictures are made.
var cacheSize struct {
	sync.Mutex
	in    string
	bytes int64
}

// usedLately is how long a picture looked at is taken as just used: it is
// marked used once in that time, not at every look.
const usedLately = 24 * time.Hour

// inCache is whether file, a picture of the cache, is there; a picture of a
// bounded folder found there is marked used, so it is deleted last.
func inCache(file string) bool {
	info, err := os.Stat(file)
	if err != nil {
		return false
	}
	if bounded(file) && time.Since(info.ModTime()) > usedLately {
		now := time.Now()
		os.Chtimes(file, now, now)
	}
	return true
}

// bounded is whether file is in one of the boundedDirs.
func bounded(file string) bool {
	return boundedDir(filepath.Base(filepath.Dir(filepath.Dir(file))))
}

// madeInCache counts file, a picture just written to the cache; when the
// bounded folders are past cacheBudget, those used longest ago are deleted
// down to nine tenths of it, never file.
func madeInCache(file string) {
	if !bounded(file) {
		return
	}
	info, err := os.Stat(file)
	if err != nil {
		return
	}
	cache, err := picturesDir("")
	if err != nil {
		return
	}
	cacheSize.Lock()
	defer cacheSize.Unlock()
	if cacheSize.in == cache && cacheSize.bytes+info.Size() <= cacheBudget {
		cacheSize.bytes += info.Size()
		return
	}
	cacheSize.in, cacheSize.bytes = cache, trimCache(cache, file)
}

// trimCache deletes the pictures of the bounded folders in cache used
// longest ago, keeping file, until they hold nine tenths of cacheBudget or
// less, and says what they hold then.
func trimCache(cache, file string) int64 {
	type picture struct {
		path string
		size int64
		used time.Time
	}
	var all []picture
	var total int64
	for _, dir := range boundedDirs() {
		filepath.WalkDir(filepath.Join(cache, dir), func(path string, e fs.DirEntry, err error) error {
			// Half written ones (thumb's and the develop queue's) are being written.
			if err != nil || e.IsDir() || strings.HasSuffix(path, ".tmp") {
				return nil
			}
			if info, err := e.Info(); err == nil {
				all = append(all, picture{path, info.Size(), info.ModTime()})
				total += info.Size()
			}
			return nil
		})
	}
	if total <= cacheBudget {
		return total
	}
	slices.SortFunc(all, func(a, b picture) int { return a.used.Compare(b.used) })
	for _, p := range all {
		if total <= cacheBudget/10*9 {
			break
		}
		if p.path != file && os.Remove(p.path) == nil {
			total -= p.size
		}
	}
	return total
}
