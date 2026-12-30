// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/remote"
)

// openLibrary is a library whose Homewend listens, and the text a computer
// pairs with, its addresses the loopback's alone.
func openLibrary(t *testing.T) (lib, said string) {
	t.Helper()
	lib = newLibrary(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	l, err := listenPhones()
	if err != nil {
		t.Fatal(err)
	}
	go l.srv.Serve(l.ln)
	t.Cleanup(func() { l.shutdown(context.Background()) })
	return lib, computerText(t)
}

func computerText(t *testing.T) string {
	t.Helper()
	code, err := engine.StartComputerPairing("ron")
	if err != nil {
		t.Fatal(err)
	}
	said, err := ComputerPairText(code)
	if err != nil {
		t.Fatal(err)
	}
	p, err := engine.LoadPhones()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(said)
	q := u.Query()
	q.Set("h", net.JoinHostPort("127.0.0.1", strconv.Itoa(p.Port)))
	return "homewend://pair?" + q.Encode()
}

func pairedWith(t *testing.T, said string) *remote.Client {
	t.Helper()
	p, err := remote.ReadPairing(said)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.PairWith(t.Context(), p, "home"); err != nil {
		t.Fatal(err)
	}
	lib, err := engine.RemoteLibrary("HOME")
	if err != nil {
		t.Fatal(err)
	}
	c := remote.New(lib)
	t.Cleanup(c.Close)
	return c
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// asking counts the photos put, and fails some.
type asking struct {
	engine.Destination
	puts atomic.Int32
	put  func(n int32, f remote.File, body io.Reader) error
}

func (a *asking) Put(ctx context.Context, f remote.File, body io.Reader) (remote.Taken, error) {
	n := a.puts.Add(1)
	if a.put != nil {
		if err := a.put(n, f, body); err != nil {
			return remote.Taken{}, err
		}
	}
	return a.Destination.Put(ctx, f, body)
}

// A folder goes to the library of another computer: what it lacks travels,
// dated as its folder says, and a second run sends nothing.
func TestAFolderIsSentOnce(t *testing.T) {
	lib, said := openLibrary(t)
	to := &asking{Destination: pairedWith(t, said)}
	dir := t.TempDir()
	files := map[string]string{
		"2014-02-17/a.jpg": "a", "2014-02-17/copy of a.jpg": "a", "2009/b.jpg": "b", "IMG_20200102_030405.jpg": "c", "notes.txt": "x",
	}
	writeFiles(t, dir, files)
	dry, err := engine.Send(t.Context(), dir, to, engine.SendOptions{DryRun: true}, nil)
	if err != nil || dry.Sent != 3 || dry.Twins != 1 || to.puts.Load() != 0 {
		t.Fatalf("a dry run: %+v, %v, %d sent", dry, err, to.puts.Load())
	}
	got, err := engine.Send(t.Context(), dir, to, engine.SendOptions{}, nil)
	if err != nil || got.Sent != 3 || got.Bytes != 3 {
		t.Fatalf("sent: %+v, %v", got, err)
	}
	var in []string
	filepath.WalkDir(filepath.Join(lib, "ron"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(lib, p)
			in = append(in, filepath.ToSlash(rel))
		}
		return nil
	})
	for _, under := range []string{"ron/2014/02/", "ron/2009/", "ron/2020/01/"} {
		if !slices.ContainsFunc(in, func(p string) bool { return strings.HasPrefix(p, under) }) {
			t.Errorf("nothing in %s: %v", under, in)
		}
	}
	puts := to.puts.Load()
	if got, err = engine.Send(t.Context(), dir, to, engine.SendOptions{}, nil); err != nil || got.Sent != 0 || got.InLibrary != 3 || to.puts.Load() != puts {
		t.Errorf("again: %+v, %v, %d sent", got, err, to.puts.Load()-puts)
	}
	for name, body := range files {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != body {
			t.Errorf("%s changed: %q, %v", name, b, err)
		}
	}
}

// A code pairs one computer, once, and no phone; a computer takes no seat.
func TestAComputersCodeIsGoodOnce(t *testing.T) {
	_, said := openLibrary(t)
	p, err := remote.ReadPairing(said)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := engine.Pair(p.Code, "Pixel", "", ""); err == nil {
		t.Error("a phone paired with a computer's code")
	}
	said = computerText(t)
	pairedWith(t, said)
	p, _ = remote.ReadPairing(said)
	if _, err := remote.Pair(t.Context(), p, "", "other"); !errors.Is(err, remote.ErrBadCode) {
		t.Errorf("used twice: %v", err)
	}
	phones, err := engine.LoadPhones()
	if err != nil || len(phones.Phones) != 1 || phones.Phones[0].Kind != engine.Computer || phones.Phones[0].Seat {
		t.Errorf("paired: %+v, %v", phones.Phones, err)
	}
}

// Another key at the library's address is not the library.
func TestAnotherComputerIsNotTheLibrary(t *testing.T) {
	_, said := openLibrary(t)
	p, _ := remote.ReadPairing(said)
	p.Key = strings.Repeat("A", 43)
	if _, err := remote.Pair(t.Context(), p, "", "other"); !errors.As(err, new(remote.AwayError)) {
		t.Errorf("paired with another key: %v", err)
	}
	// Nothing was said to it: the code still works.
	pairedWith(t, said)
}

// A line that drops is waited for, a file changed is read again, and a run
// stopped is taken up where it was.
func TestSendingGoesOn(t *testing.T) {
	_, said := openLibrary(t)
	home := pairedWith(t, said)
	dir := t.TempDir()
	files := map[string]string{}
	for i := range 20 {
		files[fmt.Sprintf("%02d.jpg", i)] = fmt.Sprint("photo ", i)
	}
	writeFiles(t, dir, files)

	ctx, stop := context.WithCancel(t.Context())
	to := &asking{Destination: home, put: func(n int32, f remote.File, body io.Reader) error {
		switch n {
		case 2:
			io.CopyN(io.Discard, body, 3)
			return remote.AwayError{Err: errors.New("dropped")}
		case 10:
			stop()
		}
		return nil
	}}
	aways := 0
	hear := func(e progress.Event) {
		if e.Stage == progress.Away {
			aways++
		}
	}
	if _, err := engine.Send(ctx, dir, to, engine.SendOptions{}, hear); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}
	// Changed under its size and its time, only the library can tell.
	last := filepath.Join(dir, "19.jpg")
	info, _ := os.Stat(last)
	os.WriteFile(last, []byte("photo XX"), 0o644)
	os.Chtimes(last, time.Time{}, info.ModTime())
	got, err := engine.Send(t.Context(), dir, home, engine.SendOptions{}, hear)
	if err != nil || got.Sent+got.InLibrary != 20 || got.InLibrary == 0 || len(got.Refused) > 0 {
		t.Errorf("taken up: %+v, %v", got, err)
	}
	if aways == 0 {
		t.Error("the line dropped, and nobody was told")
	}
	if got, err = engine.Send(t.Context(), dir, home, engine.SendOptions{}, nil); err != nil || got.Sent != 0 {
		t.Errorf("and all is there: %+v, %v", got, err)
	}
}

