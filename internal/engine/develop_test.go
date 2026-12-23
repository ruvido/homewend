// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/raw"
	"github.com/ruvido/homewend/internal/thumb"
	"github.com/ruvido/homewend/internal/thumb/thumbtest"
)

// A RAF's preview is its camera's JPEG, not kept, until its developed
// picture is there; then it is made from that, and kept. Its grid thumbnail
// is the camera's all along.
func TestARAFIsShownDevelopedOnceItIs(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
	config(t)
	t.Setenv("PATH", t.TempDir()) // no helper
	picture := func(w, h int) []byte {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	preview := picture(600, 400)
	src := thumbtest.RAF(t, t.TempDir(), preview, 148, uint32(len(preview)))
	const hash = "abcdef"
	source := func() (string, string, error) { return src, "", nil }
	size := func(file string) (int, int) {
		t.Helper()
		w, h := thumb.Dimensions(file)
		return w, h
	}

	file, kept, err := cached(context.Background(), previewsDir, library.Key{Hash: hash}, drawing{}, source)
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := size(file); kept || w != 600 || filepath.Base(file) != hash+cameraMark+".jpg" {
		t.Errorf("before: %s %d wide, kept %v; want the camera's, not kept", file, w, kept)
	}
	file, kept, _ = cached(context.Background(), thumbsDir, library.Key{Hash: hash}, drawing{}, source)
	if w, _ := size(file); !kept || w != thumb.Size {
		t.Errorf("the grid's thumbnail: %s %d wide, kept %v", file, w, kept)
	}

	// Developed since.
	folder, _ := picturesDir(developedDirs[0])
	master := thumb.Path(folder, hash)
	os.MkdirAll(filepath.Dir(master), 0o755)
	if err := os.WriteFile(master, picture(300, 200), 0o644); err != nil {
		t.Fatal(err)
	}
	forgetCamera(hash)
	file, kept, err = cached(context.Background(), previewsDir, library.Key{Hash: hash}, drawing{}, source)
	if w, _ := size(file); err != nil || !kept || w != 300 || filepath.Base(file) != hash+".jpg" {
		t.Errorf("after: %s %d wide, kept %v, %v; want the developed one, kept", file, w, kept, err)
	}
	previews, _ := picturesDir("previews")
	if _, err := os.Stat(thumb.Path(previews, hash+cameraMark)); err == nil {
		t.Error("the camera's preview is left")
	}
	// Its screen copy is the developed one's; a phone's small copy is not
	// written with it, as asked alone it is the camera's.
	if _, kept, err := cached(context.Background(), screensDir, library.Key{Hash: hash}, drawing{}, source); err != nil || !kept {
		t.Errorf("screen copy kept %v, %v", kept, err)
	}
	small, _ := picturesDir(phoneThumbsDir.name)
	if _, err := os.Stat(thumb.Path(small, hash)); err == nil {
		t.Error("a phone's small copy made from the developed picture")
	}

	// Made from the camera's by an older version, under the developed one's name.
	os.Remove(master)
	forgetUndeveloped(hash, "")
	if _, err := os.Stat(thumb.Path(previews, hash)); err == nil {
		t.Error("an undeveloped RAF's preview is kept as developed")
	}
	thumbs, _ := picturesDir("thumbs")
	if _, err := os.Stat(thumb.Path(thumbs, hash)); err != nil {
		t.Error("its grid thumbnail is gone")
	}
}

// A file moved while its picture waited to be made, as the Trash moves them
// beside the requests, is made from where it is now; one gone is gone.
func TestAPictureOfAFileMovedMeanwhileIsMade(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
	config(t)
	lib := t.TempDir()
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 30, 20)), nil)
	moved := filepath.Join(lib, ".trash", "a.jpg")
	os.MkdirAll(filepath.Dir(moved), 0o755)
	if err := os.WriteFile(moved, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	// Found where it was, then where it went.
	asked := 0
	source := func() (string, string, error) {
		asked++
		if asked == 1 {
			return filepath.Join(lib, "a.jpg"), "", nil
		}
		return moved, "", nil
	}
	if file, kept, err := cached(context.Background(), thumbsDir, library.Key{Hash: "abcdef"}, drawing{}, source); err != nil || !kept || asked != 2 {
		t.Errorf("moved: %s, kept %v, %v, asked %d", file, kept, err, asked)
	}
	gone := func() (string, string, error) { return filepath.Join(lib, "b.jpg"), "", nil }
	if _, _, err := cached(context.Background(), thumbsDir, library.Key{Hash: "abcde0"}, drawing{}, gone); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("gone: %v", err)
	}
}

