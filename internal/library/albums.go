// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

// An album belongs to a library, and a phone makes and changes them as it
// marks photos (docs/marks.md, "Albums"). Those an import filed photos in stay
// where they are, in album_members, as their folders: an album of the library
// is each folder of an account, its photos as the import filed them, then as
// said since. What is said is kept apart: an album's name and its tombstone
// in albums, a photo put in or taken out of it in extra_marks, state
// "album:<id>", where an older program does not read it as a heart.

// albumsSchema keeps what was said of the albums, under the marks' seqs. gone
// is final: neither a name nor a member nor an import brings it back. The
// index reads the members said in order, without the rows: half the time at
// 25,000.
const albumsSchema = `
CREATE TABLE albums (
  id      TEXT NOT NULL,
  profile TEXT NOT NULL,
  name    TEXT NOT NULL,
  gone    INTEGER NOT NULL DEFAULT 0,
  at      INTEGER NOT NULL,
  seq     INTEGER NOT NULL,
  install TEXT NOT NULL DEFAULT '',
  n       INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (profile, id)
) WITHOUT ROWID;
CREATE INDEX extra_marks_members ON extra_marks(profile, state, value, hash) WHERE copy = '';
`

// memberState is how a photo's place in an album is said: "album:<id>".
const memberState = "album:"

// maxAlbumName is how long an album's name is at most, in bytes, trimmed.
const maxAlbumName = 200

// AlbumRecord is what a phone did to an album Ago ms before it said it: named
// it, renamed it, or deleted it for good. N counts the install's actions, as
// a mark's.
type AlbumRecord struct {
	N     int64
	Album string
	Name  *string
	Gone  bool
	Ago   *int64
}

// IsMember is whether state says a photo's place in an album: a mark the
// library's list shows.
func IsMember(state State) bool { return strings.HasPrefix(string(state), memberState) }

// isAlbumID is whether id may name an album: 1 to 64 lowercase hex digits.
func isAlbumID(id string) bool {
	return len(id) >= 1 && len(id) <= 64 && strings.Trim(id, "0123456789abcdef") == ""
}

// importedAlbumID is the album an import filed photos of account in folder:
// the same at every import.
func importedAlbumID(account, folder string) string {
	sum := sha256.Sum256([]byte(account + "/" + folder))
	return hex.EncodeToString(sum[:16])
}

// querier is a catalog, a connection to it, or a write to it.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// scope is the SQL that keeps the libraries read, by the column that names a
// row's profile, and its arguments.
type scope func(column string) (string, []any)

// ofProfile is profile's library.
func ofProfile(profile string) scope {
	return func(column string) (string, []any) { return column + " = ?", []any{profile} }
}

// notHidden are the libraries the window shows.
func notHidden(hidden []string) scope {
	return func(column string) (string, []any) {
		if clause, args := shownOnly(column, hidden); clause != "" {
			return clause, args
		}
		return "1", nil
	}
}

// shelfAlbums are the albums of the libraries read, and their photos.
type shelfAlbums struct {
	folders  map[string]string // an import's folder, by id
	accounts map[string]string // the account an import made it of, by id
	there    map[string]bool   // an import's with a photo a list has
	imported map[Key][]string  // as the imports filed them, the Trash too
	said     map[Key][]member  // as said since
	listed   map[Key]bool      // the photos read that a list has
	named    map[string]string // a name said, by id
	gone     map[string]bool
}

// member is a photo said to be in an album, or out of it.
type member struct {
	album string
	in    bool
}

