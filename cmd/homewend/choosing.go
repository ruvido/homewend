// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"cmp"
	"fmt"
	"image/color"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dustin/go-humanize"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/remote"
)

// choosing is a folder about to be sent, as the window's look has it: each
// of its folders ticked or not, its photos one by one when opened, where the
// undated take their dates from, and what is sent of it all.
type choosing struct {
	out       look
	title, to string
	look      engine.SendLook
	// on are the files that go, and back the deleted ones asked in again, by
	// their place in look.Files.
	on, back []bool
	dating   map[string]string

	open     int // the folder whose photos are shown, -1 the folders
	at, file int // under the cursor: a folder, or a catalog after them all; a photo of the one open
	page     int // rows shown at the last draw

	plan engine.SendPlan
	days []time.Time
}

// chosenToSend is what the person answered.
type chosenToSend struct {
	asked library.Asked
	yes   bool
}

func newChoosing(out look, title, to string, l engine.SendLook) *choosing {
	c := &choosing{out: out, title: title, to: to, look: l, on: l.Chosen(l.Asked), back: make([]bool, len(l.Files)), dating: map[string]string{}, open: -1, page: 1}
	c.count()
	return c
}

// group is the folder under the cursor; with no files, on a catalog.
func (c *choosing) group() engine.LookGroup {
	if c.at < len(c.look.Groups) {
		return c.look.Groups[c.at]
	}
	return engine.LookGroup{}
}

// dates is what the undated under the cursor take their dates from.
func (c *choosing) dates() *library.GroupDating {
	if c.at >= len(c.look.Groups) {
		return nil
	}
	return c.look.Dating(c.at, library.Asked{Dating: c.dating})
}

// short is whether what goes has no room on the library's disk.
func (c *choosing) short() bool { return c.look.Disk.Total > 0 && c.plan.Bytes > c.look.Disk.Free }

// asked is the choice as the engine takes it.
func (c *choosing) asked() library.Asked {
	choice := &library.Choice{}
	a := library.Asked{Choice: choice, Dating: c.dating}
	for _, g := range c.look.Groups {
		n := 0
		for _, i := range g.Files {
			if c.on[i] {
				n++
			}
		}
		switch {
		case n == len(g.Files):
			if !g.Kind.In() {
				choice.In = append(choice.In, g.Folder)
			}
			continue
		case g.Kind.In():
			choice.Out = append(choice.Out, g.Folder)
		}
		for _, i := range g.Files {
			if c.on[i] {
				choice.Pick = append(choice.Pick, c.look.Files[i].Path)
			}
		}
	}
	for i, b := range c.back {
		if b && c.on[i] {
			a.BringBack = append(a.BringBack, c.look.Files[i].Path)
		}
	}
	return a
}

// count is the plan again, after a change.
func (c *choosing) count() {
	a := c.asked()
	c.plan, c.days = c.look.Plan(a), c.look.Days(a)
}

// goes is whether the file goes: one deleted, only when asked back.
func (c *choosing) goes(i int) bool {
	return c.on[i] && (c.look.Files[i].Held != engine.HeldDeleted || c.back[i])
}

// ticked is how many of files go, of those that a tick is about: the deleted
// stay out by themselves, and are asked back apart.
func (c *choosing) ticked(files []int) (n, of int) {
	for _, i := range files {
		if c.look.Files[i].Held == engine.HeldDeleted && !c.back[i] {
			continue
		}
		of++
		if c.on[i] {
			n++
		}
	}
	return n, of
}

func (c *choosing) tick(files []int, on bool) {
	for _, i := range files {
		c.on[i] = on
	}
	c.count()
}

func (c *choosing) all() []int {
	out := make([]int, len(c.look.Files))
	for i := range out {
		out[i] = i
	}
	return out
}

