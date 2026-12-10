// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package licensetest is a license server built from docs/license.md, for
// tests: it checks every signature and nonce, and signs its permits with a
// key of its own.
package licensetest

import (
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/license"
)

// Server is the fake server. Its fields are the test's to set and read,
// under its lock once calls run.
type Server struct {
	*httptest.Server
	Key *ecdsa.PrivateKey // signs the permits, as kid "test"
	sync.Mutex
	Plans  map[string]string // by library id; none when missing
	Seated map[string][]Seat // by library id
	// Changes are the phones each person had, by library id.
	Changes map[string][]Change
	Trials  map[string]int64            // the trial's end, by library id
	Phones  map[string]string           // the phone each library's trial is for
	Used    map[string]bool             // install ids that had a trial
	Ends    map[string]int64            // a paid period's end, by library id; none: a year on
	Calls   map[string]int              // by path
	Bodies  map[string][]map[string]any // what each call sent, by path
	// Licensing, when set, runs as /v1/license is asked, before its answer.
	Licensing func()
	// Prices are what /v1/plans answers.
	Prices []license.Price
	// Manage is the seller's page a monthly or yearly license shows; none:
	// null.
	Manage string
	// Beta is the server setting plugin_license.beta: on, a library with no
	// paid license has the beta.
	Beta   bool
	nonces map[string]time.Time
	seen   int64
}

// Seat is a seat of a license: its person, none for a seat from before
// seats were people, and the phone that has it now.
type Seat struct {
	Owner, Phone, Install string
	Seen                  int64 // when it last had a permit, in the server's own count
}

// Change is a phone a person had under a plan, from when.
type Change struct {
	Owner, Install, Plan string
	At                   time.Time
}

// changes is how many phone changes a person has in any 12 months.
const changes = 3

// New starts a fake server and points the license client at it until t ends.
func New(t testing.TB) *Server {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Key: key, Plans: map[string]string{}, Seated: map[string][]Seat{}, Changes: map[string][]Change{}, Trials: map[string]int64{},
		Phones: map[string]string{}, Used: map[string]bool{}, Ends: map[string]int64{}, Calls: map[string]int{},
		Bodies: map[string][]map[string]any{}, nonces: map[string]time.Time{}, Prices: []license.Price{
			{Plan: "monthly", Price: "4.99", Currency: "EUR"}, {Plan: "yearly", Price: "49.99", Currency: "EUR"},
			{Plan: "lifetime", Price: "99.99", Currency: "EUR"}, {Plan: "family", Price: "199.99", Currency: "EUR"}}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	was := license.BaseURL
	license.BaseURL = s.URL
	t.Cleanup(func() { s.Close(); license.BaseURL = was })
	return s
}

// Count is how many times path was called.
func (s *Server) Count(path string) int {
	s.Lock()
	defer s.Unlock()
	return s.Calls[path]
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	s.Calls[r.URL.Path]++
	if r.Method+" "+r.URL.Path == "GET /v1/plans" {
		answer(w, 200, map[string]any{"plans": s.Prices})
		return
	}
	if r.URL.Path == "/v1/challenge" {
		nonce := rand.Text()
		s.nonces[nonce] = time.Now()
		answer(w, 200, map[string]string{"nonce": nonce})
		return
	}
	body, _ := io.ReadAll(r.Body)
	lib, code := s.signer(r, body)
	if code != "" {
		answer(w, 401, map[string]string{"error": code})
		return
	}
	var in map[string]any
	json.Unmarshal(body, &in)
	s.Bodies[r.URL.Path] = append(s.Bodies[r.URL.Path], in)
	phone, _ := in["phone"].(string)
	install, _ := in["install"].(string)
	owner, _ := in["owner"].(string)
	plan := s.Plans[lib]
	switch {
	case s.Beta && (plan == "" || plan == "trial"):
		plan = "beta"
	case plan == "":
		plan = "none"
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /v1/license":
		if s.Licensing != nil {
			s.Licensing()
		}
		answer(w, 200, s.status(lib, plan))
	case "POST /v1/checkout":
		if p, _ := in["plan"].(string); !slices.Contains([]string{"monthly", "yearly", "lifetime", "family"}, p) {
			answer(w, 400, map[string]string{"error": "bad_plan"})
			return
		}
		answer(w, 200, map[string]string{"url": "https://checkout.example/" + lib})
	case "POST /v1/trial", "POST /v1/seat":
		if phone == "" || install == "" || owner == "" {
			answer(w, 400, map[string]string{"error": "bad_request"})
			return
		}
		if r.URL.Path == "/v1/seat" {
			s.seat(w, lib, plan, phone, install, owner)
			return
		}
		if s.Trials[lib] != 0 || s.Used[install] {
			answer(w, 409, map[string]string{"error": "trial_used"})
			return
		}
		s.Trials[lib], s.Phones[lib], s.Used[install] = time.Now().AddDate(0, 0, 10).Unix(), phone, true
		if s.Plans[lib] == "" {
			s.Plans[lib] = "trial"
		}
		answer(w, 200, map[string]string{"permit": s.permit(lib, "trial", phone, s.Trials[lib], owner, install)})
	case "POST /v1/refresh":
		permits := map[string]string{}
		phones, _ := in["phones"].([]any)
		var inUse []*Seat
		if paid(plan) && s.permitEnd(lib, plan) > time.Now().Unix() {
			inUse = s.inUse(lib, plan)
		}
		for _, p := range phones {
			p, _ := p.(string)
			if i := slices.IndexFunc(inUse, func(st *Seat) bool { return st.Phone == p }); i >= 0 {
				s.seen++
				inUse[i].Seen = s.seen
				permits[p] = s.permit(lib, plan, p, s.permitEnd(lib, plan), inUse[i].Owner, inUse[i].Install)
			} else if s.Phones[lib] == p && s.Trials[lib] > time.Now().Unix() {
				permits[p] = s.permit(lib, "trial", p, s.Trials[lib], "", "")
			}
		}
		answer(w, 200, map[string]any{"permits": permits})
	case "POST /v1/release":
		if i := slices.IndexFunc(s.Seated[lib], func(st Seat) bool { return st.Phone == phone }); i >= 0 {
			s.Seated[lib] = slices.Delete(s.Seated[lib], i, i+1)
			w.WriteHeader(204)
			return
		}
		answer(w, 404, map[string]string{"error": "unknown_phone"})
	default:
		http.NotFound(w, r)
	}
}

