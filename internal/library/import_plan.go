// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ruvido/homewend/internal/progress"
)

// ImportPlan is what importing a folder would do, worked out without
// writing anything: the screen "Check what comes in" and `import --dry-run`.
type ImportPlan struct {
	Photos int   `json:"photos"` // to copy
	Videos int   `json:"videos"` // to copy
	Bytes  int64 `json:"bytes"`  // they would add to the library
	// Estimated: those left out (in already, twice, deleted) on a content
	// not read but guessed, by name and size or by the file's ends; the
	// copy reads them, and the counts may move.
	Estimated int `json:"estimated,omitempty"`

	// What is in already, twice, moved, deleted, unreadable; how it ends.
	Counts

	// The folder's photos in groups, as they come in or stay out: its
	// own folders, a project, an app's previews.
	Groups []ImportGroup `json:"groups"`

	// Years, newest first; "" is the photos with no date.
	Years []ImportYear `json:"years"`
	// Every photo and video read, by the date its camera wrote or its name
	// says: where a person finds the ones a reset clock dated wrong.
	Files []ImportFile `json:"files"`
	// What is not a photo or a video, by the folder it sits in.
	Others []ImportOther `json:"others"`
	// OthersMore are those left unnamed past MaxOthers; OtherFiles, the
	// files of all of them.
	OthersMore int `json:"others_more,omitempty"`
	OtherFiles int `json:"other_files"`
	// Of those to copy, what the app they were kept in had set on them
	// (AppMarks): a heart, archived, turned, edited.
	Hearts   int `json:"hearts,omitempty"`
	Archived int `json:"archived,omitempty"`
	Turned   int `json:"turned,omitempty"`
	Edited   int `json:"edited,omitempty"`
	// Beside: of those to copy, the app's own pictures of photos it changed
	// in a way no edit here draws, each beside its photo.
	Beside int `json:"beside,omitempty"`
	// Unapplied: of those, the photos the app changed so with no picture of
	// its own to come in beside them: its adjustments are kept
	// (Described.Unapplied).
	Unapplied int `json:"unapplied,omitempty"`
	// Dated: of those to copy, the photos with no camera's date, by where
	// they take theirs from (DateFromName…).
	Dated map[string]int `json:"dated,omitempty"`
}

// ImportYear is what a year would receive, and each of its months.
type ImportYear struct {
	Year   string `json:"year"`
	Photos int    `json:"photos"`
	Videos int    `json:"videos"`
	// January first; none for the photos with no date.
	Months []ImportMonth `json:"months,omitempty"`
}

// ImportMonth is what a month would receive.
type ImportMonth struct {
	Month  int `json:"month"` // 1 to 12
	Photos int `json:"photos"`
	Videos int `json:"videos"`
}

// ImportFile is a photo or a video of the folder, as its camera, or else its name, dated it.
type ImportFile struct {
	Path  string    `json:"path"`            // below the folder, with /
	Taken time.Time `json:"taken,omitzero"`  // its day as it would be filed by, the camera's or else; none when no day is known
	Video bool      `json:"video,omitempty"` // else a photo
	Group string    `json:"group"`           // its group's folder
	// In: it comes in, as the groups and the choice say.
	In bool `json:"in,omitempty"`
	// Width and Height, in pixels, of an image of a group the person picks
	// from, read from its header; Small, a few hundred at most: an icon, a
	// logo.
	Width  int  `json:"width,omitempty"`
	Height int  `json:"height,omitempty"`
	Small  bool `json:"small,omitempty"`
	// Only: an Aperture library's preview whose original is nowhere in the
	// folder, the only copy of its photo.
	Only bool `json:"only,omitempty"`
	// Undated: its camera wrote no date, and Taken is what its group's
	// dating gives it.
	Undated bool `json:"undated,omitempty"`
}

// ImportGroup is a group of the folder's photos and what is in it, whether
// it comes in or not.
type ImportGroup struct {
	Group
	In        bool      `json:"in"` // whole, by its kind or as chosen
	Photos    int       `json:"photos"`
	Videos    int       `json:"videos"`
	InLibrary int       `json:"in_library"`
	First     time.Time `json:"first,omitzero"` // the camera's dates, first and last
	Last      time.Time `json:"last,omitzero"`
	// OnlyHere are its files that are Only.
	OnlyHere int `json:"only_here,omitempty"`
	// Dating is of its photos with no camera's date, when it has some.
	Dating *GroupDating `json:"dating,omitempty"`
}

