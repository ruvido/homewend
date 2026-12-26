// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"errors"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Backing is how far a phone's backup has come: Done of the Of photos its
// /v1/have calls said the library lacks, filed by its PUTs since. State is
// "" while it goes, else why it halted; or "reading", the phone reading its
// photos before it sends any, Done of the Of it has to read.
type Backing struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Done  int    `json:"done"`
	Of    int    `json:"of"`
	State string `json:"state,omitempty"`
}

// Why a backup halted before the end: Pause on the phone, or the phone gone.
const (
	backupPaused  = "paused"
	backupStopped = "stopped"
	backupReading = "reading"
)

// backupQuiet is how long a phone sends nothing before its backup is taken
// as stopped: it left the Wi-Fi, it was closed, and said nothing.
const backupQuiet = time.Minute

type backupRun struct {
	name    string
	done    int
	missing map[string]bool
	sending int // PUTs under way: a video's minutes of upload are not silence
	last    time.Time
	halted  string // "" while it goes, backupPaused or backupStopped
}

func (r *backupRun) quiet() bool {
	return r.halted == "" && r.sending == 0 && time.Since(r.last) > backupQuiet
}

// Kept in memory: a backup is the phone's run, not a fact of the library.
// A halted one stays, said, until the phone asks again.
var backups = struct {
	sync.Mutex
	runs    map[string]*backupRun
	reading map[string]phoneReading
}{runs: map[string]*backupRun{}, reading: map[string]phoneReading{}}

// phoneReading is how far a phone is in reading its photos, as it last said.
type phoneReading struct {
	name  string
	n, of int
	last  time.Time
}

// BackupReading is phone at work before it sends: it has read n of its of
// photos. None to read, it is over; a minute of silence is too.
func BackupReading(phone Phone, n, of int) {
	backups.Lock()
	defer backups.Unlock()
	if of == 0 {
		delete(backups.reading, phone.ID)
		return
	}
	backups.reading[phone.ID] = phoneReading{phone.Name, n, of, time.Now()}
}

// backupAsked notes what a /v1/have told phone: those in neither list are to come,
// those now held are no longer awaited. Nothing left to come, no line.
func backupAsked(phone Phone, hashes []string, held Held) {
	if left, halted := awaitFrom(phone, hashes, held); left >= 0 {
		noteHalt(phone.ID, left, halted == backupPaused)
	}
}

// awaitFrom is backupAsked's change to the runs: what is left to come, and
// why its run is halted. A halted run starts again only when the phone asks
// of a photo to send: Free up space asks of those sent already. With no run
// and none lacking it is -1: the record's word stands, a pause kept across a
// restart of the computer included.
func awaitFrom(phone Phone, hashes []string, held Held) (int, string) {
	backups.Lock()
	defer backups.Unlock()
	known := map[string]bool{}
	for _, h := range append(held.Have, held.Out...) {
		known[h] = true
	}
	lacking := slices.DeleteFunc(slices.Clone(hashes), func(h string) bool { return known[h] })
	r := backups.runs[phone.ID]
	if r == nil && len(lacking) == 0 {
		return -1, ""
	}
	if r == nil || r.quiet() || r.halted != "" && len(lacking) > 0 {
		r = &backupRun{missing: map[string]bool{}}
	}
	for _, h := range hashes {
		delete(r.missing, h)
	}
	for _, h := range lacking {
		r.missing[h] = true
	}
	r.name = phone.Name
	if r.halted == "" {
		r.last = time.Now()
	}
	backups.runs[phone.ID] = r
	if len(r.missing) == 0 {
		delete(backups.runs, phone.ID)
		return 0, ""
	}
	// It sends now: said once more, it is reading again.
	if len(lacking) > 0 {
		delete(backups.reading, phone.ID)
	}
	return len(r.missing), r.halted
}

