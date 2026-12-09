// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/thumb"
	"github.com/ruvido/homewend/internal/thumb/thumbtest"
)

// Every photo of the library is given its thumbnail; one that cannot be is
// counted as done, and not tried again.
func TestThumbnailsAreMadeForTheLibrary(t *testing.T) {
	config(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	root := t.TempDir()
	if _, err := UpdateSettings(func(s *Settings) { s.Library = root }); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, library.WorkDir), 0o755)
	c, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(root, "good.png"))
	if err != nil {
		t.Fatal(err)
	}
	png.Encode(f, image.NewRGBA(image.Rect(0, 0, 300, 200)))
	f.Close()
	os.WriteFile(filepath.Join(root, "bad.jpg"), []byte("no picture"), 0o644)
	for _, n := range []string{"good.png", "bad.jpg"} {
		info, err := os.Stat(filepath.Join(root, n))
		if err != nil {
			t.Fatal(err)
		}
		c.Put(library.Photo{Hash: "hash-" + n, Path: n, Name: n, Bytes: info.Size()})
	}
	c.Close()

	failed := map[string]bool{}
	for range 2 {
		if _, ok := makeThumbnails(context.Background(), "", nil, failed); !ok {
			t.Error("the library was not looked at")
		}
		if got := ThumbsMade(); got != (Thumbs{Done: 2, Of: 2}) {
			t.Errorf("%+v, want all done", got)
		}
	}
	folder, err := picturesDir("thumbs")
	if err != nil {
		t.Fatal(err)
	}
	if kept := thumb.Kept(folder); len(kept) != 1 || !kept["hash-good.png"] {
		t.Errorf("kept %v; want the good one", kept)
	}
	if len(failed) != 1 || !failed["hash-bad.jpg"] {
		t.Errorf("failed %v; want the bad one", failed)
	}
}

// The library's disk taken out, nothing is said; the same put back is looked
// at again, though nothing in it changed.
func TestThumbnailsComeBackWithTheDisk(t *testing.T) {
	config(t)
	for _, home := range []string{"XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(home, t.TempDir())
	}
	defer func(every time.Duration) { thumbsEvery = every }(thumbsEvery)
	thumbsEvery = 10 * time.Millisecond
	root := filepath.Join(t.TempDir(), "library")
	os.MkdirAll(filepath.Join(root, library.WorkDir), 0o755)
	if _, err := UpdateSettings(func(s *Settings) { s.Library = root }); err != nil {
		t.Fatal(err)
	}
	c, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	c.Put(library.Photo{Hash: "bad", Path: "bad.jpg", Name: "bad.jpg"})
	c.Close()
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { KeepThumbnails(ctx); close(ended) }()
	defer func() { stop(); <-ended }()
	wait := func(want Thumbs) {
		t.Helper()
		for range 500 {
			if ThumbsMade() == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%+v, want %+v", ThumbsMade(), want)
	}
	wait(Thumbs{1, 1})
	if err := os.Rename(root, root+"-out"); err != nil {
		t.Fatal(err)
	}
	wait(Thumbs{})
	if err := os.Rename(root+"-out", root); err != nil {
		t.Fatal(err)
	}
	wait(Thumbs{1, 1})
}

// A phone paired, the screen copies of its profile's photos are made before
// it asks, the newest last, for the cache to keep it longest; another
// profile's are not, and a raw file is not developed sooner for it.
func TestScreenCopiesAreMadeForAPairedPhone(t *testing.T) {
	config(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	if _, err := UpdateSettings(func(s *Settings) { s.Library = root }); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, library.WorkDir), 0o755)
	c, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	put := func(name, profile string, year int, file string) {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, file)
		c.Put(library.Photo{Hash: name, Path: filepath.ToSlash(rel), Name: filepath.Base(file), Bytes: info.Size(),
			Profile: profile, Taken: time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)})
	}
	for _, p := range []struct {
		name, profile string
		year          int
	}{{"old", "anna", 2020}, {"new", "anna", 2025}, {"other", "bruno", 2025}} {
		file := filepath.Join(root, p.name+".png")
		f, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, image.NewRGBA(image.Rect(0, 0, 300, 200)))
		f.Close()
		put(p.name, p.profile, p.year, file)
	}
	var camera bytes.Buffer
	jpeg.Encode(&camera, image.NewRGBA(image.Rect(0, 0, 600, 400)), nil)
	put("raw", "anna", 2024, thumbtest.RAF(t, root, camera.Bytes(), 148, uint32(camera.Len())))
	c.Close()
	if _, err := UpdatePhones(func(p *Phones) error {
		// One that never said its screen, one that did.
		p.Phones = append(p.Phones, Phone{ID: "phone", Profile: "anna"}, Phone{ID: "tablet", Profile: "anna", Short: 1440})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Started already, as by an earlier test: what is asked stays asked.
	developer.Lock()
	developer.asked, developer.library, developer.now, developer.started, developer.wake = nil, nil, nil, true, make(chan struct{}, 1)
	developer.Unlock()
	defer func() {
		developer.Lock()
		developer.asked, developer.library, developer.started, developer.wake = nil, nil, false, nil
		developer.Unlock()
	}()
	paired, err := pairedScreens()
	if want := "map[0:[anna] 1440:[anna]]"; err != nil || fmt.Sprint(paired) != want {
		t.Fatalf("paired %v, %v; want %s", paired, err, want)
	}
	if _, ok := makeThumbnails(context.Background(), "", paired, map[string]bool{}); !ok {
		t.Fatal("the library was not looked at")
	}
	for _, dir := range []madeDir{screenDir(1440), screensDir} {
		folder, err := picturesDir(dir.name)
		if err != nil {
			t.Fatal(err)
		}
		if kept := thumb.Kept(folder); len(kept) != 3 || !kept["old"] || !kept["new"] || !kept["raw"+cameraMark] {
			t.Errorf("screen copies in %s %v; want anna's, the raw file's the camera's", dir.name, kept)
		}
	}
	// Their small copies too, WebP as a phone's are.
	small, _ := picturesDir(phoneThumbsDir.name)
	if kept := thumb.Kept(small); len(kept) != 3 || !kept["old"] || !kept["new"] || !kept["raw"] {
		t.Errorf("a phone's small copies %v; want anna's", kept)
	}
	// Found in the cache, and counted in its budget.
	sized, _ := picturesDir(screenDir(1440).name)
	if !slices.Contains(boundedDirs(), screenDir(1440).name) || !bounded(thumb.Path(sized, "old")) {
		t.Errorf("%s not bounded: %v", screenDir(1440).name, boundedDirs())
	}
	folder, _ := picturesDir(screensDir.name)
	developer.Lock()
	asked := len(developer.asked)
	developer.Unlock()
	if asked != 0 {
		t.Errorf("%d raw files developed sooner", asked)
	}
	old, _ := os.Stat(thumb.Path(folder, "old"))
	newer, _ := os.Stat(thumb.Path(folder, "new"))
	if old == nil || newer == nil || newer.ModTime().Before(old.ModTime()) {
		t.Error("the newest photo's copy was not made last")
	}
	// The phone says its screen while a pass makes copies for none said: it stops.
	if _, err := UpdatePhones(func(p *Phones) error { p.Phones[0].Short = 1080; return nil }); err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(folder)
	if _, ok := makeThumbnails(context.Background(), "", paired, map[string]bool{}); !ok {
		t.Fatal("the library was not looked at")
	}
	if kept := thumb.Kept(folder); len(kept) != 0 {
		t.Errorf("copies made for a size no phone asks: %v", kept)
	}
}
