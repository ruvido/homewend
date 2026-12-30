// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/license"
	"github.com/ruvido/homewend/internal/license/licensetest"
)

// licensed is a library chosen and a fake license server.
func licensed(t *testing.T) *licensetest.Server {
	t.Helper()
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	pairing.phone = ""
	helloAgain()
	return server(t)
}

// server is a license server for the test: the work in the background that
// asks it ends before it does.
func server(t *testing.T) *licensetest.Server {
	t.Helper()
	s := licensetest.New(t)
	t.Cleanup(Settle)
	return s
}

// helloAgain lets every phone's next hello ask the server.
func helloAgain() {
	helloAsked.Lock()
	clear(helloAsked.at)
	helloAsked.Unlock()
}

// released waits for the background release of n seats in all.
func released(t *testing.T, s *licensetest.Server, n int) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); s.Count("/v1/release") < n; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d seats released, want %d", s.Count("/v1/release"), n)
		}
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if p, _ := LoadPhones(); len(p.Release) == 0 || time.Now().After(end) {
			return
		}
	}
}

// pairPhone pairs a phone into ron with install, or fails the test.
func pairPhone(t *testing.T, install string) Phone {
	t.Helper()
	return pairInto(t, "ron", install)
}

// pairInto pairs a phone into profile with install, or fails the test.
func pairInto(t *testing.T, profile, install string) Phone {
	t.Helper()
	code, err := StartPairing(profile)
	if err != nil {
		t.Fatal(err)
	}
	phone, _, err := Pair(code, "Pixel", install, "")
	if err != nil {
		t.Fatal(err)
	}
	return phone
}

// permitOf reads permit, which is to be for phone of lib.
func permitOf(t *testing.T, permit string, phone Phone) license.Permit {
	t.Helper()
	p, err := license.ReadPermit(permit)
	if lib, _ := PermitOf(phone); err != nil || p.Phone != phone.ID || p.Library != lib || lib == "" {
		t.Fatalf("permit %+v %v, want phone %s of library %q", p, err, phone.ID, lib)
	}
	return p
}

// A library with no license asks it before the QR, its seed made then, and
// the phone pairing gets a trial, the permit kept.
func TestATrialAsAPhonePairs(t *testing.T) {
	s := licensed(t)
	phone := pairPhone(t, "install-1")
	// The seat is asked first: refused for no license, the trial.
	if s.Count("/v1/license") != 1 || s.Count("/v1/seat") != 1 || s.Count("/v1/trial") != 1 {
		t.Errorf("calls: %v", s.Calls)
	}
	permitOf(t, phone.Permit, phone)
	root, _ := ChosenLibrary()
	if _, err := os.Stat(seedPath(root)); err != nil {
		t.Errorf("no seed kept: %v", err)
	}
	if p, _ := LoadPhones(); p.Phones[0].Permit != phone.Permit {
		t.Error("the permit is not kept with the phone")
	}
	held, err := Have(phone, nil)
	if lib, _ := PermitOf(phone); err != nil || held.Library != lib || held.Permit != phone.Permit {
		t.Errorf("have: %+v %v", held, err)
	}
}

// With the beta open a new library's phone takes a beta seat and never asks
// a trial; closed, its permit is renewed no more, and the beta is no plan
// a Recovery Kit would lose.
func TestTheBetaAsksNoTrial(t *testing.T) {
	s := licensed(t)
	s.Beta = true
	phone := pairPhone(t, "install-1")
	if p := permitOf(t, phone.Permit, phone); time.Until(time.Unix(p.Exp, 0)) > 14*24*time.Hour || s.Count("/v1/trial") != 0 {
		t.Errorf("permit %+v, %d trials asked", p, s.Count("/v1/trial"))
	}
	if st, err := License(); err != nil || st.Plan != "beta" || st.Seats != 4 {
		t.Errorf("license: %+v %v", st, err)
	}
	s.Lock()
	s.Beta = false
	s.Unlock()
	if got, err := refresh([]string{phone.ID}); err != nil || len(got) != 0 {
		t.Errorf("renewed after the beta: %v %v", got, err)
	}
	s.Lock()
	s.Beta = true
	s.Unlock()
	if err := Restore(license.SeedWords(license.Seed{1})); err != nil {
		t.Errorf("a kit over the beta: %v", err)
	}
}

