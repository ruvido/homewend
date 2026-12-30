// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/ruvido/homewend/internal/library"
)

// Computer is the kind of a paired Phone that is another computer: it sends
// photos as a phone does, and takes no seat of the license.
const Computer = "computer"

// computerCode is a pairing code made by the command line, a program beside
// the window that answers it: kept in a file, its hash alone, and only for
// computers.
type computerCode struct {
	Code    string    `json:"code"` // SHA-256, hex
	Profile string    `json:"profile"`
	Until   time.Time `json:"until"`
}

func computerCodePath() (string, error) {
	dir, err := configDir()
	return filepath.Join(dir, "computer-code.json"), err
}

// StartComputerPairing makes the code another computer sends to pair, for
// profile. The one before is forgotten.
func StartComputerPairing(profile string) (string, error) {
	if err := CheckProfile(profile); err != nil {
		return "", err
	}
	path, err := computerCodePath()
	if err != nil {
		return "", err
	}
	code := rand.Text()
	return code, writeJSONAs(path, computerCode{Code: hashText(code), Profile: profile, Until: time.Now().Add(codeLife)}, 0o600)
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
	if err != nil || c.Code == "" || !time.Now().Before(c.Until) || subtle.ConstantTimeCompare([]byte(hashText(code)), []byte(c.Code)) != 1 {
		return "", "", false
	}
	// Not taken away, it could be used twice.
	if os.Remove(path) != nil {
		return "", "", false
	}
	return c.Profile, rand.Text()[:8], true
}

// Day is what the computer a photo comes from knows of its date, when its
// camera wrote none: when its file was saved, or the day or the year its
// folder is named for. The zero one leaves it to its name.
type Day struct {
	Saved  time.Time
	Folder string
}

var errBadDay = errors.New("saved is a time as RFC 3339 has it, and folder a day or a year")

var folderNamed = regexp.MustCompile(`^\d{4}(-\d{2}-\d{2})?$`)

// ReadDay reads a Day as it is sent.
func ReadDay(saved, folder string) (d Day, err error) {
	if saved != "" {
		if d.Saved, err = time.Parse(time.RFC3339, saved); err != nil {
			return d, errBadDay
		}
	}
	if folder != "" && !folderNamed.MatchString(folder) {
		return d, errBadDay
	}
	d.Folder = folder
	return d, nil
}

// dating is the folder a photo of d is put in on its way in, and where the
// import is to take its date from.
func (d Day) dating() (folder, from string) {
	switch {
	case d.Folder != "":
		return d.Folder, library.DateFromFolder
	case !d.Saved.IsZero():
		return ".", library.DateFromSaved
	}
	return ".", library.DateFromName
}
