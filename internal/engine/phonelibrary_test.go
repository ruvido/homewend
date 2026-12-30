// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/ruvido/homewend/internal/library"
)

// turnsRun asks turns for phones, in a bubble with the turns cleared and room
// for three pictures at once; those given are in began.
type turnsRun struct {
	began chan func()
	asked int
}

// ask has a turn asked for the phone id, and waits until it is given or waits.
func (r *turnsRun) ask(turn func(context.Context, Phone) (func(), error), id string) {
	r.asked++
	go func() {
		if end, err := turn(context.Background(), Phone{ID: id}); err == nil {
			r.began <- end
		}
	}()
	synctest.Wait()
}

// end ends the turn given first, and waits for the next to be given.
func (r *turnsRun) end() {
	r.asked--
	(<-r.began)()
	synctest.Wait()
}

// turnsTest runs test, then ends the turns it left given or waiting.
func turnsTest(t *testing.T, test func(r *turnsRun)) {
	synctest.Test(t, func(t *testing.T) {
		defer func(n, m int) { allMaking.n, screening.n = n, m }(allMaking.n, screening.n)
		allMaking.n, screening.n = 3, 3
		for _, tt := range []*turns{&making, &screening, &allMaking} {
			tt.of.Clear()
			defer tt.of.Clear()
		}
		loads.Clear()
		defer loads.Clear()
		r := &turnsRun{began: make(chan func(), 10)}
		test(r)
		for r.asked > 0 {
			r.end()
		}
	})
}

// A phone has two pictures made at once, another its own two, and all of them
// leave the window a slot where there are two; one that goes waits no more.
func TestAPhoneHasTwoPicturesMadeAtOnce(t *testing.T) {
	turnsTest(t, func(r *turnsRun) {
		for range 3 {
			r.ask(phoneTurn, "ron")
		}
		if len(r.began) != 2 {
			t.Errorf("one phone has %d made at once", len(r.began))
		}
		r.ask(phoneTurn, "ann")
		r.ask(phoneTurn, "ann")
		if len(r.began) != 3 {
			t.Errorf("all the phones have %d made at once", len(r.began))
		}
		gone, leave := context.WithCancel(context.Background())
		leave()
		if _, err := phoneTurn(gone, Phone{ID: "ron"}); !errors.Is(err, context.Canceled) {
			t.Errorf("a phone gone: %v", err)
		}
	})
}

// A phone's screen copies, asked four at once, take every slot the phones
// have; another picture it asks waits for one of them at most, and no other
// begins while it waits. One whose phone goes leaves its turn.
func TestScreenCopiesLeaveATurnForThePhotoLookedAt(t *testing.T) {
	turnsTest(t, func(r *turnsRun) {
		for range 4 {
			r.ask(screenTurn, "ron")
		}
		if len(r.began) != 3 {
			t.Errorf("%d screen copies made at once, want 3", len(r.began))
		}
		r.ask(phoneTurn, "ron")
		r.end()
		if len(r.began) != 3 {
			t.Errorf("%d made after one copy ended, want two copies and the photo looked at", len(r.began))
		}
		for r.asked > 0 {
			r.end()
		}
		// Every slot taken by other phones: a screen copy waits, and its phone goes.
		for _, id := range []string{"ann", "ann", "bob"} {
			r.ask(phoneTurn, id)
		}
		gone, leave := context.WithCancel(context.Background())
		ended := make(chan error)
		go func() {
			_, err := screenTurn(gone, Phone{ID: "ron"})
			ended <- err
		}()
		synctest.Wait()
		leave()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Errorf("a phone gone: %v", err)
		}
		l := loadOf(Phone{ID: "ron"})
		l.Lock()
		if l.screens != 0 || othersAsked.Load() != 3 {
			t.Errorf("a turn left counted: %d screen copies, %d others", l.screens, othersAsked.Load())
		}
		l.Unlock()
	})
}

// Another phone's small copy goes before a phone's next screen copy, as its
// own would.
func TestAnotherPhonesPictureGoesBeforeScreenCopies(t *testing.T) {
	turnsTest(t, func(r *turnsRun) {
		for range 4 {
			r.ask(screenTurn, "ron")
		}
		r.ask(phoneTurn, "ann")
		r.end()
		l := loadOf(Phone{ID: "ron"})
		l.Lock()
		defer l.Unlock()
		if len(r.began) != 3 || l.screens != 2 {
			t.Errorf("%d made, %d of them ron's screen copies; want ann's picture and two copies", len(r.began), l.screens)
		}
	})
}

// A phone is told how a photo was taken, and the messaging app one came
// through.
func TestAPhoneIsToldHowAPhotoCame(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	shot, err := os.ReadFile(filepath.Join("..", "library", "testdata", "shot.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	phone := Phone{ID: "p1", Name: "Pixel", Profile: "ron"}
	info := func(name string, data []byte) PhoneInfo {
		hash := hashText(string(data))
		if _, err := ReceivePhoto(context.Background(), phone, hash, name, int64(len(data)), Day{}, bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		got, err := PhoneInfoOf(context.Background(), phone, hash)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := info("DSCF0001.jpg", shot); got.Camera != "FUJIFILM X-T3" || got.Shot != (library.Shot{FNumber: 2.8, Exposure: 1.0 / 250, ISO: 400, Focal: 23}) || got.App != "" {
		t.Errorf("camera photo %+v", got)
	}
	if got := info("IMG-20240101-WA0001.jpg", []byte("chat")); got.App != "whatsapp" {
		t.Errorf("WhatsApp photo %+v, want app whatsapp", got)
	}
}