// A trial used pairs the phone all the same, with no permit and the reason.
func TestATrialUsedStillPairs(t *testing.T) {
	s := licensed(t)
	pairPhone(t, "install-1")
	phone := pairPhone(t, "install-2")
	if phone.Permit != "" || phone.PermitError != "trial_used" {
		t.Errorf("permit %q, error %q; want none and trial_used", phone.Permit, phone.PermitError)
	}
	if p, _ := LoadPhones(); len(p.Phones) != 2 {
		t.Errorf("%d phones paired, want 2", len(p.Phones))
	}
	if s.Count("/v1/license") != 2 {
		t.Errorf("the license asked %d times for two QRs, want 2", s.Count("/v1/license"))
	}
}

// A phone that sends no install id pairs with no trial or seat asked, and
// no reason: a permit never carries an empty install id. Nor does the
// start's round ask one for it.
func TestNoInstallIDNoTrialNoSeat(t *testing.T) {
	s := licensed(t)
	phone := pairPhone(t, "")
	if phone.Permit != "" || phone.PermitError != "" || s.Count("/v1/trial") != 0 {
		t.Errorf("permit %q, error %q, %d trials asked", phone.Permit, phone.PermitError, s.Count("/v1/trial"))
	}
	key, _ := libraryKey(false)
	s.Plans[key.ID()] = "lifetime"
	phone = pairPhone(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	KeepPermits(ctx)
	if p, _ := LoadPhones(); phone.Permit != "" || p.Phones[1].Permit != "" || p.Phones[1].waiting() || s.Count("/v1/seat") != 0 {
		t.Errorf("%+v, %d seats asked", p.Phones[1], s.Count("/v1/seat"))
	}
}

// With a license, the seat is the person's, asked as the phone pairs; with
// every seat another person's, there is no code to show.
func TestAnotherPersonNoCode(t *testing.T) {
	s := licensed(t)
	key, err := libraryKey(true)
	if err != nil {
		t.Fatal(err)
	}
	s.Plans[key.ID()] = "lifetime"
	phone := pairPhone(t, "install-1")
	permitOf(t, phone.Permit, phone)
	if b := s.Bodies["/v1/seat"][0]; b["owner"] != phone.OwnerID || b["install"] != "install-1" || b["phone"] != phone.ID {
		t.Errorf("seat asked with %v, want owner %s", b, phone.OwnerID)
	}
	if s.Count("/v1/trial") != 0 {
		t.Error("a trial asked with a license")
	}
	// The same person's new phone takes the seat.
	if again := pairPhone(t, "install-2"); again.Permit == "" || again.PermitError != "" {
		t.Errorf("ron's second phone: %+v", again)
	}
	code, err := StartPairing("luca")
	if !errors.Is(err, ErrOtherPerson) || code != "" || Pairing() {
		t.Errorf("a second person on one seat: %q %v, want no code and ErrOtherPerson", code, err)
	}
}

// A seat refused as the phone pairs pairs it all the same, with no permit
// and the reason: a person's fourth phone change in a year, or the seat
// taken by another person while the QR was shown.
func TestASeatRefusedStillPairs(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Plans[key.ID()] = "lifetime"
	for _, install := range []string{"install-1", "install-2", "install-3", "install-4"} {
		if phone := pairPhone(t, install); phone.Permit == "" {
			t.Fatalf("%s: %+v", install, phone)
		}
	}
	phone := pairPhone(t, "install-5")
	if phone.Permit != "" || phone.PermitError != "no_changes" {
		t.Errorf("permit %q, error %q; want none and no_changes", phone.Permit, phone.PermitError)
	}
	s.Lock()
	s.Plans[key.ID()], s.Changes[key.ID()], s.Seated[key.ID()] = "family", nil, nil
	s.Unlock()
	code, err := StartPairing("luca")
	if err != nil {
		t.Fatal(err)
	}
	s.Lock()
	for _, o := range []string{"a", "b", "c", "d"} {
		s.Changes[key.ID()] = append(s.Changes[key.ID()], licensetest.Change{Owner: o, Install: o, Plan: "family", At: time.Now()})
	}
	s.Unlock()
	phone, _, err = Pair(code, "Pixel", "install-9", "")
	if err != nil || phone.Permit != "" || phone.PermitError != "other_person" {
		t.Errorf("%+v %v; want no permit and other_person", phone, err)
	}
	if p, _ := LoadPhones(); len(p.Phones) != 6 || p.Phones[5].PermitError != "other_person" {
		t.Errorf("%d phones paired, the last %+v", len(p.Phones), p.Phones[len(p.Phones)-1])
	}
}

// Hello renews a permit near its end; the server down, the one there is is
// handed over at once.
func TestHelloNeverWaitsOnTheServer(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Plans[key.ID()] = "lifetime"
	phone := pairPhone(t, "install-1")
	if got := RenewPermit(phone); got.Permit != phone.Permit || s.Count("/v1/refresh") != 0 {
		t.Error("a permit good for a year renewed")
	}
	soon := s.Permit(key.ID(), phone.ID, time.Now().Add(2*24*time.Hour).Unix())
	phone.Permit = soon
	helloAgain()
	renewed := RenewPermit(phone)
	if renewed.Permit == soon || permitOf(t, renewed.Permit, phone).Exp < time.Now().Add(renewWithin).Unix() {
		t.Error("a permit ending in two days not renewed")
	}
	if p, _ := LoadPhones(); p.Phones[0].Permit != renewed.Permit {
		t.Error("the renewed permit is not kept")
	}
	if RenewPermit(phone); s.Count("/v1/refresh") != 1 {
		t.Error("a second hello within the hour asked the server")
	}
	helloAgain()
	if phone.Permit = s.Permit(key.ID(), phone.ID, time.Now().Add(-time.Hour).Unix()); RenewPermit(phone).Permit != phone.Permit || s.Count("/v1/refresh") != 1 {
		t.Error("an ended permit asked at hello, not left to the daily round")
	}
	phone.Permit = soon
	helloAgain()
	s.Close()
	start := time.Now()
	if got := RenewPermit(phone); got.Permit != soon || time.Since(start) > time.Second {
		t.Errorf("the server down: %v, the permit changed: %v", time.Since(start), got.Permit != soon)
	}
}

// Every paired phone's permit is renewed once a day.
func TestPermitsRenewedDaily(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Plans[key.ID()] = "family"
	pairPhone(t, "install-1")
	pairPhone(t, "install-2")
	keepPermits()
	keepPermits()
	if n := s.Count("/v1/refresh"); n != 1 {
		t.Fatalf("%d refreshes in a day, want 1", n)
	}
	if got := s.Bodies["/v1/refresh"][0]["phones"].([]any); len(got) != 2 {
		t.Errorf("refreshed %v, want both phones", got)
	}
	UpdatePhones(func(p *Phones) error { p.Refreshed = time.Now().Add(-25 * time.Hour); return nil })
	keepPermits()
	if n := s.Count("/v1/refresh"); n != 2 {
		t.Errorf("%d refreshes after a day, want 2", n)
	}
}

// Rounds started together ask the server once: a seat is released once, the
// permits refreshed once.
func TestKeepPermitsRunsOneAtATime(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Plans[key.ID()] = "family"
	pairPhone(t, "install-1")
	UpdatePhones(func(p *Phones) error { p.Release = []string{"gone"}; return nil })
	var rounds sync.WaitGroup
	for range 4 {
		rounds.Go(keepPermits)
	}
	rounds.Wait()
	if r, f := s.Count("/v1/release"), s.Count("/v1/refresh"); r != 1 || f != 1 {
		t.Errorf("%d releases and %d refreshes, want 1 and 1", r, f)
	}
}

// A phone that knows its owner asks a permit without writing phones.json.
func TestAskPermitOfAnOwnerWritesNoPhones(t *testing.T) {
	licensed(t)
	phone := pairPhone(t, "install-1")
	if phone.OwnerID == "" {
		t.Fatal("a phone paired with no owner")
	}
	path, _ := phonesPath()
	before, _ := os.Stat(path)
	phone.Seat = true
	askPermit(phone)
	if after, _ := os.Stat(path); !os.SameFile(before, after) {
		t.Error("phones.json written by a phone with its owner")
	}
}

// Quitting while the server does not answer ends the round at once, and the
// seat still to give back stays to give back.
func TestQuittingEndsAPermitRound(t *testing.T) {
	licensed(t)
	libraryKey(true)
	hung := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-hung }))
	defer slow.Close()
	defer close(hung)
	was := license.BaseURL
	license.BaseURL = slow.URL
	defer func() { license.BaseURL = was }()
	UpdatePhones(func(p *Phones) error { p.Release = []string{"gone"}; return nil })
	background.Go(keepPermits)
	time.Sleep(100 * time.Millisecond) // the release asked
	shut, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := StopBackground(shut); err != nil {
		t.Fatalf("quitting waited for the server: %v", err)
	}
	if p, _ := LoadPhones(); len(p.Release) != 1 {
		t.Errorf("to release %v, want gone kept", p.Release)
	}
}

