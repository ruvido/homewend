// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"log"
	"maps"
	"path/filepath"
	"sync"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
)

// Importing runs the window's import in the background, one at a time: the
// look at what a folder holds, then the copy. The window asks where it
// stands every second, as it does for a download.
type Importing struct {
	mu    sync.Mutex
	state ImportState
	// cancel stops the run going on; done closes when it has returned.
	cancel context.CancelFunc
	done   chan struct{}
	// hashes are the files of hashesOf as the last look read them: a look
	// again, with dates given, reads nothing twice, and a file's thumbnail
	// is found by its content.
	hashes   library.Hashes
	hashesOf string
	// read are the files a look did not read whole, read for their
	// thumbnail: once each, until the next run.
	read map[string]string
	// from is the catalog's LastID when the copy began: what came after,
	// from this folder, is what the copy brought (Arrived).
	from int64
}

// ImportAsk is what the window asks of a look or a copy, as it sends it;
// kept in the state, for a copy taken up again.
type ImportAsk struct {
	Dir     string `json:"dir"`
	Profile string `json:"profile"` // whose photos they are
	library.Asked
	Link bool `json:"link,omitempty"` // hard links, not copies
	// Zips are a takeout downloaded by hand, for Takeout: Dir is then
	// the folder they are in.
	Zips []string `json:"zips,omitempty"`
	// Recount is a plan asked again with another choice: counted from the
	// last look at the folder, if any, not read again.
	Recount bool `json:"recount,omitempty"`
}

