// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
)

// Place is a folder the library may be kept in, as it is now: nothing is
// made until it is chosen (ChooseLibrary).
type Place struct {
	Dir  string `json:"dir"`
	Free int64  `json:"free"`
	// Library is a library there already, opened as it is.
	Library bool `json:"library"`
	// Apart is a folder of its own, in one that holds other files.
	Apart    bool `json:"apart"`
	Writable bool `json:"writable"`
}

// PlaceFor is where the library would be kept, dir chosen; with "", the
// place proposed, a folder of its own in the system's Pictures.
func PlaceFor(dir string) (Place, error) {
	if dir == "" {
		pictures, err := systemPictures()
		if err != nil {
			return Place{}, err
		}
		dir = filepath.Join(pictures, "Homewend")
	}
	p := Place{Dir: dir}
	// A folder of its own that holds a library already is that library.
	root := libraryAround(p.Dir)
	for root == "" && holdsFiles(p.Dir) {
		p.Dir, p.Apart = filepath.Join(p.Dir, "Homewend"), true
		root = libraryAround(p.Dir)
	}
	if root != "" {
		p.Dir, p.Library, p.Apart = root, true, false
	}
	p.Writable = writable(nearest(p.Dir))
	p.Free, _ = Free(p.Dir) // not known, it is not said
	return p, nil
}

// libraryAround is the library dir is, or is in; "" when none.
func libraryAround(dir string) string {
	for {
		if _, err := os.Stat(catalogPath(dir)); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// holdsFiles is whether dir has anything in it a person would see.
func holdsFiles(dir string) bool {
	entries, _ := os.ReadDir(dir) // not there: nothing in it
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			return true
		}
	}
	return false
}

// nearest is dir, or the nearest folder above it that exists.
func nearest(dir string) string {
	for {
		parent := filepath.Dir(dir)
		if _, err := os.Stat(dir); err == nil || parent == dir {
			return dir
		}
		dir = parent
	}
}
