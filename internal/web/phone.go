// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/mdns"
	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
)

// maxHave is how many hashes one call asks about (docs/phone.md), and
// maxAsk the bytes a call's JSON may take: anyone on the network can call.
// 500 album records of the longest names, some 1,300 bytes each escaped, do
// not fit: the contract's limit is 128 KB (marks.md), and a phone says fewer.
const (
	maxHave = 1000
	maxAsk  = 128 << 10
)

// features are the calls a phone may find, or not on an older computer;
// "live": a Live Photo is one entry of the library (docs/library.md).
// Copies are said beside them, as "copies": true (docs/edit.md, "Copies").
// "permit": the library's id and the phone's permit are handed over
// (docs/license.md). "albums": an album is made and changed by the marks'
// call, and read in the list (docs/marks.md, "Albums").
var features = []string{"marks", "edits", "library", "dates", "empty", "live", "permit", "albums", "folders", "computer"}

// phoneListener is the second listener, on the local network, for the
// phones' calls only: nothing of /api/ is reachable from it. Over TLS with
// the computer's own certificate, which the phone pins by its key.
type phoneListener struct {
	ln   net.Listener
	srv  *http.Server
	port int
	pin  []byte // SHA-256 of the certificate's public key
	// The listener said on the local network by DNS-SD, for a phone whose
	// addresses no longer answer; nil when multicast could not start.
	mdns *mdns.Server
}

// phonePorts are the only ports the phones' listener takes, in this order
// (docs/phone.md, "The port"): a phone that does not find the computer where
// it was tries them all.
var phonePorts = []int{45483, 45484, 45485, 45486}

// portWait is how long the ports are tried again: a Homewend closing still
// holds its own for a moment.
var portWait = 5 * time.Second

// ErrPortsTaken is every port of the list taken by other programs.
var ErrPortsTaken = errors.New("phones can't reach this computer: ports 45483–45486 are in use")

// listenOn takes the kept port if it is free, else the first free one of
// phonePorts, never another.
func listenOn(kept int) (net.Listener, error) {
	ports := phonePorts
	if slices.Contains(ports, kept) {
		ports = append([]int{kept}, slices.DeleteFunc(slices.Clone(ports), func(p int) bool { return p == kept })...)
	}
	for end := time.Now().Add(portWait); ; time.Sleep(portWait / 20) {
		for _, port := range ports {
			if ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port)); err == nil {
				return ln, nil
			}
		}
		if time.Now().After(end) {
			return nil, ErrPortsTaken
		}
	}
}

// service is the DNS-SD type the listener is advertised as (docs/phone.md).
const service = "_homewend._tcp"

// listenPhones binds the port kept in phones.json, or a free one the first
// time, kept so the QR's address stays true across restarts.
func listenPhones() (*phoneListener, error) {
	cert, pin, err := engine.PhoneCert()
	if err != nil {
		return nil, err
	}
	p, err := engine.LoadPhones()
	if err != nil {
		return nil, err
	}
	ln, err := listenOn(p.Port)
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if port != p.Port {
		if _, err := engine.UpdatePhones(func(p *engine.Phones) error { p.Port = port; return nil }); err != nil {
			ln.Close()
			return nil, err
		}
	}
	// No NextProtos: HTTP/1.1 only, a connection for each call at once. Over
	// HTTP/2 a phone's copies would share one TCP connection, which a far,
	// lossy line holds to a few tens of KB/s however wide it is
	// (lossy_test.go).
	l := &phoneListener{port: port, pin: pin,
		ln: tls.NewListener(phoneConns{ln}, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13})}
	// No ReadTimeout: a video takes minutes. An idle connection is closed.
	l.srv = &http.Server{Handler: phoneRoutes(l), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	// shortcut: the addresses advertised are those at start; a new address
	// is advertised after the app starts again, meanwhile /v1/hello tells it.
	var ips []net.IP
	for _, a := range localAddresses() {
		ips = append(ips, net.ParseIP(a))
	}
	// No network yet: nothing is advertised rather than the loopback the
	// library would look up instead.
	if len(ips) == 0 {
		log.Printf("phones: not advertised on the network: no address yet")
		return l, nil
	}
	// The instance is the host's first label: a dot in it ("Mac.local", a
	// domain) would be read as part of the service type. Its address is
	// said under .local, where a phone's resolver looks.
	host, _ := os.Hostname()
	inst, _, _ := strings.Cut(host, ".")
	zone, err := mdns.NewMDNSService(inst, service, "", inst+".local.", port, ips, []string{"k=" + l.key()})
	if err == nil {
		// The library logs every odd packet on the network: not ours to read.
		l.mdns, err = mdns.NewServer(&mdns.Config{Zone: zone, Logger: log.New(io.Discard, "", 0)})
	}
	if err != nil {
		// The phone still finds the computer at the addresses it knows.
		log.Printf("phones: not advertised on the network: %v", err)
	}
	return l, nil
}

