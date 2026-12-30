// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/remote"
)

// SendLook is a folder before anything of it is sent, for a person to choose
// what goes: all its groups, those that stay out by themselves too, and what
// the library has of each file.
type SendLook struct {
	Groups []LookGroup
	Files  []LookFile
	// Asked is the choice proposed, each group as its kind says.
	Asked library.Asked
	// Catalogs, MissingVideos and Unreadable are as Counts has them.
	Catalogs      []library.AppCatalog
	MissingVideos []string
	Unreadable    int
	// Disk is the library's; zero when it did not say.
	Disk remote.Disk

	dir     string
	leaving library.Leaving
}

// LookGroup is a group, and where its files are in SendLook.Files.
type LookGroup struct {
	library.Group
	Files []int
}

// LookFile is a file of the folder.
type LookFile struct {
	Path  string // below the folder, with /
	Group int
	Size  int64
	Video bool
	Held  FileHeld
	Hash  string
	// Albums it is in, and Says: it tells more than its file (Card.Says).
	Albums []string
	Says   bool

	full string
}

// FileHeld is what the library has of a file.
type FileHeld int

const (
	HeldNot     FileHeld = iota
	HeldIn               // it is there
	HeldDeleted          // it was, and was deleted: out unless asked back
	HeldUnread           // the file does not read: nothing is known of it
)

// SendPlan is what a choice sends.
type SendPlan struct {
	Photos, Videos int // new to the library
	Bytes          int64
	InLibrary      int
	Twins          int
	Deleted        int // that stay out
	Back           int // deleted, and sent again
	Told           int // in, and told their albums and marks
	Albums         int
	Unreadable     int
	Years          []library.ImportYear
	// In are the files that go of each group, those there already too.
	In []int
}

// lookToSend reads every file of the folder and asks the library for each.
func lookToSend(ctx context.Context, dir string, folder library.Folder, leaving library.Leaving, to Destination, asked library.Asked, kept *hashesKept, say progress.Func) (SendLook, error) {
	look := SendLook{Asked: asked, Catalogs: folder.Catalogs, Unreadable: folder.Unreadable, dir: dir, leaving: leaving}
	if look.Asked.Dating == nil {
		look.Asked.Dating = map[string]string{}
	}
	all := library.Asked{Choice: &library.Choice{}, Dating: asked.Dating}
	for _, g := range leaving.Groups {
		all.Choice.In = append(all.Choice.In, g.Folder)
	}
	going, err := leaving.Departing(all)
	if err != nil {
		return look, err
	}
	of := map[string]int{}
	for i, g := range leaving.Groups {
		look.Groups = append(look.Groups, LookGroup{Group: g})
		for _, p := range g.Paths {
			of[p] = i
		}
	}
	var total, done int64
	for _, f := range going.Files {
		total += f.Size
	}
	for i, f := range going.Files {
		tell := func(n int64) {
			say.Emit(progress.Event{Stage: progress.Hash, N: i + 1, Of: len(going.Files), Name: filepath.Base(f.Path), Done: done + n, Total: total})
		}
		tell(0)
		hash, err := kept.of(ctx, f.Path, tell)
		if ctx.Err() != nil {
			kept.save()
			return look, ctx.Err()
		}
		done += f.Size
		rel, _ := filepath.Rel(dir, f.Path)
		at := LookFile{Path: filepath.ToSlash(rel), Group: of[f.Path], Size: f.Size, Video: library.IsVideo(f.Path), Albums: f.Card.Albums, Says: f.Card.Says(), full: f.Path, Hash: hash}
		if err != nil {
			at.Held = HeldUnread
		}
		look.Files = append(look.Files, at)
	}
	kept.save()
	hold := map[string]FileHeld{}
	for some := range slices.Chunk(going.Files, remote.MaxHave) {
		var hashes []string
		var previews []remote.Preview
		for _, f := range some {
			hash, err := kept.of(ctx, f.Path, nil)
			if err != nil {
				continue
			}
			hashes = append(hashes, hash)
			if f.Preview {
				previews = append(previews, remote.Preview{Hash: hash, Card: f.Card.Digest()})
			}
		}
		if len(hashes) == 0 {
			continue
		}
		var held remote.Held
		var looked []string
		if err := patient(ctx, say, func() (err error) {
			if held, err = to.Have(ctx, hashes); err == nil && len(previews) > 0 {
				looked, err = to.Looked(ctx, previews)
			}
			return err
		}); err != nil {
			return look, err
		}
		for _, h := range slices.Concat(held.Have, looked) {
			hold[h] = HeldIn
		}
		for _, h := range held.Out {
			hold[h] = HeldDeleted
		}
	}
	for i, f := range look.Files {
		if f.Held != HeldUnread {
			look.Files[i].Held = hold[f.Hash]
		}
	}
	// By name, as a person looks for them.
	slices.SortStableFunc(look.Files, func(a, b LookFile) int {
		return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(a.Path, b.Path))
	})
	for i, f := range look.Files {
		look.Groups[f.Group].Files = append(look.Groups[f.Group].Files, i)
	}
	var films SendResult
	if err := tellFilms(ctx, to, going.Films, true, &films, say); err != nil {
		return look, err
	}
	look.MissingVideos = films.MissingVideos
	// Only to be shown: without it, the folder is chosen all the same.
	look.Disk, _ = to.Disk(ctx)
	return look, nil
}

