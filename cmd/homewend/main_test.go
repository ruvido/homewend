// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ruvido/homewend/internal/download"
	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
)

// The test binary stands in for homewend when asked to, so the tests can run
// the command line as a person does, exit codes included.
func TestMain(m *testing.M) {
	if os.Getenv("HOMEWEND_TEST_MAIN") == "1" {
		main()
	}
	os.Exit(m.Run())
}

func homewend(t *testing.T, args ...string) (string, int) {
	t.Helper()
	return homewendIn(t, t.TempDir(), args...)
}

// homewendIn runs homewend with config as the user's config directory.
func homewendIn(t *testing.T, config string, args ...string) (string, int) {
	t.Helper()
	home := t.TempDir()
	// macOS ignores XDG_CONFIG_HOME: its config directory is always under HOME.
	if runtime.GOOS == "darwin" {
		if err := os.Mkdir(filepath.Join(home, "Library"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(config, filepath.Join(home, "Library", "Application Support")); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(os.Args[0], args...)
	// Windows reads its config directory from AppData.
	cmd.Env = append(os.Environ(), "HOMEWEND_TEST_MAIN=1", "XDG_CONFIG_HOME="+config, "AppData="+config, "HOME="+home)
	out, err := cmd.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); ok {
		return string(out), exit.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(out), 0
}

// A command without a help page, or missing from the overview, is a command
// nobody finds.
func TestEveryCommandIsDocumented(t *testing.T) {
	for name := range commands {
		page := text["help "+name]
		if !strings.HasPrefix(page, "homewend "+name+" — ") {
			t.Errorf("help page of %s is missing or does not start with its name", name)
		}
		if !strings.Contains(page, "Example") {
			t.Errorf("help page of %s has no example", name)
		}
		if !strings.Contains(text["usage"], "\n  "+name+" ") {
			t.Errorf("the overview does not list %s", name)
		}
	}
}

func TestHelp(t *testing.T) {
	for name := range commands {
		for _, args := range [][]string{{"help", name}, {name, "-h"}, {name, "--help"}} {
			out, code := homewend(t, args...)
			if code != exitOK || strings.TrimSpace(out) != text["help "+name] {
				t.Errorf("homewend %s: exit %d, output\n%s", strings.Join(args, " "), code, out)
			}
		}
	}
	for _, args := range [][]string{{"help"}, {"--help"}, {}} {
		if out, code := homewend(t, args...); code != exitOK || strings.TrimSpace(out) != text["usage"] {
			t.Errorf("homewend %s: exit %d, output\n%s", strings.Join(args, " "), code, out)
		}
	}
}

// Drawing a page for a terminal changes how it looks and none of its words,
// but the colons of its headings.
func TestDressedKeepsEveryWord(t *testing.T) {
	on := look{on: true}
	for key, page := range text {
		if key != "usage" && !strings.HasPrefix(key, "help ") {
			continue
		}
		want := strings.Replace(page, " — ", "  ", 1)
		for _, h := range []string{"Usage:", "Flags:", "Examples:", "Commands:", "Start here:"} {
			want = strings.ReplaceAll(want, "\n"+h+"\n", "\n"+strings.TrimSuffix(h, ":")+"\n")
		}
		if got := ansi.Strip(dressed(on, page)); got != want {
			t.Errorf("%s: dressed changed the words:\n%s", key, got)
		}
	}
	got := dressed(on, text["help login"])
	if !strings.Contains(got, on.paint("--new", nil, true)) || !strings.Contains(got, on.paint("  homewend login", nil, true)) {
		t.Error("what to type is not bold")
	}
	if strings.Contains(got, on.paint("config directory)", nil, true)) {
		t.Error("the second line of a flag is drawn as a flag")
	}
}

// Off a terminal every line is its words: the signs stay, colour and weight
// go, and the ** that mark what stands out are not printed.
func TestPlainLines(t *testing.T) {
	l := look{}
	for got, want := range map[string]string{
		l.done("Downloaded **all parts**", " in 12s"):   "✓ Downloaded all parts in 12s",
		l.failed("Checked **8660 of 8662**", ""):        "× Checked 8660 of 8662",
		l.waiting("Google is preparing the export", ""): "* Google is preparing the export",
		l.failure("your Google sign-in expired"):        "error: your Google sign-in expired",
		l.hint("to resume, run: **homewend takeout**"):  "hint: to resume, run: homewend takeout",
		l.result("All your photos are in /photos"):      "✓ All your photos are in /photos",
		l.cause("IMG_1.jpg"):                            "  IMG_1.jpg",
		l.field("Google", signDone, nil, "a@b.c", ""):   "  Google     ✓ a@b.c",
		l.field("Library", "", nil, "/photos", ""):      "  Library      /photos",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// A bar is 20 cells, whatever it counts.
func TestBarIsTwentyCells(t *testing.T) {
	for _, f := range []float64{0, 0.33, 1, 2} {
		if got := len([]rune(look{}.bar(f, barWidth))); got != barWidth {
			t.Errorf("bar(%v) is %d cells", f, got)
		}
	}
}

// The line going on carries its time when it is worth counting, a line
// under it when there is one, wrapped to the window, and a note under that.
func TestTheLineGoingOn(t *testing.T) {
	s := &liveLine{out: look{}}
	if s.line(timeZero) != "" {
		t.Error("nothing going on draws something")
	}
	start := timeZero.Add(1)
	s.now = going{said: "Asking Google to export your 2025 photos", bar: -1, since: start}
	if got := s.line(start.Add(63e9)); !strings.HasSuffix(got, "Asking Google to export your 2025 photos"+text["please wait"]+" · 1m3s") {
		t.Errorf("got %q", got)
	}
	s.now = going{sign: signWaiting, said: "Waiting", bar: -1, below: "one two three four five six", lead: "Go?", note: "seven eight nine ten eleven"}
	s.width = 80
	if got, want := s.line(start), "* Waiting\n  one two three four five six\n\n  ● Go? seven eight nine ten eleven"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	s.width = 28
	if got, want := s.line(start), "* Waiting\n  one two three four five\n  six\n\n  ● Go? seven eight nine\n    ten eleven"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The questions answer to the arrows and Enter, and Ctrl-C stops them.
func TestChoosing(t *testing.T) {
	c := &chooser{choices: []string{"Yes", "No"}}
	for _, k := range []string{"down", "down", "up", "down"} {
		c.Update(keyPress(k))
	}
	c.Update(keyPress("enter"))
	if c.at != 1 || !c.done || c.stopped() {
		t.Errorf("at %d, done %v, stopped %v", c.at, c.done, c.stopped())
	}
	c = &chooser{choices: []string{"Yes", "No"}}
	c.Update(keyPress("ctrl+c"))
	if !c.stopped() {
		t.Error("Ctrl-C did not stop the question")
	}
}

// What is not a year is said so, with what to type instead.
func TestTakeoutWantsAYear(t *testing.T) {
	out, code := homewend(t, "takeout", "Greece")
	if code != exitError || !strings.Contains(out, `error: "Greece" is not a year`) || !strings.Contains(out, "hint: to bring one year home, run: homewend takeout ") {
		t.Errorf("exit %d, output\n%s", code, out)
	}
}

// With no library chosen and no one to ask, the command says how to give one.
func TestTakeoutWithoutALibrary(t *testing.T) {
	config := t.TempDir()
	account := filepath.Join(config, "homewend", "accounts", "google", "ron@example.com")
	os.MkdirAll(account, 0o700)
	os.WriteFile(filepath.Join(account, "homewend-account"), []byte("ron@example.com\n"), 0o600)
	out, code := homewendIn(t, config, "takeout", "2025")
	if code != exitError || !strings.Contains(out, "error: no library folder chosen") || !strings.Contains(out, "homewend takeout 2025 --library DIR") {
		t.Errorf("exit %d, output\n%s", code, out)
	}
}

// import has no --library: its hint says how it asks for one instead.
func TestImportWithoutALibrary(t *testing.T) {
	out, code := homewendIn(t, t.TempDir(), "import", t.TempDir())
	if code != exitError || !strings.Contains(out, "error: no library folder chosen") || !strings.Contains(out, "homewend import in a terminal") {
		t.Errorf("exit %d, output\n%s", code, out)
	}
}

func TestUnknownCommand(t *testing.T) {
	out, code := homewend(t, "download")
	if code != exitError || !strings.Contains(out, `error: unknown command "download"`) || !strings.Contains(out, "hint: to see the commands, run: homewend help") {
		t.Errorf("exit %d, output\n%s", code, out)
	}
}

func TestVersion(t *testing.T) {
	if out, code := homewend(t, "version"); code != exitOK || strings.TrimSpace(out) != "dev" {
		t.Errorf("exit %d, output %q", code, out)
	}
}

// Each failure says what went wrong, and the hint names the command to type.
func TestFailuresSayWhatToDo(t *testing.T) {
	_, said, _, hints := explain(download.ErrSessionExpired)
	if said != text["session expired"] || len(hints) != 1 || !strings.Contains(hints[0], "**homewend login**") {
		t.Errorf("session expired: %q %q", said, hints)
	}
	if code, said, _, _ := explain(errors.New("boom")); code != exitError || said != "boom" {
		t.Errorf("anything else: %d %q", code, said)
	}
	if _, said, _, _ := explain(context.Canceled); said != text["stopped"] {
		t.Errorf("Ctrl-C: %q", said)
	}
}

// A download that ends with nothing missing says where the photos are; one
// with files missing names them, and the command that brings them.
func TestTheLastLine(t *testing.T) {
	complete := captured(t, func() {
		(&printer{out: look{}}).checked(library.Verification{Declared: 2, Present: 2}, "/photos", 2025)
	})
	if !strings.HasSuffix(complete, "✓ All 2 photos are there\n") {
		t.Errorf("complete:\n%s", complete)
	}
	missing := captured(t, func() {
		(&printer{out: look{}}).checked(library.Verification{Declared: 2, Present: 1, Missing: []string{"a.jpg"}}, "/photos", 2025)
	})
	for _, want := range []string{"× Checked 1 of 2", "error: 1 photos are missing", "  a.jpg", "hint: to fetch them, run: "} {
		if !strings.Contains(missing, want) {
			t.Errorf("missing lacks %q:\n%s", want, missing)
		}
	}
}

// captured is what f prints to stdout.
func captured(t *testing.T, f func()) string { return capturedFrom(t, &os.Stdout, f) }

// capturedFrom is what f writes to *file, stdout or stderr.
func capturedFrom(t *testing.T, file **os.File, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := *file
	*file = w
	f()
	*file = was
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out)
}

// Once the sign-in is said, the engine checking it again shows nothing.
func TestTheSignInIsSaidOnce(t *testing.T) {
	out := captured(t, func() {
		p := &printer{out: look{}, signedIn: true}
		p.event(progress.Event{Stage: progress.Checking})
	})
	if out != "" {
		t.Errorf("printed %q", out)
	}
}

// The parameters of the run are a table: the name bold, the value plain.
func TestParamLine(t *testing.T) {
	if got := (look{}).param("Takeout", "2025 photos", " · 4184685c"); got != "  Takeout   2025 photos · 4184685c" {
		t.Errorf("got %q", got)
	}
}

// An export already in the table is not found again on the screen.
func TestTheExportInTheTableIsNotFoundAgain(t *testing.T) {
	out := captured(t, func() {
		p := &printer{out: look{}, shown: "job"}
		p.event(progress.Event{Stage: progress.Ready, Name: "job", Of: 2, Total: 10})
	})
	if out != "" {
		t.Errorf("printed %q", out)
	}
}

// The wait for Google is a breathing dot, and counts no time.
func TestTheWaitCountsNoTime(t *testing.T) {
	p := &printer{out: look{}}
	l := &liveLine{out: look{}}
	p.live = l
	captured(t, func() { p.event(progress.Event{Stage: progress.Waiting, Name: "job"}) })
	p.live = nil
	got := l.line(timeZero.Add(3 * 3600e9))
	if !strings.HasPrefix(got, signPulse+" "+text["preparing"]+text["please wait"]+"\n") || strings.Contains(got, "3h") {
		t.Errorf("got %q", got)
	}
}

// With two accounts and none named, a script is told to name one.
func TestTwoAccountsNeedAName(t *testing.T) {
	config := t.TempDir()
	for _, email := range []string{"ron@example.com", "sam@example.com"} {
		dir := filepath.Join(config, "homewend", "accounts", "google", email)
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, "homewend-account"), []byte(email+"\n"), 0o600)
	}
	out, code := homewendIn(t, config, "takeout", "2025", "--library", t.TempDir())
	if code != exitError || !strings.Contains(out, "error: more than one account is signed in") || !strings.Contains(out, "--account EMAIL") {
		t.Errorf("exit %d, output\n%s", code, out)
	}
}

// A hint is pasted into a shell: a folder's name must reach it as written.
func TestAPastedFolderReachesTheShellAsWritten(t *testing.T) {
	for in, want := range map[string]string{
		"/media/card":    "/media/card",
		"/media/NO NAME": "'/media/NO NAME'",
		"/media/$HOME":   "'/media/$HOME'",
		"/media/Ron's":   `'/media/Ron'\''s'`,
	} {
		if got := shellWord(in); got != want {
			t.Errorf("shellWord(%q) = %s, want %s", in, got, want)
		}
	}
}

// Every way the help shows, and the folder before the flags, read the same.
func TestImportReadsItsFolderWhereverTheFlagsAre(t *testing.T) {
	for _, c := range []struct {
		args   []string
		dir    string
		dryRun bool
		more   bool
	}{
		{[]string{"--dry-run", "/card"}, "/card", true, false},
		{[]string{"/card", "--dry-run"}, "/card", true, false},
		{[]string{"--json", "--dry-run", "/card"}, "/card", true, false},
		{[]string{"/card", "--json", "--dry-run"}, "/card", true, false},
		{[]string{"/card"}, "/card", false, false},
		{[]string{"--dry-run", "/card", "/other"}, "/card", true, true},
		{[]string{"/card", "/other", "--dry-run"}, "/card", true, true},
		{[]string{"--dry-run"}, "", true, false},
	} {
		w := importArgs(c.args)
		if w.dir != c.dir || w.dryRun != c.dryRun || w.more != c.more {
			t.Errorf("importArgs(%q) = %q, %v, %v; want %q, %v, %v", c.args, w.dir, w.dryRun, w.more, c.dir, c.dryRun, c.more)
		}
	}
}

// A takeout's zips are all taken, the flags among them; a folder is no zip.
func TestImportReadsATakeoutsZips(t *testing.T) {
	w := importArgs([]string{"a-001.zip", "--profile", "ron", "a-002.ZIP"})
	if strings.Join(w.zips, " ") != "a-001.zip a-002.ZIP" || w.profile != "ron" {
		t.Errorf("zips %q, profile %q", w.zips, w.profile)
	}
	if w := importArgs([]string{"/card"}); w.zips != nil {
		t.Errorf("a folder read as zips: %q", w.zips)
	}
	// A video Takeout gave on its own goes with its zips, wherever it is said.
	if w := importArgs([]string{"IMG_0010.mov", "a-001.zip"}); len(w.zips) != 2 {
		t.Errorf("zips %q", w.zips)
	}
}

// What only a folder's copy understands is refused before anything is read.
func TestATakeoutsImportRefusesWhatIsNotForIt(t *testing.T) {
	for _, c := range []struct {
		args []string
		said string
	}{
		{[]string{"a-001.zip", "--dry-run"}, "--dry-run cannot tell"},
		{[]string{"a-001.zip", "--link"}, "are for a card or a folder"},
		{[]string{"a-001.zip", "--date", "A.JPG=2020-01-01"}, "are for a card or a folder"},
	} {
		out, code := homewendIn(t, t.TempDir(), append([]string{"import"}, c.args...)...)
		if code != exitError || !strings.Contains(out, c.said) {
			t.Errorf("%q: exit %d, output\n%s", c.args, code, out)
		}
	}
}

// --bring-back with no names after it brings all back: at the end, before
// another option, before the folder.
func TestABareBringBackBringsAllBack(t *testing.T) {
	card := t.TempDir()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{card, "--bring-back"}, "all"},
		{[]string{"--bring-back", "--dry-run", card}, "all"},
		{[]string{"--bring-back", card}, "all"},
		{[]string{"--bring-back", "A.JPG,B.JPG", card}, "A.JPG B.JPG"},
		{[]string{card, "--bring-back=A.JPG"}, "A.JPG"},
		{[]string{card, "--bring-back="}, "all"},
	} {
		w := importArgs(c.args)
		if got := strings.Join(w.asked(nil).BringBack, " "); got != c.want || w.dir != card {
			t.Errorf("%q: %q in %q, want %q", c.args, got, w.dir, c.want)
		}
	}
}

// A date is NAMES=WHEN, with or without a time; anything else is said.
func TestADateIsReadAsTyped(t *testing.T) {
	r, err := listFlags{"DSCF0004.JPG, DSCF0005.JPG=2026-09-14T10:20"}.redates()
	if err != nil || len(r) != 1 || len(r[0].Names) != 2 || r[0].When.Hour() != 10 || r[0].When.Minute() != 20 {
		t.Errorf("%+v, %v", r, err)
	}
	if r, err := (listFlags{"IMG_1.JPG=2019-07-14"}).redates(); err != nil || r[0].When.Day() != 14 {
		t.Errorf("a day alone: %+v, %v", r, err)
	}
	for _, bad := range []string{"DSCF0004.JPG", "=2026-09-14", "IMG_1.JPG=yesterday"} {
		if _, err := (listFlags{bad}).redates(); !errors.Is(err, errBadDate) {
			t.Errorf("%q: %v, want errBadDate", bad, err)
		}
	}
}

// Without a terminal, Google preparing is said once, not at each look: a
// run sent to a file waits for hours. A step back after another is said.
func TestAWaitIsSaidOnceWithoutATerminal(t *testing.T) {
	out := captured(t, func() {
		p := &printer{out: look{}}
		for range 3 {
			p.event(progress.Event{Stage: progress.Waiting, Name: "job"})
		}
		// A retry, a part, a retry again: two failures, both said.
		p.event(progress.Event{Stage: progress.Retry, Note: "no network"})
		p.event(progress.Event{Stage: progress.Downloaded, N: 1, Of: 3, Total: 10})
		p.event(progress.Event{Stage: progress.Retry, Note: "no network"})
	})
	if n := strings.Count(out, signGoing+" "); n != 3 {
		t.Errorf("said %d times, want the wait once and each retry:\n%s", n, out)
	}
}

// A dry run says what it would do, "copy" and "skip"; the copy what it
// did, "copied" and "skipped".
func TestTheSummarySaysTheRunsTense(t *testing.T) {
	s := summary{Counts: library.Counts{InLibrary: 3, Outcome: library.OutcomeNew}, copied: 2, last: "fresh"}
	for dry, want := range map[bool][]string{true: {"copy ", "skip "}, false: {"copied", "skipped"}} {
		out := captured(t, func() { sayImport(&printer{out: look{}}, importWords{dryRun: dry}, s) })
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("dry %v: %q, want %q", dry, out, w)
			}
		}
	}
}