// PlanOptions are what a look is for.
type PlanOptions struct {
	// What the person said, as the copy will hear it.
	Asked
	// Profile is whose import it would be: what is in is in that library.
	// With none, what is in any of them.
	Profile string
	// Hashes, when not nil, keeps each file's content as read, for the
	// next look at the same folder: one with dates given reads nothing
	// again.
	Hashes Hashes
	// Root is the library's folder, when there is a catalog: a photo it
	// lists and its disk no longer holds was deleted.
	Root string
}

// Asked is what the person says of an import, the same for its look and
// its copy, and as the window sends it.
type Asked struct {
	// Dates given to photos whose camera had them wrong.
	Redates []Redate `json:"redates,omitempty"`
	// Which groups come in; nil, each as its kind says.
	Choice *Choice `json:"choice,omitempty"`
	// Where the photos with no camera's date take theirs from, by group
	// folder: DateFromName…, or a date for them all. One not named, as
	// proposed.
	Dating map[string]string `json:"dating,omitempty"`
	// The photos the library had and someone deleted from it to bring in
	// again, by name as --date names them, or "all". The others stay out,
	// counted: a card still holds what was deleted, and would bring it back
	// at every import.
	BringBack []string `json:"bring_back,omitempty"`
}

// bringsBack says whether a deleted photo of f, by its path, comes in
// again: one named, or all. A name the folder does not have is said, as a
// date given to it would be.
func (a Asked) bringsBack(f Folder) (func(path string) bool, error) {
	for _, name := range a.BringBack {
		if strings.EqualFold(name, BringAllBack) {
			return func(string) bool { return true }, nil
		}
	}
	back := map[string]bool{}
	for _, name := range a.BringBack {
		path, err := named(name, f)
		if err != nil {
			return nil, err
		}
		back[path] = true
	}
	return func(path string) bool { return back[path] }, nil
}

// Hashes are the contents of a folder's files, by path, as a look read
// them. A file changed since, in size or time, is read again.
type Hashes map[string]readHash

type readHash struct {
	size int64
	mod  time.Time
	// read: fileFacts were read (Hashes.facts); a glance or a size alone
	// keeps an entry that read neither its content nor its date.
	read bool
	fileFacts
	// width and height, once asked (sized): an image's, in pixels.
	width, height int
	sized         bool
	// glances: its picture seen, once a name matched it, as it was
	// looked at (Hashes.glance).
	glances map[sight]keptGlance
	// drawn: of a preview, what was found of its original drawn as it
	// (Hashes.asDrawn).
	drawn map[drawnKey]showing
}

// fileFacts are what a look reads of a file: its content, and the date its
// camera wrote, when it wrote one.
type fileFacts struct {
	// hash is "" for a file no other can be: no photo of the library and
	// no other file of the folder has its size.
	hash string
	// guessed: hash is not the content read but taken for it: the library's
	// photo of the same name and size, or the file's ends; the copy reads
	// it and knows.
	guessed bool
	taken   time.Time  // the file's own date: the camera's, else the name's
	source  DateSource // where taken came from, "" none
	dated   bool       // the camera wrote a date: a sign of photographs (classify)
}

// reading is how much of a file a look reads to know it.
type reading int

const (
	readNone  reading = iota // no other file can be it
	readWhole                // a photo of the library may be it: its content
	readEnds                 // another file of the folder may be it: its ends
)

// facts are path's, read only when not known. same says, of a file of
// that name and size, the library's photo it is taken for, or how much of
// it to read; nil reads every file whole.
func (h Hashes) facts(path string, same func(name string, size int64) (string, reading)) (fileFacts, error) {
	// What a look guessed depends on the library, which a copy changes:
	// only a content read is kept, and the dates.
	cached, ok := h.known(path)
	if ok && cached.hash != "" && !cached.guessed {
		return cached, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return fileFacts{}, err
	}
	var facts fileFacts
	how := readWhole
	if same != nil {
		facts.hash, how = same(filepath.Base(path), info.Size())
	}
	switch {
	case facts.hash != "":
		facts.guessed = true
		err = openable(path)
	case how == readWhole:
		facts.hash, err = hashOf(path)
	case how == readEnds:
		facts.hash, err = endsOf(path, info.Size())
		facts.guessed = true
	default:
		err = openable(path)
	}
	if err != nil {
		return fileFacts{}, err
	}
	if ok {
		facts.taken, facts.source, facts.dated = cached.taken, cached.source, cached.dated
	} else if when, source, ok := fileDate(path, filepath.Base(path)); ok {
		facts.taken, facts.source, facts.dated = when, source, source.certain()
	}
	if h != nil {
		k := readHash{size: info.Size(), mod: info.ModTime(), read: true, fileFacts: facts}
		if was := h[path]; was.size == k.size && was.mod.Equal(k.mod) {
			k.glances, k.drawn = was.glances, was.drawn
		}
		h[path] = k
	}
	return facts, nil
}