// A phone removed gives its seat back; the server down, as soon as it is up.
func TestUnpairReleasesTheSeat(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Plans[key.ID()] = "lifetime"
	phone := pairPhone(t, "install-1")
	if err := Unpair(phone.ID, "computer"); err != nil {
		t.Fatal(err)
	}
	released(t, s, 1)
	phone = pairPhone(t, "install-1")
	s.Close()
	if err := Unpair(phone.ID, "phone"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // the background release, failed
	if p, _ := LoadPhones(); len(p.Release) != 1 || p.Release[0] != phone.ID {
		t.Fatalf("to release %v, want %s", p.Release, phone.ID)
	}
	up := server(t)
	keepPermits()
	if p, _ := LoadPhones(); up.Count("/v1/release") != 1 || len(p.Release) != 0 {
		t.Errorf("released %d times, %v left", up.Count("/v1/release"), p.Release)
	}
}

// A trial the server did not answer at pairing is asked again at the
// phone's next hello, and by the hourly round, until it is answered.
func TestATrialNotAnsweredIsAskedAgain(t *testing.T) {
	s := licensed(t)
	s.Close()
	phone := pairPhone(t, "install-1")
	if phone.Permit != "" || phone.PermitError != "" || phone.Install != "install-1" {
		t.Fatalf("permit %q, error %q, install %q", phone.Permit, phone.PermitError, phone.Install)
	}
	if got := RenewPermit(phone); got.Install != "install-1" {
		t.Error("the install id dropped with the server still down")
	}
	up := server(t)
	helloAgain()
	renewed := RenewPermit(phone)
	permitOf(t, renewed.Permit, phone)
	if p, _ := LoadPhones(); p.Phones[0].Install != "" || p.Phones[0].Permit != renewed.Permit {
		t.Errorf("kept %+v, want the permit and no install id", p.Phones[0])
	}

	other := pairPhone(t, "")
	UpdatePhones(func(p *Phones) error { p.Phones[1].Install = "install-1"; return nil })
	keepPermits()
	if p, _ := LoadPhones(); p.Phones[1].Install != "" || p.Phones[1].Permit != "" || up.Count("/v1/trial") != 2 {
		t.Errorf("%s after the round: %+v, %d trials", other.ID, p.Phones[1], up.Count("/v1/trial"))
	}
}

// A phone paired before licenses, with no permit and nothing asked, asks
// its seat as Homewend starts; refused, it is not asked again until the
// next start.
func TestAPhonePairedBeforeLicensesGetsAPermit(t *testing.T) {
	s := licensed(t)
	s.Beta = true
	phone := pairPhone(t, "install-1")
	UpdatePhones(func(p *Phones) error { p.Phones[0].Permit = ""; return nil })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	KeepPermits(ctx)
	p, _ := LoadPhones()
	permitOf(t, p.Phones[0].Permit, phone)

	s.Beta = false
	s.Used["install-2"] = true
	other := pairPhone(t, "install-2")
	before := s.Count("/v1/seat")
	KeepPermits(ctx)
	keepPermits()
	if p, _ := LoadPhones(); p.Phones[1].Permit != "" || p.Phones[1].waiting() || s.Count("/v1/seat") != before+1 {
		t.Errorf("%s refused: %+v, %d seats asked", other.ID, p.Phones[1], s.Count("/v1/seat")-before)
	}
}

// A phone whose trial was used costs no call at hello.
func TestATrialUsedAsksNothingAtHello(t *testing.T) {
	s := licensed(t)
	pairPhone(t, "install-1")
	phone := pairPhone(t, "install-2")
	before := s.Count("/v1/challenge")
	RenewPermit(phone)
	if s.Count("/v1/challenge") != before {
		t.Error("a hello with no permit asked the server")
	}
}

// Add a phone opened, cancelled and opened again takes no seat: the seat
// is asked as a phone pairs.
func TestAddAPhoneTakesNoSeatUntilPaired(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Plans[key.ID()] = "lifetime"
	for range 3 {
		if _, err := StartPairing("ron"); err != nil {
			t.Fatalf("opened again: %v", err)
		}
	}
	StopPairing()
	if n := s.Count("/v1/seat"); n != 0 {
		t.Errorf("%d seats asked with no phone paired", n)
	}
	phone := pairPhone(t, "install-1")
	permitOf(t, phone.Permit, phone)
}

// A permit one hello won is not wiped by another, a step behind, that was
// told the trial is used.
func TestATrialAnsweredTwiceKeepsThePermit(t *testing.T) {
	s := licensed(t)
	s.Close()
	phone := pairPhone(t, "install-1")
	server(t)
	permitOf(t, permitAgain(phone).Permit, phone)
	permitAgain(phone)
	if p, _ := LoadPhones(); p.Phones[0].Permit == "" {
		t.Error("the permit won is wiped")
	} else {
		permitOf(t, p.Phones[0].Permit, phone)
	}
}

// A license and the server down as the QR is shown: the seat is asked for
// at the phone's next hello.
func TestASeatNotAnsweredIsAskedAgain(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Close()
	phone := pairPhone(t, "install-1")
	if !phone.Seat || phone.Permit != "" {
		t.Fatalf("%+v, want a seat waited for", phone)
	}
	up := server(t)
	up.Plans[key.ID()] = "lifetime"
	got := RenewPermit(phone)
	permitOf(t, got.Permit, phone)
	if p, _ := LoadPhones(); p.Phones[0].Seat || p.Phones[0].Install != "" || up.Count("/v1/trial") != 0 {
		t.Errorf("kept %+v, %d trials", p.Phones[0], up.Count("/v1/trial"))
	}
}

// The seed is the user's alone.
func TestTheSeedIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permissions")
	}
	licensed(t)
	if _, err := libraryKey(true); err != nil {
		t.Fatal(err)
	}
	root, _ := ChosenLibrary()
	if fi, err := os.Stat(seedPath(root)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("%v %v, want 0600", fi.Mode(), err)
	}
}

