// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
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

// querier is a catalog, or a write to it.
type querier interface {
	Query(string, ...any) (*sql.Rows, error)
}

// importedIDs are the ids of the albums the imports made of each folder in
// profile's library: one for each account that brought it, one of no account
// when none did.
func importedIDs(db querier, profile string) (func(folder string) []string, error) {
	accounts := map[string][]string{}
	rows, err := db.Query(`SELECT album, account FROM album_owners WHERE profile = ?`, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var folder, account string
		if err := rows.Scan(&folder, &account); err != nil {
			return nil, err
		}
		accounts[folder] = append(accounts[folder], account)
	}
	return func(folder string) []string {
		by := accounts[folder]
		if by == nil {
			by = []string{""}
		}
		ids := make([]string, len(by))
		for i, account := range by {
			ids[i] = importedAlbumID(account, folder)
		}
		return ids
	}, rows.Err()
}

// shelfAlbums are the albums of a library as its list reads them.
type shelfAlbums struct {
	folders  map[string]string   // an import's, by id
	imported map[int64][]string  // by photo id, as the imports filed them
	said     map[string][]member // by hash, as said since
	named    map[string]string   // a name said, by id
	gone     map[string]bool
}

// albumsIn are the albums of profile's library, those an import filed the
// photos where says in, all with no where; where is of library_photos, its
// arguments from the second. Read as the imports' alone were, without the
// photos: joined to them, it took six times as long (25,000 in 2,000 albums).
func (c *Catalog) albumsIn(profile, where string, args ...any) (a shelfAlbums, err error) {
	a = shelfAlbums{map[string]string{}, map[int64][]string{}, map[string][]member{}, map[string]string{}, map[string]bool{}}
	ids, err := importedIDs(c.db, profile)
	if err != nil {
		return a, err
	}
	query := `SELECT album, group_concat(photo) FROM album_members`
	if where != "" {
		query += ` WHERE photo IN (SELECT id FROM library_photos WHERE profile = ? AND ` + where + `)`
		args = append([]any{profile}, args...)
	}
	rows, err := c.db.Query(query+` GROUP BY album`, args...)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var folder, photos string
		if err := rows.Scan(&folder, &photos); err != nil {
			return a, err
		}
		its := ids(folder)
		for _, id := range its {
			a.folders[id] = folder
		}
		for one := range strings.SplitSeq(photos, ",") {
			photo, err := strconv.ParseInt(one, 10, 64)
			if err != nil {
				return a, err
			}
			a.imported[photo] = append(a.imported[photo], its...)
		}
	}
	if err := rows.Err(); err != nil {
		return a, err
	}
	// Not where nothing can be written: those catalogs may lack them, and
	// nothing was said there.
	for _, table := range []string{"albums", "extra_marks"} {
		if kept, err := hasTable(c.db, table); err != nil || !kept {
			return a, err
		}
	}
	rows, err = c.db.Query(`SELECT id, name, gone FROM albums WHERE profile = ?`, profile)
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
	// A row for each album, in and out: one for each photo takes as long as the photos.
	said := `SELECT state, value = 'true', group_concat(hash) FROM extra_marks
		WHERE profile = ?1 AND copy = '' AND state >= '` + memberState + `' AND state < '` + strings.TrimSuffix(memberState, ":") + `;'`
	if where != "" {
		said += ` AND hash IN (SELECT hash FROM library_photos WHERE profile = ?1 AND ` + where + `)`
	} else {
		args = []any{profile}
	}
	rows, err = c.db.Query(said+` GROUP BY 1, 2`, args...)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var state, hashes string
		var in bool
		if err := rows.Scan(&state, &in, &hashes); err != nil {
			return a, err
		}
		id := strings.TrimPrefix(state, memberState)
		for hash := range strings.SplitSeq(hashes, ",") {
			a.said[hash] = append(a.said[hash], member{id, in})
		}
	}
	return a, rows.Err()
}

// member is a photo said to be in an album, or out of it.
type member struct {
	album string
	in    bool
}

// of are the albums the photo p is in, by their ids in order.
func (a shelfAlbums) of(p listed) []string {
	ids := slices.Clone(a.imported[p.id])
	for _, m := range a.said[p.Hash] {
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

// applyAlbums applies the records an install says, by rules 2 and 4 of
// marks: those without a time first, which only make an album not known. It
// answers the albums there are now, each with its folder when an import
// made it, and keeps the records refused in BadAlbums.
func (a *MarkAnswer) applyAlbums(tx *sql.Tx, profile, install string, records []AlbumRecord, then time.Time) (albums map[string]sql.NullString, err error) {
	// Those whose photos are all in the Trash, or deleted, are in no list until one is back.
	ids, err := importedIDs(tx, profile)
	if err != nil {
		return nil, err
	}
	folders, err := texts(tx.Query(`SELECT DISTINCT m.album FROM album_members m JOIN library_photos p ON p.id = m.photo WHERE p.profile = ? AND NOT `+away, profile))
	if err != nil {
		return nil, err
	}
	albums = map[string]sql.NullString{}
	for _, folder := range folders {
		for _, id := range ids(folder) {
			albums[id] = sql.NullString{String: folder, Valid: true}
		}
	}
	rows, err := tx.Query(`SELECT id, gone FROM albums WHERE profile = ?`, profile)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var gone bool
		if err := rows.Scan(&id, &gone); err != nil {
			rows.Close()
			return nil, err
		}
		if gone {
			delete(albums, id)
		} else if _, ok := albums[id]; !ok {
			albums[id] = sql.NullString{}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	read, err := tx.Prepare(`SELECT gone, at, install, n FROM albums WHERE profile = ? AND id = ?`)
	if err != nil {
		return nil, err
	}
	write, err := tx.Prepare(`INSERT INTO albums (id, profile, name, gone, at, install, n, seq)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, (SELECT last FROM mark_seqs WHERE profile = ?2))
		ON CONFLICT DO UPDATE SET name = iif(excluded.gone, name, excluded.name), gone = excluded.gone,
		  at = excluded.at, install = excluded.install, n = excluded.n, seq = excluded.seq`)
	if err != nil {
		return nil, err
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
				return nil, err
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
				return nil, err
			}
			if _, err := write.Exec(r.Album, profile, name, r.Gone, is.at, is.install, is.n); err != nil {
				return nil, err
			}
			if r.Gone {
				delete(albums, r.Album)
			} else if !known {
				albums[r.Album] = sql.NullString{}
			}
		}
	}
	for _, r := range records {
		if _, there := albums[r.Album]; !there && isAlbumID(r.Album) {
			a.goneAlbum(r.Album)
		}
	}
	return albums, nil
}

// goneAlbum answers that the album id is gone, or was never made.
func (a *MarkAnswer) goneAlbum(id string) {
	if !slices.Contains(a.GoneAlbums, id) {
		a.GoneAlbums = append(a.GoneAlbums, id)
	}
}