// imageSize is sizeOfImage(path), kept with its facts when they are.
func (h Hashes) imageSize(path string) (int, int) {
	k, ok := h[path]
	if ok && k.sized {
		return k.width, k.height
	}
	w, ht := sizeOfImage(path)
	if ok {
		k.width, k.height, k.sized = w, ht, true
		h[path] = k
	}
	return w, ht
}

// dateOf is what path says of its own date (fileDate), as a look read it;
// one not read is read now.
func (h Hashes) dateOf(path string) (time.Time, DateSource, bool) {
	if facts, ok := h.known(path); ok {
		return facts.taken, facts.source, facts.source != ""
	}
	return fileDate(path, filepath.Base(path))
}

// known are path's facts as a look read them, while the file is unchanged.
func (h Hashes) known(path string) (fileFacts, bool) {
	k, ok := h[path]
	if !ok || !k.read {
		return fileFacts{}, false
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != k.size || !info.ModTime().Equal(k.mod) {
		return fileFacts{}, false
	}
	return k.fileFacts, true
}

// Hash is the content of path as a look read it, if it looked at it and
// the file has not changed since: another card in the same place, with
// the same names, is other photos. "" is a file it did not read whole:
// ContentOf reads it.
func (h Hashes) Hash(path string) (string, bool) {
	facts, ok := h.known(path)
	if facts.guessed {
		return "", ok
	}
	return facts.hash, ok
}

// ContentOf is the content of the file at path, as the library knows
// photos by.
func ContentOf(path string) (string, error) { return hashOf(path) }

// openable is whether path opens: a file a look does not read whole is
// opened all the same, so that one that cannot be is said before the copy.
func openable(path string) error {
	file, err := os.Open(path)
	if err == nil {
		file.Close()
	}
	return err
}

// endsOf stands for the content of path, size bytes long, by its first and
// last 64 KB: two files of a folder alike there and in size are taken for
// twins by a look, which the copy then reads whole.
func endsOf(path string, size int64) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	const end = 64 << 10
	sum := sha256.New()
	fmt.Fprint(sum, size)
	if _, err := io.CopyN(sum, file, min(size, end)); err != nil {
		return "", err
	}
	if size > end {
		if _, err := io.Copy(sum, io.NewSectionReader(file, max(end, size-end), end)); err != nil {
			return "", err
		}
	}
	return "ends:" + hex.EncodeToString(sum.Sum(nil)), nil
}

