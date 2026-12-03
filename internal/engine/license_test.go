// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/library"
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
	return licensetest.New(t)
}

// pairPhone pairs a phone into ron with install, or fails the test.
func pairPhone(t *testing.T, install string) Phone {
	t.Helper()
	code, err := StartPairing("ron")
	if err != nil {
		t.Fatal(err)
	}
	phone, _, err := Pair(code, "Pixel", install)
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

// A library with no license shows the QR without asking the server, and the
// phone pairing gets a trial: the seed made then, the permit kept.
func TestATrialAsAPhonePairs(t *testing.T) {
	s := licensed(t)
	phone := pairPhone(t, "install-1")
	if s.Count("/v1/license") != 0 || s.Count("/v1/seat") != 0 {
		t.Errorf("asked the server before any key: %v", s.Calls)
	}
	permitOf(t, phone.Permit, phone)
	root, _ := ChosenLibrary()
	if _, err := os.Stat(filepath.Join(root, library.WorkDir, "license.json")); err != nil {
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
	if s.Count("/v1/license") != 1 {
		t.Errorf("the license asked %d times before the second QR, want 1", s.Count("/v1/license"))
	}
}

// A phone that sends no install id pairs with no trial asked, and no reason.
func TestNoInstallIDNoTrial(t *testing.T) {
	s := licensed(t)
	phone := pairPhone(t, "")
	if phone.Permit != "" || phone.PermitError != "" || s.Count("/v1/trial") != 0 {
		t.Errorf("permit %q, error %q, %d trials asked", phone.Permit, phone.PermitError, s.Count("/v1/trial"))
	}
}

// With a license, the seat is taken before the QR and its permit handed over
// at pairing; every seat taken, there is no code to show.
func TestNoSeatNoCode(t *testing.T) {
	s := licensed(t)
	key, err := libraryKey(true)
	if err != nil {
		t.Fatal(err)
	}
	s.Plans[key.ID()] = "lifetime"
	phone := pairPhone(t, "install-1")
	permitOf(t, phone.Permit, phone)
	if s.Count("/v1/trial") != 0 {
		t.Error("a trial asked with a license")
	}
	code, err := StartPairing("ron")
	if !errors.Is(err, ErrNoSeat) || code != "" || Pairing() {
		t.Errorf("a second phone on one seat: %q %v, want no code and ErrNoSeat", code, err)
	}
}

// Hello renews a permit near its end; the server down, the one there is is
// handed over at once.
func TestHelloNeverWaitsOnTheServer(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Plans[key.ID()] = "lifetime"
	phone := pairPhone(t, "")
	if got := RenewPermit(phone); got.Permit != phone.Permit || s.Count("/v1/refresh") != 0 {
		t.Error("a permit good for a year renewed")
	}
	soon := s.Permit(key.ID(), phone.ID, time.Now().Add(2*24*time.Hour).Unix())
	phone.Permit = soon
	renewed := RenewPermit(phone)
	if renewed.Permit == soon || permitOf(t, renewed.Permit, phone).Exp < time.Now().Add(renewWithin).Unix() {
		t.Error("a permit ending in two days not renewed")
	}
	if p, _ := LoadPhones(); p.Phones[0].Permit != renewed.Permit {
		t.Error("the renewed permit is not kept")
	}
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
	pairPhone(t, "")
	pairPhone(t, "")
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

// A phone removed gives its seat back; the server down, as soon as it is up.
func TestUnpairReleasesTheSeat(t *testing.T) {
	s := licensed(t)
	key, _ := libraryKey(true)
	s.Plans[key.ID()] = "lifetime"
	phone := pairPhone(t, "")
	if err := Unpair(phone.ID, "computer"); err != nil {
		t.Fatal(err)
	}
	if s.Count("/v1/release") != 1 || len(s.Seated[key.ID()]) != 0 {
		t.Errorf("released %d times, seats %v", s.Count("/v1/release"), s.Seated)
	}
	phone = pairPhone(t, "")
	s.Close()
	if err := Unpair(phone.ID, "phone"); err != nil {
		t.Fatal(err)
	}
	if p, _ := LoadPhones(); len(p.Release) != 1 || p.Release[0] != phone.ID {
		t.Fatalf("to release %v, want %s", p.Release, phone.ID)
	}
	up := licensetest.New(t)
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
	up := licensetest.New(t)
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
