// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dustin/go-humanize"
	"golang.org/x/term"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/progress"
)

// printer shows the engine's events: as lines for a person, or with --json
// one object per line for a program. For a person the lines done stay and
// scroll like a log; the line of the step going on is redrawn in place under
// them, in a terminal.
type printer struct {
	json bool
	out  look
	live *liveLine

	// What the events carry from one to the next.
	partStart time.Time // the part downloading began
	sortStart time.Time // sorting began
	what      string    // the photos asked for: "2025 photos"
	signedIn  bool      // the sign-in is said: checking it again is not news
	shown     string    // the export in the table: finding it is not news
	lastSaid  string    // the step last heard: heard again at once, it is not news
	asked     time.Time // when Google was asked
	part      pace      // of the part downloading
	run       pace      // of the folder importing
	moved     progress.Event
}

// pace is bytes a second, smoothed over what came last, for the time left.
type pace struct {
	rate float64
	at   time.Time
	done int64
}

// see takes done bytes at t; a second at least between two looks, so that
// a burst of small files does not swing it.
func (s *pace) see(t time.Time, done int64) {
	if s.at.IsZero() {
		s.at, s.done = t, done
		return
	}
	dt := t.Sub(s.at).Seconds()
	if dt < 1 {
		return
	}
	seen := float64(done-s.done) / dt
	if s.rate == 0 {
		s.rate = seen
	} else {
		s.rate = 0.7*s.rate + 0.3*seen
	}
	s.at, s.done = t, done
}

// said is " · 18 MB/s · 2m10s left" once the pace is known, else "".
func (s pace) said(done, total int64) string {
	if s.rate <= 0 {
		return ""
	}
	said := fmt.Sprintf(text["pace"], size(int64(s.rate)))
	// Under a second left is no time to say.
	if left := time.Duration(float64(total-done) / s.rate * float64(time.Second)).Round(time.Second); left > 0 {
		said += fmt.Sprintf(text["left"], left)
	}
	return said
}

func newPrinter(json bool) *printer {
	if json {
		return &printer{json: true}
	}
	return &printer{out: lookFor(os.Stdout), live: startLive()}
}

// close takes the line going on down. It can be called more than once.
func (p *printer) close() {
	if p.live != nil {
		p.live.stop()
		p.live = nil
	}
}

// say prints one line that stays.
func (p *printer) say(line string) {
	if p.json {
		return
	}
	p.lastSaid = ""
	if p.live != nil {
		p.live.println(line)
		return
	}
	fmt.Println(line)
}

// line prints a line for a person, or value as kind for a program.
func (p *printer) line(kind string, value any, line string) {
	if p.json {
		json.NewEncoder(os.Stdout).Encode(map[string]any{kind: value})
		return
	}
	p.say(line)
}

// now shows the step going on, in place of the one before; without a
// terminal it is said once, as a line, however often it is heard.
func (p *printer) now(g going) {
	if p.json {
		return
	}
	if p.live != nil {
		p.live.set(g)
		return
	}
	if g.bar < 0 && g.said != "" && g.said != p.lastSaid {
		fmt.Println(signGoing + " " + p.out.marked(g.said, nil))
	}
	// Only the same step heard again at once is not news: one that comes
	// back after another, a second retry after a part, is said.
	p.lastSaid = g.said
}

// signGoing stands for the spinner where nothing is redrawn.
const signGoing = "-"

