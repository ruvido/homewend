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
// indexes read the members said in order, without the rows (half the time at
// 25,000), and the few photos no list has without the many (listSaid).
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
CREATE INDEX photos_away ON library_photos(profile, hash) WHERE ` + away + `;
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

// listed is the SQL that says the photo t is in the lists: not in the Trash,
// not deleted, not a Live Photo's video.
func (c *Catalog) listed(t string) string { return `NOT ` + away + ` AND ` + c.still(t) }

// importedBy reads which accounts brought each folder of the libraries of s:
// idsOf names the albums the imports made of a library's folder, one for
// each account or one of none, and keeps their folders and accounts.
func (a *shelfAlbums) importedBy(q querier, s scope) (idsOf func(profile, folder string) []string, accounts map[[2]string][]string, err error) {
	of, args := s("profile")
	accounts = map[[2]string][]string{}
	rows, err := q.QueryContext(context.Background(), `SELECT profile, album, account FROM album_owners WHERE `+of, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var profile, folder, account string
		if err := rows.Scan(&profile, &folder, &account); err != nil {
			return nil, nil, err
		}
		accounts[[2]string{profile, folder}] = append(accounts[[2]string{profile, folder}], account)
	}
	made := map[[2]string][]string{}
	return func(profile, folder string) []string {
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
	}, accounts, rows.Err()
}

// albumsIn reads the albums of the libraries of s, those of only alone when
// there are some, with the photos where says of library_photos p, its
// arguments after the scope's.
func (c *Catalog) albumsIn(q querier, s scope, only []string, where string, args ...any) (a shelfAlbums, err error) {
	a = shelfAlbums{map[string]string{}, map[string]string{}, map[string]bool{}, map[Key][]string{}, map[Key][]member{}, map[Key]bool{}, map[string]string{}, map[string]bool{}}
	idsOf, accounts, err := a.importedBy(q, s)
	if err != nil {
		return a, err
	}
	var folders []string
	if only != nil {
		folders = []string{} // none named is none read
		// Of the folders, those whose ids were named: an id says its folder to none.
		for key, by := range accounts {
			for _, account := range by {
				if slices.Contains(only, importedAlbumID(account, key[1])) {
					folders = append(folders, key[1])
				}
			}
		}
		all, err := texts(q.QueryContext(context.Background(), `SELECT DISTINCT album FROM album_members`))
		if err != nil {
			return a, err
		}
		for _, folder := range all {
			if slices.Contains(only, importedAlbumID("", folder)) {
				folders = append(folders, folder)
			}
		}
	}
	if err := c.readImported(q, s, &a, idsOf, folders, where, args...); err != nil {
		return a, err
	}
	return a, c.readSaid(q, s, &a, only, where, args...)
}

// runs reads photos as group_concat wrote them: a run each between \x00, of
// a byte of its own, the hash, \x01 and the profile. A row for each photo
// takes as long as the photos.
func runs(all string, do func(k Key, flag byte, rest string)) {
	if all == "" {
		return
	}
	for run := range strings.SplitSeq(all, "\x00") {
		hash, profile, _ := strings.Cut(run[1:], "\x01")
		profile, rest, _ := strings.Cut(profile, "\x02")
		do(Key{hash, profile}, run[0], rest)
	}
}

