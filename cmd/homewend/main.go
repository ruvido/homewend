// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command homewend is the command-line shell over the engine. It parses flags,
// calls one engine function, and prints what happened: text for a person, or
// with --json one JSON object per line for a program.
package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/color"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/dustin/go-humanize"
	"github.com/ruvido/homewend/internal/download"
	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/remote"
	"github.com/ruvido/homewend/internal/session"
	"github.com/ruvido/homewend/internal/takeout"
	"github.com/ruvido/homewend/internal/update"
	"github.com/ruvido/homewend/internal/web"
)

const (
	exitOK         = 0
	exitError      = 1
	exitIncomplete = 2
	exitSignIn     = 3
)

// version is set by the release build; a build from source says so.
var version = "dev"

// commands maps each subcommand to its shell. Every one has a help page,
// text["help <name>"].
var commands = map[string]func(args []string) int{
	"import":  importCommand,
	"login":   login,
	"logout":  logout,
	"pair":    pair,
	"status":  status,
	"takeout": takeoutCommand,
	"ui":      ui,
	"update":  updateProgram,
	"verify":  verify,
}

func main() {
	if len(os.Args) < 2 {
		// A double-click on the .exe: ask instead of showing help in a
		// window about to close. Typed at a shell, it gets the help.
		if doubleClicked() {
			os.Exit(guided())
		}
		cleanScreen(nil)
		showHelp(os.Stdout, text["usage"])
		os.Exit(exitOK)
	}
	name, args := os.Args[1], os.Args[2:]
	switch name {
	case "help", "-h", "--help":
		cleanScreen(args)
		os.Exit(help(args))
	case "version", "--version":
		fmt.Println(version)
		os.Exit(exitOK)
	}
	run, ok := commands[name]
	if !ok {
		failed(fmt.Sprintf(text["unknown command"], name), nil, text["unknown hint"])
		os.Exit(exitError)
	}
	code := run(args)
	if name != "update" {
		sayNewer()
	}
	os.Exit(code)
}

// typed is the command as the user typed it, to show and to repeat in a hint.
func typed() string {
	words := []string{"homewend"}
	for _, w := range os.Args[1:] {
		words = append(words, shellWord(w))
	}
	return strings.Join(words, " ")
}

// shellWord is w as it must be typed: in single quotes when it holds
// anything a shell would read, so a pasted hint does what it says.
func shellWord(w string) string {
	if !strings.ContainsAny(w, " \t\n$`\"'\\!*?;&|<>(){}[]#~") {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}

// sayNewer ends a command with a hint when a newer release is out. Only for
// a person: a script is told nothing, and GitHub is not asked on its behalf.
func sayNewer() {
	if !term.IsTerminal(int(os.Stderr.Fd())) {
		return
	}
	if newer := update.Newer(context.Background(), version); newer != "" {
		fmt.Fprintln(os.Stderr, "\n"+lookFor(os.Stderr).hint(fmt.Sprintf(text["newer"], newer)))
	}
}

// begin clears the screen and shows the command as typed, for a person at a
// terminal: what it says is then the one thing to look at. A script, or
// anyone asking for JSON, gets nothing of it.
func begin(args []string) *printer {
	asJSON := slices.Contains(args, "--json") || slices.Contains(args, "-json")
	cleanScreen(args)
	if !asJSON {
		// Before the live line starts: what is printed through it before it
		// runs is lost.
		fmt.Println(lookFor(os.Stdout).header(typed()))
		fmt.Println()
	}
	return newPrinter(asJSON)
}

// cleanScreen starts at the top of an empty screen, in a terminal.
func cleanScreen(args []string) {
	if !term.IsTerminal(int(os.Stdout.Fd())) || slices.Contains(args, "--json") || slices.Contains(args, "-json") {
		return
	}
	fmt.Print(ansi.CursorHomePosition + ansi.EraseEntireScreen)
}

// help prints the overview, or the page of one command.
func help(args []string) int {
	if len(args) == 0 {
		showHelp(os.Stdout, text["usage"])
		return exitOK
	}
	if _, ok := commands[args[0]]; !ok {
		failed(fmt.Sprintf(text["unknown command"], args[0]), nil, text["unknown hint"])
		return exitError
	}
	showHelp(os.Stdout, text["help "+args[0]])
	return exitOK
}

// showHelp prints a help page: as it is written for a program, its parts
// told apart for a person at a terminal.
func showHelp(out *os.File, page string) {
	if coloured(out) {
		page = dressed(lookFor(out), page) + "\n"
	}
	fmt.Fprintln(out, page)
}

// dressed draws a help page by the shape of each line: the name bold, a
// section heading as a heading, what to type bold, the rest as it is. The
// pages are plain text in the strings table, so a page written like the
// others is drawn like the others.
func dressed(l look, page string) string {
	lines := strings.Split(page, "\n")
	section := ""
	for i, line := range lines {
		indented := strings.HasPrefix(line, "  ")
		switch {
		case i == 0:
			name, what, _ := strings.Cut(line, " — ")
			lines[i] = l.paint(name, nil, true) + "  " + l.paint(what, mutedColour, false)
		case line == "":
		case !indented && strings.HasSuffix(line, ":"):
			section = line
			lines[i] = l.heading(strings.TrimSuffix(line, ":"))
		case !indented && strings.HasPrefix(line, "https://"):
			lines[i] = l.paint(line, faintColour, false)
		case !indented:
			section = ""
			if before, cmd, ok := strings.Cut(line, ": "); ok && strings.HasPrefix(cmd, "homewend ") {
				lines[i] = before + ": " + l.paint(cmd, nil, true)
			}
		case section == "Commands:" || section == "Flags:":
			// A term, a gap, what it means; a line that carries on has no term.
			word, meaning, found := strings.Cut(line[2:], "  ")
			if found && !strings.HasPrefix(line, "   ") {
				lines[i] = "  " + l.paint(word, nil, true) + "  " + l.paint(meaning, mutedColour, false)
			} else {
				lines[i] = l.paint(line, mutedColour, false)
			}
		default:
			lines[i] = l.paint(line, nil, true)
		}
	}
	return strings.Join(lines, "\n")
}

func newFlags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ExitOnError)
	flags.Usage = func() { showHelp(os.Stderr, text["help "+name]) }
	return flags
}