func (p *printer) event(e progress.Event) {
	if p.json {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"event": e})
		return
	}
	t, now := time.Now(), func(said, details string) going { return going{said: said, details: details, bar: -1} }
	switch e.Stage {
	case progress.Checking:
		if !p.signedIn {
			p.now(now(text["checking"], ""))
		}
	case progress.SignIn:
		g := now(text["sign in"], "")
		g.yours = true
		p.now(g)
	case progress.SessionReady:
		p.now(now(text["session ready"], ""))
	case progress.Prepare:
		g := now(text["prepare"], "")
		g.below = text["prepare hint"]
		p.now(g)
	case progress.FirstDownload:
		g := now(text["password"], "")
		g.below, g.yours = text["password hint"], true
		p.now(g)
	case progress.Request:
		// Already set when the spinner started before the run did.
		if p.asked.IsZero() {
			p.asked = t
		}
		g := now(text["asking"], "")
		g.since, g.below = p.asked, text["asking hint"]
		p.now(g)
	case progress.Waiting:
		if !p.asked.IsZero() {
			p.say(p.out.done(text["asked"], fmt.Sprintf(text["asked at"], p.asked.Format("15:04"))))
			p.asked = time.Time{}
		}
		// No time: hours on a counter read as a hang. A dot that breathes
		// says it is alive.
		g := going{pulse: true, said: text["preparing"], bar: -1, below: text["preparing hint"], lead: text["preparing lead"], note: text["preparing note"]}
		p.now(g)
	case progress.Ready, progress.InLibrary:
		if e.Name == p.shown {
			if e.Stage == progress.InLibrary {
				p.say(p.out.done(text["in library now"], ""))
			}
			break
		}
		details := fmt.Sprintf(text["found details"], e.Of, size(e.Total))
		if e.Stage == progress.InLibrary {
			details = text["in library"]
		}
		p.say(p.out.done(fmt.Sprintf(text["found"], engine.ShortID(e.Name)), details))
	case progress.Download:
		p.partStart, p.part = t, pace{}
		p.part.see(t, e.Done)
		p.now(p.downloading(e))
	case progress.Receiving:
		p.part.see(t, e.Done)
		p.now(p.downloading(e))
	case progress.Downloaded:
		took := t.Sub(p.partStart).Round(time.Second)
		p.say(p.out.done(fmt.Sprintf(text["downloaded"], e.N, e.Of), fmt.Sprintf(text["downloaded in"], size(e.Total), took)))
	case progress.Retry:
		p.now(going{sign: signWaiting, said: text["network"], details: fmt.Sprintf(text["network try"], e.N), bar: -1})
	case progress.Damaged:
		p.say(p.out.failed(fmt.Sprintf(text["damaged"], e.N, e.Of), text["damaged again"]))
	case progress.Unpack:
		p.now(now(fmt.Sprintf(text["unpacking"], e.N, e.Of), ""))
	case progress.Place:
		if p.sortStart.IsZero() {
			p.sortStart = t
		}
		p.now(going{said: text["sorting"], bar: fraction(int64(e.N), int64(e.Of)), details: fmt.Sprintf("%d of %d", e.N, e.Of)})
	case progress.Moved:
		p.run.see(t, e.Done)
		p.moved = e
	case progress.Copy:
		// Files counted and the run's pace with the time left; until the
		// pace is known, the bytes of a large file while it is copied. One
		// line, short enough for a narrow terminal.
		details := fmt.Sprintf("%d of %d", e.N, e.Of)
		if said := p.run.said(p.moved.Done, p.moved.Total); said != "" {
			details += said
		} else if e.Total > 0 && e.Done < e.Total {
			details += fmt.Sprintf(" · %s of %s", size(e.Done), size(e.Total))
		}
		p.now(going{said: text["copying"], bar: fraction(int64(e.N), int64(e.Of)), details: details})
	case progress.Keep:
		p.now(going{said: text["finishing"], bar: 1, details: fmt.Sprintf(text["finishing files"], e.N, e.Of)})
	case progress.Read, progress.Compare:
		said := text["reading"]
		if e.Stage == progress.Compare {
			said = text["comparing"]
		}
		p.now(going{said: said, bar: fraction(int64(e.N), int64(e.Of)), details: fmt.Sprintf("%d of %d", e.N, e.Of)})
	case progress.Hash:
		p.now(going{said: text["hashing"], bar: fraction(e.Done, e.Total), details: fmt.Sprintf("%d of %d", e.N, e.Of)})
	case progress.Found:
		p.say(p.out.done(fmt.Sprintf(text["lacks"], e.N, e.Of), " · "+size(e.Total)))
	case progress.Sent:
		p.now(going{said: text["sending"], bar: fraction(e.Done, e.Total), details: fmt.Sprintf("%d of %d", e.N, e.Of)})
	case progress.Away:
		p.now(going{sign: signWaiting, said: text["away"], bar: -1})
	case progress.Busy:
		p.now(now(text["library waiting"], ""))
	case progress.Update:
		p.now(going{said: fmt.Sprintf(text["updating"], e.Name), bar: fraction(e.Done, e.Total),
			details: fmt.Sprintf(text["download sizes"], size(e.Done), size(e.Total))})
	}
}

// downloading is the line of a part coming down: its bar, how much, and how
// long is left once the pace is known.
func (p *printer) downloading(e progress.Event) going {
	details := fmt.Sprintf(text["download sizes"], size(e.Done), size(e.Total)) + p.part.said(e.Done, e.Total)
	return going{said: fmt.Sprintf(text["downloading"], e.N, e.Of), bar: fraction(e.Done, e.Total), details: details}
}

// going is the step going on: a spinner or a sign, what is said, a bar when
// there is something to count (bar ≥ 0), details, the time since it began
// when that is worth counting, and a line under it. The zero value clears it.
type going struct {
	sign    string
	said    string
	bar     float64
	details string
	since   time.Time
	below   string
	// A note under below: what to know meanwhile, its lead in yellow.
	lead, note string
	pulse      bool
	// The wait is on the user, who is told what to do: no "please wait".
	yours bool // a dot breathing in place of the spinner: a wait of hours
}

