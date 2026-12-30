// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"cmp"
	"context"
	"fmt"
	"image/color"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dustin/go-humanize"

	"github.com/ruvido/homewend/internal/engine"
	said "github.com/ruvido/homewend/internal/progress"
)

// sendScreen is the screen of photos on their way to another computer: what
// the folder holds, what the library has of it, the pace, the files going now
// and what became of each.
type sendScreen struct {
	out           look
	title, to     string
	frame         int
	width, height int
	ended         bool
	cancel        func()
	bar, small    progress.Model
	seen          *sendSeen
	// answer hears what the person said of the plan.
	answer chan bool
}

// sendSeen is what the run said last. It is drawn at each frame, not at each
// event: files read in a run before go by faster than a terminal draws.
type sendSeen struct {
	mu                sync.Mutex
	began             time.Time
	read, hash        said.Event
	found, sent, keep said.Event
	asked             bool // the library answered what it lacks
	moved             int64
	away, stopping    bool
	flying            []said.Event
	log               []logged
	count             map[string]int
	size              map[string]int64
	apps              []string
	// plan is what would be sent, while the person is asked.
	plan *engine.SendResult

	hashPace, sendPace pace
	// speeds are the bytes of each half second, for the graph.
	speeds  []float64
	lastAt  time.Time
	lastWas int64
}

// logged is a line of the activity: a file and what became of it.
type logged struct {
	at         time.Time
	sign       string
	colour     color.Color
	name, note string
}

// keptLines is how many lines of the activity are kept, more than any
// terminal shows, and keptSpeeds how many of the graph.
const keptLines, keptSpeeds = 200, 200

func (s *sendSeen) event(e said.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	switch e.Stage {
	case said.Read, said.Catalog, said.Compare:
		s.read = e
	case said.Hash:
		s.hash = e
		s.hashPace.see(now, e.Done)
	case said.Count:
		if e.Name == "app" {
			if !slices.Contains(s.apps, e.Note) {
				s.apps = append(s.apps, e.Note)
			}
			return
		}
		s.count[e.Name], s.size[e.Name] = e.N, e.Total
	case said.Found:
		s.found, s.asked, s.away = e, true, false
	case said.Sending:
		if i := s.flight(e.Name); i >= 0 {
			s.flying[i] = e
		} else if e.Done == 0 {
			s.flying = append(s.flying, e)
		}
	case said.Moved:
		s.moved, s.away = e.Done, false
	case said.Sent:
		s.moved, s.away, s.sent = e.Done, false, e
		line := logged{at: now, sign: signDone, colour: okColour, name: e.Name}
		if i := s.flight(e.Name); i >= 0 {
			line.note = size(s.flying[i].Total)
			s.flying = slices.Delete(s.flying, i, i+1)
		}
		if e.Note == "" {
			s.count["sent"]++
		} else {
			s.count["refused"]++
			line.sign, line.colour, line.note = signWarning, warnColour, e.Note
		}
		s.log = append(s.log, line)
		s.log = s.log[max(0, len(s.log)-keptLines):]
	case said.Keep:
		s.keep, s.away = e, false
	case said.Away:
		// Once, however often it is tried.
		if n := len(s.log); n == 0 || s.log[n-1].name != text["away"] {
			s.log = append(s.log, logged{at: now, sign: signWaiting, colour: warnColour, name: text["away"]})
		}
		s.away = true
	}
}

func (s *sendSeen) flight(name string) int {
	return slices.IndexFunc(s.flying, func(e said.Event) bool { return e.Name == name })
}

// measure takes how far it is, for the graph and the time left.
func (s *sendSeen) measure(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.asked || s.plan != nil {
		return
	}
	if s.lastAt.IsZero() {
		s.lastAt, s.lastWas = now, s.moved
		s.sendPace.see(now, s.moved)
		return
	}
	dt := now.Sub(s.lastAt).Seconds()
	if dt < 0.5 {
		return
	}
	// A file sent again takes back what it had moved.
	s.speeds = append(s.speeds, max(0, float64(s.moved-s.lastWas)/dt))
	s.speeds = s.speeds[max(0, len(s.speeds)-keptSpeeds):]
	s.lastAt, s.lastWas = now, s.moved
	s.sendPace.see(now, s.moved)
}

type sendTick struct{}
type sendEnded struct{}

func (s *sendScreen) tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return sendTick{} })
}

