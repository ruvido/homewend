// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import "github.com/ruvido/homewend/internal/library"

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