// liveLine draws the step going on at the bottom of a terminal and redraws
// it in place: carriage return, erase, draw again, and the spinner turned ten
// times a second. Lines printed meanwhile go above it and stay.
type liveLine struct {
	mu    sync.Mutex
	out   look
	now   going
	frame int
	drawn int // lines on screen now
	width int // the window's columns, as of the last draw
	quit  chan struct{}
	done  chan struct{}
}

// startLive draws the line going on, in a terminal; nil anywhere else, where
// a redrawn line is only noise.
func startLive() *liveLine {
	if !coloured(os.Stdout) {
		return nil
	}
	l := &liveLine{out: lookFor(os.Stdout), quit: make(chan struct{}), done: make(chan struct{})}
	fmt.Print(ansi.HideCursor)
	go l.spin()
	return l
}

// signPulse is the dot of a long wait, and breath its colours: from all but
// off to the accent and back, a breath every two and a half seconds at the
// spinner's twelve frames a second.
const signPulse = "●"

var breath = lipgloss.Blend1D(30, lineColour, accentColour, lineColour)

// frames are the spinner's: braille dots, as gh, uv and flyctl turn theirs.
var frames = spinner.MiniDot.Frames

func (l *liveLine) spin() {
	defer close(l.done)
	tick := time.NewTicker(spinner.MiniDot.FPS)
	defer tick.Stop()
	for {
		select {
		case <-l.quit:
			return
		case <-tick.C:
			l.mu.Lock()
			l.frame++
			l.draw()
			l.mu.Unlock()
		}
	}
}

func (l *liveLine) set(g going) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = g
	l.draw()
}

func (l *liveLine) println(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.erase()
	fmt.Println(line)
	l.draw()
}

func (l *liveLine) stop() {
	close(l.quit)
	<-l.done
	l.mu.Lock()
	defer l.mu.Unlock()
	l.erase()
	fmt.Print(ansi.ShowCursor)
}

// erase takes the line going on off the screen, the cursor left where it
// began.
func (l *liveLine) erase() {
	if l.drawn == 0 {
		return
	}
	s := "\r"
	if l.drawn > 1 {
		s += ansi.CursorUp(l.drawn - 1)
	}
	fmt.Print(s + ansi.EraseScreenBelow)
	l.drawn = 0
}

// draw puts the line going on on the screen, each row cut to the window so
// that none wraps and the count of rows stays true.
func (l *liveLine) draw() {
	l.erase()
	text := l.line(time.Now())
	if text == "" {
		return
	}
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || width <= 0 {
		width = 80
	}
	l.width = width
	rows := strings.Split(text, "\n")
	for i, r := range rows {
		rows[i] = ansi.Truncate(r, width-1, "")
	}
	fmt.Print(strings.Join(rows, "\n"))
	l.drawn = len(rows)
}

// line draws the step going on.
func (s *liveLine) line(t time.Time) string {
	g := s.now
	if g.said == "" {
		return ""
	}
	l := s.out
	spin := frames[s.frame%len(frames)]
	details := g.details
	// A wait on Google or on us, with nothing to show for it: say so.
	if g.bar < 0 && g.sign == "" && !g.yours {
		details = text["please wait"] + details
	}
	if !g.since.IsZero() {
		details += fmt.Sprintf(text["elapsed"], t.Sub(g.since).Round(time.Second))
	}
	var line string
	switch {
	case g.pulse:
		line = l.paint(signPulse, breath[s.frame%len(breath)], false) + " " + l.marked(g.said, nil) + l.paint(details, mutedColour, false)
	case g.sign != "":
		line = l.step(g.sign, warnColour, g.said, details)
	case g.bar >= 0:
		line = l.paint(spin, accentColour, false) + " " + l.marked(g.said, nil) + "  " + l.bar(g.bar, barWidth) + "  " + l.paint(details, mutedColour, false)
	default:
		line = l.paint(spin, accentColour, false) + " " + l.marked(g.said, nil) + l.paint(details, mutedColour, false)
	}
	if g.below != "" {
		width := s.width
		if width <= 0 {
			width = 80
		}
		for _, row := range strings.Split(ansi.Wordwrap(g.below, max(20, width-4), ""), "\n") {
			line += "\n" + l.cause(row)
		}
	}
	if g.note != "" {
		line += "\n\n" + l.note(g.lead, g.note, s.width)
	}
	return line
}

// barWidth is the cells of a bar on a line of words: room for the line around it at 80 columns.
const barWidth = 20

// bar draws how much is done, in the accent, over what is left: the one bar
// of every screen, width cells long.
func (l look) bar(done float64, width int) string {
	n := int(done*float64(width) + 0.5)
	n = max(0, min(width, n))
	return l.paint(strings.Repeat("━", n), accentColour, false) + l.paint(strings.Repeat("━", width-n), lineColour, false)
}

func fraction(done, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(done) / float64(total)
}

// size is n as the window says it, and as the disk's maker sells it: in
// thousands, MB and GB.
func size(n int64) string { return humanize.Bytes(uint64(n)) }
