// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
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

// Before anything goes, the screen says what will and asks, in any window;
// each answer is heard.
func TestTheSendingScreenAsksFirst(t *testing.T) {
	plan := engine.SendResult{Sent: 1495, Videos: 211, Bytes: 8 << 30, Albums: 34, Told: 20}
	for y := 2026; y > 2010; y-- {
		plan.Years = append(plan.Years, library.ImportYear{Year: strconv.Itoa(y), Photos: 100, Videos: 3})
	}
	plan.LeftOut = []library.OutGroup{{Group: library.Group{Folder: "scans", Kind: library.Unsure}, Files: 7}}
	plan.Catalogs = []library.AppCatalog{{App: "Lightroom", Path: "lr/Catalog.lrcat"}}
	for key, want := range map[string]bool{"enter": true, "y": true, "q": false, "esc": false} {
		s := newSendScreen(look{on: true}, "homewend import /photos", "casa", func() { t.Error("stopped") })
		s.seen.event(progress.Event{Stage: progress.Found, N: 1495, Of: 1515, Total: 8 << 30})
		heard := make(chan bool)
		go func() { heard <- s.confirm(t.Context(), plan) }()
		for asking := false; !asking; time.Sleep(time.Millisecond) {
			s.seen.mu.Lock()
			asking = s.seen.plan != nil
			s.seen.mu.Unlock()
		}
		for _, size := range [][2]int{{200, 60}, {120, 34}, {100, 24}, {84, 18}, {80, 24}, {60, 16}, {40, 14}} {
			s.width, s.height = size[0], size[1]
			lines := s.lines(time.Now())
			if len(lines) > size[1] {
				t.Errorf("%v: %d lines", size, len(lines))
			}
			all := ansi.Strip(strings.Join(lines, "\n"))
			if !strings.Contains(all, "? Send 1284 photos") {
				t.Errorf("%v: no question in\n%s", size, all)
			}
			for _, w := range []string{"34 albums", "Lightroom", "scans", "2026"} {
				if size[0] >= 100 && size[1] >= 34 && !strings.Contains(all, w) {
					t.Errorf("%v: no %q in\n%s", size, w, all)
				}
			}
		}
		press := map[string]tea.KeyPressMsg{"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "y": {Code: 'y', Text: "y"}, "q": {Code: 'q', Text: "q"}}[key]
		for {
			s.Update(press)
			select {
			case yes := <-heard:
				if yes != want {
					t.Errorf("%s: %v", key, yes)
				}
			case <-time.After(5 * time.Millisecond):
				continue
			}
			break
		}
	}
}