func TestOnlyARawFileIsDeveloped(t *testing.T) {
	for _, c := range []struct {
		src             string
		size            int
		edited, printed bool
		want            bool
	}{
		{"a.RAF", thumb.PreviewSize, false, false, true},
		{"a.raf", thumb.ScreenSize, false, false, true},
		{"a.RAF", thumb.Size, false, false, false},
		{"a.RAF", thumb.Size, true, false, true},
		{"a.RAF", thumb.Size, false, true, true},
		{"a.JPG", thumb.PreviewSize, true, false, false},
		{"a.CR3", thumb.PreviewSize, false, false, true},
		// A scanned negative only once printed.
		{"a.tif", thumb.PreviewSize, true, false, false},
		{"a.TIFF", thumb.Size, false, true, true},
		{"a.JPG", thumb.Size, false, true, false},
	} {
		if got := developsFrom(c.src, c.size, c.edited, c.printed); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// A RAF asked for goes before the library's, and still counts in its
// progress until it is developed.
func TestAskedGoesFirst(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	// Started already, as by an earlier test: no one develops in this one.
	set := func(asked, lib []rawJob, of int, started bool, wake chan struct{}) {
		developer.Lock()
		developer.asked, developer.library, developer.now, developer.of, developer.started, developer.wake = asked, lib, nil, of, started, wake
		developer.Unlock()
	}
	set(nil, []rawJob{{name: "a", hash: "a", library: true}, {name: "b-positive-0f", hash: "b", library: true}}, 3, true, make(chan struct{}, 1))
	defer set(nil, nil, 0, false, nil)
	if got := developed(rawJob{name: "b-positive-0f", hash: "b", src: "b.RAF"}, true); got != "" {
		t.Fatalf("%q", got)
	}
	developed(rawJob{name: "c", hash: "c", src: "c.RAF"}, true)
	developer.Lock()
	if len(developer.asked) != 2 || developer.asked[0].hash != "b" || !developer.asked[0].library || len(developer.library) != 1 {
		t.Errorf("asked %+v, library %+v", developer.asked, developer.library)
	}
	developer.Unlock()
	if d := DevelopingNow(); d.Done != 1 || d.Of != 3 || len(d.Now) != 2 || d.Now[0] != "b" {
		t.Errorf("%+v", d)
	}
	// Asked ahead, not raised.
	developed(rawJob{name: "a", hash: "a", src: "a.RAF"}, false)
	if d := DevelopingNow(); len(d.Now) != 2 {
		t.Errorf("%+v", d)
	}
	// Asked twice, once in the queue.
	developed(rawJob{name: "c", hash: "c", src: "c.RAF"}, true)
	if d := DevelopingNow(); len(d.Now) != 2 {
		t.Errorf("%+v", d)
	}
}

// The library's RAFs are listed without their paths: each is found by its
// photo when its turn comes, not taken for the library's folder.
func TestALibraryRAFIsFoundByItsPhoto(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	config(t)
	t.Setenv("LocalAppData", t.TempDir())
	root := t.TempDir()
	if _, err := UpdateSettings(func(s *Settings) { s.Library = root }); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, library.WorkDir, "x"), 0o755)
	os.MkdirAll(filepath.Join(root, "ron", "2026"), 0o755)
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 60, 40)), nil)
	src := thumbtest.RAF(t, filepath.Join(root, "ron", "2026"), b.Bytes(), 148, uint32(b.Len()))
	info, _ := os.Stat(src)
	c, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(root, src)
	c.Put(library.Photo{Hash: "rafhash", Profile: "ron", Path: filepath.ToSlash(rel), Name: filepath.Base(src), Bytes: info.Size()})
	photos, err := c.Page(library.Filter{})
	c.Close()
	if err != nil || len(photos) != 1 {
		t.Fatal(photos, err)
	}
	k := rawJob{name: "rafhash", key: photos[0].Key(), library: true}
	file, _, err := pictureOf(k.key, os.Stat)
	if err != nil || file != src {
		t.Errorf("found %q, %v; want %q", file, err, src)
	}
}

