// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/engine"
	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/license/licensetest"
)

// A phone pairs with the code, then asks and sends as docs/phone.md says,
// each answer the status the contract names.
func TestAPhoneTalksAsTheContractSays(t *testing.T) {
	config(t)
	lib := t.TempDir()
	if err := engine.SetDefaultLibrary(lib); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stillTrash(t, lib) })
	h := phoneRoutes(&phoneListener{port: 1})
	call := func(method, target, token, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		json.NewDecoder(w.Body).Decode(&out)
		return w.Code, out
	}

	if code, _ := call("POST", "/v1/pair", "", `{"code":"nope","name":"Pixel"}`); code != http.StatusForbidden {
		t.Errorf("a wrong code: %d, want 403", code)
	}
	pairCode, err := engine.StartPairing("ron")
	if err != nil {
		t.Fatal(err)
	}
	code, paired := call("POST", "/v1/pair", "", `{"code":"`+pairCode+`","name":"Pixel"}`)
	token, _ := paired["token"].(string)
	if code != http.StatusOK || token == "" || paired["phone"] == "" || paired["owner"] != "ron" || paired["ownerId"] == "" {
		t.Fatalf("pairing: %d %v", code, paired)
	}
	if code, _ := call("POST", "/v1/have", "", `{"hashes":[]}`); code != http.StatusUnauthorized {
		t.Errorf("no token: %d, want 401", code)
	}

	if code, _ := call("POST", "/v1/backup", token, `{}`); code != http.StatusBadRequest {
		t.Errorf("a pause of nothing: %d, want 400", code)
	}
	for body, want := range map[string]int{`{"reading":3}`: 400, `{"reading":-1,"of":9}`: 400, `{"reading":10,"of":9}`: 400, `{"reading":3,"of":9}`: 200, `{"reading":0,"of":0}`: 200} {
		if code, _ := call("POST", "/v1/backup", token, body); code != want {
			t.Errorf("%s: %d, want %d", body, code, want)
		}
	}
	if code, _ := call("POST", "/v1/backup", token, `{"paused":true}`); code != http.StatusOK {
		t.Errorf("pause: %d, want 200", code)
	}
	if p, _ := engine.LoadPhones(); len(p.Phones) != 1 || !p.Phones[0].Paused {
		t.Errorf("%+v, want it paused", p.Phones)
	}
	call("POST", "/v1/backup", token, `{"paused":false}`)

	photo := "the phone's photo"
	sum := sha256.Sum256([]byte(photo))
	hash := hex.EncodeToString(sum[:])
	if code, _ := call("PUT", "/v1/photo/"+hash+"?name=IMG_1.JPG", token, "not it"); code != http.StatusUnprocessableEntity {
		t.Errorf("wrong bytes: %d, want 422", code)
	}
	if code, out := call("PUT", "/v1/photo/"+hash+"?name=IMG_1.JPG", token, photo); code != http.StatusCreated || out["path"] == "" {
		t.Errorf("sent: %d %v, want 201 and its path", code, out)
	}
	if code, out := call("PUT", "/v1/photo/"+hash+"?name=IMG_1.JPG", token, photo); code != http.StatusOK || out["path"] == "" {
		t.Errorf("sent again: %d %v, want 200 and its path", code, out)
	}
	// A file of a kind the library does not know is kept all the same.
	odd := "a phone's file of a kind not known"
	oddSum := sha256.Sum256([]byte(odd))
	if code, out := call("PUT", "/v1/photo/"+hex.EncodeToString(oddSum[:])+"?name=IMG_2.XYZ", token, odd); code != http.StatusCreated || out["path"] == "" {
		t.Errorf("an unknown kind: %d %v, want 201 and its path", code, out)
	}
	code, have := call("POST", "/v1/have", token, `{"hashes":["`+hash+`"]}`)
	if list, _ := have["have"].([]any); code != http.StatusOK || len(list) != 1 {
		t.Errorf("have: %d %v", code, have)
	}
	if code, out := call("POST", "/v1/archive", token, `{"hashes":["`+hash+`"]}`); code != http.StatusOK || len(out["archived"].([]any)) != 1 {
		t.Errorf("archive: %d %v", code, out)
	}
	if _, have := call("POST", "/v1/have", token, `{"hashes":["`+hash+`"]}`); len(have["archived"].([]any)) != 1 {
		t.Errorf("have after archive: %v", have)
	}
	if code, out := call("POST", "/v1/unarchive", token, `{"hashes":["`+hash+`"]}`); code != http.StatusOK || len(out["unarchived"].([]any)) != 1 {
		t.Errorf("unarchive: %d %v", code, out)
	}
	if code, out := call("POST", "/v1/trash", token, `{"hashes":["`+hash+`"]}`); code != http.StatusOK || len(out["trashed"].([]any)) != 1 {
		t.Errorf("trash: %d %v", code, out)
	}
	// Its file follows beside the answer, there and back.
	fileAt := func(trashed bool) {
		t.Helper()
		for range 400 {
			path, err := engine.PathOf(library.Key{Hash: hash, Profile: "ron"})
			if _, gone := os.Stat(path); err == nil && gone == nil && strings.Contains(path, library.TrashDir) == trashed {
				time.Sleep(100 * time.Millisecond) // the run ends
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Errorf("its file in the Trash: %v, want %v", !trashed, trashed)
	}
	fileAt(true)
	if _, have := call("POST", "/v1/have", token, `{"hashes":["`+hash+`"]}`); len(have["out"].([]any)) != 1 {
		t.Errorf("have after trash: %v, want it out", have)
	}
	if code, out := call("POST", "/v1/untrash", token, `{"hashes":["`+hash+`"]}`); code != http.StatusOK || len(out["untrashed"].([]any)) != 1 {
		t.Errorf("untrash: %d %v", code, out)
	}
	fileAt(false)
	if code, _ := call("PUT", "/v1/photo/"+strings.ToUpper(hash)+"?name=IMG_1.JPG", token, photo); code != http.StatusBadRequest {
		t.Errorf("an uppercase hash: %d, want 400", code)
	}
	if code, out := call("GET", "/v1/hello", token, ""); code != http.StatusOK || out["computer"] == "" || out["owner"] != "ron" || out["ownerId"] != paired["ownerId"] || out["phone"] != paired["phone"] || out["hosts"] == nil || out["photos"] != float64(2) || !hasDisk(out) {
		t.Errorf("hello: %d %v", code, out)
	}
	// The library's disk away: hello still answers, without the disk.
	if err := os.Rename(lib, lib+"-away"); err != nil {
		t.Fatal(err)
	}
	if code, out := call("GET", "/v1/hello", token, ""); code != http.StatusOK || out["disk"] != nil {
		t.Errorf("hello, the disk away: %d %v, want 200 without the disk", code, out)
	}
	if err := os.Rename(lib+"-away", lib); err != nil {
		t.Fatal(err)
	}
	if code, _ := call("POST", "/v1/unpair", token, ""); code != http.StatusOK {
		t.Errorf("unpair: %d, want 200", code)
	}
	if code, _ := call("GET", "/v1/hello", token, ""); code != http.StatusUnauthorized {
		t.Errorf("hello after unpairing: %d, want 401", code)
	}
}

// hasDisk is whether a hello answered the library's disk, with a size and
// the bytes of the one photo sent.
func hasDisk(out map[string]any) bool {
	disk, _ := out["disk"].(map[string]any)
	total, _ := disk["total"].(float64)
	photos, _ := disk["photos"].(float64)
	return total > 0 && photos > 0
}

// The library's id and the phone's permit are handed over at pairing, at
// hello and with have; a trial used pairs with the reason instead.
func TestThePermitIsHandedOver(t *testing.T) {
	config(t)
	if err := engine.SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	licensetest.New(t)
	t.Cleanup(engine.Settle) // before the server goes
	h := phoneRoutes(&phoneListener{port: 1})
	call := func(method, target, token, body string) map[string]any {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		json.NewDecoder(w.Body).Decode(&out)
		return out
	}
	pair := func(install string) map[string]any {
		code, err := engine.StartPairing("ron")
		if err != nil {
			t.Fatal(err)
		}
		return call("POST", "/v1/pair", "", `{"code":"`+code+`","name":"Pixel","install":"`+install+`"}`)
	}

	paired := pair("install-1")
	token, _ := paired["token"].(string)
	if paired["library"] == nil || paired["permit"] == nil || paired["permit_error"] != nil {
		t.Fatalf("pairing: %v", paired)
	}
	hello := call("GET", "/v1/hello", token, "")
	if hello["library"] != paired["library"] || hello["permit"] != paired["permit"] || !slices.Contains(hello["features"].([]any), any("permit")) {
		t.Errorf("hello: %v", hello)
	}
	if have := call("POST", "/v1/have", token, `{"hashes":[]}`); have["library"] != paired["library"] || have["permit"] != paired["permit"] {
		t.Errorf("have: %v", have)
	}
	// The permit names its person: pair and hello always say who it is, so
	// the phone can check it.
	var payload struct{ Owner, Install string }
	parts := strings.Split(paired["permit"].(string), ".")
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	json.Unmarshal(raw, &payload)
	if payload.Owner == "" || paired["ownerId"] != payload.Owner || hello["ownerId"] != payload.Owner || payload.Install != "install-1" {
		t.Errorf("permit for %+v; pair says %v, hello %v", payload, paired["ownerId"], hello["ownerId"])
	}
	if again := pair("install-2"); again["token"] == nil || again["permit"] != nil || again["permit_error"] != "trial_used" {
		t.Errorf("a trial used: %v", again)
	}
}

// A phone that offers HTTP/2 is answered over HTTP/1.1: its calls at once go
// on connections of their own, which a far, lossy line needs.
func TestAPhoneIsAnsweredOverHTTP1(t *testing.T) {
	config(t)
	l, err := listenPhones()
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- l.srv.Serve(l.ln) }()
	defer func() { l.srv.Close(); <-served; l.shutdown(context.Background()) }()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h2", "http/1.1"}}, ForceAttemptHTTP2: true}}
	res, err := client.Get(fmt.Sprintf("https://127.0.0.1:%d/v1/hello", l.port))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.ProtoMajor != 1 {
		t.Errorf("answered over %s", res.Proto)
	}
}
