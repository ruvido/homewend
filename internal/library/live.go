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
// they come in with one name in one folder of one library, from a camera,
// in the same state and taken within a minute; one still has one video. A
// chat's photo and video of one name are two: Signal names both by the
// second they were sent. Two cameras' IMG_1 a month apart are two photos.
//
// The pair is kept in the catalog, in the column live: the still's holds
// its video's hash, the video's "". It is made by the catalog's own
// triggers when a file comes in, whoever puts it there, and kept wherever
// the two go and whatever is done to them, until one is deleted: a list or a
// count reads it and pairs nothing (100,000 photos, half of them Live, as
// an iPhone's library is: pairing them for each request took 0.7 s, 28/11).

// liveVideos and liveStills end the names of a Live Photo's two files: a
// still is a photo of a Live Photo or an edited copy's original
// (stillExts), but a screenshot, a PNG, has no video.
var (
	liveVideos = []string{"MOV", "mov", "MP4", "mp4"}
	liveStills = func() (exts []string) {
		for _, e := range stillExts {
			if !strings.EqualFold(e, ".png") {
				exts = append(exts, e[1:])
			}
		}
		return exts
	}()
)

// liveSchema keeps the pairs, and pairs those already there once. An older
// program reads and writes the catalog as before, and shows the video as a
// photo of its own; the triggers pair what it puts in. The files of one name
// are found by an index of the paths without their extension.
var liveSchema = func() string {
	// The path of the row t without its extension ("ron/2024/05/IMG_1."),
	// as photos_by_name has it, and its extension.
	name := func(t string) string { return `rtrim(` + t + `.path, replace(` + t + `.path, '.', ''))` }
	ext := func(t string) string { return `substr(` + t + `.path, length(` + name(t) + `) + 1)` }
	in := func(exts []string) string { return `('` + strings.Join(exts, `', '`) + `')` }
	camera := in([]string{string(OriginCamera), string(OriginOther)})
	// Whether the still s and the video v, neither of them paired, are one.
	one := func(s, v string) string {
		return name(s) + ` = ` + name(v) + ` AND ` + ext(s) + ` IN ` + in(liveStills) + ` AND ` + ext(v) + ` IN ` + in(liveVideos) + `
      AND ` + s + `.live IS NULL AND ` + v + `.live IS NULL
      AND ` + s + `.profile = ` + v + `.profile AND ` + s + `.out = ` + v + `.out AND ` + s + `.trashed = ` + v + `.trashed AND ` + s + `.archived = ` + v + `.archived
      AND ` + s + `.origin IN ` + camera + ` AND ` + v + `.origin IN ` + camera + `
      AND abs(COALESCE(` + s + `.taken, 0) - COALESCE(` + v + `.taken, 0)) <= 60 AND (` + s + `.taken IS NULL) = (` + v + `.taken IS NULL)`
	}
	// The row r of library_photos, a still, takes the first video it is one
	// with, which is marked a video.
	paired := func(r string) string {
		return `
  UPDATE library_photos SET live = '' WHERE live IS NULL AND (hash, profile) = (SELECT live, profile FROM library_photos WHERE id = ` + r + `.id);`
	}
	firstVideo := func(s string) string {
		return `SELECT v.hash FROM library_photos v WHERE ` + one(s, "v") + ` ORDER BY v.id LIMIT 1`
	}
	of := func(r string, exts []string) string {
		return ext(r) + ` IN ` + in(exts) + ` AND ` + r + `.origin IN ` + camera
	}
	return `
ALTER TABLE library_photos ADD COLUMN live TEXT;
CREATE INDEX photos_by_live ON library_photos(live) WHERE live IS NOT NULL;
CREATE INDEX photos_by_name ON library_photos(` + strings.ReplaceAll(name("x"), "x.", "") + `);
-- A video come in: the first still of its name with none takes it.
CREATE TRIGGER live_video_added AFTER INSERT ON library_photos WHEN ` + of("NEW", liveVideos) + ` BEGIN
  UPDATE library_photos SET live = NEW.hash WHERE id = (SELECT s.id FROM library_photos s WHERE ` + one("s", "NEW") + ` ORDER BY s.id LIMIT 1);
  UPDATE library_photos SET live = '' WHERE id = NEW.id AND EXISTS (SELECT 1 FROM library_photos WHERE live = NEW.hash AND profile = NEW.profile);
END;
-- A still come in: it takes the first video of its name with no still.
CREATE TRIGGER live_still_added AFTER INSERT ON library_photos WHEN ` + of("NEW", liveStills) + ` BEGIN
  UPDATE library_photos SET live = (` + firstVideo("library_photos") + `) WHERE id = NEW.id;` + paired("NEW") + `
END;
-- One of a pair deleted: the other is alone, as it came.
CREATE TRIGGER live_forgotten AFTER DELETE ON library_photos WHEN OLD.live IS NOT NULL BEGIN
  UPDATE library_photos SET live = NULL WHERE profile = OLD.profile AND (OLD.live = '' AND live = OLD.hash OR OLD.live <> '' AND hash = OLD.live);
END;
UPDATE library_photos SET live = NULL;
UPDATE library_photos SET live = (` + firstVideo("library_photos") + `) WHERE ` + of("library_photos", liveStills) + `;
-- Two stills that took one video (IMG_1.HEIC, IMG_1.JPG): the first keeps it.
UPDATE library_photos SET live = NULL WHERE live IS NOT NULL
  AND id > (SELECT min(x.id) FROM library_photos x WHERE x.live = library_photos.live AND x.profile = library_photos.profile);
UPDATE library_photos SET live = '' WHERE (hash, profile) IN (SELECT live, profile FROM library_photos WHERE live IS NOT NULL);
`
}()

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
	rows, err := c.db.Query(`SELECT hash, profile FROM library_photos INDEXED BY photos_by_live WHERE live = ''`)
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