// A RAF printed from a negative has every picture, its grid thumbnail too,
// made from its print and named after it; shown as it came again, the
// camera's.
func TestANegativesPicturesAreItsPrint(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	config(t)
	t.Setenv("LocalAppData", t.TempDir())
	t.Setenv("PATH", t.TempDir()) // no helper
	root := t.TempDir()
	if _, err := UpdateSettings(func(s *Settings) { s.Library = root }); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, library.WorkDir, "x"), 0o755)
	os.MkdirAll(filepath.Join(root, "ron", "2026"), 0o755)
	picture := func(w, h int) []byte {
		var b bytes.Buffer
		jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil)
		return b.Bytes()
	}
	camera := picture(600, 400)
	src := thumbtest.RAF(t, filepath.Join(root, "ron", "2026"), camera, 148, uint32(len(camera)))
	info, _ := os.Stat(src)
	c, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(root, src)
	k := library.Key{Hash: "aaaa", Profile: "ron"}
	c.Put(library.Photo{Hash: k.Hash, Profile: k.Profile, Path: filepath.ToSlash(rel), Name: filepath.Base(src), Bytes: info.Size()})
	c.Close()
	const bounds = "1.2744 1.2720 1.6659 2.0183 2.1397 2.5716"
	positive := library.PositiveName(bounds)
	// Its print, at 2560 and whole, as convert and an edit leave them.
	for _, dir := range developedDirs {
		folder, _ := picturesDir(dir)
		print := thumb.Path(folder, printed(k.Hash, positive))
		os.MkdirAll(filepath.Dir(print), 0o755)
		if err := os.WriteFile(print, picture(300, 300), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := printing(func(c *library.Catalog) error { return c.Print(k, bounds, [4]float64{0.25, 0, 0.75, 1}) }); err != nil {
		t.Fatal(err)
	}
	s, _ := LoadSettings()
	list, err := Photos(s, "", "", false, "", 0)
	if err != nil || len(list.Photos) != 1 || list.Photos[0].Positive != positive || list.Photos[0].Edit == "" || list.Photos[0].Film || !list.Photos[0].Raw {
		t.Fatalf("listed %+v %v", list, err)
	}
	// A raw file developed here only where the helper is.
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "homewend-raw"), []byte("#!/bin/sh\nexit 2\n"), 0o755)
	t.Setenv("PATH", bin)
	if list, err := Photos(s, "", "", false, "", 0); err != nil || runtime.GOOS != "windows" && !list.Photos[0].Film {
		t.Errorf("with the helper: %+v %v", list, err)
	}
	t.Setenv("PATH", t.TempDir())
	// Cropped to the film's frame: half as wide as high.
	cropped := list.Photos[0].Edit
	for _, ask := range []func(context.Context, library.Key, string, string) (string, bool, error){Thumbnail, Preview} {
		file, kept, err := ask(context.Background(), k, cropped, positive)
		if w, h := thumb.Dimensions(file); err != nil || !kept || 2*w != h || filepath.Base(file) != thumb.Edited(printed(k.Hash, positive), cropped)+".jpg" {
			t.Errorf("printed: %s %dx%d kept %v %v", file, w, h, kept, err)
		}
	}
	// Asked as it was before, it is not kept: the window's list is old.
	if _, kept, _ := Thumbnail(context.Background(), k, cropped, "0123"); kept {
		t.Error("another print kept")
	}
	if err := Convert([]library.Key{k}, false); err != nil {
		t.Fatal(err)
	}
	// Its print's pictures, of no copy any more, are gone from every folder.
	for _, dir := range cacheDirs() {
		folder, _ := picturesDir(dir)
		if left, _ := filepath.Glob(thumb.Path(folder, k.Hash+positiveMark+"*")); len(left) > 0 {
			t.Errorf("left %v", left)
		}
	}
	file, kept, err := Thumbnail(context.Background(), k, "", "")
	if w, h := thumb.Dimensions(file); err != nil || !kept || w == h || filepath.Base(file) != k.Hash+".jpg" {
		t.Errorf("as it came: %s %dx%d kept %v %v", file, w, h, kept, err)
	}
}

