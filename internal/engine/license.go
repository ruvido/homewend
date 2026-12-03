// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/license"
)

// ErrNoSeat is every seat of the library's license taken: no phone pairs
// until one is removed.
var ErrNoSeat = errors.New("every seat of the license is taken: remove a phone first")

// licenseWait is how long a call to the license server may hold up what
// waits on it, a phone's hello or a pairing: past it, what is known is used.
const licenseWait = 5 * time.Second

// renewWithin is how close to its end a permit is renewed as its phone
// says hello.
const renewWithin = 7 * 24 * time.Hour

// keys is the chosen library's key, read once: the phone's calls ask for it
// at every hello and have.
var keys struct {
	sync.Mutex
	root string
	key  *license.Key
}

// libraryKey is the chosen library's key, from the seed kept in it; with
// none yet, made when create is set (a trial or a purchase), else nil.
func libraryKey(create bool) (*license.Key, error) {
	root, err := LibraryHere()
	if err != nil {
		return nil, err
	}
	keys.Lock()
	defer keys.Unlock()
	if keys.root == root && keys.key != nil {
		return keys.key, nil
	}
	path := filepath.Join(root, library.WorkDir, "license.json")
	type kept struct {
		Seed string `json:"seed"` // hex
	}
	k, err := readJSON[kept](path)
	if err != nil {
		return nil, err
	}
	var seed license.Seed
	switch {
	case k.Seed != "":
		if b, err := hex.DecodeString(k.Seed); err != nil || copy(seed[:], b) != len(seed) {
			return nil, errors.New(path + " holds no seed")
		}
	case !create:
		return nil, nil
	default:
		rand.Read(seed[:])
		if err := writeJSON(path, kept{hex.EncodeToString(seed[:])}); err != nil {
			return nil, err
		}
	}
	key, err := license.NewKey(seed)
	if err == nil {
		keys.root, keys.key = root, key
	}
	return key, err
}

// licenseCall is a call to the license server with the chosen library's
// key, bounded by licenseWait; none when the library has no key.
func licenseCall(create bool, call func(context.Context, *license.Key) error) error {
	key, err := libraryKey(create)
	if err != nil || key == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), licenseWait)
	defer cancel()
	return call(ctx, key)
}

// seatFor is phone's seat before its QR is shown: its permit with a license,
// or whether it is to ask for a trial as it pairs, with none.
func seatFor(phone string) (permit string, trial bool, err error) {
	// No key yet is no license: none was bought or tried with this library.
	key, err := libraryKey(false)
	if err != nil || key == nil {
		return "", true, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), licenseWait)
	defer cancel()
	s, err := license.License(ctx, key)
	if err == nil && s.Paid() {
		permit, err = license.Seat(ctx, key, phone)
	}
	switch {
	case license.Refused(err, "no_seat"):
		return "", false, ErrNoSeat
	case license.Refused(err, "no_license"), err == nil && !s.Paid():
		return "", true, nil
	// Not answered, the QR is shown all the same: the daily refresh brings
	// the permit of a phone that has a seat.
	case err != nil:
		log.Printf("license: a seat for a phone: %v", err)
	}
	return permit, false, nil
}

// trialFor is the trial's permit for phone, or the server's refusal the
// phone is told: "trial_used". An error is no answer: the trial is asked
// again, never lost to a server away for a minute.
func trialFor(phone, install string) (permit, refused string, err error) {
	err = licenseCall(true, func(ctx context.Context, k *license.Key) (err error) {
		permit, err = license.Trial(ctx, k, phone, install)
		return err
	})
	var e *license.Error
	switch {
	case license.Refused(err, "trial_used"):
		return "", "trial_used", nil
	// Refused otherwise, asking again changes nothing.
	case errors.As(err, &e):
		log.Printf("license: a trial for a phone: %v", err)
		return "", "", nil
	case err != nil:
		log.Printf("license: a trial for a phone: %v", err)
	}
	return permit, "", err
}