// ImportState is where the window's import stands.
type ImportState struct {
	Running bool `json:"running"`
	ImportAsk
	// Card is whether Dir was a card when the run began: one taken out is
	// waited for, and carries on by itself when it is back.
	Card bool `json:"card,omitempty"`
	// Top is how Dir is named on every screen (TopName).
	Top string `json:"top"`
	// "plan" while the folder is read to know what comes in, "import" while
	// it is copied, "takeout" while a takeout's zips are unpacked and placed.
	Kind string `json:"kind,omitempty"`
	// The file being read or copied, N of Of; Done of Total its bytes.
	// Stage says which: "read" (a copy reads first the dates that decide
	// its folders), "copy", or "keep" (once its photos are in, the files its
	// app kept beside them); a takeout's, "unpack" (a part, N of Of, its
	// bytes in Moved).
	Stage string `json:"stage,omitempty"`
	N     int    `json:"n"`
	Of    int    `json:"of"`
	Name  string `json:"name,omitempty"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	// Catalogued are the photos an app's library listed, when a look read
	// its records first ("catalog").
	Catalogued int `json:"catalogued,omitempty"`
	// Compared are the pictures a look compared, an app's previews and
	// originals, before its files are read.
	Compared int `json:"compared,omitempty"`
	// Filed are the files in the library and checked, by year and month;
	// year "" month 0, the undated. A copy carried on after its card came
	// out goes on counting.
	Filed map[string]map[int]int `json:"filed,omitempty"`
	// Of them, the videos, by year.
	FiledVideos map[string]int `json:"filedVideos,omitempty"`
	// Moved of Bytes are the folder's bytes gone through so far, for the
	// pace of the copy and the time left.
	Moved int64 `json:"moved"`
	Bytes int64 `json:"bytes"`

	Plan *library.ImportPlan `json:"plan,omitempty"`
	// CanLink is the folder on the library's disk: its photos can come in
	// as hard links, taking no room. Known once the look has ended.
	CanLink  bool              `json:"canLink,omitempty"`
	Imported *library.Imported `json:"imported,omitempty"`
	// Record is the import a copy's photos are kept under (Imports), the
	// same while a copy carries on after its card came back.
	Record  string `json:"record,omitempty"`
	Stopped bool   `json:"stopped,omitempty"` // by the person
	Error   string `json:"error,omitempty"`
	// Problem names what stopped it when a person can act on it:
	// "taken-out" (the folder went away: a card taken out), "no-space" (Need
	// and Free say how much), "busy" (another run holds the library),
	// "library-gone", "unknown-name" or "ambiguous-name" (a date given to a
	// name the folder has not, or has twice; Name), "no-link" (the disk refused a
	// hard link), "no-photos" (a takeout without Google Photos), "not-a-part"
	// (a file, Name, that is no takeout's), "damaged" (a zip, Name, whose
	// bytes are wrong), "no-permission" (the system does not let a file be read
	// or written).
	Problem string `json:"problem,omitempty"`
	Need    int64  `json:"need,omitempty"`
	Free    int64  `json:"free,omitempty"`
	// look is what the look that made Plan read: another choice of the same
	// folder, for the same person, is counted from it (recount).
	look *library.Look
}

// ErrImportRunning is a second import asked for while one runs.
var ErrImportRunning = errors.New("an import is already running")

// ErrNothingToRunAgain is Again asked before any look or copy ran.
var ErrNothingToRunAgain = errors.New("no import ran to run again")

// Plan reads a.Dir in the background, to say what importing it into
// a.Profile would bring.
func (im *Importing) Plan(a ImportAsk) error {
	// Said to the caller before the card is read, not after.
	if err := CheckProfile(a.Profile); err != nil {
		return err
	}
	if im.recount(a) {
		return nil
	}
	return im.start(a, "plan", func(ctx context.Context, emit progress.Func, s *ImportState, hashes library.Hashes) error {
		look, err := LookAt(ctx, a.Dir, library.PlanOptions{Profile: a.Profile, Hashes: hashes}, emit)
		if err != nil {
			return err
		}
		plan, err := look.Plan(a.Asked)
		if err == nil {
			s.Plan, s.look = &plan, look
			s.CanLink = canLink(a.Dir)
		}
		return err
	})
}

// recount counts a.Asked from the last look, when a asks for a recount
// and that look was at a's folder for a's person: a tick, a date given, a
// photo brought back are said at once, nothing read again. False when
// there is no such look. The counting is done outside the lock, so the
// window's polls are not held behind it.
func (im *Importing) recount(a ImportAsk) bool {
	if !a.Recount {
		return false
	}
	im.mu.Lock()
	look := im.state.look
	if im.state.Running || look == nil || im.state.Dir != a.Dir || im.state.Profile != a.Profile {
		im.mu.Unlock()
		return false
	}
	im.mu.Unlock()
	plan, err := look.Plan(a.Asked)
	im.mu.Lock()
	defer im.mu.Unlock()
	s := &im.state
	if s.Running || s.look != look {
		return false
	}
	s.ImportAsk = a
	s.Error, s.Problem = "", ""
	if err != nil {
		s.failed(err)
		return true
	}
	s.Plan = &plan
	return true
}

// Again runs what ran last once more, as it was asked: a look or a copy
// whose card came back. The window does not ask it again: the engine keeps
// what was asked.
func (im *Importing) Again() error {
	im.mu.Lock()
	a, kind := im.state.ImportAsk, im.state.Kind
	im.mu.Unlock()
	switch kind {
	case "plan":
		return im.Plan(a)
	case "import":
		return im.Import(a)
	case "takeout":
		return im.Takeout(a)
	}
	return ErrNothingToRunAgain
}

// Import copies a.Dir into the library, into a.Profile, in the background.
// The plan read before stays in the state, for the screens that show it.
func (im *Importing) Import(a ImportAsk) error {
	// Said to the caller, not in the state: it is the page's mistake.
	if err := CheckProfile(a.Profile); err != nil {
		return err
	}
	// The dates the look read decide the groups again without a read.
	return im.start(a, "import", func(ctx context.Context, emit progress.Func, s *ImportState, hashes library.Hashes) error {
		how := library.ImportOptions{Asked: a.Asked, Link: a.Link, Hashes: hashes}
		done, err := Import(ctx, a.Dir, a.Profile, s.Record, how, emit)
		s.Imported = &done
		return err
	})
}

// Takeout brings a.Zips, a takeout downloaded by hand, into a.Profile, in
// the background; its end is said as a copy's.
func (im *Importing) Takeout(a ImportAsk) error {
	if err := CheckProfile(a.Profile); err != nil {
		return err
	}
	if len(a.Zips) == 0 {
		return ErrNoZips
	}
	// Named on the screens, and its photos found at the end, by their folder.
	a.Dir = filepath.Dir(a.Zips[0])
	return im.start(a, "takeout", func(ctx context.Context, emit progress.Func, s *ImportState, _ library.Hashes) error {
		result, err := ImportTakeout(ctx, a.Zips, a.Profile, emit)
		done := result.Organized.Imported()
		s.Imported = &done
		return err
	})
}

func (im *Importing) start(a ImportAsk, kind string, run func(context.Context, progress.Func, *ImportState, library.Hashes) error) error {
	// Looked at before the lock: a drive that does not answer must not
	// hold up the window asking where things stand.
	c, card := cardAt(a.Dir)
	top := topOf(a.Dir, c, card)
	real, err := library.RealPath(a.Dir)
	if err != nil {
		real = a.Dir
	}
	var from int64
	if kind != "plan" {
		from = lastPhoto()
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	if im.state.Running {
		return ErrImportRunning
	}
	// What the last look read of the folder, for this look, this copy and
	// the thumbnails; another folder starts afresh. Kept by the folder as
	// the look reads it, a link to it followed: a thumbnail's path is made
	// from it.
	// The same folder by the path asked, or by where a link to it leads.
	same := im.state.Dir == a.Dir || im.hashesOf == real
	if im.hashesOf != real {
		im.hashes, im.hashesOf = library.Hashes{}, real
	}
	hashes := im.hashes
	im.read = nil
	ctx, cancel := context.WithCancel(context.Background())
	// The plan of the same folder is kept for the copy that follows it, and
	// what came in before a card went out for the screen that waits for it.
	// A new look makes a new plan: an old one is not shown for it.
	var plan *library.ImportPlan
	var before *library.Imported
	// The import its photos are kept under: a copy's new, a takeout's
	// parts' their own, which carries on where it was.
	record := ""
	switch kind {
	case "import":
		record = rand.Text()
	case "takeout":
		if e, err := zipsOf(a.Zips); err == nil {
			record = zipsImport(zipsKey(a.Profile, e.Parts))
		}
	}
	var filed map[string]map[int]int
	var videos map[string]int
	if same {
		card = card || im.state.Card
		if kind == "import" {
			plan = im.state.Plan
		}
		if im.state.Problem == "taken-out" {
			before, filed, videos = im.state.Imported, im.state.Filed, im.state.FiledVideos
			// A copy carried on shows what came in before the card went out too.
			if kind == "import" && im.state.Kind == "import" {
				from, record = im.from, im.state.Record
			}
		}
	}
	if kind != "plan" {
		im.from = from
	}
	im.state = ImportState{Running: true, ImportAsk: a, Top: top, Filed: filed, FiledVideos: videos, Kind: kind, Plan: plan, Card: card, Record: record}
	im.cancel, im.done = cancel, make(chan struct{})
	done := im.done
	go func() {
		defer close(done)
		out := ImportState{Record: record}
		err := run(ctx, func(e progress.Event) {
			im.mu.Lock()
			im.state.record(e)
			im.mu.Unlock()
		}, &out, hashes)
		im.mu.Lock()
		defer im.mu.Unlock()
		s := &im.state
		s.Running = false
		if out.Plan != nil {
			s.Plan, s.CanLink, s.look = out.Plan, out.CanLink, out.look
		}
		s.Imported, s.Record = out.Imported, out.Record
		// Asked to carry on with the card still out: nothing new came in,
		// and what came in before is still what to show.
		if errors.As(err, new(FolderGoneError)) && before != nil && (out.Imported == nil || out.Imported.Placed == 0) {
			s.Imported = before
		}
		if errors.Is(err, context.Canceled) {
			s.Stopped = true
		} else if err != nil {
			s.failed(err)
		}
	}()
	return nil
}

func (s *ImportState) record(e progress.Event) {
	switch e.Stage {
	case progress.Moved:
		s.Moved, s.Bytes = e.Done, e.Total
	case progress.Filed:
		if s.Filed == nil {
			s.Filed = map[string]map[int]int{}
		}
		if s.Filed[e.Name] == nil {
			s.Filed[e.Name] = map[int]int{}
		}
		s.Filed[e.Name][e.N]++
		if e.Note == "video" {
			s.FiledVideos = countIn(s.FiledVideos, e.Name)
		}
	case progress.Catalog, progress.Compare:
		// A copy reads the records again, warm after its look: its bar
		// is its files alone.
		if s.Kind != "plan" {
			return
		}
		if e.Stage == progress.Catalog {
			s.Catalogued = e.Of
		} else {
			s.Compared = e.Of
		}
		s.Stage, s.N, s.Of = e.Stage, e.N, e.Of
	case progress.Read, progress.Copy, progress.Unpack, progress.Keep:
		// A new file starts at nothing; its bytes follow.
		if e.N != s.N || e.Stage != s.Stage {
			s.Done, s.Total = 0, 0
		}
		s.Stage, s.N, s.Of, s.Name = e.Stage, e.N, e.Of, e.Name
		if e.Total > 0 {
			s.Done, s.Total = e.Done, e.Total
		}
	}
}

// countIn adds one to year's count, making the map the first time.
func countIn(m map[string]int, year string) map[string]int {
	if m == nil {
		m = map[string]int{}
	}
	m[year]++
	return m
}

// failed says err, and what a person can do of it.
func (s *ImportState) failed(err error) {
	log.Printf("import %s: %v", s.Kind, err)
	s.Error = err.Error()
	importProblem(err, s)
}

// importProblem names in s an error a person can act on.
func importProblem(err error, s *ImportState) {
	var gone FolderGoneError
	var noLibrary LibraryGoneError
	var space NoSpaceError
	var other NotAPartError
	var broken library.DamagedError
	var unknown library.UnknownNameError
	var ambiguous library.AmbiguousNameError
	switch {
	case errors.As(err, &gone):
		s.Problem = "taken-out"
	case errors.As(err, &space):
		s.Problem, s.Need, s.Free = "no-space", space.Need, space.Free
	case errors.Is(err, ErrLibraryBusy):
		s.Problem = "busy"
	case errors.As(err, &noLibrary):
		s.Problem = "library-gone"
	case errors.As(err, &unknown):
		s.Problem, s.Name = "unknown-name", unknown.Name
	case errors.As(err, &ambiguous):
		s.Problem, s.Name = "ambiguous-name", ambiguous.Name
	case errors.Is(err, library.ErrNoLink):
		s.Problem = "no-link"
	case errors.Is(err, ErrNoPhotos):
		s.Problem = "no-photos"
	case errors.As(err, &other):
		s.Problem, s.Name = "not-a-part", filepath.Base(other.Path)
	case errors.As(err, &broken):
		s.Problem, s.Name = "damaged", filepath.Base(broken.Path)
	case errors.Is(err, fs.ErrPermission):
		s.Problem = "no-permission"
	}
}

// Thumbnail is the thumbnail of a file of the folder last looked at, by
// its path below it: made from the card's file, kept as the library's are,
// by content, so a photo that comes in has it already. Only a file the
// look read is shown: no other path of the disk is reached from here.
func (im *Importing) Thumbnail(ctx context.Context, path string) (string, error) {
	im.mu.Lock()
	// The hashes are written by a look while it runs.
	if im.state.Running && im.state.Kind == "plan" {
		im.mu.Unlock()
		return "", fs.ErrNotExist
	}
	src := filepath.Join(im.hashesOf, filepath.FromSlash(path))
	hash, ok := im.hashes.Hash(src)
	if hash == "" {
		hash = im.read[src]
	}
	im.mu.Unlock()
	if !ok {
		return "", fs.ErrNotExist
	}
	// A file the look did not read whole is read now, the lock let go.
	if hash == "" {
		var err error
		if hash, err = library.ContentOf(src); err != nil {
			return "", err
		}
		im.mu.Lock()
		if im.read == nil {
			im.read = map[string]string{}
		}
		im.read[src] = hash
		im.mu.Unlock()
	}
	file, _, err := cached(ctx, thumbsDir, library.Key{Hash: hash}, drawing{}, func() (string, string, error) { return src, "", nil })
	return file, err
}

// canLink is whether the disk lets a file of dir have a second name in the
// library: tried on the first file found.
func canLink(dir string) bool {
	root, err := ChosenLibrary()
	if err != nil {
		return false
	}
	var first string
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			first = path
			return fs.SkipAll
		}
		return nil
	})
	return first != "" && library.CanLink(first, root)
}

// Stop ends the run going on between two files; what is in stays in. A
// copy waiting for its card is ended too: it is not carried on when the
// card, or another with its name, comes back.
func (im *Importing) Stop() <-chan struct{} {
	im.mu.Lock()
	defer im.mu.Unlock()
	if !im.state.Running && im.state.Problem == "taken-out" {
		im.state.Problem, im.state.Error, im.state.Stopped = "", "", true
	}
	if im.cancel == nil {
		return ended
	}
	im.cancel()
	return im.done
}

// Arrived are the n photos the last copy brought in, newest first: none
// already in the library, none a phone sent meanwhile.
func (im *Importing) Arrived(n int) (PhotoList, error) {
	im.mu.Lock()
	dir, kind, from := im.state.Dir, im.state.Kind, im.from
	im.mu.Unlock()
	if kind == "plan" || kind == "" {
		return listOf([]GridPhoto{}, []string{}), nil
	}
	return Latest(n, from, sourceOf(TopName(dir)))
}

// ImportNow is an import as every page of the window says it, for the way back
// to its screen: small, asked every second.
type ImportNow struct {
	Name string `json:"name"` // ImportState.Top
	// Doing is "reading" the folder, "importing" it, "waiting" for its card
	// to come back, or "ready", read and not yet copied.
	Doing string `json:"doing"`
	N     int    `json:"n"`
	Of    int    `json:"of"`
}

// Now is the import that has a screen to go back to, nil when none has.
func (im *Importing) Now() *ImportNow {
	im.mu.Lock()
	defer im.mu.Unlock()
	s := &im.state
	now := &ImportNow{Name: s.Top, N: s.N, Of: s.Of}
	switch {
	case s.Running && s.Kind == "plan":
		now.Doing = "reading"
	case s.Running:
		now.Doing = "importing"
	case s.Problem == "taken-out":
		now.Doing = "waiting"
	case s.Kind == "plan" && s.Plan != nil && s.Error == "":
		now.Doing = "ready"
	default:
		return nil
	}
	return now
}

// State is where the import stands; none run is the zero state.
func (im *Importing) State() ImportState {
	im.mu.Lock()
	defer im.mu.Unlock()
	s := im.state
	// The run goes on counting in its own map while this one is written out.
	filed := map[string]map[int]int{}
	for year, months := range s.Filed {
		filed[year] = maps.Clone(months)
	}
	s.Filed = filed
	s.FiledVideos = maps.Clone(s.FiledVideos)
	return s
}