// key does what k asks; done, with the answer, when the choice is made.
func (c *choosing) key(k string) (answer chosenToSend, done bool) {
	group := c.group()
	at, last := &c.at, len(c.look.Groups)+len(c.look.Catalogs)-1
	if c.open >= 0 {
		at, last = &c.file, len(group.Files)-1
	}
	switch k {
	case "up", "k":
		*at = max(0, *at-1)
	case "down", "j":
		*at = min(last, *at+1)
	case "pgup":
		*at = max(0, *at-c.page)
	case "pgdown":
		*at = min(last, *at+c.page)
	case "home":
		*at = 0
	case "end":
		*at = last
	case "space", " ":
		if c.open >= 0 {
			i := group.Files[c.file]
			if c.look.Files[i].Held == engine.HeldDeleted {
				c.back[i] = !c.goes(i)
				c.on[i] = c.on[i] || c.back[i]
				c.count()
				break
			}
			c.tick([]int{i}, !c.on[i])
			break
		}
		if len(group.Files) == 0 {
			break // a catalog
		}
		n, of := c.ticked(group.Files)
		c.tick(group.Files, n < of || of == 0 && !c.on[group.Files[0]])
	case "a":
		files := group.Files
		if c.open < 0 {
			files = c.all()
		}
		n, of := c.ticked(files)
		c.tick(files, n < of)
	case "b":
		// All of them back, or none.
		var gone []int
		back := false
		for _, i := range group.Files {
			if c.look.Files[i].Held == engine.HeldDeleted {
				gone = append(gone, i)
				back = back || !c.goes(i)
			}
		}
		for _, i := range gone {
			c.back[i] = back
			c.on[i] = c.on[i] || back
		}
		c.count()
	case "d":
		if d := c.dates(); d != nil {
			from := []string{}
			for _, o := range d.Options {
				from = append(from, o.From)
			}
			from = append(from, library.DateFromNone)
			c.dating[group.Folder] = from[(slices.Index(from, d.From)+1)%len(from)]
			c.count()
		}
	case "right", "l":
		if c.open < 0 && len(group.Files) > 0 {
			c.open, c.file = c.at, 0
		}
	case "left", "h", "esc":
		c.open = -1
	case "enter":
		if c.open >= 0 {
			c.open = -1
			break
		}
		if n := slices.Max(c.plan.In); n == 0 || c.short() {
			break // the screen says why
		}
		return chosenToSend{asked: c.asked(), yes: true}, true
	case "q":
		if c.open >= 0 {
			c.open = -1
			break
		}
		return chosenToSend{}, true
	}
	return chosenToSend{}, false
}

// sideFrom is the narrowest window with what is sent beside the folders;
// under it, it is in lines.
const sideFrom, sideWidth = 96, 34

