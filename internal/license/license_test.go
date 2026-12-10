// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package license_test

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/license"
	"github.com/ruvido/homewend/internal/license/licensetest"
)

// BIP39's own 128-bit vectors (github.com/trezor/python-mnemonic, vectors.json).
var vectors = []struct{ entropy, words string }{
	{"00000000000000000000000000000000", "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"},
	{"7f7f7f7f7f7f7f7f7f7f7f7f7f7f7f7f", "legal winner thank year wave sausage worth useful legal winner thank yellow"},
	{"80808080808080808080808080808080", "letter advice cage absurd amount doctor acoustic avoid letter advice cage above"},
	{"ffffffffffffffffffffffffffffffff", "zoo zoo zoo zoo zoo zoo zoo zoo zoo zoo zoo wrong"},
	{"9e885d952ad362caeb4efe34a8e91bd2", "ozone drill grab fiber curtain grace pudding thank cruise elder eight picnic"},
	{"c0ba5a8e914111210f2bd131f3d5e08d", "scheme spot photo card baby mountain device kick cradle pact join borrow"},
	{"23db8160a31d3e0dca3688ed941adbf3", "cat swing flag economy stadium alone churn speed unique patch report train"},
	{"f30f8c1da665478f49b001d94c5fc452", "vessel ladder alter error federal sibling chat ability sun glass valve picture"},
}

func seedOf(t *testing.T, h string) license.Seed {
	var s license.Seed
	if b, err := hex.DecodeString(h); err != nil || copy(s[:], b) != 16 {
		t.Fatalf("seed %q", h)
	}
	return s
}

// A seed is BIP39's words, and the words give the seed back.
func TestSeedWords(t *testing.T) {
	for _, v := range vectors {
		seed := seedOf(t, v.entropy)
		if got := strings.Join(license.SeedWords(seed), " "); got != v.words {
			t.Errorf("%s: %q, want %q", v.entropy, got, v.words)
		}
		if got, err := license.SeedFromWords(strings.Fields(strings.ToUpper(v.words))); err != nil || got != seed {
			t.Errorf("%s back: %x %v", v.entropy, got, err)
		}
	}
	for _, bad := range []string{
		"abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon", // checksum
		"abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon",         // 11
		"abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon homewend",
	} {
		if _, err := license.SeedFromWords(strings.Fields(bad)); !errors.Is(err, license.ErrBadWords) {
			t.Errorf("%q: %v, want ErrBadWords", bad, err)
		}
	}
}

// The same seed is the same library id, on any computer.
func TestASeedIsOneLibraryID(t *testing.T) {
	key, err := license.NewKey(seedOf(t, "000102030405060708090a0b0c0d0e0f"))
	if err != nil {
		t.Fatal(err)
	}
	if id := key.ID(); id != fixedID {
		t.Errorf("id %q, want %q", id, fixedID)
	}
	other, _ := license.NewKey(seedOf(t, "000102030405060708090a0b0c0d0e0e"))
	if other.ID() == fixedID {
		t.Error("another seed, the same id")
	}
}

// fixedID was worked out apart from this code, from the contract alone.
const fixedID = "Ay3PheVnVDC8C5F6eaoJsXj7SiFdXXaI76s8fRi_VCs"

