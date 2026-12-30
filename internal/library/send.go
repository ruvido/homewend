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
}

// Departing is what of a folder goes to another computer's library, and
// what does not.
type Departing struct {
	Files []ToSend
	// Beside are the files their apps kept beside them (Folder.Kept).
	Beside []KeptFile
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
	for _, item := range f.Items {
		if !in[item.Path] {
			continue
		}
		// Its day as an import here would give it (Import).
		item = item.dated()
		if c, ok := days[item.Path]; ok && !c.yields(item.Capture) {
			item.Capture = c
		}
		out.Files = append(out.Files, ToSend{Path: item.Path, Size: sizeOf(item.Path), Card: item.card()})
	}
	out.Beside, _ = f.keptFor(in)
	out.Files = slices.Clip(out.Files)
	return out, nil
}

// Ended decides how it ends, sent being what went (Counts.end).
func (c *Counts) Ended(sent int) { c.end(sent) }