// albumsIn reads the albums of the libraries of s, those of only alone when
// there are some, with the photos where says of library_photos p, its
// arguments after the scope's. A photo is read as a run of a flag, its hash,
// \x01 and its profile, a run for each between \x00: a row for each photo
// takes as long as the photos.
func (c *Catalog) albumsIn(q querier, s scope, only []string, where string, args ...any) (a shelfAlbums, err error) {
	a = shelfAlbums{map[string]string{}, map[string]string{}, map[string]bool{}, map[Key][]string{}, map[Key][]member{}, map[Key]bool{}, map[string]string{}, map[string]bool{}}
	ctx := context.Background()
	ofP, pArgs := s("p.profile")
	ofO, oArgs := s("profile")
	listed := `iif(NOT ` + away + ` AND ` + c.still("p") + `, '+', '-')`
	// Each folder of each library is an album of each account that brought it, or of none.
	accounts := map[[2]string][]string{}
	rows, err := q.QueryContext(ctx, `SELECT profile, album, account FROM album_owners WHERE `+ofO, oArgs...)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var profile, folder, account string
		if err := rows.Scan(&profile, &folder, &account); err != nil {
			return a, err
		}
		accounts[[2]string{profile, folder}] = append(accounts[[2]string{profile, folder}], account)
	}
	if err := rows.Err(); err != nil {
		return a, err
	}
	made := map[[2]string][]string{}
	idsOf := func(profile, folder string) []string {
		if ids, ok := made[[2]string{profile, folder}]; ok {
			return ids
		}
		by := accounts[[2]string{profile, folder}]
		if by == nil {
			by = []string{""}
		}
		ids := make([]string, len(by))
		for i, account := range by {
			ids[i] = importedAlbumID(account, folder)
			a.folders[ids[i]], a.accounts[ids[i]] = folder, account
		}
		made[[2]string{profile, folder}] = ids
		return ids
	}
	query, qArgs := `SELECT m.album, group_concat(`+listed+` || p.hash || char(1) || p.profile, char(0))
		FROM album_members m JOIN library_photos p ON p.id = m.photo WHERE `+ofP, pArgs
	if only != nil {
		// Of the folders, those whose ids were named: an id says its folder to none.
		var folders []string
		for key, by := range accounts {
			for _, account := range by {
				if slices.Contains(only, importedAlbumID(account, key[1])) {
					folders = append(folders, key[1])
				}
			}
		}
		all, err := texts(q.QueryContext(ctx, `SELECT DISTINCT album FROM album_members`))
		if err != nil {
			return a, err
		}
		for _, folder := range all {
			if slices.Contains(only, importedAlbumID("", folder)) {
				folders = append(folders, folder)
			}
		}
		named, _ := json.Marshal(folders)
		query += ` AND m.album IN (SELECT value FROM json_each(?))`
		qArgs = append(slices.Clone(qArgs), string(named))
	}
	each := func(runs string, do func(k Key, listed bool)) {
		for run := range strings.SplitSeq(runs, "\x00") {
			hash, profile, _ := strings.Cut(run[1:], "\x01")
			do(Key{hash, profile}, run[0] == '+')
		}
	}
	if where != "" {
		// Their ids first: no index finds a photo's albums, and one row each
		// is looked up only of a month's (a sixth of the time, 25,000 in 2,000).
		query += ` AND m.photo IN (SELECT p.id FROM library_photos p WHERE ` + ofP + where + `)`
		qArgs = append(append(slices.Clone(qArgs), pArgs...), args...)
	}
	rows, err = q.QueryContext(ctx, query+` GROUP BY m.album`, qArgs...)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var folder, runs string
		if err := rows.Scan(&folder, &runs); err != nil {
			return a, err
		}
		each(runs, func(k Key, listed bool) {
			ids := idsOf(k.Profile, folder)
			a.imported[k] = append(a.imported[k], ids...)
			if a.listed[k] = listed; listed {
				for _, id := range ids {
					a.there[id] = true
				}
			}
		})
	}
	if err := rows.Err(); err != nil {
		return a, err
	}
	// Not where nothing can be written: those catalogs may lack them, and
	// nothing was said there.
	for _, table := range []string{"albums", "extra_marks"} {
		if kept, err := hasTable(q, table); err != nil || !kept {
			return a, err
		}
	}
	rows, err = q.QueryContext(ctx, `SELECT id, name, gone FROM albums WHERE `+ofO, oArgs...)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		var gone bool
		if err := rows.Scan(&id, &name, &gone); err != nil {
			return a, err
		}
		if gone {
			a.gone[id] = true
		} else {
			a.named[id] = name
		}
	}
	if err := rows.Err(); err != nil {
		return a, err
	}
	// Not joined to the photos: read in the index's order, it takes a hundredth
	// of the time (25,000 said). A list knows which are listed; the window asks (listSaid).
	ofM, mArgs := s("m.profile")
	said := `SELECT m.state, m.value = 'true', group_concat('?' || m.hash || char(1) || m.profile, char(0))
		FROM extra_marks m WHERE ` + ofM + ` AND m.copy = '' AND m.state >= '` + memberState + `' AND m.state < '` + strings.TrimSuffix(memberState, ":") + `;'`
	mArgs = slices.Clone(mArgs)
	if only != nil {
		states := make([]string, len(only))
		for i, id := range only {
			states[i] = memberState + id
		}
		named, _ := json.Marshal(states)
		said += ` AND m.state IN (SELECT value FROM json_each(?))`
		mArgs = append(mArgs, string(named))
	}
	if where != "" {
		said += ` AND m.hash IN (SELECT p.hash FROM library_photos p WHERE ` + ofP + where + `)`
		mArgs = append(append(mArgs, pArgs...), args...)
	}
	rows, err = q.QueryContext(ctx, said+` GROUP BY 1, 2`, mArgs...)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var state, runs string
		var in bool
		if err := rows.Scan(&state, &in, &runs); err != nil {
			return a, err
		}
		id := strings.TrimPrefix(state, memberState)
		each(runs, func(k Key, _ bool) { a.said[k] = append(a.said[k], member{id, in}) })
	}
	return a, rows.Err()
}