// A trial granted while its answer was lost comes with the next ask: told
// used, the phone's permit is refreshed at once.
func TestATrialAnswerLostArrivesAtTheNextAsk(t *testing.T) {
	s := licensed(t)
	s.Close()
	phone := pairPhone(t, "install-1")
	key, _ := libraryKey(false)
	up := server(t)
	up.Trials[key.ID()], up.Phones[key.ID()], up.Used["install-1"] = time.Now().AddDate(0, 0, 10).Unix(), phone.ID, true
	got := permitAgain(phone)
	permitOf(t, got.Permit, phone)
	if p, _ := LoadPhones(); p.Phones[0].Permit != got.Permit || p.Phones[0].waiting() {
		t.Errorf("kept %+v", p.Phones[0])
	}
}

// Add a phone cancelled while the server answered shows no code.
func TestAddAPhoneCancelledWhileAsking(t *testing.T) {
	s := licensed(t)
	s.Licensing = StopPairing
	if code, err := StartPairing("ron"); code != "" || err == nil || Pairing() {
		t.Fatalf("%q %v, want no code", code, err)
	}
}

// The Recovery Kit's words make its key the library's anywhere: the phones
// paired here get their seats of its plan. A library whose own key has a
// plan keeps it, and words that are no kit change nothing.
func TestARecoveryKitRestoresThePlan(t *testing.T) {
	s := licensed(t)
	words, err := KitWords()
	if err != nil || len(words) != 12 {
		t.Fatalf("kit %v %v", words, err)
	}
	if again, _ := KitWords(); !slices.Equal(again, words) {
		t.Fatalf("the kit asked again: %v, was %v", again, words)
	}
	bought, _ := libraryKey(false)
	s.Plans[bought.ID()] = "lifetime"

	// Another computer: a library of its own, its phone on a trial.
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	phone := pairPhone(t, "install-1")
	if trial, _ := libraryKey(false); trial == nil || trial.ID() == bought.ID() {
		t.Fatal("the trial's library has the bought key")
	}
	// One swap in 16 writes another kit: the checksum is 4 bits.
	wrong := slices.Clone(words)
	for i := 1; ; i++ {
		wrong[0], wrong[i] = words[i], words[0]
		if _, err := license.SeedFromWords(wrong); err != nil {
			break
		}
		wrong[i] = words[i]
	}
	if err := Restore(wrong); !errors.Is(err, license.ErrBadWords) {
		t.Errorf("two words swapped: %v", err)
	}
	if err := Restore(words); err != nil {
		t.Fatal(err)
	}
	if k, _ := libraryKey(false); k.ID() != bought.ID() {
		t.Fatalf("library %s after the kit, want %s", k.ID(), bought.ID())
	}
	// Until the round Restore started is over, renewals and all.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		p, _ := LoadPhones()
		if got, _ := license.ReadPermit(p.Phones[0].Permit); got.Library == bought.ID() && !p.Phones[0].waiting() && !p.Refreshed.IsZero() {
			permitOf(t, p.Phones[0].Permit, phone)
			break
		}
		if time.Now().After(end) {
			t.Fatalf("phone %+v has no seat of the kit's plan", p.Phones[0])
		}
	}

	// A third library, bought on its own key: the kit is refused.
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	own, _ := libraryKey(true)
	s.Lock()
	s.Plans[own.ID()] = "yearly"
	s.Unlock()
	if err := Restore(words); !errors.Is(err, ErrPlanHere) {
		t.Errorf("a kit over a plan: %v", err)
	}
	if k, _ := libraryKey(false); k.ID() != own.ID() {
		t.Error("the library's own key replaced")
	}
}

