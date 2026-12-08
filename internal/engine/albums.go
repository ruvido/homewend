// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"slices"

	"github.com/ruvido/homewend/internal/library"
)

// ChangeAlbums applies what the window did to the albums of the libraries
// not hidden (library.ChangeAlbums), and wakes the phones waiting: their
// lists change. It says the albums' ids, those made too.
func ChangeAlbums(hidden []string, changes []library.AlbumChange) (ids []string, err error) {
	err = withCatalog(func(c *library.Catalog) error {
		ids, err = c.ChangeAlbums(changes, hidden)
		return err
	})
	lookNow()
	return ids, err
}

// AlbumOnPhone is whether a phone paired into a library not hidden has the
// album id: deleted here, it leaves that phone too. A hidden one keeps it.
func AlbumOnPhone(hidden []string, id string) (on bool, err error) {
	phones, err := LoadPhones()
	if err != nil || len(phones.Phones) == 0 {
		return false, err
	}
	err = withCatalog(func(c *library.Catalog) error {
		for _, p := range phones.Phones {
			if slices.Contains(hidden, p.Profile) {
				continue
			}
			if on, err = c.HasAlbum(p.Profile, id); on || err != nil {
				return err
			}
		}
		return nil
	})
	return on, err
}
