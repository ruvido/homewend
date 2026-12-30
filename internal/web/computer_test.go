// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/remote"
)

// openLibrary is a library whose Homewend listens, and a client of it with a
// key of its own.
func openLibrary(t *testing.T) (lib, server string, key remote.Key) {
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
	made, err := engine.NewKey("nas", "ron")
	if err != nil {
		t.Fatal(err)
	}
	host := net.JoinHostPort("127.0.0.1", strconv.Itoa(l.port))
	if server, key, err = remote.ReadAddress(remote.Address(host, made)); err != nil || server != host {
		t.Fatal(server, err)
	}
	return lib, server, key
}

func client(t *testing.T, server string, key remote.Key) *remote.Client {
	c := remote.New(server, key)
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

func (a *asking) Put(ctx context.Context, f remote.File, body io.Reader) (bool, error) {
	n := a.puts.Add(1)
	if a.put != nil {
		if err := a.put(n, f, body); err != nil {
			return false, err
		}
	}
	return a.Destination.Put(ctx, f, body)
}

// A folder goes to the library of another computer: what it lacks travels,
// dated as its folder says, and a second run sends nothing.
func TestAFolderIsSentOnce(t *testing.T) {
	lib, server, key := openLibrary(t)
	to := &asking{Destination: client(t, server, key)}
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

// A key is good until it is removed, and takes no seat of the license; only
// its hash is kept. Another key, or another computer, is told apart.
func TestAKeyIsGoodUntilRemoved(t *testing.T) {
	_, server, key := openLibrary(t)
	c := client(t, server, key)
	for range 2 {
		if _, whose, err := c.Hello(t.Context()); err != nil || whose != "ron" {
			t.Fatalf("hello: %q, %v", whose, err)
		}
	}
	phones, err := engine.LoadPhones()
	if err != nil || len(phones.Phones) != 1 {
		t.Fatalf("kept: %+v, %v", phones.Phones, err)
	}
	if ph := phones.Phones[0]; ph.Name != "nas" || ph.Kind != engine.Computer || ph.Seat || ph.Token == key.Token {
		t.Errorf("kept: %+v", ph)
	}
	wrong := client(t, server, remote.Key{Token: "WRONG", Pin: key.Pin})
	if _, _, err := wrong.Hello(t.Context()); !errors.Is(err, remote.ErrKeyRefused) {
		t.Errorf("a wrong key: %v", err)
	}
	other := client(t, server, remote.Key{Token: key.Token, Pin: make([]byte, 32)})
	if _, _, err := other.Hello(t.Context()); !errors.Is(err, remote.ErrOther) {
		t.Errorf("another computer: %v", err)
	}
	if err := engine.Unpair(phones.Phones[0].ID, "computer"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Hello(t.Context()); !errors.Is(err, remote.ErrKeyRefused) {
		t.Errorf("removed: %v", err)
	}
}

// A line that drops is waited for, a file changed is read again, and a run
// stopped is taken up where it was.
func TestSendingGoesOn(t *testing.T) {
	_, server, key := openLibrary(t)
	home := client(t, server, key)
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

func TestAnAddressWithoutItsKeyIsRefused(t *testing.T) {
	key := strings.Repeat("A", 43)
	for _, said := range []string{"", "casa", "https://casa", "https://nokey@casa", "http://T." + key + "@casa", "https://." + key + "@casa"} {
		if _, _, err := remote.ReadAddress(said); !errors.Is(err, remote.ErrBadAddress) {
			t.Errorf("%q: %v", said, err)
		}
	}
	if host, _, err := remote.ReadAddress("https://T." + key + "@casa"); err != nil || host != "casa:"+remote.Port {
		t.Errorf("no port: %q, %v", host, err)
	}
}