func (s *sendScreen) Init() tea.Cmd { return s.tick() }

func (s *sendScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width, s.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		// The run is told, and ends the screen once it has stopped.
		k := msg.String()
		s.seen.mu.Lock()
		asking := s.seen.plan != nil
		s.seen.mu.Unlock()
		if asking && k != "ctrl+c" {
			switch k {
			case "enter", "y":
				s.say(true)
			case "q", "n", "esc":
				s.say(false)
			}
			return s, nil
		}
		if k == "q" || k == "ctrl+c" {
			s.seen.mu.Lock()
			s.seen.stopping = true
			s.seen.mu.Unlock()
			s.cancel()
		}
	case sendTick:
		s.frame++
		s.seen.measure(time.Now())
		return s, s.tick()
	case sendEnded:
		s.ended = true
		return s, tea.Quit
	}
	return s, nil
}

// say answers the question, once.
func (s *sendScreen) say(yes bool) {
	select {
	case s.answer <- yes:
	default:
	}
}

// confirm shows plan and waits for the answer.
func (s *sendScreen) confirm(ctx context.Context, plan engine.SendResult) bool {
	set := func(p *engine.SendResult) {
		s.seen.mu.Lock()
		s.seen.plan = p
		s.seen.mu.Unlock()
	}
	set(&plan)
	defer set(nil)
	select {
	case yes := <-s.answer:
		return yes
	case <-ctx.Done():
		return false
	}
}

func (s *sendScreen) View() tea.View {
	if s.ended {
		return tea.NewView("")
	}
	v := tea.NewView(strings.Join(s.lines(time.Now()), "\n"))
	v.AltScreen = true
	return v
}

// box is lines in a frame of width columns and rows rows inside, its title
// in the top edge; what does not fit is cut.
func (l look) box(title string, width, rows int, lines []string) []string {
	edge := func(s string) string { return l.paint(s, faintColour, false) }
	inner := max(1, width-4)
	title = ansi.Truncate(title, max(1, width-6), "…")
	out := []string{edge("╭─ ") + l.paint(title, accentColour, true) + edge(" "+strings.Repeat("─", max(0, width-5-lipgloss.Width(title)))+"╮")}
	for i := range rows {
		line := ""
		if i < len(lines) {
			line = ansi.Truncate(lines[i], inner, "…")
		}
		out = append(out, edge("│ ")+pad(line, inner)+edge(" │"))
	}
	return append(out, edge("╰"+strings.Repeat("─", max(0, width-2))+"╯"))
}

// row is a name and its value at the two ends of width columns.
func (l look) row(name, value string, c color.Color, width int) string {
	gap := max(1, width-lipgloss.Width(name)-lipgloss.Width(value))
	return l.paint(name, mutedColour, false) + strings.Repeat(" ", gap) + l.paint(value, c, c != nil)
}

var graphBars = []rune(" ▁▂▃▄▅▆▇█")

// graph draws the last of values, rows high, against the highest shown.
func (l look) graph(values []float64, width, rows int) []string {
	values = values[max(0, len(values)-width):]
	top := 0.0
	for _, v := range values {
		top = max(top, v)
	}
	out := make([]string, rows)
	for r := range out {
		line := []rune(strings.Repeat(" ", width-len(values)))
		for _, v := range values {
			full := 0
			if top > 0 {
				full = int(v/top*float64(rows*8) + 0.5)
			}
			line = append(line, graphBars[min(8, max(0, full-(rows-1-r)*8))])
		}
		out[r] = l.paint(string(line), accentColour, false)
	}
	return out
}