// Chosen are the files that go as asked, by their place in Files.
func (l SendLook) Chosen(asked library.Asked) []bool {
	pick := map[string]bool{}
	if asked.Choice != nil {
		for _, p := range asked.Choice.Pick {
			pick[p] = true
		}
	}
	whole := make([]bool, len(l.Groups))
	for i, g := range l.Groups {
		whole[i] = asked.Choice.GroupIn(g.Group)
	}
	in := make([]bool, len(l.Files))
	for i, f := range l.Files {
		in[i] = whole[f.Group] || pick[f.Path]
	}
	return in
}

// Days are the days the files take as asked, by their place in Files.
func (l SendLook) Days(asked library.Asked) []time.Time {
	out := make([]time.Time, len(l.Files))
	days, err := l.leaving.Days(asked.Dating)
	if err != nil {
		return out
	}
	for i, f := range l.Files {
		out[i] = days[f.full]
	}
	return out
}

// Dating is what the undated photos of a group take their dates from.
func (l SendLook) Dating(group int, asked library.Asked) *library.GroupDating {
	held := map[string]bool{}
	for _, i := range l.Groups[group].Files {
		held[l.Files[i].full] = l.Files[i].Held == HeldIn
	}
	return l.leaving.Dating(l.Groups[group].Folder, asked.Dating, func(p string) bool { return held[p] })
}

// Plan is what asked sends, counted as Send counts it.
func (l SendLook) Plan(asked library.Asked) SendPlan {
	p := SendPlan{In: make([]int, len(l.Groups)), Unreadable: l.Unreadable}
	back := map[string]bool{}
	for _, name := range asked.BringBack {
		back[name] = true
	}
	// A photo twice in what goes is one: asked back by either name.
	wanted := map[string]bool{}
	in := l.Chosen(asked)
	for i, f := range l.Files {
		if in[i] && (back[f.Path] || back[library.BringAllBack]) {
			wanted[f.Hash] = true
		}
	}
	days := l.Days(asked)
	seen, albums, years := map[string]bool{}, map[string]bool{}, map[string]*library.ImportYear{}
	for i, f := range l.Files {
		if !in[i] {
			continue
		}
		p.In[f.Group]++
		if f.Held == HeldUnread {
			p.Unreadable++
			continue
		}
		for _, a := range f.Albums {
			albums[a] = true
		}
		if seen[f.Hash] {
			p.Twins++
			continue
		}
		seen[f.Hash] = true
		switch {
		case f.Held == HeldIn:
			p.InLibrary++
			if f.Says {
				p.Told++
			}
			continue
		case f.Held == HeldDeleted && !wanted[f.Hash]:
			p.Deleted++
			continue
		case f.Held == HeldDeleted:
			p.Back++
		}
		p.Bytes += f.Size
		year := ""
		if !days[i].IsZero() {
			year = days[i].Format("2006")
		}
		y := years[year]
		if y == nil {
			y = &library.ImportYear{Year: year}
			years[year] = y
		}
		if f.Video {
			p.Videos++
			y.Videos++
		} else {
			p.Photos++
			y.Photos++
		}
	}
	p.Albums, p.Years = len(albums), newestFirst(years)
	return p
}

// Dir is the folder.
func (l SendLook) Dir() string { return l.dir }
