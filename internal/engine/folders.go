// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"github.com/ruvido/homewend/internal/library"
)

// A phone's folders (docs/marks.md, "Phone folders"): the phone says them and
// hides them; the window lists them and can show one in All photos again.

// PhoneFolders are a paired phone's folders, as the sidebar lists them.
type PhoneFolders struct {
	Phone   string                `json:"phone"`
	Name    string                `json:"name"`
	Folders []library.FolderCount `json:"folders"`
}

// phoneSet is who the phones are, as a catalog's hidden rule needs it;
// none when phones.json cannot be read, and then nothing is hidden.
func phoneSet() library.PhoneSet {
	p, err := LoadPhones()
	if err != nil {
		return library.PhoneSet{}
	}
	return phoneSetOf(p)
}

// phoneSetOf is phoneSet of phones.json as read.
func phoneSetOf(p Phones) library.PhoneSet {
	var s library.PhoneSet
	for _, ph := range p.Phones {
		s.IDs = append(s.IDs, ph.ID)
		s.Names = append(s.Names, ph.Name)
	}
	for _, u := range p.Unpaired {
		s.Names = append(s.Names, u.Name)
	}
	return s
}

// foldersByPhone groups the folders by phone, in phones.json's order, each
// under the phone's name.
func foldersByPhone(folders []library.FolderCount) []PhoneFolders {
	out := []PhoneFolders{}
	p, err := LoadPhones()
	if err != nil || len(folders) == 0 {
		return out
	}
	for _, ph := range p.Phones {
		one := PhoneFolders{Phone: ph.ID, Name: ph.Name}
		for _, f := range folders {
			if f.Phone == ph.ID {
				one.Folders = append(one.Folders, f)
			}
		}
		if len(one.Folders) > 0 {
			out = append(out, one)
		}
	}
	return out
}

// ShowFolder shows the photos of phone's folder id in All photos again, or
// hides them, as the phone's own record would, and wakes the phones waiting:
// the phone takes it from its list.
func ShowFolder(phone, id string, shown bool) error {
	err := withCatalog(func(c *library.Catalog) error { return c.ShowFolder(phone, id, shown) })
	lookNow()
	return err
}
