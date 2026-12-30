// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/engine/enginetest"
	"github.com/ruvido/homewend/internal/license"
	"github.com/ruvido/homewend/internal/license/licensetest"
	"github.com/ruvido/homewend/internal/session"
)

// config has the engine keep its files in a folder of the test's own, and
// waits for its work in the background before the folder goes. Licences are
// asked of a stand-in, and the phones' ports are free ones, never those of a
// Homewend open on this computer.
func config(t *testing.T) {
	t.Helper()
	enginetest.Config(t)
	licensetest.New(t)
	was := phonePorts
	t.Cleanup(func() { phonePorts = was })
	phonePorts = freePorts(t)
	t.Cleanup(engine.Settle)
}

// freePorts is as many free ports as the phones' list has.
func freePorts(t *testing.T) (ports []int) {
	t.Helper()
	for range phonePorts {
		ln, err := net.Listen("tcp", ":0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		ports = append(ports, ln.Addr().(*net.TCPAddr).Port)
	}
	return ports
}

// Under test nothing reaches the licence server people use, nor the ports the
// phones of who runs them look for.
func TestATestTouchesNothingInUse(t *testing.T) {
	real := phonePorts
	config(t)
	if !strings.HasPrefix(license.BaseURL, "http://127.0.0.1:") {
		t.Errorf("licences are asked of %s", license.BaseURL)
	}
	if slices.ContainsFunc(phonePorts, func(p int) bool { return slices.Contains(real, p) }) {
		t.Errorf("the phones' ports are those in use: %v", phonePorts)
	}
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	return s
}

func get(s *Server, target string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r.Host = s.host
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	return w
}

func TestURLIsLoopbackWithToken(t *testing.T) {
	s := newTestServer(t)
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u.Host, "127.0.0.1:") || u.Query().Get("t") != s.token {
		t.Fatalf("URL %q: want 127.0.0.1 and the token", s.URL)
	}
}

func TestNoTokenNoPage(t *testing.T) {
	s := newTestServer(t)
	if w := get(s, "/", nil); w.Code != http.StatusForbidden {
		t.Fatalf("without a token: %d, want 403", w.Code)
	}
	if w := get(s, "/?t=wrong", nil); w.Code != http.StatusForbidden {
		t.Fatalf("wrong token: %d, want 403", w.Code)
	}
	if w := get(s, "/", &http.Cookie{Name: cookieName, Value: "wrong"}); w.Code != http.StatusForbidden {
		t.Fatalf("wrong cookie: %d, want 403", w.Code)
	}
}

func TestTokenBecomesCookie(t *testing.T) {
	s := newTestServer(t)
	w := get(s, "/?t="+s.token, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("token: %d to %q, want 303 to /", w.Code, w.Header().Get("Location"))
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value != s.token || !cookies[0].HttpOnly {
		t.Fatalf("cookie: %+v", cookies)
	}
	if w := get(s, "/", cookies[0]); w.Code == http.StatusForbidden {
		t.Fatal("with the cookie: still refused")
	}
}

func TestOtherHostRefused(t *testing.T) {
	s := newTestServer(t)
	r := httptest.NewRequest(http.MethodGet, "/?t="+s.token, nil)
	r.Host = "evil.example:80"
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("other host: %d, want 403", w.Code)
	}
}

func TestRoutesFallBackToThePage(t *testing.T) {
	files := fstest.MapFS{
		fallback:      {Data: []byte("page")},
		"_app/app.js": {Data: []byte("js")},
	}
	for target, want := range map[string]string{
		"/":             "page",
		"/library/2025": "page",
		"/_app/app.js":  "js",
	} {
		w := httptest.NewRecorder()
		servePage(w, httptest.NewRequest(http.MethodGet, target, nil), files)
		if body, _ := io.ReadAll(w.Body); string(body) != want {
			t.Errorf("%s: %q, want %q", target, body, want)
		}
	}
}

func TestNotBuilt(t *testing.T) {
	w := httptest.NewRecorder()
	servePage(w, httptest.NewRequest(http.MethodGet, "/", nil), fstest.MapFS{})
	if w.Code != http.StatusNotFound {
		t.Fatalf("no page: %d, want 404", w.Code)
	}
}

