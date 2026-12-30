// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/raw"
)

// ErrNoLink is a hard link the disk refused: the folder is on another disk
// than the library, or on a disk that has none.
var ErrNoLink = errors.New("the disk refused a hard link")

// Imported is what an import did.
type Imported struct {
	Placed  int   `json:"placed"`  // photos and videos now in the library
	Bytes   int64 `json:"bytes"`   // they take, counted once each
	Undated int   `json:"undated"` // of them, with no date the camera wrote
	// Of them, a camera's raw files and the videos: the rest are photos.
	Raw    int `json:"raw"`
	Videos int `json:"videos"`
	// Of them, those dated by a guess: another app's date, a file's name.
	Guessed int `json:"guessed,omitempty"`
	// The albums the photos in were filed in, new or already there.
	Albums int `json:"albums,omitempty"`
	// Last is the photo the last file is, by hash: of a preview its original
	// stands for, the original.
	Last string `json:"-"`
	Counts
}

// redate gives a photo of the library its date, and counts it.
func (done *Imported) redate(root string, catalog *Catalog, k Key, when time.Time, opt Options) error {
	if err := redateInLibrary(root, catalog, k, Capture{When: when, Source: FromGiven}, opt); err != nil {
		return err
	}
	done.Redated++
	return nil
}

// ImportOptions are how an import brings files in.
type ImportOptions struct {
	// Link gives each file a second name in the library instead of a copy:
	// no space, the same disk needed.
	Link bool
	// Fits is asked before each copy whether the library's disk has room.
	Fits func(size int64) error
	// What the person said, as the look before it heard it.
	Asked
	// Hashes are what a look before read of the folder, when it did: the
	// dates that decide a group are not read again.
	Hashes Hashes
}

// arrivals is where a file from a folder waits, copied and read back, for
// Organize to place it: inside the library, so placing it is a rename.
func arrivals(root string) string { return filepath.Join(root, WorkDir, "import") }