// Negatives to print are said as developing, and counted, until they are.
func TestConvertingIsDeveloping(t *testing.T) {
	config(t)
	developer.Lock()
	developer.started, developer.wake = true, make(chan struct{}, 1) // no one prints in this one
	developer.of = 3                                                 // all developed
	developer.Unlock()
	defer func() {
		developer.Lock()
		developer.started, developer.wake, developer.converts, developer.of = false, nil, nil, 0
		developer.Unlock()
	}()
	keys := []library.Key{{Hash: "n1"}, {Hash: "n2"}}
	if err := Convert(keys, true); err != nil {
		t.Fatal(err)
	}
	if d := DevelopingNow(); len(d.Now) != 2 || d.Now[0] != "n1" || d.Done != 0 || d.Of != 2 {
		t.Errorf("asked: %+v", d)
	}
	developer.Lock()
	developer.converting, developer.converts = slices.Clone(keys), nil
	developer.Unlock()
	developer.converted(keys[0])
	if d := DevelopingNow(); len(d.Now) != 1 || d.Now[0] != "n2" || d.Done != 1 || d.Of != 2 {
		t.Errorf("one printed: %+v", d)
	}
	// No library to find it in: done with, not printed.
	convert(keys[1:])
	if d := DevelopingNow(); len(d.Now) != 0 || d.Done != 0 || d.Of != 0 {
		t.Errorf("all printed: %+v", d)
	}
}

// A job that failed is not asked again, however it is asked: the library's
// has no file, the window's has one.
func TestAFailedRAFIsNotTriedAgain(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	config(t)
	t.Setenv("LocalAppData", t.TempDir())
	developer.Lock()
	developer.started, developer.wake, developer.failed = true, make(chan struct{}, 1), map[jobID]bool{}
	developer.Unlock()
	defer func() {
		developer.Lock()
		developer.started, developer.wake, developer.failed, developer.asked = false, nil, nil, nil
		developer.Unlock()
	}()
	// No library to find its file in.
	develop(context.Background(), rawJob{name: "h", key: library.Key{Hash: "h", Profile: "ron"}, library: true}, false)
	developed(rawJob{name: "h", src: "h.RAF"}, true)
	developer.Lock()
	defer developer.Unlock()
	if len(developer.asked) != 0 {
		t.Errorf("asked again: %+v", developer.asked)
	}
}

// A negative shown as it came again while it waits, or is read, to be
// printed is not printed after.
func TestShownAsItCameIsNotPrintedAfter(t *testing.T) {
	config(t)
	developer.Lock()
	developer.started, developer.wake = true, make(chan struct{}, 1) // no one prints in this one
	developer.Unlock()
	defer func() {
		developer.Lock()
		developer.started, developer.wake, developer.converts, developer.converting = false, nil, nil, nil
		developer.convertOf, developer.convertDone = 0, 0
		developer.Unlock()
	}()
	keys := []library.Key{{Hash: "n1"}, {Hash: "n2"}, {Hash: "n3"}}
	Convert(keys[:1], true)
	Convert(keys[1:], true)
	// The first group being read.
	developer.Lock()
	developer.converting, developer.converts = slices.Clone(developer.converts[0]), developer.converts[1:]
	developer.Unlock()
	Convert([]library.Key{keys[0], keys[2]}, false) // no library: only the queue
	if d := DevelopingNow(); len(d.Now) != 1 || d.Now[0] != "n2" || d.Done != 0 || d.Of != 1 {
		t.Errorf("%+v", d)
	}
	developer.converted(keys[0]) // read meanwhile, not printed
	if d := DevelopingNow(); d.Done != 0 || d.Of != 1 {
		t.Errorf("%+v", d)
	}
}

