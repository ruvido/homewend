// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/thumb"
)

// Thumbs is how many photos of the library have been given a thumbnail, or
// cannot be.
type Thumbs struct {
	Done int `json:"done"`
	Of   int `json:"of"`
}

var thumbs struct {
	sync.Mutex
	Thumbs
}

// ThumbsMade is where KeepThumbnails is.
func ThumbsMade() Thumbs {
	thumbs.Lock()
	defer thumbs.Unlock()
	return thumbs.Thumbs
}

// thumbsEvery is how often the library is asked whether it changed.
var thumbsEvery = 2 * time.Second

// KeepThumbnails makes the thumbnails the library lacks, newest photo first,
// one at a time, until ctx ends: seen for the first time, a photo has its own;
// then the screen copies of the profiles a phone is paired into. It looks
// again when the library has changed, or a phone is paired. While an import changes it
// without pause, listing it takes no more than a twentieth of the time.
func KeepThumbnails(ctx context.Context) {
	// Tried and not made, a file no decoder reads: not again this run.
	failed := map[string]bool{}
	seen := ""
	for {
		rest := thumbsEvery
		profiles := pairedProfiles()
		now, err := LibraryChanges()
		// A phone paired since is a reason to look again, as a change is.
		if looked := now + "/" + strings.Join(profiles, "/"); err == nil && looked != seen {
			listing, ok := makeThumbnails(ctx, now, profiles, failed)
			if rest = max(rest, 20*listing); ok {
				seen = looked
			} else {
				// No library, or its disk taken out: the same, back, is looked at.
				seen = ""
				setThumbs(Thumbs{})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(rest):
		}
	}
}

func setThumbs(t Thumbs) {
	thumbs.Lock()
	thumbs.Thumbs = t
	thumbs.Unlock()
}

// makeThumbnails makes them for the library as it is at changes, then the
// screen copies of profiles' photos, and says how long listing it took and
// whether it was there to the end. It stops, for the caller to begin again,
// when the library changes: another chosen, a newer photo.
func makeThumbnails(ctx context.Context, changes string, profiles []string, failed map[string]bool) (listing time.Duration, ok bool) {
	began := time.Now()
	root, err := DefaultLibrary()
	if err != nil || root == "" {
		return 0, false
	}
	s, err := LoadSettings()
	if err != nil || libraryAway(root, s.Filled) {
		return 0, false
	}
	c, _, err := openLibrary()
	if err != nil || c == nil {
		return 0, false
	}
	photos, err := c.Page(library.Filter{})
	c.Close()
	if err != nil {
		return 0, false
	}
	folder, err := picturesDir(thumbsDir.name)
	if err != nil {
		return 0, false
	}
	kept := thumb.Kept(folder)
	var todo []library.Photo
	// As it came, for a phone; with its edit, for the window.
	lacks := func(p library.Photo, edit string) bool {
		name := thumb.Edited(shownName(p.Hash, "", p.Negative), edit)
		return !kept[name] && !failed[name]
	}
	developLibrary(root, photos)
	for _, p := range photos {
		if lacks(p, "") || lacks(p, p.Edit) {
			todo = append(todo, p)
		}
	}
	set := func(done int) { setThumbs(Thumbs{Done: done, Of: len(photos)}) }
	listing = time.Since(began)
	again := time.Now().Add(max(thumbsEvery, 20*listing))
	// stop waits while others' pictures are made, and says whether to stop:
	// ctx ended, or the library changed.
	stop := func() bool {
		// Those on the screen first: it works while no one else does.
		for len(thumbSlots) > 0 && ctx.Err() == nil {
			time.Sleep(50 * time.Millisecond)
		}
		if ctx.Err() != nil {
			return true
		}
		if time.Now().After(again) {
			if now, err := LibraryChanges(); err == nil && now != changes {
				return true
			}
			again = time.Now().Add(thumbsEvery)
		}
		return false
	}
	for i, p := range todo {
		set(len(photos) - len(todo) + i)
		if stop() {
			return listing, true
		}
		for _, edit := range slices.Compact([]string{p.Edit, ""}) {
			if !lacks(p, edit) {
				continue
			}
			// With an edit, what is not kept was drawn as it came; the
			// camera's picture of a raw file still developed is no failure.
			if file, made, err := Thumbnail(ctx, p.Key(), edit, library.PositiveName(p.Negative)); err != nil || (edit != "" || p.Negative != "") && !made && !standsIn(file) {
				// The disk taken out: none of the rest is there to be tried.
				if libraryAway(root, s.Filled) {
					return listing, false
				}
				failed[thumb.Edited(shownName(p.Hash, "", p.Negative), edit)] = true
			}
		}
	}
	set(len(photos))
	// Then the screen copies of the photos a phone keeps, for it to find
	// them made: the newest that fit in the cache.
	screens, err := picturesDir(screensDir.name)
	if len(profiles) == 0 || err != nil {
		return listing, true
	}
	made := thumb.Kept(screens)
	ahead := screensAhead
	for _, p := range photos {
		if !slices.Contains(profiles, p.Profile) {
			continue
		}
		if ahead--; ahead < 0 {
			break
		}
		name := shownName(p.Hash, "", p.Negative)
		if made[name] || failed[screensDir.name+"/"+name] {
			continue
		}
		if stop() {
			return listing, true
		}
		k := p.Key()
		if _, _, err := cached(ctx, screensDir, p.Hash, drawing{negative: p.Negative}, func() (string, string, error) {
			return pictureOf(k, os.Stat)
		}); err != nil && ctx.Err() == nil {
			if libraryAway(root, s.Filled) {
				return listing, false
			}
			failed[screensDir.name+"/"+name] = true
		}
	}
	return listing, true
}

// screensAhead is how many screen copies are made before a phone asks:
// three quarters of cacheBudget, at some 150 KB each.
// shortcut: by a mean size, not the bytes made; past it, the older photos'
// copies are made when a phone asks, as before.
var screensAhead = int(cacheBudget * 3 / 4 / (150 << 10))

// pairedProfiles are the profiles a phone is paired into, sorted.
func pairedProfiles() []string {
	phones, _ := LoadPhones()
	var out []string
	for _, p := range phones.Phones {
		out = append(out, p.Profile)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