// Every call is signed with a nonce the server checks; a refusal is its
// code, a server down or failing is no answer.
func TestTheClientTalksAsTheContractSays(t *testing.T) {
	s := licensetest.New(t)
	key, _ := license.NewKey(seedOf(t, "000102030405060708090a0b0c0d0e0f"))
	ctx := context.Background()

	if st, err := license.License(ctx, key); err != nil || st.Plan != "none" || st.Paid() || st.Manage != nil {
		t.Fatalf("license: %+v %v", st, err)
	}
	if _, err := license.Seat(ctx, key, "p1", "install-1", "ann"); !license.Refused(err, "no_license") {
		t.Errorf("a seat with no license: %v", err)
	}
	permit, err := license.Trial(ctx, key, "p1", "install-1", "ann")
	if p, perr := license.ReadPermit(permit); err != nil || perr != nil || p.Phone != "p1" || p.Library != key.ID() || p.Exp == 0 {
		t.Errorf("trial: %+v %v %v", p, err, perr)
	}
	if got := payloadOf(t, permit); got["license"] != "trial" || got["plan"] != "trial" || got["owner"] != "ann" || got["install"] != "install-1" {
		t.Errorf("a trial permit's license: %v", got)
	}
	st, err := license.License(ctx, key)
	if err != nil || st.Plan != "trial" || st.State != "active" || st.Expires == nil || len(st.Phones) != 1 ||
		st.Phones[0].Phone != "p1" || st.Phones[0].Expires != *st.Expires {
		t.Errorf("a trial's license: %+v %v", st, err)
	}
	s.Lock()
	s.Trials[key.ID()] = time.Now().Add(-time.Hour).Unix()
	s.Unlock()
	if st, err := license.License(ctx, key); err != nil || st.Plan != "trial" || st.State != "expired" || st.Paid() || len(st.Phones) != 1 {
		t.Errorf("a trial over: %+v %v", st, err)
	}
	s.Lock()
	s.Trials[key.ID()] = *st.Expires
	s.Unlock()
	if _, err := license.Trial(ctx, key, "p2", "install-2", "ann"); !license.Refused(err, "trial_used") {
		t.Errorf("a second trial: %v", err)
	}
	if _, err := license.Checkout(ctx, key, "weekly"); !license.Refused(err, "bad_plan") {
		t.Errorf("a plan not sold: %v", err)
	}
	if url, err := license.Checkout(ctx, key, "family"); err != nil || !strings.Contains(url, key.ID()) {
		t.Errorf("checkout: %q %v", url, err)
	}
	s.Lock()
	s.Plans[key.ID()] = "yearly"
	s.Unlock()
	if st, err := license.License(ctx, key); err != nil || !st.Paid() || st.Expires == nil || st.Manage != nil {
		t.Errorf("bought: %+v %v", st, err)
	}
	s.Lock()
	s.Manage = "https://seller.example/manage"
	s.Unlock()
	if st, err := license.License(ctx, key); err != nil || st.Manage == nil || *st.Manage != s.Manage {
		t.Errorf("bought, with a page to manage it: %+v %v", st, err)
	}
	if got, err := license.Plans(ctx); err != nil || len(got) != 4 || got[0] != (license.Price{Plan: "monthly", Price: "4.99", Currency: "EUR"}) {
		t.Errorf("plans: %+v %v", got, err)
	}
	if permit, err := license.Seat(ctx, key, "p2", "install-2", "ann"); err != nil || payloadOf(t, permit)["license"] != "lic-"+key.ID() ||
		payloadOf(t, permit)["owner"] != "ann" || payloadOf(t, permit)["install"] != "install-2" {
		t.Errorf("a seat: %v %v", payloadOf(t, permit), err)
	}
	if _, err := license.Seat(ctx, key, "p3", "install-3", "bob"); !license.Refused(err, "other_person") {
		t.Errorf("a second person on one seat: %v", err)
	}
	if got, err := license.Refresh(ctx, key, []string{"p1", "p2", "p9"}); err != nil || len(got) != 2 || got["p2"] == "" {
		t.Errorf("refresh: %v %v", got, err)
	}
	if err := license.Release(ctx, key, "p2"); err != nil {
		t.Errorf("release: %v", err)
	}
	if err := license.Release(ctx, key, "p2"); !license.Refused(err, "unknown_phone") {
		t.Errorf("release again: %v", err)
	}
	if got := s.Count("/v1/challenge"); got != s.Count("/v1/license")+s.Count("/v1/seat")+s.Count("/v1/trial")+
		s.Count("/v1/checkout")+s.Count("/v1/refresh")+s.Count("/v1/release") {
		t.Errorf("%d nonces asked, not one a call", got)
	}

	// Only a code of the contract's is a refusal: a proxy's page or a
	// server busy is no answer.
	for _, status := range []int{http.StatusBadGateway, http.StatusNotFound, http.StatusTooManyRequests} {
		failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if status == http.StatusTooManyRequests {
				w.WriteHeader(status)
				w.Write([]byte(`{"error":"slow_down"}`))
				return
			}
			http.Error(w, "not here", status)
		}))
		license.BaseURL = failing.URL
		if _, err := license.License(ctx, key); !errors.Is(err, license.ErrNoAnswer) {
			t.Errorf("a %d: %v, want ErrNoAnswer", status, err)
		}
		failing.Close()
	}
	s.Close()
	license.BaseURL = s.URL
	if _, err := license.License(ctx, key); !errors.Is(err, license.ErrNoAnswer) {
		t.Errorf("a server down: %v, want ErrNoAnswer", err)
	}
}

