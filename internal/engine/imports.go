// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ruvido/homewend/internal/library"
)

// Imports are the library's imports, newest first. The takeouts downloaded
// before imports were kept are recorded the first time they are asked for,
// from what their download left in the library; a folder or a card imported
// before left nothing to tell, and is not there.
func Imports() ([]library.ImportRecord, error) {
	root, c, err := lookAtLibrary()
	if err != nil || c == nil {
		return []library.ImportRecord{}, err
	}
	list, err := c.Imports()
	c.Close()
	if err != nil {
		return nil, err
	}
	if past := pastTakeouts(root, list); len(past) > 0 {
		if list, err = recordPast(root, past); err != nil {
			return nil, err
		}
	}
	// A folder in the home is said from it, as a person names it.
	if home, err := os.UserHomeDir(); err == nil {
		for i, r := range list {
			if rest, ok := strings.CutPrefix(r.Source, home+string(filepath.Separator)); ok {
				list[i].Source = filepath.Join("~", rest)
			}
		}
	}
	return list, nil
}

// recordPast records past in root's catalog, and lists them all again.
func recordPast(root string, past []pastTakeout) ([]library.ImportRecord, error) {
	c, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		return nil, err
	}
	defer c.Close()
	for _, p := range past {
		if err := c.Record(p.ImportRecord, p.had); err != nil {
			return nil, err
		}
	}
	return c.Imports()
}

// pastTakeout is a takeout's download not recorded, and the names of the
// files it brought.
type pastTakeout struct {
	library.ImportRecord
	had map[string]bool
}

// pastTakeouts are the takeouts downloaded into root that list has not:
// each download keeps its state and its manifest in its job's folder.
func pastTakeouts(root string, list []library.ImportRecord) []pastTakeout {
	entries, err := os.ReadDir(filepath.Join(root, library.WorkDir))
	if err != nil {
		return nil
	}
	known := map[string]bool{}
	for _, r := range list {
		known[r.ID] = true
	}
	var past []pastTakeout
	for _, e := range entries {
		job := e.Name()
		if !e.IsDir() || known[job] {
			continue
		}
		work := filepath.Join(root, library.WorkDir, job)
		st, err := loadState(work)
		if err != nil || !st.brought() || st.Manifest == "" {
			continue
		}
		manifest := filepath.Join(work, st.Manifest)
		info, err := os.Stat(manifest)
		if err != nil {
			continue
		}
		m, err := library.ParseManifestZip(manifest)
		if err != nil {
			continue
		}
		// When its manifest came: the download's first step.
		rec := library.ImportRecord{ID: job, Kind: library.ImportTakeout, Profile: st.Profile, At: info.ModTime(), Ended: st.Checked != nil}
		past = append(past, pastTakeout{rec, m.Names()})
	}
	return past
}