// --include takes the folder imported by its own name, as the dry run
// writes it, unless a folder inside has that name too.
func TestIncludeTakesTheFolderByItsName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Backup")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := includeFolder(dir, "Backup", "Backup"); got != "." {
		t.Errorf("Backup: %q, want the folder itself", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "Backup"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := includeFolder(dir, "Backup", "Backup"); got != "Backup" {
		t.Errorf("with Backup/ inside: %q, want that folder", got)
	}
}

// The deleted are one row, counted, with how to copy them anyway; their
// names are the window's, not a list here.
func TestTheDeletedAreOneRow(t *testing.T) {
	c := library.Counts{Deleted: 12, DeletedNames: []string{"DSCF0010.JPG"}, DeletedMore: 11, Outcome: library.OutcomeDeleted}
	out := captured(t, func() { sayImport(&printer{out: look{}}, importWords{dryRun: true}, summary{Counts: c}) })
	for _, want := range []string{"skip    12  deleted from the library", "--bring-back NAME"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	if strings.Contains(out, "DSCF0010.JPG") {
		t.Errorf("names listed:\n%s", out)
	}
}

// A photo's name typed where the folder goes is not a folder: the person
// is told how a deleted photo is brought back.
func TestAPhotoNameWhereTheFolderGoesSaysBringBack(t *testing.T) {
	out := capturedFrom(t, &os.Stderr, func() { importCommand([]string{"--dry-run", "DCIM/100_FUJI/DSCF0003.JPG"}) })
	if !strings.Contains(out, "--bring-back DCIM/100_FUJI/DSCF0003.JPG") {
		t.Errorf("%q, want the --bring-back way", out)
	}
	out = capturedFrom(t, &os.Stderr, func() { importCommand([]string{"--dry-run", "trip.2024"}) })
	if strings.Contains(out, "--bring-back") {
		t.Errorf("%q: a folder with a dot is no photo", out)
	}
}

// What is not a photo is counted in files, as every row is, and named by
// what holds them at the top of the card.
func TestNotPhotosAreCountedInFiles(t *testing.T) {
	s := summary{Counts: library.Counts{Outcome: library.OutcomeEmpty}, otherFiles: 6,
		others: []library.ImportOther{{Name: "FFDB/", Files: 5}, {Name: "notes.txt", Files: 1}}}
	out := captured(t, func() { sayImport(&printer{out: look{}}, importWords{dryRun: true}, s) })
	if !strings.Contains(out, "skip     6  not photos: FFDB/, notes.txt") {
		t.Errorf("got:\n%s", out)
	}
}

// A dry run says what the photos bring from the app they were kept in, as
// the window does, and how many originals take their previews' place.
func TestTheSummarySaysWhatThePhotosCarry(t *testing.T) {
	plan := library.ImportPlan{Hearts: 448, Archived: 1, Edited: 11, Unapplied: 9, Counts: library.Counts{Replaced: 3, Outcome: library.OutcomeNew}}
	s := summary{Counts: plan.Counts, copied: 500, carried: carried(plan), last: "fresh"}
	out := captured(t, func() { sayImport(&printer{out: look{}}, importWords{dryRun: true}, s) })
	for _, want := range []string{"with them: 448 hearts · 1 archived · 11 edited · 9 with edits kept for later", "3 replace their previews"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q, want %q", out, want)
		}
	}
}
