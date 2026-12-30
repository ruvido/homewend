// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ruvido/homewend/internal/remote"
)

// signatureName is the file left in a folder whose photos were sent, so that
// whoever comes back to it is told. Hidden: no look counts it.
const signatureName = ".homewend.json"

// FolderSent is one time a folder's photos were sent to a library, whole.
type FolderSent struct {
	Library string    `json:"library"` // as it is called here
	ID      string    `json:"id"`      // of the library and the profile
	When    time.Time `json:"when"`
	Photos  int       `json:"photos"` // in the folder then, sent or there already
	Videos  int       `json:"videos"`
	Left    int       `json:"left_out,omitempty"` // files that stayed out
}

// signature is that file: the last time for each library.
type signature struct {
	Said string       `json:"about"`
	Sent []FolderSent `json:"sent"`
}

func signedAs(lib remote.Library) string { return hashText(lib.Key + "/" + lib.Profile)[:16] }

// signatures are where a folder's may be: in it, or, where nothing may be
// written, among this computer's settings. An app's library is not written
// into: it is the app's.
func signatures(dir string) ([]string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	settings, err := configDir()
	if err != nil {
		return nil, err
	}
	apart := filepath.Join(settings, "sent", hashText(dir)[:16]+".json")
	switch strings.ToLower(filepath.Ext(dir)) {
	case ".photoslibrary", ".photolibrary", ".aplibrary":
		return []string{apart}, nil
	}
	return []string{filepath.Join(dir, signatureName), apart}, nil
}

// SentBefore is the last time all of dir went to lib, false when it never did.
func SentBefore(dir string, lib remote.Library) (last FolderSent, ok bool) {
	paths, err := signatures(dir)
	if err != nil {
		return last, false
	}
	for _, path := range paths {
		// One that does not read says nothing: the photos are compared anyway.
		s, _ := readJSON[signature](path)
		for _, f := range s.Sent {
			if f.ID == signedAs(lib) && f.When.After(last.When) {
				last, ok = f, true
			}
		}
	}
	return last, ok
}

// SignFolder notes in dir that all of it went to lib.
func SignFolder(dir string, lib remote.Library, photos, videos, left int) error {
	paths, err := signatures(dir)
	if err != nil {
		return err
	}
	now := FolderSent{Library: lib.Name, ID: signedAs(lib), When: time.Now().Truncate(time.Second), Photos: photos, Videos: videos, Left: left}
	for _, path := range paths {
		s, _ := readJSON[signature](path)
		s.Said = "Left by homewend: the photos of this folder were sent to these libraries. It can be deleted."
		s.Sent = append(slices.DeleteFunc(s.Sent, func(f FolderSent) bool { return f.ID == now.ID }), now)
		if err = writeJSON(path, s); err == nil {
			return nil
		}
	}
	return err
}