// Words typed are told apart: those of no kit by place, and the 12 of one.
func TestCheckWords(t *testing.T) {
	var seed license.Seed
	words := license.SeedWords(seed)
	if bad, kit := CheckWords(words); len(bad) != 0 || !kit {
		t.Errorf("a kit's words: bad %v, kit %v", bad, kit)
	}
	typed := slices.Clone(words)
	typed[6], typed[8] = "silant", ""
	if bad, kit := CheckWords(typed); !slices.Equal(bad, []int{6}) || kit {
		t.Errorf("a word misspelt, one not typed: bad %v, kit %v", bad, kit)
	}
}

// A beta library that bought Lifetime keeps the seat seen last: a phone
// pairing into another person's is refused no_seat; each phone unpaired
// makes it ask again at once, refused again while another still has the
// seat, and given it once none does (LC5b).
func TestUnpairMakesRoomAtOnce(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Beta = true
	pairInto(t, "ron", "install-1")
	luca := pairInto(t, "luca", "install-2")
	mia := pairInto(t, "mia", "install-3")
	s.Lock()
	s.Plans[key.ID()] = "lifetime"
	s.Unlock()
	phone := pairInto(t, "ron", "install-4")
	if phone.Permit != "" || phone.PermitError != "no_seat" {
		t.Fatalf("permit %q, error %q; want none and no_seat", phone.Permit, phone.PermitError)
	}
	// settled is the phone once its ask again is answered.
	settled := func() Phone {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			p, _ := LoadPhones()
			i := slices.IndexFunc(p.Phones, func(ph Phone) bool { return ph.ID == phone.ID })
			if !p.Phones[i].waiting() {
				return p.Phones[i]
			}
			if time.Now().After(end) {
				t.Fatalf("%+v never asked again", p.Phones[i])
			}
		}
	}
	if err := Unpair(luca.ID, "computer"); err != nil {
		t.Fatal(err)
	}
	if got := settled(); got.Permit != "" || got.PermitError != "no_seat" {
		t.Errorf("with mia's seat still in use: %+v", got)
	}
	if err := Unpair(mia.ID, "computer"); err != nil {
		t.Fatal(err)
	}
	got := settled()
	if got.Permit == "" || got.PermitError != "" {
		t.Fatalf("%+v got no seat once none other was in use", got)
	}
	permitOf(t, got.Permit, phone)
}

