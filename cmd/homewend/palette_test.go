// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"encoding/json"
	"image/color"
	"os"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/ruvido/homewend/internal/library"
)

// What a thing is has one colour, in the terminal and on the desktop.
func TestTheColoursAreTheDesktops(t *testing.T) {
	data, err := os.ReadFile("../../web/tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	var tokens struct {
		Color struct {
			Tokens []struct {
				Name  string
				Value json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(data, &tokens); err != nil {
		t.Fatal(err)
	}
	dark := map[string]color.Color{}
	for _, tok := range tokens.Color.Tokens {
		var v struct{ Dark string }
		if json.Unmarshal(tok.Value, &v) == nil {
			dark[tok.Name] = lipgloss.Color(v.Dark)
		}
	}
	for name, c := range map[string]color.Color{
		"storage-photos": photosColour, "storage-raw": rawColour, "storage-videos": videosColour, "storage-other": otherColour,
		"fg": fillColour, "field": freeColour,
		"app-aperture": appColour, "app-takeout-text": appColours[library.GoogleTakeout], "app-lightroom": appColours[library.Lightroom],
	} {
		if dark[name] != c {
			t.Errorf("%s: %v here, %v on the desktop", name, c, dark[name])
		}
	}
}