func (c *choosing) lines(width, height int) []string {
	if width <= 0 {
		width, height = 80, 24
	}
	l := c.out
	title, lead := c.head()
	lines := []string{l.header(c.title) + l.paint("  →  ", faintColour, false) + l.paint(c.to, accentColour, true), "", l.paint(title, nil, true)}
	if lead != "" {
		for _, row := range strings.Split(ansi.Wordwrap(lead, width, ""), "\n") {
			lines = append(lines, l.paint(row, mutedColour, false))
		}
	}
	lines = append(lines, "")

	// Under the folders: about the one under the cursor, what is to know, the
	// keys.
	var foot []string
	note := func(sign string, colour color.Color, said string) {
		for i, row := range strings.Split(ansi.Wordwrap(said, max(20, width-3), ""), "\n") {
			if i > 0 {
				sign = " "
			}
			foot = append(foot, l.paint(sign, colour, false)+" "+l.paint(row, mutedColour, false))
		}
	}
	group := c.group()
	about := c.about(c.at)
	if about != "" {
		note(signCursor, accentColour, about)
	}
	dating := c.dates()
	if dating != nil {
		from := text["from "+dating.From]
		for _, o := range dating.Options {
			if o.From == dating.From {
				from += " · " + span(o)
			}
		}
		if dating.From == library.DateFromNone {
			from = ""
		}
		note(signCursor, accentColour, strings.TrimSuffix(fmt.Sprintf(text["pick undated"], humanize.Comma(int64(dating.Undated)), from), " · "))
	}
	if c.short() {
		note(signWarning, errColour, text["disk short"])
	}
	if n := len(c.look.MissingVideos); n > 0 {
		note(signWarning, warnColour, counted(n, "pick missing"))
	}
	if n := c.plan.Unreadable; n > 0 {
		note(signWarning, warnColour, fmt.Sprintf(text["pick unreadable"], n))
	}
	side := width >= sideFrom
	if !side {
		var words []string
		for _, r := range c.sums() {
			words = append(words, r[0]+" "+r[1])
		}
		if d := c.look.Disk; d.Total > 0 {
			words = append(words, l.freeOf(d))
		}
		for _, row := range inLines(words, width) {
			foot = append(foot, l.paint(row, mutedColour, false))
		}
	}
	// In a low window the keys come before the notes.
	files := group.Files
	if c.open < 0 {
		files = c.all()
	}
	all := text["key all"]
	if n, of := c.ticked(files); n == of {
		all = text["key none"]
	}
	keys := []string{"↑/↓", text["key move"]}
	if len(group.Files) > 0 {
		keys = append(keys, "space", text["key tick"])
	}
	keys = append(keys, "a", all)
	if c.open < 0 && len(group.Files) > 0 {
		keys = append(keys, "→", text["key open"])
	}
	if dating != nil {
		keys = append(keys, "d", text["key dates"])
	}
	if slices.ContainsFunc(group.Files, func(i int) bool { return c.look.Files[i].Held == engine.HeldDeleted }) {
		keys = append(keys, "b", text["key bring"])
	}
	if c.open < 0 {
		keys = append(keys, "enter", text["key send"], "q", text["key leave"])
	} else {
		keys = append(keys, "←", text["key back"])
	}
	end := append([]string{""}, l.keyLines(width, keys...)...)
	const least = 3 + 2 // rows of the table, and its frame
	if room := height - len(lines) - len(end) - least; len(foot) > max(0, room) {
		foot = foot[:max(0, room)]
	}
	foot = append(foot, end...)

	rows := max(1, height-len(lines)-len(foot)-2)
	table := width
	if side {
		table = width - sideWidth - 1
	}
	c.page = rows
	of, body := text["box folders"], []string(nil)
	if c.open >= 0 {
		of, body = c.name(c.open), c.files(table-4, rows)
	} else {
		body = c.folders(table-4, rows)
	}
	box := l.box(of, table, rows, body)
	if side {
		var sums []string
		for _, r := range c.sums() {
			sums = append(sums, l.row(r[0], r[1], nil, sideWidth-4))
		}
		// The disk at the foot; the years in what is left between.
		disk := c.disk(sideWidth-4, rows-len(sums)-1)
		room := rows - len(sums)
		if len(disk) > 0 {
			room -= len(disk) + 1
		}
		var years []string
		for _, y := range c.plan.Years {
			years = append(years, l.row(cmp.Or(y.Year, text["pick no date"]), humanize.Comma(int64(y.Photos+y.Videos)), nil, sideWidth-4))
		}
		if more := len(years) - (room - 1) + 1; more > 1 && room > 2 {
			years = append(years[:room-2], l.paint(fmt.Sprintf(text["plan more"], more), faintColour, false))
		}
		if len(years) > 0 && room > 2 {
			sums = append(append(sums, ""), years...)
		}
		if len(disk) > 0 {
			sums = append(append(sums, ""), disk...)
		}
		for i, r := range l.box(text["box sends"], sideWidth, rows, sums) {
			box[i] += " " + r
		}
	}
	return fitted(append(lines, box...), foot, width, height)
}

// freeOf is a disk in what is free of it, as the window says it: 1 TB, not
// 1.0 TB.
func (l look) freeOf(d remote.Disk) string {
	return fmt.Sprintf(text["disk free"], size(d.Free), strings.Replace(size(d.Total), ".0 ", " ", 1))
}