// interrupted is the context of a command, done on Ctrl-C.
func interrupted() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func login(args []string) int {
	flags := newFlags("login")
	accountFlag := flags.String("account", "", "the account to sign in to again, by address")
	another := flags.Bool("new", false, "sign in to another account")
	fallback := flags.Bool("fallback", false, "sign in on Google Takeout's page, in a full window")
	asJSON := flags.Bool("json", false, "one JSON object per line")
	flags.Parse(args)
	out := begin(args)
	defer out.close()
	ctx, stop := interrupted()
	defer stop()

	// The account signed in to: the one named, the only one there is, or a
	// new one when there is none or another was asked for.
	id := ""
	if !*another {
		a, err := pickAccount(ctx, *accountFlag, *asJSON)
		switch {
		case err == nil:
			id = a.ID
		case !errors.Is(err, engine.ErrNotSignedIn):
			return out.fail(err)
		}
	}
	fresh := id == ""
	if fresh {
		var err error
		if id, err = engine.NextAccount(); err != nil {
			return out.fail(err)
		}
	}
	sess, err := engine.AccountSession(id)
	if err != nil {
		return out.fail(err)
	}
	signIn := engine.Login
	if *fallback {
		signIn = engine.LoginAtTakeout
	}
	_, already, err := signIn(ctx, sess, out.event)
	if err != nil {
		return out.fail(err)
	}
	a, err := engine.Adopt(id)
	if err != nil {
		return out.fail(err)
	}
	out.now(going{})
	said := map[bool]string{false: "signed in", true: "already"}[already]
	if a.Email != "" {
		said = fmt.Sprintf(text[said+" as"], a.Email)
	} else {
		said = text[said]
	}
	out.line("signed_in", a, out.out.done(said, ""))
	if already {
		return exitOK
	}
	// A new account's photos go in the profile named after its address: a
	// question here would stand between the user and the first takeout.
	if fresh {
		if err := engine.SetProfile(a.ID, a.Profile); err != nil {
			return out.fail(err)
		}
		out.say(out.out.done(fmt.Sprintf(text["profile is"], a.Profile), ""))
	}
	year := time.Now().Year() - 1
	out.say("")
	out.say(out.out.hint(fmt.Sprintf(text["after login"], year, year)))
	return exitOK
}

func logout(args []string) int {
	flags := newFlags("logout")
	accountFlag := flags.String("account", "", "the account to sign out of, by address")
	flags.Parse(args)
	out := begin(args)
	defer out.close()
	ctx, stop := interrupted()
	defer stop()
	a, err := pickAccount(ctx, *accountFlag, false)
	if errors.Is(err, engine.ErrNotSignedIn) {
		out.say(out.out.stopped(text["was not signed"], ""))
		return exitOK
	}
	if err != nil {
		return out.fail(err)
	}
	if _, err := engine.Logout(a.Dir); err != nil {
		return out.fail(err)
	}
	out.say(out.out.done(fmt.Sprintf(text["signed out of"], a.Email), ""))
	return exitOK
}

// pickAccount is the account a command works with: the one named, by address,
// the only one signed in, or, for a person, one chosen from a list. With none
// signed in it is engine.ErrNotSignedIn.
func pickAccount(ctx context.Context, given string, asJSON bool) (engine.AccountInfo, error) {
	all, err := engine.Accounts()
	if err != nil {
		return engine.AccountInfo{}, err
	}
	var signed []engine.AccountInfo
	for _, a := range all {
		if a.Email != "" {
			signed = append(signed, a)
		}
	}
	if given != "" {
		for _, a := range signed {
			if a.Email == given || a.ID == given {
				return a, nil
			}
		}
		return engine.AccountInfo{}, fmt.Errorf("%w: %s", errNoSuchAccount, given)
	}
	switch {
	case len(signed) == 0:
		return engine.AccountInfo{}, engine.ErrNotSignedIn
	case len(signed) == 1:
		return signed[0], nil
	case !interactive(asJSON):
		return engine.AccountInfo{}, errWhichAccount
	}
	var names []string
	for _, a := range signed {
		names = append(names, a.Email)
	}
	at, err := choose(ctx, text["which account"], "", names)
	return signed[at], err
}

var (
	errNoSuchAccount = errors.New("no account signed in with that address")
	errWhichAccount  = errors.New("more than one account is signed in")
)

// pickProfile is the profile of a command's photos: the one named, the one
// the engine goes to unasked, or, for a person, one chosen from a list.
func pickProfile(ctx context.Context, given string, asJSON bool) (string, error) {
	if given != "" {
		return given, nil
	}
	accounts, err := engine.Accounts()
	if err != nil {
		return "", err
	}
	s, err := engine.LoadSettings()
	if err != nil {
		return "", err
	}
	names, first := engine.ProfileNames(accounts, s)
	switch {
	case first != "":
		return first, nil
	case len(names) == 0:
		return "", errNoProfile
	case !interactive(asJSON):
		return "", errWhichProfile
	}
	at, err := choose(ctx, text["which profile"], "", names)
	return names[at], err
}

var (
	errNoProfile    = errors.New("there is no profile yet")
	errWhichProfile = errors.New("there is more than one profile")
)

func status(args []string) int {
	flags := newFlags("status")
	asJSON := flags.Bool("json", false, "one JSON object")
	flags.Parse(args)
	out := begin(args)
	defer out.close()
	accounts, err := engine.Accounts()
	if err != nil {
		return out.fail(err)
	}
	library, err := engine.DefaultLibrary()
	if err != nil {
		return out.fail(err)
	}
	out.now(going{said: text["checking"], bar: -1})
	type state struct {
		engine.AccountInfo
		engine.State
	}
	var states []state
	for _, a := range accounts {
		if a.Email == "" {
			continue
		}
		sess, err := engine.AccountSession(a.ID)
		if err != nil {
			return out.fail(err)
		}
		st, err := engine.Now(sess)
		if err != nil {
			return out.fail(err)
		}
		states = append(states, state{a, st})
	}
	out.now(going{})
	newer := update.Newer(context.Background(), version)
	if *asJSON {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"accounts": states, "library": library, "version": version, "newer": newer})
		return exitOK
	}
	l := out.out
	none := func(name, said string) string { return l.field(name, signStopped, mutedColour, said, "") }
	if len(states) == 0 {
		out.say(none(text["field google"], text["not signed in"]))
	}
	for _, st := range states {
		if st.SignedIn {
			out.say(l.field(text["field google"], signDone, okColour, st.Email, " · "+st.Profile))
		} else {
			out.say(l.field(text["field google"], signStopped, mutedColour, st.Email, text["sign-in expired"]))
		}
		switch e := st.Export; {
		case e == nil:
			out.say(none(text["field takeout"], text["not requested"]))
		default:
			details := fmt.Sprintf(text["export of"], e.ID, e.Status)
			switch e.Status {
			case engine.Ready:
				out.say(l.field(text["field takeout"], signDone, okColour, what(e.Year), " · "+details))
			case engine.Expired:
				out.say(l.field(text["field takeout"], signStopped, mutedColour, what(e.Year), " · "+details))
			default:
				out.say(l.field(text["field takeout"], signWaiting, warnColour, what(e.Year), " · "+details))
			}
		}
	}
	if library != "" {
		out.say(l.field(text["field library"], "", nil, library, ""))
	} else {
		out.say(none(text["field library"], text["not chosen"]))
	}
	if newer != "" {
		out.say(l.field(text["field version"], signWarning, warnColour, version, fmt.Sprintf(text["available"], newer)))
	} else {
		out.say(l.field(text["field version"], "", nil, version, text["latest"]))
	}
	if len(states) == 0 {
		out.say("")
		out.say(l.hint(text["status start"]))
	}
	return exitOK
}

