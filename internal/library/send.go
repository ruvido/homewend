// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"slices"
	"time"

	"github.com/ruvido/homewend/internal/progress"
)

// ToSend is a photo or a video of a folder that goes to a library on
// another computer: its file and all that is known of it.
type ToSend struct {
	Path string
	Size int64
	Card Card
	// Preview is one of an app's: it goes after the originals, which it may
	// be of.
	Preview bool
	// with are the other previews of the same original (Card.With).
	with []ToSend
}

// Departing is what of a folder goes to another computer's library, and
// what does not.
type Departing struct {
	Files []ToSend
	// Beside are the files their apps kept beside them (Folder.Kept).
	Beside []KeptFile
	// Films are those its apps knew that are not in it.
	Films []CardFilm
	Counts
}

// Departing are f's files that go as asked: the groups an import here would
// bring in, each file with its card. emit hears the dates read.
func (f Folder) Departing(ctx context.Context, choice *Choice, emit progress.Func) (Departing, error) {
	out := Departing{Counts: Counts{Unreadable: f.Unreadable, Catalogs: f.Catalogs}}
	facts := map[string]fileFacts{}
	for i, item := range f.Items {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		emit.Emit(progress.Event{Stage: progress.Read, N: i + 1, Of: len(f.Items)})
		when, source, ok := fileDate(item.Path, item.name())
		facts[item.Path] = fileFacts{taken: when, source: source, dated: ok && source.certain()}
	}
	groups, err := classify(f, func(path string) bool { return facts[path].dated }, choice, nil)
	if err != nil {
		return out, err
	}
	in := chosen(f, groups, choice)
	out.LeftOut = leftOut(groups, in)
	days, err := undatedAs(datingsOf(f, groups, func(p string) (time.Time, DateSource, bool) {
		return facts[p].taken, facts[p].source, !facts[p].taken.IsZero()
	}), nil)
	if err != nil {
		return out, err
	}
	knew := map[int64][]cardMaster{}
	for _, m := range f.masters {
		if m.size > 0 && !slices.Contains(knew[m.size], m.card()) {
			knew[m.size] = append(knew[m.size], m.card())
		}
	}
	for _, item := range f.Items {
		if !in[item.Path] {
			continue
		}
		// Its day as an import here would give it (Import).
		item = item.dated()
		if c, ok := days[item.Path]; ok && !c.yields(item.Capture) {
			item.Capture = c
		}
		s := ToSend{Path: item.Path, Size: sizeOf(item.Path), Card: item.card(), Preview: item.preview != nil}
		s.Card.Knew = knew[s.Size]
		if s.Preview && item.preview.size != s.Size {
			s.Card.Knew = append(slices.Clip(s.Card.Knew), knew[item.preview.size]...)
		}
		out.Files = append(out.Files, s)
	}
	versions := map[cardMaster][]ToSend{}
	for _, s := range out.Files {
		if s.Preview {
			m := s.Card.Preview.master()
			versions[m] = append(versions[m], s)
		}
	}
	for i := range out.Files {
		s := &out.Files[i]
		if !s.Preview {
			continue
		}
		for _, other := range versions[s.Card.Preview.master()] {
			if other.Path != s.Path {
				s.with = append(s.with, other)
			}
		}
	}
	slices.SortStableFunc(out.Files, func(a, b ToSend) int {
		switch {
		case a.Preview == b.Preview:
			return 0
		case b.Preview:
			return -1
		}
		return 1
	})
	for _, film := range f.films {
		if f.comesFrom(film.path, in) {
			out.Films = append(out.Films, CardFilm{film.facts.width, film.facts.height, film.facts.length, film.master.card(), film.says.card()})
		}
	}
	out.Beside, _ = f.keptFor(in)
	out.Files = slices.Clip(out.Files)
	return out, nil
}

// Ended decides how it ends, sent being what went (Counts.end).
func (c *Counts) Ended(sent int) { c.end(sent) }