// Import brings f's photos and videos into the library at root, one at a
// time. Each is read once to know its content: one the library already
// holds is not copied again. A new one is copied into the library and read
// back — or, with link, given a second name there, which costs no space and
// needs the same disk — then placed by Organize, which files it by its date.
// Nothing in the folder is changed.
//
// One at a time, so that a card taken out halfway, or a stop asked through
// ctx, leaves in the library every photo already in, and the next run brings
// the rest. fits is asked before each copy whether the library's disk has
// room for it.
func Import(ctx context.Context, f Folder, root string, catalog *Catalog, opt Options, how ImportOptions, emit progress.Func) (Imported, error) {
	done := Imported{Counts: Counts{Unreadable: f.Unreadable, Catalogs: f.Catalogs}}
	// A name the folder does not have, or has twice, is said before
	// anything is copied.
	dates, err := given(how.Redates, f)
	if err != nil {
		return done, err
	}
	back, err := how.bringsBack(f)
	if err != nil {
		return done, err
	}
	// What a stopped run left here was never placed: it starts again.
	if err := os.RemoveAll(arrivals(root)); err != nil {
		return done, err
	}
	defer os.RemoveAll(arrivals(root))
	// A project's icons, an app's previews: left where they are, as the
	// look said, unless chosen. A date is read only where it decides a
	// group, a card's DCIM never; once stopped, none: the copy below
	// stops before its first file.
	type said struct {
		when   time.Time
		source DateSource
		ok     bool
	}
	read := map[string]said{}
	dateOf := func(path string) (time.Time, DateSource, bool) {
		s, there := read[path]
		if !there {
			s.when, s.source, s.ok = how.Hashes.dateOf(path)
			read[path] = s
		}
		return s.when, s.source, s.ok
	}
	groups, err := classify(f, func(path string) bool {
		if ctx.Err() != nil {
			return false
		}
		_, source, ok := dateOf(path)
		return ok && source.certain()
	}, how.Choice, emit)
	if err != nil {
		return done, err
	}
	// Stopped while dates were read: the groups are not what the look said.
	if err := ctx.Err(); err != nil {
		return done, err
	}
	in := chosen(f, groups, how.Choice)
	// The dates of the photos whose camera wrote none, as the look said them.
	// Under DCIM only the name's is proposed: a card is not read twice for it.
	asking := slices.DeleteFunc(slices.Clone(groups), func(g Group) bool {
		_, asked := how.Dating[g.Folder]
		return underDCIM(g.Folder) && !asked
	})
	// With no look before, the videos and raws outside DCIM are read here.
	var unread []string
	for _, g := range asking {
		for _, p := range g.Paths {
			_, looked := how.Hashes.known(p)
			if _, there := read[p]; !there && !looked {
				unread = append(unread, p)
			}
		}
	}
	for i, p := range unread {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		emit.Emit(progress.Event{Stage: progress.Read, N: i + 1, Of: len(unread)})
		dateOf(p)
	}
	captures, err := undatedAs(datingsOf(f, asking, dateOf), how.Dating)
	if err != nil {
		return done, err
	}
	// The originals of previews the library has, and the previews of
	// originals it has: read once.
	pairs, err := catalog.pairsOf(ctx, f, root, opt.Profile, how.Hashes, emit)
	if err != nil {
		return done, err
	}
	done.MissingVideos = pairs.missing
	for _, film := range pairs.films {
		if f.comesFrom(film.path, in) {
			if err := catalog.giveKnown(film.Key, film.says, root, pairs.given, opt); err != nil {
				return done, err
			}
		}
	}
	albums := map[string]bool{}
	done.LeftOut = leftOut(groups, in)
	items := slices.DeleteFunc(slices.Clone(f.Items), func(item Item) bool { return !in[item.Path] })
	seen := map[string]bool{}
	// The photos this run brought in: a twin of one gives it its marks too.
	came := map[string]bool{}
	// Those that stayed out as deleted, by path: their app's picture beside
	// them does too.
	out := map[string]Held{}
	// The run's pace: its files' bytes gone through, each read once to be
	// known and, when new, once to be copied, half of its size for each.
	sizes := make([]int64, len(items))
	var all, handled int64
	for i, item := range items {
		sizes[i] = sizeOf(item.Path)
		all += sizes[i]
	}
	// What an app kept beside its photos goes through once, copied.
	kept, keptBytes := f.keptFor(in)
	all += keptBytes
	moved := func(n int64) { emit.Emit(progress.Event{Stage: progress.Moved, Done: n, Total: all}) }
	for i, item := range items {
		if i > 0 {
			handled += sizes[i-1]
		}
		moved(handled)
		if err := ctx.Err(); err != nil {
			return done, err
		}
		item = item.dated()
		if c, ok := captures[item.Path]; ok && !item.decided && !c.yields(item.Capture) {
			item.Capture = c
		}
		// A file of a few GB is minutes on a card, read once to know it and
		// once to copy it: its bytes are told, at most a few times a second.
		// A photo done within the first quarter of a second tells none: a
		// card of small files would flash its first bytes at each one.
		last, told, copying := time.Now(), false, false
		size := sizes[i]
		tell := func(n int64) {
			if now := time.Now(); now.Sub(last) > 250*time.Millisecond || (told && n == size) {
				last, told = now, true
				// The pace first: the line said with the Copy carries it.
				if copying {
					moved(handled + size/2 + n/2)
				} else {
					moved(handled + n/2)
				}
				emit.Emit(progress.Event{Stage: progress.Copy, N: i + 1, Of: len(items), Name: filepath.Base(item.Path), Done: n, Total: size})
			}
		}
		emit.Emit(progress.Event{Stage: progress.Copy, N: i + 1, Of: len(items), Name: filepath.Base(item.Path)})
		item = pairs.saying(item)
		hash := item.Hash
		if hash == "" {
			var err error
			if hash, err = hashReading(item.Path, tell); err != nil {
				done.Unreadable++
				continue
			}
		}
		when, dated := dates[item.Path]
		hash, held, err := pairs.held(catalog, root, opt.Profile, item.Path, hash)
		if err != nil {
			return done, err
		}
		if was, is := out[item.besides]; is && !held.Known {
			held = was
		}
		key := Key{hash, opt.Profile}
		done.Last = hash
		v := done.judge(seen, hash, f.Root, item.Path, held, back(item.Path))
		if v == staysOut {
			out[item.Path] = held
			continue
		}
		// A preview of an original in the library already: the original
		// takes what the preview says, as it does coming in after it; once
		// the preview is beside it, when it comes too: a run killed between
		// the two brings it at the next.
		speak := func() error { return nil }
		if o, paired := pairs.original[item.Path]; paired {
			says := o.said(item)
			speak = func() error { return catalog.giveKnown(o.Key, says, root, pairs.given, opt) }
			if o.beside {
				item = item.besideIts(cmp.Or(f.appNamed(item.Path), item.preview.app), "", o.taken)
			}
		}
		if v != comesIn {
			if err := speak(); err != nil {
				return done, err
			}
		}
		if v == inLibrary {
			// Already in this library, and the card is a source too: hiding
			// the account it came from first does not hide it.
			if err := catalog.addOwner(key, opt.Account); err != nil {
				return done, err
			}
		}
		// A date given to a photo already in, or to a twin under its other
		// name: the likeliest case, seen as 2018 in the library after a
		// first import.
		if v != comesIn {
			if dated {
				if err := done.redate(root, catalog, key, when, opt); err != nil {
					return done, err
				}
			}
			for _, a := range item.Albums {
				albums[a] = true
			}
			if item.preview == nil && item.beside == "" {
				if err := catalog.keepName(key, filepath.Base(item.Path)); err != nil {
					return done, err
				}
			}
			if v == twin && came[hash] && item.version == "" {
				if err := catalog.giveMarks(key, item.Marks); err != nil {
					return done, err
				}
			}
			// What its source says of it, the twin's too: a run stopped and
			// started again still files the photos already in, and one in from
			// a plain folder has its app's marks, albums and words after.
			if _, paired := pairs.original[item.Path]; !paired || item.beside != "" {
				for _, says := range append([]Item{item}, item.more...) {
					if err := catalog.giveKnown(key, says.dated(), root, pairs.given, opt); err != nil {
						return done, err
					}
				}
			}
			if _, err := pairs.settle(root, catalog, key, item.Path, false, opt); err != nil {
				return done, err
			}
			continue
		}
		// Brought back, it is filed as new. The arrivals were emptied, so it
		// is no move left halfway either. What its source knows comes with
		// it: a date the camera did not write, its albums, its sidecar, its marks.
		arrival := Item{Capture: item.Capture, Albums: item.Albums, Sidecar: item.Sidecar, Shared: item.Shared, Marks: item.Marks, Again: held.Deleted, Arrival: true, preview: item.preview, described: item.described, version: item.version, adjusted: item.adjusted}
		// The app the photo came through, as its source said, else its name.
		name := item.name()
		if arrival.Capture.Origin == "" {
			arrival.Capture.Origin = OriginOf("", name)
		}
		if dated {
			arrival.Capture.When, arrival.Capture.Source = when, FromGiven
		}
		copying = true
		// In another library, it is not copied again: its file there is
		// given a second name, or a copy where the disk has no hard links.
		src, link := item.Path, how.Link
		shared := ""
		if held.Elsewhere != "" {
			if shared, err = Shared(catalog, root, hash, item.Path); err != nil {
				return done, err
			}
		}
		if shared != "" {
			src, link = shared, true
		}
		placed, err := bringIn(src, name, hash, i, root, catalog, opt, link, how.Fits, arrival, tell)
		if shared != "" && errors.Is(err, ErrNoLink) {
			placed, err = bringIn(src, name, hash, i, root, catalog, opt, false, how.Fits, arrival, tell)
		}
		// Copied after all, or not placed: no second name of another's file.
		if held.Elsewhere != "" && (err != nil || placed.Bytes > 0) {
			if done.Shared[held.Elsewhere]--; done.Shared[held.Elsewhere] == 0 {
				delete(done.Shared, held.Elsewhere)
			}
		}
		if err != nil {
			return done, err
		}
		if err := speak(); err != nil {
			return done, err
		}
		if item.preview == nil && item.beside == "" {
			if err := catalog.keepName(key, name); err != nil {
				return done, err
			}
		}
		if item.version != "" {
			pairs.given[hash] = append(pairs.given[hash], item.givenBy())
		}
		for _, says := range item.more {
			if err := catalog.giveKnown(key, says.dated(), root, pairs.given, opt); err != nil {
				return done, err
			}
		}
		// The original of previews the library has takes their place, or stands
		// beside them, shown as the app showed it.
		replaced, err := pairs.settle(root, catalog, key, item.Path, true, opt)
		if err != nil {
			return done, err
		}
		if replaced {
			done.Replaced++
		}
		came[hash] = true
		done.Placed += placed.Placed
		done.Bytes += placed.Bytes
		done.Undated += placed.Undated
		done.Videos += placed.Videos
		done.Raw += placed.Raw
		filed, err := catalog.Photo(key)
		if err != nil {
			return done, err
		}
		if filed.Kind == DateGuessed {
			done.Guessed++
		}
		for _, a := range item.Albums {
			albums[a] = true
		}
		// A date given goes beside the copy too, for the photo apps that
		// read it there.
		if filed.Source == FromGiven {
			if err := writeXMP(filepath.Join(root, filepath.FromSlash(filed.Path)), filed.Taken); err != nil {
				return done, err
			}
		}
		if dated {
			done.Redated++
		}
		// Its month, for the window that counts what came in by month: as
		// it was filed, the catalog's date. bringIn dates it as the look
		// does (the date given, else the camera's), so the two agree.
		emit.Emit(filedEvent(item.Path, filed.Source, filed.Taken))
	}
	if len(items) > 0 {
		handled += sizes[len(items)-1]
	}
	// What the app kept beside the photos, once they are in.
	// Said before the first file, which may be a large one.
	n := 0
	if len(kept) > 0 {
		emit.Emit(progress.Event{Stage: progress.Keep, Of: len(kept)})
	}
	if err := done.keep(ctx, kept, root, how.Fits, func(b int64) {
		handled += b
		moved(handled)
		n++
		emit.Emit(progress.Event{Stage: progress.Keep, N: n, Of: len(kept)})
	}); err != nil {
		return done, err
	}
	moved(all)
	done.Albums = len(albums)
	done.end(done.Placed)
	return done, nil
}