// seat gives owner's seat to phone, by the rules of docs/license.md, "Seats
// are people".
func (s *Server) seat(w http.ResponseWriter, lib, plan, phone, install, owner string) {
	if !paid(plan) || s.permitEnd(lib, plan) < time.Now().Unix() {
		answer(w, 402, map[string]string{"error": "no_license"})
		return
	}
	people := s.people(lib, plan)
	known := slices.ContainsFunc(s.Changes[lib], func(c Change) bool {
		return c.Plan == plan && c.Owner == owner && c.Install == install
	})
	_, person := people[owner]
	refuse := ""
	switch {
	case !person && len(people) >= seats(plan):
		refuse = "other_person"
	case person && !known && people[owner] == 0:
		refuse = "no_changes"
	}
	seated := s.Seated[lib]
	i := slices.IndexFunc(seated, func(st Seat) bool { return st.Owner == owner })
	switch {
	case refuse != "":
	// A seat past what the plan has now: another person's is released first.
	case i >= 0 && !slices.Contains(s.inUse(lib, plan), &seated[i]):
		refuse = "no_seat"
	// Seats from before seats were people take no person's place.
	case i < 0 && len(slices.DeleteFunc(slices.Clone(seated), func(st Seat) bool { return st.Owner == "" })) >= seats(plan):
		refuse = "no_seat"
	}
	if refuse != "" {
		answer(w, 409, map[string]string{"error": refuse})
		return
	}
	s.seen++
	if i < 0 {
		s.Seated[lib] = append(seated, Seat{Owner: owner})
		i = len(seated)
	}
	s.Seated[lib][i] = Seat{Owner: owner, Phone: phone, Install: install, Seen: s.seen}
	if !known {
		s.Changes[lib] = append(s.Changes[lib], Change{Owner: owner, Install: install, Plan: plan, At: time.Now()})
	}
	answer(w, 200, map[string]string{"permit": s.permit(lib, plan, phone, s.permitEnd(lib, plan), owner, install)})
}

// inUse are the seats of lib its plan has room for, those seen last first
// (ties: the newest).
func (s *Server) inUse(lib, plan string) []*Seat {
	seated := s.Seated[lib]
	all := make([]*Seat, len(seated))
	for i := range seated {
		all[len(seated)-1-i] = &seated[i]
	}
	slices.SortStableFunc(all, func(a, b *Seat) int { return cmp.Compare(b.Seen, a.Seen) })
	return all[:min(len(all), seats(plan))]
}

// people are the persons with a seat under lib's plan, and the phone
// changes each has left in the last 12 months: a first phone is none.
func (s *Server) people(lib, plan string) map[string]int {
	left, had := map[string]int{}, map[string]bool{}
	for _, c := range s.Changes[lib] {
		if c.Plan != plan {
			continue
		}
		if _, ok := left[c.Owner]; !ok {
			left[c.Owner] = changes
		}
		if had[c.Owner] && time.Since(c.At) < 365*24*time.Hour {
			left[c.Owner] = max(0, left[c.Owner]-1)
		}
		had[c.Owner] = true
	}
	return left
}