// BackupPaused is Pause, or Resume, on phone, as it says it: a paused
// backup is said at once, with what it has left to bring.
func BackupPaused(phone Phone, paused bool) {
	backups.Lock()
	left := -1
	delete(backups.reading, phone.ID)
	if r := backups.runs[phone.ID]; r != nil {
		left, r.halted, r.last = len(r.missing), "", time.Now()
		if paused {
			r.halted = backupPaused
		}
	}
	backups.Unlock()
	noteHalt(phone.ID, left, paused)
}

// noteHalt keeps in phone id's record what its backup has left to bring,
// and whether it is paused: written when a run is asked, halts or ends, not
// at each photo. A left below 0 keeps the one written.
func noteHalt(id string, left int, paused bool) {
	errUnchanged := errors.New("nothing to write")
	_, err := UpdatePhones(func(p *Phones) error {
		i := slices.IndexFunc(p.Phones, func(ph Phone) bool { return ph.ID == id })
		if i < 0 {
			return errUnchanged
		}
		ph := &p.Phones[i]
		if left < 0 {
			left = ph.Left
		}
		if ph.Left == left && ph.Paused == paused {
			return errUnchanged
		}
		ph.Left, ph.Paused = left, paused
		return nil
	})
	if err != nil && !errors.Is(err, errUnchanged) {
		log.Printf("phone %s: what is left not kept: %v", id, err)
	}
}

// backupSending notes a PUT of phone's begun: a halted run goes again, the
// phone sends. The function it gives notes its end, filed or not, or cut
// off: the phone gone halfway, the run is stopped at once. Only a photo the
// run awaits is counted, once.
func backupSending(phone Phone) func(hash string, filed, cut bool) {
	backups.Lock()
	delete(backups.reading, phone.ID)
	r := backups.runs[phone.ID]
	again := -1
	if r != nil {
		r.sending++
		if r.halted != "" {
			r.halted, again = "", len(r.missing)
		}
	}
	backups.Unlock()
	if again >= 0 {
		noteHalt(phone.ID, again, false)
	}
	return func(hash string, filed, cut bool) {
		left, note := 0, false
		defer func() {
			if note {
				noteHalt(phone.ID, left, false)
			}
		}()
		backups.Lock()
		defer backups.Unlock()
		r := backups.runs[phone.ID]
		if r == nil {
			return
		}
		r.sending = max(r.sending-1, 0)
		r.last = time.Now()
		if filed && r.missing[hash] {
			delete(r.missing, hash)
			r.done++
		}
		switch {
		// The last one in: nothing is left.
		case len(r.missing) == 0:
			delete(backups.runs, phone.ID)
			note = true
		case cut && r.sending == 0 && r.halted == "":
			r.halted, left, note = backupStopped, len(r.missing), true
		}
	}
}

// forgetBackup drops phone id's run: unpaired, it is nobody's line.
func forgetBackup(id string) {
	backups.Lock()
	defer backups.Unlock()
	delete(backups.runs, id)
	delete(backups.reading, id)
}

// BackingNow is each phone's backup under way or halted, by name: one
// halted whose phone is back and reading is at work.
func BackingNow() []Backing {
	stopped := map[string]int{}
	// Kept once the lock is let go: a stopped run says, in its phone's
	// record, what it did not bring.
	defer func() {
		for id, left := range stopped {
			noteHalt(id, left, false)
		}
	}()
	backups.Lock()
	defer backups.Unlock()
	maps.DeleteFunc(backups.reading, func(_ string, r phoneReading) bool { return time.Since(r.last) > backupQuiet })
	out := []Backing{}
	for id, r := range backups.runs {
		if r.quiet() {
			r.halted = backupStopped
			stopped[id] = len(r.missing)
		}
		if _, reads := backups.reading[id]; reads && r.halted != "" {
			continue
		}
		out = append(out, Backing{ID: id, Name: r.name, Done: r.done, Of: r.done + len(r.missing), State: r.halted})
	}
	for id, r := range backups.reading {
		if run := backups.runs[id]; run == nil || run.halted != "" {
			out = append(out, Backing{ID: id, Name: r.name, Done: r.n, Of: r.of, State: backupReading})
		}
	}
	slices.SortFunc(out, func(a, b Backing) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	return out
}