// keep copies the files an app kept beside its photos into the library's
// metadata folder, as they were: what the library does not read yet is not
// lost. One there already, the same size, is not copied again; one that
// cannot be read is counted and passed over, as a photo would be. read hears
// each file's bytes as it is done with.
func (done *Imported) keep(ctx context.Context, files []KeptFile, root string, fits func(int64) error, read func(int64)) error {
	into := filepath.Join(root, WorkDir, "metadata")
	for _, k := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		size := k.Size
		dst, err := safeJoin(into, k.As)
		if err != nil {
			return err
		}
		if info, err := os.Stat(dst); err != nil || info.Size() != size {
			if err := fits(size); err != nil {
				return err
			}
			if _, err := copyFile(k.Path, dst, nil); err != nil {
				os.Remove(dst)
				done.Unreadable++
				read(size)
				continue
			}
		}
		done.Kept++
		done.KeptBytes += size
		read(size)
	}
	return nil
}

// filedBy is the date a file is filed by: what its source knows of it,
// known, unless the file's own date, when it has one, is surer: any over
// none, the camera's over a guess. The look and the copy agree through it.
func filedBy(known Capture, when time.Time, source DateSource, ok bool) Capture {
	if ok && (known.Source == NoDate || known.Source.Guessed() != "" && source.Guessed() == "") {
		known.When, known.Source = when, source
	}
	return known
}