// what names the photos of a year, or all of them.
func what(year int) string {
	if year != 0 {
		return fmt.Sprintf(text["photos of"], year)
	}
	return text["all photos"]
}

// interactive is whether a person can be asked: not with --json, and not when
// the input is not a terminal.
func interactive(asJSON bool) bool { return !asJSON && term.IsTerminal(int(os.Stdin.Fd())) }

func takeoutCommand(args []string) int {
	flags := newFlags("takeout")
	accountFlag := flags.String("account", "", "the account, by address, when there are several")
	profileFlag := flags.String("profile", "", "whose photos: the library's folder they go in")
	list := flags.Bool("list", false, "list the exports on Google Takeout")
	libraryDir := flags.String("library", "", "where the photos go, for this run")
	exportID := flags.String("export", "", "this export, by its id")
	fresh := flags.Bool("new", false, "ask Google for a new export even if there is one")
	yes := flags.Bool("yes", false, "answer yes to every question")
	asJSON := flags.Bool("json", false, "one JSON object per line")
	// The year may come before the flags or after them.
	flags.Parse(args)
	year := 0
	if rest := flags.Args(); len(rest) > 0 {
		y, err := strconv.Atoi(rest[0])
		if err != nil || len(rest[0]) != 4 {
			return failed(fmt.Sprintf(text["not a year"], rest[0]), nil, fmt.Sprintf(text["year hint"], time.Now().Year()-1))
		}
		year = y
		flags.Parse(rest[1:])
	}
	if *list {
		return takeoutList(args, *accountFlag, *asJSON)
	}

	ctx, stop := interrupted()
	defer stop()
	a, err := pickAccount(ctx, *accountFlag, *asJSON)
	if err != nil {
		return newPrinter(*asJSON).fail(err)
	}
	profile := a.Profile
	if *profileFlag != "" {
		profile = *profileFlag
		// Said before Google is asked anything, not after its questions.
		if err := engine.CheckProfile(profile); err != nil {
			return newPrinter(*asJSON).fail(err)
		}
	}
	dir, code := libraryFor(ctx, *libraryDir, *asJSON, fmt.Sprintf(text["no library hint"], typed()))
	if dir == "" {
		return code
	}
	out := begin(args)
	defer func() { out.close() }()
	out.what = what(year)
	sess, err := engine.AccountSession(a.ID)
	if err != nil {
		return out.fail(err)
	}
	if _, _, err := engine.Login(ctx, sess, out.event); err != nil {
		return out.fail(err)
	}
	out.signedIn = true
	// Reading Takeout's list of exports takes seconds: say so, until there
	// is something to show.
	looking := going{said: fmt.Sprintf(text["looking"], out.what), bar: -1}
	out.now(looking)

	g := engine.Get{Year: year, Library: dir, Takeout: *exportID, New: *fresh, Profile: profile}
	var found *engine.Found
	if !g.New {
		if found, err = g.Existing(sess); err != nil {
			return out.fail(err)
		}
	}
	// A person is asked first: before Google is asked for a new export, which
	// takes it hours, and when one is already there, which may not be the one
	// they want. A script meant it; so did whoever named the export, and a
	// library that has begun one carries on.
	if interactive(*asJSON) && !*yes && !*fresh && (found == nil || g.Takeout == "" && !found.Started) {
		out.close()
		if found == nil {
			at, err := choose(ctx, fmt.Sprintf(text["ask new"], out.what), "", []string{text["yes"], text["no"]})
			if err != nil {
				return newPrinter(*asJSON).fail(err)
			}
			if at != 0 {
				fmt.Println(lookFor(os.Stdout).stopped(text["not asked"], ""))
				return exitOK
			}
		} else {
			detail := fmt.Sprintf(text["have one meta"], found.ID, found.Created.Local().Format("2 Jan 15:04"), size(found.Bytes)) + string(found.Status)
			at, err := choose(ctx, fmt.Sprintf(text["have one"], out.what), detail, []string{text["download it"], text["ask for new"]})
			if err != nil {
				return newPrinter(*asJSON).fail(err)
			}
			if g.New = at == 1; g.New {
				found = nil
			}
		}
		what := out.what
		out = newPrinter(*asJSON)
		out.what, out.signedIn = what, true
	}
	// The run, as a table: whose photos, which, and where they go. What
	// follows says what happens, not again what it happens to.
	out.now(going{})
	details := ""
	if found != nil {
		details = fmt.Sprintf(text["export details"], found.ID, len(found.Parts), size(found.Bytes))
		out.shown = found.Job
	}
	home, _ := os.UserHomeDir()
	out.say(out.out.param(text["field google"], a.Email, ""))
	out.say(out.out.param(text["field takeout"], unmarked(out.what), details))
	// Where the photos go: a takeout begun stays in the profile it began in.
	if found != nil {
		profile = found.Profile
	}
	out.say(out.out.param(text["field library"], tilde(filepath.Join(dir, profile), home), ""))
	out.say("")
	// The run reads Takeout's list again before it asks or downloads, for
	// seconds: the spinner starts now, not when that is over.
	if found == nil {
		out.asked = time.Now()
		out.now(going{said: text["asking"], bar: -1, since: out.asked, below: text["asking hint"]})
	} else {
		out.now(looking)
	}
	result, err := g.Run(ctx, sess, out.event)
	if err != nil {
		return out.fail(err)
	}
	out.now(going{})
	out.sorted(result.Organized)
	return out.checked(result.Verification, dir, year)
}

// libraryFor is the library folder of this run: the one given, or the one
// chosen once, or one asked now and kept. "" with the exit code when there is
// none and no one to ask, hint saying how to choose one.
func libraryFor(ctx context.Context, given string, asJSON bool, hint string) (string, int) {
	if given != "" {
		return given, exitOK
	}
	// The library kept from before: there, or said away.
	if kept, err := engine.LibraryHere(); err == nil {
		return kept, exitOK
	} else if !errors.Is(err, engine.ErrNoLibrary) {
		return "", newPrinter(asJSON).fail(err)
	}
	if !interactive(asJSON) {
		return "", failed(text["no library"], nil, hint)
	}
	home, _ := os.UserHomeDir()
	place, err := engine.PlaceFor("")
	if err != nil {
		return "", newPrinter(asJSON).fail(err)
	}
	proposed := place.Dir
	cleanScreen(nil)
	fmt.Println(lookFor(os.Stdout).header(typed()))
	fmt.Println()
	answer, err := field(ctx, text["ask library"], text["ask library meta"], tilde(proposed, home))
	if err != nil {
		return "", newPrinter(asJSON).fail(err)
	}
	if strings.HasPrefix(answer, "~/") {
		answer = filepath.Join(home, answer[2:])
	}
	if answer == "" {
		answer = proposed
	}
	dir, err := engine.ChooseLibrary(answer)
	if err != nil {
		return "", newPrinter(asJSON).fail(err)
	}
	return dir, exitOK
}