// listSaid finds which of the photos said to be in albums of the libraries
// of s, of the album id alone when there is one, a list has: all but those in
// the Trash, deleted, or a Live Photo's video.
func (c *Catalog) listSaid(a shelfAlbums, s scope, id string) error {
	of, args := s("m.profile")
	if id != "" {
		of, args = of+` AND m.state = ?`, append(slices.Clone(args), memberState+id)
	}
	var runs string
	err := c.db.QueryRow(`SELECT COALESCE(group_concat(m.hash || char(1) || m.profile, char(0)), '')
		FROM extra_marks m JOIN library_photos p ON p.hash = m.hash AND p.profile = m.profile
		WHERE `+of+` AND m.copy = '' AND m.state >= '`+memberState+`' AND m.state < '`+strings.TrimSuffix(memberState, ":")+`;'
		AND NOT (NOT `+away+` AND `+c.still("p")+`)`, args...).Scan(&runs)
	unlisted := map[Key]bool{}
	for run := range strings.SplitSeq(runs, "\x00") {
		if hash, profile, ok := strings.Cut(run, "\x01"); ok {
			unlisted[Key{hash, profile}] = true
		}
	}
	for k := range a.said {
		if _, known := a.listed[k]; !known {
			a.listed[k] = !unlisted[k]
		}
	}
	return err
}

// names are the albums there are, by id with their names: each said and not
// gone, and each an import made while one of its photos is listed.
func (a shelfAlbums) names() map[string]string {
	names := maps.Clone(a.named)
	for id := range a.there {
		if _, said := names[id]; !said && !a.gone[id] {
			names[id] = a.folders[id]
		}
	}
	return names
}

// of are the albums the photo k is in, by their ids in order: those an import
// filed it in, then as said since (as markIn's value has them, in one row).
func (a shelfAlbums) of(k Key) []string {
	said := a.said[k]
	if len(said) == 0 && len(a.gone) == 0 && len(a.imported[k]) < 2 {
		return a.imported[k] // most: nothing to change, nothing to order
	}
	ids := slices.Clone(a.imported[k])
	for _, m := range said {
		if was := slices.Index(ids, m.album); m.in && was < 0 {
			ids = append(ids, m.album)
		} else if !m.in && was >= 0 {
			ids = slices.Delete(ids, was, was+1)
		}
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return a.gone[id] })
	slices.Sort(ids)
	return ids
}

// AlbumCount is an album as the window lists it: the account and folder an
// import made it of, none for a phone's; the photos of the libraries shown, a
// photo two libraries have once.
type AlbumCount struct {
	ID, Account, Name, Folder string
	Count                     int
}

// AlbumsByOwner lists the albums of the libraries not hidden, by name, then
// account.
func (c *Catalog) AlbumsByOwner(hidden []string) ([]AlbumCount, error) {
	shown := notHidden(hidden)
	a, err := c.albumsIn(c.db, shown, nil, "")
	if err == nil {
		err = c.listSaid(a, shown, "")
	}
	if err != nil {
		return nil, err
	}
	in := map[string]map[string]bool{}
	for k, listed := range a.listed {
		for _, id := range a.of(k) {
			if listed {
				if in[id] == nil {
					in[id] = map[string]bool{}
				}
				in[id][k.Hash] = true
			}
		}
	}
	out := []AlbumCount{}
	for id, name := range a.names() {
		out = append(out, AlbumCount{id, a.accounts[id], name, a.folders[id], len(in[id])})
	}
	slices.SortFunc(out, func(x, y AlbumCount) int {
		return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.Account, y.Account), cmp.Compare(x.ID, y.ID))
	})
	return out, nil
}

