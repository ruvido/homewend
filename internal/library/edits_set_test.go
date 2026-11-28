// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// An edit made in the window is kept, read back and shown; removed, the
// photo's own turn is drawn again; one this program cannot draw is refused.
func TestEditsSetInTheWindow(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	a := CopyKey{Key: Key{Hash: "a"}}
	if err := c.Put(Photo{Hash: "a", Path: "a", Name: "a.jpg"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Turn(a.Key, "", 1); err != nil {
		t.Fatal(err)
	}
	value := `{"adjust":{"Exposure":12},"tools":2,"crop":{"turns":3,"flip":false,"angle":0,"x":0,"y":0,"w":1,"h":1,"shape":"Free"}}`
	shown, err := c.SetEdits([]CopyKey{a}, []string{value})
	if err != nil || shown[0].Edit != EditDigest(value) || shown[0].Turn != 0 {
		t.Fatalf("set: %+v %v", shown, err)
	}
	if got, err := c.EditOf(a.Key, ""); err != nil || got != value {
		t.Fatalf("read back %s %v", got, err)
	}
	if edits, err := c.Edits([]Key{a.Key}); err != nil || edits[a.Key] != value {
		t.Fatalf("the phone's edits: %v %v", edits, err)
	}
	// Nothing left: none, and the turn the computer gave is drawn again.
	shown, err = c.SetEdits([]CopyKey{a}, []string{`{"adjust":{"Exposure":0},"tools":2}`})
	if err != nil || shown[0] != (Shown{Turn: 1}) {
		t.Fatalf("removed: %+v %v", shown, err)
	}
	if got, _ := c.EditOf(a.Key, ""); got != "null" {
		t.Fatalf("removed, read back %s", got)
	}
	if _, err := c.SetEdits([]CopyKey{a}, []string{`{"adjust":{},"tools":3}`}); err == nil {
		t.Error("an edit of a newer Homewend was given")
	}
	if _, err := c.EditOf(Key{Hash: "nope"}, ""); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an unknown photo: %v", err)
	}
}

// A preset on a selection sets the tools, keeps each crop and the computer's
// turn, says what was there to put back, and leaves a video alone.
func TestAPresetOnASelection(t *testing.T) {
	c, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, name := range []string{"a.jpg", "b.jpg", "v.mp4"} {
		if err := c.Put(Photo{Hash: name, Path: name, Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	a, b, v := CopyKey{Key: Key{Hash: "a.jpg"}}, CopyKey{Key: Key{Hash: "b.jpg"}}, CopyKey{Key: Key{Hash: "v.mp4"}}
	cropped := `{"adjust":{"Exposure":40},"tools":2,"crop":{"turns":0,"flip":true,"angle":0,"x":0,"y":0,"w":1,"h":1,"shape":"Free"}}`
	if _, err := c.SetEdits([]CopyKey{a}, []string{cropped}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Turn(b.Key, "", 1); err != nil {
		t.Fatal(err)
	}
	before, shown, err := c.Adjust([]CopyKey{a, b, v}, map[string]int{"Warmth": 30})
	if err != nil || before[0] != cropped || before[1] != "null" || before[2] != "null" || shown[2] != (Shown{}) {
		t.Fatalf("before %v shown %+v %v", before, shown, err)
	}
	if got, _ := c.EditOf(a.Key, ""); got != `{"adjust":{"Warmth":30},"crop":{"turns":0,"flip":true,"angle":0,"x":0,"y":0,"w":1,"h":1,"shape":"Free"},"tools":2}` {
		t.Errorf("a: %s", got)
	}
	// b had no edit, and was turned: its edit keeps the turn.
	if got, _ := c.EditOf(b.Key, ""); !strings.Contains(got, `"Warmth":30`) || !strings.Contains(got, `"turns":3`) {
		t.Errorf("b: %s", got)
	}
	if got, _ := c.EditOf(v.Key, ""); got != "null" {
		t.Errorf("a video was given %s", got)
	}
	// Undo all: each back as it was.
	if _, err := c.SetEdits([]CopyKey{a, b}, before[:2]); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.EditOf(a.Key, ""); got != cropped {
		t.Errorf("a back to %s", got)
	}
}