// tilde writes path under home with ~, as a person types it.
func tilde(path, home string) string {
	if rel, err := filepath.Rel(home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + rel
	}
	return path
}

// takeoutList lists the exports on Google Takeout.
func takeoutList(args []string, account string, asJSON bool) int {
	ctx, stop := interrupted()
	defer stop()
	a, err := pickAccount(ctx, account, asJSON)
	if err != nil {
		return newPrinter(asJSON).fail(err)
	}
	out := begin(args)
	defer out.close()
	sess, err := engine.AccountSession(a.ID)
	if err != nil {
		return out.fail(err)
	}
	if _, _, err := engine.Login(ctx, sess, out.event); err != nil {
		return out.fail(err)
	}
	list, err := engine.Takeouts(sess)
	out.now(going{})
	if err != nil {
		return out.fail(err)
	}
	if asJSON {
		for _, t := range list {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"takeout": t})
		}
		return exitOK
	}
	l, account := out.out, engine.Account(sess)
	if len(list) == 0 {
		out.say(l.summary(fmt.Sprintf(text["list none"], account)))
		out.say("")
		out.say(l.hint(fmt.Sprintf(text["list none hint"], time.Now().Year()-1)))
		return exitOK
	}
	out.say(l.marked(fmt.Sprintf(text["list title"], account), nil))
	out.say("")
	out.say(l.paint(text["list head"], faintColour, false))
	ready := ""
	for _, t := range list {
		holds := text["list unknown"]
		switch {
		case t.Known && t.Year != 0:
			holds = strconv.Itoa(t.Year)
		case t.Known:
			holds = text["list all"]
		}
		until := ""
		if !t.Expires.IsZero() {
			until = t.Expires.Local().Format("2 Jan")
		}
		row := fmt.Sprintf(text["list row"], t.ID, t.Created.Local().Format("2 Jan 15:04"), size(t.Bytes), len(t.Parts), t.Status, until, holds)
		switch t.Status {
		case engine.Ready:
			// Only the state is coloured, and only because it tells this
			// export apart from the others.
			s := string(t.Status)
			i := strings.Index(row, s)
			row = row[:i] + l.paint(s, okColour, false) + row[i+len(s):]
			if ready == "" && t.Known {
				ready = map[bool]string{true: " " + holds, false: ""}[t.Year != 0]
			}
		case engine.Expired:
			row = l.paint(row, faintColour, false)
		}
		out.say(row)
	}
	if ready != "" {
		out.say("")
		out.say(l.hint(fmt.Sprintf(text["list ready"], ready)))
	}
	return exitOK
}

func verify(args []string) int {
	flags := newFlags("verify")
	exportID := flags.String("export", "", "the export to count against, by its id")
	flags.Bool("json", false, "one JSON object per line")
	flags.Parse(args)
	dir := flags.Arg(0)
	if dir == "" {
		kept, err := engine.DefaultLibrary()
		if err != nil || kept == "" {
			return failed(text["no library"], nil, text["no library verify"])
		}
		dir = kept
	}
	out := begin(args)
	defer out.close()
	v, err := engine.Verify(dir, *exportID)
	if err != nil {
		return out.fail(err)
	}
	if out.json {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"verification": v})
	} else {
		for _, y := range v.Years {
			out.say("  " + out.out.paint(y.Year, mutedColour, false) + "   " + fmt.Sprintf("%d of %d", y.Present, y.Declared))
		}
		out.say("")
		if v.Complete() {
			out.say(out.out.result(fmt.Sprintf(text["result verify"], v.Present, dir)))
		} else {
			out.missing(v, "homewend takeout")
		}
	}
	if !v.Complete() {
		return exitIncomplete
	}
	return exitOK
}

// importCommand brings a card or a folder into the library, or with
// --dry-run tells what it would bring.
func importCommand(args []string) int {
	w := importArgs(args)
	if w.to == "" {
		// Not told, it is an import into this computer's library, which says
		// what is wrong with its settings itself.
		w.to, _ = engine.OnlyRemote()
	}
	if w.dir == "" {
		card, code := findCard(w)
		if code != exitOK {
			return code
		}
		w.dir, w.card = card.Path, true
	}
	if w.zips != nil {
		if w.to != "" {
			return w.failed(text["to no zips"], text["to no zips hint"])
		}
		return importTakeout(w, args)
	}
	dir := w.dir
	if w.more {
		return w.failed(text["import one folder"], text["one folder hint"])
	}
	if w.to != "" && (w.link || len(w.dates)+len(w.from)+len(w.bringBack) > 0 || w.profile != "") {
		return w.failed(text["to alone"], text["to alone hint"])
	}
	if info, err := os.Stat(dir); err != nil {
		// A photo's name typed where the folder goes: one deleted, to bring
		// back, as the window names it.
		if library.IsMedia(dir) {
			return w.failed(fmt.Sprintf(text["import not found"], dir), fmt.Sprintf(text["import not found photo"], dir))
		}
		return w.failed(fmt.Sprintf(text["import not found"], dir))
	} else if !info.IsDir() {
		return w.failed(fmt.Sprintf(text["import not a folder"], dir))
	} else if _, err := os.ReadDir(dir); err != nil {
		return w.failed(fmt.Sprintf(text["import cannot read"], dir))
	}
	if w.to != "" {
		return importTo(w, args)
	}
	if !w.dryRun {
		return importCopy(w, args)
	}
	out := begin(args)
	defer out.close()
	w.sayCard(out)
	redates, err := w.dates.redates()
	if err != nil {
		return out.fail(err)
	}
	// Whose import it would be, when that is known without asking: what is
	// in another library is new to this one.
	profile := w.profile
	if profile == "" {
		profile, _ = pickProfile(context.Background(), "", true)
	}
	ctx, stop := interrupted()
	defer stop()
	plan, err := engine.PlanImport(ctx, dir, library.PlanOptions{Asked: w.asked(redates), Profile: profile}, out.event)
	if err != nil {
		return out.fail(err)
	}
	if out.json {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"import": plan, "dir": dir})
		return exitOK
	}
	sayImport(out, w, summary{Counts: plan.Counts, copied: plan.Photos + plan.Videos, years: plan.Years, carried: carried(plan), groups: plan.Groups,
		others: plan.Others, othersMore: plan.OthersMore, otherFiles: plan.OtherFiles,
		last: fmt.Sprintf(text["result import"], mediaCount(plan.Photos, plan.Videos), size(plan.Bytes))})
	return exitOK
}

