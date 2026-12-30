// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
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
		line := "homewend pair " + shellWord(said)
		if coloured(os.Stdout) {
			fmt.Println(copied(line))
			fmt.Println()
		}
		fmt.Println(text["pair text"])
		fmt.Println()
		// On a line of its own, never cut: it is copied.
		fmt.Println(line)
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

// copied puts line in the clipboard and says so: this computer's, or, where
// there is none, as over SSH, that of the terminal, which does not tell
// whether it took it.
func copied(line string) string {
	l := lookFor(os.Stdout)
	if !clipboard.Unsupported && clipboard.WriteAll(line) == nil {
		return l.done(text["pair copied"], "")
	}
	fmt.Print(ansi.SetSystemClipboard(line))
	return l.waiting(text["pair maybe copied"], "")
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
	watched := !w.json && coloured(os.Stdout) && term.IsTerminal(int(os.Stdin.Fd()))
	// Come back to a folder that went whole, one is told, and asked.
	last, before := engine.SentBefore(w.dir, lib)
	what := mediaCount(last.Photos, last.Videos)
	if last.Left > 0 {
		what = fmt.Sprintf(text["sent before left"], what, counted(last.Left, "pick files"))
	}
	when := fmt.Sprintf(text["sent before"], last.When.Local().Format("2 January 2006, 15:04"), lib.Name, what)
	if before && watched && !w.yes && !w.dryRun {
		at, err := choose(ctx, text["sent before ask"], when, []string{text["sent before no"], text["sent before yes"]})
		if err != nil {
			return newPrinter(false).fail(err)
		}
		if at == 0 {
			fmt.Println(lookFor(os.Stdout).stopped(text["nothing sent"], ""))
			return exitOK
		}
	}
	// With no one to ask, nothing is sent unless told so.
	unasked := !watched && !w.yes && !w.dryRun
	w.dryRun = w.dryRun || unasked
	how := engine.SendOptions{Asked: library.Asked{Choice: w.choice()}, DryRun: w.dryRun}
	var got engine.SendResult
	var out *printer
	if watched {
		got, err = watchSending(lib.Name, func(emit progress.Func, choose func(context.Context, engine.SendLook) (library.Asked, bool)) (engine.SendResult, error) {
			if !w.yes {
				how.Choose = choose
			}
			return engine.Send(ctx, w.dir, to, how, emit)
		}, stop)
		out = begin(args)
	} else {
		out = begin(args)
		w.sayCard(out)
		if before {
			out.line("sent_before", last, out.out.stopped(when, ""))
		}
		got, err = engine.Send(ctx, w.dir, to, how, out.event)
	}
	defer out.close()
	if err != nil {
		return out.fail(err)
	}
	if got.Declined {
		out.say(out.out.stopped(text["nothing sent"], ""))
		return exitOK
	}
	// All that was chosen is there: it is signed. Where nothing can be written, no harm: the photos
	// are compared at every run.
	if !w.dryRun && len(got.Refused)+got.Unreadable == 0 && got.WholePhotos+got.WholeVideos > 0 {
		left := 0
		for _, g := range got.LeftOut {
			left += g.Files
		}
		engine.SignFolder(w.dir, lib, got.WholePhotos, got.WholeVideos, left)
	}
	if w.json {
		kind := "sent"
		if w.dryRun {
			kind = "to_send"
		}
		out.line(kind, got, "")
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
		sayImport(out, w, summary{Counts: got.Counts, copied: got.Sent, years: got.Years, carried: albums, last: last})
		if unasked && (got.Sent > 0 || got.Told > 0) {
			out.say("")
			out.say(out.out.hint(text["say yes"]))
		}
	}
	if len(got.Refused) > 0 || got.Unreadable > 0 {
		return exitIncomplete
	}
	return exitOK
}
