// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"database/sql"
	"path"
	"slices"
	"strings"
	"sync"
)

// A Live Photo is a still and the few seconds of video taken with it: an
// iPhone's IMG_1.HEIC and IMG_1.MOV, filed side by side, the video on its
// photo's clock (ofLivePhoto). The library shows it as one photo, the
// still, and what is done to it is done to both. The catalog keeps no link
// between the two: a pair is read from the paths, one name in one folder
// of one library, from a camera, in the same state and taken within a
// minute. A chat's photo and video of one name are two: Signal names both
// by the second they were sent. Two cameras' IMG_1 a month apart are two
// photos; so are the two of a pair one of which an older program archived
// alone.

// liveVideos end the name of a Live Photo's video.
var liveVideos = []string{".MOV", ".mov", ".MP4", ".mp4"}

// fromACamera is the SQL of a row's file coming from a camera, or from
// nothing that says.
var fromACamera = `origin IN ('` + string(OriginCamera) + `', '` + string(OriginOther) + `')`

// lives are the library's Live Photos: the video of each still by the
// still, and the rows of the videos, which no list or count has.
type lives struct {
	videos  map[Key]string
	ids     []int64
	isVideo map[Key]bool
}

// livesKept are the Live Photos of each catalog as last written: a scroll
// asks for them again and again.
var livesKept struct {
	sync.Mutex
	of map[string]keptLives
}

type keptLives struct {
	state Written
	lives
}

// lives are the catalog's Live Photos, worked out once for each state of it.
func (c *Catalog) lives() (lives, error) {
	state, err := c.Written()
	if err != nil {
		return lives{}, err
	}
	livesKept.Lock()
	kept, ok := livesKept.of[c.path]
	livesKept.Unlock()
	if ok && kept.state == state {
		return kept.lives, nil
	}
	l, err := livesOf(c.db)
	if err != nil {
		return l, err
	}
	livesKept.Lock()
	if livesKept.of == nil {
		livesKept.of = map[string]keptLives{}
	}
	livesKept.of[c.path] = keptLives{state, l}
	livesKept.Unlock()
	return l, nil
}

// pairable is what tells whether a still and a video of one name are one.
type pairable struct {
	id                     int64
	key                    Key
	taken                  sql.NullInt64
	out, trashed, archived int
	path                   string
}

func (a pairable) pairs(b pairable) bool {
	gap := a.taken.Int64 - b.taken.Int64
	return a.key.Profile == b.key.Profile && a.out == b.out && a.trashed == b.trashed && a.archived == b.archived &&
		a.taken.Valid == b.taken.Valid && gap <= 60 && gap >= -60
}

// livesOf finds the Live Photos in one reading of the camera's rows, paired
// here by name: a lookup in the index for each video took three times as
// long with half of them Live, as an iPhone's library is (100,000, 28/11).
func livesOf(db *sql.DB) (lives, error) {
	// No ids is "[]": "null" would be one row, NULL, and leave out every one.
	l := lives{videos: map[Key]string{}, ids: []int64{}, isVideo: map[Key]bool{}}
	rows, err := db.Query(`SELECT id, hash, profile, taken, out, trashed, archived, path FROM library_photos WHERE ` + fromACamera)
	if err != nil {
		return l, err
	}
	defer rows.Close()
	// The stills and the videos by their path without its extension.
	stills, videos := map[string][]pairable{}, map[string][]pairable{}
	for rows.Next() {
		var p pairable
		if err := rows.Scan(&p.id, &p.key.Hash, &p.key.Profile, &p.taken, &p.out, &p.trashed, &p.archived, &p.path); err != nil {
			return l, err
		}
		ext := path.Ext(p.path)
		stem := strings.TrimSuffix(p.path, ext)
		switch {
		case slices.Contains(liveVideos, ext):
			videos[stem] = append(videos[stem], p)
		case slices.Contains(stillExts, ext):
			stills[stem] = append(stills[stem], p)
		}
	}
	if err := rows.Err(); err != nil {
		return l, err
	}
	for stem, vs := range videos {
		for _, v := range vs {
			for _, s := range stills[stem] {
				if _, has := l.videos[s.key]; !has && s.pairs(v) {
					l.videos[s.key], l.isVideo[v.key] = v.key.Hash, true
					l.ids = append(l.ids, v.id)
					break
				}
			}
		}
	}
	return l, nil
}

// LiveVideos are the videos of the library's Live Photos, which no list has.
func (c *Catalog) LiveVideos() (map[Key]bool, error) {
	l, err := c.lives()
	return l.isVideo, err
}

// WithVideos are photos and the videos of the Live Photos among them: what is
// done to a Live Photo is done to both its files. Asked before it is done,
// while the two are in one state.
func (c *Catalog) WithVideos(photos []Key) ([]Key, error) {
	l, err := c.lives()
	if err != nil {
		return nil, err
	}
	all := photos
	for _, k := range photos {
		if v, ok := l.videos[k]; ok {
			all = append(all[:len(all):len(all)], Key{v, k.Profile})
		}
	}
	return all, nil
}
