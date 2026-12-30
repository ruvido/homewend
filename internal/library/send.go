// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/ruvido/homewend/internal/progress"
)

// ToSend is a photo or a video of a folder that goes to a library on
// another computer: its file, and the day an import here would give it,
// when neither its camera nor its name says one.
type ToSend struct {
	Path  string
	Size  int64
	Saved time.Time // the day its file was saved, or its app kept
	// Folder is its folder's day or year, "2014-02-17" or "2014".
	Folder string
}

// Departing is what of a folder goes to another computer's library, and
// what does not.
type Departing struct {
	Files []ToSend
	// Takeout are the files of an unpacked Google Takeout in it: they stay,
	// as their dates and albums are in files beside them that do not travel.
	Takeout int
	// Beside are the pictures an app drew of its photos: they stay, or
	// they would arrive as photos of their own.
	Beside int
	Counts
}

// Departing are f's files that go as asked: the groups an import here would
// bring in, each file with its day. emit hears the dates read.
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
		switch {
		case !in[item.Path]:
			continue
		case f.appNamed(item.Path) == GoogleTakeout:
			out.Takeout++
			continue
		case item.beside != "":
			out.Beside++
			continue
		}
		s := ToSend{Path: item.Path, Size: sizeOf(item.Path)}
		switch day := days[item.Path]; day.Source {
		case FromSaved:
			if info, err := os.Stat(item.Path); err == nil {
				s.Saved = info.ModTime()
			}
		case FromFolderDay:
			s.Folder = day.When.Format(time.DateOnly)
		case FromFolderYear:
			s.Folder = day.When.Format("2006")
		}
		// The day its app kept is surer than any of those.
		if item = item.dated(); !facts[item.Path].dated && item.Capture.Source == FromApp {
			s.Saved, s.Folder = item.Capture.When, ""
			if w := item.Capture.When; item.Capture.clock {
				s.Saved = time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), 0, time.Local)
			}
		}
		out.Files = append(out.Files, s)
	}
	out.Files = slices.Clip(out.Files)
	return out, nil
}

// Ended decides how it ends, sent being what went (Counts.end).
func (c *Counts) Ended(sent int) { c.end(sent) }