// A phone's hello refused no_seat after a phone is unpaired, before its seat
// is given back, asks again once it is.
func TestAHelloBeforeTheReleaseAsksAgainAfterIt(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Beta = true
	pairInto(t, "ron", "install-1")
	luca := pairInto(t, "luca", "install-2")
	mia := pairInto(t, "mia", "install-3")
	s.Lock()
	s.Plans[key.ID()] = "lifetime"
	s.Unlock()
	phone := pairInto(t, "ron", "install-4")
	if err := Unpair(luca.ID, "computer"); err != nil {
		t.Fatal(err)
	}
	released(t, s, 1)
	keeping.Lock() // the release of mia's seat waits
	if err := Unpair(mia.ID, "computer"); err != nil {
		keeping.Unlock()
		t.Fatal(err)
	}
	p, _ := LoadPhones()
	i := slices.IndexFunc(p.Phones, func(ph Phone) bool { return ph.ID == phone.ID })
	helloAgain()
	hello := RenewPermit(p.Phones[i])
	keeping.Unlock()
	if hello.Permit != "" || hello.PermitError != "no_seat" {
		t.Fatalf("the hello before the release: %+v", hello)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		p, _ := LoadPhones()
		if got := p.Phones[i]; got.Permit != "" {
			permitOf(t, got.Permit, phone)
			return
		}
		if time.Now().After(end) {
			t.Fatalf("%+v never asked again after the release", p.Phones[i])
		}
	}
}