// InAlbum are the photos of the album id the window shows: none, of an album
// not there.
func (c *Catalog) InAlbum(id string, hidden []string) ([]Key, error) {
	shown := notHidden(hidden)
	a, err := c.albumsIn(c.db, shown, []string{id}, "")
	if err == nil {
		err = c.listSaid(a, shown, id)
	}
	keys := []Key{}
	for k, listed := range a.listed {
		if listed && slices.Contains(a.of(k), id) {
			keys = append(keys, k)
		}
	}
	return keys, err
}

// AlbumsOf are the names of the albums the photo k is in.
func (c *Catalog) AlbumsOf(k Key) ([]string, error) {
	a, err := c.albumsIn(c.db, ofProfile(k.Profile), nil, ` AND p.hash = ?`, k.Hash)
	names := []string{}
	for _, id := range a.of(k) {
		names = append(names, cmp.Or(a.named[id], a.folders[id]))
	}
	slices.Sort(names)
	return names, err
}

// applyAlbums applies the records an install says, by rules 2 and 4 of
// marks: those without a time first, which only make an album not known. It
// answers the albums named, as read before, and those there are now; it keeps
// the records refused in BadAlbums.
func (a *MarkAnswer) applyAlbums(c *Catalog, tx *sql.Tx, profile, install string, records []AlbumRecord, members []string, then time.Time) (shelf shelfAlbums, albums map[string]string, err error) {
	named := slices.Clone(members)
	for _, r := range records {
		named = append(named, r.Album)
	}
	if shelf, err = c.albumsIn(tx, ofProfile(profile), named, ""); err != nil {
		return shelf, nil, err
	}
	albums = shelf.names()
	read, err := tx.Prepare(`SELECT gone, at, install, n FROM albums WHERE profile = ? AND id = ?`)
	if err != nil {
		return shelf, nil, err
	}
	write, err := tx.Prepare(`INSERT INTO albums (id, profile, name, gone, at, install, n, seq)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, (SELECT last FROM mark_seqs WHERE profile = ?2))
		ON CONFLICT DO UPDATE SET name = iif(excluded.gone, name, excluded.name), gone = excluded.gone,
		  at = excluded.at, install = excluded.install, n = excluded.n, seq = excluded.seq`)
	if err != nil {
		return shelf, nil, err
	}
	for _, timed := range []bool{false, true} {
		for _, r := range records {
			if (r.Ago != nil) != timed {
				continue
			}
			var name string
			if r.Name != nil {
				name = strings.TrimSpace(*r.Name)
			}
			if !isAlbumID(r.Album) || r.Name != nil && (name == "" || len(name) > maxAlbumName) {
				if !slices.Contains(a.BadAlbums, r.Album) {
					a.BadAlbums = append(a.BadAlbums, r.Album)
				}
				continue
			}
			var gone bool
			var at, n int64
			var by string
			switch err := read.QueryRow(profile, r.Album).Scan(&gone, &at, &by, &n); {
			case errors.Is(err, sql.ErrNoRows):
			case err != nil:
				return shelf, nil, err
			}
			_, known := albums[r.Album]
			is := mark{install: install, n: r.N}
			if timed {
				is.at = max(1, then.UnixMilli()-max(0, *r.Ago))
			}
			switch {
			case gone, !r.Gone && r.Name == nil:
				continue
			case r.Gone:
				// Over everything, whenever it was.
			case install == by && r.N <= n:
				continue
			case !timed && known:
				continue
			case timed && is.at < at && at <= time.Now().UnixMilli():
				continue
			}
			if !timed {
				is.install, is.n = by, n
			}
			if _, err := tx.Exec(`INSERT INTO mark_seqs VALUES (?, 1) ON CONFLICT DO UPDATE SET last = last + 1`, profile); err != nil {
				return shelf, nil, err
			}
			if _, err := write.Exec(r.Album, profile, name, r.Gone, is.at, is.install, is.n); err != nil {
				return shelf, nil, err
			}
			if r.Gone {
				delete(albums, r.Album)
			} else if !known {
				albums[r.Album] = name
			}
		}
	}
	// One refused is not told gone: the phone would drop it.
	for _, r := range records {
		if _, there := albums[r.Album]; !there && !slices.Contains(a.BadAlbums, r.Album) {
			a.goneAlbum(r.Album)
		}
	}
	return shelf, albums, nil
}

// goneAlbum answers that the album id is gone, or was never made.
func (a *MarkAnswer) goneAlbum(id string) {
	if !slices.Contains(a.GoneAlbums, id) {
		a.GoneAlbums = append(a.GoneAlbums, id)
	}
}
