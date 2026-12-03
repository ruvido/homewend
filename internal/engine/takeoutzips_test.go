// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
)

// Zips downloaded by hand are unpacked and filed as a download's parts are:
// a photo by its sidecar's date, though the two came in different zips; a
// video too large for a zip, bare, as one. Drive's files stay out, and
// nothing is left in the work dir. The parts are left as they were; a stop
// carries on with the part it had not opened, the same parts once more
// bring nothing, and into another profile they come again.
func TestTakeoutZipsDownloadedByHandAreImported(t *testing.T) {
	config(t)
	root := t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	const taken = `{"photoTakenTime":{"timestamp":"1721000000"}}` // July 2024
	downloads := t.TempDir()
	zips := map[string][]byte{
		"takeout-001.zip": archive(t, map[string]string{
			"Takeout/archive_browser.html": `
				<div class="extracted-folder-name">Photos from 2024</div>
				<div class="extracted-file-name">a.jpg</div>
				<div class="extracted-file-name">b.jpg</div>
				<div class="extracted-file-name">IMG_0010.mov</div>`,
			"Takeout/Google Photos/Photos from 2024/a.jpg":                            "photo a",
			"Takeout/Google Photos/Photos from 2024/a.jpg.supplemental-metadata.json": taken,
			"Takeout/Google Photos/Photos from 2024/b.jpg":                            "photo b",
			// The same photo in an album: in the library once.
			"Takeout/Google Photos/Trip/a.jpg":                            "photo a",
			"Takeout/Google Photos/Trip/a.jpg.supplemental-metadata.json": taken,
			"Takeout/Drive/report.pdf":                                    "a document",
			"Takeout/Drive/holiday.jpg":                                   "a picture in Drive",
		}),
		"takeout-002.zip": archive(t, map[string]string{
			"Takeout/Google Photos/Photos from 2024/b.jpg.supplemental-metadata.json": taken,
		}),
		"IMG_0010.mov": []byte("a video"),
	}
	var paths []string
	for _, name := range []string{"takeout-001.zip", "takeout-002.zip", "IMG_0010.mov"} {
		path := filepath.Join(downloads, name)
		if err := os.WriteFile(path, zips[name], 0o444); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	run := func(ctx context.Context, profile string, emit progress.Func) (Result, []string, error) {
		var story []string
		result, err := ImportTakeout(ctx, paths, profile, func(e progress.Event) {
			if e.Stage == progress.Unpack || e.Stage == progress.Already {
				story = append(story, e.Stage+" "+e.Name)
			}
			emit.Emit(e)
		})
		return result, story, err
	}

	// Stopped once the first zip is in: the second is not opened.
	ctx, stop := context.WithCancel(context.Background())
	_, story, err := run(ctx, "ron", func(e progress.Event) {
		if e.Stage == progress.Moved {
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) || strings.Join(story, ", ") != "unpack takeout-001.zip, unpack takeout-002.zip" {
		t.Fatalf("stopped: %v, %q", err, story)
	}

	result, story, err := run(context.Background(), "ron", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(story, ", "); got != "already takeout-001.zip, unpack takeout-002.zip, unpack IMG_0010.mov" {
		t.Errorf("carried on as %q", got)
	}
	for _, name := range []string{"a.jpg", "b.jpg"} {
		if _, err := os.Stat(filepath.Join(root, "ron", "2024", "07", name)); err != nil {
			t.Errorf("%s is not filed under July 2024: %v", name, err)
		}
	}
	if result.Organized.Videos != 1 {
		t.Errorf("videos %d, want the bare one", result.Organized.Videos)
	}
	// Nothing of Drive in the library, and nothing but sidecars left to
	// read again.
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(path, "zips") && !strings.HasSuffix(path, ".json") && !strings.HasSuffix(path, ".html") {
			t.Errorf("left in the work dir: %s", path)
		}
		if err == nil && (d.Name() == "report.pdf" || d.Name() == "holiday.jpg") {
			t.Errorf("Drive's file is in the library: %s", path)
		}
		return nil
	})
	if !result.Verification.Complete() || result.Verification.Declared != 3 {
		t.Errorf("verification %+v", result.Verification)
	}
	for name, data := range zips {
		if got, err := os.ReadFile(filepath.Join(downloads, name)); err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s was changed: %v", name, err)
		}
	}

	result, story, err = run(context.Background(), "ron", nil)
	if err != nil || result.Organized.Placed != 0 || strings.Count(strings.Join(story, ", "), "already") != 3 {
		t.Errorf("again: placed %d, %q, %v", result.Organized.Placed, story, err)
	}
	// Said as a card already in is.
	if done := result.Organized.Imported(); done.Outcome != library.OutcomeKnown {
		t.Errorf("again: %s, want known", done.Outcome)
	}

	_, story, err = run(context.Background(), "anna", nil)
	if err != nil || strings.Contains(strings.Join(story, ", "), "already") {
		t.Errorf("into another profile: %q, %v", story, err)
	}

	// A file that is no part is refused before anything is read.
	if _, err := ImportTakeout(context.Background(), append(paths, filepath.Join(downloads, "TAKEOUT-003.ZIP.txt")), "ron", nil); !errors.As(err, new(NotAPartError)) {
		t.Errorf("no part: %v", err)
	}
}

// Without the zip that holds the manifest, the photos come all the same,
// with nothing to count them against.
func TestTakeoutZipsWithoutTheManifestAreImported(t *testing.T) {
	config(t)
	root := t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "takeout-002.zip")
	if err := os.WriteFile(path, archive(t, map[string]string{
		"Takeout/Google Photos/Photos from 2024/a.jpg":                            "photo a",
		"Takeout/Google Photos/Photos from 2024/a.jpg.supplemental-metadata.json": `{"photoTakenTime":{"timestamp":"1721000000"}}`,
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	drive := filepath.Join(t.TempDir(), "takeout-009.zip")
	if err := os.WriteFile(drive, archive(t, map[string]string{"Takeout/Drive/a.jpg": "a picture"}), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportTakeout(context.Background(), []string{drive}, "ron", nil); !errors.Is(err, ErrNoPhotos) {
		t.Errorf("Drive alone: %v", err)
	}
	result, err := ImportTakeout(context.Background(), []string{path}, "ron", nil)
	if err != nil || result.Organized.Placed != 1 || result.Verification.Declared != 0 {
		t.Fatalf("placed %d, verification %+v, %v", result.Organized.Placed, result.Verification, err)
	}
	if _, err := os.Stat(filepath.Join(root, "ron", "2024", "07", "a.jpg")); err != nil {
		t.Error(err)
	}
}

// The window's takeout runs as its copy does, and ends as it does: what
// came in counted by year, the parts' bytes for its bar, and its photos
// the last arrived.
func TestTheWindowImportsATakeoutsZips(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "takeout-001.zip")
	if err := os.WriteFile(path, archive(t, map[string]string{
		"Takeout/Google Photos/Photos from 2024/a.jpg":      "photo a",
		"Takeout/Google Photos/Photos from 2024/a.jpg.json": `{"photoTakenTime":{"timestamp":"1721000000"}}`,
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	var im Importing
	if err := im.Takeout(ImportAsk{Profile: "ron"}); !errors.Is(err, ErrNoZips) {
		t.Errorf("no zip: %v", err)
	}
	if err := im.Takeout(ImportAsk{Zips: []string{path}, Profile: "ron"}); err != nil {
		t.Fatal(err)
	}
	s := importEnded(t, &im)
	if s.Error != "" || s.Imported == nil || s.Imported.Placed != 1 || s.Imported.Outcome != library.OutcomeNew {
		t.Fatalf("%+v", s)
	}
	// The years filled and the bar full, as a copy's.
	if len(s.Filed) != 1 || s.Bytes == 0 || s.Moved != s.Bytes || s.Stage != progress.Unpack {
		t.Errorf("filed %v, moved %d of %d, stage %q", s.Filed, s.Moved, s.Bytes, s.Stage)
	}
	if list, err := im.Arrived(6); err != nil || len(list.Photos) != 1 {
		t.Errorf("arrived %+v, %v", list, err)
	}
}
