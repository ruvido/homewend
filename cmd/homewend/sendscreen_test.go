// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/remote"
)

// The screen fits its window at every moment of a run, whatever its size,
// and says what became of the photos.
func TestTheSendingScreenFitsItsWindow(t *testing.T) {
	long := strings.Repeat("a long folder/", 20) + "IMG_0001.JPG"
	run := []progress.Event{
		{Stage: progress.Read, N: 3, Of: 40},
		{Stage: progress.Count, Name: "photos", N: 12304, Total: 48 << 30}, {Stage: progress.Count, Name: "videos", N: 211, Total: 9 << 30},
		{Stage: progress.Count, Name: "albums", N: 34}, {Stage: progress.Count, Name: "left-out", N: 7}, {Stage: progress.Count, Name: "unreadable", N: 1},
		{Stage: progress.Count, Name: "app", N: 1, Note: "Aperture"},
		{Stage: progress.Hash, N: 5, Of: 12515, Done: 1 << 20, Total: 57 << 30},
		{Stage: progress.Hash, N: 12515, Of: 12515, Done: 57 << 30, Total: 57 << 30},
		{Stage: progress.Count, Name: "in-library", N: 11020}, {Stage: progress.Count, Name: "twins", N: 12}, {Stage: progress.Count, Name: "deleted", N: 3},
		{Stage: progress.Found, N: 1495, Of: 12515, Total: 8 << 30},
		{Stage: progress.Sending, Name: long, Total: 5 << 20}, {Stage: progress.Sending, Name: "b.mov", Total: 1 << 30},
		{Stage: progress.Sending, Name: long, Done: 2 << 20, Total: 5 << 20}, {Stage: progress.Moved, Done: 3 << 20, Total: 8 << 30},
		{Stage: progress.Sent, N: 1, Of: 1495, Name: long, Done: 5 << 20, Total: 8 << 30},
		{Stage: progress.Away},
		{Stage: progress.Sent, N: 2, Of: 1495, Name: "b.mov", Done: 6 << 20, Total: 8 << 30, Note: "unreadable"},
		{Stage: progress.Keep, N: 2, Of: 6},
	}
	for _, size := range [][2]int{{200, 60}, {120, 36}, {100, 24}, {84, 18}, {80, 24}, {60, 16}, {40, 14}} {
		s := newSendScreen(look{on: true}, "homewend import /photos", "casa", func() {})
		s.width, s.height = size[0], size[1]
		for i := -1; i < len(run); i++ {
			if i >= 0 {
				s.seen.event(run[i])
				s.seen.measure(s.seen.began.Add(time.Duration(i) * time.Second))
			}
			lines := s.lines(s.seen.began.Add(time.Duration(i) * time.Second))
			if len(lines) > size[1] {
				t.Errorf("%v after %d: %d lines", size, i, len(lines))
			}
			for _, line := range lines {
				if w := ansi.StringWidth(line); w > size[0] {
					t.Errorf("%v after %d: %d columns: %q", size, i, w, ansi.Strip(line))
				}
			}
		}
		all := ansi.Strip(strings.Join(s.lines(time.Now()), "\n"))
		want := []string{"12,304", "11,020", "1,495", "Aperture"}
		if size[0] >= 100 && size[1] >= 36 {
			want = append(want, "b.mov", "unreadable", "IMG_0001.JPG")
		}
		for _, w := range want {
			if size[0] >= 80 && !strings.Contains(all, w) {
				t.Errorf("%v: no %q in\n%s", size, w, all)
			}
		}
	}
}

