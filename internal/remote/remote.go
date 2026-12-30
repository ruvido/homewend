// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package remote is the side of another computer: it pairs with a library
// and speaks to it with the phones' calls (docs/phone.md).
package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrBadPairing is a text that is no pairing's.
	ErrBadPairing = errors.New("this is not a pairing text of Homewend")
	// ErrBadCode is a code the library does not take: used, or not the last made.
	ErrBadCode = errors.New("the pairing code was used already, or a newer one was made")
	// ErrNotPaired is a library that no longer knows this computer.
	ErrNotPaired = errors.New("the library no longer knows this computer")
	// ErrNoSpace is the library's disk full.
	ErrNoSpace = errors.New("the library's disk is full")
	// ErrTooOld is a library whose Homewend pairs with phones only.
	ErrTooOld = errors.New("the library's Homewend is too old to pair with a computer")
	// ErrRefused is a file the library does not take, whatever the try.
	ErrRefused = errors.New("the library refused the file")
	// ErrChanged is a file whose bytes are no longer those of its hash.
	ErrChanged = errors.New("the file changed while it was sent")
)

// AwayError is a library that does not answer, or is busy: to try again.
type AwayError struct{ Err error }

func (e AwayError) Error() string { return "the library does not answer: " + e.Err.Error() }
func (e AwayError) Unwrap() error { return e.Err }

// Pairing is what the text a library shows says: where it is, the key its
// certificate must have, and the code, good once.
type Pairing struct {
	Hosts []string
	Key   string
	Code  string
}

// ReadPairing reads the text of a pairing, "homewend://pair?…".
func ReadPairing(text string) (Pairing, error) {
	u, err := url.Parse(strings.TrimSpace(text))
	if err != nil || u.Scheme != "homewend" || u.Host != "pair" {
		return Pairing{}, ErrBadPairing
	}
	q := u.Query()
	p := Pairing{Key: q.Get("k"), Code: q.Get("c")}
	for _, h := range strings.Split(q.Get("h"), ",") {
		if h != "" {
			p.Hosts = append(p.Hosts, h)
		}
	}
	if key, err := base64.RawURLEncoding.DecodeString(p.Key); err != nil || len(key) != sha256.Size || p.Code == "" {
		return Pairing{}, ErrBadPairing
	}
	return p, nil
}

// Library is a library this computer is paired with, as it is kept.
type Library struct {
	Name    string   `json:"name"`    // what the person calls it here
	Profile string   `json:"profile"` // whose photos these go with, there
	Hosts   []string `json:"hosts"`
	Key     string   `json:"key"`
	Token   string   `json:"token"`
}

// dialWait is how long one address is waited for before the next is tried.
const dialWait = 5 * time.Second

// stall is how long a call that moves no byte is waited for, and answer how
// long the library is, once it has them all: it reads the photo back, and
// may wait its turn.
var stall, answer = 2 * time.Minute, 10 * time.Minute

// Client speaks to a library.
type Client struct {
	lib  Library
	http *http.Client
	mu   sync.Mutex
	at   string // the address that answered last
}

// New is a client of lib. Nothing is asked yet.
func New(lib Library) *Client {
	c := &Client{lib: lib}
	c.http = &http.Client{Transport: &http.Transport{
		// No proxy, no HTTP/2: the library's own listener, a connection
		// for each file at once (web.listenPhones).
		DialTLSContext:      func(ctx context.Context, _, _ string) (net.Conn, error) { return c.dial(ctx) },
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     30 * time.Second,
	}}
	return c
}

// Close ends the connections kept.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// dial connects to the first address that answers with the library's key:
// another computer at an address the library once had is passed over.
func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	c.mu.Lock()
	hosts := slices.Clone(c.lib.Hosts)
	if i := slices.Index(hosts, c.at); i > 0 {
		hosts = append([]string{c.at}, slices.Delete(hosts, i, i+1)...)
	}
	c.mu.Unlock()
	if len(hosts) == 0 {
		return nil, errors.New("no address is known")
	}
	var failed error
	for _, host := range hosts {
		d := tls.Dialer{NetDialer: &net.Dialer{Timeout: dialWait}, Config: &tls.Config{
			// Its certificate is its own: known by its key, not by a name.
			InsecureSkipVerify: true, MinVersion: tls.VersionTLS13,
			VerifyConnection: func(s tls.ConnectionState) error { return checkKey(s, c.lib.Key) },
		}}
		try, cancel := context.WithTimeout(ctx, 2*dialWait)
		conn, err := d.DialContext(try, "tcp", host)
		cancel()
		if err == nil {
			c.mu.Lock()
			c.at = host
			c.mu.Unlock()
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		failed = errors.Join(failed, err)
	}
	return nil, failed
}

