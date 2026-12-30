// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"cmp"
	"context"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/ruvido/homewend/internal/progress"
)

// The files a library takes in, and their MIME types. Anything else in a
// folder — a camera's firmware, its database, a project's code — stays where
// it is and is said. The types are those of the freedesktop.org shared MIME
// database or its aliases, and Android's for SRW: the system's tables differ,
// and a month's tag would with them.
var (
	photoTypes = map[string]string{
		".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".heic": "image/heic", ".heif": "image/heif", ".png": "image/png", ".gif": "image/gif",
		".webp": "image/webp", ".tif": "image/tiff", ".tiff": "image/tiff", ".bmp": "image/bmp", ".avif": "image/avif", ".psd": "image/vnd.adobe.photoshop",
		".dng": "image/x-adobe-dng", ".cr2": "image/x-canon-cr2", ".cr3": "image/x-canon-cr3", ".nef": "image/x-nikon-nef", ".arw": "image/x-sony-arw", ".raf": "image/x-fuji-raf",
		".orf": "image/x-olympus-orf", ".rw2": "image/x-panasonic-rw2", ".pef": "image/x-pentax-pef", ".srw": "image/x-samsung-srw",
	}
	videoTypes = map[string]string{
		".mp4": "video/mp4", ".mov": "video/quicktime", ".m4v": "video/mp4", ".3gp": "video/3gpp", ".avi": "video/x-msvideo", ".mkv": "video/x-matroska",
		".webm": "video/webm", ".mts": "video/mp2t", ".m2ts": "video/mp2t",
	}
)

// IsVideo is whether the file is a video, by its extension.
func IsVideo(path string) bool { return videoTypes[strings.ToLower(filepath.Ext(path))] != "" }

// IsMedia is whether the file is a photo or a video, by its extension.
func IsMedia(path string) bool { return typeOf(path) != "" }

// typeOf is the file's MIME type, by its extension, "" for what is no photo
// and no video.
func typeOf(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	return cmp.Or(photoTypes[ext], videoTypes[ext])
}

// TypeOf is the type of the file at path as a phone is told it.
func TypeOf(path string) string { return cmp.Or(typeOf(path), "application/octet-stream") }

// systemNames are what an operating system writes on a disk for itself: a
// card read on a Mac carries .Spotlight-V100, .fseventsd and a "._" twin of
// every file (measured 09/11, 94 of 131 files on a camera's card). They are
// nobody's files, so they are not listed at all.
var systemNames = map[string]bool{
	"System Volume Information": true,
	"$RECYCLE.BIN":              true,
}

func isSystem(name string) bool { return strings.HasPrefix(name, ".") || systemNames[name] }

// Folder is what is under a folder: the photos and videos as items for
// Organize, the other files, and what could not be read. An item's date is
// not read yet: PlanImport reads it with the rest of the file.
type Folder struct {
	Root       string // the folder read
	Items      []Item
	Others     []string
	Unreadable int
	// Apps are the photo apps' libraries in it, the folder itself perhaps,
	// read as each keeps its photos: their items carry what the app knew.
	Apps []AppLibrary
	// Kept are the files those apps kept beside their photos, copied into
	// the library's metadata folder with them.
	Kept []KeptFile
	// films are the videos those apps kept only a reference movie of: the
	// film itself is nowhere in the folder.
	films []film
	// emit is told how far an app's library is read (progress.Catalog).
	emit progress.Func
	// masters are the originals those libraries know, here or not.
	masters []apertureMaster
	// aperture3 are the previews of Aperture 3 libraries whose original is
	// outside them, until the whole folder is read (resolveAperture3).
	aperture3 []aperture3Preview
	// compared are the pictures seen so far, which the look's next
	// comparison counts on from (Hashes.glance).
	compared int
	// Catalogs are the libraries of photo apps found here and not read as
	// theirs yet: said, so that nobody takes them for read.
	Catalogs []AppCatalog
}

// AppCatalog is a photo app's library that Homewend knows and does not read
// yet: its photos come in as any folder's, what the app says of them does not.
type AppCatalog struct {
	App  string `json:"app"`
	Path string `json:"path"` // below the folder read, with /
}

// Lightroom is the app named by its catalogs and its previews.
const Lightroom = "Lightroom"

// catalogOf is the app whose catalog path, below the folder read, is; ""
// for none. Lightroom Classic keeps its own in a .lrcat file, and copies of
// it in Backups; Lightroom, on a Mac, in a .lrlibrary folder.
func catalogOf(rel string, dir bool) string {
	ext := strings.ToLower(filepath.Ext(rel))
	switch {
	case dir && ext == ".lrlibrary":
		return Lightroom
	case !dir && ext == ".lrcat" && !strings.Contains("/"+rel, "/Backups/"):
		return Lightroom
	}
	return ""
}