// clock is a time as it runs: 4:05, 1:04:05.
func clock(d time.Duration) string {
	n := int(d.Seconds())
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

// boxesFrom is the narrowest window with the three boxes side by side; under
// it they are lines.
const boxesFrom = 84

func (s *sendScreen) lines(now time.Time) []string {
	d := s.seen
	d.mu.Lock()
	defer d.mu.Unlock()
	l := s.out
	width, height := s.width, s.height
	if width <= 0 {
		width, height = 80, 24
	}
	spin := l.paint(frames[s.frame%len(frames)], accentColour, false)
	number := func(n int) string { return humanize.Comma(int64(n)) }

	head := l.header(s.title) + l.paint("  →  ", faintColour, false) + l.paint(s.to, accentColour, true)
	since := l.paint(clock(now.Sub(d.began)), mutedColour, false)
	head = ansi.Truncate(head, max(1, width-lipgloss.Width(since)-2), "…")
	lines := []string{pad(head, width-lipgloss.Width(since)) + since, ""}

	// The three steps, on one line.
	hashed := d.asked || d.hash.Of > 0 && d.hash.N == d.hash.Of && d.hash.Done >= d.hash.Total
	step := func(name string, done, on bool) string {
		switch {
		case done:
			return l.paint(signDone+" "+name, okColour, false)
		case on:
			return spin + " " + l.paint(name, nil, true)
		}
		return l.paint("· "+name, faintColour, false)
	}
	lines = append(lines, step(text["step hash"], hashed, true)+l.paint("  ──  ", faintColour, false)+
		step(text["step ask"], d.asked, hashed)+l.paint("  ──  ", faintColour, false)+step(text["step send"], false, d.asked && d.plan == nil), "")

	folder, there := [][2]string{}, []tallied{}
	for _, name := range []string{"photos", "videos", "albums", "app", "left-out", "unreadable"} {
		if name == "app" {
			if len(d.apps) > 0 {
				folder = append(folder, [2]string{text["tally app"], strings.Join(d.apps, ", ")})
			}
			continue
		}
		if n := d.count[name]; n > 0 || name == "photos" || name == "videos" {
			value := number(n)
			if d.size[name] > 0 {
				value += ", " + size(d.size[name])
			}
			folder = append(folder, [2]string{text["tally "+name], value})
		}
	}
	there = append(there, tallied{"in-library", d.count["in-library"], nil}, tallied{"new", d.found.N, accentColour}, tallied{"sent", d.count["sent"], okColour})
	for _, t := range []tallied{{"refused", d.count["refused"], warnColour}, {"twins", d.count["twins"], nil}, {"deleted", d.count["deleted"], nil}} {
		if t.n > 0 {
			there = append(there, t)
		}
	}
	left := time.Duration(0)
	if d.sendPace.rate > 0 {
		left = time.Duration(float64(d.found.Total-d.moved) / d.sendPace.rate * float64(time.Second))
	}
	if width >= boxesFrom && height >= 18 {
		rows := 5
		if height >= 24 {
			rows = 6 // all that either can hold
		}
		w := []int{(width - 2) / 3, (width - 2) / 3, 0}
		w[2] = width - 2 - w[0] - w[1]
		var a, b, c []string
		for _, f := range folder {
			a = append(a, l.row(f[0], f[1], nil, w[0]-4))
		}
		for _, t := range there {
			colour := t.colour
			if t.n == 0 {
				colour = faintColour
			}
			value := number(t.n)
			if !d.asked {
				value = "–"
			}
			b = append(b, l.row(text["tally "+t.name], value, colour, w[1]-4))
		}
		if d.asked && d.found.N > 0 {
			speed := fmt.Sprintf(text["pace now"], size(int64(d.sendPace.rate)))
			until := ""
			if left >= time.Second {
				until = fmt.Sprintf(text["pace left"], clock(left))
			}
			c = append([]string{l.row(speed, until, nil, w[2]-4)}, l.graph(d.speeds, w[2]-4, rows-1)...)
		} else {
			c = []string{l.paint(text["pace none"], faintColour, false)}
		}
		third := text["box pace"]
		if d.plan != nil {
			third, c = text["box years"], s.years(rows, w[2]-4)
		}
		boxes := [][]string{l.box(text["box folder"], w[0], rows, a), l.box(text["box library"], w[1], rows, b), l.box(third, w[2], rows, c)}
		for i := range boxes[0] {
			lines = append(lines, boxes[0][i]+" "+boxes[1][i]+" "+boxes[2][i])
		}
	} else {
		// A small window: the same numbers, in lines.
		var a, b []string
		for _, f := range folder {
			a = append(a, f[0]+" "+f[1])
		}
		if d.asked {
			for _, t := range there {
				b = append(b, text["tally "+t.name]+" "+number(t.n))
			}
		}
		for _, line := range append(inLines(a, width), inLines(b, width)...) {
			lines = append(lines, l.paint(line, mutedColour, false))
		}
	}

	if d.plan != nil {
		return s.asking(lines, width, height)
	}

	// The bar of what goes on now, as wide as the window.
	share, details := 0.0, text["step dates"]
	switch {
	case d.keep.Of > 0:
		share, details = fraction(int64(d.keep.N), int64(d.keep.Of)), text["finishing"]+" · "+fmt.Sprintf(text["finishing files"], d.keep.N, d.keep.Of)
	case d.asked:
		share = fraction(d.moved, d.found.Total)
		details = fmt.Sprintf("%s of %s · %s of %s", number(d.sent.N), number(d.found.N), size(d.moved), size(d.found.Total))
		if left >= time.Second && (width < boxesFrom || height < 18) {
			details += d.sendPace.said(d.moved, d.found.Total)
		}
	case d.hash.Of > 0:
		share = fraction(d.hash.Done, d.hash.Total)
		details = fmt.Sprintf("%s of %s", number(d.hash.N), number(d.hash.Of)) + d.hashPace.said(d.hash.Done, d.hash.Total)
	case d.read.Of > 0:
		share = fraction(int64(d.read.N), int64(d.read.Of))
		details += fmt.Sprintf(" · %s of %s", number(d.read.N), number(d.read.Of))
	}
	s.bar.SetWidth(width)
	lines = append(lines, "", s.bar.ViewAs(share), l.paint(details, mutedColour, false), "")

	foot := l.keys("q", text["stop key"])
	switch {
	case d.stopping:
		foot = l.waiting(text["stopping"], "")
	case d.away:
		foot = l.waiting(text["away"], "") + "   " + foot
	}

	// The files going now, their rows kept so that nothing jumps, and under
	// them the activity in what is left of the window.
	free := height - len(lines) - 2
	if rows := senderRows; free >= rows+2 {
		var flying []string
		s.small.SetWidth(min(24, max(8, width/4)))
		for _, f := range d.flying {
			bytes := size(f.Done) + " of " + size(f.Total)
			end := s.small.ViewAs(fraction(f.Done, f.Total)) + "  " + l.paint(fmt.Sprintf("%-20s", bytes), mutedColour, false)
			name := max(8, width-4-lipgloss.Width(end)-2)
			flying = append(flying, pad(shortPath(f.Name, name), name)+"  "+end)
		}
		if len(flying) == 0 {
			flying = []string{l.paint(text["flying none"], faintColour, false)}
		}
		lines = append(lines, l.box(text["box flying"], width, rows, flying)...)
		free -= rows + 2
	}
	if free >= 3 {
		rows := free - 2
		var log []string
		for _, e := range d.log[max(0, len(d.log)-rows):] {
			at := l.paint(e.at.Format("15:04:05"), faintColour, false) + "  " + l.paint(e.sign, e.colour, false) + " "
			name := max(8, width-4-lipgloss.Width(at)-2-lipgloss.Width(e.note))
			log = append(log, at+shortPath(e.name, name)+"  "+l.paint(e.note, mutedColour, false))
		}
		lines = append(lines, l.box(text["box log"], width, rows, log)...)
	}
	return fitted(lines, []string{"", foot}, width, height)
}

// fitted is lines and foot in a window: too low for it all, it keeps the top
// and the foot.
func fitted(lines, foot []string, width, height int) []string {
	if n := max(1, height-len(foot)); len(lines) > n {
		lines = lines[:n]
	}
	lines = append(lines, foot...)
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], width, "…")
	}
	return lines
}

