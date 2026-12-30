// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ruvido/homewend/internal/remote"
)

// A folder sent whole says so to who comes back, for that library alone; one
// that cannot be written, and an app's library, are known all the same.
func TestAFolderSentIsSigned(t *testing.T) {
	config(t)
	home, other := remote.Library{Name: "home", Profile: "ron", Key: "k1"}, remote.Library{Name: "other", Profile: "ron", Key: "k2"}
	plain, app := t.TempDir(), filepath.Join(t.TempDir(), "Old.aplibrary")
	taken := t.TempDir() // the name is a folder's: nothing can be written there
	for _, dir := range []string{app, filepath.Join(taken, signatureName)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for dir, inside := range map[string]bool{plain: true, app: false, taken: false} {
		if _, ok := SentBefore(dir, home); ok {
			t.Errorf("%s: signed before anything went", dir)
		}
		for _, n := range []int{3, 5} {
			if err := SignFolder(dir, home, n, 1, 0); err != nil {
				t.Fatal(err)
			}
		}
		if last, ok := SentBefore(dir, home); !ok || last.Photos != 5 || last.Videos != 1 || last.When.IsZero() {
			t.Errorf("%s: %+v, %v", dir, last, ok)
		}
		if _, ok := SentBefore(dir, other); ok {
			t.Errorf("%s: signed for another library", dir)
		}
		if info, err := os.Stat(filepath.Join(dir, signatureName)); (err == nil && info.Mode().IsRegular()) != inside {
			t.Errorf("%s: written inside: %v", dir, !inside)
		}
	}
}

// Its file held by another program for a moment, as Windows does, a folder is
// signed apart: the later of the two counts, be it of the same second.
func TestTheLastSignatureCounts(t *testing.T) {
	config(t)
	home, dir := remote.Library{Name: "home", Profile: "ron", Key: "k1"}, t.TempDir()
	inside, aside := filepath.Join(dir, signatureName), filepath.Join(dir, "aside")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(SignFolder(dir, home, 3, 0, 0))
	must(os.Rename(inside, aside))
	must(os.MkdirAll(filepath.Join(inside, "held"), 0o755))
	must(SignFolder(dir, home, 5, 0, 0))
	must(os.RemoveAll(inside))
	must(os.Rename(aside, inside))
	if last, ok := SentBefore(dir, home); !ok || last.Photos != 5 {
		t.Errorf("%+v, %v", last, ok)
	}
}