// AppLibrary is a photo app's library in a folder: where, and whose
// (Aperture, Google Takeout).
type AppLibrary struct {
	Root, App string
}

// KeptFile is a file an app kept beside its photos, its size, and where it
// goes, as a path with / below the library's metadata folder.
type KeptFile struct {
	Path, As string
	Size     int64
}

// keptFor are the files the folder's app libraries kept, of those libraries
// at least one photo of which comes in (in), and their bytes: a library
// left out whole leaves its files too.
func (f Folder) keptFor(in map[string]bool) ([]KeptFile, int64) {
	comes := map[string]bool{}
	for path := range in {
		if lib, ok := f.appOf(path); ok {
			comes[lib.Root] = true
		}
	}
	var kept []KeptFile
	var bytes int64
	for _, k := range f.Kept {
		if lib, _ := f.appOf(k.Path); comes[lib.Root] {
			kept = append(kept, k)
			bytes += k.Size
		}
	}
	return kept, bytes
}

// ReadFolder lists what is under dir. A file or folder that cannot be read
// is noted and passed over: one damaged file on a card must not hide the
// rest of it.
//
// A folder's conventions are not Takeout's: there is no sidecar, and no
// folder name is a year. The date is the camera's, or none. An Aperture
// library, the folder or one in it, is read as Aperture keeps it
// (readAperture); the Google Photos folder of a Takeout unpacked by hand,
// as a Takeout (readTakeout): appReader says which.
//
// hashes keeps what is read of the files' pictures, for a look again; nil
// keeps nothing.
func ReadFolder(ctx context.Context, dir string, hashes Hashes, emit progress.Func) (Folder, error) {
	f := Folder{Root: dir, emit: emit}
	err := walk(dir, func(error) { f.Unreadable++ }, func(path string, entry fs.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		at := relativeTo(dir, path)
		if app := catalogOf(cmp.Or(strings.TrimPrefix(at, "."), filepath.Base(dir)), entry.IsDir()); app != "" {
			f.Catalogs = append(f.Catalogs, AppCatalog{App: app, Path: at})
		}
		if entry.IsDir() {
			if read := f.appReader(path, dir); read != nil {
				if err := read(ctx, path); err != nil {
					return err
				}
				return filepath.SkipDir
			}
			return nil
		}
		if !IsMedia(path) {
			f.Others = append(f.Others, path)
			return nil
		}
		f.Items = append(f.Items, Item{Path: path, Capture: Capture{Source: NoDate}})
		return nil
	})
	f.resolveAperture3(ctx, hashes)
	// Stopped while the pictures were seen: what was not seen is no answer.
	if err == nil {
		err = ctx.Err()
	}
	f.emit = nil
	return f, err
}

// appReader is the reader of the photo app's library at path, below root
// or root itself, nil when it is none: the one place where a library is
// told from a folder of photos. Lightroom's, and Apple Photos' from Photos
// 2, are not read yet: their previews are told apart as groups (groupOf).
func (f *Folder) appReader(path, root string) func(context.Context, string) error {
	if _, apple := appleLibraries[filepath.Ext(path)]; path == root || apple {
		if read := f.apertureReader(path); read != nil {
			return read
		}
	}
	if isTakeout(path, root) {
		return func(_ context.Context, dir string) error { return f.readTakeout(dir) }
	}
	return nil
}

// comesFrom is whether the app library that path is in comes in: one of its
// photos does (in), or it has none.
func (f Folder) comesFrom(path string, in map[string]bool) bool {
	lib, _ := f.appOf(path)
	has := false
	for _, item := range f.Items {
		if its, ok := f.appOf(item.Path); ok && its == lib {
			if in[item.Path] {
				return true
			}
			has = true
		}
	}
	return !has
}

// appNamed is the app in whose library path is, "" for none.
func (f Folder) appNamed(path string) string {
	lib, _ := f.appOf(path)
	return lib.App
}

// appOf is the app library of the folder that path is in, none when it is
// in none.
func (f Folder) appOf(path string) (AppLibrary, bool) {
	for _, lib := range f.Apps {
		if strings.HasPrefix(path, lib.Root+string(filepath.Separator)) {
			return lib, true
		}
	}
	return AppLibrary{}, false
}

// walk visits what is under root but what a system wrote for itself (a
// Mac's ._ twins, .Trashes). A file or folder that cannot be read is told
// to unreadable and passed over: one damaged file must not hide the rest.
// root itself unreadable is the error.
func walk(root string, unreadable func(error), visit func(path string, entry fs.DirEntry) error) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			unreadable(err)
			return nil
		}
		if path != root && isSystem(entry.Name()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		return visit(path, entry)
	})
}