// disk is the library's disk as the desktop draws it: what is free, a part
// of the bar for each kind that fills it and for this import, and each by
// name. In fewer than its rows, the bar alone; in none, nothing.
func (c *choosing) disk(width, rows int) []string {
	l, d := c.out, c.look.Disk
	if d.Total <= 0 || rows < 2 {
		return nil
	}
	takes, takesColour := min(c.plan.Bytes, d.Free), fillColour
	var free color.Color
	if c.short() {
		takesColour, free = errColour, errColour
	}
	const block = "▄"
	bar, left := "", width
	var names []string
	named := func(name string, n int64, colour color.Color) {
		names = append(names, l.paint("●", colour, false)+" "+l.row(text["disk "+name], size(n), nil, width-2))
	}
	for _, p := range []struct {
		name   string
		bytes  int64
		said   int64
		colour color.Color
	}{
		{"photos", d.Photos, d.Photos, photosColour},
		{"raw", d.Raw, d.Raw, rawColour},
		{"videos", d.Videos, d.Videos, videosColour},
		{"other", d.Total - d.Free - d.Photos - d.Raw - d.Videos, d.Total - d.Free - d.Photos - d.Raw - d.Videos, otherColour},
		{"this", takes, c.plan.Bytes, takesColour},
	} {
		if p.said <= 0 {
			continue
		}
		// Whatever is there is seen.
		n := min(left, max(1, int(float64(p.bytes)/float64(d.Total)*float64(width)+0.5)))
		left -= n
		bar += l.paint(strings.Repeat(block, n), p.colour, false)
		named(p.name, p.said, p.colour)
	}
	bar += l.paint(strings.Repeat(block, left), freeColour, false)
	if !c.short() {
		named("after", d.Free-takes, freeColour)
	}
	out := []string{l.paint(l.freeOf(d), free, true), bar}
	if len(out)+len(names) <= rows {
		out = append(out, names...)
	}
	return out
}

// sums are what is sent, in names and numbers.
func (c *choosing) sums() [][2]string {
	p := c.plan
	n := func(n int) string { return humanize.Comma(int64(n)) }
	out := [][2]string{{text["tally photos"], n(p.Photos)}, {text["tally videos"], n(p.Videos)}, {text["tally size"], size(p.Bytes)}}
	for _, r := range []struct {
		name string
		n    int
	}{{"albums", p.Albums}, {"in-library", p.InLibrary}, {"told", p.Told}, {"twins", p.Twins}, {"deleted", p.Deleted}, {"back", p.Back}} {
		if r.n > 0 {
			out = append(out, [2]string{text["tally "+r.name], n(r.n)})
		}
	}
	return out
}

// head is what is imported as chosen, and, with nothing new, why.
func (c *choosing) head() (title, lead string) {
	p := c.plan
	if c.open >= 0 {
		return text["pick inside"], ""
	}
	switch {
	case p.Photos+p.Videos > 0:
		return fmt.Sprintf(text["pick to import"], strings.ReplaceAll(mediaCount(p.Photos, p.Videos), " · ", " and ")), ""
	case slices.Max(p.In) == 0:
		return text["pick nothing"], text["pick some"]
	case p.Deleted > 0:
		return text["pick nothing new"], text["pick deleted"]
	case p.InLibrary == 0:
		return text["pick nothing new"], text["pick unread"]
	case p.Told > 0:
		return text["pick nothing new"], text["pick known"] + " " + text["pick update"]
	}
	return text["pick nothing new"], text["pick known"]
}

// about is what a folder is, as the window says it.
func (c *choosing) about(group int) string {
	if n := group - len(c.look.Groups); n >= 0 {
		return fmt.Sprintf(text["pick catalog"], c.look.Catalogs[n].App)
	}
	g := c.look.Groups[group]
	switch g.Kind {
	case library.Project, library.Previews:
		return fmt.Sprintf(text["pick "+string(g.Kind)], g.Mark)
	}
	var said []string
	// Where it is, but for its own name, on the row already.
	if dir := path.Dir(g.Folder); dir != "." && c.open < 0 {
		said = append(said, fmt.Sprintf(text["pick inside of"], dir))
	}
	var first, last time.Time
	held := 0
	for _, i := range g.Files {
		if d := c.days[i]; !d.IsZero() {
			if first.IsZero() || d.Before(first) {
				first = d
			}
			if d.After(last) {
				last = d
			}
		}
		if c.look.Files[i].Held == engine.HeldIn {
			held++
		}
	}
	// All with no camera's date: the line on them says what they take.
	dating := c.look.Dating(group, library.Asked{Dating: c.dating})
	if !first.IsZero() && (dating == nil || dating.Undated < len(g.Files)) {
		taken := text["pick taken"]
		if len(said) > 0 {
			taken = text["pick taken too"]
		}
		said = append(said, fmt.Sprintf(taken, span(library.DatingOption{First: first, Last: last})))
	}
	if held > 0 {
		said = append(said, fmt.Sprintf(text["pick in library"], humanize.Comma(int64(held))))
	}
	return strings.Join(said, " · ")
}