// importArgs reads import's words: the folder, whether --dry-run was given,
// and whether more than one folder was, or a takeout's zips. The flags may
// come before the folder or after it: Go's parser stops at the first word
// that is not a flag, so what follows each word is parsed again.
func importArgs(args []string) importWords {
	flags := newFlags("import")
	dry := flags.Bool("dry-run", false, "only tell what would happen")
	link := flags.Bool("link", false, "a second name on the library's disk instead of a copy")
	var back listFlags
	flags.Var(&back, "bring-back", "NAMES: photos deleted from the library brought in again; alone, all")
	profile := flags.String("profile", "", "whose photos: the library's folder they go in")
	to := flags.String("to", "", "LIBRARY: a library on another computer (homewend pair)")
	asJSON := flags.Bool("json", false, "one JSON object per line")
	yes := flags.Bool("yes", false, "send without asking, for scripts")
	var dates, include, from listFlags
	flags.Var(&dates, "date", "NAMES=WHEN: the right date of photos whose camera had it wrong")
	flags.Var(&include, "include", "FOLDER: a folder that stays out by itself (a project, no camera data) brought in")
	flags.Var(&from, "dates-from", "FOLDER=SOURCE: where a folder's photos with no camera's date take theirs from")
	var words []string
	for rest := bareBringBack(args); ; rest = flags.Args()[1:] {
		flags.Parse(rest)
		if flags.NArg() == 0 {
			break
		}
		words = append(words, flags.Arg(0))
	}
	w := importWords{to: *to, dryRun: *dry, link: *link, profile: *profile, json: *asJSON, yes: *yes, dates: dates, include: include, from: from, bringBack: back}
	if len(words) > 0 {
		w.dir, w.more = words[0], len(words) > 1
	}
	// A takeout downloaded by hand is its zips, and the videos it gave bare.
	if slices.ContainsFunc(words, func(p string) bool { return strings.EqualFold(filepath.Ext(p), ".zip") }) {
		w.zips = words
	}
	return w
}

// bareBringBack gives an empty value, all as asked reads it, to a
// --bring-back with no names after it: nothing, another option, or the
// folder to import.
func bareBringBack(args []string) []string {
	var out []string
	for i, a := range args {
		out = append(out, a)
		if a != "--bring-back" && a != "-bring-back" {
			continue
		}
		if i+1 == len(args) || strings.HasPrefix(args[i+1], "-") || isFolder(args[i+1]) {
			out = append(out, "")
		}
	}
	return out
}

// isFolder is whether p is a folder there.
func isFolder(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// listFlags are a flag given again and again: each --date, "NAMES=WHEN" as
// typed; each --include.
type listFlags []string

func (d *listFlags) String() string     { return strings.Join(*d, " ") }
func (d *listFlags) Set(v string) error { *d = append(*d, v); return nil }

// redates reads each --date: names separated by commas, an equals sign,
// and a date with or without its time, as the camera's clock reads it.
func (d listFlags) redates() ([]library.Redate, error) {
	var out []library.Redate
	for _, v := range d {
		names, when, ok := strings.Cut(v, "=")
		if !ok {
			return nil, fmt.Errorf("%w: %s", errBadDate, v)
		}
		var t time.Time
		var err error
		for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
			if t, err = time.Parse(layout, strings.TrimSpace(when)); err == nil {
				break
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %s", errBadDate, v)
		}
		r := library.Redate{When: t, Names: commaList(names)}
		if len(r.Names) == 0 {
			return nil, fmt.Errorf("%w: %s", errBadDate, v)
		}
		out = append(out, r)
	}
	return out, nil
}

// commaList is the names typed in v, split by commas.
func commaList(v string) []string {
	var out []string
	for _, name := range strings.Split(v, ",") {
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// errBadDate is a --date that does not read as NAMES=WHEN.
var errBadDate = errors.New("bad date")

// importWords is what import was told.
type importWords struct {
	// to is the library on another computer the photos go to, by its name;
	// "" is this computer's.
	to      string
	dir     string
	dryRun  bool
	link    bool
	profile string
	dates   listFlags
	include listFlags // group folders that stay out by themselves, brought in
	from    listFlags // where a group's undated photos take their dates from
	// bringBack are the photos deleted from the library to bring in again,
	// by name, or "all"; each --bring-back holds names split by commas
	bringBack listFlags
	card      bool // a card was found, no folder named
	json      bool
	yes       bool // no question asked: what is new is sent
	more      bool // more than one folder
	// zips are a takeout downloaded by hand, given instead of a folder:
	// its zips, and its videos too large for one
	zips []string
}

// asked is what the person said on the command line, as the engine hears
// it: the dates given, the groups included, the deleted brought back.
func (w importWords) asked(redates []library.Redate) library.Asked {
	var back []string
	for _, v := range w.bringBack {
		names := commaList(v)
		if len(names) == 0 { // --bring-back with no names
			names = []string{library.BringAllBack}
		}
		back = append(back, names...)
	}
	return library.Asked{Redates: redates, Choice: w.choice(), Dating: w.dating(), BringBack: back}
}

// dating is each --dates-from, "FOLDER=SOURCE": the folder named as
// --include's are.
func (w importWords) dating() map[string]string {
	from := map[string]string{}
	top := engine.TopName(w.dir)
	for _, v := range w.from {
		// The last sign: a folder's name may have one.
		i := max(strings.LastIndex(v, "="), 0)
		from[includeFolder(w.dir, top, v[:i])] = strings.TrimPrefix(v[i:], "=")
	}
	return from
}

// choice is the groups --include brings in besides those that come in by
// themselves; nil when none was named. A folder is named as the dry run
// says it, with / and from the folder imported.
func (w importWords) choice() *library.Choice {
	if len(w.include) == 0 {
		return nil
	}
	c := &library.Choice{}
	top := engine.TopName(w.dir)
	for _, f := range w.include {
		c.In = append(c.In, includeFolder(w.dir, top, f))
	}
	return c
}

// includeFolder is name as a group folder of dir: as the dry run writes it,
// or a path the shell completed, whole or from here, that leads into dir.
func includeFolder(dir, top, name string) string {
	clean := filepath.Clean(name)
	// The folder itself, as "." or by its own name, as the dry run writes
	// it — unless a folder inside has that name too.
	if _, inside := os.Stat(filepath.Join(dir, clean)); clean == "." || (clean == top && inside != nil) {
		return "."
	}
	// A path the shell completed is one that is there from here.
	if _, err := os.Stat(clean); err == nil || filepath.IsAbs(clean) {
		if rel, ok := library.Below(clean, dir); ok {
			return rel
		}
	}
	return strings.Trim(filepath.ToSlash(clean), "/")
}

// findCard is the card to import when no folder was named: the one in, or
// the one chosen among several.
func findCard(w importWords) (engine.Card, int) {
	cards := engine.Cards()
	switch {
	case len(cards) == 1:
		return cards[0], exitOK
	case len(cards) == 0:
		return engine.Card{}, w.failed(text["no card"], text["no card hint"])
	case !interactive(w.json):
		var names []string
		for _, c := range cards {
			names = append(names, shellWord(c.Path))
		}
		return engine.Card{}, w.failed(fmt.Sprintf(text["cards found"], strings.Join(names, ", ")), text["one folder hint"])
	}
	ctx, stop := interrupted()
	defer stop()
	var names []string
	for _, c := range cards {
		names = append(names, c.Path)
	}
	at, err := choose(ctx, text["which card"], "", names)
	if err != nil {
		return engine.Card{}, newPrinter(w.json).fail(err)
	}
	return cards[at], exitOK
}

// sayCard says which card was found, when no folder was named.
func (w importWords) sayCard(out *printer) {
	if w.card && !out.json {
		out.say("  " + fmt.Sprintf(text["card found"], shellWord(w.dir)))
		out.say("")
	}
}

// failed says what is wrong before anything starts: as a line of JSON when
// that was asked for, as printer.fail does.
func (w importWords) failed(said string, hints ...string) int {
	if w.json {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"error": said, "exit": exitError})
		return exitError
	}
	return failed(said, nil, hints...)
}

// importCopy brings the folder into the library.
func importCopy(w importWords, args []string) int {
	ctx, stop := interrupted()
	defer stop()
	profile, code := w.whose(ctx)
	if code != exitOK {
		return code
	}
	out := begin(args)
	defer out.close()
	w.sayCard(out)
	redates, err := w.dates.redates()
	if err != nil {
		return out.fail(err)
	}
	done, err := engine.Import(ctx, w.dir, profile, rand.Text(), library.ImportOptions{Asked: w.asked(redates), Link: w.link}, out.event)
	if err != nil {
		return out.fail(err)
	}
	if out.json {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"imported": done, "dir": w.dir})
		return exitOK
	}
	fresh := fmt.Sprintf(text["result imported"], counted(done.Placed, "brought"), size(done.Bytes), profile)
	if w.link {
		fresh = fmt.Sprintf(text["result linked"], counted(done.Placed, "brought"), profile)
	}
	sayImport(out, w, summary{Counts: done.Counts, copied: done.Placed, undated: done.Undated, last: fresh})
	return exitOK
}

