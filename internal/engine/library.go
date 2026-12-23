// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"fmt"
	"path/filepath"
	"sort"
	"sync"

	"github.com/ruvido/homewend/internal/library"
)

// Overview is what the window's sidebar shows: the accounts, and the years
// and albums of the library folder chosen once (DefaultLibrary), of the
// profiles shown.
type Overview struct {
	Accounts []AccountInfo `json:"accounts"`
	Total    int           `json:"total"`
	Years    []YearCount   `json:"years"`
	Albums   []AlbumCount  `json:"albums"`
	// Folders are the paired phones' folders, by phone.
	Folders []PhoneFolders `json:"folders"`
	// Archived, Trashed, Favorites and Videos count the photos of the
	// profiles shown in the Archive, in the Trash, with a heart, and videos.
	Archived  int `json:"archived"`
	Trashed   int `json:"trashed"`
	Favorites int `json:"favorites"`
	Videos    int `json:"videos"`
	// Profiles are those there are, for an import to choose among; Profile,
	// the one it goes to when none is named, "" when it is to be asked.
	Profiles []string `json:"profiles"`
	Profile  string   `json:"profile"`
	// Missing counts by year ("" for no date) the photos whose file is
	// gone from the library, deleted or moved by hand.
	Missing map[string]int `json:"missing"`
	// Gone is the library folder when it is away (libraryAway): its disk
	// unplugged, its share not mounted. Its catalog is in it, so nothing is
	// counted.
	Gone string `json:"gone,omitempty"`
}

// YearCount is a year, newest first, or "" for photos with no date.
type YearCount struct {
	Year  string `json:"year"`
	Count int    `json:"count"`
}

// AlbumCount is an album of the libraries shown: of an account, when an
// import made it of one, and of the folder it made, which a phone's has not.
type AlbumCount struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	Name    string `json:"name"`
	Folder  string `json:"folder"`
	Count   int    `json:"count"`
}

// catalogPath is where an account's library keeps its catalog.
func catalogPath(dir string) string {
	return filepath.Join(dir, library.WorkDir, "catalog.db")
}

// LibraryChanges moves each time the chosen library's catalog changes,
// whoever changed it (library.Changes), or a file of it is found gone or back.
func LibraryChanges() (string, error) {
	root, err := DefaultLibrary()
	if err != nil || root == "" {
		return "", err
	}
	missing.Lock()
	defer missing.Unlock()
	return fmt.Sprint(changesShown(library.Changes(catalogPath(root))), missing.moves), nil
}

// unseen is the last write to a catalog that changed no list: what the
// catalog's files said after it, and before.
var unseen struct {
	sync.Mutex
	after, before string
}

// changesShown is library.Changes, the same before and after such a write.
func changesShown(changes string) string {
	unseen.Lock()
	defer unseen.Unlock()
	if changes == unseen.after {
		return unseen.before
	}
	return changes
}

func sameChanges(before, after library.Written) {
	shown := changesShown(before.Changes)
	unseen.Lock()
	defer unseen.Unlock()
	unseen.after, unseen.before = after.Changes, shown
}

// LibraryOverview reads the catalog for the profiles shown. An account with no
// library yet counts nothing; that is not an error.
func LibraryOverview(s Settings) (Overview, error) {
	root, err := DefaultLibrary()
	if err != nil {
		return Overview{}, err
	}
	if err := settle(root); err != nil {
		return Overview{}, err
	}
	if err := dateByName(root); err != nil {
		return Overview{}, err
	}
	accounts, err := Accounts()
	if err != nil {
		return Overview{}, err
	}
	findLinks(root, accounts, s)
	tidyTrashOnce(root)
	o, err := overview(root, accounts, s.Hidden, s.Filled)
	if err != nil {
		return o, err
	}
	if o.Gone == "" {
		err = seenFilled(root, s)
	}
	if err != nil {
		return o, err
	}
	_, o.Profile = ProfileNames(accounts, s)
	names, err := knownProfiles(accounts, s)
	o.Profiles = append(o.Profiles, names...)
	return o, err
}

func overview(root string, accounts []AccountInfo, hidden []string, filled string) (Overview, error) {
	o := Overview{Profiles: []string{}, Years: []YearCount{}, Albums: []AlbumCount{}, Folders: []PhoneFolders{}, Accounts: []AccountInfo{}, Missing: map[string]int{}}
	idOf := map[string]string{}
	for _, a := range accounts {
		// A profile that is signed out is nobody yet.
		if a.Email == "" {
			continue
		}
		idOf[a.ID] = a.ID
		o.Accounts = append(o.Accounts, a)
	}
	// No library chosen yet, or nothing in it yet: the accounts are there,
	// their photos are not.
	if root == "" {
		return o, nil
	}
	if libraryAway(root, filled) {
		o.Gone = root
		return o, nil
	}
	c, err := openAt(root, library.OpenCatalog)
	if err != nil || c == nil {
		return o, err
	}
	defer c.Close()
	years, err := c.CountsByYear(hidden)
	if err != nil {
		return o, err
	}
	yearOnly, err := c.CountYearOnly(hidden)
	if err != nil {
		return o, err
	}
	albums, err := c.AlbumsByOwner(hidden)
	if err != nil {
		return o, err
	}
	folders, err := c.FoldersShown(hidden)
	if err != nil {
		return o, err
	}
	o.Folders = foldersByPhone(folders)
	if o.Archived, o.Trashed, o.Favorites, o.Videos, err = c.CountsByState(hidden); err != nil {
		return o, err
	}
	// All photos are its tiles: a photo of two years in each year, once in all.
	again, err := c.CountedAgain(hidden)
	if err != nil {
		return o, err
	}
	// A photo two libraries have is one tile: missing once. A Live Photo's
	// video is no tile.
	live, err := c.LiveVideos()
	if err != nil {
		return o, err
	}
	counted := map[library.Gone]bool{}
	for _, g := range shownOf(missingIn(root), hidden) {
		if live[g.Key] {
			continue
		}
		if g.Profile = ""; !counted[g] {
			counted[g] = true
			o.Missing[g.Year]++
			if g.YearOnly {
				o.Missing[""]++
			}
		}
	}
	for _, n := range years {
		o.Total += n
	}
	o.Total -= again
	// A photo of a year alone is in its year and among those with no date.
	if yearOnly > 0 {
		years[""] += yearOnly
	}
	for y, n := range years {
		o.Years = append(o.Years, YearCount{Year: y, Count: n})
	}
	for _, al := range albums {
		id := idOf[al.Account]
		if al.Account != "" && id == "" {
			continue
		}
		o.Albums = append(o.Albums, AlbumCount{al.ID, id, al.Name, al.Folder, al.Count})
	}
	// Newest first; the photos with no date last.
	sort.Slice(o.Years, func(i, j int) bool {
		a, b := o.Years[i].Year, o.Years[j].Year
		if a == "" || b == "" {
			return b == ""
		}
		return a > b
	})
	return o, nil
}