// app is a photo app's name in its colour, in width columns.
func (l look) app(name string, width int) string {
	c, ok := appColours[name]
	if !ok {
		c = appColour
	}
	return l.paint(pad(name, width), c, false)
}

// kind is a folder's type, in the desktop's words and colours: an app's
// library, or what it holds.
func (c *choosing) kind(g engine.LookGroup) string {
	l := c.out
	if g.Kind == library.Project || g.Kind == library.Previews {
		return l.paint(text["kind "+string(g.Kind)], mutedColour, false)
	}
	if g.Mark != "" {
		return l.app(g.Mark, 0)
	}
	var photos, videos bool
	for _, i := range g.Files {
		photos, videos = photos || !c.look.Files[i].Video, videos || c.look.Files[i].Video
	}
	var kinds []string
	if photos {
		kinds = append(kinds, l.paint(text["kind photos"], photosColour, false))
	}
	if videos {
		kinds = append(kinds, l.paint(text["kind videos"], videosColour, false))
	}
	return strings.Join(kinds, " ")
}

// name is a folder as a person reads it.
func (c *choosing) name(group int) string {
	if f := c.look.Groups[group].Folder; f != "." {
		return f
	}
	return fmt.Sprintf(text["pick top"], engine.TopName(c.look.Dir()))
}

// mark is whether it goes: whole, in part, not at all.
func (l look) mark(n, of int) string {
	switch {
	case n == 0:
		return l.paint("✘", errColour, true)
	case n < of:
		return l.paint("~", warnColour, true)
	}
	return l.paint("✔", okColour, true)
}

// window is the part of n rows shown so that at is among them.
func window(at, n, rows int) (from, to int) {
	from = min(max(0, at-rows/2), max(0, n-rows))
	return from, min(n, from+rows)
}

// kindWidth holds the longest type; it is shown from kindFrom columns.
const kindWidth, kindFrom = 15, 66

func (c *choosing) folders(width, rows int) []string {
	l := c.out
	from, to := window(c.at, len(c.look.Groups)+len(c.look.Catalogs), rows)
	named := map[string]int{}
	for _, g := range c.look.Groups {
		named[path.Base(g.Folder)]++
	}
	var out []string
	for i := from; i < to; i++ {
		if at := i - len(c.look.Groups); at >= 0 {
			// An app's library is said where it is, though it does not go.
			a := c.look.Catalogs[at]
			end := l.paint(right(text["pick not yet"], 26), mutedColour, false)
			if width >= kindFrom {
				end = l.app(a.App, kindWidth) + end
			}
			name := path.Base(a.Path)
			if name == "." {
				name = engine.TopName(c.look.Dir())
			}
			out = append(out, c.line(i == c.at, l.mark(0, 1), name, "", false, end, width))
			continue
		}
		g := c.look.Groups[i]
		n, of := c.ticked(g.Files)
		fresh := 0
		for _, f := range g.Files {
			if h := c.look.Files[f].Held; h == engine.HeldNot || h == engine.HeldDeleted && c.back[f] {
				fresh++
			}
		}
		new, colour := fmt.Sprintf(text["pick new"], humanize.Comma(int64(fresh))), color.Color(nil)
		if fresh == 0 {
			colour = mutedColour
		}
		said := humanize.Comma(int64(len(g.Files)))
		if n > 0 && n < len(g.Files) {
			said = fmt.Sprintf(text["pick of"], humanize.Comma(int64(n)), said)
		}
		end := right(said, 14) + "  " + l.paint(right(new, 10), colour, false)
		if width >= kindFrom {
			end = pad(c.kind(g), kindWidth) + end
		}
		// Its own name, whole; where it is, only beside another of that name:
		// the line under the folders has it in full.
		name, under := c.name(i), ""
		if dir, base := path.Split(g.Folder); dir != "" {
			name = base
			if named[base] > 1 {
				under = strings.TrimSuffix(dir, "/")
			}
		}
		out = append(out, c.line(i == c.at, l.mark(n, of), name, under, n > 0, end, width))
	}
	return out
}