// trialAgain asks again for the trial of phone, paired while the server was
// not reached, and keeps the answer: its permit, or none once refused.
func trialAgain(phone Phone) Phone {
	permit, _, err := trialFor(phone.ID, phone.Install)
	if err != nil {
		return phone
	}
	phone.Install, phone.Permit = "", cmp.Or(permit, phone.Permit)
	UpdatePhones(func(p *Phones) error {
		if i := slices.IndexFunc(p.Phones, func(ph Phone) bool { return ph.ID == phone.ID }); i >= 0 {
			p.Phones[i].Install, p.Phones[i].Permit = "", phone.Permit
		}
		return nil
	})
	return phone
}

// PermitOf is the library's id and phone's permit, as the phone is handed
// them; "" for what there is none of.
func PermitOf(phone Phone) (lib, permit string) {
	if key, _ := libraryKey(false); key != nil {
		lib = key.ID()
	}
	return lib, phone.Permit
}

// RenewPermit is phone with its trial asked again, or its permit renewed
// when it ends within renewWithin; the server unreachable, as it was. A
// phone with no permit asks nothing: a trial used would cost a call at
// every hello, and a purchase reaches it by the daily refresh.
func RenewPermit(phone Phone) Phone {
	if phone.Install != "" {
		return trialAgain(phone)
	}
	if p, err := license.ReadPermit(phone.Permit); err != nil || time.Until(time.Unix(p.Exp, 0)) > renewWithin {
		return phone
	}
	if got, _ := refresh([]string{phone.ID}); got[phone.ID] != "" {
		phone.Permit = got[phone.ID]
	}
	return phone
}

// refresh asks new permits for phones, and keeps them with each phone.
func refresh(phones []string) (map[string]string, error) {
	var got map[string]string
	err := licenseCall(false, func(ctx context.Context, k *license.Key) (err error) {
		got, err = license.Refresh(ctx, k, phones)
		return err
	})
	if err != nil || len(got) == 0 {
		return got, err
	}
	_, err = UpdatePhones(func(p *Phones) error {
		for i, ph := range p.Phones {
			if permit := got[ph.ID]; permit != "" {
				p.Phones[i].Permit = permit
			}
		}
		return nil
	})
	return got, err
}

// KeepPermits renews every paired phone's permit once a day, and gives
// back the seats of phones removed while the server was not reached, for
// as long as ctx lasts. By the hour, so a computer asleep past a day
// renews as it wakes.
func KeepPermits(ctx context.Context) {
	for {
		keepPermits()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}

func keepPermits() {
	releaseSeats()
	if p, err := LoadPhones(); err == nil {
		for _, ph := range p.Phones {
			if ph.Install != "" {
				trialAgain(ph)
			}
		}
	}
	if key, err := libraryKey(false); err != nil || key == nil {
		return
	}
	p, err := LoadPhones()
	if err != nil || len(p.Phones) == 0 || time.Since(p.Refreshed) < 24*time.Hour {
		return
	}
	ids := make([]string, len(p.Phones))
	for i, ph := range p.Phones {
		ids[i] = ph.ID
	}
	if _, err := refresh(ids); err != nil {
		log.Printf("license: renewing the phones' permits: %v", err)
		return
	}
	UpdatePhones(func(p *Phones) error { p.Refreshed = time.Now(); return nil })
}

// releaseSeats gives back the seats of the phones removed: those the
// server did not answer for stay, for the next time.
func releaseSeats() {
	p, err := LoadPhones()
	if err != nil || len(p.Release) == 0 {
		return
	}
	// The library away, its key is not known: they wait for it.
	if _, err := libraryKey(false); err != nil {
		return
	}
	var done []string
	for _, id := range p.Release {
		err := licenseCall(false, func(ctx context.Context, k *license.Key) error { return license.Release(ctx, k, id) })
		if !errors.Is(err, license.ErrNoAnswer) {
			done = append(done, id)
		}
	}
	UpdatePhones(func(p *Phones) error {
		p.Release = slices.DeleteFunc(p.Release, func(id string) bool { return slices.Contains(done, id) })
		return nil
	})
}