// years are the plan's, in rows lines.
func (s *sendScreen) years(rows, width int) []string {
	var out []string
	years := s.seen.plan.Years
	for i, y := range years {
		if len(out) == rows-1 && i < len(years)-1 {
			return append(out, s.out.paint(fmt.Sprintf(text["plan more"], len(years)-i), faintColour, false))
		}
		out = append(out, s.out.row(cmp.Or(y.Year, text["import no date"]), mediaCount(y.Photos, y.Videos), nil, width))
	}
	return out
}

// asking is the screen before anything is sent: under the numbers, what will
// happen and what stays, as the window's look says it, and the question.
func (s *sendScreen) asking(lines []string, width, height int) []string {
	l, p := s.out, s.seen.plan
	files := mediaCount(p.Sent-p.Videos, p.Videos)
	var will []string
	good := func(said string) { will = append(will, l.paint(signDone, okColour, false)+" "+said) }
	stays := func(said string) { will = append(will, l.paint(signStopped+" "+said, mutedColour, false)) }
	warn := func(said string) { will = append(will, l.paint(signWarning, warnColour, false)+" "+said) }
	question := fmt.Sprintf(text["plan told title"], p.Told, s.to)
	if p.Sent > 0 {
		question = fmt.Sprintf(text["plan title"], files, size(p.Bytes), s.to)
		good(fmt.Sprintf(text["plan comes"], files, s.to))
		if p.Albums > 0 {
			good(fmt.Sprintf(text["plan albums"], counted(p.Albums, "albums")))
		} else {
			good(text["plan dates"])
		}
	}
	if p.Told > 0 {
		good(fmt.Sprintf(text["plan told"], p.Told))
	}
	for _, c := range p.Catalogs {
		warn(fmt.Sprintf(text["row catalog"], c.App, c.Path))
	}
	if n := len(p.MissingVideos); n > 0 {
		warn(counted(n, "row missing"))
	}
	if p.Unreadable > 0 {
		warn(fmt.Sprintf("%d %s", p.Unreadable, text["row unreadable"]))
	}
	for _, g := range p.LeftOut {
		why := text["group "+string(g.Kind)]
		if g.Mark != "" {
			why = fmt.Sprintf(why, g.Mark)
		}
		stays(fmt.Sprintf("%d %s: %s", g.Files, g.Folder, why))
	}
	if len(p.LeftOut) > 0 {
		stays(text["group include"])
	}
	if p.Deleted > 0 {
		stays(fmt.Sprintf("%d %s", p.Deleted, text["row deleted"]))
	}
	// The rows are wrapped, not cut: they are what is agreed to.
	var rows []string
	for _, w := range will {
		for i, row := range strings.Split(ansi.Wordwrap(w, max(20, width-8), ""), "\n") {
			if i > 0 {
				row = "  " + row
			}
			rows = append(rows, row)
		}
	}
	foot := []string{"", l.paint("?", accentColour, true) + " " + l.paint(question, nil, true), "", l.keys("enter", text["plan send"], "q", text["plan leave"])}
	if room := height - len(lines) - len(foot) - 3; room >= 1 && len(rows) > 0 {
		if len(rows) > room {
			more := len(rows) - room + 1
			rows = append(rows[:room-1], l.paint(fmt.Sprintf(text["plan more"], more), faintColour, false))
		}
		lines = append(append(lines, ""), l.box(text["box plan"], width, len(rows), rows)...)
	}
	return fitted(lines, foot, width, height)
}

