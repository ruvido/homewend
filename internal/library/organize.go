// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ruvido/homewend/internal/progress"
)

// Organized is what an organise pass produced.
type Organized struct {
	Placed  int   `json:"placed"`  // distinct photos now in the date layout
	Bytes   int64 `json:"bytes"`   // bytes those photos occupy, counted once each
	Linked  int   `json:"linked"`  // album entries pointing at them
	Copied  int   `json:"copied"`  // album entries that had to be copied, no hardlinks available
	Skipped int   `json:"skipped"` // duplicates that cost nothing because they were already there

	// Photos with no date anyone could establish. They are placed, not dropped,
	// under a folder that says so.
	Undated int `json:"undated"`
	// Of those placed, the videos and a camera's raw files, as an import
	// counts them.
	Videos int `json:"videos"`
	Raw    int `json:"raw"`
	// Of those placed, the ones whose date is a guess.
	Guessed int `json:"guessed"`
	// Where each date came from, so the app can say how much it is guessing.
	BySource map[DateSource]int `json:"by_source"`
	// What made each photo. A quarter of a real library arrives through chats,
	// and the user deserves to be told rather than to scroll past it.
	ByOrigin map[Origin]int `json:"by_origin"`
}

// Add counts another pass in with this one.
func (o *Organized) Add(more Organized) {
	o.Placed += more.Placed
	o.Bytes += more.Bytes
	o.Linked += more.Linked
	o.Copied += more.Copied
	o.Skipped += more.Skipped
	o.Undated += more.Undated
	o.Videos += more.Videos
	o.Raw += more.Raw
	o.Guessed += more.Guessed
	if o.BySource == nil {
		o.BySource = map[DateSource]int{}
	}
	for source, n := range more.BySource {
		o.BySource[source] += n
	}
	if o.ByOrigin == nil {
		o.ByOrigin = map[Origin]int{}
	}
	for origin, n := range more.ByOrigin {
		o.ByOrigin[origin] += n
	}
}

// Options for an organise pass.
type Options struct {
	// Account is the source the photos came from, "google/<address>", or
	// "local/<name>" for a card or a folder imported: the
	// catalog keeps it as their badge, and the window shows or hides them.
	Account string

	// Profile is whose photos these are: the folder of the library they go
	// in, "<root>/<profile>/…". Empty puts them at the root, as before
	// profiles.
	Profile string

	// The timezone the dates are read in. Google's sidecars are UTC, and the
	// user thinks in local time: a photo taken at half past midnight in Rome is
	// 22:30 the previous day in UTC, so filing by UTC puts it in the wrong day
	// and, on New Year's Eve, the wrong year.
	//
	// Nil means the machine's own timezone, which is right for the common case
	// of someone rescuing their own library on their own computer. It is a
	// setting rather than a guess because the honest answer — what zone was the
	// camera in — is not in the export: no sidecar carries one, and on the
	// library measured here not a single file had GPS coordinates to infer it
	// from.
	Location *time.Location

	// SeparateMessaging puts WhatsApp, Signal and Telegram pictures under
	// "messaging/" instead of among the photographs: a quarter of a library
	// arrives through chats. The engine sets it (decided 04/10).
	SeparateMessaging bool

	// Import is the import the photos placed are kept under
	// (Catalog.Record); "" keeps none.
	Import string
}

func (o Options) location() *time.Location {
	if o.Location != nil {
		return o.Location
	}
	return time.Local
}