// fileKnownInAlbums is fileInAlbums for the photo k, already filed in the
// library at root. One the library lists and does not hold is left: its
// albums come with it.
func fileKnownInAlbums(k Key, albums []string, root string, catalog *Catalog, opt Options) error {
	if len(albums) == 0 {
		return nil
	}
	path, known, err := catalog.PathOf(k)
	if err != nil || !known {
		return err
	}
	home := filepath.Join(root, filepath.FromSlash(path))
	if !exists(home) {
		return nil
	}
	return new(Organized).fileInAlbums(home, k, albums, root, catalog, opt)
}

// filedEvent says that the file at path is in the library, by the year and
// month it is filed under, taken, from source; none when it has no date.
// What it is goes in its note, for the window's counts of videos.
func filedEvent(path string, source DateSource, taken time.Time) progress.Event {
	e := progress.Event{Stage: progress.Filed, Note: kindOf(path)}
	if !taken.IsZero() {
		e.Name, e.N = strconv.Itoa(taken.Year()), monthOf(source, taken)
	}
	return e
}

// kindOf is what a file is beside a photo: "video", "raw", or "".
func kindOf(path string) string {
	switch {
	case IsVideo(path):
		return "video"
	case raw.Is(path):
		return "raw"
	}
	return ""
}

// Held is what a library knows of a photo: where it holds it, below the
// library's folder; Known, listed in the catalog; Deleted, listed and gone
// from the disk, or deleted for good from the Trash; Trashed, in the Trash,
// its file still there. Elsewhere, not in this library and in another, its
// file there: the profile of that library, the first by name.
type Held struct {
	Path                              string
	Known, Deleted, Trashed, Archived bool
	Elsewhere                         string
}

// Out is whether the photo is kept out of what comes in: deleted, or in
// the Trash.
func (h Held) Out() bool { return h.Deleted || h.Trashed }

