// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/license"
	"github.com/ruvido/homewend/internal/session"
	"github.com/ruvido/homewend/internal/takeout"
	"github.com/ruvido/homewend/internal/thumb"
)

// apiRoutes are the engine calls the page makes. Each is a thin translation
// to JSON: what they do lives in the engine.
func apiRoutes(jobs *engine.Jobs, importing *engine.Importing, phones func() *phoneListener, phonesFailed func() error) http.Handler {
	mux := http.NewServeMux()
	// One sign-in at a time: a second click must not open a second browser.
	var signingIn sync.Mutex
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		s, err := engine.LoadSettings()
		reply(w, s, err)
	})
	// The window changes what it shows; the library and the profiles are
	// changed by their own calls, so a page holding older settings cannot
	// undo them.
	mux.HandleFunc("PUT /api/settings", func(w http.ResponseWriter, r *http.Request) {
		// Only what is sent: two windows, each changing one thing, keep both.
		var in struct {
			Theme   *string          `json:"theme"`
			Hidden  *[]string        `json:"hidden"`
			Presets *[]engine.Preset `json:"presets"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s, err := engine.UpdateSettings(func(s *engine.Settings) {
			if in.Theme != nil {
				s.Theme = *in.Theme
			}
			if in.Hidden != nil {
				s.Hidden = *in.Hidden
			}
			if in.Presets != nil {
				s.Presets = *in.Presets
			}
		})
		reply(w, s, err)
	})
	// Whose photos an account's are: the folder of the library they go in.
	mux.HandleFunc("PUT /api/profile", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Profile string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reply(w, body, engine.SetProfile(r.URL.Query().Get("account"), body.Profile))
	})
	// A profile renamed: its folder, and all that names it.
	mux.HandleFunc("POST /api/profile/rename", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ From, To string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reply(w, body, engine.RenameProfile(body.From, body.To, jobs, importing))
	})
	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		s, err := engine.LoadSettings()
		if err != nil {
			reply(w, nil, err)
			return
		}
		o, err := engine.LibraryOverview(s)
		reply(w, o, err)
	})
	// Cheap to ask every second: the page reads the overview again when it
	// moves. The thumbnails being made, the phones backing up, and the raw
	// files being developed go with it.
	mux.HandleFunc("GET /api/changes", func(w http.ResponseWriter, r *http.Request) {
		n, err := engine.LibraryChanges()
		reply(w, map[string]any{"changes": n, "thumbs": engine.ThumbsMade(), "emptying": engine.EmptyingNow(), "backups": engine.BackingNow(), "developing": engine.DevelopingNow(), "importing": importing.Now()}, err)
	})
	// Sign-in happens in the system browser; the request waits for it. With
	// no account named it signs in a new one.
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		if !signingIn.TryLock() {
			http.Error(w, "a sign-in is already open", http.StatusConflict)
			return
		}
		defer signingIn.Unlock()
		id := r.URL.Query().Get("account")
		if id == "" {
			var err error
			if id, err = engine.NextAccount(); err != nil {
				reply(w, nil, err)
				return
			}
		}
		sess, err := engine.AccountSession(id)
		if err != nil {
			reply(w, nil, err)
			return
		}
		if _, _, err := engine.Login(r.Context(), sess, nil); err != nil {
			reply(w, nil, err)
			return
		}
		// A new sign-in's folder takes its address's name.
		a, err := engine.Adopt(id)
		reply(w, a, err)
	})
	mux.HandleFunc("GET /api/photos", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		s, err := engine.LoadSettings()
		if err != nil {
			reply(w, nil, err)
			return
		}
		list, err := engine.Photos(s, q.Get("year"), q.Get("album"), q.Get("nodate") != "", q.Get("view"), limit)
		reply(w, list, err)
	})
	// The photos whose file is gone, taken out of the library: one, or all;
	// kept out of the imports only when asked.
	mux.HandleFunc("POST /api/missing/out", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Photo   *library.Key `json:"photo"`
			KeepOut bool         `json:"keep_out"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		n, err := engine.TakeOutMissing(body.Photo, body.KeepOut)
		reply(w, map[string]int{"taken": n}, err)
	})
	// Photos picked in the library archived or put in the Trash, or back.
	// A copy has its own heart, and is deleted alone, for good; it is
	// archived with its file.
	mux.HandleFunc("POST /api/mark", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			State  library.State     `json:"state"`
			On     bool              `json:"on"`
			Photos []library.CopyKey `json:"photos"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Photos) == 0 || !slices.Contains([]library.State{library.Archived, library.Trashed, library.Favorite}, body.State) {
			http.Error(w, "photos and archived, trashed or favorite are needed", http.StatusBadRequest)
			return
		}
		var photos []library.Key
		var copies []library.CopyKey
		for _, p := range body.Photos {
			if p.Copy == "" || body.State == library.Archived {
				photos = append(photos, p.Key)
			} else if body.State == library.Favorite || body.On {
				copies = append(copies, p)
			}
		}
		var err error
		if len(copies) > 0 {
			state := body.State
			if state == library.Trashed {
				state = library.Copy
			}
			err = engine.MarkCopies(state, copies, body.State == library.Favorite && body.On)
		}
		done := []library.Key{}
		if len(photos) > 0 && err == nil {
			done, err = engine.Mark(body.State, photos, body.On)
		}
		reply(w, map[string]int{"marked": len(done) + len(copies)}, err)
	})
	// Albums made, renamed, deleted, filled and emptied in the window, in one
	// write: the albums' ids, those made too.
	mux.HandleFunc("POST /api/albums", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Changes []library.AlbumChange `json:"changes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Changes) == 0 {
			http.Error(w, "changes are needed", http.StatusBadRequest)
			return
		}
		s, err := engine.LoadSettings()
		if err != nil {
			reply(w, nil, err)
			return
		}
		ids, err := engine.ChangeAlbums(s.Hidden, body.Changes)
		reply(w, map[string][]string{"ids": ids}, err)
	})
	// A phone's folder shown in All photos again, or hidden from it.
	mux.HandleFunc("POST /api/folders", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Phone string `json:"phone"`
			ID    string `json:"id"`
			Shown bool   `json:"shown"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Phone == "" || body.ID == "" {
			http.Error(w, "a phone and a folder are needed", http.StatusBadRequest)
			return
		}
		reply(w, struct{}{}, engine.ShowFolder(body.Phone, body.ID, body.Shown))
	})
	// Whether deleting the album takes it off a phone too.
	mux.HandleFunc("GET /api/albums/{id}/phone", func(w http.ResponseWriter, r *http.Request) {
		s, err := engine.LoadSettings()
		if err != nil {
			reply(w, nil, err)
			return
		}
		on, err := engine.AlbumOnPhone(s.Hidden, r.PathValue("id"))
		reply(w, map[string]bool{"phone": on}, err)
	})
	// A copy of each photo or copy picked, as it is shown: the copies made.
	mux.HandleFunc("POST /api/copy", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Photos []library.CopyKey `json:"photos"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Photos) == 0 {
			http.Error(w, "photos are needed", http.StatusBadRequest)
			return
		}
		made, err := engine.MakeCopies(body.Photos)
		reply(w, map[string][]library.CopyKey{"copies": made}, err)
	})
	// RAWs of film negatives shown printed, or as they came: printing is
	// in the background, and said as developing.
	mux.HandleFunc("POST /api/negative", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On     bool          `json:"on"`
			Photos []library.Key `json:"photos"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Photos) == 0 {
			http.Error(w, "photos are needed", http.StatusBadRequest)
			return
		}
		reply(w, map[string]bool{"ok": true}, engine.Convert(body.Photos, body.On))
	})
	// The photos the Trash showed, deleted for good; the reply is those left.
	mux.HandleFunc("POST /api/trash/empty", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Photos []library.Key `json:"photos"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Photos) == 0 {
			http.Error(w, "photos are needed", http.StatusBadRequest)
			return
		}
		left, err := engine.EmptyTrash(body.Photos)
		reply(w, map[string][]library.Key{"left": left}, err)
	})
	// Dates given to photos picked in the library; when is a clock written as UTC.
	mux.HandleFunc("POST /api/dates", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Photos []library.Key `json:"photos"`
			When   time.Time     `json:"when"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Photos) == 0 || !library.Givable(body.When) {
			http.Error(w, "photos and a date are needed", http.StatusBadRequest)
			return
		}
		n, err := engine.GiveDates(body.Photos, body.When)
		reply(w, map[string]int{"moved": n}, err)
	})
	mux.HandleFunc("POST /api/cards/eject", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Path string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Path == "" {
			http.Error(w, "a card is needed", http.StatusBadRequest)
			return
		}
		reply(w, nil, engine.EjectCard(body.Path))
	})
	// The phones paired, without their tokens, those unpaired, newest first,
	// and whether a code waits.
	mux.HandleFunc("GET /api/phones", func(w http.ResponseWriter, r *http.Request) {
		p, err := engine.LoadPhones()
		for i := range p.Phones {
			p.Phones[i].Token = ""
		}
		if p.Phones == nil {
			p.Phones = []engine.Phone{}
		}
		// Never null: the page reads its length.
		unpaired := append([]engine.Unpaired{}, p.Unpaired...)
		slices.Reverse(unpaired)
		out := map[string]any{"phones": p.Phones, "unpaired": unpaired, "pairing": engine.Pairing()}
		if phonesFailed != nil && errors.Is(phonesFailed(), ErrPortsTaken) {
			out["unreachable"] = true
		}
		reply(w, out, err)
	})
	// Add a phone: a code for the profile chosen, as the QR's text.
	mux.HandleFunc("POST /api/phones/pair", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Profile string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		l := phones()
		if l == nil {
			http.Error(w, "the phones' listener did not start: see homewend.log", http.StatusServiceUnavailable)
			return
		}
		code, err := engine.StartPairing(body.Profile)
		reply(w, map[string]string{"qr": l.pairText(code)}, err)
	})
	mux.HandleFunc("DELETE /api/phones/pair", func(w http.ResponseWriter, r *http.Request) {
		engine.StopPairing()
		reply(w, nil, nil)
	})
	mux.HandleFunc("DELETE /api/phones/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, engine.Unpair(r.PathValue("id"), "computer"))
	})
	// The library's plan, as the license server keeps it (docs/license.md).
	mux.HandleFunc("GET /api/license", func(w http.ResponseWriter, r *http.Request) {
		s, err := engine.License()
		reply(w, s, err)
	})
	// The plans on sale and their prices, for Buy; 503 with no answer, and
	// nothing offers to buy.
	mux.HandleFunc("GET /api/license/plans", func(w http.ResponseWriter, r *http.Request) {
		list, err := engine.Plans()
		reply(w, map[string]any{"plans": list}, err)
	})
	// Buy: the seller's page for the plan chosen, opened in the browser.
	mux.HandleFunc("POST /api/license/checkout", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Plan string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		url, err := engine.Checkout(body.Plan)
		reply(w, map[string]string{"url": url}, err)
	})
	mux.HandleFunc("GET /api/license/kit", func(w http.ResponseWriter, r *http.Request) {
		words, err := engine.KitWords()
		reply(w, map[string][]string{"words": words}, err)
	})
	// The words typed so far, checked as Restore is being filled in.
	mux.HandleFunc("POST /api/license/words", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Words []string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		bad, kit := engine.CheckWords(body.Words)
		reply(w, map[string]any{"bad": bad, "kit": kit}, nil)
	})
	mux.HandleFunc("POST /api/license/restore", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Words []string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reply(w, nil, engine.Restore(body.Words))
	})
	mux.HandleFunc("POST /api/turn/{hash}", func(w http.ResponseWriter, r *http.Request) {
		turned, err := engine.Turn(photoOf(r), r.URL.Query().Get("copy"), r.URL.Query().Has("right"))
		reply(w, turned, err)
	})
	// A photo's edit, or its copy's, as the editor opens on it: its JSON, and
	// the photo's turn, which the list says only of a photo with no edit.
	mux.HandleFunc("GET /api/edit/{hash}", func(w http.ResponseWriter, r *http.Request) {
		value, turn, versions, err := engine.EditOf(photoOf(r), r.URL.Query().Get("copy"))
		reply(w, map[string]any{"value": json.RawMessage(value), "turn": turn, "versions": versions}, err)
	})
	// Auto: the light tools for a photo, read under the crop of its edit as
	// the editor has it, the body.
	mux.HandleFunc("POST /api/auto/{hash}", func(w http.ResponseWriter, r *http.Request) {
		value, err := io.ReadAll(io.LimitReader(r.Body, edit.MaxSize+1))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		adjust, err := engine.Auto(r.Context(), photoOf(r), r.URL.Query().Get("positive"), string(value))
		reply(w, adjust, err)
	})
	// Edits saved in the window, or put back: each photo its own, null for none.
	mux.HandleFunc("POST /api/edits", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Photos []library.CopyKey `json:"photos"`
			Edits  []json.RawMessage `json:"edits"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Photos) == 0 {
			http.Error(w, "photos and an edit for each are needed", http.StatusBadRequest)
			return
		}
		values := make([]string, len(body.Edits))
		for i, e := range body.Edits {
			values[i] = string(e)
		}
		shown, err := engine.SetEdits(body.Photos, values)
		reply(w, map[string][]library.Shown{"shown": shown}, err)
	})
	// A preset on photos picked in the library: how each is shown now, and
	// what Undo sends back to /api/edits: those it changed, as they were.
	mux.HandleFunc("POST /api/adjust", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Photos []library.CopyKey `json:"photos"`
			edit.Preset
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Photos) == 0 {
			http.Error(w, "photos and a preset are needed", http.StatusBadRequest)
			return
		}
		shown, changed, before, err := engine.Adjust(body.Photos, body.Preset)
		edits := make([]json.RawMessage, len(before))
		for i, b := range before {
			edits[i] = json.RawMessage(b)
		}
		reply(w, map[string]any{"shown": shown, "undo": map[string]any{"photos": changed, "edits": edits}}, err)
	})
	mux.HandleFunc("GET /api/latest", func(w http.ResponseWriter, r *http.Request) {
		list, err := engine.Latest(6, 0, "")
		reply(w, list, err)
	})
	mux.HandleFunc("GET /api/about/{hash}", func(w http.ResponseWriter, r *http.Request) {
		a, err := engine.About(photoOf(r))
		reply(w, a, err)
	})
	mux.HandleFunc("GET /api/file/{hash}", func(w http.ResponseWriter, r *http.Request) {
		f, err := engine.FileOf(photoOf(r))
		reply(w, f, err)
	})
	for path, picture := range map[string]func(context.Context, library.Key, string, string) (string, bool, error){"thumb": engine.Thumbnail, "preview": engine.Preview} {
		mux.HandleFunc("GET /api/"+path+"/{hash}", func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			// The viewer's ask for the photos either side.
			if r.Header.Get("X-Ahead") != "" {
				ctx = engine.Ahead(ctx)
			}
			file, kept, err := picture(ctx, photoOf(r), r.URL.Query().Get("edit"), r.URL.Query().Get("positive"))
			// The page went away: a killed ffmpeg says so as its own error.
			if r.Context().Err() != nil {
				return
			}
			if err != nil {
				reply(w, nil, err)
				return
			}
			cacheFor(w, kept)
			http.ServeFile(w, r, file)
		})
	}
	mux.HandleFunc("GET /api/original/{hash}", func(w http.ResponseWriter, r *http.Request) {
		path, err := engine.PathOf(photoOf(r))
		if err != nil {
			reply(w, nil, err)
			return
		}
		http.ServeFile(w, r, path)
	})
	// Where a photo is on disk, for the shell to show it in the file manager.
	mux.HandleFunc("GET /api/path/{hash}", func(w http.ResponseWriter, r *http.Request) {
		path, err := engine.PathOf(photoOf(r))
		reply(w, map[string]string{"path": path}, err)
	})
	// Where many photos are, in one ask: a whole library copied to the
	// clipboard is one request, not one each. "" for one not held.
	mux.HandleFunc("POST /api/paths", func(w http.ResponseWriter, r *http.Request) {
		var keys []library.Key
		if err := json.NewDecoder(r.Body).Decode(&keys); err != nil {
			http.Error(w, "photos are needed", http.StatusBadRequest)
			return
		}
		paths, err := engine.PathsOf(keys)
		reply(w, map[string][]string{"paths": paths}, err)
	})
	mux.HandleFunc("GET /api/folder", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		// A takeout's folder is its profile's, which may no longer be its
		// account's.
		if p := q.Get("profile"); p != "" {
			path, err := engine.ProfileFolder(p)
			reply(w, map[string]string{"path": path}, err)
			return
		}
		s, err := engine.LoadSettings()
		if err != nil {
			reply(w, nil, err)
			return
		}
		path, err := engine.Folder(s, q.Get("account"), q.Get("year"), q.Get("album"), q.Get("nodate") != "")
		reply(w, map[string]string{"path": path}, err)
	})
	mux.HandleFunc("GET /api/library", func(w http.ResponseWriter, r *http.Request) {
		disk, err := engine.LibraryDisk()
		reply(w, disk, err)
	})
	// Where the library would be kept, before it is: the folder asked about,
	// or with none the one proposed.
	mux.HandleFunc("GET /api/library/place", func(w http.ResponseWriter, r *http.Request) {
		p, err := engine.PlaceFor(r.URL.Query().Get("dir"))
		reply(w, p, err)
	})
	mux.HandleFunc("PUT /api/library", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Dir string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Dir == "" {
			http.Error(w, "a folder is needed", http.StatusBadRequest)
			return
		}
		dir, err := engine.ChooseLibrary(body.Dir)
		reply(w, map[string]string{"dir": dir}, err)
	})
	// Bringing photos home runs in the engine; the page asks where it stands.
	mux.HandleFunc("POST /api/get", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		dir, err := engine.LibraryHere()
		if err != nil {
			reply(w, nil, err)
			return
		}
		s, err := engine.LoadSettings()
		if err != nil {
			reply(w, nil, err)
			return
		}
		year, _ := strconv.Atoi(q.Get("year"))
		g := engine.Get{Year: year, Library: dir, Takeout: q.Get("export"), New: q.Get("new") != "", Again: q.Get("again") != "", Profile: s.ProfileFor(q.Get("account"))}
		err = jobs.Start(q.Get("account"), g)
		reply(w, jobs.State(q.Get("account")), err)
	})
	mux.HandleFunc("GET /api/job", func(w http.ResponseWriter, r *http.Request) {
		reply(w, jobs.State(r.URL.Query().Get("account")), nil)
	})
	mux.HandleFunc("POST /api/job/stop", func(w http.ResponseWriter, r *http.Request) {
		account := r.URL.Query().Get("account")
		jobs.Stop(account)
		reply(w, jobs.State(account), nil)
	})
	// How many photos and videos the account has on Google, by year, as last
	// counted; and whether a count runs, or why the last one failed.
	mux.HandleFunc("GET /api/years", func(w http.ResponseWriter, r *http.Request) {
		account := r.URL.Query().Get("account")
		counts, err := engine.LoadYearCounts(account)
		if err != nil {
			reply(w, nil, err)
			return
		}
		running, failed := jobs.Counting(account)
		out := struct {
			*engine.YearCounts
			Counting bool   `json:"counting"`
			Error    string `json:"error,omitempty"`
		}{YearCounts: counts, Counting: running}
		if failed != nil {
			out.Error = failed.Error()
		}
		reply(w, out, nil)
	})
	mux.HandleFunc("POST /api/years", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]string{}, jobs.Count(r.URL.Query().Get("account")))
	})
	// Signing out deletes the account's browser profile: its Google cookies
	// go, its photos stay.
	mux.HandleFunc("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("account")
		dir, err := engine.AccountDir(id)
		if err == nil {
			// The job's browser must be gone before its profile is.
			<-jobs.Stop(id)
			_, err = engine.Logout(dir)
		}
		reply(w, map[string]string{}, err)
	})
	mux.HandleFunc("GET /api/about", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]string{"version": Version}, nil)
	})
	// What a takeout made on Google holds: its manifest, fetched alone.
	mux.HandleFunc("POST /api/takeouts/contents", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		sess, err := engine.AccountSession(q.Get("account"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		root, err := engine.LibraryHere()
		if err != nil {
			reply(w, nil, err)
			return
		}
		years, err := engine.ReadContents(r.Context(), sess, root, q.Get("export"))
		reply(w, map[string][]string{"years": years}, err)
	})
	mux.HandleFunc("GET /api/takeouts", func(w http.ResponseWriter, r *http.Request) {
		sess, err := engine.AccountSession(r.URL.Query().Get("account"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		// local: what this computer knows, for when Google does not answer.
		if r.URL.Query().Get("local") != "" {
			list, err := engine.Asked(sess)
			reply(w, list, err)
			return
		}
		list, err := engine.WithPast(sess)
		reply(w, list, err)
	})
	mux.HandleFunc("GET /api/imports", func(w http.ResponseWriter, r *http.Request) {
		list, err := engine.Imports()
		reply(w, list, err)
	})
	// Importing a card or a folder: the cards in now, then a look at what
	// one would bring, then the copy, each running in the engine while the
	// page asks where it stands.
	mux.HandleFunc("GET /api/cards", func(w http.ResponseWriter, r *http.Request) {
		reply(w, engine.Cards(), nil)
	})
	mux.HandleFunc("POST /api/import/plan", func(w http.ResponseWriter, r *http.Request) {
		ask, ok := askOf(w, r)
		if !ok {
			return
		}
		err := importing.Plan(ask)
		reply(w, importing.State(), err)
	})
	mux.HandleFunc("POST /api/import", func(w http.ResponseWriter, r *http.Request) {
		ask, ok := askOf(w, r)
		if !ok {
			return
		}
		err := importing.Import(ask)
		reply(w, importing.State(), err)
	})
	mux.HandleFunc("POST /api/import/takeout", func(w http.ResponseWriter, r *http.Request) {
		ask, ok := askOf(w, r)
		if !ok {
			return
		}
		err := importing.Takeout(ask)
		reply(w, importing.State(), err)
	})
	mux.HandleFunc("GET /api/import/arrived", func(w http.ResponseWriter, r *http.Request) {
		list, err := importing.Arrived(6)
		reply(w, list, err)
	})
	mux.HandleFunc("POST /api/import/again", func(w http.ResponseWriter, r *http.Request) {
		err := importing.Again()
		reply(w, importing.State(), err)
	})
	// A file of the card looked at, small, for picking the ones with a
	// wrong date. Asked again each time: another card in the same place
	// has other photos under the same names.
	mux.HandleFunc("GET /api/import/thumb", func(w http.ResponseWriter, r *http.Request) {
		path, err := importing.Thumbnail(r.Context(), r.URL.Query().Get("file"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-cache")
		http.ServeFile(w, r, path)
	})
	mux.HandleFunc("GET /api/import", func(w http.ResponseWriter, r *http.Request) {
		reply(w, importing.State(), nil)
	})
	mux.HandleFunc("POST /api/import/stop", func(w http.ResponseWriter, r *http.Request) {
		<-importing.Stop()
		reply(w, importing.State(), nil)
	})
	return mux
}

// cacheFor says how long an answer is good for. The content's never changes:
// it is named by it. That of a file another program changed does.
func cacheFor(w http.ResponseWriter, kept bool) {
	w.Header().Set("Cache-Control", "private, no-cache")
	if kept {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	}
}

// photoOf is the photo a request is about: its hash, and whose library's.
func photoOf(r *http.Request) library.Key {
	return library.Key{Hash: r.PathValue("hash"), Profile: r.URL.Query().Get("profile")}
}

// askOf is what the page asks of an import, read from the request; a body
// that does not read is said, and false.
func askOf(w http.ResponseWriter, r *http.Request) (engine.ImportAsk, bool) {
	var ask engine.ImportAsk
	if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return ask, false
	}
	return ask, true
}

// reply writes v as JSON, or the error: a mistake in the request is the
// caller's, anything else is ours.
func reply(w http.ResponseWriter, v any, err error) {
	switch {
	case errors.Is(err, engine.ErrBadTheme), errors.Is(err, engine.ErrBadProfile), errors.Is(err, license.ErrBadWords), errors.Is(err, library.ErrBadAlbum), errors.Is(err, library.ErrNoFolder):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, engine.ErrNotWritable):
		http.Error(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, engine.ErrProfileCase):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	// A name in use is the one condition of a rename the page can meet.
	case errors.Is(err, library.ErrProfileTaken):
		http.Error(w, err.Error(), http.StatusPreconditionFailed)
	case errors.Is(err, library.ErrNotMoved):
		http.Error(w, err.Error(), http.StatusLocked)
	case errors.As(err, new(engine.NoSpaceError)):
		http.Error(w, err.Error(), http.StatusInsufficientStorage)
	// The library's disk is away: nothing the request did wrong, nothing
	// to try again until it is back.
	case errors.As(err, new(engine.LibraryGoneError)):
		http.Error(w, err.Error(), http.StatusGone)
	case errors.Is(err, engine.ErrJobRunning), errors.Is(err, engine.ErrImportRunning), errors.Is(err, engine.ErrNothingToRunAgain), errors.Is(err, engine.ErrNoUserYet), errors.Is(err, engine.ErrLibraryBusy), errors.Is(err, engine.ErrOtherPerson), errors.Is(err, engine.ErrPlanHere):
		http.Error(w, err.Error(), http.StatusConflict)
	// The license server away: what it keeps cannot be known now.
	case errors.Is(err, license.ErrNoAnswer):
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	case errors.Is(err, takeout.ErrSignedOut):
		http.Error(w, err.Error(), http.StatusUnauthorized)
	// Nothing the request or we did wrong: the machine lacks what signing
	// in needs, and the page says what to install.
	case errors.Is(err, session.ErrNoBrowser):
		http.Error(w, "no Chromium-family browser found", http.StatusFailedDependency)
	// A file nothing here draws: no use asking again, nothing to log.
	case errors.Is(err, thumb.ErrNoDecoder):
		http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, engine.ErrNoLibrary), errors.Is(err, engine.ErrNoSuchAccount):
		http.Error(w, err.Error(), http.StatusNotFound)
	case err != nil:
		// Ours, so the log says it; a page that went away is not.
		if !errors.Is(err, context.Canceled) {
			log.Printf("api: %v", err)
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
	default:
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
}