// whose is the library and the profile an import goes in, said or asked;
// the exit code when there is none.
func (w importWords) whose(ctx context.Context) (string, int) {
	if _, code := libraryFor(ctx, "", w.json, text["no library ask"]); code != exitOK {
		return "", code
	}
	profile, err := pickProfile(ctx, w.profile, w.json)
	if errors.Is(err, errNoProfile) {
		// No Google account, no profile yet: a card needs no sign-in, only
		// a name for whose photos these are.
		return "", w.failed(text["import whose"], fmt.Sprintf(text["import whose hint"], typed()))
	}
	if err != nil {
		return "", newPrinter(w.json).fail(err)
	}
	return profile, exitOK
}

// importTakeout brings in the zips of a takeout downloaded by hand, and
// counts them against its manifest when one of them holds it.
func importTakeout(w importWords, args []string) int {
	// Nothing is known of what zips hold until they are unpacked.
	if w.dryRun {
		return w.failed(text["import zips dry run"])
	}
	// What a folder's copy is told has no meaning for a takeout's photos.
	if w.link || len(w.include) > 0 || len(w.dates) > 0 || len(w.from) > 0 || len(w.bringBack) > 0 {
		return w.failed(text["import zips flags"])
	}
	ctx, stop := interrupted()
	defer stop()
	profile, code := w.whose(ctx)
	if code != exitOK {
		return code
	}
	out := begin(args)
	defer out.close()
	result, err := engine.ImportTakeout(ctx, w.zips, profile, out.event)
	if err != nil {
		return out.fail(err)
	}
	out.now(going{})
	out.sorted(result.Organized)
	// No zip held the manifest: nothing to count against.
	if result.Verification.Declared == 0 {
		return exitOK
	}
	return out.checked(result.Verification, "", 0)
}

// summary is what sayImport says of a look or its copy: the counts, what
// is copied (with those brought back) and, a copy's, undated; a look's
// years, and what is not a photo, by name at the top of the card and in
// files; the last line when something comes in.
type summary struct {
	library.Counts
	copied     int
	undated    int
	years      []library.ImportYear
	others     []library.ImportOther
	othersMore int
	otherFiles int
	// What the photos bring from the app they were kept in, a look's.
	carried string
	// groups are the folders of a look: those with photos of no camera's
	// date say where these take one from.
	groups []library.ImportGroup
	last   string
}

// carried is what the photos a look brings carry from the app they were
// kept in: "448 hearts · 24 archived · 35 turned · 11 edited".
func carried(plan library.ImportPlan) string {
	var parts []string
	for _, c := range []struct {
		n   int
		key string
	}{{plan.Hearts, "hearts"}, {plan.Archived, "marked archived"}, {plan.Turned, "marked turned"}, {plan.Edited, "marked edited"}, {plan.Beside, "beside"}, {plan.Unapplied, "unapplied"}} {
		if c.n > 0 {
			parts = append(parts, counted(c.n, c.key))
		}
	}
	return strings.Join(parts, " · ")
}

// sayImport says a look (a dry run) or its copy one way for both, as a
// table a person reads at a glance: what is copied, what is skipped and
// why, and under a row what to do about it; then the last line.
func sayImport(out *printer, w importWords, s summary) {
	// The verbs in one column as wide as this run's longest, "skip" or
	// "skipped"; the counts right-aligned after them.
	wide := 0
	in := "copy"
	if w.link {
		in = "link"
	}
	for _, verb := range []string{in, "skip", "date", "keep"} {
		wide = max(wide, len(w.words("verb "+verb)))
	}
	const format = "%-*s %5v  %s"                         // the verb, the count, the reason
	under := "  " + fmt.Sprintf(format, wide, "", "", "") // below a row's reason
	row := func(verb string, n int, said string, colour color.Color) {
		if n > 0 {
			line := strings.TrimSpace(fmt.Sprintf(format, wide, w.words("verb "+verb), n, said))
			out.say("  " + out.out.paint(line, colour, false))
		}
	}
	note := func(said string) { out.say(under + out.out.paint(said, faintColour, false)) }
	// What is copied, new or brought back as asked, needs no reason; under
	// it, by year, and undated.
	row(in, s.copied, "", nil)
	for _, y := range s.years {
		year := y.Year
		if year == "" {
			year = text["import no date"]
		}
		note(fmt.Sprintf("%-7s %s", year, mediaCount(y.Photos, y.Videos)))
	}
	if s.undated > 0 {
		note(fmt.Sprintf(text["imported undated"], s.undated))
	}
	if s.carried != "" {
		note(fmt.Sprintf(text["row carried"], s.carried))
	}
	from := false
	for _, g := range s.groups {
		if g.Dating != nil && g.In {
			source, ok := text["dates "+g.Dating.From]
			if !ok {
				source = g.Dating.From
			}
			note(fmt.Sprintf(text["row undated"], cmp.Or(strings.TrimPrefix(g.Folder, "."), engine.TopName(w.dir)), g.Dating.Undated, source))
			from = true
		}
	}
	if from {
		note(text["dates hint"])
	}
	if s.Replaced > 0 {
		note(fmt.Sprintf(w.words("row replaced"), s.Replaced))
	}
	if n := len(s.MissingVideos); n > 0 {
		note(counted(n, "row missing"))
	}
	row("date", s.Redated, w.words("row redated"), nil)
	row("keep", s.Kept, fmt.Sprintf(text["row kept"], size(s.KeptBytes)), nil)
	row("skip", s.InLibrary, text["row already"], faintColour)
	row("skip", s.Twins, text["row twins"], faintColour)
	row("skip", s.Deleted, text["row deleted"], faintColour)
	if s.Deleted > 0 && w.to == "" {
		note(text["row deleted hint"])
	}
	top := engine.TopName(w.dir)
	for _, g := range s.LeftOut {
		folder := g.Folder
		if folder == "." {
			folder = top
		}
		why := text["group "+string(g.Kind)]
		if strings.Contains(why, "%s") {
			why = fmt.Sprintf(why, g.Mark)
		}
		row("skip", g.Files, folder+": "+why, faintColour)
	}
	// One left out by the person needs no word on how to bring it in.
	if slices.ContainsFunc(s.LeftOut, func(g library.OutGroup) bool { return !g.Kind.In() }) {
		note(text["group include"])
	}
	apps := map[string]bool{}
	for _, c := range s.Catalogs {
		if !apps[c.App] {
			note(fmt.Sprintf(text["row catalog"], c.App))
		}
		apps[c.App] = true
	}

	// What is not a photo or a video, by its name at the top of the card
	// or the folder: a person knows FFDB/ when they see it.
	if len(s.others) > 0 {
		var names []string
		for _, o := range s.others {
			names = append(names, o.Name)
		}
		said := strings.Join(names, ", ")
		if s.othersMore > 0 {
			said += " " + fmt.Sprintf(text["names more"], s.othersMore)
		}
		row("skip", s.otherFiles, fmt.Sprintf(text["row others"], said), faintColour)
	}
	row("skip", s.Unreadable, text["row unreadable"], warnColour)
	out.say("")
	// The last line: what comes in when something does, else the outcome's own.
	if s.Outcome == library.OutcomeNew {
		out.say(out.out.result(s.last))
		return
	}
	said := strings.NewReplacer("{n}", strconv.Itoa(s.Redated), "{dir}", w.dir).Replace(w.words("outcome " + string(s.Outcome)))
	// What happened as asked is said as done; what is to look at, as a
	// summary.
	switch s.Outcome {
	case library.OutcomeRedated, library.OutcomeDeleted, library.OutcomeKnown:
		out.say(out.out.result(said))
	default:
		out.say(out.out.summary(said))
	}
}

