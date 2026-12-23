// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves the interface: the built page, on the loopback only, to
// whoever holds the token in the URL. The desktop app is a window on this
// address; the page commands the downloader, so nothing else may reach it.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/ruvido/homewend/internal/engine"
)

// dist is the page as built by web/ (npm run build). Only .gitkeep is
// committed, so a binary built without the page serves "notBuilt".
//
//go:embed all:dist
var dist embed.FS

// fallback is the page SvelteKit writes for every route it did not prerender.
const fallback = "200.html"

const cookieName = "homewend"

// Version is the program's, as the release build set it: Settings shows it.
var Version = "dev"

// Server is the interface on 127.0.0.1, on a port the system picks.
type Server struct {
	// URL opens the page; it carries the token once, the cookie after that.
	URL   string
	token string
	host  string
	ln    net.Listener
	srv   *http.Server
	jobs  *engine.Jobs
	// the window's import from a card or a folder
	importing *engine.Importing
	// the phones' listener; nil when it could not start, and the window
	// runs without it
	phones *phoneListener
	// why it could not
	phonesFailed error
	// stop ends every request's context: Shutdown waits for the requests in
	// flight, and a sign-in is one until the person has signed in.
	stop context.CancelFunc
	ctx  context.Context // what stop ends
}

// Listen binds the loopback and makes a token for this run.
func Listen() (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	token := rand.Text()
	ctx, stop := context.WithCancel(context.Background())
	s := &Server{token: token, host: ln.Addr().String(), ln: ln, jobs: &engine.Jobs{}, importing: &engine.Importing{}, stop: stop, ctx: ctx}
	s.URL = "http://" + s.host + "/?t=" + token
	s.srv = &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	return s, nil
}

// KeepJobs keeps the downloads under way where the next run finds them, and
// starts again those the last run left: quitting the app does not end them.
func (s *Server) KeepJobs() error {
	f, err := engine.JobsFile()
	if err != nil {
		return err
	}
	s.jobs.File = f
	s.jobs.Resume()
	return nil
}

// KeepThumbnails makes the library's thumbnails while the server runs.
func (s *Server) KeepThumbnails() { go engine.KeepThumbnails(s.ctx) }

// ListenPhones opens the phones' listener; without it the window runs, and
// pairing says why.
func (s *Server) ListenPhones() error {
	var err error
	if s.phones, err = listenPhones(); err != nil {
		s.phonesFailed = err
		return err
	}
	// Quitting ends an upload under way too: the phone sends it again.
	s.phones.srv.BaseContext = func(net.Listener) context.Context { return s.ctx }
	go engine.KeepPermits(s.ctx)
	return nil
}

// Serve answers until Shutdown.
func (s *Server) Serve() error {
	if s.phones != nil {
		go func() {
			if err := s.phones.srv.Serve(s.phones.ln); !errors.Is(err, http.ErrServerClosed) {
				log.Printf("phones: %v", err)
			}
		}()
	}
	if err := s.srv.Serve(s.ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown stops taking requests, ends the ones in flight, and stops the
// downloads and waits for them: each one's browser is closed before the
// program exits, or it would keep the account's profile locked.
func (s *Server) Shutdown(ctx context.Context) error {
	s.stop()
	err := s.srv.Shutdown(ctx)
	if s.phones != nil {
		err = errors.Join(err, s.phones.shutdown(ctx))
	}
	s.jobs.StopAll()
	// An import stops between two files: the one being copied is finished
	// first, and the rest come in next time.
	<-s.importing.Stop()
	// The dates from names and the links found end at their next photo.
	return errors.Join(err, engine.StopBackground(ctx))
}

func (s *Server) handler() http.Handler {
	files, _ := fs.Sub(dist, "dist")
	api := apiRoutes(s.jobs, s.importing, func() *phoneListener { return s.phones }, func() error { return s.phonesFailed })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A page on another site can resolve its own name to 127.0.0.1;
		// the Host header is what tells that request apart from ours.
		if r.Host != s.host {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		if t := r.URL.Query().Get("t"); t != "" {
			if !s.valid(t) {
				http.Error(w, "wrong token", http.StatusForbidden)
				return
			}
			// The token leaves the address bar: from here on the cookie
			// carries it, and it is never sent to another site.
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: t, Path: "/",
				HttpOnly: true, SameSite: http.SameSiteStrictMode})
			q := r.URL.Query()
			q.Del("t")
			r.URL.RawQuery = q.Encode()
			http.Redirect(w, r, r.URL.String(), http.StatusSeeOther)
			return
		}
		if c, err := r.Cookie(cookieName); err != nil || !s.valid(c.Value) {
			http.Error(w, "open Homewend from the app", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		servePage(w, r, files)
	})
}

func (s *Server) valid(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

// servePage serves a built file, or the app's fallback for a route.
func servePage(w http.ResponseWriter, r *http.Request, files fs.FS) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = fallback
	}
	if _, err := fs.Stat(files, name); err != nil {
		name = fallback
	}
	if _, err := fs.Stat(files, name); err != nil {
		http.Error(w, notBuilt, http.StatusNotFound)
		return
	}
	http.ServeFileFS(w, r, files, name)
}

const notBuilt = "the interface is not in this build: run npm run build in web/"
