// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package gphotos

import (
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

// page answers the count with what it was given.
type page string

func (p page) Eval(_ string, out any) error { return json.Unmarshal([]byte(p), out) }

func TestCountYearsNewestFirst(t *testing.T) {
	got, err := CountYears(page(`{"Years":{"2019":[6690,685],"2025":[32,0],"2007":[2,0]},"Pages":72}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []Year{{2025, 32, 0}, {2019, 6690, 685}, {2007, 2, 0}}
	if len(got) != len(want) {
		t.Fatalf("got %v; want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v; want %v", got, want)
		}
	}
}

func TestCountYearsWithoutTheSessionSaysThePageChanged(t *testing.T) {
	if _, err := CountYears(page(`{"Missing":true}`)); !errors.Is(err, ErrPageChanged) {
		t.Fatalf("got %v; want ErrPageChanged", err)
	}
}

// google runs the count's own script in node, on a page of Google Photos
// that loses the second page as many times as failures says.
type google struct{ failures string }

func (g google) Eval(script string, out any) error {
	cmd := exec.Command("node", "-e", `
globalThis.window = { WIZ_global_data: { SNlM0e: 'a', FdrFJe: 'b', cfb2h: 'c', eptZe: '/d/' } }
globalThis.location = { origin: 'https://example.com', pathname: '/' }
globalThis.setTimeout = f => queueMicrotask(f)
let lost = 0, asked = 0
const pages = [[[['x', 0, 1577880000000, 0, 0, {}]], 'next'], [[['y', 0, 1546344000000, 0, 0, { 76647426: 1 }]], null]]
globalThis.fetch = async () => {
  if (asked === 1 && lost < `+g.failures+`) { lost++; throw new TypeError('Failed to fetch') }
  return { status: 200, text: async () => JSON.stringify([['wrb.fr', 'lcxiM', JSON.stringify(pages[asked++])]]) }
}
`+script+`.then(a => console.log(JSON.stringify(a)), e => { console.error(String(e)); process.exit(1) })`)
	data, err := cmd.CombinedOutput()
	if err != nil {
		return errors.New(strings.TrimSpace(string(data)))
	}
	return json.Unmarshal(data, out)
}

func TestCountYearsAsksAgainForALostPage(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node here")
	}
	got, err := CountYears(google{"3"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (Year{2020, 1, 0}) || got[1] != (Year{2019, 1, 1}) {
		t.Fatalf("got %v; want one photo of 2020 and one video of 2019", got)
	}
	if _, err := CountYears(google{"Infinity"}); err == nil {
		t.Fatal("a page that never answers was counted")
	}
}
