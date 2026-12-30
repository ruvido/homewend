// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/remote"
	"github.com/ruvido/homewend/internal/web"
)

// pair shows the text that pairs another computer with this one's library,
// or, given that text, pairs this computer.
func pair(args []string) int {
	flags := newFlags("pair")
	profile := flags.String("profile", "", "whose photos they will be")
	name := flags.String("name", "", "what to call the library here")
	host := flags.String("host", "", "HOST:PORT: where to reach it")
	var words []string
	for rest := args; ; rest = flags.Args()[1:] {
		flags.Parse(rest)
		if flags.NArg() == 0 {
			break
		}
		words = append(words, flags.Arg(0))
	}
	if len(words) > 1 {
		return failed(text["pair one"], nil, text["bad pairing hint"])
	}
	ctx, stop := interrupted()
	defer stop()
	if len(words) == 0 {
		if _, code := libraryFor(ctx, "", false, text["no library ask"]); code != exitOK {
			return code
		}
		whose, err := pickProfile(ctx, *profile, false)
		if err != nil {
			return newPrinter(false).fail(err)
		}
		code, err := engine.StartComputerPairing(whose)
		if err != nil {
			return newPrinter(false).fail(err)
		}
		said, err := web.ComputerPairText(code)
		if err != nil {
			return newPrinter(false).fail(err)
		}
		fmt.Println(text["pair text"])
		fmt.Println()
		// On a line of its own, never cut: it is copied.
		fmt.Println("homewend pair " + shellWord(said))
		return exitOK
	}
	p, err := remote.ReadPairing(words[0])
	if err != nil {
		return newPrinter(false).fail(err)
	}
	if *host != "" {
		p.Hosts = append([]string{*host}, p.Hosts...)
	}
	lib, err := engine.PairWith(ctx, p, *name)
	if err != nil {
		return newPrinter(false).fail(err)
	}
	l := lookFor(os.Stdout)
	fmt.Println(l.done(fmt.Sprintf(text["paired"], lib.Name, lib.Profile), ""))
	fmt.Println()
	after := fmt.Sprintf(text["after pair"], shellWord(lib.Name))
	if only, _ := engine.OnlyRemote(); only != "" {
		after = text["after pair only"]
	}
	fmt.Println(l.hint(after))
	return exitOK
}

// importTo sends the folder's photos to a library on another computer.
func importTo(w importWords, args []string) int {
	lib, err := engine.RemoteLibrary(w.to)
	if err != nil {
		return newPrinter(w.json).fail(err)
	}
	ctx, stop := interrupted()
	defer stop()
	to := remote.New(lib)
	defer to.Close()
	// Asked before the folder is read: a library not open is said now.
	if err := to.Hello(ctx); err != nil {
		return newPrinter(w.json).fail(err)
	}
	how := engine.SendOptions{Choice: w.choice(), DryRun: w.dryRun}
	var got engine.SendResult
	var out *printer
	if !w.json && coloured(os.Stdout) && term.IsTerminal(int(os.Stdin.Fd())) {
		got, err = watchSending(func(emit progress.Func) (engine.SendResult, error) {
			return engine.Send(ctx, w.dir, to, how, emit)
		}, stop)
		out = begin(args)
	} else {
		out = begin(args)
		w.sayCard(out)
		got, err = engine.Send(ctx, w.dir, to, how, out.event)
	}
	defer out.close()
	if err != nil {
		return out.fail(err)
	}
	if w.json {
		out.line("sent", got, "")
	} else {
		last := fmt.Sprintf(w.words("result sent"), mediaCount(got.Sent-got.Videos, got.Videos), size(got.Bytes), lib.Name)
		if n := len(got.Refused) + got.RefusedMore; n > 0 {
			names := strings.Join(got.Refused, ", ")
			if got.RefusedMore > 0 {
				names += " " + fmt.Sprintf(text["names more"], got.RefusedMore)
			}
			out.say(out.out.failed(fmt.Sprintf("%d ", n), fmt.Sprintf(text["row refused"], names)))
		}
		albums := ""
		if got.Albums > 0 {
			albums = counted(got.Albums, "albums")
		}
		sayImport(out, w, summary{Counts: got.Counts, copied: got.Sent, carried: albums, last: last})
	}
	if len(got.Refused) > 0 || got.Unreadable > 0 {
		return exitIncomplete
	}
	return exitOK
}

// sendScreen is the screen of photos on their way to another computer: the
// three steps, the files travelling now, and what the library did not take.
type sendScreen struct {
	out    look
	title  string
	frame  int
	width  int
	ended  bool
	cancel func()
	seen   *sendSeen
}

// sendSeen is what the run said last. It is drawn at each frame, not at each
// event: files read in a run before go by faster than a terminal draws.
type sendSeen struct {
	mu                 sync.Mutex
	read, hash         progress.Event
	found, sent, keep  progress.Event
	asked              bool // the library answered what it lacks
	moved              int64
	away               bool
	flying, notes      []string
	hashPace, sendPace pace
}

// keptNotes is how many files not taken stay on the screen: the summary
// names them all.
const keptNotes = 4