func checkKey(s tls.ConnectionState, key string) error {
	if len(s.PeerCertificates) == 0 {
		return errors.New("no certificate")
	}
	sum := sha256.Sum256(s.PeerCertificates[0].RawSubjectPublicKeyInfo)
	if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(key)) != 1 {
		return errors.New("another computer answers at this address")
	}
	return nil
}

// call sends body and reads the answer into out.
func (c *Client) call(ctx context.Context, method, path string, body io.Reader, size int64, out any) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	watch := time.AfterFunc(stall, cancel)
	defer watch.Stop()
	if body != nil {
		body = &moving{body, watch}
	} else {
		watch.Reset(answer)
	}
	r, err := http.NewRequestWithContext(ctx, method, "https://homewend"+path, body)
	if err != nil {
		return err
	}
	r.ContentLength = size
	if c.lib.Token != "" {
		r.Header.Set("Authorization", "Bearer "+c.lib.Token)
	}
	w, err := c.http.Do(r)
	if err != nil {
		return AwayError{err}
	}
	defer w.Body.Close()
	data, err := io.ReadAll(io.LimitReader(w.Body, 4<<20))
	if err != nil {
		return AwayError{err}
	}
	if w.StatusCode/100 == 2 {
		if out == nil {
			return nil
		}
		return json.Unmarshal(data, out)
	}
	var said struct{ Error string }
	json.Unmarshal(data, &said)
	err = fmt.Errorf("%d %s", w.StatusCode, said.Error)
	switch w.StatusCode {
	case http.StatusUnauthorized:
		return ErrNotPaired
	case http.StatusForbidden:
		return ErrBadCode
	case http.StatusInsufficientStorage:
		return ErrNoSpace
	case http.StatusUnprocessableEntity:
		return ErrChanged
	case http.StatusConflict, http.StatusServiceUnavailable, http.StatusInternalServerError:
		return AwayError{err}
	}
	return fmt.Errorf("%w: %w", ErrRefused, err)
}

// moving is a body that puts off its call's end as it is read: a file goes on
// for as long as it moves.
type moving struct {
	io.Reader
	watch *time.Timer
}

func (m *moving) Read(p []byte) (int, error) {
	n, err := m.Reader.Read(p)
	if err != nil {
		m.watch.Reset(answer)
	} else {
		m.watch.Reset(stall)
	}
	return n, err
}

func (c *Client) ask(ctx context.Context, path string, in, out any) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return c.call(ctx, "POST", path, bytes.NewReader(data), int64(len(data)), out)
}

// Pair takes p's code to its library as the computer called device, and is
// the library to keep, called name here, or as its computer is.
func Pair(ctx context.Context, p Pairing, name, device string) (Library, error) {
	lib := Library{Name: name, Hosts: p.Hosts, Key: p.Key}
	c := New(lib)
	defer c.Close()
	var got struct {
		Token, Computer, Owner string
		Features               []string
	}
	if err := c.ask(ctx, "/v1/pair", map[string]string{"code": p.Code, "name": device, "kind": "computer"}, &got); err != nil {
		return lib, err
	}
	lib.Token, lib.Profile = got.Token, got.Owner
	if lib.Name == "" {
		lib.Name = got.Computer
	}
	if !slices.Contains(got.Features, "computer") {
		// It took this computer for a phone, on a seat of its license: undone.
		old := New(lib)
		defer old.Close()
		old.ask(ctx, "/v1/unpair", struct{}{}, nil)
		return lib, ErrTooOld
	}
	return lib, nil
}

