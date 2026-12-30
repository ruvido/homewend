// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"
	"time"
)

// photosOf are n photos of their own, and their hashes.
func photosOf(name string, n int) ([][]byte, []string) {
	var photos [][]byte
	var hashes []string
	for i := range n {
		p := []byte(fmt.Sprintf("%s photo %d", name, i))
		sum := sha256.Sum256(p)
		photos, hashes = append(photos, p), append(hashes, hex.EncodeToString(sum[:]))
	}
	return photos, hashes
}

func sendPhoto(t *testing.T, phone Phone, hash string, photo []byte) error {
	t.Helper()
	_, err := ReceivePhoto(context.Background(), phone, hash, "IMG.JPG", int64(len(photo)), Day{}, bytes.NewReader(photo))
	return err
}

// backing starts with no backup known, and leaves none.
func backing(t *testing.T) {
	t.Helper()
	backups.Lock()
	clear(backups.runs)
	clear(backups.reading)
	backups.Unlock()
	t.Cleanup(func() { backups.Lock(); clear(backups.runs); clear(backups.reading); backups.Unlock() })
}

// What a have says is missing is the run; each photo filed counts once; a
// photo refused does not; the last filed ends it; a have with nothing
// missing says none.
func TestABackupCounts(t *testing.T) {
	config(t)
	backing(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	phone := Phone{ID: "p1", Name: "Pixel", Profile: "ron"}
	photos, hashes := photosOf("pixel", 4)
	// One already there before: not awaited.
	if err := sendPhoto(t, phone, hashes[0], photos[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := Have(phone, hashes); err != nil {
		t.Fatal(err)
	}
	want := func(done, of int) {
		t.Helper()
		got := BackingNow()
		if of == 0 && len(got) == 0 {
			return
		}
		if len(got) != 1 || got[0] != (Backing{ID: "p1", Name: "Pixel", Done: done, Of: of}) {
			t.Fatalf("%+v, want %d of %d", got, done, of)
		}
	}
	want(0, 3)
	if err := sendPhoto(t, phone, hashes[1], photos[1]); err != nil {
		t.Fatal(err)
	}
	want(1, 3)
	// Sent again: counted once.
	if err := sendPhoto(t, phone, hashes[1], photos[1]); err != nil {
		t.Fatal(err)
	}
	want(1, 3)
	// The wrong bytes: refused, not counted.
	if err := sendPhoto(t, phone, hashes[2], []byte("other bytes")); err == nil {
		t.Fatal("wrong bytes taken")
	}
	want(1, 3)
	// Asked again: the same run, nothing counted twice.
	if _, err := Have(phone, hashes); err != nil {
		t.Fatal(err)
	}
	want(1, 3)
	for _, i := range []int{2, 3} {
		if err := sendPhoto(t, phone, hashes[i], photos[i]); err != nil {
			t.Fatal(err)
		}
	}
	want(0, 0)
	if _, err := Have(phone, hashes); err != nil {
		t.Fatal(err)
	}
	want(0, 0)
}

// Two phones at once are a line each; a phone silent a minute is said
// stopped, and its next have starts a run of its own.
func TestTwoPhonesAndASilence(t *testing.T) {
	config(t)
	backing(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	pixel := Phone{ID: "p1", Name: "Pixel", Profile: "ron"}
	galaxy := Phone{ID: "p2", Name: "Galaxy", Profile: "anna"}
	pp, ph := photosOf("pixel", 2)
	_, gh := photosOf("galaxy", 3)
	for _, c := range []struct {
		p Phone
		h []string
	}{{pixel, ph}, {galaxy, gh}} {
		if _, err := Have(c.p, c.h); err != nil {
			t.Fatal(err)
		}
	}
	if err := sendPhoto(t, pixel, ph[0], pp[0]); err != nil {
		t.Fatal(err)
	}
	got := BackingNow()
	if len(got) != 2 || got[0] != (Backing{ID: "p2", Name: "Galaxy", Of: 3}) || got[1] != (Backing{ID: "p1", Name: "Pixel", Done: 1, Of: 2}) {
		t.Fatalf("%+v, want the Galaxy 0 of 3 and the Pixel 1 of 2", got)
	}
	// A PUT under way is not silence, however long.
	end := backupSending(galaxy)
	backups.Lock()
	backups.runs["p1"].last = time.Now().Add(-2 * backupQuiet)
	backups.runs["p2"].last = time.Now().Add(-2 * backupQuiet)
	backups.Unlock()
	if got := BackingNow(); len(got) != 2 || got[0].State != "" || got[1].State != backupStopped {
		t.Fatalf("%+v, want the Galaxy going, the Pixel stopped", got)
	}
	// Its end is the last thing heard: the minute counts from there.
	end(gh[0], false, false)
	backups.Lock()
	backups.runs["p2"].last = time.Now().Add(-2 * backupQuiet)
	backups.Unlock()
	if got := BackingNow(); len(got) != 2 || got[0].State != backupStopped || got[1].State != backupStopped {
		t.Fatalf("%+v, want both stopped after the silence", got)
	}
	if _, err := Have(pixel, ph); err != nil {
		t.Fatal(err)
	}
	if got := BackingNow(); len(got) != 2 || got[1] != (Backing{ID: "p1", Name: "Pixel", Of: 1}) {
		t.Fatalf("%+v, want a new run, 0 of 1", got)
	}
}

// A backup that stops is kept in the phone's record as not finished, with
// what it left; one that ends leaves nothing.
func TestAStoppedBackupIsKept(t *testing.T) {
	config(t)
	backing(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	phone, _ := paired(t, "ron", "Pixel")
	left := func() int {
		t.Helper()
		p, err := LoadPhones()
		if err != nil || len(p.Phones) != 1 {
			t.Fatalf("%+v, %v", p, err)
		}
		return p.Phones[0].Left
	}
	photos, hashes := photosOf("pixel", 3)
	if _, err := Have(phone, hashes); err != nil {
		t.Fatal(err)
	}
	if n := left(); n != 3 {
		t.Fatalf("asked: %d left, want 3", n)
	}
	if err := sendPhoto(t, phone, hashes[0], photos[0]); err != nil {
		t.Fatal(err)
	}
	backups.Lock()
	backups.runs[phone.ID].last = time.Now().Add(-2 * backupQuiet)
	backups.Unlock()
	BackingNow()
	if n := left(); n != 2 {
		t.Fatalf("stopped: %d left, want 2", n)
	}
	if _, err := Have(phone, hashes); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < 3; i++ {
		if err := sendPhoto(t, phone, hashes[i], photos[i]); err != nil {
			t.Fatal(err)
		}
	}
	if n := left(); n != 0 {
		t.Fatalf("ended: %d left, want 0", n)
	}
}

// Pause on the phone is said at once, and kept; a have of nothing to send
// leaves it paused; a PUT cut off halfway is a stop at once, and the next
// PUT is the backup going again.
func TestPauseAndACutAreSaidAtOnce(t *testing.T) {
	config(t)
	backing(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	phone, _ := paired(t, "ron", "Pixel")
	want := func(state string, left int, paused bool) {
		t.Helper()
		got := BackingNow()
		p, err := LoadPhones()
		if err != nil || len(got) != 1 || got[0].State != state || got[0].Of-got[0].Done != left || p.Phones[0].Left != left || p.Phones[0].Paused != paused {
			t.Fatalf("%+v, %+v, %v; want %q, %d left, paused %v", got, p.Phones, err, state, left, paused)
		}
	}
	_, hashes := photosOf("pixel", 3)
	if _, err := Have(phone, hashes); err != nil {
		t.Fatal(err)
	}
	BackupPaused(phone, true)
	want(backupPaused, 3, true)
	if _, err := Have(phone, nil); err != nil {
		t.Fatal(err)
	}
	want(backupPaused, 3, true)
	BackupPaused(phone, false)
	want("", 3, false)
	backupSending(phone)(hashes[0], false, true)
	want(backupStopped, 3, false)
	end := backupSending(phone)
	want("", 3, false)
	end(hashes[0], false, false)
}

// Free up space asks of photos sent already: after a restart of the
// computer, it leaves the pause and what is left as the record keeps them.
func TestAPauseOutlivesARestart(t *testing.T) {
	config(t)
	backing(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	phone, _ := paired(t, "ron", "Pixel")
	_, hashes := photosOf("pixel", 2)
	if _, err := Have(phone, hashes); err != nil {
		t.Fatal(err)
	}
	BackupPaused(phone, true)
	backing(t) // the computer restarted: no run in memory
	if _, err := Have(phone, nil); err != nil {
		t.Fatal(err)
	}
	if p, err := LoadPhones(); err != nil || !p.Phones[0].Paused || p.Phones[0].Left != 2 {
		t.Fatalf("%+v, %v; want paused, 2 left", p.Phones, err)
	}
}

// A phone reading its photos is said as at work before it sends any: as far
// as it says, until it sends, says it is over, or says nothing for a minute.
func TestAPhoneReadingIsSaid(t *testing.T) {
	config(t)
	backing(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	phone := Phone{ID: "p1", Name: "Pixel", Profile: "ron"}
	want := func(when string, w ...Backing) {
		t.Helper()
		if got := BackingNow(); !slices.Equal(got, w) {
			t.Errorf("%s: %+v, want %+v", when, got, w)
		}
	}
	reading := func(n, of int) Backing {
		return Backing{ID: "p1", Name: "Pixel", Done: n, Of: of, State: "reading"}
	}
	BackupReading(phone, 0, 40)
	BackupReading(phone, 20, 40)
	want("reading", reading(20, 40))
	_, hashes := photosOf("pixel", 2)
	if _, err := Have(phone, hashes); err != nil {
		t.Fatal(err)
	}
	want("sending", Backing{ID: "p1", Name: "Pixel", Of: 2})
	// Left halfway, then back and reading: at work, not stopped.
	backups.Lock()
	backups.runs["p1"].halted = backupStopped
	backups.Unlock()
	want("left", Backing{ID: "p1", Name: "Pixel", Of: 2, State: backupStopped})
	BackupReading(phone, 1, 9)
	want("back", reading(1, 9))
	BackupReading(phone, 0, 0)
	want("over", Backing{ID: "p1", Name: "Pixel", Of: 2, State: backupStopped})
	backups.Lock()
	clear(backups.runs)
	backups.Unlock()
	BackupReading(phone, 3, 9)
	backups.Lock()
	r := backups.reading["p1"]
	r.last = r.last.Add(-2 * backupQuiet)
	backups.reading["p1"] = r
	backups.Unlock()
	want("silent")
	BackupReading(phone, 3, 9)
	BackupPaused(phone, true)
	want("paused")
	// A phone that knows already what it sends asks of none: its first photo
	// ends the reading.
	photos, hashes := photosOf("known", 1)
	BackupReading(phone, 3, 9)
	if err := sendPhoto(t, phone, hashes[0], photos[0]); err != nil {
		t.Fatal(err)
	}
	want("a photo sent")
	BackupReading(phone, 3, 9)
	forgetBackup("p1")
	want("unpaired")
}
