// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
)

// LibraryGoneError is a library folder chosen once and not there now: its
// disk unplugged, its share not mounted. Taken for an empty library, it
// would make everything look new.
type LibraryGoneError struct{ Root string }

func (e LibraryGoneError) Error() string { return "the library folder " + e.Root + " is not there" }

// readFolder is what is under dir, a link to a folder followed. The folder
// is made whole: a name given as the shell completes it, from here or from
// /, is found below it. A folder not there is a card taken out: the window
// asks for a card it saw a moment before. hashes keeps what is read of the
// files for a look again (library.ReadFolder).
func readFolder(ctx context.Context, dir string, hashes library.Hashes, emit progress.Func) (string, library.Folder, error) {
	dir, err := library.RealPath(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", library.Folder{}, FolderGoneError{Dir: dir}
	}
	if err != nil {
		return "", library.Folder{}, err
	}
	folder, err := library.ReadFolder(ctx, dir, hashes, emit)
	return dir, folder, err
}

// PlanImport is what importing dir would bring into the library, read and
// never written: dir, a card or the library are left as they are. ctx stops
// it between two files.
func PlanImport(ctx context.Context, dir string, opt library.PlanOptions, emit progress.Func) (library.ImportPlan, error) {
	look, err := LookAt(ctx, dir, opt, emit)
	if err != nil {
		return library.ImportPlan{}, err
	}
	return look.Plan(opt.Asked)
}

// LookAt reads dir as PlanImport does, and keeps what it read: any choice
// is counted from it again at once (library.Look).
func LookAt(ctx context.Context, dir string, opt library.PlanOptions, emit progress.Func) (*library.Look, error) {
	if opt.Profile != "" {
		if err := CheckProfile(opt.Profile); err != nil {
			return nil, err
		}
	}
	compared := 0
	dir, folder, err := readFolder(ctx, dir, opt.Hashes, func(e progress.Event) {
		if e.Stage == progress.Compare {
			compared = e.N
		}
		emit.Emit(e)
	})
	if err != nil {
		return nil, err
	}
	// A photo the catalog lists and the disk lacks was deleted: the look
	// looks for it under the library's folder.
	var catalog *library.Catalog
	opt.Root, catalog, err = lookAtLibrary()
	if err != nil {
		return nil, err
	}
	if catalog != nil {
		defer catalog.Close()
	}
	// Continue the folder's picture count when comparing with the library.
	look, err := library.LookAt(ctx, dir, folder, catalog, opt, func(e progress.Event) {
		if e.Stage == progress.Compare {
			e.N += compared
			e.Of += compared
		}
		emit.Emit(e)
	})
	// A card taken out while it is read is said as during the copy: its
	// files read after are only unreadable, not an error.
	if _, gone := os.Stat(dir); gone != nil && !errors.Is(err, context.Canceled) {
		return nil, FolderGoneError{Dir: dir}
	}
	return look, err
}

// Import brings dir's photos and videos into the library, into profile:
// copied and read back, or with how.Link given a second name on the
// library's disk. dir is not changed. ctx stops it between two files. The
// room on the library's disk is checked here: how.Fits is not the caller's.
// The photos placed are kept as the import id's.
func Import(ctx context.Context, dir, profile, id string, how library.ImportOptions, emit progress.Func) (library.Imported, error) {
	// A profile is a folder of the library: a name like "../x" would put
	// photos outside it, or into the folder being imported.
	if err := CheckProfile(profile); err != nil {
		return library.Imported{}, err
	}
	// The photos' badge: the card's name, or the folder's, as the person
	// put it in or chose it.
	c, card := cardAt(dir)
	top := topOf(dir, c, card)
	source := sourceOf(top)
	dir, folder, err := readFolder(ctx, dir, how.Hashes, emit)
	if err != nil {
		return library.Imported{}, err
	}
	root, err := LibraryHere()
	if err != nil {
		return library.Imported{}, err
	}
	unlock, err := takeLibrary(ctx, root)
	if err != nil {
		return library.Imported{}, err
	}
	defer unlock()
	catalog, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		return library.Imported{}, err
	}
	defer catalog.Close()
	// Asked before each copy, of the new photos only: a copy that fills
	// the disk helps nobody, and a card mostly in the library already needs
	// room for what is new on it.
	how.Fits = func(size int64) error { return fits(root, size) }
	rec := library.ImportRecord{ID: id, Kind: kindOf(folder, card), Name: top, Source: dir, Profile: profile, At: time.Now()}
	if err := catalog.Record(rec, nil); err != nil {
		return library.Imported{}, err
	}
	opt := library.Options{Profile: profile, SeparateMessaging: true, Account: source, Import: id}
	done, err := library.Import(ctx, folder, root, catalog, opt, how, emit)
	if err == nil {
		err = catalog.EndImport(id)
	}
	// A photo already in another profile is in this one too, given a name.
	if done.Placed+done.InLibrary > 0 {
		// Kept even when the run ends short: its photos are in the profile.
		// Not kept, the photos are in all the same: said, not failed.
		if kept := rememberProfile(profile); kept != nil {
			log.Printf("import: profile %s not kept: %v", profile, kept)
		}
	}
	// A card taken out halfway, during a copy or between two, is not a run
	// that ended or failed: it is one to resume. A stop asked for is said
	// as a stop.
	if _, gone := os.Stat(dir); gone != nil && !errors.Is(err, context.Canceled) {
		return done, FolderGoneError{Dir: dir}
	}
	return done, err
}

// kindOf is what the import of folder is said to come from: a card, an
// app's library chosen whole, or a folder.
func kindOf(folder library.Folder, card bool) string {
	if card {
		return library.ImportCard
	}
	for _, app := range folder.Apps {
		if app.Root == folder.Root {
			switch app.App {
			case library.Aperture:
				return library.ImportAperture
			case library.GoogleTakeout:
				return library.ImportTakeout
			}
		}
	}
	return library.ImportFolder
}

// sourceOf is the badge of the photos imported from a folder named top
// (TopName), "local/<top>". The catalog keeps it as it keeps a Google
// account's, and the window names the photo by it.
func sourceOf(top string) string { return library.LocalSource + top }

// TopName is how the folder imported is named, wherever it is said: a card
// by its name, a folder by the last part of its path, a drive's root by
// itself ("/", "E:\\").
func TopName(dir string) string {
	c, card := cardAt(dir)
	return topOf(dir, c, card)
}

// topOf is TopName, the card already looked for.
func topOf(dir string, c Card, card bool) string {
	if card && c.Name != "" {
		return c.Name
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	if base := filepath.Base(abs); base != string(filepath.Separator) && base != "." {
		return base
	}
	return abs
}

// FolderGoneError is the folder being imported gone before the end: a card
// taken out, a disk unplugged. What was in stays in.
type FolderGoneError struct{ Dir string }

func (e FolderGoneError) Error() string { return e.Dir + " was taken out before the end" }

// lookAtLibrary opens the chosen library's catalog to read it, or nil when
// no library was chosen or nothing is in it yet.
func lookAtLibrary() (root string, catalog *library.Catalog, err error) {
	root, catalog, err = openHere(library.OpenCatalogReadOnly)
	if errors.Is(err, ErrNoLibrary) {
		return "", nil, nil
	}
	return root, catalog, err
}
