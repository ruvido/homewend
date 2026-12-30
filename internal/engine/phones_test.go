// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/library"
)

// A code pairs one phone, once, into the profile chosen before it.
func TestACodePairsOnePhoneOnce(t *testing.T) {
	config(t)
	code, err := StartPairing("ron")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Pair("wrong", "Pixel", "", ""); !errors.Is(err, ErrBadCode) {
		t.Fatalf("a wrong code: %v, want ErrBadCode", err)
	}
	phone, token, err := Pair(code, "Pixel", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if phone.Profile != "ron" {
		t.Errorf("profile %q, want ron", phone.Profile)
	}
	if _, _, err := Pair(code, "Another", "", ""); !errors.Is(err, ErrBadCode) {
		t.Errorf("the code again: %v, want ErrBadCode", err)
	}
	if got, err := PhoneOf(token); err != nil || got.ID != phone.ID {
		t.Errorf("its token: %v %v", got.ID, err)
	}
	if strings.Contains(mustRead(t, "phones.json"), token) {
		t.Error("phones.json holds the token itself")
	}
	if err := Unpair(phone.ID, "computer"); err != nil {
		t.Fatal(err)
	}
	if p, _ := LoadPhones(); len(p.Unpaired) != 1 || p.Unpaired[0].Name != "Pixel" || p.Unpaired[0].By != "computer" {
		t.Errorf("history %+v, want the Pixel unpaired by the computer", p.Unpaired)
	}
	if _, err := PhoneOf(token); !errors.Is(err, ErrNoPhone) {
		t.Errorf("after unpairing: %v, want ErrNoPhone", err)
	}
}

// Two phones of one person never share a name: the second gets a number.
// Another person's phone keeps its own.
func TestTwoPhonesOfOnePersonHaveTwoNames(t *testing.T) {
	config(t)
	for _, c := range []struct{ profile, name, want string }{
		{"ron", "iPhone", "iPhone"},
		{"ron", " IPHONE", "IPHONE (2)"},
		{"ron", "iPhone", "iPhone (3)"},
		{"ann", "iPhone", "iPhone"},
	} {
		code, err := StartPairing(c.profile)
		if err != nil {
			t.Fatal(err)
		}
		phone, _, err := Pair(code, c.name, "", "")
		if err != nil || phone.Name != c.want {
			t.Errorf("%s pairs %q: %q %v, want %q", c.profile, c.name, phone.Name, err, c.want)
		}
	}
	if p, _ := LoadPhones(); p.Phones[1].Name != "IPHONE (2)" {
		t.Errorf("kept as %q, want IPHONE (2)", p.Phones[1].Name)
	}
}

// A phone paired again after a reinstall keeps its install id, and so its
// name: its photos stay in one source. The permit it got cleared what it
// waited for, never the install id it paired with.
func TestAPhonePairedAgainKeepsItsName(t *testing.T) {
	config(t)
	for _, install := range []string{"pixel-1", "pixel-1", "pixel-2"} {
		code, err := StartPairing("ron")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := Pair(code, "Pixel 8", install, ""); err != nil {
			t.Fatal(err)
		}
	}
	UpdatePhones(func(p *Phones) error {
		p.Phones[0].Install = ""
		return nil
	})
	code, err := StartPairing("ron")
	if err != nil {
		t.Fatal(err)
	}
	if again, _, err := Pair(code, "Pixel 8", "pixel-1", ""); err != nil || again.Name != "Pixel 8" {
		t.Errorf("paired again with a permit: %q %v, want Pixel 8", again.Name, err)
	}
	p, _ := LoadPhones()
	var names []string
	for _, ph := range p.Phones {
		names = append(names, ph.Name)
	}
	if want := []string{"Pixel 8", "Pixel 8", "Pixel 8 (2)", "Pixel 8"}; !slices.Equal(names, want) {
		t.Errorf("names %q, want %q", names, want)
	}
}

// A code shown longer than its life pairs nothing.
func TestAnOldCodePairsNothing(t *testing.T) {
	config(t)
	code, err := StartPairing("ron")
	if err != nil {
		t.Fatal(err)
	}
	pairing.until = time.Now().Add(-time.Second)
	if _, _, err := Pair(code, "Pixel", "", ""); !errors.Is(err, ErrBadCode) {
		t.Errorf("%v, want ErrBadCode", err)
	}
}

// A photo from a phone is checked against its hash, filed in the phone's
// profile, not sent twice, and once deleted here not brought back.
func TestAPhotoFromAPhone(t *testing.T) {
	config(t)
	root := t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	phone := Phone{ID: "p1", Name: "Pixel", Profile: "ron"}
	photo := []byte("a photo from the phone")
	sum := sha256.Sum256(photo)
	hash := hex.EncodeToString(sum[:])
	ctx := context.Background()

	if _, err := ReceivePhoto(ctx, phone, hash, "IMG_1.JPG", int64(len(photo)), Day{}, strings.NewReader("other bytes")); !errors.Is(err, ErrNotThisHash) {
		t.Fatalf("wrong bytes: %v, want ErrNotThisHash", err)
	}
	got, err := ReceivePhoto(ctx, phone, hash, "../../IMG_1.JPG", int64(len(photo)), Day{}, bytes.NewReader(photo))
	if err != nil {
		t.Fatal(err)
	}
	if !got.New || !strings.HasPrefix(got.Path, "ron/") {
		t.Fatalf("got %+v, want new in ron's folder", got)
	}
	if held, err := Have(phone, []string{hash, strings.Repeat("0", 64)}); err != nil || len(held.Have) != 1 || len(held.Out) != 0 {
		t.Errorf("%+v %v, want it had", held, err)
	}
	again, err := ReceivePhoto(ctx, phone, hash, "IMG_1.JPG", int64(len(photo)), Day{}, bytes.NewReader(photo))
	if err != nil || again.New || again.Path != got.Path {
		t.Errorf("sent twice: %+v %v, want the same path, not new", again, err)
	}
	if left, _ := os.ReadDir(filepath.Join(root, ".homewend", "phone")); len(left) > 0 {
		t.Errorf("uploads left: %v", left)
	}
	// Deleted on the computer.
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(got.Path))); err != nil {
		t.Fatal(err)
	}
	if held, _ := Have(phone, []string{hash}); len(held.Out) != 1 {
		t.Errorf("out %v, want it said deleted", held.Out)
	}
	if back, err := ReceivePhoto(ctx, phone, hash, "IMG_1.JPG", int64(len(photo)), Day{}, bytes.NewReader(photo)); err != nil || !back.Out {
		t.Errorf("deleted, sent again: %+v %v, want out", back, err)
	}
}