// Item is one media file waiting to be placed, with what its source knows
// about it. A Takeout export is one source of items; a folder on disk will be
// another. The organiser does not know, or need to know, which it is.
type Item struct {
	Path    string
	Capture Capture
	Albums  []string // none when the file belongs to no album
	// A metadata file that travels with the photo, "" if none. Takeout's
	// sidecar holds what the photo itself often does not: the description,
	// the place, the people. It is kept, never merged into the photo.
	Sidecar string
	// Shared: the sidecar is another photo's. This one's own may still arrive.
	Shared bool
	// Hash is its content, when it was just read: "" to read it.
	Hash string
	// Again: deleted from its library and asked back. It is filed as new, not
	// taken for a move left halfway.
	Again bool
	// Arrival: a copy made for this pass. Lost, its source is offered again;
	// any other item is the only one.
	Arrival bool
	// later, when not nil, reads what its source knows of it when the file
	// is read, not when the folder is listed: a Takeout's sidecar and EXIF,
	// thousands of reads (dated).
	later func(Item) Item
	// What the person set on it in the app it was kept in.
	Marks AppMarks
	// preview: it is an app's preview of an original not there, kept as
	// one (previewsSchema).
	preview *previewOf
	// described: what its app knew of it beyond its marks (describedSchema).
	described *Described
	// version is the app's id of the version that says its marks, its turn
	// and its edit: given to a photo once (keepGiven); adjusted, its
	// adjustments (adjustedOf).
	version, adjusted string
	// more is what other versions say of the same photo: another of the
	// app's, or of a second library that knew it (giveKnown).
	more []Item
	// beside: it is the preview the app here named drew of a photo in
	// itself, a picture of its own next to it, as no edit draws the same;
	// besides, that photo's path when it is in the folder too.
	beside, besides string
	// decided: its day was decided where it comes from (Card), and is not
	// proposed again by its folder here.
	decided bool
}

// besideIts is item, a preview, as app's own picture beside its original: a
// photo like any other, of no preview's record, so neither ever takes the
// other's place. The heart is the original's; a photo the app rejected is
// put away whole. It is of the moment its original was taken, zero not known,
// whatever the app kept: the two are side by side.
func (item Item) besideIts(app, original string, taken time.Time) Item {
	item.beside, item.besides = app, original
	item.preview, item.version, item.adjusted, item.Marks = nil, "", "", AppMarks{Archived: item.Marks.Archived}
	if !taken.IsZero() {
		item.Capture.When, item.Capture.Source, item.Capture.clock = taken, FromApp, true
	}
	return item
}

// says adds to item, a photo's own file, what preview, of a version of it,
// says: marks, its look as it is drawn on it, none when it does not speak
// for the photo, and its albums. again: in the place of what its own library
// said of it before the preview was looked at.
func (item *Item) says(marks apertureMarks, preview Item, adjusted string, again bool) {
	of := Item{Path: item.Path, Capture: preview.Capture, Albums: preview.Albums}
	if preview.preview.speaks {
		marks.give(&of)
	} else {
		of.Marks, of.described = marks.marks(), preview.described
	}
	of.version, of.adjusted = preview.version, adjusted
	item.Albums = union(item.Albums, of.Albums)
	if item.Capture.yields(of.Capture) {
		item.Capture = of.Capture
	}
	if again || item.version == "" {
		item.Marks, item.later, item.described, item.version, item.adjusted = of.Marks, of.later, of.described, of.version, of.adjusted
		return
	}
	item.more = append(item.more, of)
}

// name is the name item's file takes in the library: its own, or, of an
// app's preview beside its original, one that says so; once.
func (item Item) name() string {
	base := filepath.Base(item.Path)
	if item.beside == "" {
		return base
	}
	ext := filepath.Ext(base)
	says := " (" + item.beside + ")"
	return strings.TrimSuffix(strings.TrimSuffix(base, ext), says) + says + ext
}

// AppMarks is what a person set on a photo in another app, as this library
// keeps it; given to the photo when it comes in, never over what it has.
type AppMarks struct {
	Favorite, Archived bool
	Turn               int    // quarter turns anticlockwise
	Edit               string // its JSON, "" for none
}