func TestSettingsThroughTheAPI(t *testing.T) {
	config(t)
	s := newTestServer(t)
	cookie := &http.Cookie{Name: cookieName, Value: s.token}

	put := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"theme":"dark"}`))
	put.Host = s.host
	put.AddCookie(cookie)
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, put)
	if w.Code != http.StatusOK {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	if got := get(s, "/api/settings", cookie); !strings.Contains(got.Body.String(), `"theme":"dark"`) {
		t.Fatalf("get: %s", got.Body)
	}
	// Each window says only what it changed: one hiding a person, another
	// changing the theme, keep both.
	for _, body := range []string{`{"hidden":["ann"]}`, `{"theme":"light"}`} {
		r := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(body))
		r.Host = s.host
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if got := get(s, "/api/settings", cookie).Body.String(); !strings.Contains(got, `"theme":"light"`) || !strings.Contains(got, `"hidden":["ann"]`) {
		t.Fatalf("both kept: %s", got)
	}

	bad := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"theme":"blue"}`))
	bad.Host = s.host
	bad.AddCookie(cookie)
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, bad)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad theme: %d, want 400", w.Code)
	}
}

func TestProfileSurvivesTheWindowsSettings(t *testing.T) {
	config(t)
	// The account is signed in: its folder is there.
	dir, err := engine.AccountDir("google/ann@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t)
	cookie := &http.Cookie{Name: cookieName, Value: s.token}
	put := func(path, body string) int {
		r := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		r.Host = s.host
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		return w.Code
	}

	if code := put("/api/profile?account=google/ann@example.com", `{"profile":"Ann"}`); code != http.StatusOK {
		t.Fatalf("profile: %d", code)
	}
	// A page that read the settings before the profile was set.
	if code := put("/api/settings", `{"theme":"dark"}`); code != http.StatusOK {
		t.Fatalf("settings: %d", code)
	}
	if got := get(s, "/api/settings", cookie).Body.String(); !strings.Contains(got, `"google/ann@example.com":"Ann"`) {
		t.Fatalf("the profile was lost: %s", got)
	}
	if code := put("/api/profile?account=google/ann@example.com", `{"profile":"../x"}`); code != http.StatusBadRequest {
		t.Fatalf("bad profile: %d, want 400", code)
	}
	// An account that is not here gets no profile.
	if code := put("/api/profile?account=google/bob@example.com", `{"profile":"Bob"}`); code != http.StatusNotFound {
		t.Fatalf("unknown account: %d, want 404", code)
	}
}

// A takeout's folder is asked by the profile it went in, which may no longer
// be its account's.
func TestFolderOfAProfile(t *testing.T) {
	config(t)
	s := newTestServer(t)
	cookie := &http.Cookie{Name: cookieName, Value: s.token}

	if got := get(s, "/api/folder?profile=ann", cookie); got.Code != http.StatusNotFound {
		t.Errorf("no library yet: %d, want 404", got.Code)
	}
	lib := t.TempDir()
	if err := engine.SetDefaultLibrary(lib); err != nil {
		t.Fatal(err)
	}
	got := get(s, "/api/folder?profile=ann", cookie)
	if want := strings.ReplaceAll(filepath.Join(lib, "ann"), `\`, `\\`); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), want) {
		t.Errorf("got %d %s, want %s", got.Code, got.Body, want)
	}
	if got := get(s, "/api/folder?profile=..%2Fx", cookie); got.Code != http.StatusBadRequest {
		t.Errorf("a path as a profile: %d, want 400", got.Code)
	}
}

// No browser to sign in with is not a fault of ours: the page is told apart,
// to say what to install.
func TestNoBrowserIsAFailedDependency(t *testing.T) {
	w := httptest.NewRecorder()
	reply(w, nil, fmt.Errorf("signing in: %w", session.ErrNoBrowser))
	if w.Code != http.StatusFailedDependency {
		t.Fatalf("no browser: %d, want 424", w.Code)
	}
}

// A library away is said as such, not as a failure to try again.
func TestALibraryAwayIsGone(t *testing.T) {
	w := httptest.NewRecorder()
	reply(w, nil, engine.LibraryGoneError{Root: "/mnt/nas/photos"})
	if w.Code != http.StatusGone {
		t.Errorf("status %d, want %d", w.Code, http.StatusGone)
	}
}

// Empty deletes the photos named in the request, and answers those left.
func TestEmptyThroughTheAPI(t *testing.T) {
	for _, dir := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "HOME", "AppData", "LocalAppData"} {
		t.Setenv(dir, t.TempDir())
	}
	root := t.TempDir()
	if err := engine.SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t)
	post := func(body string) (int, string) {
		r := httptest.NewRequest(http.MethodPost, "/api/trash/empty", strings.NewReader(body))
		r.Host = s.host
		r.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	for _, body := range []string{"", "{}", `{"photos":[]}`, "[1]"} {
		if code, _ := post(body); code != http.StatusBadRequest {
			t.Errorf("%q: %d, want 400", body, code)
		}
	}
	const photo = `{"photos":[{"hash":"a","profile":"ron"}]}`
	if code, out := post(photo); code != http.StatusOK || out != `{"left":[]}` {
		t.Errorf("a library with nothing in it: %d %s", code, out)
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if code, _ := post(photo); code != http.StatusGone {
		t.Errorf("its disk away: %d, want 410", code)
	}
}

// The history is said newest first, a list even when empty.
func TestUnpairedPhonesThroughTheAPI(t *testing.T) {
	config(t)
	s := newTestServer(t)
	cookie := &http.Cookie{Name: cookieName, Value: s.token}
	if got := get(s, "/api/phones", cookie); !strings.Contains(got.Body.String(), `"unpaired":[]`) {
		t.Errorf("none unpaired: %s", got.Body)
	}
	for _, p := range []struct{ name, by string }{{"Old", "phone"}, {"New", "computer"}} {
		code, err := engine.StartPairing("ron")
		if err != nil {
			t.Fatal(err)
		}
		phone, _, err := engine.Pair(code, p.name, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := engine.Unpair(phone.ID, p.by); err != nil {
			t.Fatal(err)
		}
	}
	var out struct{ Unpaired []engine.Unpaired }
	if err := json.Unmarshal(get(s, "/api/phones", cookie).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if u := out.Unpaired; len(u) != 2 || u[0].Name != "New" || u[0].By != "computer" || u[1].Name != "Old" || u[1].By != "phone" || u[0].Profile != "ron" {
		t.Errorf("unpaired %+v, want New then Old", u)
	}
}

// The paths of many photos come in one ask, in their order, "" for one not
// held.
func TestPathsInOneAsk(t *testing.T) {
	lib := newLibrary(t)
	hash := shelve(t, lib, "ron/2026/11/IMG_1.JPG", []byte("a photo"), november)
	page := httptest.NewServer(apiRoutes(nil, nil, nil, nil))
	defer page.Close()
	res, err := http.Post(page.URL+"/api/paths", "application/json", strings.NewReader(`[{"hash":"`+hash+`","profile":"sam"},{"hash":"`+hash+`","profile":"ron"}]`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got struct{ Paths []string }
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil || len(got.Paths) != 2 || got.Paths[0] != "" || got.Paths[1] != filepath.Join(lib, "ron", "2026", "11", "IMG_1.JPG") {
		t.Errorf("%d %+v %v", res.StatusCode, got, err)
	}
}

// The first opening asks where the photos go: a place is proposed, and a
// folder nobody can write in is refused, with nothing kept.
func TestTheFirstOpeningProposesAPlace(t *testing.T) {
	config(t)
	s := newTestServer(t)
	cookie := &http.Cookie{Name: cookieName, Value: s.token}
	var p engine.Place
	w := get(s, "/api/library/place", cookie)
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || filepath.Base(p.Dir) != "Homewend" {
		t.Fatalf("%+v %v: %s", p, err, w.Body)
	}
	file := filepath.Join(t.TempDir(), "a file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	choose := func(dir string) int {
		body, _ := json.Marshal(map[string]string{"dir": dir})
		r := httptest.NewRequest(http.MethodPut, "/api/library", strings.NewReader(string(body)))
		r.Host = s.host
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		return w.Code
	}
	if code := choose(file); code != http.StatusForbidden {
		t.Errorf("a file as the library: %d", code)
	}
	if kept, _ := engine.DefaultLibrary(); kept != "" {
		t.Errorf("kept %s", kept)
	}
	if code := choose(p.Dir); code != http.StatusOK {
		t.Errorf("the place proposed: %d", code)
	}
	// Whose the photos are is asked at the first import, not before.
	if got := get(s, "/api/overview", cookie).Body.String(); !strings.Contains(got, `"profiles":[]`) {
		t.Errorf("a library just begun has people: %s", got)
	}
}

// The window draws the library's disk: what is free, of how much.
func TestTheLibrarySaysItsDisk(t *testing.T) {
	newLibrary(t)
	s := newTestServer(t)
	w := get(s, "/api/library", &http.Cookie{Name: cookieName, Value: s.token})
	var got struct{ Free, Total int64 }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, w.Body)
	}
	if got.Free <= 0 || got.Total < got.Free {
		t.Errorf("free %d of %d", got.Free, got.Total)
	}
}