// Hello asks whether the library is there and still knows this computer.
func (c *Client) Hello(ctx context.Context) error {
	return c.call(ctx, "GET", "/v1/hello", nil, 0, nil)
}

// Disk is the library's disk, and what of it the library's files take. Total
// is zero when it is not known.
type Disk struct{ Free, Total, Photos, Raw, Videos int64 }

// Disk asks for the library's disk.
func (c *Client) Disk(ctx context.Context) (Disk, error) {
	var hello struct{ Disk Disk }
	err := c.call(ctx, "GET", "/v1/hello", nil, 0, &hello)
	return hello.Disk, err
}

// MaxHave is how many hashes one Have asks about.
const MaxHave = 1000

// Held is what the library says of the hashes asked: those it has, and
// those deleted from it, which it does not take back. It lacks the others.
type Held struct{ Have, Out []string }

// Have asks which of hashes, MaxHave at most, the library has.
func (c *Client) Have(ctx context.Context, hashes []string) (Held, error) {
	var h Held
	err := c.ask(ctx, "/v1/have", map[string]any{"hashes": hashes}, &h)
	return h, err
}

// File is a photo to send: its content's hash, its name, its size, and all
// that is known of it, as JSON (library.Card).
type File struct {
	Hash, Name string
	Size       int64
	Card       []byte
}

// Taken is what became of a file sent: Out, it was deleted from the library
// and stays out; New, it is in now, and was not.
type Taken struct{ Out, New bool }

// Put sends f, its bytes read from body.
func (c *Client) Put(ctx context.Context, f File, body io.Reader) (got Taken, err error) {
	q := url.Values{"name": {f.Name}}
	if n := len(f.Card); n > 0 {
		q.Set("card", strconv.Itoa(n))
		body = io.MultiReader(bytes.NewReader(f.Card), body)
	}
	err = c.call(ctx, "PUT", "/v1/photo/"+f.Hash+"?"+q.Encode(), body, f.Size+int64(len(f.Card)), &got)
	return got, err
}

// Preview is an app's preview, and what names its card.
type Preview struct {
	Hash string `json:"hash"`
	Card string `json:"card"`
}

// Looked are those of previews, MaxHave at most, that the library was sent
// before with the same card: there is nothing new in them.
func (c *Client) Looked(ctx context.Context, previews []Preview) ([]string, error) {
	var got struct{ Looked []string }
	err := c.ask(ctx, "/v1/previews", map[string]any{"previews": previews}, &got)
	return got.Looked, err
}

// Told is what is known of a photo the library has, as JSON.
type Told struct {
	Hash string          `json:"hash"`
	Card json.RawMessage `json:"card"`
}

// Tell gives photos the library has what is known of them here; MaxHave at
// most, and MaxTold bytes.
func (c *Client) Tell(ctx context.Context, told []Told) error {
	return c.ask(ctx, "/v1/cards", map[string]any{"photos": told}, nil)
}

// MaxTold is how many bytes of cards one Tell carries.
const MaxTold = 8 << 20

// Films gives the videos the library has what an app says of them here, each
// as JSON (library.CardFilm), MaxHave at most, and are the names of those it
// has not. dry only looks.
func (c *Client) Films(ctx context.Context, films []json.RawMessage, dry bool) ([]string, error) {
	var got struct{ Missing []string }
	err := c.ask(ctx, "/v1/films", map[string]any{"films": films, "dry": dry}, &got)
	return got.Missing, err
}

// Beside is a file an app kept beside its photos: where it goes in the
// library, and its size.
type Beside struct {
	As   string `json:"as"`
	Size int64  `json:"size"`
}

// Lacking are those of files, MaxHave at most, that the library has not.
func (c *Client) Lacking(ctx context.Context, files []Beside) ([]string, error) {
	var got struct{ Lacking []string }
	err := c.ask(ctx, "/v1/beside", map[string]any{"files": files}, &got)
	return got.Lacking, err
}

// PutBeside sends one.
func (c *Client) PutBeside(ctx context.Context, f Beside, body io.Reader) error {
	return c.call(ctx, "PUT", "/v1/beside?"+url.Values{"as": {f.As}}.Encode(), body, f.Size, nil)
}
