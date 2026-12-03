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

// ErrNoZips is a takeout's import asked with no part.
var ErrNoZips = errors.New("no takeout zip given")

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
	var export takeout.Export
	for _, path := range parts {
		info, err := os.Stat(path)
		if err != nil {
			return Result{}, err
		}
		export.Parts = append(export.Parts, takeout.Part{Filename: filepath.Base(path), Size: info.Size()})
		export.Bytes += info.Size()
	}
	work := filepath.Join(root, library.WorkDir, "zips", zipsKey(profile, export.Parts))
	st, err := loadState(work)
	if err != nil {
		return Result{}, err
	}
	// The parts are on a disk already: the room is what their photos and
	// videos take once unpacked, each moved, not copied, into the library.
	var need int64
	for i, path := range parts {
		if st.Unpacked[export.Parts[i].Filename] {
			continue
		}
		n, err := library.MediaBytes(path)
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
	opt := library.Options{Account: sourceOf(filepath.Dir(parts[0])), Profile: profile, SeparateMessaging: true}
	fl, err := openFiling(ctx, root, profile, work, &st, manifest, opt, emit)
	if err != nil {
		return Result{}, err
	}
	defer fl.catalog.Close()
	fl.others = true
	// The parts' bytes gone through, for the window's bar and time left.
	var moved int64
	fresh := false
	for i, path := range parts {
		part := export.Parts[i]
		if st.Unpacked[part.Filename] {
			emit.Emit(already(part, i+1, len(parts)))
		} else {
			fresh = true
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
	if fresh {
		// What these parts hold in the library, for a run that opens none.
		st.Filed += o.Placed + o.Skipped
		err = st.save(work)
	} else {
		// Nothing opened: all they hold is in already.
		o.Skipped += st.Filed
	}
	if o.Placed > 0 {
		// The profile is offered by the window, as after a card's import.
		if kept := rememberProfile(profile); kept != nil {
			log.Printf("takeout import: profile %s not kept: %v", profile, kept)
		}
	}
	return result, err
}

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
