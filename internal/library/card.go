// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	// Knew are the originals its app knew that may be taken for this one's
	// (originals.of): of its size, whatever their names.
	Knew []cardMaster `json:"knew,omitempty"`
	// Back: deleted from the library, it is asked in again.
	Back bool `json:"back,omitempty"`
	// With are the other previews of the same original, an app's versions of
	// it: which photo they are of is seen of all together (onePhoto).
	With []Sibling `json:"with,omitempty"`
}

// Sibling is a preview that goes with another to be looked at, no more.
type Sibling struct {
	Card Card   `json:"card"`
	File []byte `json:"file"`
}

// maxSiblings are the bytes of previews that go with one.
const maxSiblings = 100 << 20

// Together is s's card with the previews that go with it read.
func (s ToSend) Together() Card {
	c := s.Card
	size := int64(0)
	for _, other := range s.with {
		if size += other.Size; size > maxSiblings {
			break
		}
		if data, err := os.ReadFile(other.Path); err == nil {
			c.With = append(c.With, Sibling{other.Card, data})
		}
	}
	return c
}

// Digest names what c says, to tell a card seen before from another.
func (c Card) Digest() string {
	c.With, c.Back = nil, false
	data, _ := json.Marshal(c)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// cardMaster is an apertureMaster.
type cardMaster struct {
	Name  string    `json:"name"`
	Size  int64     `json:"size"`
	Taken time.Time `json:"taken"`
}

func (m cardMaster) master() apertureMaster { return apertureMaster{m.Name, m.Size, m.Taken} }

func (m apertureMaster) card() cardMaster { return cardMaster{m.name, m.size, m.taken} }

// CardFilm is a video an app knew and whose file is not in the folder
// (Folder.films), as it travels: the library may have it.
type CardFilm struct {
	Width  int           `json:"width"`
	Height int           `json:"height"`
	Length time.Duration `json:"length"`
	Master cardMaster    `json:"master"`
	Says   Card          `json:"says"`
}

// Films gives the films the library at root has, of opt's profile, what an
// app says of them, and are the names of those it has not. dry only looks.
func Films(ctx context.Context, films []CardFilm, root string, catalog *Catalog, opt Options, dry bool) ([]string, error) {
	f := Folder{Root: filepath.Join(arrivals(root), "told")}
	for i, c := range films {
		if err := c.Says.Check(); err != nil {
			return nil, err
		}
		at := filepath.Join(f.Root, strconv.Itoa(i), fileName(c.Says.Name))
		says, err := c.Says.Item(at, "")
		if err != nil {
			return nil, err
		}
		f.films = append(f.films, film{facts: movieFacts{width: c.Width, height: c.Height, length: c.Length, elsewhere: true},
			master: c.Master.master(), path: at, says: says})
	}
	if dry {
		p, err := catalog.pairsOf(ctx, f, root, opt.Profile, nil, nil)
		return p.missing, err
	}
	done, err := Import(ctx, f, root, catalog, opt, ImportOptions{Fits: func(int64) error { return nil }}, nil)
	return done.MissingVideos, err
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

func (p cardPreview) master() cardMaster { return cardMaster{p.Name, p.Size, p.Taken.UTC()} }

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
	for _, s := range c.With {
		if len(s.Card.With) > 0 || s.Card.Preview == nil {
			return ErrBadCard
		}
		if err := s.Card.Check(); err != nil {
			return err
		}
	}
	for _, more := range c.More {
		if len(more.More) > 0 || len(more.With) > 0 {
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

// Folder is the folder of one photo c is of, at path in dir's own (Item),
// with the previews that go with it below: only the photo is to be picked.
func (c Card) Folder(path, dir string) (Folder, error) {
	item, err := c.Item(path, dir)
	f := Folder{Root: filepath.Dir(path), Items: []Item{item}, masters: c.knew()}
	if err != nil {
		return f, err
	}
	for i, s := range c.With {
		at := filepath.Join(f.Root, "with", strconv.Itoa(i), fileName(s.Card.Name))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return f, err
		}
		if err := os.WriteFile(at, s.File, 0o644); err != nil {
			return f, err
		}
		if item, err = s.Card.Item(at, ""); err != nil {
			return f, err
		}
		f.Items = append(f.Items, item)
	}
	return f, nil
}

func (c Card) knew() []apertureMaster {
	out := make([]apertureMaster, len(c.Knew))
	for i, m := range c.Knew {
		out[i] = m.master()
	}
	return out
}

// Told is the card of a photo a library has.
type Told struct {
	Hash string `json:"hash"`
	Card Card   `json:"card"`
}

// Tell gives the photos of opt's profile in the library at root what their
// cards say, as an import of their folder would, with none of their files:
// albums and marks and words, over nothing they have. One not in, or
// deleted, is passed over. An app's preview is sent instead (Card.With).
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
		f.masters = append(f.masters, t.Card.knew()...)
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

// Preview is an app's preview, its content and what is said of it
// (Card.Digest).
type Preview struct {
	Hash string `json:"hash"`
	Card string `json:"card"`
}

// looked is where the library at root keeps the previews another computer
// sent, a line for each: its profile, the preview, and the photo that has
// what it says, itself or its original. One whose original stands for it is
// nowhere else, and would be sent at every run. Lost, they are sent again.
func looked(root string) string { return filepath.Join(root, WorkDir, "previews-looked-at") }

// Looked are those of previews, by hash, that the library at root was sent
// before with the same card, and whose photo is in opt's profile still.
func Looked(catalog *Catalog, root, profile string, previews []Preview) ([]string, error) {
	data, err := os.ReadFile(looked(root))
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	} else if err != nil {
		return nil, err
	}
	asked := map[Preview]bool{}
	for _, p := range previews {
		asked[p] = true
	}
	photo := map[string]string{} // of a preview's hash
	for line := range bytes.Lines(data) {
		f := strings.Fields(string(line))
		if len(f) == 4 && f[0] == cmp.Or(profileID(profile), "-") && asked[Preview{f[1], f[2]}] {
			photo[f[1]] = f[3]
		}
	}
	var of []string
	for _, h := range photo {
		of = append(of, h)
	}
	held, err := HoldsAll(catalog, root, profile, of)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for h, at := range photo {
		if is := held[at]; is.Known && !is.Out() {
			out = append(out, h)
		}
	}
	return out, nil
}

// NoteLooked notes that p came to the library at root, whose photo has what
// it says.
func NoteLooked(root, profile string, p Preview, photo string) error {
	file, err := os.OpenFile(looked(root), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = file.WriteString("\n" + strings.Join([]string{cmp.Or(profileID(profile), "-"), p.Hash, p.Card, photo}, " ") + "\n")
	return errors.Join(err, file.Close())
}

// profileID is a profile's name as one word.
func profileID(profile string) string { return hex.EncodeToString([]byte(profile)) }