// Two photos from one phone at once each come in: one request's upload is
// not removed by the other's end.
func TestTwoPhotosFromOnePhoneAtOnce(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	phone := Phone{ID: "p1", Name: "Pixel", Profile: "ron"}
	// The catalog made first: two requests on a library with none yet is
	// not this test's case.
	first := []byte("the first photo")
	sum := sha256.Sum256(first)
	if _, err := ReceivePhoto(context.Background(), phone, hex.EncodeToString(sum[:]), "IMG.JPG", int64(len(first)), Day{}, bytes.NewReader(first)); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	for i := range 2 {
		go func() {
			photo := []byte(strings.Repeat("photo ", 100000) + string(rune('a'+i)))
			sum := sha256.Sum256(photo)
			// One holds the library's turn: the other waits for it.
			_, err := ReceivePhoto(context.Background(), phone, hex.EncodeToString(sum[:]), "IMG.JPG", int64(len(photo)), Day{}, bytes.NewReader(photo))
			errs <- err
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

func mustRead(t *testing.T, name string) string {
	t.Helper()
	dir, err := configDir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A photo archived on the computer leaves the grid for the Archive, one in
// the Trash leaves both for the Trash, a favorite archived stays one, and the
// overview counts them.
func TestArchiveAndTrashOnTheComputer(t *testing.T) {
	config(t)
	root := t.TempDir()
	if err := SetDefaultLibrary(root); err != nil {
		t.Fatal(err)
	}
	phone := Phone{ID: "p1", Name: "Pixel", Profile: "ron"}
	var hashes []string
	for _, b := range []string{"one", "two"} {
		sum := sha256.Sum256([]byte(b))
		h := hex.EncodeToString(sum[:])
		if _, err := ReceivePhoto(context.Background(), phone, h, b+".JPG", int64(len(b)), Day{}, strings.NewReader(b)); err != nil {
			t.Fatal(err)
		}
		hashes = append(hashes, h)
	}
	if done, err := MarkOf(phone, library.Archived, hashes[:1], true); err != nil || len(done) != 1 {
		t.Fatalf("archived %v %v", done, err)
	}
	if done, err := MarkOf(phone, library.Trashed, hashes[1:], true); err != nil || len(done) != 1 {
		t.Fatalf("trashed %v %v", done, err)
	}
	for _, h := range hashes {
		if done, err := Mark(library.Favorite, []library.Key{{Hash: h, Profile: "ron"}}, true); err != nil || len(done) != 1 {
			t.Fatalf("favorite %v %v", done, err)
		}
	}
	count := func(view string) int {
		list, err := Photos(Settings{}, "", "", false, view, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(list.Photos)
	}
	if grid, archive, trash := count(""), count(ViewArchive), count(ViewTrash); grid != 0 || archive != 1 || trash != 1 {
		t.Errorf("grid %d archive %d trash %d, want 0 1 1", grid, archive, trash)
	}
	if favorites := count(ViewFavorites); favorites != 1 {
		t.Errorf("favorites %d, want the archived one", favorites)
	}
	o, err := overview(root, nil, nil, "")
	if err != nil || o.Archived != 1 || o.Trashed != 1 || o.Favorites != 1 || o.Total != 0 {
		t.Errorf("overview %+v %v", o, err)
	}
}

// A phone gone once every byte is here, its request cancelled: the photo
// is filed all the same.
func TestAPhotoFiledAfterThePhoneWentAway(t *testing.T) {
	config(t)
	if err := SetDefaultLibrary(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	photo := []byte("sent, then gone")
	sum := sha256.Sum256(photo)
	got, err := ReceivePhoto(ctx, Phone{ID: "p1", Name: "Pixel", Profile: "ron"}, hex.EncodeToString(sum[:]), "IMG.JPG", int64(len(photo)), Day{}, bytes.NewReader(photo))
	if err != nil || !got.New {
		t.Errorf("%+v %v, want it filed", got, err)
	}
}
