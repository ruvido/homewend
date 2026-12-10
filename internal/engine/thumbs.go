// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
// again when the library has changed, or a phone is paired. While an import
// changes it without pause, listing it takes no more than a twentieth of the
// time.
func KeepThumbnails(ctx context.Context) {
	forgetJPEGScreens()
	// Tried and not made, a file no decoder reads: not again this run.
	failed := map[string]bool{}
	seen := ""
	var screens map[int][]string
	for {
		rest := thumbsEvery
		// Not read, they are as they were: no reason to list the library again.
		if paired, err := pairedScreens(); err == nil {
			screens = paired
		}
		now, err := LibraryChanges()
		// A phone paired since, or asking for another size, is a reason to
		// look again, as a change is. A map prints sorted by its keys.
		if looked := now + "/" + fmt.Sprint(screens); err == nil && looked != seen {
			listing, ok := makeThumbnails(ctx, now, screens, failed)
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
// screen copies of the photos of screens' profiles, by the short edge of the
// screen they are for (pairedScreens), and says how long listing it took and
// whether it was there to the end. It stops, for the caller to begin again,
// when the library changes: another chosen, a newer photo.
func makeThumbnails(ctx context.Context, changes string, screens map[int][]string, failed map[string]bool) (listing time.Duration, ok bool) {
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
	// As it came, for a phone, and with its edit, for the window: a phone's
	// small copy is made with the window's (cached), never alone.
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
	var mu sync.Mutex // of again and failed, for the screen copies made at once
	// stop waits while others' pictures are made, and says whether to stop:
	// ctx ended, or the library changed.
	stop := func() bool {
		// Those on the screen, and those a phone asks for, first: it works
		// while no one else does.
		for (len(thumbSlots) > int(aheadMaking.Load()) || othersAsked.Load() > 0) && ctx.Err() == nil {
			time.Sleep(50 * time.Millisecond)
		}
		if ctx.Err() != nil {
			return true
		}
		mu.Lock()
		defer mu.Unlock()
		if time.Now().After(again) {
			if now, err := LibraryChanges(); err == nil && now != changes {
				return true
			}
			again = time.Now().Add(thumbsEvery)
		}
		return false
	}
	// fail marks name not made; false when the library's disk is taken out,
	// and none of the rest is there to be tried.
	fail := func(name string) bool {
		if libraryAway(root, s.Filled) {
			return false
		}
		mu.Lock()
		failed[name] = true
		mu.Unlock()
		return true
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
				if !fail(thumb.Edited(shownName(p.Hash, "", p.Negative), edit)) {
					return listing, false
				}
			}
		}
	}
	set(len(photos))
	// Then the screen copies of the photos a phone keeps, for it to find
	// them made: of each size, the newest that fit in the cache, made oldest
	// first, so the cache, deleting those made longest ago, deletes the
	// newest last.
	for _, short := range slices.Sorted(maps.Keys(screens)) {
		dir := screenDir(short)
		folder, err := picturesDir(dir.name)
		if err != nil {
			return listing, true
		}
		ahead := screensAhead(folder, len(screens))
		var newest []library.Photo
		for _, p := range photos {
			if len(newest) == ahead {
				break
			}
			if slices.Contains(screens[short], p.Profile) {
				newest = append(newest, p)
			}
		}
		made := thumb.Kept(folder)
		// failedAs is the name p's copy not made is remembered by.
		failedAs := func(p library.Photo) string { return dir.name + "/" + shownName(p.Hash, "", p.Negative) }
		var left []library.Photo
		for _, p := range slices.Backward(newest) {
			if !made[shownName(p.Hash, "", p.Negative)] && !failed[failedAs(p)] {
				left = append(left, p)
			}
		}
		// Several at once, in the slots a phone's asked take (allMaking): the
		// window keeps its own.
		turn := func() (func(), error) {
			end, err := allMaking.take(ctx, "")
			if err != nil {
				return nil, err
			}
			aheadMaking.Add(1)
			return func() { aheadMaking.Add(-1); end() }, nil
		}
		var (
			next  atomic.Int64
			ended atomic.Bool // stopped, or the library away
			away  atomic.Bool
			wg    sync.WaitGroup
		)
		for range allMaking.n {
			wg.Go(func() {
				for i := int(next.Add(1)) - 1; i < len(left) && !ended.Load(); i = int(next.Add(1)) - 1 {
					p := left[i]
					// A phone that asks for another size stops them, a new one at its
					// first screen copy: read at each, a few hundred bytes against
					// half a second's making.
					if paired, err := pairedScreens(); stop() || err == nil && fmt.Sprint(paired) != fmt.Sprint(screens) {
						ended.Store(true)
						return
					}
					// Ahead: a raw file still developed has the camera's picture, and
					// waits for the library's development rather than going before it.
					if _, _, err := phoneCopy(Ahead(ctx), dir, root, p.Key(), p.Negative, turn); err != nil && ctx.Err() == nil && !fail(failedAs(p)) {
						away.Store(true)
						ended.Store(true)
					}
				}
			})
		}
		wg.Wait()
		if ended.Load() {
			return listing, !away.Load()
		}
	}
	return listing, true
}

// aheadMaking are the screen copies made ahead holding a slot of allMaking:
// stop waits for the slots of thumbSlots taken by others.
var aheadMaking atomic.Int32

// screensAhead is how many screen copies are made in folder before a phone
// asks: of half of cacheBudget, the rest left to the previews and the raw
// files developed, its share of the sizes phones ask for, at what a copy
// there takes on average; screenBytes while there is none. Past it, the
// older photos' copies are made when a phone asks.
func screensAhead(folder string, sizes int) int {
	var bytes, n int64
	filepath.WalkDir(folder, func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && !strings.HasSuffix(path, ".tmp") {
			if info, err := e.Info(); err == nil {
				bytes += info.Size()
				n++
			}
		}
		return nil
	})
	one := int64(screenBytes)
	if n > 0 {
		one = max(1, bytes/n)
	}
	return int(cacheBudget / 2 / int64(max(1, sizes)) / one)
}

// screenBytes is what a screen copy takes before any is made to say: one for
// a screen 1440 pixels across, the larger of the two common ones, as WebP
// (292 KB, median of 12 photos of a real library; 203 KB of 59 at 1080,
// measured 10/12). Counted too large for a smaller screen, the next look
// makes the rest.
const screenBytes = 300 << 10

// pairedInto is whether a phone is paired into profile: read when a picture
// is made, a few hundred bytes against its decode.
func pairedInto(profile string) bool {
	phones, _ := LoadPhones()
	return slices.ContainsFunc(phones.Phones, func(p Phone) bool { return p.Profile == profile })
}

// pairedScreens are the profiles a phone is paired into, sorted, by the short
// edge of the screen their phones last asked screen copies for: 0 for one
// that never said it.
func pairedScreens() (map[int][]string, error) {
	phones, err := LoadPhones()
	out := map[int][]string{}
	for _, p := range phones.Phones {
		out[p.Short] = append(out[p.Short], p.Profile)
	}
	for short, profiles := range out {
		slices.Sort(profiles)
		out[short] = slices.Compact(profiles)
	}
	return out, err
}
