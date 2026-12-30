// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/remote"
)

// Computer is the kind of a paired Phone that is another computer: it sends
// photos as a phone does, and takes no seat of the license.
const Computer = "computer"

// NewKey makes the key another computer sends its photos with, as name, for
// profile: good until it is removed, as a phone is. Only its hash is kept.
func NewKey(name, profile string) (remote.Key, error) {
	if err := CheckProfile(profile); err != nil {
		return remote.Key{}, err
	}
	_, pin, err := PhoneCert()
	if err != nil {
		return remote.Key{}, err
	}
	token, owner := rand.Text(), ownerFor(profile)
	_, err = UpdatePhones(func(p *Phones) error {
		p.Phones = append(p.Phones, Phone{ID: rand.Text()[:8], Name: p.freeName(profile, name, ""), Profile: profile, Kind: Computer,
			Token: hashText(token), Paired: time.Now(), OwnerID: owner})
		return nil
	})
	return remote.Key{Token: token, Pin: pin}, err
}

// lockPhones waits for its turn to change phones.json, at path.
func lockPhones(path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if err = tryLock(file); err == nil {
			return func() { unlockFile(file); file.Close() }, nil
		}
		if time.Now().After(end) {
			file.Close()
			return nil, err
		}
	}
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