// words are key's words for this run: a dry run's are in the conditional,
// key+" dry", where the table has them.
func (w importWords) words(key string) string {
	if said, ok := text[key+" dry"]; ok && w.dryRun {
		return said
	}
	return text[key]
}

// counted is n of a thing, "1 photo" or "3 photos": key names the plural in
// the table, key+" one" the singular. Thousands have their comma, as in the
// window.
func counted(n int, key string) string {
	if n == 1 {
		return text[key+" one"]
	}
	return strings.Replace(text[key], "%d", humanize.Comma(int64(n)), 1)
}

// mediaCount is "3 photos · 1 video", leaving out what there is none of.
func mediaCount(photos, videos int) string {
	var parts []string
	if photos > 0 {
		parts = append(parts, counted(photos, "photos"))
	}
	if videos > 0 {
		parts = append(parts, counted(videos, "videos"))
	}
	return strings.Join(parts, " · ")
}

// updateProgram replaces the running homewend with the latest release.
func updateProgram(args []string) int {
	flags := newFlags("update")
	flags.Bool("json", false, "one JSON object per line")
	flags.Parse(args)
	out := begin(args)
	defer out.close()

	ctx, stop := interrupted()
	defer stop()
	latest, err := update.Latest(ctx)
	if err != nil {
		return out.fail(err)
	}
	if latest == version {
		out.line("version", version, out.out.result(fmt.Sprintf(text["up to date"], version)))
		return exitOK
	}
	program, err := update.Program()
	if err != nil {
		return out.fail(err)
	}
	start := time.Now()
	var got int64
	arriving := func(e progress.Event) {
		e.Name, got = latest, e.Total
		out.event(e)
	}
	if err := update.Install(ctx, program, arriving); err != nil {
		return out.fail(err)
	}
	out.now(going{})
	out.say(out.out.done(fmt.Sprintf(text["update got"], latest), fmt.Sprintf(text["downloaded in"], size(got), time.Since(start).Round(time.Second))))
	out.say(out.out.done(text["update sums"], ""))
	out.say("")
	out.line("version", latest, out.out.result(fmt.Sprintf(text["updated"], version, latest)))
	return exitOK
}

// sorted reports the photos placed; nothing when the export was already all
// in the library.
func (p *printer) sorted(o library.Organized) {
	if o.Placed == 0 && o.Skipped == 0 {
		return
	}
	took := time.Duration(0)
	if !p.sortStart.IsZero() {
		took = time.Since(p.sortStart).Round(time.Second)
	}
	p.line("organized", o, p.out.done(fmt.Sprintf(text["sorted"], o.Placed),
		fmt.Sprintf(text["sorted details"], took, o.Skipped, o.Undated, o.Linked+o.Copied)))
}

// checked reports the library against the export's list, and ends: where the
// photos are, or which are missing.
func (p *printer) checked(v library.Verification, dir string, year int) int {
	if p.json {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"verification": v})
	} else {
		said := fmt.Sprintf(text["checked"], v.Present, v.Declared)
		if v.Complete() {
			p.say(p.out.done(said, text["checked details"]))
			p.say("")
			p.say(p.out.result(fmt.Sprintf(text["result"], v.Present)))
		} else {
			p.say(p.out.failed(said, text["checked details"]))
			p.missing(v, typed())
		}
	}
	if !v.Complete() {
		return exitIncomplete
	}
	return exitOK
}

// missing names the files that are not there, and what brings them.
func (p *printer) missing(v library.Verification, again string) {
	p.say("")
	p.say(p.out.failure(fmt.Sprintf(text["missing"], len(v.Missing))))
	for _, name := range v.Missing {
		p.say(p.out.cause(name))
	}
	p.say("")
	p.say(p.out.hint(fmt.Sprintf(text["fetch them"], again)))
}

// failed says what went wrong, under the screen, and what to do about it.
func failed(said string, causes []string, hints ...string) int {
	l := lookFor(os.Stderr)
	fmt.Fprintln(os.Stderr, "\n"+l.failure(said))
	for _, c := range causes {
		fmt.Fprintln(os.Stderr, l.cause(c))
	}
	if len(hints) > 0 {
		fmt.Fprintln(os.Stderr)
	}
	for _, h := range hints {
		fmt.Fprintln(os.Stderr, l.hint(h))
	}
	return exitError
}

// fail ends a command on err: what went wrong, in words a person reads, and
// the command that puts it right.
func (p *printer) fail(err error) int {
	p.close()
	code, said, causes, hints := explain(err)
	if p.json {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"error": said, "exit": code})
		return code
	}
	if errors.Is(err, context.Canceled) {
		l := lookFor(os.Stdout)
		fmt.Println(l.stopped(text["stopped"], ""))
		fmt.Println()
		fmt.Println(l.hint(fmt.Sprintf(text["resume"], typed())))
		return code
	}
	failed(said, causes, hints...)
	return code
}

