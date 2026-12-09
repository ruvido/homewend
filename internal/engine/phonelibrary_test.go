// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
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
		defer func(n int) { allMaking.n = n }(allMaking.n)
		allMaking.n = 3
		for _, tt := range []*turns{&making, &screening, &allMaking} {
			tt.of.Clear()
			defer tt.of.Clear()
		}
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

// A phone's screen copies, asked four at once, have one made at a time: its
// other turn is for the photo looked at. One whose phone goes leaves its turn.
func TestScreenCopiesLeaveATurnForThePhotoLookedAt(t *testing.T) {
	turnsTest(t, func(r *turnsRun) {
		r.ask(phoneTurn, "ron")
		r.ask(phoneTurn, "ron")
		// Both turns taken: a screen copy waits for one, holding its own.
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
		r.end()
		r.end()
		for range 4 {
			r.ask(screenTurn, "ron")
		}
		if len(r.began) != 1 {
			t.Errorf("%d screen copies made at once", len(r.began))
		}
		r.ask(phoneTurn, "ron")
		if len(r.began) != 2 {
			t.Error("the photo looked at waits for the screen copies")
		}
	})
}