// The plans' prices are asked once an hour, whoever asks; with no answer
// there are none, and the next ask tries again.
func TestPlansAskedOnceAnHour(t *testing.T) {
	s := licensed(t)
	prices.Lock()
	prices.at = time.Time{}
	prices.Unlock()
	for range 2 {
		if got, err := Plans(); err != nil || len(got) != 4 {
			t.Fatalf("plans: %+v %v", got, err)
		}
	}
	if n := s.Count("/v1/plans"); n != 1 {
		t.Errorf("%d calls for two asks within the hour, want 1", n)
	}
	prices.Lock()
	prices.at = time.Now().Add(-plansFor)
	prices.Unlock()
	s.Close()
	if got, err := Plans(); !errors.Is(err, license.ErrNoAnswer) || got != nil {
		t.Errorf("no answer: %+v %v", got, err)
	}
}

// A price the page could not write is left out, as if not answered.
func TestPlansWithABadPriceLeftOut(t *testing.T) {
	s := licensed(t)
	prices.Lock()
	prices.at = time.Time{}
	prices.Unlock()
	s.Lock()
	s.Prices = []license.Price{{Plan: "monthly", Price: "4.99", Currency: "EURO"}, {Plan: "yearly", Price: "0", Currency: "EUR"},
		{Plan: "lifetime", Price: "lots", Currency: "EUR"}, {Plan: "family", Price: "NaN", Currency: "EUR"},
		{Plan: "family", Price: "Inf", Currency: "EUR"}, {Plan: "monthly", Price: "4.99", Currency: ""},
		{Plan: "lifetime", Price: "99.99", Currency: "EUR"}}
	s.Unlock()
	if got, err := Plans(); err != nil || len(got) != 1 || got[0].Plan != "lifetime" {
		t.Errorf("plans: %+v %v", got, err)
	}
}

// An offer's full price is kept only when the page can write it and it is
// above the offer's: struck, it must say the offer costs less.
func TestPlansKeepOnlyAFullPriceAboveTheOffer(t *testing.T) {
	s := licensed(t)
	prices.Lock()
	prices.at = time.Time{}
	prices.Unlock()
	s.Lock()
	s.Prices = []license.Price{{Plan: "monthly", Price: "4.99", Currency: "EUR", Was: "5.99"},
		{Plan: "yearly", Price: "49.99", Currency: "EUR", Was: "49.99"},
		{Plan: "lifetime", Price: "99.99", Currency: "EUR", Was: "lots"},
		{Plan: "family", Price: "199.99", Currency: "EUR"}}
	s.Unlock()
	got, err := Plans()
	if err != nil || len(got) != 4 {
		t.Fatalf("plans: %+v %v", got, err)
	}
	if was := []string{got[0].Was, got[1].Was, got[2].Was, got[3].Was}; !slices.Equal(was, []string{"5.99", "", "", ""}) {
		t.Errorf("full prices: %q", was)
	}
}