// The fake server refuses a signature that is not the call's, and a nonce
// used once: what passes it is signed as the contract says.
func TestTheServerChecksNonceAndSignature(t *testing.T) {
	s := licensetest.New(t)
	res, err := http.Post(s.URL+"/v1/challenge", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	var challenge struct{ Nonce string }
	json.NewDecoder(res.Body).Decode(&challenge)
	res.Body.Close()
	refused := func() string {
		req, _ := http.NewRequest("GET", s.URL+"/v1/license", nil)
		req.Header.Set("HW-Nonce", challenge.Nonce)
		req.Header.Set("HW-Key", "BAAA")
		req.Header.Set("HW-Sig", "MEUC")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var e struct{ Error string }
		json.NewDecoder(res.Body).Decode(&e)
		return e.Error
	}
	if got := refused(); got != "bad_signature" {
		t.Errorf("a bad signature: %q", got)
	}
	if got := refused(); got != "bad_nonce" {
		t.Errorf("a nonce used again: %q", got)
	}
}

// A subscription past its end stands no more: no seat, no permit renewed,
// and the license says when it ended.
func TestAPlanEnded(t *testing.T) {
	s := licensetest.New(t)
	key, _ := license.NewKey(seedOf(t, "000102030405060708090a0b0c0d0e0f"))
	ctx := context.Background()
	ended := time.Now().AddDate(0, 0, -9).Unix()
	s.Plans[key.ID()], s.Ends[key.ID()], s.Seated[key.ID()] = "yearly", ended, []licensetest.Seat{{Phone: "p1"}}

	if st, err := license.License(ctx, key); err != nil || st.State != "expired" || st.Paid() || st.Expires == nil || *st.Expires != ended {
		t.Errorf("license: %+v %v", st, err)
	}
	if _, err := license.Seat(ctx, key, "p1", "install-1", "ann"); !license.Refused(err, "no_license") {
		t.Errorf("a seat after the end: %v", err)
	}
	if got, err := license.Refresh(ctx, key, []string{"p1"}); err != nil || len(got) != 0 {
		t.Errorf("refresh after the end: %v %v", got, err)
	}
}

// A subscription just past its end is in grace for 7 days: seats and
// renewals go on, each permit ending with the grace.
func TestAPlanInGrace(t *testing.T) {
	s := licensetest.New(t)
	key, _ := license.NewKey(seedOf(t, "000102030405060708090a0b0c0d0e0f"))
	ctx := context.Background()
	ended := time.Now().AddDate(0, 0, -2).Unix()
	graceEnd := ended + 7*24*60*60
	s.Plans[key.ID()], s.Ends[key.ID()], s.Seated[key.ID()] = "monthly", ended, []licensetest.Seat{{Phone: "p1"}}

	if st, err := license.License(ctx, key); err != nil || st.State != "grace" || !st.Paid() || *st.Expires != ended ||
		len(st.Phones) != 1 || st.Phones[0].Expires != graceEnd {
		t.Errorf("license: %+v %v", st, err)
	}
	if permit, err := license.Seat(ctx, key, "p1", "install-1", "ann"); err != nil || payloadOf(t, permit)["exp"] != float64(graceEnd) {
		t.Errorf("a seat in grace: %v %v", payloadOf(t, permit), err)
	}
	if got, err := license.Refresh(ctx, key, []string{"p1"}); err != nil || payloadOf(t, got["p1"])["exp"] != float64(graceEnd) {
		t.Errorf("refresh in grace: %v %v", got, err)
	}
}

// While the beta is open a library with no license has it, 4 seats with
// permits of 14 days; closed, the library has none and nothing is renewed.
func TestTheBeta(t *testing.T) {
	s := licensetest.New(t)
	key, _ := license.NewKey(seedOf(t, "000102030405060708090a0b0c0d0e0f"))
	ctx := context.Background()
	s.Beta = true

	if st, err := license.License(ctx, key); err != nil || st.Plan != "beta" || st.State != "active" || st.Expires != nil ||
		st.Seats != 4 || !st.Paid() {
		t.Errorf("license: %+v %v", st, err)
	}
	for _, p := range []string{"p1", "p2", "p3", "p4"} {
		permit, err := license.Seat(ctx, key, p, "install-"+p, "owner-"+p)
		got := payloadOf(t, permit)
		if exp, _ := got["exp"].(float64); err != nil || got["plan"] != "beta" || time.Until(time.Unix(int64(exp), 0)) < 13*24*time.Hour ||
			time.Until(time.Unix(int64(exp), 0)) > 14*24*time.Hour {
			t.Errorf("a beta seat: %v %v", got, err)
		}
	}
	if _, err := license.Seat(ctx, key, "p5", "install-p5", "owner-p5"); !license.Refused(err, "other_person") {
		t.Errorf("a fifth person: %v", err)
	}
	if err := license.Release(ctx, key, "p4"); err != nil {
		t.Errorf("release: %v", err)
	}
	if got, err := license.Refresh(ctx, key, []string{"p1"}); err != nil || payloadOf(t, got["p1"])["plan"] != "beta" {
		t.Errorf("refresh: %v %v", got, err)
	}

	s.Lock()
	s.Beta = false
	s.Unlock()
	if st, err := license.License(ctx, key); err != nil || st.Plan != "none" || st.Paid() {
		t.Errorf("closed: %+v %v", st, err)
	}
	if got, err := license.Refresh(ctx, key, []string{"p1"}); err != nil || len(got) != 0 {
		t.Errorf("refresh, closed: %v %v", got, err)
	}
	if _, err := license.Seat(ctx, key, "p1", "install-p1", "owner-p1"); !license.Refused(err, "no_license") {
		t.Errorf("a seat, closed: %v", err)
	}
	if _, err := license.Trial(ctx, key, "p1", "install-1", "owner-p1"); err != nil {
		t.Errorf("a trial after the beta: %v", err)
	}
}

// A seat is a person's: their first phone is free, then 3 changes in 12
// months; the same phone again is no change; a person new to a full plan
// needs another seat; a seat from before seats were people takes no place.
func TestSeatsArePeople(t *testing.T) {
	s := licensetest.New(t)
	key, _ := license.NewKey(seedOf(t, "000102030405060708090a0b0c0d0e0f"))
	ctx := context.Background()
	lib := key.ID()
	s.Plans[lib], s.Seated[lib] = "lifetime", []licensetest.Seat{{Phone: "old"}}
	seat := func(phone, install, owner string) error {
		_, err := license.Seat(ctx, key, phone, install, owner)
		return err
	}

	for i, install := range []string{"pixel", "iphone", "pixel", "fold", "flip"} {
		if err := seat(fmt.Sprint("p", i), install, "james"); err != nil {
			t.Fatalf("phone %d of james: %v", i, err)
		}
	}
	if err := seat("p9", "tab", "james"); !license.Refused(err, "no_changes") {
		t.Errorf("a fourth change: %v", err)
	}
	if err := seat("p9", "flip", "james"); err != nil {
		t.Errorf("the same phone again: %v", err)
	}
	if err := seat("p9", "pixel-2", "luca"); !license.Refused(err, "other_person") {
		t.Errorf("another person: %v", err)
	}
	st, err := license.License(ctx, key)
	if err != nil || len(st.People) != 1 || st.People[0].Owner != "james" || st.People[0].Changes != 0 {
		t.Errorf("people: %+v %v", st.People, err)
	}
	// A year on, the changes come back.
	s.Lock()
	for i := range s.Changes[lib] {
		s.Changes[lib][i].At = s.Changes[lib][i].At.AddDate(-1, 0, -1)
	}
	s.Unlock()
	if err := seat("p9", "tab", "james"); err != nil {
		t.Errorf("a change a year on: %v", err)
	}
	if st, _ := license.License(ctx, key); len(st.People) != 1 || st.People[0].Changes != 2 {
		t.Errorf("people a year on: %+v", st.People)
	}

	// More seats than the plan's, as a beta that bought Lifetime keeps: the
	// one seen last is in use, the other waits for a release.
	s.Lock()
	s.Changes[lib] = []licensetest.Change{{Owner: "ann", Install: "a", Plan: "beta", At: time.Now()}}
	s.Seated[lib] = []licensetest.Seat{{Owner: "ann", Phone: "a", Install: "a", Seen: 1}, {Owner: "bob", Phone: "b", Install: "b"}}
	s.Unlock()
	if err := seat("b", "b", "bob"); !license.Refused(err, "no_seat") {
		t.Errorf("a seat past the plan's: %v", err)
	}
	if err := license.Release(ctx, key, "a"); err != nil {
		t.Fatal(err)
	}
	if err := seat("b", "b", "bob"); err != nil {
		t.Errorf("a seat once another is released: %v", err)
	}
	if err := seat("a", "a", "ann"); !license.Refused(err, "other_person") {
		t.Errorf("a second person on Lifetime: %v", err)
	}
}

// payloadOf is permit's whole payload, fields the desktop does not read
// included.
func payloadOf(t *testing.T, permit string) map[string]any {
	t.Helper()
	var p map[string]any
	parts := strings.Split(permit, ".")
	if len(parts) != 3 {
		return p
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(raw, &p)
	return p
}
