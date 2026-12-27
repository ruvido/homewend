// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func placeOf(t *testing.T, dir string) Place {
	t.Helper()
	p, err := PlaceFor(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Looking at a place makes nothing: the folder is made once it is chosen.
func TestThePlaceProposedIsInPictures(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows says its Pictures folder itself, whatever the environment")
	}
	config(t)
	home, _ := os.UserHomeDir()
	p := placeOf(t, "")
	if want := filepath.Join(home, "Pictures", "Homewend"); p.Dir != want || !p.Writable || p.Library || p.Apart || p.Free <= 0 {
		t.Errorf("%+v, want %s, writable", p, want)
	}
	if left, _ := os.ReadDir(home); len(left) > 0 {
		t.Errorf("made by a look: %v", left)
	}
}

// A Linux desktop names its folders in the person's language.
func TestThePlaceProposedIsInTheSystemsPictures(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("user-dirs.dirs is Linux's")
	}
	config(t)
	home, _ := os.UserHomeDir()
	dirs := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "user-dirs.dirs")
	for line, want := range map[string]string{
		`XDG_PICTURES_DIR="$HOME/Immagini"`:       filepath.Join(home, "Immagini", "Homewend"),
		`XDG_PICTURES_DIR="/no-such-disk/Photos"`: filepath.Join("/no-such-disk/Photos", "Homewend"),
		`XDG_MUSIC_DIR="$HOME/Musica"`:            filepath.Join(home, "Pictures", "Homewend"),
	} {
		if err := os.WriteFile(dirs, []byte("# written by xdg-user-dirs-update\n"+line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if p := placeOf(t, ""); p.Dir != want {
			t.Errorf("%s: %s, want %s", line, p.Dir, want)
		}
	}
}

// Photos never go among other files: a folder with some gets one of its own.
func TestAPlaceWithOtherFilesGetsAFolderOfItsOwn(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".DS_Store"), nil, 0o600)
	if p := placeOf(t, dir); p.Dir != dir || p.Apart {
		t.Errorf("empty but for a hidden file: %+v", p)
	}
	os.WriteFile(filepath.Join(dir, "taxes.pdf"), nil, 0o600)
	own := filepath.Join(dir, "Homewend")
	if p := placeOf(t, dir); p.Dir != own || !p.Apart {
		t.Errorf("%+v, want %s", p, own)
	}
	os.Mkdir(own, 0o700)
	os.WriteFile(filepath.Join(own, "notes.txt"), nil, 0o600)
	if p := placeOf(t, dir); p.Dir != filepath.Join(own, "Homewend") || !p.Apart {
		t.Errorf("%+v, want one more folder", p)
	}
}

// A library found there is the one used, from any folder of it.
func TestAPlaceWithALibraryIsThatLibrary(t *testing.T) {
	root, _, _, _, _ := twoPhones(t)
	for _, dir := range []string{root, filepath.Join(root, "ron")} {
		if p := placeOf(t, dir); p.Dir != root || !p.Library || p.Apart {
			t.Errorf("%s: %+v", dir, p)
		}
	}
}

// Chosen from any page, the folder kept is the place it was shown as.
func TestTheFolderChosenIsThePlaceForIt(t *testing.T) {
	root, _, _, _, _ := twoPhones(t)
	busy := t.TempDir()
	os.WriteFile(filepath.Join(busy, "taxes.pdf"), nil, 0o600)
	for dir, want := range map[string]string{
		busy:                       filepath.Join(busy, "Homewend"),
		filepath.Join(root, "ron"): root,
	} {
		got, err := ChooseLibrary(dir)
		if err != nil || got != want {
			t.Errorf("%s: %s, %v, want %s", dir, got, err, want)
		}
		if kept, _ := DefaultLibrary(); kept != want {
			t.Errorf("%s: kept %s, want %s", dir, kept, want)
		}
		if _, err := os.Stat(want); err != nil {
			t.Error(err)
		}
	}
}

func TestAPlaceNobodyCanWriteIsNotChosen(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("no folder is closed by its mode here")
	}
	config(t)
	dir := t.TempDir()
	os.Chmod(dir, 0o500)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	for _, d := range []string{dir, filepath.Join(dir, "Homewend")} {
		if p := placeOf(t, d); p.Writable {
			t.Errorf("%+v", p)
		}
		if _, err := ChooseLibrary(d); !errors.Is(err, ErrNotWritable) {
			t.Errorf("%s chosen: %v", d, err)
		}
	}
	if kept, _ := DefaultLibrary(); kept != "" {
		t.Errorf("kept %s", kept)
	}
	file := filepath.Join(t.TempDir(), "a file")
	os.WriteFile(file, nil, 0o700)
	if p := placeOf(t, file); p.Writable {
		t.Errorf("a file: %+v", p)
	}
}
