// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"
)

// A Live Photo is a still and the few seconds of video taken with it: an
// iPhone's IMG_1.HEIC and IMG_1.MOV, filed side by side, the video on its
// photo's clock (ofLivePhoto). The library shows it as one photo, the
// still, and what is done to it is done to both. Two files are one when
// they come in with one name in one folder of one library, from a camera,
// in the same state and taken within a minute; one still has one video. A
// chat's photo and video of one name are two: Signal names both by the
// second they were sent. Two cameras' IMG_1 a month apart are two photos.
//
// The pair is kept in the catalog, in the column live: the still's holds
// its video's hash, the video's "". It is made as the second of the two is
// put in (pairIn), and kept wherever the two go and whatever is done to
// them, until one is deleted: a list or a count reads it and pairs nothing
// (100,000 photos, half of them Live, as an iPhone's library is: pairing
// them for each request took 0.7 s, 28/11). An older program puts photos
// in unpaired, each shown as its own.

// liveVideos and liveStills end the names of a Live Photo's two files: a
// still is a photo of a Live Photo or an edited copy's original
// (stillExts), but a screenshot, a PNG, has no video.
var (
	liveVideos = []string{".MOV", ".mov", ".MP4", ".mp4"}
	liveStills = slices.DeleteFunc(slices.Clone(stillExts), func(e string) bool { return strings.EqualFold(e, ".png") })
)

// draftLive takes away what a draft of liveSchema, version 10, left in a
// catalog: other triggers, and a column of ids. Never published, but some
// catalogs were opened with it.
const draftLive = `
DROP TRIGGER IF EXISTS live_added;
DROP TRIGGER IF EXISTS live_changed;
DROP TRIGGER IF EXISTS live_forgotten;
DROP TRIGGER IF EXISTS live_video_added;
DROP TRIGGER IF EXISTS live_still_added;
DROP INDEX IF EXISTS photos_by_live;
DROP INDEX IF EXISTS photos_by_name;
`

// liveSchema keeps the pairs; pairAll pairs those already there. One of a
// pair deleted, by whichever program, leaves the other alone, as it came.
const liveSchema = `
ALTER TABLE library_photos ADD COLUMN live TEXT;
CREATE INDEX photos_paired ON library_photos(live) WHERE live IS NOT NULL;
CREATE TRIGGER pair_forgotten AFTER DELETE ON library_photos WHEN OLD.live IS NOT NULL BEGIN
  UPDATE library_photos SET live = NULL WHERE profile = OLD.profile AND (OLD.live = '' AND live = OLD.hash OR OLD.live <> '' AND hash = OLD.live);
END;
`

// pairable is a file that may be half of a Live Photo, as the catalog has it.
type pairable struct {
	id                     int64
	hash, profile, path    string
	taken                  sql.NullInt64
	out, trashed, archived int
	origin                 Origin
}

// columns are pairable's, as scan reads them.
const pairableColumns = `id, hash, profile, path, taken, out, trashed, archived, origin`

func (p *pairable) scan(rows interface{ Scan(...any) error }) error {
	return rows.Scan(&p.id, &p.hash, &p.profile, &p.path, &p.taken, &p.out, &p.trashed, &p.archived, &p.origin)
}

// kind says whether the file is a Live Photo's still or video by its name,
// and its path without the extension; neither for one from a chat or an app.
func (p pairable) kind() (still, video bool, stem string) {
	if p.origin != OriginCamera && p.origin != OriginOther {
		return false, false, ""
	}
	ext := path.Ext(p.path)
	return slices.Contains(liveStills, ext), slices.Contains(liveVideos, ext), strings.TrimSuffix(p.path, ext)
}

// isOne is whether the still s and the video v are one.
func isOne(s, v pairable) bool {
	gap := s.taken.Int64 - v.taken.Int64
	return s.profile == v.profile && s.out == v.out && s.trashed == v.trashed && s.archived == v.archived &&
		s.taken.Valid == v.taken.Valid && gap <= 60 && gap >= -60
}

// partnersOf is the query of the files of a name with no pair, by their
// paths: a file put in asks it, and nothing else, so that putting files in
// stays as fast as before (28/11). Its paths are the most a name has,
// liveStills; fewer are "".
var partnersOf = `SELECT ` + pairableColumns + ` FROM library_photos
	WHERE profile = ? AND path IN (?` + strings.Repeat(`, ?`, len(liveStills)-1) + `) AND live IS NULL ORDER BY id`