func (s *sendSeen) event(e progress.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch e.Stage {
	case progress.Read, progress.Catalog:
		s.read = e
	case progress.Hash:
		s.hash = e
		s.hashPace.see(time.Now(), e.Done)
	case progress.Found:
		s.found, s.asked, s.away = e, true, false
	case progress.Sending:
		s.flying = append(s.flying, e.Name)
	case progress.Moved:
		s.moved, s.away = e.Done, false
		s.sendPace.see(time.Now(), e.Done)
	case progress.Sent:
		s.moved, s.away, s.sent = e.Done, false, e
		if i := slices.Index(s.flying, e.Name); i >= 0 {
			s.flying = slices.Delete(s.flying, i, i+1)
		}
		if e.Note != "" {
			s.notes = append(s.notes, e.Name+": "+e.Note)
			s.notes = s.notes[max(0, len(s.notes)-keptNotes):]
		}
	case progress.Keep:
		s.keep, s.away = e, false
	case progress.Away:
		s.away = true
	}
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
		s.width = msg.Width
	case tea.KeyPressMsg:
		// The run is told, and ends the screen once it has stopped.
		if k := msg.String(); k == "q" || k == "ctrl+c" {
			s.cancel()
		}
	case sendTick:
		s.frame++
		return s, s.tick()
	case sendEnded:
		s.ended = true
		return s, tea.Quit
	}
	return s, nil
}

func (s *sendScreen) View() tea.View {
	if s.ended {
		return tea.NewView("")
	}
	v := tea.NewView(strings.Join(s.lines(), "\n"))
	v.AltScreen = true
	return v
}

func (s *sendScreen) lines() []string {
	d := s.seen
	d.mu.Lock()
	defer d.mu.Unlock()
	l := s.out
	spin := l.paint(frames[s.frame%len(frames)], accentColour, false)
	going := func(said string, done float64, details string) string {
		return spin + " " + l.marked(said, nil) + "  " + l.bar(done) + "  " + l.paint(details, mutedColour, false)
	}
	later := func(said string) string { return "  " + l.paint(said, faintColour, false) }
	of := func(e progress.Event) string { return fmt.Sprintf("%d of %d", e.N, e.Of) }

	lines := []string{l.header(s.title), ""}
	switch {
	case d.asked || d.hash.Of > 0 && d.hash.N == d.hash.Of && d.hash.Done >= d.hash.Total:
		lines = append(lines, l.done(text["step hash"], " · "+size(d.hash.Total)))
	case d.hash.Of > 0:
		lines = append(lines, going(text["step hash"], fraction(d.hash.Done, d.hash.Total), of(d.hash)+d.hashPace.said(d.hash.Done, d.hash.Total)))
	default:
		lines = append(lines, going(text["step hash"], 0, text["step dates"]))
	}
	switch {
	case d.asked:
		lines = append(lines, l.done(text["step ask"], " · "+unmarked(fmt.Sprintf(text["lacks"], d.found.N, d.found.Of))))
	case d.hash.Of > 0 && d.hash.N == d.hash.Of:
		lines = append(lines, spin+" "+text["step ask"])
	default:
		lines = append(lines, later(text["step ask"]))
	}
	if d.asked {
		n := progress.Event{N: d.sent.N, Of: d.found.N}
		lines = append(lines, going(text["step send"], fraction(d.moved, d.found.Total), of(n)+d.sendPace.said(d.moved, d.found.Total)))
	} else {
		lines = append(lines, later(text["step send"]))
	}
	if d.keep.Of > 0 {
		lines = append(lines, going(text["finishing"], fraction(int64(d.keep.N), int64(d.keep.Of)), fmt.Sprintf(text["finishing files"], d.keep.N, d.keep.Of)))
	}
	if len(d.flying) > 0 {
		lines = append(lines, "")
		for _, name := range d.flying {
			lines = append(lines, "    "+l.paint(name, mutedColour, false))
		}
	}
	if d.away {
		lines = append(lines, "", l.waiting(text["away"], ""))
	}
	if len(d.notes) > 0 {
		lines = append(lines, "")
		for _, n := range d.notes {
			lines = append(lines, l.step(signWarning, warnColour, n, ""))
		}
	}
	lines = append(lines, "", l.keys("q", text["stop key"]))
	if s.width > 0 {
		for i := range lines {
			lines[i] = ansi.Truncate(lines[i], s.width, "…")
		}
	}
	return lines
}

// watchSending runs send behind the screen, which ends with it. A screen
// that cannot be drawn does not stop the photos.
func watchSending(send func(progress.Func) (engine.SendResult, error), cancel func()) (engine.SendResult, error) {
	s := &sendScreen{out: lookFor(os.Stdout), title: typed(), cancel: cancel, seen: &sendSeen{}}
	screen := tea.NewProgram(s, tea.WithoutSignalHandler())
	drawn := make(chan struct{})
	go func() {
		defer close(drawn)
		screen.Run()
	}()
	got, err := send(s.seen.event)
	screen.Send(sendEnded{})
	<-drawn
	return got, err
}
