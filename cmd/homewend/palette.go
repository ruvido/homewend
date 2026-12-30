// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"image/color"
	"os"

	"charm.land/lipgloss/v2"
	"golang.org/x/term"

	"github.com/ruvido/homewend/internal/library"
)

// Every colour the CLI uses, and the only place one is written down: Tokyo
// Night, its night variant (tokyonight.nvim, lua/tokyonight/colors). Weight
// makes the hierarchy and colour marks state, on a sign or a label, never on
// running text.
var (
	titleColour = lipgloss.Color("#737AA2") // dark5: the command as typed, bold, darker than the text
	mutedColour = lipgloss.Color("#A9B1D6") // fg_dark: details beside what is said
	faintColour = lipgloss.Color("#565F89") // comment: chrome, and what is over
	lineColour  = lipgloss.Color("#292E42") // bg_highlight: what is left of a bar

	okColour     = lipgloss.Color("#9ECE6A") // green: done
	errColour    = lipgloss.Color("#F7768E") // red: failed
	warnColour   = lipgloss.Color("#E0AF68") // yellow: waiting, and warnings
	accentColour = lipgloss.Color("#7AA2F7") // blue: work going on, and your move

	// What a thing is, never how it goes: the desktop's, web/tokens.json.
	photosColour = lipgloss.Color("#3987E5") // storage-photos
	rawColour    = lipgloss.Color("#D95926") // storage-raw
	videosColour = lipgloss.Color("#199E70") // storage-videos
	otherColour  = lipgloss.Color("#565F89") // storage-other
	fillColour   = lipgloss.Color("#C0CAF5") // fg: what this import takes of the disk
	freeColour   = lipgloss.Color("#3B4261") // field: what stays free
	appColour    = lipgloss.Color("#F3D768") // app-aperture, and an app with none of its own
	appColours   = map[string]color.Color{
		library.GoogleTakeout: lipgloss.Color("#F26D6D"), // app-takeout-text
		library.Lightroom:     lipgloss.Color("#7DCFFF"), // app-lightroom
	}
)

// paint colours s when out is a terminal, and leaves it plain anywhere else.
func paint(out *os.File, c color.Color, s string) string {
	if !coloured(out) {
		return s
	}
	return lipgloss.NewStyle().Foreground(c).Render(s)
}

// coloured is whether out is a terminal that wants colour: not when NO_COLOR
// is set (no-color.org), nor when the output is a file or a pipe.
func coloured(out *os.File) bool {
	return os.Getenv("NO_COLOR") == "" && term.IsTerminal(int(out.Fd()))
}