// phoneConns closes a connection whose write was given up: TLS cannot go on
// after it, and would wait 5 seconds more for its goodbye to be taken.
type phoneConns struct{ net.Listener }

func (l phoneConns) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	return phoneConn{c}, err
}

type phoneConn struct{ net.Conn }

func (c phoneConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		c.Conn.Close()
	}
	return n, err
}

// pairText is what the QR says: the addresses, the key's pin, the code.
func (l *phoneListener) pairText(code string) string {
	q := url.Values{"h": {strings.Join(l.hosts(), ",")}, "k": {l.key()}, "c": {code}}
	return "homewend://pair?" + q.Encode()
}

// ErrNotServing is a computer whose Homewend does not listen for others.
var ErrNotServing = errors.New("Homewend is not open on this computer")

// ComputerPairText is what pairText says, for a code made outside the window
// (engine.StartComputerPairing): the window, open, answers it.
func ComputerPairText(code string) (string, error) {
	p, err := engine.LoadPhones()
	if err != nil {
		return "", err
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p.Port)), 2*time.Second)
	if err != nil {
		return "", ErrNotServing
	}
	c.Close()
	_, pin, err := engine.PhoneCert()
	if err != nil {
		return "", err
	}
	return (&phoneListener{port: p.Port, pin: pin}).pairText(code), nil
}

// hosts are where a phone reaches the listener now: every network's address.
func (l *phoneListener) hosts() []string {
	hosts := []string{}
	for _, ip := range localAddresses() {
		hosts = append(hosts, net.JoinHostPort(ip, strconv.Itoa(l.port)))
	}
	return hosts
}

// key is the pin a phone checks, as the QR and DNS-SD say it.
func (l *phoneListener) key() string { return base64.RawURLEncoding.EncodeToString(l.pin) }

func (l *phoneListener) shutdown(ctx context.Context) error {
	if l.mdns != nil {
		l.mdns.Shutdown()
	}
	return l.srv.Shutdown(ctx)
}

// localAddresses are this computer's IPv4 addresses on the networks it is
// on, the loopback left out.
func localAddresses() []string {
	var ips []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				ips = append(ips, n.IP.String())
			}
		}
	}
	return ips
}

// heard logs a phone's hello when it comes back after a silence, and now and
// then while it stays: whether a phone reached the computer, and from where,
// without a line every half minute.
func heard(phone engine.Phone, from string) {
	hellos.Lock()
	defer hellos.Unlock()
	now := time.Now()
	last := hellos.at[phone.ID]
	hellos.at[phone.ID] = now
	if now.Sub(last) > time.Minute || now.Sub(hellos.said[phone.ID]) > 10*time.Minute {
		hellos.said[phone.ID] = now
		log.Printf("phone %q: hello from %s", phone.Name, from)
	}
}

var hellos = struct {
	sync.Mutex
	at, said map[string]time.Time
}{at: map[string]time.Time{}, said: map[string]time.Time{}}

// askedHashes reads the hashes a phone sends, at most maxHave, and answers
// 400 when they are not that.
func askedHashes(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	var in struct{ Hashes []string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAsk)).Decode(&in); err != nil || len(in.Hashes) > maxHave {
		phoneError(w, http.StatusBadRequest, fmt.Sprintf("at most %d hashes", maxHave))
		return nil, false
	}
	return in.Hashes, true
}

// isHash is whether s is a SHA-256 in lowercase hex.
func isHash(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && strings.ToLower(s) == s
}

// askedHash is the hash a call names, and answers 400 when it is not one.
func askedHash(w http.ResponseWriter, r *http.Request) (string, bool) {
	hash := r.PathValue("hash")
	if !isHash(hash) {
		phoneError(w, http.StatusBadRequest, "the hash is SHA-256 in lowercase hex")
		return "", false
	}
	return hash, true
}

