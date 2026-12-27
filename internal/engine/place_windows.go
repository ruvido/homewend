// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"os"

	"golang.org/x/sys/windows"
)

// systemPictures is the person's Pictures folder, wherever they moved it.
func systemPictures() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Pictures, windows.KF_FLAG_DONT_VERIFY)
}

// writable is whether files can be made in dir: Windows has no plain answer
// but making one, taken away at once.
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".homewend-*")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}
