// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ruvido/homewend/internal/engine/enginetest"
	"github.com/ruvido/homewend/internal/library"
)

func TestSettingsDefaultWhenMissing(t *testing.T) {
	s, err := loadSettings(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil || s.Theme != "" || s.Hidden != nil {
		t.Fatalf("got %+v, %v; want the defaults", s, err)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "homewend", "settings.json")
	if err := saveSettings(path, Settings{Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil || s.Theme != "dark" {
		t.Fatalf("got %+v, %v; want dark", s, err)
	}
}

// Hidden accounts, as they were kept, are their people hidden: once each.
func TestHiddenAccountsBecomeTheirProfiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	old := `{"hidden":["google/ann@example.com","google/ann.work@example.com","google/bob@example.com","eve"],"profiles":{"google/ann.work@example.com":"ann"}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil || !slices.Equal(s.Hidden, []string{"ann", "bob", "eve"}) {
		t.Fatalf("hidden %v, %v; want ann, bob and eve", s.Hidden, err)
	}
}

func TestSettingsRefuseUnknownTheme(t *testing.T) {
	err := saveSettings(filepath.Join(t.TempDir(), "settings.json"), Settings{Theme: "blue"})
	if !errors.Is(err, ErrBadTheme) {
		t.Fatalf("got %v, want ErrBadTheme", err)
	}
}

func TestSetProfileOnlyForAnAccountThatIsHere(t *testing.T) {
	cfg := config(t)
	if err := SetProfile("google/ann@example.com", "ann"); !errors.Is(err, ErrNoSuchAccount) {
		t.Fatalf("no account yet: got %v, want ErrNoSuchAccount", err)
	}
	if err := os.MkdirAll(filepath.Join(cfg, "accounts", "google", "ann@example.com"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SetProfile("google/ann@example.com", "ann"); err != nil {
		t.Fatal(err)
	}
	if s, _ := LoadSettings(); s.Profiles["google/ann@example.com"] != "ann" {
		t.Errorf("profiles %v", s.Profiles)
	}
}

// An account's profile comes before one a friend's card was imported into
// once, and is where an import goes unasked.
func TestAnAccountsProfileComesFirst(t *testing.T) {
	got, first := ProfileNames([]AccountInfo{{Profile: "ron"}}, Settings{Imported: []string{"anna", "ron"}})
	if len(got) != 2 || got[0] != "ron" || got[1] != "anna" || first != "ron" {
		t.Errorf("%q, %q; want ron then anna, ron going first", got, first)
	}
	if _, first := ProfileNames(nil, Settings{Imported: []string{"anna", "ron"}}); first != "" {
		t.Errorf("%q with two cards' profiles and no account, want it asked", first)
	}
	if library.ValidProfile("ron ") || library.ValidProfile(" ron") {
		t.Error("a name with spaces around it would be a second ron")
	}
}

// Opening the catalog, as every request does: the settings, phones.json and
// the catalog's version read each time.
func BenchmarkOpenLibrary(b *testing.B) {
	enginetest.Config(b)
	b.Cleanup(Settle)
	if err := SetDefaultLibrary(b.TempDir()); err != nil {
		b.Fatal(err)
	}
	if _, err := UpdatePhones(func(p *Phones) error {
		p.Phones = append(p.Phones, Phone{ID: "a", Name: "Ann's phone"}, Phone{ID: "b", Name: "Ron's phone"})
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	root, _ := ChosenLibrary()
	os.MkdirAll(filepath.Dir(catalogPath(root)), 0o755)
	c, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		b.Fatal(err)
	}
	defer c.Close() // kept open, as the window's own opening keeps the pool
	for b.Loop() {
		c, _, err := openLibrary()
		if err != nil || c == nil {
			b.Fatal(err)
		}
		c.Close()
	}
}

// The settings read again are as last written, here or by another program.
func TestSettingsKeptAreNeverStale(t *testing.T) {
	config(t)
	for _, theme := range []string{"dark", "light"} {
		if _, err := UpdateSettings(func(s *Settings) { s.Theme = theme }); err != nil {
			t.Fatal(err)
		}
		if s, _ := LoadSettings(); s.Theme != theme {
			t.Fatalf("theme %q after writing %q", s.Theme, theme)
		}
	}
	path, _ := settingsPath()
	if err := os.WriteFile(path, []byte(`{"theme": "system"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, _ := LoadSettings(); s.Theme != "system" {
		t.Fatalf("theme %q after another program wrote system", s.Theme)
	}
}