// readImported reads which albums the imports filed the photos where says
// in, those of folders alone when it is not nil, and which photos are listed.
func (c *Catalog) readImported(q querier, s scope, a *shelfAlbums, idsOf func(profile, folder string) []string, folders []string, where string, args ...any) error {
	of, qArgs := s("p.profile")
	query := `SELECT m.album, group_concat(iif(` + c.listed("p") + `, '+', '-') || p.hash || char(1) || p.profile, char(0))
		FROM album_members m JOIN library_photos p ON p.id = m.photo WHERE ` + of
	qArgs = slices.Clone(qArgs)
	if folders != nil {
		named, _ := json.Marshal(folders)
		query += ` AND m.album IN (SELECT value FROM json_each(?))`
		qArgs = append(qArgs, string(named))
	}
	if where != "" {
		// Their ids first: no index finds a photo's albums, and one row each
		// is looked up only of a month's (a sixth of the time, 25,000 in 2,000).
		inScope, sArgs := s("p.profile")
		query += ` AND m.photo IN (SELECT p.id FROM library_photos p WHERE ` + inScope + where + `)`
		qArgs = append(append(qArgs, sArgs...), args...)
	}
	rows, err := q.QueryContext(context.Background(), query+` GROUP BY m.album`, qArgs...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var folder, all string
		if err := rows.Scan(&folder, &all); err != nil {
			return err
		}
		runs(all, func(k Key, flag byte, _ string) {
			ids := idsOf(k.Profile, folder)
			a.imported[k] = append(a.imported[k], ids...)
			if a.listed[k] = flag == '+'; flag == '+' {
				for _, id := range ids {
					a.there[id] = true
				}
			}
		})
	}
	return rows.Err()
}

