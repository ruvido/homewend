// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/thumb"
)

// Past the budget, the pictures looked at longest ago go first, across the
// bounded folders; thumbnails and RAFs developed at 2560 stay, and one
// looked at again is kept as just used.
func TestTheCacheKeepsThePicturesUsedLately(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
	t.Setenv("HOME", t.TempDir())
	defer func(b int64) { cacheBudget = b }(cacheBudget)
	cacheBudget = 1000
	start := time.Now().Add(-100 * time.Hour)
	write := func(dir, name string, age int) string {
		t.Helper()
		folder, _ := picturesDir(dir)
		file := thumb.Path(folder, name)
		os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, make([]byte, 300), 0o644); err != nil {
			t.Fatal(err)
		}
		at := start.Add(time.Duration(age) * time.Hour)
		os.Chtimes(file, at, at)
		madeInCache(file)
		return file
	}
	thumbnail := write(thumbsDir.name, "aa00", 0)
	developed := write(developedDir(false), "aa01", 0)
	again := write(developedDir(true), "aa03", 1)
	oldest := write(previewsDir.name, "aa02", 2)
	middle := write(screensDir.name, "aa04", 3)
	if !inCache(again) {
		t.Fatal("not found")
	}
	newest := write(previewsDir.name, "aa05", 4) // 4 × 300 > 1000
	// A screen copy of a size, counted with the rest.
	sized := write(screenDir(1440).name, "aa06", 5)

	for file, want := range map[string]bool{thumbnail: true, developed: true, oldest: false, middle: false, again: true, newest: true, sized: true} {
		if _, err := os.Stat(file); (err == nil) != want {
			t.Errorf("%s kept %v, want %v", filepath.Base(filepath.Dir(filepath.Dir(file))), err == nil, want)
		}
	}
}
