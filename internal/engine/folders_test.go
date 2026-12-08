// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/ruvido/homewend/internal/library"
)

// A folder hidden on a phone takes its photos out of All photos and its
// years, keeps them in the grid's list for search, lists them under the
// folder, and tells the phone its own folders alone; shown again from the
// window, they come back; unpaired, the phone's folders are gone.
func TestAFolderHiddenOnThePhone(t *testing.T) {
	root, ron, ann, hash, _ := twoPhones(t)
	send(t, ron, "IMG_2.JPG", "another of ron's")
	if _, err := UpdatePhones(func(p *Phones) error { p.Phones = []Phone{ron, ann}; return nil }); err != nil {
		t.Fatal(err)
	}
	hidden, ago := true, int64(0)
	name := "WhatsApp Images"
	if _, err := Marks(ron, library.MarkQuestion{Shelf: shelfOf(t, ron).ID, Install: "A", Folders: []library.FolderRecord{{N: 1, Folder: "-7", Name: &name, Hidden: &hidden, Ago: &ago}},
		Marks: []library.MarkAction{{N: 2, Hash: hash, State: "folder:-7", Value: []byte("true"), Ago: &ago}}}); err != nil {
		t.Fatal(err)
	}
	total := func() int {
		t.Helper()
		o, err := overview(root, nil, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		return o.Total
	}
	if n := total(); n != 1 {
		t.Fatalf("All photos counts %d", n)
	}
	o, _ := overview(root, nil, nil, "")
	if len(o.Folders) != 1 || o.Folders[0].Name != "Pixel" || o.Folders[0].Folders[0].Count != 1 || !o.Folders[0].Folders[0].Hidden {
		t.Fatalf("folders %+v", o.Folders)
	}
	all, err := Photos(Settings{}, "", "", false, "", 0)
	if err != nil || len(all.Photos) != 2 {
		t.Fatalf("%+v %v", all, err)
	}
	for _, p := range all.Photos {
		if p.Hidden != (p.Hash == hash) {
			t.Errorf("%s hidden %v", p.Hash, p.Hidden)
		}
	}
	if in, err := Photos(Settings{}, "", "folder:"+ron.ID+"/-7", false, "", 0); err != nil || len(in.Photos) != 1 || in.Photos[0].Hash != hash || in.Photos[0].Hidden {
		t.Fatalf("the folder %+v %v", in, err)
	}
	listed := func(phone Phone) (string, string) {
		t.Helper()
		tag, answer, err := PhoneList(context.Background(), phone)
		if err != nil {
			t.Fatal(err)
		}
		return tag, string(bytes.Join(answer, nil))
	}
	before, rons := listed(ron)
	if _, anns := listed(ann); !strings.HasSuffix(rons, `"folders":[{"folder":"-7","hidden":true}]}`) || !strings.HasSuffix(anns, `"folders":[]}`) {
		t.Fatalf("ron's %s\nann's %s", rons, anns)
	}
	if err := ShowFolder(ron.ID, "-7", true); err != nil {
		t.Fatal(err)
	}
	if n := total(); n != 2 {
		t.Fatalf("shown again, All photos counts %d", n)
	}
	if after, _ := listed(ron); after == before {
		t.Error("the list's tag did not move")
	}
	if err := Unpair(ron.ID, "computer"); err != nil {
		t.Fatal(err)
	}
	if o, _ := overview(root, nil, nil, ""); len(o.Folders) != 0 {
		t.Fatalf("unpaired, folders %+v", o.Folders)
	}
}