// Paired with one library and with none of its own, a computer sends there
// unasked; with its own, it says where.
func TestTheOnlyLibraryIsNotAsked(t *testing.T) {
	lib, said := openLibrary(t)
	pairedWith(t, said)
	if to, err := engine.OnlyRemote(); err != nil || to != "" {
		t.Errorf("with its own: %q, %v", to, err)
	}
	if err := engine.SetDefaultLibrary(""); err != nil {
		t.Fatal(err)
	}
	if to, err := engine.OnlyRemote(); err != nil || to != "home" {
		t.Errorf("with none: %q, %v", to, err)
	}
	if err := engine.SetDefaultLibrary(lib); err != nil {
		t.Fatal(err)
	}
}

// Albums, hearts and dates cross with the photos; an album made since is
// told of photos already there; an app's own files are kept, and only a
// computer may send them.
func TestAllThatIsKnownIsSent(t *testing.T) {
	lib, said := openLibrary(t)
	home := pairedWith(t, said)
	dir := t.TempDir()
	note := `{"title":"%s","photoTakenTime":{"timestamp":"1262304000"},"favorited":true}`
	writeFiles(t, dir, map[string]string{
		"Takeout/Google Photos/Sea/a.jpg": "a", "Takeout/Google Photos/Sea/a.jpg.json": fmt.Sprintf(note, "a.jpg"),
	})
	got, err := engine.Send(t.Context(), dir, home, engine.SendOptions{}, nil)
	if err != nil || got.Sent != 1 || got.Albums != 1 {
		t.Fatalf("sent: %+v, %v", got, err)
	}
	there := func(name string) bool {
		found, _ := filepath.Glob(filepath.Join(lib, "ron", "albums", name, "*.jpg"))
		return len(found) == 1
	}
	if !there("Sea") {
		t.Error("the album did not come")
	}
	if in, _ := filepath.Glob(filepath.Join(lib, "ron", "2010", "01", "*.jpg")); len(in) != 1 {
		t.Error("the date of its sidecar did not come")
	}
	writeFiles(t, dir, map[string]string{
		"Takeout/Google Photos/Summer/a.jpg": "a", "Takeout/Google Photos/Summer/a.jpg.json": fmt.Sprintf(note, "a.jpg"),
	})
	if got, err = engine.Send(t.Context(), dir, home, engine.SendOptions{}, nil); err != nil || got.Sent != 0 || !there("Summer") {
		t.Errorf("an album made since: %+v, %v", got, err)
	}

	file := remote.Beside{As: "aperture/Old-1/a.db", Size: 4}
	if lacking, err := home.Lacking(t.Context(), []remote.Beside{file}); err != nil || len(lacking) != 1 {
		t.Fatalf("lacking: %v, %v", lacking, err)
	}
	if err := home.PutBeside(t.Context(), file, strings.NewReader("data")); err != nil {
		t.Fatal(err)
	}
	if lacking, err := home.Lacking(t.Context(), []remote.Beside{file}); err != nil || len(lacking) != 0 {
		t.Errorf("still lacking: %v, %v", lacking, err)
	}
	out := remote.Beside{As: "aperture/../../../out", Size: 4}
	if err := home.PutBeside(t.Context(), out, strings.NewReader("data")); !errors.Is(err, remote.ErrRefused) {
		t.Errorf("written elsewhere: %v", err)
	}
	srv := httptest.NewServer(phoneRoutes(&phoneListener{port: 1}))
	defer srv.Close()
	if code, _ := pairWith(t, srv.URL, "ron").call("PUT", "/v1/beside?as="+file.As, "data"); code != http.StatusNotFound {
		t.Errorf("a phone: %d", code)
	}
}