// pairIn pairs the photo p, just put in, with the first file of its name
// with no pair that it is one with; partners is partnersOf, prepared, or
// nil.
func pairIn(tx *sql.Tx, partners *sql.Stmt, p pairable) error {
	still, video, stem := p.kind()
	others := liveStills
	switch {
	case still:
		others = liveVideos
	case !video:
		return nil
	}
	args := []any{p.profile}
	for i := range liveStills {
		at := ""
		if i < len(others) {
			at = stem + others[i]
		}
		args = append(args, at)
	}
	var rows *sql.Rows
	var err error
	if partners != nil {
		rows, err = tx.Stmt(partners).Query(args...)
	} else {
		rows, err = tx.Query(partnersOf, args...)
	}
	if err != nil {
		return err
	}
	var found []pairable
	for rows.Next() {
		var o pairable
		if err := o.scan(rows); err != nil {
			rows.Close()
			return err
		}
		found = append(found, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, o := range found {
		s, v := p, o
		if video {
			s, v = o, p
		}
		if isOne(s, v) {
			return setPair(tx, s.id, v)
		}
	}
	return nil
}

// pairRow pairs the photo k, if it is alone: one put in a library another
// way than by Put.
func pairRow(tx *sql.Tx, k Key) error {
	var p pairable
	err := p.scan(tx.QueryRow(`SELECT `+pairableColumns+` FROM library_photos WHERE hash = ? AND profile = ? AND live IS NULL`, k.Hash, k.Profile))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return pairIn(tx, nil, p)
}

// setPair makes the still s and the video v one.
func setPair(tx *sql.Tx, s int64, v pairable) error {
	if _, err := tx.Exec(`UPDATE library_photos SET live = ? WHERE id = ?`, v.hash, s); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE library_photos SET live = '' WHERE id = ?`, v.id)
	return err
}

// pairAll pairs the photos of a catalog that kept no pairs, in one reading
// of them: each video, oldest first, takes the first still of its name with
// no video that it is one with.
func pairAll(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT ` + pairableColumns + ` FROM library_photos ORDER BY id`)
	if err != nil {
		return err
	}
	stills, videos := map[string][]pairable{}, []pairable{}
	stems := map[int64]string{}
	for rows.Next() {
		var p pairable
		if err := p.scan(rows); err != nil {
			rows.Close()
			return err
		}
		switch still, video, stem := p.kind(); {
		case still:
			stills[p.profile+"\x00"+stem] = append(stills[p.profile+"\x00"+stem], p)
		case video:
			videos, stems[p.id] = append(videos, p), p.profile+"\x00"+stem
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	taken := map[int64]bool{}
	for _, v := range videos {
		for _, s := range stills[stems[v.id]] {
			if !taken[s.id] && isOne(s, v) {
				taken[s.id] = true
				if err := setPair(tx, s.id, v); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

// still is the SQL that a row of the table t is no Live Photo's video, which
// no list or count has; in a catalog where the pairs could not be kept (on a
// share an older program left behind, read only), every row.
func (c *Catalog) still(t string) string {
	if !c.lives {
		return `1`
	}
	return `(` + t + `.live IS NULL OR ` + t + `.live <> '')`
}

// liveOf is the SQL of the video's hash of the row of library_photos, if it
// is a Live Photo's still, and "" if not.
func (c *Catalog) liveOf() string {
	if !c.lives {
		return `''`
	}
	return `COALESCE(live, '')`
}

// LiveVideos are the videos of the library's Live Photos, which no list has.
func (c *Catalog) LiveVideos() (map[Key]bool, error) {
	videos := map[Key]bool{}
	if !c.lives {
		return videos, nil
	}
	rows, err := c.db.Query(`SELECT hash, profile FROM library_photos INDEXED BY photos_paired WHERE live = ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k Key
		if err := rows.Scan(&k.Hash, &k.Profile); err != nil {
			return nil, err
		}
		videos[k] = true
	}
	return videos, rows.Err()
}

// WithVideos are photos and the videos of the Live Photos among them: what is
// done to a Live Photo is done to both its files. Asked before it is done,
// while the two are in one state.
func (c *Catalog) WithVideos(photos []Key) ([]Key, error) {
	videos, err := c.videosOf(photos)
	all := photos[:len(photos):len(photos)]
	for _, k := range photos {
		if v, ok := videos[k]; ok {
			all = append(all, Key{v, k.Profile})
		}
	}
	return all, err
}

// videosOf are the videos of the Live Photos among photos, by their still.
func (c *Catalog) videosOf(photos []Key) (map[Key]string, error) {
	videos := map[Key]string{}
	if !c.lives || len(photos) == 0 {
		return videos, nil
	}
	list, _ := json.Marshal(photos)
	rows, err := c.db.Query(`SELECT hash, profile, live FROM library_photos
		WHERE (hash, profile) IN (SELECT value ->> 'hash', value ->> 'profile' FROM json_each(?)) AND live <> ''`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var still Key
		var video string
		if err := rows.Scan(&still.Hash, &still.Profile, &video); err != nil {
			return nil, err
		}
		videos[still] = video
	}
	return videos, rows.Err()
}