// Copies of one photo are read once: one negative, not two, in the film's base.
func TestCopiesAreReadOnce(t *testing.T) {
	a, b, c := library.Key{Hash: "a", Profile: "ron"}, library.Key{Hash: "b", Profile: "ron"}, library.Key{Hash: "a", Profile: "ada"}
	got := byHash([]library.Key{a, b, c})
	if len(got) != 2 || !slices.Equal(got[0], []library.Key{a, c}) || !slices.Equal(got[1], []library.Key{b}) {
		t.Errorf("%v", got)
	}
}

// A negative whose print is still to be made has the camera's thumbnail
// meanwhile, and is not taken for one that cannot have its own.
func TestAThumbnailStillDevelopedIsNoFailure(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	config(t)
	t.Setenv("LocalAppData", t.TempDir())
	t.Setenv("PATH", t.TempDir()) // no helper
	developer.Lock()
	developer.started, developer.wake = true, make(chan struct{}, 1) // no one develops in this one
	developer.Unlock()
	defer func() {
		developer.Lock()
		developer.started, developer.wake, developer.asked = false, nil, nil
		developer.Unlock()
	}()
	root := t.TempDir()
	if _, err := UpdateSettings(func(s *Settings) { s.Library = root }); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, library.WorkDir, "x"), 0o755)
	os.MkdirAll(filepath.Join(root, "ron", "2026"), 0o755)
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 600, 400)), nil)
	src := thumbtest.RAF(t, filepath.Join(root, "ron", "2026"), b.Bytes(), 148, uint32(b.Len()))
	info, _ := os.Stat(src)
	c, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(root, src)
	k := library.Key{Hash: "aaaa", Profile: "ron"}
	c.Put(library.Photo{Hash: k.Hash, Profile: k.Profile, Path: filepath.ToSlash(rel), Name: filepath.Base(src), Bytes: info.Size()})
	c.Close()
	if err := printing(func(c *library.Catalog) error {
		return c.Print(k, "1.2744 1.2720 1.6659 2.0183 2.1397 2.5716", [4]float64{0, 0, 1, 1})
	}); err != nil {
		t.Fatal(err)
	}
	changes, _ := LibraryChanges()
	failed := map[string]bool{}
	if _, ok := makeThumbnails(context.Background(), changes, nil, failed); !ok || len(failed) != 0 {
		t.Errorf("ok %v, failed %v", ok, failed)
	}
}

// A RAF changed since it came in is developed under the name the window
// asks for it by, once: found there, it is not developed again.
func TestAChangedRAFIsDevelopedUnderOneName(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	config(t)
	t.Setenv("LocalAppData", t.TempDir())
	t.Setenv("PATH", t.TempDir()) // no helper: developing again would fail
	developer.Lock()
	developer.failed = map[jobID]bool{}
	developer.Unlock()
	defer func() {
		developer.Lock()
		developer.failed, developer.recent = nil, nil
		developer.Unlock()
	}()
	root := t.TempDir()
	if _, err := UpdateSettings(func(s *Settings) { s.Library = root }); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, library.WorkDir, "x"), 0o755)
	os.MkdirAll(filepath.Join(root, "ron", "2026"), 0o755)
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 60, 40)), nil)
	src := thumbtest.RAF(t, filepath.Join(root, "ron", "2026"), b.Bytes(), 148, uint32(b.Len()))
	info, _ := os.Stat(src)
	c, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(root, src)
	k := library.Key{Hash: "rafhash", Profile: "ron"}
	c.Put(library.Photo{Hash: k.Hash, Profile: k.Profile, Path: filepath.ToSlash(rel), Name: filepath.Base(src), Bytes: info.Size() + 1})
	c.Close()
	// As the window had it developed.
	folder, _ := picturesDir(developedDirs[0])
	at := thumb.Path(folder, shownName(k.Hash, versionOf(k.Hash, info), ""))
	os.MkdirAll(filepath.Dir(at), 0o755)
	os.WriteFile(at, b.Bytes(), 0o644)
	develop(context.Background(), rawJob{name: k.Hash, hash: k.Hash, key: k, library: true}, false)
	developer.Lock()
	defer developer.Unlock()
	if len(developer.failed) != 0 || !slices.Equal(developer.recent, []string{k.Hash}) {
		t.Errorf("failed %v, developed %v", developer.failed, developer.recent)
	}
}

