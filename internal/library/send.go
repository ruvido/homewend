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

// Leaving is a folder read to be sent: its files with their dates, in the
// groups an import here would make of them, and what goes as it is asked,
// time and again, no file read twice.
type Leaving struct {
	f     Folder
	facts map[string]fileFacts
	// Groups are the folder's, as a look has them.
	Groups  []Group
	datings map[string]dating
}

// Leaving reads the dates of f. emit hears them read.
func (f Folder) Leaving(ctx context.Context, emit progress.Func) (Leaving, error) {
	// What an app says is read once, not at each choice.
	f.Items = slices.Clone(f.Items)
	l := Leaving{f: f, facts: map[string]fileFacts{}}
	for i, item := range f.Items {
		if err := ctx.Err(); err != nil {
			return l, err
		}
		emit.Emit(progress.Event{Stage: progress.Read, N: i + 1, Of: len(f.Items)})
		item = item.dated()
		f.Items[i] = item
		when, source, ok := fileDate(item.Path, item.name())
		l.facts[item.Path] = fileFacts{taken: when, source: source, dated: ok && source.certain()}
	}
	var err error
	if l.Groups, err = classify(f, func(path string) bool { return l.facts[path].dated }, nil, nil); err != nil {
		return l, err
	}
	l.datings = datingsOf(f, l.Groups, func(p string) (time.Time, DateSource, bool) {
		return l.facts[p].taken, l.facts[p].source, !l.facts[p].taken.IsZero()
	})
	return l, nil
}

// Days are the days of the files, by path, with dating asked; zero for none.
func (l Leaving) Days(dating map[string]string) (map[string]time.Time, error) {
	days, err := undatedAs(l.datings, dating)
	if err != nil {
		return nil, err
	}
	out := make(map[string]time.Time, len(l.f.Items))
	for _, item := range l.f.Items {
		out[item.Path] = l.as(item, days).Capture.When
	}
	return out, nil
}

// as is item with its day as an import here would give it (Import).
func (l Leaving) as(item Item, days map[string]Capture) Item {
	if c, ok := days[item.Path]; ok && !c.yields(item.Capture) {
		item.Capture = c
	}
	return item
}

// Dating is what the files of group with no camera's date take theirs from,
// as asked, those the library holds aside; nil when each has one.
func (l Leaving) Dating(group string, asked map[string]string, held func(path string) bool) *GroupDating {
	d, ok := l.datings[group]
	if !ok {
		return nil
	}
	return d.said(group, asked, held)
}

// Departing are the files that go as asked: the groups chosen, each file with
// its card.
func (l Leaving) Departing(asked Asked) (Departing, error) {
	f := l.f
	out := Departing{Counts: Counts{Unreadable: f.Unreadable, Catalogs: f.Catalogs}}
	if err := asked.Choice.check(l.Groups); err != nil {
		return out, err
	}
	back, err := asked.bringsBack(f)
	if err != nil {
		return out, err
	}
	in := chosen(f, l.Groups, asked.Choice)
	out.LeftOut = leftOut(l.Groups, in)
	days, err := undatedAs(l.datings, asked.Dating)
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
		item = l.as(item, days)
		s := ToSend{Path: item.Path, Size: sizeOf(item.Path), Card: item.card(), Preview: item.preview != nil}
		s.Card.Back = back(item.Path)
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
