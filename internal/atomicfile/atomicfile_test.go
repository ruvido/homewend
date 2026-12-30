// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package atomicfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// The file is replaced with the bytes and mode given, and nothing is left beside it.
func TestWriteReplacesWhole(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	os.WriteFile(path, []byte("old and longer"), 0o644)
	for _, sync := range []bool{false, true} {
		if err := Write(path, []byte("new"), 0o600, sync); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Errorf("read %q, want new", got)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("%d files in the folder, want 1", len(files))
	}
}

// A write that cannot land leaves no temporary file.
func TestWriteFailedLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "taken")
	os.Mkdir(target, 0o755)
	os.WriteFile(filepath.Join(target, "inside"), nil, 0o644)
	if Write(target, []byte("x"), 0o644, false) == nil {
		t.Fatal("a folder replaced by a file")
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("%d files in the folder, want 1", len(files))
	}
}

// What a crash left half written before this run goes when its file is
// written again; one being written now, and another file's, stay.
func TestTidyRemovesWhatACrashLeft(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "phones.json")
	old, now, other := path+".123.tmp", path+".456.tmp", filepath.Join(dir, "settings.json.789.tmp")
	before := started.Add(-time.Hour)
	for _, f := range []string{old, now, other} {
		os.WriteFile(f, nil, 0o600)
		if f != now {
			os.Chtimes(f, before, before)
		}
	}
	Tidy(path)
	if _, err := os.Stat(old); err == nil {
		t.Error("the crash's file stayed")
	}
	if _, err := os.Stat(now); err != nil {
		t.Error("a file being written went")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("another file's went with it")
	}
	Tidy(filepath.Join(dir, "settings.json"))
	if _, err := os.Stat(other); err == nil {
		t.Error("the other file's stayed at its own write")
	}
}

// A file written again says changed, even at the same size and time.
func TestSameSeesAWriteOfTheSameSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	Write(path, []byte("dark"), 0o644, false)
	was, _ := os.Stat(path)
	if now, _ := os.Stat(path); !Same(was, now) {
		t.Fatal("a file not written says changed")
	}
	Write(path, []byte("lite"), 0o644, false)
	os.Chtimes(path, was.ModTime(), was.ModTime())
	if now, _ := os.Stat(path); Same(was, now) {
		t.Error("a file written again at its size and time says the same")
	}
}

// The first time it is asked, too: nothing looked at the file in between.
func TestSameSeesAWriteAtTheFirstLook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	Write(path, []byte("dark"), 0o644, false)
	was, _ := Stat(path)
	Write(path, []byte("lite"), 0o644, false)
	os.Chtimes(path, was.ModTime(), was.ModTime())
	if now, _ := Stat(path); Same(was, now) {
		t.Error("a file written again at its size and time says the same")
	}
}
