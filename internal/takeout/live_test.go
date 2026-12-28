// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package takeout_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/gphotos"
	"github.com/ruvido/homewend/internal/session"
	"github.com/ruvido/homewend/internal/takeout"
)

// rehearsal is a page on which the form is filled for real and never sent:
// the one press that would send it, on the step that says how often to
// export, is kept back.
type rehearsal struct {
	*session.Page
	reached bool
}

func (r *rehearsal) Click(x, y float64) error {
	var last bool
	if err := r.Eval(`(() => {
		const deep = (root) => [...root.querySelectorAll('*')].some(el =>
			(el.name === 'scheduleoptions' && el.getBoundingClientRect().width > 0) || (el.shadowRoot && deep(el.shadowRoot)))
		return deep(document) })()`, &last); err != nil {
		return err
	}
	if last {
		r.reached = true
		return nil
	}
	return r.Page.Click(x, y)
}

// TestGoogleIsAsWeKnowIt reads the pages of Google this program depends on,
// with an account signed in here, and says when one has changed. Google does
// not announce it: run every day, it is known before anyone's download
// stops. Nothing is asked of Google and nothing is downloaded.
//
//	HOMEWEND_GOOGLE_ACCOUNT=google/<address> go test ./internal/takeout -run GoogleIsAsWeKnowIt
func TestGoogleIsAsWeKnowIt(t *testing.T) {
	id := os.Getenv("HOMEWEND_GOOGLE_ACCOUNT")
	if id == "" {
		t.Skip("HOMEWEND_GOOGLE_ACCOUNT names no account")
	}
	sess, err := engine.AccountSession(id)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	in, err := takeout.SignedIn(sess)
	if err != nil {
		t.Fatal("unreached:", err)
	}
	if !in {
		t.Fatal("signed out")
	}
	check := func(name, url string, read func(*testing.T, *session.Page) error) {
		t.Run(name, func(t *testing.T) {
			page, err := sess.Headless(ctx, url)
			if errors.Is(err, session.ErrUnreached) {
				t.Fatal("unreached:", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer page.Close()
			if err := read(t, page); err != nil {
				t.Error(err)
			}
		})
	}
	t.Run("takeouts", func(t *testing.T) {
		if _, err := takeout.Exports(sess); err != nil {
			t.Error(err)
		}
	})
	var newest int
	check("years", gphotos.URL, func(t *testing.T, p *session.Page) error {
		years, err := gphotos.CountYears(p)
		if err == nil && len(years) == 0 {
			return errors.New("no year counted")
		}
		if err == nil {
			newest = years[0].Year
		}
		return err
	})
	for name, year := range map[string]*int{"one-year": &newest, "everything": new(int)} {
		check(name, takeout.PhotosURL, func(t *testing.T, p *session.Page) error {
			if name == "one-year" && *year == 0 {
				*year = time.Now().Year()
			}
			r := &rehearsal{Page: p}
			if err := takeout.CreateExport(r, *year); err != nil {
				return err
			}
			if !r.reached {
				return errors.New("the last step was not reached")
			}
			return nil
		})
	}
}
