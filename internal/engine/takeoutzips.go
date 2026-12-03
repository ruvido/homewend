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

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/takeout"
)

// ErrNoZips is a takeout's import asked with no zip.
var ErrNoZips = errors.New("no takeout zip given")

// ImportTakeout brings into profile the photos of a takeout downloaded by
// hand: its .zip files, as takeout.google.com gave them. They go through
// what a download goes through once its parts are here, unpacked one at a
// time and placed; the zips are the person's and are read, never changed or
// deleted. Stopped, it carries on where it was: a zip unpacked is not
// unpacked again, and a photo the library has is not placed twice.
func ImportTakeout(ctx context.Context, zips []string, profile string, emit progress.Func) (Result, error) {
	if err := CheckProfile(profile); err != nil {
		return Result{}, err
	}
	if len(zips) == 0 {
		return Result{}, ErrNoZips
	}
	root, err := LibraryHere()
	if err != nil {
		return Result{}, err
	}
	// The zips as parts of an export, so that the room is counted as a
	// download's: one more zip than the photos, as one is unpacked.
	var export takeout.Export
	for _, path := range zips {
		info, err := os.Stat(path)
		if err != nil {
			return Result{}, err
		}
		export.Parts = append(export.Parts, takeout.Part{Filename: filepath.Base(path), Size: info.Size()})
	}
	work := filepath.Join(root, library.WorkDir, "zips", zipsKey(export.Parts))
	st, err := loadState(work)
	if err != nil {
		return Result{}, err
	}
	if err := (Fetch{Library: root, Export: export}).checkSpace(st); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(filepath.Join(root, profile), 0o755); err != nil {
		return Result{}, err
	}
	// The manifest travels in one of the zips, if the person has it: the
	// first that holds archive_browser.html. Without it nothing is counted
	// by year, and nothing verified.
	var manifest library.Manifest
	for _, path := range zips {
		if m, err := library.ParseManifestZip(path); err == nil {
			manifest = m
			break
		}
	}
	// Google's account is not written in the zips: they are named, as a
	// folder imported is, by the folder they are in.
	opt := library.Options{Account: sourceOf(filepath.Dir(zips[0])), Profile: profile, SeparateMessaging: true}
	fl, err := openFiling(ctx, root, profile, work, &st, manifest, opt, emit)
	if err != nil {
		return Result{}, err
	}
	defer fl.catalog.Close()
	for i, path := range zips {
		part := export.Parts[i]
		if st.Unpacked[part.Filename] {
			emit.Emit(already(part, i+1, len(zips)))
			continue
		}
		// shortcut: a zip is not stopped halfway, only between two; a stop
		// inside one waits for it to be unpacked.
		if err := ctx.Err(); err != nil {
			return Result{Organized: fl.organized}, err
		}
		if err := fl.unpack(path, i+1, len(zips), emit); err != nil {
			return Result{Organized: fl.organized}, err
		}
		if err := fl.unpacked(ctx, part.Filename, emit); err != nil {
			return Result{Organized: fl.organized}, err
		}
	}
	result, err := fl.finish(ctx, manifest, emit)
	if result.Organized.Placed > 0 {
		// The profile is offered by the window, as after a card's import.
		if kept := rememberProfile(profile); kept != nil {
			log.Printf("takeout import: profile %s not kept: %v", profile, kept)
		}
	}
	return result, err
}

// zipsKey names the work dir of a set of zips by their names and sizes, in
// any order: the same zips, wherever they are now, carry on in it.
func zipsKey(parts []takeout.Part) string {
	names := make([]string, len(parts))
	for i, p := range parts {
		names[i] = fmt.Sprintf("%s %d", p.Filename, p.Size)
	}
	slices.Sort(names)
	sum := sha256.Sum256([]byte(strings.Join(names, "\n")))
	return hex.EncodeToString(sum[:8])
}
