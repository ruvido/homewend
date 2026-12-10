// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package license

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// BaseURL is the license server's, a plugin of the homewend.app site; tests
// alone point it at a fake one.
var BaseURL = "https://homewend.app/api/plugins/license"

// ErrNoAnswer is the server not reached, or failing on its side: the caller
// keeps what it had and asks again later.
var ErrNoAnswer = errors.New("the license server did not answer")

// Error is the server's answer to a call it refused: its code, as
// docs/license.md names them ("no_seat", "other_person", "no_changes",
// "trial_used"…).
type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string { return fmt.Sprintf("license server: %s (%d)", e.Code, e.Status) }

// Refused says whether err is the server's refusal with code.
func Refused(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// Status is the library's license, as the server keeps it.
type Status struct {
	Plan    string `json:"plan"`
	State   string `json:"state"`
	Expires *int64 `json:"expires"`
	Seats   int    `json:"seats"`
	Phones  []struct {
		Phone   string `json:"phone"`
		Expires int64  `json:"expires"`
	} `json:"phones"`
	// People are the persons with a seat under the plan, by owner id, and
	// the phone changes each has left in the last 12 months.
	People []Person `json:"people"`
	// Manage is the seller's page to cancel or change a monthly or yearly
	// plan; nil for any other.
	Manage *string `json:"manage"`
}

// Person is a person with a seat, by the owner id of the profile their
// phone backs up into.
type Person struct {
	Owner   string `json:"owner"`
	Changes int    `json:"changes"` // phone changes left in the last 12 months
}

// Paid is a license bought and standing, which gives seats; a trial or none
// gives none.
func (s Status) Paid() bool {
	return s.Plan != "none" && s.Plan != "trial" && (s.State == "active" || s.State == "grace")
}

// License is the library's license.
func License(ctx context.Context, k *Key) (Status, error) {
	var s Status
	return s, call(ctx, k, http.MethodGet, "/v1/license", nil, &s)
}

// Price is a plan's price, as the server sells it now.
type Price struct {
	Plan     string `json:"plan"`
	Price    string `json:"price"`
	Currency string `json:"currency"`
	// Was is the full price an offer is struck through from; empty with
	// no offer.
	Was string `json:"was,omitempty"`
}

// Plans are the prices of the plans sold; unsigned, as they are no
// library's.
func Plans(ctx context.Context) ([]Price, error) {
	var out struct{ Plans []Price }
	err := send(ctx, http.MethodGet, "/v1/plans", nil, nil, &out)
	return out.Plans, err
}

// Checkout is the seller's page that buys plan for the library.
func Checkout(ctx context.Context, k *Key, plan string) (string, error) {
	var out struct{ URL string }
	err := call(ctx, k, http.MethodPost, "/v1/checkout", map[string]string{"plan": plan}, &out)
	return out.URL, err
}

// Trial is the trial's permit for phone, whose own install id is install,
// backing up into the person owner.
func Trial(ctx context.Context, k *Key, phone, install, owner string) (string, error) {
	return permitFor(ctx, k, "/v1/trial", phone, install, owner)
}

// Seat is the seat of the person owner, now phone's, whose own install id is
// install, and its permit.
func Seat(ctx context.Context, k *Key, phone, install, owner string) (string, error) {
	return permitFor(ctx, k, "/v1/seat", phone, install, owner)
}

func permitFor(ctx context.Context, k *Key, path, phone, install, owner string) (string, error) {
	var out struct{ Permit string }
	err := call(ctx, k, http.MethodPost, path, map[string]string{"phone": phone, "install": install, "owner": owner}, &out)
	return out.Permit, err
}

// Refresh is a new permit for each of phones that still has a right to one.
func Refresh(ctx context.Context, k *Key, phones []string) (map[string]string, error) {
	var out struct{ Permits map[string]string }
	err := call(ctx, k, http.MethodPost, "/v1/refresh", map[string][]string{"phones": phones}, &out)
	return out.Permits, err
}

// Release gives phone's seat back.
func Release(ctx context.Context, k *Key, phone string) error {
	return call(ctx, k, http.MethodPost, "/v1/release", map[string]string{"phone": phone}, nil)
}

// call is one signed call, with a nonce asked for it.
func call(ctx context.Context, k *Key, method, path string, in, out any) error {
	var nonce struct{ Nonce string }
	if err := send(ctx, http.MethodPost, "/v1/challenge", []byte("{}"), nil, &nonce); err != nil {
		return err
	}
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	bodySum := sha256.Sum256(body)
	signed := sha256.Sum256(fmt.Appendf(nil, "hw1\n%s\n%s\n%s\n%x", method, path, nonce.Nonce, bodySum))
	sig, err := ecdsa.SignASN1(rand.Reader, k.private, signed[:])
	if err != nil {
		return err
	}
	h := http.Header{}
	h.Set("HW-Key", base64.RawURLEncoding.EncodeToString(k.public))
	h.Set("HW-Nonce", nonce.Nonce)
	h.Set("HW-Sig", base64.RawURLEncoding.EncodeToString(sig))
	return send(ctx, method, path, body, h, out)
}

func send(ctx context.Context, method, path string, body []byte, h http.Header, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if h != nil {
		req.Header = h
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoAnswer, err)
	}
	defer res.Body.Close()
	switch {
	// Busy, or a 4xx with no code of the contract's (a proxy's page): the
	// server did not say no, and is asked again later.
	case res.StatusCode >= 500, res.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("%w: %s", ErrNoAnswer, res.Status)
	case res.StatusCode >= 400:
		var e struct{ Error string }
		if json.NewDecoder(res.Body).Decode(&e) != nil || e.Error == "" {
			return fmt.Errorf("%w: %s", ErrNoAnswer, res.Status)
		}
		return &Error{Status: res.StatusCode, Code: e.Error}
	case out == nil || res.StatusCode == http.StatusNoContent:
		return nil
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return fmt.Errorf("%w: %v", ErrNoAnswer, err)
	}
	return nil
}
