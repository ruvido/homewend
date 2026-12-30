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
	"math"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/license"
)

// ErrPlanHere is a Recovery Kit restored over a library whose own key has a
// plan: that plan would be lost with its key.
var ErrPlanHere = errors.New("this library has a plan of its own")

// ErrOtherPerson is every seat of the library's license another person's:
// a phone of this one needs another seat (docs/license.md, "Seats are
// people").
var ErrOtherPerson = errors.New("every seat of the license is another person's")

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

// librarySeed is the chosen library's seed, kept in it; with none yet, made
// when create is set (the first QR, a trial or a purchase), else nil.
func librarySeed(create bool) (*license.Seed, error) {
	root, err := LibraryHere()
	if err != nil {
		return nil, err
	}
	path := seedPath(root)
	k, err := readJSON[keptSeed](path)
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
		if err := writeJSONAs(path, keptSeed{hex.EncodeToString(seed[:])}, 0o600); err != nil {
			return nil, err
		}
	}
	return &seed, nil
}

// seedPath is the file the library at root keeps its seed in.
func seedPath(root string) string { return filepath.Join(root, library.WorkDir, "license.json") }

// keptSeed is license.json.
type keptSeed struct {
	Seed string `json:"seed"` // hex
}

// libraryKey is the chosen library's key, from its seed (librarySeed).
func libraryKey(create bool) (*license.Key, error) {
	keys.Lock()
	defer keys.Unlock()
	root, err := LibraryHere()
	if err != nil {
		return nil, err
	}
	if keys.root == root && keys.key != nil {
		return keys.key, nil
	}
	seed, err := librarySeed(create)
	if err != nil || seed == nil {
		return nil, err
	}
	key, err := license.NewKey(*seed)
	if err == nil {
		keys.root, keys.key = root, key
	}
	return key, err
}

// licenseCall is a call to the license server with the chosen library's
// key, bounded by licenseWait, and ended at quitting (StopBackground): the
// server away, the app does not wait for it to close; none when the library
// has no key.
func licenseCall(create bool, call func(context.Context, *license.Key) error) error {
	key, err := libraryKey(create)
	if err != nil || key == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(backgroundCtx(), licenseWait)
	defer cancel()
	return call(ctx, key)
}

// roomFor is ErrOtherPerson when, before a QR is shown for profile, every
// seat of the library's license is another person's. The key is made here:
// a library with none yet may have the beta.
func roomFor(profile string) error {
	var s license.Status
	err := licenseCall(true, func(ctx context.Context, k *license.Key) (err error) {
		s, err = license.License(ctx, k)
		return err
	})
	// Not answered, the QR is shown all the same: the seat, or the trial,
	// is asked as the phone pairs.
	if err != nil {
		log.Printf("license: before a QR: %v", err)
		return nil
	}
	if !s.Paid() {
		return nil
	}
	p, err := LoadPhones()
	if err != nil {
		return err
	}
	owner := p.Owners[profile]
	if len(s.People) >= s.Seats && (owner == "" || !slices.ContainsFunc(s.People, func(x license.Person) bool { return x.Owner == owner })) {
		return ErrOtherPerson
	}
	return nil
}

// askPermit asks for the permit phone waits for: its person's seat, or its
// trial with no license. Answered, it waits no more, with the permit or the
// refusal it is told ("trial_used", "no_seat", "other_person",
// "no_changes"); not answered, it is as it was, never losing a trial to a
// server away for a minute. A phone that sends no install id gets neither.
func askPermit(phone Phone) Phone {
	// Not cmp.Or: ownerFor writes phones.json, so only a phone with no owner asks it.
	owner := phone.OwnerID
	if owner == "" {
		owner = ownerFor(phone.Profile)
	}
	var permit string
	err := licenseCall(true, func(ctx context.Context, k *license.Key) (err error) {
		if phone.Seat && phone.Device != "" {
			permit, err = license.Seat(ctx, k, phone.ID, phone.Device, owner)
		}
		if phone.Install != "" && (!phone.Seat || license.Refused(err, "no_license")) {
			permit, err = license.Trial(ctx, k, phone.ID, phone.Install, owner)
		}
		return err
	})
	if err != nil {
		log.Printf("license: a permit for a phone: %v", err)
	}
	var refused *license.Error
	if err != nil && !errors.As(err, &refused) {
		return phone
	}
	phone.PermitError = ""
	if refused != nil && refused.Status == http.StatusConflict {
		phone.PermitError = refused.Code
	}
	phone.Seat, phone.Install, phone.Permit = false, "", cmp.Or(permit, phone.Permit)
	return phone
}

