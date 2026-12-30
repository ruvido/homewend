// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package atomicfile writes a file whole or not at all.
package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
)

// Write puts data at path with perm, whole or not at all: it is written
// beside path under a name of its own, so two writers never share one, then
// renamed over it. sync puts it on the disk first, for a file read after a
// crash or costly to make again. The folder must exist.
func Write(path string, data []byte, perm os.FileMode, sync bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(perm)
	}
	if err == nil && sync {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// Stat is os.Stat for Same. On Windows os.Stat looks for which file it is only
// when that is first asked, at the path, where another may be by then.
func Stat(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err == nil {
		os.SameFile(info, info) // asks
	}
	return info, err
}

// Same is whether now is the file was, both from Stat, unchanged: the same file, its size
// and time as they were. Write puts a new file in place, so a write within
// one tick of the clock still says changed.
func Same(was, now os.FileInfo) bool {
	return os.SameFile(was, now) && was.Size() == now.Size() && was.ModTime().Equal(now.ModTime())
}
