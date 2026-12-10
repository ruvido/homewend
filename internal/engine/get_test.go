// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/takeout"
)

func TestAskedSinceFindsTheExportMadeAfterAsking(t *testing.T) {
	asked := time.Date(2026, 9, 26, 17, 58, 0, 0, time.UTC)
	exports := []takeout.Export{
		{Job: "older", Created: asked.Add(-time.Hour)},
		{Job: "ours", Created: asked.Add(30 * time.Second)},
		// Google's clock a little behind ours.
		{Job: "skewed", Created: asked.Add(-20 * time.Second)},
	}
	if got := askedSince(exports, asked); got != "ours" {
		t.Errorf("got %q, want the newest made after asking", got)
	}
	if got := askedSince(exports[:1], asked); got != "" {
		t.Errorf("got %q, want none: the only export predates the request", got)
	}
}

func TestARequestSurvivesBetweenRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".homewend", "request-2025.json")
	if req, err := loadRequest(path); err != nil || req.Job != "" || !req.Asked.IsZero() {
		t.Fatalf("no file: got %+v, %v; want an empty request", req, err)
	}
	want := request{Year: 2025, Asked: time.Date(2026, 9, 26, 17, 58, 0, 0, time.UTC), Job: "34255969"}
	if err := writeJSON(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := loadRequest(path)
	if err != nil || got.Year != want.Year || !got.Asked.Equal(want.Asked) || got.Job != want.Job {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

// The CLI asks before downloading a takeout this library does not hold any of
// yet: one whose list of files was only read is not begun, a download
// stopped before its first part is.
func TestFoundIsStartedOnlyWhenBegun(t *testing.T) {
	lib := t.TempDir()
	e := takeout.Export{Job: "job", Parts: []takeout.Part{{Filename: "part-001.zip"}}}
	g := Get{Library: lib}
	if g.found(e).Started {
		t.Error("nothing here: started")
	}
	work := filepath.Join(lib, library.WorkDir, "job")
	if err := writeJSON(filepath.Join(work, "state.json"), state{Manifest: "manifest.zip"}); err != nil {
		t.Fatal(err)
	}
	if g.found(e).Started {
		t.Error("its list of files only read: started")
	}
	if err := writeJSON(filepath.Join(work, "state.json"), state{Manifest: "manifest.zip", Profile: "ann"}); err != nil {
		t.Fatal(err)
	}
	if !g.found(e).Started {
		t.Error("a download stopped before its first part: not started")
	}
}

// What the CLI shows as the destination is where Run puts the photos: a
// begun takeout's profile, even after the account's was renamed; a new one,
// the account's.
func TestFoundSaysTheProfileRunFills(t *testing.T) {
	lib := t.TempDir()
	e := takeout.Export{Job: "job"}
	g := Get{Library: lib, Profile: "annie"}
	if p := g.found(e).Profile; p != "annie" {
		t.Errorf("not begun: %q, want the account's", p)
	}
	if err := writeJSON(filepath.Join(lib, library.WorkDir, "job", "state.json"), state{Manifest: "m.zip", Profile: "ann"}); err != nil {
		t.Fatal(err)
	}
	if p := g.found(e).Profile; p != "ann" {
		t.Errorf("begun as ann: %q, want ann", p)
	}
	g.Again = true
	if p := g.found(e).Profile; p != "annie" {
		t.Errorf("downloaded again: %q, want the account's", p)
	}
}

// A profile typed for a download is a folder of the library: one that would
// leave it is refused before a download starts.
func TestADownloadRefusesAProfileOutsideTheLibrary(t *testing.T) {
	for _, profile := range []string{"../escaped", ".homewend", "a/b"} {
		g := Get{Profile: profile}
		if _, err := g.Run(context.Background(), nil, nil); !errors.Is(err, ErrBadProfile) {
			t.Errorf("profile %q: %v, want ErrBadProfile", profile, err)
		}
	}
}

// A file half written by a crash before this run goes at the next write
// beside it; one being written now stays.
func TestWriteJSONTidiesWhatACrashLeft(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "phones.json")
	old, now := path+".123.tmp", path+".456.tmp"
	for _, f := range []string{old, now} {
		os.WriteFile(f, nil, 0o600)
	}
	before := started.Add(-time.Hour)
	os.Chtimes(old, before, before)
	if err := writeJSON(path, map[string]int{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the crash's file stayed")
	}
	if _, err := os.Stat(now); err != nil {
		t.Error("a file being written went")
	}
}