// Nothing goes until the person has chosen, and what they are told is what
// goes: a folder left out, one photo of another, one deleted back.
func TestWhatIsChosenIsSent(t *testing.T) {
	_, said := openLibrary(t)
	home := pairedWith(t, said)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"sea/IMG_20200102_030405.jpg": "a", "sea/IMG_20210102_030405.jpg": "b", "town/IMG_20220102_030405.jpg": "c", "town/IMG_20230102_030405.jpg": "d"})
	var plan engine.SendPlan
	send := func(choose func(l engine.SendLook) (library.Asked, bool)) engine.SendResult {
		t.Helper()
		got, err := engine.Send(t.Context(), dir, home, engine.SendOptions{Choose: func(_ context.Context, l engine.SendLook) (library.Asked, bool) {
			a, yes := choose(l)
			plan = l.Plan(a)
			if l.Disk.Total <= 0 || l.Disk.Free <= 0 {
				t.Errorf("the library's disk: %+v", l.Disk)
			}
			return a, yes
		}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got.Sent != plan.Photos+plan.Videos && yesOf(got) || got.Bytes != plan.Bytes && yesOf(got) {
			t.Errorf("told %+v, sent %+v", plan, got)
		}
		return got
	}
	all := &library.Choice{In: []string{"sea", "town"}}
	if got := send(func(engine.SendLook) (library.Asked, bool) { return library.Asked{Choice: all}, false }); !got.Declined || got.Sent != 0 || plan.Photos != 4 {
		t.Errorf("declined: %+v, %+v", got, plan)
	}
	// One of a folder, none of the other; its year as the folder's own dates.
	one := &library.Choice{Pick: []string{"sea/IMG_20210102_030405.jpg"}}
	got := send(func(l engine.SendLook) (library.Asked, bool) {
		for _, g := range l.Groups {
			if g.Kind.In() {
				one.Out = append(one.Out, g.Folder)
			}
		}
		return library.Asked{Choice: one}, true
	})
	if got.Sent != 1 || len(plan.Years) != 1 || plan.Years[0].Year != "2021" {
		t.Fatalf("one: %+v, %+v", got, plan)
	}
	// Deleted there for good, it stays out, until asked back.
	sum := sha256.Sum256([]byte("b"))
	b := hex.EncodeToString(sum[:])
	if _, err := engine.MarkOf(engine.Phone{Profile: "ron"}, library.Trashed, []string{b}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.EmptyTrash([]library.Key{{Hash: b, Profile: "ron"}}); err != nil {
		t.Fatal(err)
	}
	if got := send(func(engine.SendLook) (library.Asked, bool) { return library.Asked{Choice: all}, true }); got.Sent != 3 || got.Deleted != 1 || plan.Deleted != 1 {
		t.Errorf("deleted: %+v, %+v", got, plan)
	}
	if got := send(func(engine.SendLook) (library.Asked, bool) {
		return library.Asked{Choice: all, BringBack: []string{"sea/IMG_20210102_030405.jpg"}}, true
	}); got.Sent != 1 || got.InLibrary != 3 || plan.Back != 1 {
		t.Errorf("back: %+v, %+v", got, plan)
	}
}

func yesOf(got engine.SendResult) bool { return !got.Declined }
