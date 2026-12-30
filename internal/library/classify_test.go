// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// An old laptop's folder: photos come in by themselves; a project, an
// app's previews and images with no camera's date stay out until chosen.
func TestAMessyFolderIsToldApart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "Pictures/Greece 2019/DSC_0001.JPG", exifPhoto("2019:07:14 10:00:00", "greece"))
	write(t, dir, "Pictures/Greece 2019/DSC_0002.JPG", exifPhoto("2019:07:15 10:00:00", "greece 2"))
	write(t, dir, "code/family-site/package.json", []byte("{}"))
	write(t, dir, "code/family-site/public/img/logo.png", []byte("not a photo"))
	write(t, dir, "code/family-site/public/img/us.jpg", exifPhoto("2020:05:01 12:00:00", "us"))
	write(t, dir, "Downloads/WhatsApp Images/IMG-1.jpg", []byte("no camera date"))
	write(t, dir, "Lightroom/Catalog Smart Previews.lrdata/0/A.dng", []byte("a preview"))
	write(t, dir, "Card copy/DCIM/100_FUJI/DSCF0001.JPG", []byte("a camera's, no date read"))
	folder, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), dir, folder, nil, PlanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		kind GroupKind
		mark string
		in   bool
	}{
		"Pictures/Greece 2019":                    {Photos, "", true},
		"code/family-site":                        {Project, "package.json", false},
		"Downloads/WhatsApp Images":               {Unsure, "", true},
		"Lightroom/Catalog Smart Previews.lrdata": {Previews, "Lightroom", false},
		"Card copy/DCIM/100_FUJI":                 {Photos, "", true},
	}
	if len(plan.Groups) != len(want) {
		t.Errorf("groups %+v, want %d", plan.Groups, len(want))
	}
	for _, g := range plan.Groups {
		w, ok := want[g.Folder]
		if !ok || g.Kind != w.kind || g.Mark != w.mark || g.In != w.in {
			t.Errorf("group %s: %s %q in %v, want %+v", g.Folder, g.Kind, g.Mark, g.In, w)
		}
	}
	if plan.Photos != 4 {
		t.Errorf("%d photos would come in, want Greece's 2, the card's 1 and the one with no date", plan.Photos)
	}

	// The WhatsApp folder ticked, Greece left out, one photo picked from
	// the project: that is what comes in.
	choice := &Choice{In: []string{"Downloads/WhatsApp Images"}, Out: []string{"Pictures/Greece 2019"}, Pick: []string{"code/family-site/public/img/us.jpg"}}
	plan, err = PlanImport(context.Background(), dir, folder, nil, PlanOptions{Asked: Asked{Choice: choice}}, nil)
	if err != nil || plan.Photos != 3 {
		t.Errorf("chosen: %d photos, %v; want WhatsApp's, the card's and the one picked", plan.Photos, err)
	}

	// The copy brings in what the choice says, and nothing else.
	root := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	done, err := Import(context.Background(), folder, root, catalog, Options{Profile: "ron"}, ImportOptions{Asked: Asked{Choice: choice}, Fits: func(int64) error { return nil }}, nil)
	if err != nil || done.Placed != 3 {
		t.Errorf("copied %d, %v; want 3", done.Placed, err)
	}
}

// A folder that is a project itself is one: all of it stays out.
func TestAProjectImportedWholeStaysOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "go.mod", []byte("module x"))
	write(t, dir, "assets/photo.jpg", exifPhoto("2020:05:01 12:00:00", "x"))
	folder, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), dir, folder, nil, PlanOptions{}, nil)
	if err != nil || len(plan.Groups) != 1 || plan.Groups[0].Folder != "." || plan.Groups[0].Kind != Project || plan.Photos != 0 {
		t.Errorf("%+v, %v; want the whole folder one project, nothing in", plan.Groups, err)
	}
}

// A camera's raw files are a camera's, a date read or not; a scan with no
// date comes in too; a folder named in a choice that is none of the
// folder's is said; and a copy says what stayed out.
func TestRawFilesComeInAndWhatStaysOutIsSaid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "Pictures/Trip/IMG_0001.CR3", []byte("a Canon raw, its date where no reader here looks"))
	write(t, dir, "Scans/1987-christmas.png", []byte("a scan"))
	write(t, dir, "Lightroom/Catalog Previews.lrdata/0/A.jpg", []byte("a preview"))
	folder, err := ReadFolder(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), dir, folder, nil, PlanOptions{}, nil)
	if err != nil || plan.Photos != 2 {
		t.Fatalf("%d photos would come in, %v; want the raw file and the scan", plan.Photos, err)
	}
	if _, err := PlanImport(context.Background(), dir, folder, nil, PlanOptions{Asked: Asked{Choice: &Choice{In: []string{"Scan"}}}}, nil); !errors.As(err, new(UnknownGroupError)) {
		t.Errorf("a folder mistyped: %v, want it said", err)
	}
	root := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	done, err := Import(context.Background(), folder, root, catalog, Options{Profile: "ron"}, ImportOptions{Fits: func(int64) error { return nil }}, nil)
	if err != nil || done.Placed != 2 || len(done.LeftOut) != 1 || done.LeftOut[0].Folder != "Lightroom/Catalog Previews.lrdata" {
		t.Errorf("copied %d, left out %+v, %v; want the raw and the scan in and the previews said", done.Placed, done.LeftOut, err)
	}
}
