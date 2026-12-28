// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package takeout_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/session"
	"github.com/ruvido/homewend/internal/takeout"
)

// Takeout's form in a page of its own, with what the code finds it by. %s
// opens the content picker's dialog, %s is its OK.
const formPage = `<!doctype html><body>
<div id="one"><input type="checkbox" checked>
<button jsname="DNRMdf" onclick="pick.hidden = false">All photo albums included</button>
<button jsaction="click:h5M12e" onclick="one.hidden = true; two.hidden = false">Next step</button></div>
%s
<button jsname="Si7An" onclick="pick.querySelectorAll('input').forEach(b => b.checked = false)">Deselect all</button>
<input type="checkbox" checked name="Greece" value="EhJKEAix95HUnAwRYSL6vIFJCl0">
<input type="checkbox" checked name="Photos from 2025" value="EgUyAwjpDw">
<input type="checkbox" checked name="Photos from 2026" value="EgUyAwjqDw">
<button onclick="pick.querySelectorAll('input').forEach(b => b.checked = true)">Cancel</button>
<button %s onclick="pick.hidden = true">OK</button>
</div></div>
<div id="two" hidden>
<input type="radio" name="scheduleoptions" value="1" checked><input type="radio" name="scheduleoptions" value="5"><input type="radio" name="scheduleoptions" value="2">
<div role="combobox" jsname="oYxtQd">Send link</div><div role="combobox" jsname="oYxtQd">.zip</div><div role="combobox" jsname="oYxtQd">2 GB</div>
<button jsaction="click:h5M12e" onclick="document.title = 'sent ' + [...pick.querySelectorAll('input:checked')].map(b => b.name)">Create export</button></div>`

// Google draws the content picker in more than one way, and each is known.
// Runs a real browser, with no window.
func TestTheFormIsFoundInThePage(t *testing.T) {
	for name, p := range map[string][2]string{
		"2026-09-26": {`<div><div id="pick" hidden jsname="XweNkc" role="dialog">`, `data-id="EBS5u"`},
		"2026-12-28": {`<div id="pick" hidden jsname="XweNkc"><div role="dialog">`, `data-mdc-dialog-action="ok"`},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprintf(w, formPage, p[0], p[1])
			}))
			defer srv.Close()
			sess, err := session.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			page, err := sess.Headless(ctx, srv.URL)
			if err != nil {
				t.Skipf("no Chromium-based browser here: %v", err)
			}
			defer page.Close()
			if err := takeout.CreateExport(page, 2025); err != nil {
				t.Fatal(err)
			}
			var title string
			for i := 0; i < 20 && title == ""; i++ {
				if err := page.Eval(`document.title`, &title); err != nil {
					t.Fatal(err)
				}
				time.Sleep(100 * time.Millisecond)
			}
			if title != "sent Photos from 2025" {
				t.Fatalf("the page says %q; want the year alone sent", title)
			}
		})
	}
}