// with is m and what a twin of its photo brings: as giveMarks gives both.
func (m AppMarks) with(twin AppMarks) AppMarks {
	m.Favorite, m.Archived = m.Favorite || twin.Favorite, m.Archived || twin.Archived
	if m.Turn == 0 && m.Edit == "" {
		m.Turn, m.Edit = twin.Turn, twin.Edit
	}
	return m
}

// giveMarks gives the photo k the marks its app had set, over nothing it
// has (newMarks).
func (c *Catalog) giveMarks(k Key, m AppMarks) error {
	m, err := c.newMarks(k, m)
	if err != nil {
		return err
	}
	return c.setMarks(k, m)
}

// setMarks sets on the photo k the marks m, new to it.
func (c *Catalog) setMarks(k Key, m AppMarks) error {
	if m.Favorite {
		if _, err := c.Mark(Favorite, []Key{k}, true); err != nil {
			return err
		}
	}
	if m.Archived {
		if _, err := c.Mark(Archived, []Key{k}, true); err != nil {
			return err
		}
	}
	var err error
	switch {
	case m.Edit != "":
		_, err = c.SetEdits([]CopyKey{{Key: k}}, []string{m.Edit})
	case m.Turn != 0:
		_, _, err = c.Turn(k, "", m.Turn)
	}
	return err
}

