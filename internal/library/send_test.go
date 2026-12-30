// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Lightroom's catalogs are told, its photos go, its previews and the
// catalog's own backups do not count.
func TestLightroomIsRecognised(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"Lightroom/Main.lrcat", "Lightroom/Backups/2026-01-01/Main.lrcat", "Lightroom/Main Previews.lrdata/a.jpg",
		"Cloud.lrlibrary/x/photo.dat", "2019/IMG_1.jpg",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := ReadFolder(t.Context(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Departing(t.Context(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got.Catalogs, func(a, b AppCatalog) int { return len(a.Path) - len(b.Path) })
	if want := []AppCatalog{{Lightroom, "Cloud.lrlibrary"}, {Lightroom, "Lightroom/Main.lrcat"}}; !slices.Equal(got.Catalogs, want) {
		t.Errorf("catalogs: %+v", got.Catalogs)
	}
	if len(got.Files) != 1 || filepath.Base(got.Files[0].Path) != "IMG_1.jpg" || got.Files[0].Folder != "2019" {
		t.Errorf("going: %+v", got.Files)
	}
}
