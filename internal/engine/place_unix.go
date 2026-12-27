// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"
)

// xdgPictures is the line of user-dirs.dirs that says the Pictures folder,
// "$HOME/<folder>" or a whole path (xdg-user-dirs, user-dirs.dirs(5)).
var xdgPictures = regexp.MustCompile(`(?m)^\s*XDG_PICTURES_DIR="(.+)"`)

// systemPictures is the person's Pictures folder: on Linux by the name the
// desktop gave it, in their language.
func systemPictures() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "linux" {
		if config, err := os.UserConfigDir(); err == nil {
			said, _ := os.ReadFile(filepath.Join(config, "user-dirs.dirs"))
			if m := xdgPictures.FindSubmatch(said); m != nil {
				if dir := strings.Replace(string(m[1]), "$HOME", home, 1); filepath.IsAbs(dir) {
					return dir, nil
				}
			}
		}
	}
	return filepath.Join(home, "Pictures"), nil
}

// writable is whether files can be made in dir, asked without making one.
func writable(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir() && unix.Access(dir, unix.R_OK|unix.W_OK|unix.X_OK) == nil
}
