// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ruvido/homewend/internal/edit"
)

// Card is all that is known of a photo beside its bytes, as it travels with
// them: its date, its albums, its heart and its edit, its words, its sidecar.
// An import in another place, given the photo and its card, is the import of
// its folder there (Item).
type Card struct {
	Name    string     `json:"name"`
	When    *time.Time `json:"when,omitempty"`
	Source  DateSource `json:"source,omitempty"`
	Origin  Origin     `json:"origin,omitempty"`
	Clock   bool       `json:"clock,omitempty"`
	Albums  []string   `json:"albums,omitempty"`
	Sidecar []byte     `json:"sidecar,omitempty"`
	Shared  bool       `json:"shared,omitempty"`

	Favorite bool   `json:"favorite,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	Turn     int    `json:"turn,omitempty"`
	Edit     string `json:"edit,omitempty"`

	Described *cardWords   `json:"described,omitempty"`
	Version   string       `json:"version,omitempty"`
	Adjusted  string       `json:"adjusted,omitempty"`
	Beside    string       `json:"beside,omitempty"`
	Preview   *cardPreview `json:"preview,omitempty"`
	More      []Card       `json:"more,omitempty"`
}

// cardWords is a Described whole: its own JSON is what the window shows.
type cardWords struct {
	Described
	Fields      map[string]any `json:"fields,omitempty"`
	Adjustments []Adjustment   `json:"adjustments,omitempty"`
	Applied     bool           `json:"applied,omitempty"`
}

// cardPreview is a previewOf.
type cardPreview struct {
	Name     string     `json:"name"`
	Size     int64      `json:"size"`
	Taken    time.Time  `json:"taken"`
	Rotation *int       `json:"rotation,omitempty"`
	Look     *edit.Look `json:"look,omitempty"`
	Speaks   bool       `json:"speaks,omitempty"`
	App      string     `json:"app,omitempty"`
	Adjusted string     `json:"adjusted,omitempty"`
	Unknown  bool       `json:"unknown,omitempty"`
}

// maxSidecar is far more than Google writes of a photo.
const maxSidecar = 1 << 20

// card is item's, its later things read.
func (item Item) card() Card {
	item = item.dated()
	c := Card{Name: filepath.Base(item.Path), Source: item.Capture.Source, Origin: item.Capture.Origin, Clock: item.Capture.clock,
		Albums: item.Albums, Shared: item.Shared, Favorite: item.Marks.Favorite, Archived: item.Marks.Archived, Turn: item.Marks.Turn, Edit: item.Marks.Edit,
		Version: item.version, Adjusted: item.adjusted, Beside: item.beside}
	if !item.Capture.When.IsZero() {
		c.When = &item.Capture.When
	}
	if info, err := os.Stat(item.Sidecar); item.Sidecar != "" && err == nil && info.Size() <= maxSidecar {
		c.Sidecar, _ = os.ReadFile(item.Sidecar)
	}
	if d := item.described; d != nil {
		c.Described = &cardWords{Described: *d, Fields: d.Fields, Adjustments: d.Adjustments, Applied: d.Applied}
	}
	if p := item.preview; p != nil {
		c.Preview = &cardPreview{p.name, p.size, p.taken, p.rotation, p.look, p.speaks, p.app, p.adjusted, p.unknown}
	}
	for _, more := range item.more {
		c.More = append(c.More, more.card())
	}
	return c
}

// Says is whether c has more than the photo's file and its day do: a photo
// already in a library is to be told of it.
func (c Card) Says() bool {
	return len(c.Albums) > 0 || c.Version != "" || c.Described != nil || c.marks() != (AppMarks{}) || slices.ContainsFunc(c.More, Card.Says)
}

func (c Card) marks() AppMarks {
	return AppMarks{Favorite: c.Favorite, Archived: c.Archived, Turn: c.Turn, Edit: c.Edit}
}

// Twin adds to c what the card of another file of the same content says, as
// an import gives a photo what its twins have.
func (c *Card) Twin(twin Card) {
	if twin.Version == "" {
		m := c.marks().with(twin.marks())
		c.Favorite, c.Archived, c.Turn, c.Edit = m.Favorite, m.Archived, m.Turn, m.Edit
	}
	if len(c.Sidecar) == 0 {
		c.Sidecar, c.Shared = twin.Sidecar, twin.Shared
	}
	c.More = append(append(c.More, twin.More...), twin)
	c.More[len(c.More)-1].More, c.More[len(c.More)-1].Sidecar = nil, nil
}

// ErrBadCard is a card this program would not have written.
var ErrBadCard = errors.New("not what is known of a photo")

// sources are the dates' that a card may say.
var cardSources = []DateSource{"", FromSidecar, FromEXIF, FromVideo, FromGiven, FromFolder, FromName, FromNameDay, FromApp, FromSaved, FromFolderDay, FromFolderYear, LeftUndated, NoDate}

// Check refuses a card from another computer that is no card: names that are
// paths, an edit no program here reads.
func (c Card) Check() error {
	bad := func(name string) bool {
		return name == "" || name == "." || name == ".." || len(name) > 255 || strings.ContainsAny(name, "/\x00")
	}
	if bad(c.Name) || slices.ContainsFunc(c.Albums, bad) || c.Beside != "" && bad(c.Beside) || !slices.Contains(cardSources, c.Source) ||
		c.Turn < 0 || c.Turn > 3 || len(c.Sidecar) > 0 && !json.Valid(c.Sidecar) {
		return ErrBadCard
	}
	if c.Edit != "" {
		if _, err := edit.Parse([]byte(c.Edit)); err != nil {
			return ErrBadCard
		}
	}
	for _, more := range c.More {
		if len(more.More) > 0 {
			return ErrBadCard
		}
		if err := more.Check(); err != nil {
			return err
		}
	}
	return nil
}

// Item is the photo at path as c says it: an import takes it as it would the
// one of the folder c was made in. The sidecar is written in dir.
func (c Card) Item(path, dir string) (Item, error) {
	item := Item{Path: path, Shared: c.Shared, Marks: c.marks(), version: c.Version, adjusted: c.Adjusted, beside: c.Beside, decided: true}
	item.Capture = Capture{Source: c.Source, Origin: c.Origin, clock: c.Clock}
	if c.Source == "" {
		item.Capture.Source = NoDate
	}
	if c.When != nil {
		item.Capture.When = *c.When
	}
	for _, a := range c.Albums {
		item.Albums = append(item.Albums, fileName(a))
	}
	if len(c.Sidecar) > 0 && dir != "" {
		item.Sidecar = filepath.Join(dir, "sidecar.json")
		if err := os.WriteFile(item.Sidecar, c.Sidecar, 0o644); err != nil {
			return item, err
		}
	}
	if d := c.Described; d != nil {
		item.described = new(d.Described)
		item.described.Fields, item.described.Adjustments, item.described.Applied = d.Fields, d.Adjustments, d.Applied
	}
	if p := c.Preview; p != nil {
		item.preview = &previewOf{apertureMaster{p.Name, p.Size, p.Taken}, p.Rotation, p.Look, p.Speaks, p.App, p.Adjusted, p.Unknown}
	}
	for _, more := range c.More {
		m, err := more.Item(path, "")
		if err != nil {
			return item, err
		}
		item.more = append(item.more, m)
	}
	return item, nil
}

// Told is the card of a photo a library has.
type Told struct {
	Hash string `json:"hash"`
	Card Card   `json:"card"`
}

// Tell gives the photos of opt's profile in the library at root what their
// cards say, as an import of their folder would, with none of their files:
// albums and marks and words, over nothing they have. One not in, or
// deleted, is passed over.
func Tell(ctx context.Context, told []Told, root string, catalog *Catalog, opt Options) error {
	hashes := make([]string, len(told))
	for i, t := range told {
		hashes[i] = t.Hash
	}
	held, err := HoldsAll(catalog, root, opt.Profile, hashes)
	if err != nil {
		return err
	}
	// A folder that is not there: each photo is known by its hash, and its
	// file is not opened.
	f := Folder{Root: filepath.Join(arrivals(root), "told")}
	var pick []string
	for i, t := range told {
		if h := held[t.Hash]; !h.Known || h.Out() {
			continue
		}
		at := strconv.Itoa(i)
		item, err := t.Card.Item(filepath.Join(f.Root, at, fileName(t.Card.Name)), "")
		if err != nil {
			return err
		}
		item.Hash = t.Hash
		f.Items = append(f.Items, item)
		pick = append(pick, at+"/"+filepath.Base(item.Path))
	}
	if len(f.Items) == 0 {
		return nil
	}
	_, err = Import(ctx, f, root, catalog, opt, ImportOptions{Asked: Asked{Choice: &Choice{Pick: pick}}, Fits: func(int64) error { return nil }}, nil)
	return err
}

// KeptAt is where the library at root keeps a file an app kept beside its
// photos, as KeptFile.As says it; nowhere else.
func KeptAt(root, as string) (string, error) {
	if !strings.HasPrefix(as, "aperture/") || path.Clean(as) != as {
		return "", ErrBadCard
	}
	return safeJoin(filepath.Join(root, WorkDir, "metadata"), as)
}