// A disk full stops the library's development, for the next look at the
// library, and fails no file.
func TestADiskFullStopsDeveloping(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	defer func(f func(context.Context, string, string, int, *raw.Bounds, bool) error) { developFile = f }(developFile)
	developFile = func(context.Context, string, string, int, *raw.Bounds, bool) error {
		return &os.PathError{Op: "write", Path: "x.tmp", Err: syscall.ENOSPC}
	}
	developer.Lock()
	developer.failed, developer.library = map[jobID]bool{}, []rawJob{{name: "b", hash: "b", library: true}}
	developer.Unlock()
	defer func() {
		developer.Lock()
		developer.failed, developer.library = nil, nil
		developer.Unlock()
	}()
	develop(context.Background(), rawJob{name: "a", hash: "a", src: "a.RAF", library: true}, false)
	developer.Lock()
	defer developer.Unlock()
	if len(developer.failed) != 0 || len(developer.library) != 0 {
		t.Errorf("failed %v, left %v", developer.failed, developer.library)
	}
}

// A RAF the window asks for stops the one developed in the background, which
// is developed again after it.
func TestAskedStopsTheBackground(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	ctx, stop := context.WithCancel(context.Background())
	background := rawJob{name: "a", hash: "a", library: true}
	developer.Lock()
	developer.started, developer.wake, developer.failed = true, make(chan struct{}, 1), map[jobID]bool{}
	developer.now, developer.stop = &background, stop
	developer.Unlock()
	defer func() {
		developer.Lock()
		developer.started, developer.wake, developer.failed, developer.asked, developer.library = false, nil, nil, nil, nil
		developer.now, developer.stop = nil, nil
		developer.Unlock()
	}()
	developed(rawJob{name: "b", hash: "b", src: "b.RAF"}, true)
	if ctx.Err() == nil {
		t.Fatal("the background's goes on")
	}
	defer func(f func(context.Context, string, string, int, *raw.Bounds, bool) error) { developFile = f }(developFile)
	developFile = func(ctx context.Context, _, _ string, _ int, _ *raw.Bounds, _ bool) error { return ctx.Err() }
	develop(ctx, background, true)
	developer.Lock()
	defer developer.Unlock()
	if len(developer.failed) != 0 || len(developer.library) != 1 || developer.library[0].name != "a" || developer.asked[0].name != "b" {
		t.Errorf("failed %v, library %v, asked %v", developer.failed, developer.library, developer.asked)
	}
}

// What an older version developed, its screen copies made as JPEG, and the
// pictures left half written in any folder before it are deleted once the
// app starts.
func TestAnOlderVersionsDevelopedAreDeleted(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	var kept, unfinished []string
	for _, dir := range append([]string{"developed", "developed-full", "screens", "screens-1080"}, append(developedDirs, screensDir.name, screenDir(1080).name, thumbsDir.name)...) {
		folder, _ := picturesDir(dir)
		file := thumb.Path(folder, "abcd")
		os.MkdirAll(filepath.Dir(file), 0o755)
		os.WriteFile(file, nil, 0o644)
		os.WriteFile(file+".tmp", nil, 0o644)
		os.Chtimes(file+".tmp", started.Add(-time.Minute), started.Add(-time.Minute))
		kept, unfinished = append(kept, file), append(unfinished, file+".tmp")
	}
	// One being written since the start, by a request served meanwhile, stays.
	folder, _ := picturesDir(thumbsDir.name)
	writing := thumb.Path(folder, "abce") + ".tmp"
	os.WriteFile(writing, nil, 0o644)
	forgetOld()
	if _, err := os.Stat(writing); err != nil {
		t.Error("a picture being made was deleted")
	}
	for i, file := range kept {
		if _, err := os.Stat(file); (err == nil) != (i >= 4) {
			t.Errorf("%s: %v", file, err)
		}
	}
	for _, file := range unfinished {
		if _, err := os.Stat(file); err == nil {
			t.Errorf("%s left", file)
		}
	}
}