func phoneRoutes(l *phoneListener) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/pair", func(w http.ResponseWriter, r *http.Request) {
		// Install is the phone's own id, for its seat or trial; an older phone
		// sends none.
		var in struct{ Code, Name, Install, Kind string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAsk)).Decode(&in); err != nil || strings.TrimSpace(in.Name) == "" {
			phoneError(w, http.StatusBadRequest, "a code and a name are needed")
			return
		}
		phone, token, err := engine.Pair(in.Code, in.Name, in.Install, in.Kind)
		if err != nil {
			phoneReply(w, nil, err)
			return
		}
		host, _ := os.Hostname()
		paired := map[string]any{"token": token, "computer": host, "owner": phone.Profile, "ownerId": phone.OwnerID, "features": features, "copies": true}
		withPermit(paired, phone)
		if phone.PermitError != "" {
			paired["permit_error"] = phone.PermitError
		}
		phoneReply(w, paired, nil)
	})
	// The phone asks, when it opens, whether it is still paired, with whom,
	// and where the computer is now: an address changed meanwhile heals.
	mux.Handle("GET /v1/hello", paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		heard(phone, r.RemoteAddr)
		host, _ := os.Hostname()
		hello := map[string]any{"computer": host, "owner": phone.Profile, "ownerId": phone.OwnerID, "hosts": l.hosts(), "features": features, "copies": true}
		withPermit(hello, engine.RenewPermit(phone))
		// The library unanswered (its disk away, a catalog not read): hello
		// still says the phone is paired and where the computer is.
		if lib, err := engine.LibraryOf(phone); err == nil && lib.Known {
			hello["disk"] = map[string]int64{"free": lib.Free, "total": lib.Total,
				"photos": lib.Bytes[""], "raw": lib.Bytes["raw"], "videos": lib.Bytes["video"]}
			hello["photos"] = lib.Photos
		}
		phoneReply(w, hello, nil)
	}))
	// Unpaired from the phone: the computer forgets it as from its own menu.
	mux.Handle("POST /v1/unpair", paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		phoneReply(w, struct{}{}, engine.Unpair(phone.ID, "phone"))
	}))
	mux.Handle("POST /v1/have", paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		hashes, ok := askedHashes(w, r)
		if !ok {
			return
		}
		held, err := engine.Have(phone, hashes)
		phoneReply(w, held, err)
	}))
	// Pause and Resume on the phone, said as they are pressed; and how far it
	// is in reading its photos, before it sends any.
	mux.Handle("POST /v1/backup", paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		var in struct {
			Paused  *bool `json:"paused"`
			Reading *int  `json:"reading"`
			Of      *int  `json:"of"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || in.Paused == nil && (in.Reading == nil || in.Of == nil || *in.Reading < 0 || *in.Reading > *in.Of) {
			phoneError(w, http.StatusBadRequest, `{"paused": true or false} is needed, or {"reading": n, "of": m}`)
			return
		}
		if in.Paused == nil {
			engine.BackupReading(phone, *in.Reading, *in.Of)
			phoneReply(w, struct{}{}, nil)
			return
		}
		engine.BackupPaused(phone, *in.Paused)
		phoneReply(w, struct{}{}, nil)
	}))
	mux.Handle("POST /v1/marks", paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAsk))
		if errors.As(err, new(*http.MaxBytesError)) {
			phoneError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("at most %d bytes", maxAsk))
			return
		}
		var q library.MarkQuestion
		if err != nil || json.Unmarshal(body, &q) != nil {
			phoneReply(w, nil, library.ErrNotMarks)
			return
		}
		answer, err := engine.Marks(phone, q)
		phoneReply(w, answer, err)
	}))
	// Held until there is something to hear, or for a while.
	mux.Handle("GET /v1/marks", paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		after, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		if err != nil || after < 0 {
			phoneReply(w, nil, library.ErrNotMarks)
			return
		}
		var states []library.State
		for _, s := range strings.FieldsFunc(r.URL.Query().Get("states"), func(r rune) bool { return r == ',' }) {
			states = append(states, library.State(s))
		}
		var list *string
		if r.URL.Query().Has("list") {
			list = new(r.URL.Query().Get("list"))
		}
		changed, listed, err := engine.WaitForMarks(r.Context(), phone, r.URL.Query().Get("shelf"), after, states, list)
		answer := map[string]bool{"changed": changed}
		if listed {
			answer["list"] = true
		}
		phoneReply(w, answer, err)
	}))
	// What the phone's owner sets on its photos: the call, the state, on or
	// off, and the reply's key.
	for _, m := range []struct {
		path  string
		state library.State
		on    bool
		reply string
	}{
		{"archive", library.Archived, true, "archived"},
		{"unarchive", library.Archived, false, "unarchived"},
		{"trash", library.Trashed, true, "trashed"},
		{"untrash", library.Trashed, false, "untrashed"},
	} {
		mux.Handle("POST /v1/"+m.path, paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
			hashes, ok := askedHashes(w, r)
			if !ok {
				return
			}
			done, err := engine.MarkOf(phone, m.state, hashes, m.on)
			phoneReply(w, map[string][]string{m.reply: done}, err)
		}))
	}
	// Emptied on the phone, maybe while this computer was away.
	mux.Handle("POST /v1/trash/empty", paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		var in struct{ Photos []engine.SeenInTrash }
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAsk)).Decode(&in)
		if err != nil || len(in.Photos) > maxHave || slices.ContainsFunc(in.Photos, func(p engine.SeenInTrash) bool { return !isHash(p.Hash) }) {
			phoneError(w, http.StatusBadRequest, fmt.Sprintf("at most %d photos, each a hash and an ago", maxHave))
			return
		}
		emptied, kept, err := engine.EmptyTrashOf(phone, in.Photos)
		phoneReply(w, map[string][]string{"emptied": emptied, "kept": kept}, err)
	}))
	mux.Handle("PUT /v1/photo/{hash}", paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		hash, ok := askedHash(w, r)
		if !ok {
			return
		}
		// A file's name, not a path: "..", "." or one with a slash is refused.
		name := r.URL.Query().Get("name")
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || len(name) > 255 || r.ContentLength < 0 {
			phoneError(w, http.StatusBadRequest, "a file's name and a Content-Length are needed")
			return
		}
		// Whatever the phone's gallery holds is kept, its extension known or
		// not: a photo the library cannot show yet is still backed up.
		card, size, err := cardBefore(r)
		if err != nil {
			phoneError(w, http.StatusBadRequest, err.Error())
			return
		}
		got, err := engine.ReceivePhoto(r.Context(), phone, hash, name, size, card, r.Body)
		if card != nil {
			phoneReply(w, map[string]bool{"out": got.Out, "new": got.New}, err)
			return
		}
		if err == nil && got.New {
			phoneJSON(w, http.StatusCreated, got)
			return
		}
		phoneReply(w, got, err)
	}))
	// A computer's: what it knows of photos the library has, and the files
	// an app kept beside its photos.
	mux.Handle("POST /v1/cards", ofComputer(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		var in struct{ Photos []library.Told }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCards)).Decode(&in); err != nil || len(in.Photos) > maxHave ||
			slices.ContainsFunc(in.Photos, func(t library.Told) bool { return !isHash(t.Hash) }) {
			phoneError(w, http.StatusBadRequest, fmt.Sprintf("at most %d photos, each a hash and a card", maxHave))
			return
		}
		phoneReply(w, struct{}{}, engine.Tell(r.Context(), phone, in.Photos))
	}))
	mux.Handle("POST /v1/previews", ofComputer(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		var in struct{ Previews []library.Preview }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCards)).Decode(&in); err != nil || len(in.Previews) > maxHave {
			phoneError(w, http.StatusBadRequest, fmt.Sprintf("at most %d previews", maxHave))
			return
		}
		looked, err := engine.Looked(phone, in.Previews)
		phoneReply(w, map[string][]string{"looked": looked}, err)
	}))
	mux.Handle("POST /v1/films", ofComputer(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		var in struct {
			Films []library.CardFilm
			Dry   bool
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCards)).Decode(&in); err != nil || len(in.Films) > maxHave {
			phoneError(w, http.StatusBadRequest, fmt.Sprintf("at most %d films", maxHave))
			return
		}
		missing, err := engine.TellFilms(r.Context(), phone, in.Films, in.Dry)
		phoneReply(w, map[string][]string{"missing": missing}, err)
	}))
	mux.Handle("POST /v1/beside", ofComputer(func(w http.ResponseWriter, r *http.Request, _ engine.Phone) {
		var in struct{ Files []engine.Beside }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCards)).Decode(&in); err != nil || len(in.Files) > maxHave {
			phoneError(w, http.StatusBadRequest, fmt.Sprintf("at most %d files", maxHave))
			return
		}
		lacking, err := engine.BesideLacking(in.Files)
		phoneReply(w, map[string][]string{"lacking": lacking}, err)
	}))
	mux.Handle("PUT /v1/beside", ofComputer(func(w http.ResponseWriter, r *http.Request, _ engine.Phone) {
		if r.ContentLength < 0 {
			phoneError(w, http.StatusBadRequest, "a Content-Length is needed")
			return
		}
		phoneReply(w, struct{}{}, engine.ReceiveBeside(engine.Beside{As: r.URL.Query().Get("as"), Size: r.ContentLength}, r.Body))
	}))
	libraryRoutes(mux)
	return mux
}

// maxCards are the bytes of a call that says what is known of photos.
const maxCards = 16 << 20

// maxCard are those of one, the previews that go with it in it.
const maxCard = 256 << 20

// cardBefore reads the card before a photo's bytes, "card" of them, and is
// the size of the photo after it; nil with none.
func cardBefore(r *http.Request) (*library.Card, int64, error) {
	said := r.URL.Query().Get("card")
	if said == "" {
		return nil, r.ContentLength, nil
	}
	n, err := strconv.ParseInt(said, 10, 64)
	if err != nil || n <= 0 || n > maxCard || n > r.ContentLength {
		return nil, 0, library.ErrBadCard
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, n))
	if err != nil {
		return nil, 0, err
	}
	var card library.Card
	if err := json.Unmarshal(data, &card); err != nil {
		return nil, 0, library.ErrBadCard
	}
	return &card, r.ContentLength - n, nil
}

// ofComputer is paired, for another computer only.
func ofComputer(next func(http.ResponseWriter, *http.Request, engine.Phone)) http.Handler {
	return paired(func(w http.ResponseWriter, r *http.Request, phone engine.Phone) {
		if phone.Kind != engine.Computer {
			phoneError(w, http.StatusNotFound, engine.ErrNotHere.Error())
			return
		}
		next(w, r, phone)
	})
}

// withPermit adds to answer the library's id and phone's permit, those
// there are.
func withPermit(answer map[string]any, phone engine.Phone) {
	// The phone's own id, which its permit names: a phone paired before
	// permits never kept it from pair, and learns it here.
	answer["phone"] = phone.ID
	lib, permit := engine.PermitOf(phone)
	if lib != "" {
		answer["library"] = lib
	}
	if permit != "" {
		answer["permit"] = permit
	}
}

// paired lets in only a request with the token of a paired phone.
func paired(next func(http.ResponseWriter, *http.Request, engine.Phone)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			phoneError(w, http.StatusUnauthorized, engine.ErrNoPhone.Error())
			return
		}
		phone, err := engine.PhoneOf(token)
		if err != nil {
			phoneReply(w, nil, err)
			return
		}
		next(w, r, phone)
	})
}

// phoneReply answers a phone: JSON, or an error as {"error": …} with its
// status (docs/phone.md, "The contract").
func phoneReply(w http.ResponseWriter, v any, err error) {
	switch {
	case err == nil:
		phoneJSON(w, http.StatusOK, v)
	case errors.Is(err, engine.ErrBadCode):
		phoneError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, engine.ErrNoPhone):
		phoneError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, engine.ErrNotThisHash):
		phoneError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.As(err, new(engine.NoSpaceError)):
		phoneError(w, http.StatusInsufficientStorage, err.Error())
	case errors.Is(err, engine.ErrLibraryBusy):
		phoneError(w, http.StatusConflict, err.Error())
	case errors.Is(err, engine.ErrNotHere):
		phoneError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, engine.ErrFileGone):
		phoneError(w, http.StatusGone, err.Error())
	// The phone is gone, or Homewend quits.
	case errors.Is(err, context.Canceled):
		phoneError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, library.ErrNotMarks), errors.Is(err, library.ErrBadCard):
		phoneError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, engine.ErrNoLibrary), errors.Is(err, engine.ErrEmptyLibrary), errors.Is(err, library.ErrNoMarks), errors.As(err, new(engine.LibraryGoneError)):
		phoneError(w, http.StatusServiceUnavailable, err.Error())
	default:
		log.Printf("phone: %v", err)
		phoneError(w, http.StatusInternalServerError, err.Error())
	}
}

func phoneError(w http.ResponseWriter, status int, msg string) {
	phoneJSON(w, status, map[string]string{"error": msg})
}

func phoneJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	out := json.NewEncoder(w)
	out.SetEscapeHTML(false) // an edit is as it was said, and no longer
	out.Encode(v)
}