// The person ticks what goes, folder by folder or photo by photo, and the
// screen fits any window all along; what they ticked is what is asked.
func TestWhatGoesIsChosen(t *testing.T) {
	look := engine.SendLook{Catalogs: []library.AppCatalog{{App: "Lightroom", Path: "lr/Catalog.lrcat"}}, Disk: remote.Disk{Free: 40 << 20, Total: 1 << 30, Photos: 300 << 20, Videos: 1}}
	for i, g := range []library.Group{{Folder: strings.Repeat("summer/", 20) + "sea", Kind: library.Photos}, {Folder: "scans", Kind: library.Unsure}, {Folder: "site", Kind: library.Project, Mark: "package.json"}} {
		group := engine.LookGroup{Group: g}
		for n := range 40 {
			held := engine.HeldNot
			if i == 0 {
				held = []engine.FileHeld{engine.HeldIn, engine.HeldNot, engine.HeldNot, engine.HeldDeleted}[n%4]
			}
			group.Files = append(group.Files, len(look.Files))
			look.Files = append(look.Files, engine.LookFile{Path: g.Folder + "/IMG_" + strconv.Itoa(1000+n) + ".JPG", Group: i, Size: 1 << 20, Held: held, Hash: strconv.Itoa(len(look.Files))})
		}
		look.Groups = append(look.Groups, group)
	}
	c := newChoosing(look0, "homewend import /photos", "casa", look)
	fits := func(when string) {
		t.Helper()
		for _, size := range [][2]int{{200, 60}, {120, 34}, {100, 24}, {84, 18}, {80, 24}, {60, 16}, {40, 14}} {
			lines := c.lines(size[0], size[1])
			if len(lines) > size[1] {
				t.Errorf("%s %v: %d lines", when, size, len(lines))
			}
			for _, line := range lines {
				if w := ansi.StringWidth(line); w > size[0] {
					t.Errorf("%s %v: %d columns: %q", when, size, w, ansi.Strip(line))
				}
			}
			if all := ansi.Strip(strings.Join(lines, "\n")); !strings.Contains(all, "│ "+signCursor+" ") {
				t.Errorf("%s %v: no cursor in\n%s", when, size, all)
			}
		}
	}
	press := func(keys ...string) {
		t.Helper()
		for _, k := range keys {
			if _, done := c.key(k); done {
				t.Fatalf("%s ended it", k)
			}
			fits(k)
		}
	}
	fits("first")
	photos := func(want int) {
		t.Helper()
		if c.plan.Photos != want {
			t.Errorf("%d photos to send, want %d", c.plan.Photos, want)
		}
	}
	photos(60) // a project stays out by itself
	press("down", "space")
	photos(20)
	press("right", "down", "space", "down", "space", "left") // two scans alone
	photos(22)
	press("up", "b") // the deleted, back
	photos(32)
	press("right", "end", "space", "esc") // but the last of them
	photos(31)
	a, done := c.key("enter")
	if !done || !a.yes || !slices.Equal(a.asked.Choice.Pick, []string{"scans/IMG_1001.JPG", "scans/IMG_1002.JPG"}) || len(a.asked.BringBack) != 9 || len(a.asked.Choice.In) != 0 {
		t.Errorf("asked: %+v %+v", a.asked.Choice, a.asked.BringBack)
	}
	if all := ansi.Strip(strings.Join(c.lines(120, 40), "\n")); c.short() || !strings.Contains(all, "42 MB free of 1.1 GB") || !strings.Contains(all, "Free after") {
		t.Errorf("the disk is not said:\n%s", all)
	}
	// Lightroom's catalog is a row, that nothing opens or ticks.
	press("end", "space", "right", "d", "b")
	photos(31)
	if all := ansi.Strip(strings.Join(c.lines(120, 40), "\n")); c.open >= 0 || !strings.Contains(all, "✘ Catalog.lrcat") || !strings.Contains(all, "in Lightroom aren't imported yet") {
		t.Errorf("no catalog in\n%s", all)
	}
	press("home", "a") // all of it does not fit
	if all := ansi.Strip(strings.Join(c.lines(120, 40), "\n")); !c.short() || !strings.Contains(all, "Not enough space") {
		t.Errorf("no room, and it is not said:\n%s", all)
	}
	press("enter")
	press("a") // all, then nothing: Enter sends nothing
	photos(0)
	press("enter")
	if a, done := c.key("q"); !done || a.yes {
		t.Errorf("q: %+v, %v", a, done)
	}
}

var look0 = look{on: true}

// Two folders of one name are told apart by where they are.
func TestFoldersOfOneNameAreToldApart(t *testing.T) {
	var look engine.SendLook
	for i, f := range []string{"rome/day", "oslo/day", "oslo/night"} {
		look.Groups = append(look.Groups, engine.LookGroup{Group: library.Group{Folder: f, Kind: library.Photos}, Files: []int{i}})
		look.Files = append(look.Files, engine.LookFile{Path: f + "/a.jpg", Group: i, Hash: f})
	}
	rows := strings.Split(ansi.Strip(strings.Join(newChoosing(look0, "", "casa", look).folders(80, 3), "\n")), "\n")
	for i, want := range []string{"day  rome ", "day  oslo ", "night   "} {
		if !strings.Contains(rows[i], want) {
			t.Errorf("%q does not say %q", rows[i], want)
		}
	}
}
