// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/ruvido/homewend/internal/library"
)

// Computer is the kind of a paired Phone that is another computer: it sends
// photos as a phone does, and takes no seat of the license.
const Computer = "computer"

// computerCode is a pairing code made by the command line, a program beside
// the window that answers it: kept in a file, its hash alone, and only for
// computers.
type computerCode struct {
	Code    string `json:"code"` // SHA-256, hex
	Profile string `json:"profile"`
}

func computerCodePath() (string, error) {
	dir, err := configDir()
	return filepath.Join(dir, "computer-code.json"), err
}

// StartComputerPairing makes the code another computer sends to pair, for
// profile: good once, and until another is made. It has no time of its own,
// as it is on no screen for others to read, unlike a phone's QR.
func StartComputerPairing(profile string) (string, error) {
	if err := CheckProfile(profile); err != nil {
		return "", err
	}
	path, err := computerCodePath()
	if err != nil {
		return "", err
	}
	code := rand.Text()
	return code, writeJSONAs(path, computerCode{Code: hashText(code), Profile: profile}, 0o600)
}

// takeComputerCode is the profile that code was made for, once, and an id
// for the computer that sent it.
func takeComputerCode(code string) (profile, id string, ok bool) {
	pairing.Lock()
	defer pairing.Unlock()
	path, err := computerCodePath()
	if err != nil {
		return "", "", false
	}
	c, err := readJSON[computerCode](path)
	if err != nil || c.Code == "" || subtle.ConstantTimeCompare([]byte(hashText(code)), []byte(c.Code)) != 1 {
		return "", "", false
	}
	// Not taken away, it could be used twice.
	if os.Remove(path) != nil {
		return "", "", false
	}
	return c.Profile, rand.Text()[:8], true
}

// Tell gives photos of phone's profile that the library has what is known of
// them elsewhere (library.Tell).
func Tell(ctx context.Context, phone Phone, told []library.Told) error {
	for _, t := range told {
		if err := t.Card.Check(); err != nil {
			return err
		}
	}
	return forComputer(ctx, func(ctx context.Context, root string, catalog *library.Catalog) error {
		return library.Tell(ctx, told, root, catalog, receivedAs(phone))
	})
}

// TellFilms gives the videos the library has what an app says of them
// elsewhere, and are the names of those it has not (library.Films).
func TellFilms(ctx context.Context, phone Phone, films []library.CardFilm, dry bool) (missing []string, err error) {
	err = forComputer(ctx, func(ctx context.Context, root string, catalog *library.Catalog) error {
		missing, err = library.Films(ctx, films, root, catalog, receivedAs(phone), dry)
		return err
	})
	return missing, err
}

// Looked are the previews, by hash, sent before (library.Looked).
func Looked(phone Phone, previews []library.Preview) ([]string, error) {
	root, catalog, err := lookAtLibrary()
	if err != nil || catalog == nil {
		return []string{}, err
	}
	defer catalog.Close()
	return library.Looked(catalog, root, phone.Profile, previews)
}

// forComputer does what a computer asks of the library, while nothing else
// writes there; begun, it ends though the computer goes away.
func forComputer(ctx context.Context, do func(ctx context.Context, root string, catalog *library.Catalog) error) error {
	root, err := LibraryHere()
	if err != nil {
		return err
	}
	unlock, err := waitLibrary(ctx, root, nil)
	if err != nil {
		return err
	}
	defer unlock()
	rw, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		return err
	}
	defer rw.Close()
	now, err := LoadPhones()
	if err != nil {
		return err
	}
	rw.Phones = phoneSetOf(now)
	return do(context.WithoutCancel(ctx), root, rw)
}

// receivedAs is how what phone sends is filed.
func receivedAs(phone Phone) library.Options {
	return library.Options{Profile: phone.Profile, SeparateMessaging: true, Account: library.PhoneSource + phone.Name}
}

// Beside is a file an app kept beside its photos, on its way to a library:
// where it goes there (library.KeptAt) and its size.
type Beside struct {
	As   string `json:"as"`
	Size int64  `json:"size"`
}

// BesideLacking are those of files the library has not, by where they go.
func BesideLacking(files []Beside) ([]string, error) {
	root, err := LibraryHere()
	if err != nil {
		return nil, err
	}
	lacking := []string{}
	for _, f := range files {
		at, err := library.KeptAt(root, f.As)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(at); err != nil || info.Size() != f.Size {
			lacking = append(lacking, f.As)
		}
	}
	return lacking, nil
}

// ReceiveBeside keeps one such file, whole or not at all.
func ReceiveBeside(f Beside, body io.Reader) error {
	root, err := LibraryHere()
	if err != nil {
		return err
	}
	at, err := library.KeptAt(root, f.As)
	if err != nil {
		return err
	}
	if err := fits(root, f.Size); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(at), ".arriving-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	n, err := io.Copy(file, body)
	if err = errors.Join(err, file.Sync(), file.Chmod(0o644), file.Close()); err != nil {
		return err
	}
	if n != f.Size {
		return io.ErrUnexpectedEOF
	}
	return os.Rename(file.Name(), at)
}
