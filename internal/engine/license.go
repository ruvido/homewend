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
		if err := writeJSONAs(path, kept{hex.EncodeToString(seed[:])}, 0o600); err != nil {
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
	var s license.Status
	key := false
	err = licenseCall(false, func(ctx context.Context, k *license.Key) (err error) {
		key = true
		if s, err = license.License(ctx, k); err == nil && s.Paid() {
			permit, err = license.Seat(ctx, k, phone)
		}
		return err
	})
	switch {
	case license.Refused(err, "no_seat"):
		return "", false, ErrNoSeat
	// No key yet is no license: none was bought or tried with this library.
	case !key, license.Refused(err, "no_license"), err == nil && !s.Paid():
		return "", true, nil
	// Not answered, the QR is shown all the same and the seat asked for
	// later (Pair).
	case err != nil:
		log.Printf("license: a seat for a phone: %v", err)
	}
	return permit, false, nil
}

// askPermit asks for the permit phone waits for: its seat, or its trial
// with no license. Answered, it waits no more, with the permit or the
// refusal it is told ("trial_used"); not answered, it is as it was, never
// losing a trial to a server away for a minute.
func askPermit(phone Phone) Phone {
	var permit string
	err := licenseCall(true, func(ctx context.Context, k *license.Key) (err error) {
		if phone.Seat {
			permit, err = license.Seat(ctx, k, phone.ID)
		}
		if phone.Install != "" && (!phone.Seat || license.Refused(err, "no_license")) {
			permit, err = license.Trial(ctx, k, phone.ID, phone.Install)
		}
		return err
	})
	if err != nil {
		log.Printf("license: a permit for a phone: %v", err)
	}
	if err != nil && !errors.As(err, new(*license.Error)) {
		return phone
	}
	if license.Refused(err, "trial_used") {
		phone.PermitError = "trial_used"
	}
	phone.Seat, phone.Install, phone.Permit = false, "", cmp.Or(permit, phone.Permit)
	return phone
}

// permitAgain is askPermit of a paired phone, its answer kept: a permit
// another hello won meanwhile is never replaced by none.
func permitAgain(phone Phone) Phone {
	got := askPermit(phone)
	if got.waiting() {
		return phone
	}
	// Refused as used, the trial may be this phone's own, granted by an
	// answer that never arrived: refresh brings its permit.
	if got.PermitError == "trial_used" {
		if r, _ := refresh([]string{phone.ID}); r[phone.ID] != "" {
			got.Permit = r[phone.ID]
		}
	}
	UpdatePhones(func(p *Phones) error {
		if i := slices.IndexFunc(p.Phones, func(ph Phone) bool { return ph.ID == phone.ID }); i >= 0 {
			p.Phones[i].Seat, p.Phones[i].Install = false, ""
			if got.Permit != phone.Permit {
				p.Phones[i].Permit = got.Permit
			}
			got.Permit = p.Phones[i].Permit
		}
		return nil
	})
	return got
}

// PermitOf is the library's id and phone's permit, as the phone is handed
// them; "" for what there is none of.
func PermitOf(phone Phone) (lib, permit string) {
	if key, _ := libraryKey(false); key != nil {
		lib = key.ID()
	}
	return lib, phone.Permit
}

// helloAsks is how often a phone's hello may ask the server: an app opened
// again and again, the server away or slow, waits at most once an hour.
const helloAsks = time.Hour

// helloAsked is when each phone's hello last asked the server.
var helloAsked struct {
	sync.Mutex
	at map[string]time.Time
}

// mayAsk says whether phone's hello may ask the server now, and notes it.
func mayAsk(phone string) bool {
	helloAsked.Lock()
	defer helloAsked.Unlock()
	if time.Since(helloAsked.at[phone]) < helloAsks {
		return false
	}
	if helloAsked.at == nil {
		helloAsked.at = map[string]time.Time{}
	}
	helloAsked.at[phone] = time.Now()
	return true
}

// RenewPermit is phone at hello: the permit it waits for asked again, or
// one still good renewed within renewWithin of its end; as it was when the
// server is not reached, or was asked within the hour. A permit ended, or
// none (a trial used), waits for the daily refresh, where a purchase
// reaches it.
func RenewPermit(phone Phone) Phone {
	p, err := license.ReadPermit(phone.Permit)
	left := time.Until(time.Unix(p.Exp, 0))
	waiting := phone.waiting()
	if !waiting && (err != nil || left <= 0 || left > renewWithin) || !mayAsk(phone.ID) {
		return phone
	}
	if waiting {
		return permitAgain(phone)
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

// KeepPermits renews every paired phone's permit once a day, asks again
// for those that wait for one, and gives back the seats of phones removed
// while the server was not reached, for as long as ctx lasts. By the hour,
// so a computer asleep past a day renews as it wakes.
func KeepPermits(ctx context.Context) {
	// The seats of QRs shown when Homewend last quit go back.
	UpdatePhones(func(p *Phones) error {
		p.Release, p.Minted = append(p.Release, p.Minted...), nil
		return nil
	})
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
	p, err := LoadPhones()
	if err != nil {
		return
	}
	for _, ph := range p.Phones {
		if ph.waiting() {
			permitAgain(ph)
		}
	}
	if key, err := libraryKey(false); err != nil || key == nil || len(p.Phones) == 0 || time.Since(p.Refreshed) < 24*time.Hour {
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

// releaseLater gives phone's seat back, in the background: the server
// away, in a later round.
func releaseLater(phone string) {
	UpdatePhones(func(p *Phones) error {
		p.Release = append(p.Release, phone)
		p.Minted = slices.DeleteFunc(p.Minted, func(m string) bool { return m == phone })
		return nil
	})
	go releaseSeats()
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
