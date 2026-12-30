// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package remote is the side of another computer: with a key of a library it
// speaks to it, in the phones' calls (docs/phone.md).
package remote

import (
	"bytes"
	"cmp"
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
	"strings"
	"time"
)

var (
	// ErrBadAddress is a text that is no library's address with its key.
	ErrBadAddress = errors.New("this is not the address of a library")
	// ErrKeyRefused is a key the library does not know, or no longer.
	ErrKeyRefused = errors.New("the library does not know this key")
	// ErrOther is another computer at the library's address.
	ErrOther = errors.New("another computer answers at this address")
	// ErrNoSpace is the library's disk full.
	ErrNoSpace = errors.New("the library's disk is full")
	// ErrRefused is a file the library does not take, whatever the try.
	ErrRefused = errors.New("the library refused the file")
	// ErrChanged is a file whose bytes are no longer those of its hash.
	ErrChanged = errors.New("the file changed while it was sent")
)

// AwayError is a library that does not answer, or is busy: to try again.
type AwayError struct{ Err error }

func (e AwayError) Error() string { return "the library does not answer: " + e.Err.Error() }
func (e AwayError) Unwrap() error { return e.Err }

// Key is what lets a computer send to a library: the token it is known by,
// and the SHA-256 of the key the library's certificate must have, so that
// the token is said to no other.
type Key struct {
	Token string
	Pin   []byte
}

// String is the key as it is typed: "TOKEN.PIN".
func (k Key) String() string { return k.Token + "." + base64.RawURLEncoding.EncodeToString(k.Pin) }

// ReadKey reads a key as String writes it.
func ReadKey(said string) (Key, error) {
	token, pin, _ := strings.Cut(strings.TrimSpace(said), ".")
	b, err := base64.RawURLEncoding.DecodeString(pin)
	if err != nil || len(b) != sha256.Size || token == "" {
		return Key{}, ErrBadAddress
	}
	return Key{token, b}, nil
}

// Port is where a library listens, when its address says none.
const Port = "45483"

// Address is where a library is and the key to it, in one:
// "https://TOKEN.PIN@HOST:PORT".
func Address(host string, k Key) string {
	return (&url.URL{Scheme: "https", User: url.User(k.String()), Host: host}).String()
}

// ReadAddress reads an address as Address writes it; the port may be left
// out.
func ReadAddress(said string) (host string, k Key, err error) {
	u, err := url.Parse(strings.TrimSpace(said))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User == nil {
		return "", Key{}, ErrBadAddress
	}
	if k, err = ReadKey(u.User.Username()); err != nil {
		return "", Key{}, ErrBadAddress
	}
	return net.JoinHostPort(u.Hostname(), cmp.Or(u.Port(), Port)), k, nil
}

// dialWait is how long the library is waited for to answer the line.
const dialWait = 5 * time.Second

// stall is how long a call that moves no byte is waited for, and answer how
// long the library is, once it has them all: it reads the photo back, and
// may wait its turn.
var stall, answer = 2 * time.Minute, 10 * time.Minute

// Client speaks to a library.
type Client struct {
	server string
	key    Key
	http   *http.Client
}

// New is a client of the library at server, HOST:PORT. Nothing is asked yet.
func New(server string, key Key) *Client {
	c := &Client{server: server, key: key}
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

// dial connects to the library, known by its key.
func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*dialWait)
	defer cancel()
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: dialWait}, Config: &tls.Config{
		// Its certificate is its own: known by its key, not by a name.
		InsecureSkipVerify: true, MinVersion: tls.VersionTLS13,
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return ErrOther
			}
			sum := sha256.Sum256(s.PeerCertificates[0].RawSubjectPublicKeyInfo)
			if subtle.ConstantTimeCompare(sum[:], c.key.Pin) != 1 {
				return ErrOther
			}
			return nil
		},
	}}
	return d.DialContext(ctx, "tcp", c.server)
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
	r.Header.Set("Authorization", "Bearer "+c.key.Token)
	w, err := c.http.Do(r)
	if errors.Is(err, ErrOther) {
		return ErrOther
	}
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
		return ErrKeyRefused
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

// Hello is the library's answer that the key is good: its computer's name,
// and whose photos these will be.
func (c *Client) Hello(ctx context.Context) (computer, profile string, err error) {
	var got struct{ Computer, Owner string }
	err = c.call(ctx, "GET", "/v1/hello", nil, 0, &got)
	return got.Computer, got.Owner, err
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

// File is a file to send: its content's hash, its name, its size, and what
// its folder says of its day when its camera and its name say nothing.
type File struct {
	Hash, Name string
	Size       int64
	Saved      time.Time
	Folder     string
}

// Put sends f, its bytes read from body. out: it was deleted from the
// library meanwhile, and stays out.
func (c *Client) Put(ctx context.Context, f File, body io.Reader) (out bool, err error) {
	q := url.Values{"name": {f.Name}}
	if !f.Saved.IsZero() {
		q.Set("saved", f.Saved.Format(time.RFC3339))
	}
	if f.Folder != "" {
		q.Set("folder", f.Folder)
	}
	var got struct{ Out bool }
	err = c.call(ctx, "PUT", "/v1/photo/"+f.Hash+"?"+q.Encode(), body, f.Size, &got)
	return got.Out, err
}
