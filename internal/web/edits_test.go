// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
)

// The window's pictures of a photo with an edit are named by it, and kept for
// ever; a phone's stay the file's, and so does its list.
func TestTheWindowIsGivenTheEdit(t *testing.T) {
	lib, url := phonesLibrary(t)
	hash := shelve(t, lib, "ron/2026/11/IMG_1.JPG", jpegOf(300, 200), november)
	ron := pairWith(t, url, "ron")
	before := ron.is("thumb", "/v1/thumb/"+hash, http.StatusOK)
	tag, l := ron.list()
	page := httptest.NewServer(apiRoutes(nil, nil, nil, nil))
	defer page.Close()
	window := &testPhone{t: t, url: page.URL}
	edit := func() string {
		t.Helper()
		var list engine.PhotoList
		_, body := window.gets("/api/photos")
		if err := json.Unmarshal(body, &list); err != nil || len(list.Photos) != 1 {
			t.Fatalf("%s", body)
		}
		return list.Photos[0].Edit
	}
	if code, a := ron.call("POST", "/v1/marks", fmt.Sprintf(`{"shelf":%q,"after":0,"install":"A","states":["edit"],"marks":[{"n":1,"hash":%q,"state":"edit","ago":0,
		"value":{"adjust":{},"tools":2,"crop":{"turns":0,"flip":false,"angle":0,"x":0,"y":0,"w":0.5,"h":1,"shape":"Free"}}}]}`, l.Shelf, hash)); code != http.StatusOK {
		t.Fatalf("%d %+v", code, a)
	}
	thumbIs := func(edit string, want image.Point, kept bool) {
		t.Helper()
		res, body := window.gets("/api/thumb/" + hash + "?profile=ron&edit=" + edit)
		img, _, err := image.Decode(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("%s %v", body, err)
		}
		if got := img.Bounds().Size(); got != want || strings.Contains(res.Header.Get("Cache-Control"), "immutable") != kept {
			t.Errorf("%s: %v %s", edit, got, res.Header.Get("Cache-Control"))
		}
	}
	first := edit()
	thumbIs(first, image.Pt(150, 200), true)
	// Turned it has another name; asked by the last one, it is not kept.
	var turned library.Shown
	if _, body := window.asks("POST", "/api/turn/"+hash+"?profile=ron"); json.Unmarshal(body, &turned) != nil || turned.Edit == "" || turned.Edit == first || edit() != turned.Edit {
		t.Fatalf("%s", body)
	}
	thumbIs(turned.Edit, image.Pt(200, 150), true)
	thumbIs(first, image.Pt(200, 150), false)
	thumbIs("../x", image.Pt(200, 150), false)
	if got := ron.is("thumb", "/v1/thumb/"+hash, http.StatusOK); !bytes.Equal(got, before) {
		t.Error("a phone's small copy is the edit's")
	}
	if now, _ := ron.list(); now != tag {
		t.Error("the phone's list moved")
	}
}