// inLines puts words side by side, as many to a line as width columns hold.
func inLines(words []string, width int) []string {
	var out []string
	for _, w := range words {
		if n := len(out); n > 0 && lipgloss.Width(out[n-1])+3+lipgloss.Width(w) <= width {
			out[n-1] += " · " + w
		} else {
			out = append(out, w)
		}
	}
	return out
}

// tallied is a number of the library's box.
type tallied struct {
	name   string
	n      int
	colour color.Color
}

// senderRows is how many files are on their way at once.
const senderRows = engine.Senders

// shortPath is a path in n columns: its end is what tells it.
func shortPath(path string, n int) string {
	if w := ansi.StringWidth(path); w > n {
		return ansi.TruncateLeft(path, w-n+1, "…")
	}
	return path
}

func newSendScreen(l look, title, to string, cancel func()) *sendScreen {
	bar := func(options ...progress.Option) progress.Model {
		m := progress.New(append(options, progress.WithColors(accentColour, okColour))...)
		m.EmptyColor = lineColour
		return m
	}
	return &sendScreen{out: l, title: title, to: to, cancel: cancel, bar: bar(), small: bar(progress.WithoutPercentage()), answer: make(chan bool),
		seen: &sendSeen{began: time.Now(), count: map[string]int{}, size: map[string]int64{}}}
}

// watchSending runs send behind the screen, which ends with it. A screen
// that cannot be drawn does not stop the photos.
func watchSending(to string, send func(said.Func, func(context.Context, engine.SendResult) bool) (engine.SendResult, error), cancel func()) (engine.SendResult, error) {
	s := newSendScreen(lookFor(os.Stdout), typed(), to, cancel)
	screen := tea.NewProgram(s, tea.WithoutSignalHandler())
	drawn := make(chan struct{})
	go func() {
		defer close(drawn)
		screen.Run()
	}()
	got, err := send(s.seen.event, s.confirm)
	screen.Send(sendEnded{})
	<-drawn
	return got, err
}
