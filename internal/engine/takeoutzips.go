// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/takeout"
)

// ErrNoZips is a takeout's import asked with no part.
var ErrNoZips = errors.New("no takeout zip given")

// NotAPartError is a file given as a takeout's part that cannot be one.
type NotAPartError struct{ Path string }

func (e NotAPartError) Error() string {
	return e.Path + " is not a takeout's part: give its .zip files, and the videos it gave on their own"
}

// ErrNoPhotos is a takeout's zips with no Google Photos in them.
var ErrNoPhotos = errors.New("no Google Photos in these zips: none of their photos has its sidecar")

// ImportTakeout brings into profile the photos of a takeout downloaded by
// hand: its parts, as takeout.google.com gave them — zips, and the videos
// too large for one, bare. They go through what a download goes through
// once its parts are here, unpacked one at a time and placed; the parts are
// the person's and are read, never changed or deleted. Stopped, it carries
// on where it was: a part unpacked is not unpacked again, and a photo the
// library has is not placed twice.
func ImportTakeout(ctx context.Context, parts []string, profile string, emit progress.Func) (Result, error) {
	if err := CheckProfile(profile); err != nil {
		return Result{}, err
	}
	if len(parts) == 0 {
		return Result{}, ErrNoZips
	}
	root, err := LibraryHere()
	if err != nil {
		return Result{}, err
	}
	export, err := zipsOf(parts)
	if err != nil {
		return Result{}, err
	}
	key := zipsKey(profile, export.Parts)
	work := filepath.Join(root, library.WorkDir, "zips", key)
	st, err := loadState(work)
	if err != nil {
		return Result{}, err
	}
	// Only Photos' folder comes out of the zips: Drive's, Gmail's and the
	// others' files would take room, and their photos would pass for
	// Google Photos'.
	folder, err := library.PhotosFolder(parts)
	if err != nil {
		return Result{}, err
	}
	if folder == "" && slices.ContainsFunc(parts, func(p string) bool { return !library.IsVideo(p) }) {
		return Result{}, ErrNoPhotos
	}
	// The parts are on a disk already: the room is what comes out of them,
	// each file then moved, not copied, into the library.
	var need int64
	for i, path := range parts {
		if st.Unpacked[export.Parts[i].Filename] {
			continue
		}
		n, err := library.UnpackedBytes(path, folder)
		if err != nil {
			return Result{}, err
		}
		need += n
	}
	if err := fits(root, need); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(filepath.Join(root, profile), 0o755); err != nil {
		return Result{}, err
	}
	// The manifest travels in one of the zips, if the person has it: the
	// first that holds archive_browser.html. Without it nothing is counted
	// by year, and nothing verified.
	var manifest library.Manifest
	for _, path := range parts {
		if m, err := library.ParseManifestZip(path); err == nil {
			manifest = m
			break
		}
	}
	// Google's account is not written in the parts: they are named, as a
	// folder imported is, by the folder they are in.
	dir := filepath.Dir(parts[0])
	top := TopName(dir)
	opt := library.Options{Account: sourceOf(top), Profile: profile, SeparateMessaging: true}
	rec := library.ImportRecord{ID: zipsImport(key), Kind: library.ImportTakeout, Name: top, Source: dir, Profile: profile, At: time.Now()}
	fl, err := openFiling(ctx, root, profile, work, &st, manifest, rec, opt, emit)
	if err != nil {
		return Result{}, err
	}
	defer fl.catalog.Close()
	fl.folder = folder
	// What these parts hold in the library, kept for a run that opens none
	// and places nothing, a stopped one's too.
	filed := st.Filed
	defer func() {
		if n := fl.organized.Placed + fl.organized.Skipped; n > 0 {
			st.Filed = filed + n
			if err := st.save(work); err != nil {
				log.Printf("takeout import: %v", err)
			}
		}
	}()
	// The parts' bytes gone through, for the window's bar and time left.
	var moved int64
	for i, path := range parts {
		part := export.Parts[i]
		if st.Unpacked[part.Filename] {
			emit.Emit(already(part, i+1, len(parts)))
		} else {
			if err := fl.unpack(ctx, path, i+1, len(parts), emit); err != nil {
				return Result{Organized: fl.organized}, err
			}
			if err := fl.record(part.Filename); err != nil {
				return Result{Organized: fl.organized}, err
			}
			if err := fl.place(ctx, false, emit); err != nil {
				return Result{Organized: fl.organized}, err
			}
		}
		moved += part.Size
		emit.Emit(progress.Event{Stage: progress.Moved, Done: moved, Total: export.Bytes})
	}
	result, err := fl.finish(ctx, manifest, emit)
	if err != nil {
		return result, err
	}
	o := &result.Organized
	if o.Placed+o.Skipped == 0 {
		// Nothing placed or found: all they hold is in already.
		o.Skipped = filed
	}
	if o.Placed > 0 {
		// The profile is offered by the window, as after a card's import.
		if kept := rememberProfile(profile); kept != nil {
			log.Printf("takeout import: profile %s not kept: %v", profile, kept)
		}
	}
	return result, err
}

// zipsOf are the parts given, each a part of a takeout, with their sizes.
func zipsOf(parts []string) (takeout.Export, error) {
	var export takeout.Export
	for _, path := range parts {
		if !library.IsPart(path) {
			return export, NotAPartError{Path: path}
		}
		info, err := os.Stat(path)
		if err != nil {
			return export, err
		}
		export.Parts = append(export.Parts, takeout.Part{Filename: filepath.Base(path), Size: info.Size()})
		export.Bytes += info.Size()
	}
	return export, nil
}

// zipsImport is the import of the parts whose work dir is key.
func zipsImport(key string) string { return "zips/" + key }

// zipsKey names the work dir of a takeout's parts by their names and sizes,
// in any order, and the profile they go in: the same parts, wherever they
// are now, carry on in it; into another profile, they come again.
func zipsKey(profile string, parts []takeout.Part) string {
	names := []string{profile}
	for _, p := range parts {
		names = append(names, fmt.Sprintf("%s %d", p.Filename, p.Size))
	}
	slices.Sort(names[1:])
	sum := sha256.Sum256([]byte(strings.Join(names, "\n")))
	return hex.EncodeToString(sum[:8])
}