func (c *choosing) files(width, rows int) []string {
	l, g := c.out, c.look.Groups[c.open]
	from, to := window(c.file, len(g.Files), rows)
	var out []string
	for n := from; n < to; n++ {
		i := g.Files[n]
		f := c.look.Files[i]
		held, colour := text["held new"], accentColour
		switch f.Held {
		case engine.HeldIn:
			held, colour = text["held in"], mutedColour
		case engine.HeldDeleted:
			held, colour = text["held deleted"], warnColour
		case engine.HeldUnread:
			held, colour = text["held unread"], warnColour
		}
		day := text["pick no date"]
		if !c.days[i].IsZero() {
			day = c.days[i].Format("2 Jan 2006")
		}
		end := l.paint(right(size(f.Size), 8), mutedColour, false)
		if width >= 60 {
			end += "  " + l.paint(pad(held, 24), colour, false)
		}
		if width >= 76 {
			end = l.paint(right(day, 11), mutedColour, false) + "  " + end
		}
		name := f.Path
		if g.Folder != "." {
			name = strings.TrimPrefix(name, g.Folder+"/")
		} else if g.Mark == "" {
			name = path.Base(name)
		}
		ticked := 0
		if c.goes(i) {
			ticked = 1
		}
		out = append(out, c.line(n == c.file, l.mark(ticked, 1), name, "", ticked == 1, end, width))
	}
	return out
}

// line is a row: the cursor, a tick, a name as long as fits and, in what is
// left, where it is, and its end.
func (c *choosing) line(here bool, mark, name, under string, in bool, end string, width int) string {
	l := c.out
	cursor := "  "
	if here {
		cursor = l.paint(signCursor, accentColour, true) + " "
	}
	room := max(4, width-lipgloss.Width(cursor)-lipgloss.Width(mark)-lipgloss.Width(end)-3)
	name = shortPath(name, room)
	left := room - lipgloss.Width(name)
	switch {
	case here:
		name = l.paint(name, accentColour, true)
	case !in:
		name = l.paint(name, mutedColour, false)
	default:
		name = l.paint(name, nil, true)
	}
	if under != "" && left >= 10 {
		name += "  " + l.paint(shortPath(under, left-2), mutedColour, false)
	}
	return cursor + mark + " " + pad(name, room) + "  " + end
}

// right is s at the end of n columns.
func right(s string, n int) string {
	return strings.Repeat(" ", max(0, n-lipgloss.Width(s))) + s
}

// span is the days a source of dates gives.
func span(o library.DatingOption) string {
	layout := "2 Jan 2006"
	if o.Year {
		return strconv.Itoa(o.First.Year())
	}
	last := o.Last.Format(layout)
	switch {
	case o.First.Format(layout) == last:
		return last
	case o.First.Format("Jan 2006") == o.Last.Format("Jan 2006"):
		layout = "2"
	case o.First.Year() == o.Last.Year():
		layout = "2 Jan"
	}
	return o.First.Format(layout) + " – " + last
}

// keyLines are the keys in as many lines as width columns ask.
func (l look) keyLines(width int, pairs ...string) []string {
	var out []string
	line := ""
	for i := 0; i+1 < len(pairs); i += 2 {
		key := l.paint(pairs[i], nil, true) + " " + l.paint(pairs[i+1], mutedColour, false)
		if line != "" && lipgloss.Width(line+"   "+key) > width {
			out, line = append(out, line), ""
		}
		if line == "" {
			line = "  " + key
		} else {
			line += "   " + key
		}
	}
	return append(out, line)
}