// explain turns err into what a person is told: what went wrong, the details
// under it, and what to do.
func explain(err error) (code int, said string, causes, hints []string) {
	again := typed()
	var space engine.NoSpaceError
	var notOffered *takeout.NotOfferedError
	var gone engine.LibraryGoneError
	var unknown library.UnknownNameError
	var ambiguous library.AmbiguousNameError
	var folderGone engine.FolderGoneError
	var unknownGroup library.UnknownGroupError
	var badDating library.BadDatingError
	switch {
	case errors.Is(err, remote.ErrBadPairing):
		return exitError, text["bad pairing"], nil, []string{text["bad pairing hint"]}
	case errors.Is(err, remote.ErrBadCode):
		return exitError, text["used pairing"], nil, []string{text["used pairing hint"]}
	case errors.Is(err, remote.ErrTooOld):
		return exitError, text["old library"], nil, []string{text["old library hint"]}
	case errors.Is(err, remote.ErrNotPaired):
		return exitSignIn, text["not paired"], nil, []string{text["used pairing hint"]}
	case errors.Is(err, remote.ErrNoSpace):
		return exitIncomplete, text["library full"], nil, []string{fmt.Sprintf(text["library full hint"], again)}
	case errors.As(err, new(remote.AwayError)):
		return exitIncomplete, text["library away"], []string{errors.Unwrap(err).Error()}, []string{fmt.Sprintf(text["library away hint"], again)}
	case errors.Is(err, engine.ErrNoSuchLibrary):
		return exitError, text["no such library"], nil, []string{text["used pairing hint"]}
	case errors.Is(err, web.ErrNotServing):
		return exitError, text["not serving"], nil, []string{text["not serving hint"]}
	case errors.As(err, &badDating):
		return exitError, fmt.Sprintf(text["bad dating"], badDating.From), nil, []string{text["dates hint"]}
	case errors.As(err, &unknownGroup):
		return exitError, fmt.Sprintf(text["bad include"], unknownGroup.Folder), nil, []string{text["bad include hint"]}
	case errors.As(err, &notOffered):
		var years []string
		for _, e := range notOffered.Offered {
			if y, ok := takeout.YearOf(e.ID); ok {
				years = append(years, strconv.Itoa(y))
			}
		}
		return exitError, fmt.Sprintf(text["not offered"], notOffered.Year),
			[]string{fmt.Sprintf(text["offered years"], strings.Join(years, ", "))}, []string{text["not offered hint"]}
	case errors.Is(err, download.ErrSessionExpired), errors.Is(err, takeout.ErrSignedOut):
		return exitSignIn, text["session expired"], nil, []string{fmt.Sprintf(text["login then"], again)}
	case errors.Is(err, engine.ErrSignInClosed):
		return exitSignIn, text["sign-in closed"], nil, []string{text["try login"], text["try fallback"]}
	case errors.Is(err, engine.ErrSignInDeclined):
		return exitSignIn, text["sign-in declined"], nil, []string{text["try login"]}
	case errors.Is(err, engine.ErrSessionNotWritten), errors.Is(err, engine.ErrSessionNotAccepted):
		return exitSignIn, fmt.Sprintf(text["session lost"], err), nil, []string{text["try login"]}
	case errors.Is(err, engine.ErrNotSignedIn):
		return exitSignIn, text["not signed in yet"], nil, []string{text["sign in hint"]}
	case errors.Is(err, update.ErrDamaged):
		return exitError, text["update damaged"], nil, []string{text["update again"]}
	case errors.Is(err, context.Canceled):
		return exitError, text["stopped"], nil, nil
	case errors.Is(err, takeout.ErrFormChanged), errors.Is(err, engine.ErrNotRequested):
		return exitError, fmt.Sprintf(text["not requested err"], err), nil, []string{fmt.Sprintf(text["try again"], again)}
	case errors.Is(err, engine.ErrNoSuchTakeout):
		return exitError, fmt.Sprintf(text["no such export"], err), nil, []string{text["list hint"]}
	case errors.Is(err, engine.ErrExpired):
		return exitError, fmt.Sprintf(text["expired"], err), nil, []string{fmt.Sprintf(text["expired hint"], again)}
	case errors.Is(err, engine.ErrNoDownload):
		return exitError, text["no download"], nil, []string{fmt.Sprintf(text["try again"], again)}
	case errors.As(err, &space):
		return exitError, text["no space"], []string{fmt.Sprintf(text["no space sizes"], size(space.Need), size(space.Free))},
			[]string{fmt.Sprintf(text["no space hint"], again)}
	case errors.Is(err, errBadDate):
		return exitError, fmt.Sprintf(text["bad date"], strings.TrimPrefix(err.Error(), errBadDate.Error()+": ")), nil, []string{text["date hint"]}
	case errors.As(err, &ambiguous):
		return exitError, fmt.Sprintf(text["name twice"], ambiguous.Name, strings.Join(ambiguous.Paths, ", ")), nil, []string{fmt.Sprintf(text["name twice hint"], ambiguous.Paths[0])}
	case errors.As(err, &unknown):
		return exitError, fmt.Sprintf(text["no such photo"], unknown.Name), nil, nil
	case errors.Is(err, engine.ErrLibraryBusy):
		return exitError, text["library busy"], nil, []string{fmt.Sprintf(text["library busy hint"], again)}
	case errors.Is(err, engine.ErrBadProfile):
		return exitError, text["bad profile"], nil, nil
	case errors.Is(err, engine.ErrProfileCase):
		return exitError, text["profile case"], nil, nil
	case errors.Is(err, library.ErrNoLink):
		return exitError, text["no link"], nil, []string{text["no link hint"]}
	case errors.As(err, &folderGone):
		return exitIncomplete, fmt.Sprintf(text["folder gone"], folderGone.Dir), nil, []string{fmt.Sprintf(text["folder gone hint"], again)}
	case errors.As(err, &gone):
		return exitError, fmt.Sprintf(text["library gone"], gone.Root), nil, []string{fmt.Sprintf(text["library gone hint"], again)}
	case errors.Is(err, errNoSuchAccount):
		return exitError, fmt.Sprintf(text["no such account"], err), nil, []string{text["accounts hint"]}
	case errors.Is(err, errWhichAccount):
		return exitError, text["which account err"], nil, []string{fmt.Sprintf(text["account hint"], again)}
	case errors.Is(err, errNoProfile):
		return exitError, text["no profile"], nil, []string{text["sign in hint"]}
	case errors.Is(err, errWhichProfile):
		return exitError, text["which profile err"], nil, []string{fmt.Sprintf(text["profile hint"], again)}
	case errors.Is(err, session.ErrNoBrowser):
		return exitError, text["no browser"], nil, []string{text["no browser hint"]}
	}
	return exitError, fmt.Sprintf(text["error"], err), nil, nil
}