// sameFiles is what a look reads of a file of f, by its name and size,
// without reading it whole: the content of the library's photo of the same
// name and size, taken for its own; nothing, and no read, for a file no
// photo of the library and no other file of f has the size of, as a file
// of another content. One of a size a photo of the library has is read
// whole; one sharing its size with another of f only, by its ends, to know
// a twin. The copy reads every file it brings and knows.
func sameFiles(f Folder, catalog *Catalog) (func(name string, size int64) (string, reading), error) {
	type named struct {
		name string
		size int64
	}
	sizes := map[int64]int{}
	for _, item := range f.Items {
		if info, err := os.Stat(item.Path); err == nil {
			sizes[info.Size()]++
		}
	}
	library := map[int64]bool{}
	byName := map[named]string{}
	// A photo the catalog knows no size of could be any file: all are read.
	unsized := false
	if catalog != nil {
		rows, err := catalog.db.Query(`SELECT name, bytes, hash FROM library_photos`)
		if err != nil {
			return nil, fmt.Errorf("reading the catalog: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var n named
			var hash string
			if err := rows.Scan(&n.name, &n.size, &hash); err != nil {
				return nil, err
			}
			library[n.size] = true
			// Two photos of one name and size: which it is, only its
			// content says.
			if had, ok := byName[n]; ok && had != hash {
				hash = ""
			}
			byName[n] = hash
			unsized = unsized || n.size <= 0
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("reading the catalog: %w", err)
		}
	}
	return func(name string, size int64) (string, reading) {
		switch hash, ok := byName[named{name, size}]; {
		case unsized || library[size] && hash == "":
			return "", readWhole
		case ok:
			return hash, readNone
		case sizes[size] > 1:
			return "", readEnds
		}
		return "", readNone
	}, nil
}

// MaxOthers is how many names of what stays out a look gives.
const MaxOthers = 10

// fewNames is list cut to MaxOthers, and how many more it had: a few
// names say what they are; three thousand say nothing more.
func fewNames[T any](list []T) ([]T, int) {
	if len(list) <= MaxOthers {
		return list, 0
	}
	return list[:MaxOthers], len(list) - MaxOthers
}

// BringAllBack, given among the names to bring back, brings back every
// photo deleted from the library.
const BringAllBack = "all"

// ImportOther is what stays out at the top of the folder: a file that is
// not a photo or a video, or a folder holding such files, named as a person
// sees them there ("FWUP0013.DAT", "FFDB/").
type ImportOther struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

// Look is a folder as a look read it, each file with what the library
// holds of it: what any choice brings is counted from it again (Plan), no
// file read twice, so that a tick in the window answers at once. It is the
// library as it was when read: the copy judges every file again.
type Look struct {
	dir string
	f   Folder
	// The groups, each with its paths; files, what was read of each file,
	// one the look could not read missing.
	groups []Group
	files  map[string]lookedAt
	// datings are of the groups that may have photos of no camera's date.
	datings map[string]dating
	// What stays out at the folder's top, every file of it counted.
	others     []ImportOther
	otherFiles int
	// films: what the app's libraries give films in the library already, by
	// the path of their reference movie and the film's content; missing, the
	// films nowhere, by name.
	films   map[string]map[string]AppMarks
	missing []string
}

// lookedAt is what a look knows of a file of the folder.
type lookedAt struct {
	fileFacts
	size          int64
	width, height int
	held          Held
	// replaces: it is the original of previews the library has, which go;
	// gives, the marks it, or the original that a preview is of in the
	// library, takes there (Catalog.gives).
	replaces bool
	gives    AppMarks
	// original: of a preview, its original in the library.
	original *libraryOriginal
}

// has is whether the library has the file's photo, not deleted from it.
func (f lookedAt) has() bool { return f.held.Known && !f.held.Deleted }

// PlanImport reads every photo and video of f through once, to know its
// content, and tells what would come in. The catalog, when there is one,
// says what the library already holds; nil is an empty library.
//
// A date is the camera's clock, the year it is filed under. Reading is the
// long part: emit hears each file, N of Of.
//
// Dates given are counted as the import would file the photos: a name the
// folder does not have is said here too, before the import.
func PlanImport(ctx context.Context, dir string, f Folder, catalog *Catalog, opt PlanOptions, emit progress.Func) (ImportPlan, error) {
	look, err := LookAt(ctx, dir, f, catalog, opt, emit)
	if err != nil {
		return ImportPlan{}, err
	}
	return look.Plan(opt.Asked)
}

// LookAt reads every photo and video of f through once, and what the
// library holds of each, for Plan. opt.Asked is not read: Plan's.
func LookAt(ctx context.Context, dir string, f Folder, catalog *Catalog, opt PlanOptions, emit progress.Func) (*Look, error) {
	// Every file read once, its content and its camera's date, before
	// the groups are known: what the groups are depends on the dates.
	hashes := opt.Hashes
	if hashes == nil {
		hashes = Hashes{}
	}
	same, err := sameFiles(f, catalog)
	if err != nil {
		return nil, err
	}
	// Its previews' pictures are compared before its files are read, right
	// after those of its own library: one step of the look, not two.
	pairs, err := catalog.pairsOf(ctx, f, opt.Root, opt.Profile, hashes, emit)
	if err != nil {
		return nil, err
	}
	l := &Look{dir: dir, files: map[string]lookedAt{}}
	// What the source knows is read here too, file by file (Item.dated).
	f.Items = slices.Clone(f.Items)
	for i, item := range f.Items {
		// A card is minutes to read: a stop is heard between two files.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		emit.Emit(progress.Event{Stage: progress.Read, N: i + 1, Of: len(f.Items)})
		f.Items[i] = item.dated()
		// Not read, it is counted by Plan, if it comes in: the copy reads
		// only what does.
		if facts, err := hashes.facts(item.Path, same); err == nil {
			l.files[item.Path] = lookedAt{fileFacts: facts, size: hashes[item.Path].size}
		}
	}
	l.f = f
	if l.groups, err = classify(f, func(path string) bool { return l.files[path].dated }, nil, nil); err != nil {
		return nil, err
	}
	l.datings = datingsOf(f, l.groups, func(p string) (time.Time, DateSource, bool) {
		facts, ok := l.files[p]
		return facts.taken, facts.source, ok && facts.source != ""
	})
	// A file of another person's library comes in as a second name of it,
	// where the library's disk has them; else as a copy, which takes room.
	links := sync.OnceValue(func() bool { return linksWithin(opt.Root) })
	l.missing, l.films = pairs.missing, map[string]map[string]AppMarks{}
	for _, film := range pairs.films {
		j, err := catalog.gives(film.Key, film.says, pairs.given[film.Hash])
		if err != nil {
			return nil, err
		}
		if gives := j.any(); gives != (AppMarks{}) {
			l.films[film.path] = map[string]AppMarks{film.Hash: gives}
		}
	}
	// Each item as its source and the library's pairs say, before what is
	// shown is worked out.
	only, items := map[string]bool{}, map[string]Item{}
	for i, item := range f.Items {
		item = pairs.saying(item)
		if a := pairs.arriving[item.Path]; a != nil && item.version == "" {
			item = a.previews[0].of.showOn(item)
		}
		f.Items[i], items[item.Path], only[item.Path] = item, item, f.onlyPreview(item)
	}
	for _, g := range l.groups {
		// The size of an image only where the person picks among them.
		sized := g.Kind == Project || g.Kind == Unsure || g.Mark == Aperture && slices.ContainsFunc(g.Paths, func(p string) bool { return only[p] })
		for _, p := range g.Paths {
			file, ok := l.files[p]
			if !ok {
				continue
			}
			if sized {
				file.width, file.height = hashes.imageSize(p)
			}
			item := items[p]
			if o, is := pairs.original[p]; is {
				file.original = &o
				item = o.said(item)
			}
			if catalog != nil && (file.hash != "" || file.original != nil || pairs.arriving[p] != nil) {
				if file.hash, file.held, err = pairs.held(catalog, opt.Root, opt.Profile, p, file.hash); err != nil {
					return nil, err
				}
				_, replaced, err := pairs.here(catalog, opt.Root, opt.Profile, p, file.hash)
				if err != nil {
					return nil, err
				}
				file.replaces = len(replaced) > 0
				if file.held.Elsewhere != "" && !links() {
					file.held.Elsewhere = ""
				}
				into := Key{file.hash, opt.Profile}
				if file.original != nil {
					into = file.original.Key
				}
				in, err := Holds(catalog, opt.Root, into)
				if err != nil {
					return nil, err
				}
				if in.Known && !in.Out() {
					for _, says := range append([]Item{item}, item.more...) {
						j, err := catalog.gives(into, says.dated(), pairs.given[into.Hash])
						if err != nil {
							return nil, err
						}
						file.gives = file.gives.with(j.any())
					}
				}
			}
			l.files[p] = file
		}
	}

	byName := map[string]*ImportOther{}
	for _, path := range f.Others {
		first, _, inside := strings.Cut(relativeTo(dir, path), "/")
		if inside {
			first += "/"
		}
		o := byName[first]
		if o == nil {
			o = &ImportOther{Name: first}
			byName[first] = o
		}
		o.Files++
		// Lstat: a link is counted as itself, not as what it points at.
		if info, err := os.Lstat(path); err == nil {
			o.Bytes += info.Size()
		}
	}
	for _, o := range byName {
		l.others = append(l.others, *o)
	}
	sort.Slice(l.others, func(i, j int) bool { return l.others[i].Name < l.others[j].Name })
	l.otherFiles = len(f.Others)
	return l, nil
}

// CanLink is whether the disk of the library at root gives the file at
// path a second name in it: tried, the name taken away at once. The disks'
// ids would say it on Linux and the Mac, not on Windows; the link itself
// says it everywhere, a share included.
func CanLink(path, root string) bool {
	work := filepath.Join(root, WorkDir)
	if os.MkdirAll(work, 0o755) != nil {
		return false
	}
	probe := filepath.Join(work, "link-probe-"+rand.Text())
	if hardLink(path, probe) != nil {
		return false
	}
	os.Remove(probe)
	return true
}

// linksWithin is whether the disk of the library at root gives one of its
// own files a second name, as a copy into it does for a file another
// person's library holds.
func linksWithin(root string) bool {
	if os.MkdirAll(filepath.Join(root, WorkDir), 0o755) != nil {
		return false
	}
	file, err := os.CreateTemp(filepath.Join(root, WorkDir), "link-probe-")
	if err != nil {
		return false
	}
	file.Close()
	defer os.Remove(file.Name())
	return CanLink(file.Name(), root)
}

// Plan is what the look would bring in as asked: dates given, groups
// chosen, photos brought back. A name the folder has not is said.
func (l *Look) Plan(a Asked) (ImportPlan, error) {
	dates, err := given(a.Redates, l.f)
	if err != nil {
		return ImportPlan{}, err
	}
	captures, err := undatedAs(l.datings, a.Dating)
	if err != nil {
		return ImportPlan{}, err
	}
	back, err := a.bringsBack(l.f)
	if err != nil {
		return ImportPlan{}, err
	}
	if err := a.Choice.check(l.groups); err != nil {
		return ImportPlan{}, err
	}
	plan := ImportPlan{Counts: Counts{Unreadable: l.f.Unreadable, MissingVideos: l.missing}, Years: []ImportYear{}, Files: []ImportFile{}, Others: []ImportOther{}}
	in := chosen(l.f, l.groups, a.Choice)
	byPath := map[string]*ImportGroup{}
	plan.Groups = make([]ImportGroup, len(l.groups))
	for i, g := range l.groups {
		plan.Groups[i] = ImportGroup{Group: g, In: a.Choice.GroupIn(g)}
		plan.Groups[i].Dating = l.datings[g.Folder].said(g.Folder, a.Dating, func(path string) bool { return l.files[path].has() })
		for _, p := range g.Paths {
			byPath[p] = &plan.Groups[i]
		}
	}
	seen := map[string]bool{}
	// The marks of the photos that come in, a twin's too, as the copy gives them.
	carried := map[string]AppMarks{}
	unapplied := map[string]bool{}
	years := map[string]*ImportYear{}
	for path, gives := range l.films {
		if l.f.comesFrom(path, in) {
			for hash, marks := range gives {
				carried[hash] = carried[hash].with(marks)
			}
		}
	}
	// Those that stay out as deleted, as Import has them.
	out := map[string]Held{}
	for _, item := range l.f.Items {
		facts, ok := l.files[item.Path]
		if !ok {
			if in[item.Path] {
				plan.Unreadable++
			}
			continue
		}
		filed := filedBy(item.Capture, facts.taken, facts.source, facts.source != "")
		chosen, undated := captures[item.Path]
		if undated = undated && !facts.has() && !chosen.yields(item.Capture); undated {
			filed = chosen
		}
		hash, taken, hasDate := facts.hash, filed.Local(Options{}.location()), !filed.Source.Undated()
		// A date of the year only is no day to show a photo or a group by.
		hasDay := hasDate && !filed.Source.yearOnly()
		group := byPath[item.Path]
		file := ImportFile{Path: relativeTo(l.dir, item.Path), Video: IsVideo(item.Path), Group: group.Folder, In: in[item.Path], Undated: undated,
			Width: facts.width, Height: facts.height, Small: facts.width > 0 && max(facts.width, facts.height) <= 400}
		if hasDay {
			file.Taken = taken
		}
		if o := facts.original; o != nil && o.beside {
			item = item.besideIts(l.f.appNamed(item.Path), "", o.taken)
		}
		if l.f.onlyPreview(item) && facts.original == nil {
			file.Only = true
			group.OnlyHere++
		}
		plan.Files = append(plan.Files, file)
		if file.Video {
			group.Videos++
		} else {
			group.Photos++
		}
		if hasDay && !undated {
			if group.First.IsZero() || taken.Before(group.First) {
				group.First = taken
			}
			if taken.After(group.Last) {
				group.Last = taken
			}
		}
		held := facts.held
		if facts.has() {
			group.InLibrary++
		}
		if !in[item.Path] {
			continue
		}
		when, dated := dates[item.Path]
		// A file no other can be is its own twin only.
		if hash == "" {
			hash = item.Path
		}
		if was, is := out[item.besides]; is && !held.Known {
			held = was
		}
		v := plan.judge(seen, hash, l.f.Root, item.Path, held, back(item.Path))
		// Left out by a content not read: the copy may yet bring it.
		if facts.guessed && v != comesIn {
			plan.Estimated++
		}
		if v == staysOut {
			out[item.Path] = held
			continue
		}
		// What it gives a photo in the library, the original of a preview or
		// itself, whatever becomes of it.
		if facts.gives != (AppMarks{}) {
			to := hash
			if facts.original != nil {
				to = facts.original.Hash
			}
			carried[to] = carried[to].with(facts.gives)
		}
		// A date given moves it, a twin too.
		if dated {
			plan.Redated++
		}
		marks := item.Marks
		for _, says := range item.more {
			marks = marks.with(says.dated().Marks)
		}
		if m, ok := carried[hash]; ok && v == twin {
			carried[hash] = m.with(marks)
		}
		if v != comesIn {
			continue
		}
		if facts.replaces {
			plan.Replaced++
		}
		carried[hash] = marks
		unapplied[hash] = item.described != nil && item.described.Unapplied()
		if item.beside != "" {
			plan.Beside++
		}
		// In another library, it adds a name and no bytes.
		if held.Elsewhere == "" {
			plan.Bytes += facts.size
		}
		year, month := "", 0
		// Filed by the date given, else by its own.
		if !dated {
			when = taken
		}
		source := filed.Source
		if dated {
			source = FromGiven
		}
		if undated && !dated && filed.Source.Guessed() != "" {
			if plan.Dated == nil {
				plan.Dated = map[string]int{}
			}
			plan.Dated[group.Dating.From]++
		}
		if dated || hasDate {
			year, month = strconv.Itoa(when.Year()), monthOf(source, when)
		}
		y := years[year]
		if y == nil {
			y = &ImportYear{Year: year}
			years[year] = y
		}
		var m *ImportMonth
		if month > 0 {
			if len(y.Months) == 0 {
				y.Months = make([]ImportMonth, 12)
				for i := range y.Months {
					y.Months[i].Month = i + 1
				}
			}
			m = &y.Months[month-1]
		}
		count := func(photos, videos *int) {
			if file.Video {
				*videos++
			} else {
				*photos++
			}
		}
		count(&plan.Photos, &plan.Videos)
		count(&y.Photos, &y.Videos)
		if m != nil {
			count(&m.Photos, &m.Videos)
		}
	}
	for _, m := range carried {
		if m.Favorite {
			plan.Hearts++
		}
		if m.Archived {
			plan.Archived++
		}
		if m.Turn != 0 {
			plan.Turned++
		}
		if m.Edit != "" {
			plan.Edited++
		}
	}
	for _, not := range unapplied {
		if not {
			plan.Unapplied++
		}
	}
	plan.LeftOut = leftOut(l.groups, in)
	plan.end(plan.Photos + plan.Videos)
	for i := range plan.Groups {
		plan.Groups[i].Paths = nil
	}
	for _, y := range years {
		// The months nothing would go in are not said.
		y.Months = slices.DeleteFunc(y.Months, func(m ImportMonth) bool { return m.Photos+m.Videos == 0 })
		plan.Years = append(plan.Years, *y)
	}
	// Newest first, and the undated last.
	sort.Slice(plan.Years, func(i, j int) bool {
		a, b := plan.Years[i].Year, plan.Years[j].Year
		if a == "" || b == "" {
			return b == ""
		}
		return a > b
	})
	plan.Others = append(plan.Others, l.others...)
	plan.OtherFiles = l.otherFiles
	kept, keptBytes := l.f.keptFor(in)
	plan.Kept, plan.KeptBytes = len(kept), keptBytes
	plan.Others, plan.OthersMore = fewNames(plan.Others)
	return plan, nil
}