// A copy made in the window is listed to the phone; its heart is its own,
// Delete is its tombstone alone, Archive is its file's; it turns by its edit.
func TestTheWindowMakesACopy(t *testing.T) {
	lib, url := phonesLibrary(t)
	hash := shelve(t, lib, "ron/2026/11/IMG_1.JPG", jpegOf(300, 200), november)
	ron := pairWith(t, url, "ron")
	tag, _ := ron.list()
	page := httptest.NewServer(apiRoutes(nil, nil, nil, nil))
	defer page.Close()
	send := func(method, path, body string) []byte {
		t.Helper()
		r, err := http.NewRequest(method, page.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b bytes.Buffer
		b.ReadFrom(res.Body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", path, res.StatusCode, b.String())
		}
		return b.Bytes()
	}
	post := func(path, body string) []byte { t.Helper(); return send("POST", path, body) }
	tiles := func() []engine.GridPhoto {
		t.Helper()
		var list engine.PhotoList
		if err := json.Unmarshal(send("GET", "/api/photos", ""), &list); err != nil {
			t.Fatal(err)
		}
		return list.Photos
	}
	var made struct{ Copies []struct{ Copy string } }
	if err := json.Unmarshal(post("/api/copy", fmt.Sprintf(`{"photos":[{"hash":%q,"profile":"ron"}]}`, hash)), &made); err != nil || len(made.Copies) != 1 {
		t.Fatalf("%+v %v", made, err)
	}
	one := fmt.Sprintf(`{"hash":%q,"profile":"ron","copy":%q}`, hash, made.Copies[0].Copy)
	if now, _ := ron.list(); now == tag {
		t.Error("the phone's list did not move")
	}
	post("/api/mark", `{"state":"favorite","on":true,"photos":[`+one+`]}`)
	var turned library.Shown
	if err := json.Unmarshal(post("/api/turn/"+hash+"?profile=ron&copy="+made.Copies[0].Copy+"&right", ""), &turned); err != nil || turned.Edit == "" {
		t.Fatalf("%+v %v", turned, err)
	}
	all := tiles()
	if len(all) != 2 || all[0].Favorite || all[0].Edit != "" || !all[1].Favorite || all[1].Edit != turned.Edit {
		t.Fatalf("%+v", all)
	}
	post("/api/mark", `{"state":"archived","on":true,"photos":[`+one+`]}`)
	if all := tiles(); len(all) != 0 {
		t.Errorf("archived with its file, still %+v", all)
	}
	post("/api/mark", `{"state":"archived","on":false,"photos":[`+one+`]}`)
	post("/api/mark", `{"state":"trashed","on":true,"photos":[`+one+`]}`)
	if all := tiles(); len(all) != 1 || all[0].Copy != "" {
		t.Errorf("deleted, %+v", all)
	}
}

// An edit saved in the window is read back, shown by its name and heard by a
// phone; a preset on a selection says what each was, and Undo puts it back.
func TestTheWindowSavesAnEdit(t *testing.T) {
	lib, url := phonesLibrary(t)
	hash := shelve(t, lib, "ron/2026/11/IMG_1.JPG", jpegOf(300, 200), november)
	ron := pairWith(t, url, "ron")
	_, l := ron.list()
	page := httptest.NewServer(apiRoutes(nil, nil, nil, nil))
	defer page.Close()
	window := &testPhone{t: t, url: page.URL}
	send := func(path, body string, out any) {
		t.Helper()
		res, err := http.Post(page.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if err := json.NewDecoder(res.Body).Decode(out); err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", path, res.StatusCode, err)
		}
	}
	editIs := func(want string) {
		t.Helper()
		_, body := window.gets("/api/edit/" + hash + "?profile=ron")
		if got := string(body); got != `{"value":`+want+"}\n" && got != `{"value":`+want+"}" {
			t.Errorf("read back %s, want %s", got, want)
		}
	}
	photo := fmt.Sprintf(`{"hash":%q,"profile":"ron"}`, hash)
	value := `{"adjust":{"Exposure":12},"tools":2}`
	var saved struct{ Shown []library.Shown }
	send("/api/edits", `{"photos":[`+photo+`],"edits":[`+value+`]}`, &saved)
	if len(saved.Shown) != 1 || saved.Shown[0].Edit != library.EditDigest(value) {
		t.Fatalf("%+v", saved)
	}
	editIs(value)
	code, a := ron.call("POST", "/v1/marks", fmt.Sprintf(`{"shelf":%q,"after":0,"install":"B","states":["edit"],"marks":[]}`, l.Shelf))
	if code != http.StatusOK || len(a.Marks) != 1 || string(a.Marks[0].Value) != value {
		t.Fatalf("the phone heard %d %+v", code, a)
	}
	var preset struct {
		Before []json.RawMessage
		Shown  []library.Shown
	}
	send("/api/adjust", `{"photos":[`+photo+`],"adjust":{"Warmth":30}}`, &preset)
	if len(preset.Before) != 1 || string(preset.Before[0]) != value || preset.Shown[0].Edit == saved.Shown[0].Edit {
		t.Fatalf("%+v", preset)
	}
	editIs(`{"adjust":{"Warmth":30},"tools":2}`)
	send("/api/edits", `{"photos":[`+photo+`],"edits":[`+string(preset.Before[0])+`]}`, &saved)
	editIs(value)
}
