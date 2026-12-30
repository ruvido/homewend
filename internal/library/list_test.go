// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// One write is told from two, whoever made them.
func TestAWriteIsToldFromTwo(t *testing.T) {
	t.Parallel()
	c, path := marking(t, 2)
	other, err := OpenCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	written := func() Written {
		t.Helper()
		w, err := c.Written()
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	heart := func(c *Catalog) {
		t.Helper()
		if _, err := c.Mark(Favorite, []Key{{hashed(0), "ron"}, {hashed(1), "ron"}}, true); err != nil {
			t.Fatal(err)
		}
	}
	before := written()
	if now := written(); now != before || now.Next(before) {
		t.Errorf("nothing written: %+v after %+v", now, before)
	}
	heart(c)
	if now := written(); !now.Next(before) || before.Next(now) {
		t.Errorf("written once: %+v after %+v", now, before)
	}
	heart(other)
	if now := written(); now.Next(before) {
		t.Errorf("written twice: %+v after %+v", now, before)
	}
}

// A month says of a photo how much of its date is a guess, and its tag moves
// when that changes, so a phone lists it again.
func TestAMonthSaysAGuessedDate(t *testing.T) {
	t.Parallel()
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	put := func(source DateSource) (string, string) {
		t.Helper()
		if err := c.Put(Photo{Hash: "a", Profile: "ron", Path: "ron/2024/05/a.jpg", Name: "a.jpg", Taken: time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC), Source: source}); err != nil {
			t.Fatal(err)
		}
		tag, month, err := c.Month("ron", "2024-05")
		if err != nil {
			t.Fatal(err)
		}
		return tag, string(month)
	}
	camera, month := put(FromEXIF)
	if strings.Contains(month, `"guessed"`) {
		t.Errorf("a camera's date: %s", month)
	}
	name, month := put(FromName)
	if !strings.Contains(month, `"guessed":"time"`) || name == camera {
		t.Errorf("a name's date: %s, tag moved %v", month, name != camera)
	}
}
