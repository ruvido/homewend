// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"encoding/json"
	"strings"
)

// A Live Photo is a still and the few seconds of video taken with it: an
// iPhone's IMG_1.HEIC and IMG_1.MOV, filed side by side, the video on its
// photo's clock (ofLivePhoto). The library shows it as one photo, the
// still, and what is done to it is done to both. Two files are one when
// they have one name in one folder of one library, come from a camera, are
// in the same state and were taken within a minute. A chat's photo and
// video of one name are two: Signal names both by the second they were
// sent. Two cameras' IMG_1 a month apart are two photos; so are the two of
// a pair one of which an older program archived alone.
//
// The pair is kept in the catalog, in the column live of both rows: the
// still's id. The catalog's own triggers keep it, whoever writes: a list
// or a count reads it and pairs nothing (100,000 photos, half of them Live,
// as an iPhone's library is: pairing them for each request took 0.7 s,
// 28/11).

// liveVideos and liveStills end the names of a Live Photo's two files.
var (
	liveVideos = []string{"MOV", "mov", "MP4", "mp4"}
	liveStills = []string{"HEIC", "heic", "JPG", "jpg", "JPEG", "jpeg"}
)

// liveSchema keeps the pairs, and pairs those already there once. An older
// program reads and writes the catalog as before, and shows the video as a
// photo of its own; the triggers keep the pairs of what it writes. The files
// of one name are found by an index of the paths without their extension.
var liveSchema = func() string {
	// The path of the row t without its extension ("ron/2024/05/IMG_1."),
	// as photos_by_name has it, and its extension.
	name := func(t string) string { return `rtrim(` + t + `.path, replace(` + t + `.path, '.', ''))` }
	ext := func(t string) string { return `substr(` + t + `.path, length(` + name(t) + `) + 1)` }
	in := func(exts []string) string { return `('` + strings.Join(exts, `', '`) + `')` }
	camera := in([]string{string(OriginCamera), string(OriginOther)})
	// The id of the still the video being updated is one with: SQLite takes
	// no alias for it in a trigger, so it is library_photos.
	v := "library_photos"
	stillOf := `SELECT s.id FROM library_photos s WHERE ` + name("s") + ` = ` + name(v) + ` AND ` + ext("s") + ` IN ` + in(liveStills) + `
      AND s.profile = ` + v + `.profile AND s.out = ` + v + `.out AND s.trashed = ` + v + `.trashed AND s.archived = ` + v + `.archived
      AND s.origin IN ` + camera + ` AND abs(COALESCE(s.taken, 0) - COALESCE(` + v + `.taken, 0)) <= 60 AND (s.taken IS NULL) = (` + v + `.taken IS NULL)
      ORDER BY s.id LIMIT 1`
	// Pairs the files of the name of the row r: each video takes the id of
	// a still it is one with, and the still its own. Always by name: "+live"
	// keeps SQLite from walking every pair instead.
	pair := func(r string) string {
		of := name("library_photos") + ` = ` + name(r)
		return `
  UPDATE library_photos SET live = NULL WHERE ` + of + ` AND +live IS NOT NULL;
  UPDATE library_photos SET live = (` + stillOf + `)
    WHERE ` + of + ` AND ` + ext(v) + ` IN ` + in(liveVideos) + ` AND origin IN ` + camera + `;
  UPDATE library_photos SET live = id WHERE ` + of + ` AND id IN (SELECT live FROM library_photos WHERE ` + of + `);`
	}
	// A file come in pairs by its name; one whose state changed, or gone,
	// leaves its pair and pairs again. A move keeps the pair, which names
	// ids: the two move together, as a date given or the Trash moves them.
	// Only a file with another of its name, looked for in the index: the
	// pairing's writes cost a millisecond for each photo put in (28/11).
	candidate := func(r string) string {
		return ext(r) + ` IN ` + in(append(liveVideos, liveStills...)) + ` AND ` + r + `.origin IN ` + camera +
			` AND EXISTS (SELECT 1 FROM library_photos WHERE ` + name("library_photos") + ` = ` + name(r) + ` AND id <> ` + r + `.id)`
	}
	const leave = `
  UPDATE library_photos SET live = NULL WHERE live IN (OLD.id, OLD.live);`
	return `
ALTER TABLE library_photos ADD COLUMN live INTEGER;
CREATE INDEX photos_by_live ON library_photos(live) WHERE live IS NOT NULL;
CREATE INDEX photos_by_name ON library_photos(` + strings.ReplaceAll(name("x"), "x.", "") + `);
CREATE TRIGGER live_added AFTER INSERT ON library_photos WHEN ` + candidate("NEW") + ` BEGIN` + pair("NEW") + `
END;
CREATE TRIGGER live_changed AFTER UPDATE OF out, trashed, archived ON library_photos
WHEN (OLD.out, OLD.trashed, OLD.archived) IS NOT (NEW.out, NEW.trashed, NEW.archived) AND (OLD.live IS NOT NULL OR ` + candidate("NEW") + `) BEGIN` + leave + pair("NEW") + `
END;
CREATE TRIGGER live_forgotten AFTER DELETE ON library_photos WHEN OLD.live IS NOT NULL BEGIN` + leave + pair("OLD") + `
END;
UPDATE library_photos SET live = (` + stillOf + `)
  WHERE ` + ext(v) + ` IN ` + in(liveVideos) + ` AND origin IN ` + camera + `;
UPDATE library_photos SET live = id WHERE id IN (SELECT live FROM library_photos WHERE live IS NOT NULL);
`
}()

// still is the SQL that a row of the table t is no Live Photo's video, which
// no list or count has; in a catalog where the pairs could not be kept (on a
// share an older program left behind, read only), every row.
func (c *Catalog) still(t string) string {
	if !c.lives {
		return `1`
	}
	return `(` + t + `.live IS NULL OR ` + t + `.live = ` + t + `.id)`
}

// liveOf is the SQL of the video's hash of the row of library_photos, if it
// is a Live Photo's still, and "" if not.
func (c *Catalog) liveOf() string {
	if !c.lives {
		return `''`
	}
	return `CASE WHEN live = id THEN COALESCE((SELECT v.hash FROM library_photos v INDEXED BY photos_by_live
		WHERE v.live = library_photos.id AND v.id <> v.live ORDER BY v.id LIMIT 1), '') ELSE '' END`
}

// LiveVideos are the videos of the library's Live Photos, which no list has.
func (c *Catalog) LiveVideos() (map[Key]bool, error) {
	videos := map[Key]bool{}
	if !c.lives {
		return videos, nil
	}
	rows, err := c.db.Query(`SELECT hash, profile FROM library_photos INDEXED BY photos_by_live WHERE live IS NOT NULL AND live <> id`)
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
	rows, err := c.db.Query(`SELECT s.hash, s.profile, v.hash FROM library_photos s
		JOIN library_photos v INDEXED BY photos_by_live ON v.live = s.id AND v.id <> s.id
		WHERE (s.hash, s.profile) IN (SELECT value ->> 'hash', value ->> 'profile' FROM json_each(?)) AND s.live = s.id`, string(list))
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