// readSaid reads the albums' names and tombstones, and the photos said to be
// in them or out, of only alone when it is not nil, of those where says. In
// one row, in no order: grouped, it took three times as long (25,000 said).
func (c *Catalog) readSaid(q querier, s scope, a *shelfAlbums, only []string, where string, args ...any) error {
	// Not where nothing can be written: those catalogs may lack them, and
	// nothing was said there.
	for _, table := range []string{"albums", "extra_marks"} {
		if kept, err := hasTable(q, table); err != nil || !kept {
			return err
		}
	}
	ctx := context.Background()
	of, oArgs := s("profile")
	rows, err := q.QueryContext(ctx, `SELECT id, name, gone FROM albums WHERE `+of, oArgs...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		var gone bool
		if err := rows.Scan(&id, &name, &gone); err != nil {
			return err
		}
		if gone {
			a.gone[id] = true
		} else {
			a.named[id] = name
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	ofM, mArgs := s("m.profile")
	said := `SELECT COALESCE(group_concat(iif(m.value = 'true', '+', '-') || m.hash || char(1) || m.profile || char(2) || substr(m.state, ` +
		strconv.Itoa(len(memberState)+1) + `), char(0)), '') FROM extra_marks m WHERE ` + ofM + ` AND m.copy = '' AND ` + saidMembers("m")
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
		ofP, pArgs := s("p.profile")
		said += ` AND m.hash IN (SELECT p.hash FROM library_photos p WHERE ` + ofP + where + `)`
		mArgs = append(append(mArgs, pArgs...), args...)
	}
	var all string
	if err := q.QueryRowContext(ctx, said, mArgs...).Scan(&all); err != nil {
		return err
	}
	runs(all, func(k Key, flag byte, id string) { a.said[k] = append(a.said[k], member{id, flag == '+'}) })
	return nil
}

// listSaid finds which of the photos said to be in albums of the libraries
// of s a list has: those no import filed, all but the ones in the Trash,
// deleted, or a Live Photo's video. Those few are read by their indexes, not
// the many: one looked up for each said took four times as long (25,000), all
// the photos read once twice as long (100,000). A photo forgotten
// takes its marks with it (extra_mark_forgotten), so each said is there.
func (c *Catalog) listSaid(a shelfAlbums, s scope) error {
	if len(a.said) == 0 {
		return nil
	}
	of, args := s("p.profile")
	query := `SELECT p.hash || char(1) || p.profile AS run FROM library_photos p INDEXED BY photos_away WHERE ` + of + ` AND ` + away
	if c.lives {
		query += ` UNION ALL SELECT p.hash || char(1) || p.profile FROM library_photos p INDEXED BY photos_paired WHERE ` + of + ` AND p.live = ''`
		args = slices.Concat(args, args)
	}
	var all string
	err := c.db.QueryRow(`SELECT COALESCE(group_concat('-' || run, char(0)), '') FROM (`+query+`)`, args...).Scan(&all)
	unlisted := map[Key]bool{}
	runs(all, func(k Key, _ byte, _ string) { unlisted[k] = true })
	for k := range a.said {
		if _, known := a.listed[k]; !known {
			a.listed[k] = !unlisted[k]
		}
	}
	return err
}

// saidMembers is the SQL of the rows of extra_marks t that put a photo in an
// album or take it out.
func saidMembers(t string) string {
	return t + `.state >= '` + memberState + `' AND ` + t + `.state < '` + strings.TrimSuffix(memberState, ":") + `;'`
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
// account. The imports' are counted in SQL, a photo two libraries have once;
// what was said moves the counts, of the photos said alone: read with every
// member, the albums took three times as long (25,000 said, 25,000 filed).
func (c *Catalog) AlbumsByOwner(hidden []string) ([]AlbumCount, error) {
	shown := notHidden(hidden)
	a := shelfAlbums{map[string]string{}, map[string]string{}, map[string]bool{}, map[Key][]string{}, map[Key][]member{}, map[Key]bool{}, map[string]string{}, map[string]bool{}}
	idsOf, _, err := a.importedBy(c.db, shown)
	if err != nil {
		return nil, err
	}
	of, args := shown("p.profile")
	rows, err := c.db.Query(`SELECT m.album, group_concat(DISTINCT p.profile), COUNT(DISTINCT p.hash)
		FROM album_members m JOIN library_photos p ON p.id = m.photo WHERE `+of+` AND `+c.listed("p")+` GROUP BY m.album`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	count := map[string]int{}
	for rows.Next() {
		var folder, profiles string
		var n int
		if err := rows.Scan(&folder, &profiles, &n); err != nil {
			return nil, err
		}
		for profile := range strings.SplitSeq(profiles, ",") {
			for _, id := range idsOf(profile, folder) {
				count[id], a.there[id] = n, true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := c.readSaid(c.db, shown, &a, nil, ""); err != nil {
		return nil, err
	}
	// The members filed in the imports' albums said of: what was said moves.
	var folders []string
	for _, said := range a.said {
		for _, m := range said {
			if folder, imported := a.folders[m.album]; imported && !slices.Contains(folders, folder) {
				folders = append(folders, folder)
			}
		}
	}
	if len(folders) > 0 {
		if err := c.readImported(c.db, shown, &a, idsOf, folders, ""); err != nil {
			return nil, err
		}
	}
	if err := c.listSaid(a, shown); err != nil {
		return nil, err
	}
	for k := range a.said {
		if !a.listed[k] {
			continue
		}
		filed, now := a.imported[k], a.of(k)
		for _, id := range now {
			if !slices.Contains(filed, id) {
				count[id]++
			}
		}
		for _, id := range filed {
			if !slices.Contains(now, id) {
				count[id]--
			}
		}
	}
	out := []AlbumCount{}
	for id, name := range a.names() {
		out = append(out, AlbumCount{id, a.accounts[id], name, a.folders[id], count[id]})
	}
	slices.SortFunc(out, func(x, y AlbumCount) int {
		return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.Account, y.Account), cmp.Compare(x.ID, y.ID))
	})
	return out, nil
}

// InAlbum are the photos of the album id: none, of an album not there. Some
// may be in the Trash, which a page leaves out.
func (c *Catalog) InAlbum(id string, hidden []string) ([]Key, error) {
	a, err := c.albumsIn(c.db, notHidden(hidden), []string{id}, "")
	keys := []Key{}
	for k := range a.imported {
		if slices.Contains(a.of(k), id) {
			keys = append(keys, k)
		}
	}
	for k := range a.said {
		if _, filed := a.imported[k]; !filed && slices.Contains(a.of(k), id) {
			keys = append(keys, k)
		}
	}
	return keys, err
}

// AlbumsOf are the names of the albums the photo k is in.
func (c *Catalog) AlbumsOf(k Key) ([]string, error) {
	a, err := c.albumsIn(c.db, ofProfile(k.Profile), nil, ` AND p.hash = ?`, k.Hash)
	// This photo listed or not, its imports' albums are there.
	for _, id := range a.imported[k] {
		a.there[id] = true
	}
	all, names := a.names(), []string{}
	for _, id := range a.of(k) {
		if name, there := all[id]; there {
			names = append(names, name)
		}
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
