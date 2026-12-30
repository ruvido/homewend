// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Lightroom's catalogs are told, its photos go, its previews and the
// catalog's own backups do not count.
func TestLightroomIsRecognised(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{
		"Lightroom/Main.lrcat", "Lightroom/Backups/2026-01-01/Main.lrcat", "Lightroom/Main Previews.lrdata/a.jpg",
		"Cloud.lrlibrary/x/photo.dat", "2019/IMG_1.jpg",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := ReadFolder(t.Context(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := departing(t, f, nil)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got.Catalogs, func(a, b AppCatalog) int { return len(a.Path) - len(b.Path) })
	if want := []AppCatalog{{Lightroom, "Cloud.lrlibrary"}, {Lightroom, "Lightroom/Main.lrcat"}}; !slices.Equal(got.Catalogs, want) {
		t.Errorf("catalogs: %+v", got.Catalogs)
	}
	if len(got.Files) != 1 || filepath.Base(got.Files[0].Path) != "IMG_1.jpg" || got.Files[0].Card.Source != FromFolderYear {
		t.Errorf("going: %+v", got.Files)
	}
}

// arrive has what departs from dir come into the library at root one photo
// at a time, as another computer's do, then what is known of them again.
func arrive(t *testing.T, dir, root string, bare bool) {
	t.Helper()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	arriveIn(t, dir, root, catalog, bare)
}

// arriveIn is arrive, and the names of the films missing.
func arriveIn(t *testing.T, dir, root string, catalog *Catalog, bare bool) []string {
	t.Helper()
	f, err := ReadFolder(t.Context(), dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	going, err := departing(t, f, nil)
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Profile: "ron", SeparateMessaging: true, Account: "local/nas"}
	var told []Told
	at := map[string]int{}
	var files []ToSend
	for _, s := range going.Files {
		hash, err := hashOf(s.Path)
		if err != nil {
			t.Fatal(err)
		}
		if i, twin := at[hash]; twin {
			files[i].Card.Twin(s.Card)
			continue
		}
		at[hash] = len(files)
		files = append(files, s)
	}
	for _, s := range files {
		data, err := json.Marshal(s.Together())
		if err != nil {
			t.Fatal(err)
		}
		var card Card
		if err := json.Unmarshal(data, &card); err != nil {
			t.Fatal(err)
		}
		if err := card.Check(); err != nil {
			t.Fatalf("%s: %v", s.Path, err)
		}
		hash, _ := hashOf(s.Path)
		if card.Digest() != s.Card.Digest() {
			t.Errorf("%s: its card is another there", s.Path)
		}
		if !s.Preview {
			told = append(told, Told{hash, card})
		}
		here := t.TempDir()
		file := filepath.Join(here, filepath.Base(s.Path))
		body, _ := os.ReadFile(s.Path)
		os.WriteFile(file, body, 0o644)
		folder := Folder{Root: here, Items: []Item{{Path: file, Capture: Capture{Source: NoDate}}}}
		if !bare {
			if folder, err = card.Folder(file, t.TempDir()); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Import(t.Context(), folder, root, catalog, opt, ImportOptions{Fits: func(int64) error { return nil },
			Asked: Asked{Choice: &Choice{Pick: []string{filepath.Base(file)}}, Dating: map[string]string{".": DateFromName}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := Tell(t.Context(), told, root, catalog, opt); err != nil {
		t.Fatal(err)
	}
	for _, k := range going.Beside {
		at, err := KeptAt(root, k.As)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(at), 0o755)
		body, _ := os.ReadFile(k.Path)
		os.WriteFile(at, body, 0o644)
	}
	data, _ := json.Marshal(going.Films)
	var films []CardFilm
	if err := json.Unmarshal(data, &films); err != nil {
		t.Fatal(err)
	}
	dry, err := Films(t.Context(), films, root, catalog, opt, true)
	if err != nil {
		t.Fatal(err)
	}
	gone, err := Films(t.Context(), films, root, catalog, opt, false)
	if err != nil || !slices.Equal(gone, dry) {
		t.Fatalf("missing %v, said %v before; %v", gone, dry, err)
	}
	return gone
}

// known is all that the library at root says of its photos: where each is,
// its date, its marks, its albums, its words.
func known(t *testing.T, root string) map[string]string {
	t.Helper()
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	rows, err := catalog.db.Query(`SELECT hash, profile FROM library_photos`)
	if err != nil {
		t.Fatal(err)
	}
	var keys []Key
	for rows.Next() {
		var k Key
		rows.Scan(&k.Hash, &k.Profile)
		keys = append(keys, k)
	}
	rows.Close()
	out := map[string]string{}
	for _, k := range keys {
		p, err := catalog.Photo(k)
		if err != nil {
			t.Fatal(err)
		}
		d, err := catalog.DescribedOf(k)
		if err != nil {
			t.Fatal(err)
		}
		in, _, err := catalog.About(k)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(in)
		value, turn, err := catalog.EditOf(k, "")
		if err != nil {
			t.Fatal(err)
		}
		words, _ := json.Marshal([]any{d, d.Fields, d.Adjustments, in})
		out[k.Hash] = fmt.Sprintln(p.Path, p.Source, p.Kind, p.Taken, p.Favorite, p.Archived, turn, value, string(words),
			exists(filepath.Join(root, WorkDir, "metadata", p.Path+".json")))
	}
	return out
}

// A folder that travels is in the library as one imported beside it: its
// albums, its dates, its marks, its edits and its words.
func TestWhatTravelsIsWhatIsImported(t *testing.T) {
	t.Parallel()
	folders := map[string]func(t *testing.T) string{
		"Aperture 1": func(t *testing.T) string {
			lib := apertureLibrary(t)
			group := "Holidays.approject/2006-04-11 @ 092239 PM - 1.apimportgroup"
			write(t, lib, group+"/SCAN0001/Version-1.apversion", plistOf(`<key>uuid</key><string>v-scan-edit</string><key>projectUuid</key><string>p-holidays</string>
<key>imageDate</key><date>2006-04-11T20:30:00Z</date><key>mainRating</key><integer>3</integer><key>rotation</key><integer>90</integer>`))
			return lib
		},
		"Aperture 3": func(t *testing.T) string { return aperture3Library(t, t.TempDir()) },
		"Takeout": func(t *testing.T) string {
			dir := t.TempDir()
			note := func(name, more string) []byte {
				return []byte(`{"title":"` + name + `","description":"words","photoTakenTime":{"timestamp":"1262304000"}` + more + `}`)
			}
			photos := "Takeout/Google Photos/"
			write(t, dir, photos+"Photos from 2010/a.jpg", []byte("a"))
			write(t, dir, photos+"Photos from 2010/a.jpg.json", note("a.jpg", `,"favorited":true`))
			write(t, dir, photos+"Sea/a.jpg", []byte("a"))
			write(t, dir, photos+"Sea/a.jpg.json", note("a.jpg", `,"favorited":true`))
			write(t, dir, photos+"Sea/b.jpg", []byte("b"))
			write(t, dir, photos+"Sea/b.jpg.json", note("b.jpg", `,"archived":true`))
			return dir
		},
		"Plain": func(t *testing.T) string {
			dir := t.TempDir()
			write(t, dir, "2014-02-17/scan.jpg", []byte("scan"))
			write(t, dir, "2009/old.jpg", []byte("old"))
			write(t, dir, "IMG_20200102_030405.jpg", []byte("named"))
			return dir
		},
	}
	for name, folder := range folders {
		t.Run(name, func(t *testing.T) {
			dir := folder(t)
			here, there := t.TempDir(), t.TempDir()
			importCard(t, dir, here, false)
			arrive(t, dir, there, false)
			want, got := known(t, here), known(t, there)
			if len(want) == 0 || !maps.Equal(want, got) {
				for h := range want {
					if want[h] != got[h] {
						t.Errorf("imported %stravelled %s", want[h], got[h])
					}
				}
				t.Errorf("%d imported, %d travelled", len(want), len(got))
			}
		})
	}
}

// Photos that arrived with no word of them take their albums, their hearts
// and their words after.
func TestPhotosAlreadyThereAreTold(t *testing.T) {
	t.Parallel()
	lib := apertureLibrary(t)
	root := t.TempDir()
	arrive(t, lib, root, true)
	arrive(t, lib, root, false) // and again: nothing twice
	said := ""
	for _, s := range known(t, root) {
		said += s
	}
	for _, want := range []string{"Holidays · Best-print", `"Holidays"`} {
		if !strings.Contains(said, want) {
			t.Errorf("no %q in %s", want, said)
		}
	}
}

func TestABadCardIsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []Card{{}, {Name: "../a.jpg"}, {Name: "a.jpg", Albums: []string{".."}}, {Name: "a.jpg", Albums: []string{"x/y"}},
		{Name: "a.jpg", Source: "else"}, {Name: "a.jpg", Edit: "no edit"}, {Name: "a.jpg", More: []Card{{Name: "/etc"}}}} {
		if c.Check() == nil {
			t.Errorf("taken: %+v", c)
		}
	}
	for _, as := range []string{"", "x.json", "aperture/../../../etc/passwd", "/etc/passwd", "aperture/../2020/a.json"} {
		if at, err := KeptAt("/lib", as); err == nil {
			t.Errorf("%q is kept at %s", as, at)
		}
	}
}

// A preview sent before is not asked for again, until its card says more, or
// its photo is gone.
func TestAPreviewLookedAtIsNotSentAgain(t *testing.T) {
	t.Parallel()
	dir, root := t.TempDir(), t.TempDir()
	write(t, dir, "a.jpg", []byte("a"))
	importCard(t, dir, root, false)
	catalog, err := OpenCatalog(filepath.Join(root, "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	of := hashAt(t, filepath.Join(dir, "a.jpg"))
	p, gone := Preview{"p1", "c1"}, Preview{"p2", "c2"}
	if err := errors.Join(NoteLooked(root, "ron", p, of), NoteLooked(root, "ron", gone, "nowhere")); err != nil {
		t.Fatal(err)
	}
	got, err := Looked(catalog, root, "ron", []Preview{p, gone, {"p1", "more"}, {"p3", "c1"}})
	if err != nil || !slices.Equal(got, []string{"p1"}) {
		t.Errorf("looked at: %v, %v", got, err)
	}
	if got, err := Looked(catalog, root, "ann", []Preview{p}); err != nil || len(got) != 0 {
		t.Errorf("another's: %v, %v", got, err)
	}
}

func departing(t *testing.T, f Folder, choice *Choice) (Departing, error) {
	t.Helper()
	l, err := f.Leaving(t.Context(), nil)
	if err != nil {
		return Departing{}, err
	}
	return l.Departing(Asked{Choice: choice})
}