// signer is the library id of the key that signed r, or the error's code.
func (s *Server) signer(r *http.Request, body []byte) (string, string) {
	nonce := r.Header.Get("HW-Nonce")
	made, ok := s.nonces[nonce]
	delete(s.nonces, nonce)
	if !ok || time.Since(made) > 5*time.Minute {
		return "", "bad_nonce"
	}
	raw, err1 := base64.RawURLEncoding.DecodeString(r.Header.Get("HW-Key"))
	sig, err2 := base64.RawURLEncoding.DecodeString(r.Header.Get("HW-Sig"))
	pub, err3 := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err1 != nil || err2 != nil || err3 != nil {
		return "", "bad_signature"
	}
	bodySum := sha256.Sum256(body)
	signed := sha256.Sum256(fmt.Appendf(nil, "hw1\n%s\n%s\n%s\n%x", r.Method, r.URL.Path, nonce, bodySum))
	if !ecdsa.VerifyASN1(pub, signed[:], sig) {
		return "", "bad_signature"
	}
	id := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(id[:]), ""
}

// status is lib's license: a subscription or a trial ends, one paid once
// or the beta does not; a subscription past its end is in grace while its
// permits last. The trial's phone is among its phones.
func (s *Server) status(lib, plan string) map[string]any {
	phones, people := []map[string]any{}, []map[string]any{}
	for _, st := range s.inUse(lib, plan) {
		phones = append(phones, map[string]any{"phone": st.Phone, "expires": s.permitEnd(lib, plan)})
	}
	for owner, left := range s.people(lib, plan) {
		people = append(people, map[string]any{"owner": owner, "changes": left})
	}
	var ends, manage any
	switch plan {
	case "none":
		return map[string]any{"plan": plan, "state": "none", "expires": nil, "seats": 0, "phones": phones, "people": people, "manage": nil}
	case "trial":
		ends = s.Trials[lib]
		if s.Phones[lib] != "" {
			phones = append(phones, map[string]any{"phone": s.Phones[lib], "expires": ends})
		}
	case "monthly", "yearly":
		ends = s.paidEnd(lib)
		if s.Manage != "" {
			manage = s.Manage
		}
	}
	state, now := "active", time.Now().Unix()
	if end, ok := ends.(int64); ok && end < now {
		state = "expired"
		if plan != "trial" && s.permitEnd(lib, plan) > now {
			state = "grace"
		}
	}
	return map[string]any{"plan": plan, "state": state, "expires": ends, "seats": seats(plan), "phones": phones, "people": people, "manage": manage}
}

// paidEnd is the end of lib's paid period.
func (s *Server) paidEnd(lib string) int64 {
	if end := s.Ends[lib]; end != 0 {
		return end
	}
	return time.Now().AddDate(1, 0, 0).Unix()
}

// permitEnd is when a permit of lib's plan given now ends: a subscription's
// lasts the paid period and 7 days of grace, the beta's 14 days.
func (s *Server) permitEnd(lib, plan string) int64 {
	switch plan {
	case "monthly", "yearly":
		return s.paidEnd(lib) + 7*24*60*60
	case "beta":
		return time.Now().AddDate(0, 0, 14).Unix()
	}
	return s.paidEnd(lib)
}

// paid is a plan that gives seats.
func paid(plan string) bool { return plan != "none" && plan != "trial" }

// permit is signed by the server's key, as the server makes them: its
// license is the license's record id, or "trial"; owner and install are
// left out of a seat's from before seats were people.
func (s *Server) permit(lib, plan, phone string, exp int64, owner, install string) string {
	id := "trial"
	if plan != "trial" {
		id = "lic-" + lib
	}
	p := map[string]any{"v": 1, "kid": "test", "license": id, "plan": plan, "phone": phone, "library": lib, "iat": time.Now().Unix(), "exp": exp}
	if owner != "" {
		p["owner"], p["install"] = owner, install
	}
	payload, _ := json.Marshal(p)
	signed := "hw1." + base64.RawURLEncoding.EncodeToString(payload)
	sum := sha256.Sum256([]byte(signed))
	sig, _ := ecdsa.SignASN1(rand.Reader, s.Key, sum[:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// Permit is a permit for phone of lib ending at exp, as the server signs them.
func (s *Server) Permit(lib, phone string, exp int64) string {
	return s.permit(lib, "lifetime", phone, exp, "", "")
}

func seats(plan string) int {
	switch plan {
	case "family", "beta":
		return 4
	case "none":
		return 0
	}
	return 1
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