// permitAgain is askPermit of a paired phone, its answer kept: a permit
// another hello won meanwhile is never replaced by none.
func permitAgain(phone Phone) Phone {
	before := seatsReleased.Load()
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
			if got.Permit != "" {
				got.PermitError = ""
			}
			p.Phones[i].PermitError = got.PermitError
			if got.PermitError == "no_seat" && seatsReleased.Load() != before {
				p.Phones[i].Seat = true
				background.Go(keepPermits)
			}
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
				p.Phones[i].Permit, p.Phones[i].PermitError = permit, ""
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
	UpdatePhones(func(p *Phones) error {
		// A phone with no permit and none asked, as one paired before
		// licenses, asks its seat, or its trial: once a start, so a phone
		// refused is not asked every hour.
		for i, ph := range p.Phones {
			if ph.Kind != Computer && ph.Permit == "" && !ph.waiting() {
				p.Phones[i].Seat, p.Phones[i].Install = true, ph.Device
			}
		}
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

// keeping lets one keepPermits run at a time: the hourly round, a release
// and a restore may start it together, and each would ask the server again.
var keeping sync.Mutex

func keepPermits() {
	keeping.Lock()
	defer keeping.Unlock()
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
	var ids []string
	for _, ph := range p.Phones {
		if ph.Kind != Computer {
			ids = append(ids, ph.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	if _, err := refresh(ids); err != nil {
		log.Printf("license: renewing the phones' permits: %v", err)
		return
	}
	UpdatePhones(func(p *Phones) error { p.Refreshed = time.Now(); return nil })
}

// releaseLater gives phone's seat back, in the background: the server
// away, in a later round. The phones refused a seat for lack of room then
// ask again (LC5b), waiting for it from now.
func releaseLater(phone string) {
	UpdatePhones(func(p *Phones) error {
		p.Release = append(p.Release, phone)
		askRoomAgain(p)
		return nil
	})
	background.Go(keepPermits)
}

// askRoomAgain makes the phones refused a seat for lack of room ask again.
func askRoomAgain(p *Phones) {
	for i, ph := range p.Phones {
		if ph.PermitError == "no_seat" {
			p.Phones[i].Seat = true
		}
	}
}

// seatsReleased counts the rounds of releaseSeats that gave a seat back: a
// no_seat asked before one and kept after it is out of date.
var seatsReleased atomic.Int64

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
		// A hello refused no_seat since releaseLater, the room not yet given
		// back, asks again now that it is.
		if len(done) > 0 {
			askRoomAgain(p)
			seatsReleased.Add(1)
		}
		return nil
	})
}

// License is the chosen library's license, as the server keeps it; plan
// "none" for a library with no key yet, never asked.
func License() (license.Status, error) {
	s := license.Status{Plan: "none", State: "none"}
	err := licenseCall(false, func(ctx context.Context, k *license.Key) (err error) {
		s, err = license.License(ctx, k)
		return err
	})
	return s, err
}

// plansFor is how long the plans' prices are kept, as the contract lets
// them be cached.
const plansFor = time.Hour

// prices are the plans' prices as last answered, kept for plansFor: one
// cache, for every page that asks.
var prices struct {
	sync.Mutex
	at   time.Time
	list []license.Price
}

// Plans are the prices of the plans sold, asked at most once an hour.
func Plans() ([]license.Price, error) {
	// Held across the call, so asks made together cost the server one.
	prices.Lock()
	defer prices.Unlock()
	if time.Since(prices.at) < plansFor {
		return prices.list, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), licenseWait)
	defer cancel()
	list, err := license.Plans(ctx)
	if err != nil {
		return nil, err
	}
	// The answer is unsigned: a price the page cannot write is no price.
	list = slices.DeleteFunc(list, func(p license.Price) bool {
		_, ok := amount(p.Price)
		return !ok || !currency.MatchString(p.Currency)
	})
	// A full price that is no price, or not above the offer's, strikes nothing.
	for i, p := range list {
		n, _ := amount(p.Price)
		if was, ok := amount(p.Was); !ok || was <= n {
			list[i].Was = ""
		}
	}
	prices.at, prices.list = time.Now(), list
	return list, nil
}

// amount is a price the page can write: a number above zero.
func amount(s string) (float64, bool) {
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && !math.IsInf(n, 0) && n > 0
}

// currency is an ISO 4217 code, as Intl.NumberFormat takes it.
var currency = regexp.MustCompile(`^[A-Z]{3}$`)

// Checkout is the seller's page that buys plan for the chosen library, its
// key made if it has none yet.
func Checkout(plan string) (string, error) {
	var url string
	err := licenseCall(true, func(ctx context.Context, k *license.Key) (err error) {
		url, err = license.Checkout(ctx, k, plan)
		return err
	})
	return url, err
}

// KitWords are the 12 words of the chosen library's Recovery Kit, its seed
// made if it has none yet.
func KitWords() ([]string, error) {
	keys.Lock()
	defer keys.Unlock()
	seed, err := librarySeed(true)
	if err != nil {
		return nil, err
	}
	return license.SeedWords(*seed), nil
}

// CheckWords says, of words typed for a Recovery Kit, which are no word of
// a kit at all, by index, and whether the 12 are a kit's.
func CheckWords(words []string) (bad []int, kit bool) {
	bad = []int{}
	for i, w := range words {
		if w != "" && !license.IsWord(w) {
			bad = append(bad, i)
		}
	}
	_, err := license.SeedFromWords(words)
	return bad, err == nil
}

// Restore makes the key of a Recovery Kit's words the chosen library's, and
// asks a seat of its license for every paired phone. Refused, the library
// keeps its key: when the words are no kit's (license.ErrBadWords), when
// its own key has a plan (ErrPlanHere), and when the server, which says
// so, is not reached.
func Restore(words []string) error {
	seed, err := license.SeedFromWords(words)
	if err != nil {
		return err
	}
	key, err := license.NewKey(seed)
	if err != nil {
		return err
	}
	var own license.Status
	err = licenseCall(false, func(ctx context.Context, k *license.Key) (err error) {
		if k.ID() != key.ID() {
			own, err = license.License(ctx, k)
		}
		return err
	})
	switch {
	case err != nil:
		return err
	// The beta is no plan bought: nothing is lost with its key.
	case own.Paid() && own.Plan != "beta":
		return ErrPlanHere
	}
	keys.Lock()
	root, err := LibraryHere()
	if err == nil {
		err = writeJSONAs(seedPath(root), keptSeed{hex.EncodeToString(seed[:])}, 0o600)
	}
	if err == nil {
		keys.root, keys.key = root, key
	}
	keys.Unlock()
	if err != nil {
		return err
	}
	// The permits the phones hold are the old key's library's: each asks
	// its seat of this one, now and until the server answers.
	if _, err := UpdatePhones(func(p *Phones) error {
		for i := range p.Phones {
			p.Phones[i].Seat, p.Phones[i].Install = true, ""
		}
		return nil
	}); err != nil {
		return err
	}
	background.Go(keepPermits)
	return nil
}