// Holds is what the library of k's profile knows of the photo k; with no
// profile, what any library of them all does, one that has its file first. A
// disk that answers late is not a deletion. The look and the copy judge a
// photo here, alike.
func Holds(catalog *Catalog, root string, k Key) (Held, error) {
	found, err := heldRows(catalog.held, k.Hash)
	if err != nil {
		return Held{}, err
	}
	return judgeHeld(catalog, root, k, found[k.Hash])
}

// HoldsAll is Holds of each of hashes in profile's library, by hash, in one
// ask of the catalog: a phone asks about a thousand at a time.
func HoldsAll(catalog *Catalog, root, profile string, hashes []string) (map[string]Held, error) {
	list, err := json.Marshal(hashes)
	if err != nil {
		return nil, err
	}
	found, err := heldRows(catalog.heldAll, string(list))
	if err != nil {
		return nil, err
	}
	out := make(map[string]Held, len(hashes))
	for _, hash := range hashes {
		if out[hash], err = judgeHeld(catalog, root, Key{hash, profile}, found[hash]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// heldRows is the rows of the query held asks with arg, by hash.
func heldRows(held func() (*sql.Stmt, error), arg string) (map[string][]heldRow, error) {
	st, err := held()
	if err != nil {
		return nil, fmt.Errorf("reading the catalog: %w", err)
	}
	rows, err := st.Query(arg)
	if err != nil {
		return nil, fmt.Errorf("reading the catalog: %w", err)
	}
	defer rows.Close()
	found := map[string][]heldRow{}
	for rows.Next() {
		r := heldRow{Held: Held{Known: true}}
		var hash string
		if err := rows.Scan(&hash, &r.profile, &r.Path, &r.Trashed, &r.Archived, &r.Deleted); err != nil {
			return nil, err
		}
		found[hash] = append(found[hash], r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the catalog: %w", err)
	}
	return found, nil
}

// heldRow is a row of the catalog of a photo, in the library of profile.
type heldRow struct {
	Held
	profile string
}

// judgeHeld is Holds of k from all, the catalog's rows of its hash.
func judgeHeld(catalog *Catalog, root string, k Key, all []heldRow) (Held, error) {
	var mine Held
	elsewhere := ""
	for _, r := range all {
		h := r.Held
		_, gone := os.Lstat(filepath.Join(root, filepath.FromSlash(h.Path)))
		missing := errors.Is(gone, fs.ErrNotExist)
		if missing {
			// Moved as it was looked at, it is recorded elsewhere, or being moved.
			now, in, err := catalog.PathOf(Key{k.Hash, r.profile})
			if err != nil {
				return Held{}, err
			}
			if in {
				h.Path = now
			}
			missing = !exists(under(root, At(root, h.Path)))
		}
		h.Deleted = h.Deleted || !h.Trashed && missing
		switch {
		case r.profile != k.Profile && k.Profile != "":
			if !missing && (elsewhere == "" || r.profile < elsewhere) {
				elsewhere = r.profile
			}
		case !mine.Known || mine.Out():
			mine = h
		}
	}
	if !mine.Known || mine.Deleted {
		mine.Elsewhere = elsewhere
	}
	return mine, nil
}

// bringIn copies or links one file into the arrivals, under name, and places
// it as item, which holds all but its path, dated as filedBy says.
func bringIn(src, name, hash string, i int, root string, catalog *Catalog, opt Options, link bool, fits func(int64) error, item Item, copied func(int64)) (Organized, error) {
	// A folder of its own for each file: two cameras both name a photo
	// DSCF0001.JPG. Emptied once the file is placed.
	arrived := filepath.Join(arrivals(root), fmt.Sprint(i), name)
	defer os.RemoveAll(filepath.Dir(arrived))
	if err := os.MkdirAll(filepath.Dir(arrived), 0o755); err != nil {
		return Organized{}, err
	}
	if link {
		// The file a link points at, not the link: a second name for a
		// link would be a link into the folder.
		target, err := filepath.EvalSymlinks(src)
		if err != nil {
			return Organized{}, err
		}
		if err := hardLink(target, arrived); err != nil {
			return Organized{}, fmt.Errorf("%w: %v", ErrNoLink, err)
		}
		// Another name for what was read to know it.
		item.Hash = hash
	} else {
		if err := fits(sizeOf(src)); err != nil {
			return Organized{}, err
		}
		if _, err := copyFile(src, arrived, copied); err != nil {
			return Organized{}, fmt.Errorf("copying %s: %w", src, err)
		}
	}
	item.Path = arrived
	when, source, ok := fileDate(arrived, name)
	item.Capture = filedBy(item.Capture, when, source, ok)
	return Organize([]Item{item}, root, catalog, opt, nil)
}