// newMarks are the marks of m the photo k has not: a heart and archived it
// lacks, and a turn or an edit while it has neither.
func (c *Catalog) newMarks(k Key, m AppMarks) (AppMarks, error) {
	if m == (AppMarks{}) {
		return m, nil
	}
	p, err := c.Photo(k)
	if err != nil {
		return AppMarks{}, err
	}
	m.Favorite, m.Archived = m.Favorite && !p.Favorite, m.Archived && !p.Archived
	if m.Favorite {
		// One taken away since stays away.
		var had bool
		if err := c.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM marks WHERE profile = ? AND hash = ? AND state = ?)`, k.Profile, k.Hash, Favorite).Scan(&had); err != nil {
			return AppMarks{}, err
		}
		m.Favorite = !had
	}
	if m.Turn != 0 || m.Edit != "" {
		was, turn, err := c.EditOf(k, "")
		if err != nil {
			return AppMarks{}, err
		}
		if was != "null" || turn != 0 {
			m.Turn, m.Edit = 0, ""
		}
	}
	return m, nil
}

// dated is item with what its source knows read, when it was left to be.
func (item Item) dated() Item {
	if item.later != nil {
		item = item.later(item)
		item.later = nil
	}
	return item
}

// Organize moves items into a date layout under the profile's folder, and
// rebuilds the albums beside it without storing anything twice.
//
//	<root>/<profile>/2019/07/IMG_1234.jpg
//	<root>/<profile>/albums/Greece 2019/IMG_1234.jpg   -> a hardlink to the file above
//	<root>/<profile>/undated/SCAN_0003.jpg
//
// A photo another profile's library already holds is stored once: this
// profile gets a hardlink to it, where its own date says, and a record of its
// own.
//
// **Deduplication is by content, never by name.** The same photo appears under
// its year and again under every album it belongs to, and Google sometimes
// hands the same video twice as two different parts — on the 344 GB export,
// 23 GB of it. Two files with the same SHA-256 are one photo, and one photo is
// stored once.
//
// Names, on the other hand, are not identity: two cameras both produce
// IMG_0001.jpg, and "photo.jpg" and "photo-edited.jpg" are different pictures
// that a name-based rule would either merge or miss. When two different photos
// want the same place, the second one gets a suffix and both are kept.
//
// **Files are moved, never modified.** Items must be on the same filesystem as
// root, so a move is a rename: instant, and no second copy on the disk. A
// duplicate is left where it was. A run that stops halfway is finished by the
// next: placeAndRecord.
func Organize(items []Item, root string, catalog *Catalog, opt Options, emit progress.Func) (Organized, error) {
	result := Organized{BySource: map[DateSource]int{}, ByOrigin: map[Origin]int{}}

	for i, item := range items {
		emit.Emit(progress.Event{Stage: progress.Place, N: i + 1, Of: len(items), Name: filepath.Base(item.Path)})

		hash := item.Hash
		if hash == "" {
			var err error
			if hash, err = hashOf(item.Path); err != nil {
				return result, err
			}
		}

		key := Key{hash, opt.Profile}
		relative, known, err := catalog.PathOf(key)
		if err != nil {
			return result, err
		}
		home := filepath.Join(root, filepath.FromSlash(relative))
		if known && !item.Again && !exists(home) {
			// Deleted for good: not a move left halfway.
			gone, err := catalog.erased(key)
			if err != nil {
				return result, err
			}
			if gone {
				result.Skipped++
				continue
			}
		}
		switch {
		case known && !item.Again && exists(home):
			result.Skipped++
			if err := catalog.addOwner(key, opt.Account); err != nil {
				return result, err
			}
		case known && !item.Again:
			// Recorded by a run that stopped before the move.
			if err := readyHome(item, home, root); err != nil {
				return result, err
			}
			from, err := Shared(catalog, root, hash, item.Path)
			if err == nil && (from == "" || hardLink(from, home) != nil) {
				err = move(item.Path, home)
			}
			if err != nil {
				return result, err
			}
		default:
			capture := item.Capture
			result.BySource[capture.Source]++
			result.ByOrigin[capture.Origin]++
			if capture.Source.Undated() {
				result.Undated++
			}

			home, err = destination(item.Path, filepath.Base(item.Path), key, root, capture, opt, catalog)
			if err != nil {
				return result, err
			}
			size := sizeOf(item.Path)
			record := Photo{
				Hash:    hash,
				Profile: opt.Profile,
				Path:    relativeTo(root, home),
				Name:    filepath.Base(home),
				Bytes:   size,
				// A clock, whatever the source: Google's instant in the
				// user's zone, as its folder says.
				Taken:  capture.Local(opt.location()),
				Source: capture.Source,
				Kind:   capture.Kind(),
				Origin: capture.Origin,
				Import: opt.Import,
			}
			if capture.Source.Undated() {
				record.Taken = time.Time{}
			}
			moved, err := placeAndRecord(item, record, home, root, catalog, opt.Account)
			if err != nil {
				return result, err
			}
			if err := catalog.giveMarks(key, item.Marks); err != nil {
				return result, err
			}
			if item.preview != nil {
				if err := catalog.notePreview(key, *item.preview); err != nil {
					return result, err
				}
			}
			if err := catalog.noteDescribed(key, item.described); err != nil {
				return result, err
			}
			if err := catalog.keepGiven(key, item.givenBy()); err != nil {
				return result, err
			}
			result.Placed++
			if moved {
				result.Bytes += size
			}
			switch kindOf(item.Path) {
			case "video":
				result.Videos++
			case "raw":
				result.Raw++
			}
			if record.Kind == DateGuessed {
				result.Guessed++
			}
			emit.Emit(filedEvent(item.Path, record.Source, record.Taken))
		}

		if err := result.fileInAlbums(home, key, item.Albums, root, catalog, opt); err != nil {
			return result, err
		}
	}
	return result, nil
}

// fileInAlbums puts the photo k, at home, in each of albums: a second name
// for a photo already stored, so it costs a directory entry and no bytes.
// An album the catalog has it in, its file there the same size, is left as
// it is: on a disk with no hard links, telling the two apart would read
// both again at every import.
func (result *Organized) fileInAlbums(home string, k Key, albums []string, root string, catalog *Catalog, opt Options) error {
	if len(albums) == 0 {
		return nil
	}
	in, _, err := catalog.About(k)
	if err != nil {
		return err
	}
	size := sizeOf(home)
	for _, album := range albums {
		path := filepath.Join(profileRoot(root, opt), "albums", album, filepath.Base(home))
		if !slices.Contains(in, album) || sizeOf(path) != size {
			linked, err := linkInto(home, path)
			if err != nil {
				return err
			}
			if linked {
				result.Linked++
			} else {
				result.Copied++
			}
		}
		if err := catalog.addAlbum(album, k, opt.Account); err != nil {
			return err
		}
	}
	return nil
}

// destination is where the date of the photo k, at src, says it belongs,
// called name, with a suffix when another photo already holds that name.
func destination(src, name string, k Key, root string, capture Capture, opt Options, catalog *Catalog) (string, error) {
	dir := folderOf(root, capture, opt)

	// Same name, different photo: keep both. Silently overwriting here is how a
	// library quietly loses pictures. A name is taken when a file holds it, or
	// when the catalog has promised it to a photo whose move was interrupted.
	name = filepath.Join(dir, name)
	for n := 1; ; n++ {
		target := name
		if n > 1 {
			target = withSuffix(name, n)
		}
		// Already this photo, from a run before: a second name of the same
		// file, or — on a disk with no hard links — a copy of it. It is its
		// place, not a reason for another name.
		promised, err := catalog.PathTaken(relativeTo(root, target), k)
		if err != nil {
			return "", err
		}
		if !promised && (!exists(target) || same(target, src)) {
			return target, nil
		}
	}
}

// folderOf is the folder a photo's date says it belongs in.
func folderOf(root string, capture Capture, opt Options) string {
	base := profileRoot(root, opt)
	if opt.SeparateMessaging && capture.Origin.FromMessaging() {
		base = filepath.Join(base, "messaging")
	}

	// Google's instants are read in the user's own timezone, not UTC — see
	// Options.Location and Capture.Local.
	local := capture.Local(opt.location())

	switch {
	case capture.Source.yearOnly():
		// The year is Google's and the month is not known. Saying so in the
		// path is more honest than picking January and looking precise. No
		// timezone conversion here: a folder name has no clock to convert.
		return filepath.Join(base, capture.When.Format("2006"), "unknown-month")
	case !capture.Source.Undated():
		return filepath.Join(base, local.Format("2006"), local.Format("01"))
	default:
		return filepath.Join(base, "undated")
	}
}

// placeAndRecord gives a new photo its home and its record, and says whether
// the item itself was moved. Its name there comes first, then the record,
// then the item goes: a run killed in between leaves the item to be placed
// again, where destination knows it for the same photo, and never a record
// with no file, which reads as a photo deleted. On a disk with no hard links an
// arrival is moved and then recorded, as its source brings it again; any other
// item, the only one, is recorded and then moved: the next run finds it where
// it was and finishes the move.
func placeAndRecord(item Item, record Photo, home, root string, catalog *Catalog, account string) (moved bool, err error) {
	put := func() error { return catalog.Put(record, account) }
	if err := readyHome(item, home, root); err != nil {
		return false, err
	}
	if exists(home) { // this photo, from a run before: destination's own
		return false, put()
	}
	from, err := Shared(catalog, root, record.Hash, item.Path)
	if err != nil {
		return false, err
	}
	if from != "" && hardLink(from, home) == nil {
		return false, put()
	}
	if hardLink(item.Path, home) == nil {
		if err := put(); err != nil {
			return false, err
		}
		return true, os.Remove(item.Path)
	}
	if !item.Arrival {
		if err := put(); err != nil {
			return false, err
		}
		return true, move(item.Path, home)
	}
	if err := move(item.Path, home); err != nil {
		return false, err
	}
	return true, put()
}

// readyHome makes the folder of a photo's home, and gives its sidecar the
// same path under the library's metadata folder: a second name of it, as a
// photo of a later part may share it, out of sight but beside nothing else:
//
//	<root>/2019/07/IMG_1234.jpg
//	<root>/.homewend/metadata/2019/07/IMG_1234.jpg.json
//
// The sidecar first: a run stopped between the two finds the photo still to
// place, and not a photo in without it.
func readyHome(item Item, home, root string) error {
	if item.Sidecar != "" {
		kept := filepath.Join(root, WorkDir, "metadata", relativeTo(root, home)+".json")
		if err := keepSidecar(item.Sidecar, kept); err != nil {
			return err
		}
	}
	return os.MkdirAll(filepath.Dir(home), 0o755)
}

// Shared is a file of the library at root that holds the content of hash, in
// whoever's folder, or "": read to be sure, as a second name is the first's
// bytes whatever became of them. like, when not "", is a file of that content:
// a second name of it needs no reading.
func Shared(catalog *Catalog, root, hash, like string) (string, error) {
	copies, err := catalog.Copies(hash)
	for _, p := range copies {
		file := filepath.Join(root, filepath.FromSlash(p.Path))
		if like != "" && linked(like, file) {
			return file, nil
		}
		if got, err := hashOf(file); err == nil && got == hash {
			return file, nil
		}
	}
	return "", err
}

// keepSidecar gives a sidecar a second name, or a copy on a disk with no
// hard links. What a run that stopped left there may be half a copy.
func keepSidecar(sidecar, kept string) error {
	os.Remove(kept)
	if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
		return err
	}
	if os.Link(sidecar, kept) == nil {
		return nil
	}
	_, err := copyFile(sidecar, kept, nil)
	return err
}

// move renames src to dst. Both are on the library's filesystem, so this never
// copies a byte.
func move(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("placing %s: %w", filepath.Base(src), err)
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func sizeOf(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func withSuffix(path string, n int) string {
	// The file's name only: a folder above it named "Disk-2" is not a
	// suffix to count up, and counting it moved the photo out of the
	// library (measured 09/11, under a temporary folder named like that). Counted from the
	// first name each time, so "2018-01-05.jpg" becomes "2018-01-05-2.jpg".
	dir, file := filepath.Split(path)
	ext := filepath.Ext(file)
	return filepath.Join(dir, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(file, ext), n, ext))
}

// same is whether a and b hold one photo: two names of one file, or two
// files of the same size and content.
func same(a, b string) bool {
	if linked(a, b) {
		return true
	}
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	if err != nil || x.Size() != y.Size() {
		return false
	}
	ha, errA := hashOf(a)
	hb, errB := hashOf(b)
	return errA == nil && errB == nil && ha == hb
}

// linkInto makes path a second name for src. Reports whether a hardlink worked;
// a copy is the fallback on filesystems that have none, or across devices.
// A name another photo holds is kept for it, and src takes a suffix: two
// cameras' IMG_0001 in one album are two photos.
func linkInto(src, path string) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	for n, name := 2, path; ; n++ {
		if _, err := os.Lstat(path); err != nil {
			break
		}
		if same(path, src) {
			return true, nil // already there from an earlier run
		}
		path = withSuffix(name, n)
	}
	if err := os.Link(src, path); err == nil {
		return true, nil
	}
	if _, err := copyFile(src, path, nil); err != nil {
		return false, fmt.Errorf("adding %s to an album: %w", filepath.Base(src), err)
	}
	return false, nil
}

func hashOf(path string) (string, error) { return hashReading(path, nil) }

// hashReading is hashOf telling the bytes read so far to read, when not nil:
// on a card, reading a large file is as long as copying it.
func hashReading(path string, read func(int64)) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	sum := sha256.New()
	var to io.Writer = sum
	if read != nil {
		to = &counting{w: sum, copied: read}
	}
	if _, err := io.Copy(to, file); err != nil {
		return "", fmt.Errorf("hashing %s: %w", path, err)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// profileRoot is the folder of the profile the pass files into.
func profileRoot(root string, opt Options) string { return filepath.Join(root, opt.Profile) }

// within is whether path is inside dir.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
