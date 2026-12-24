// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/abema/go-mp4"
)

// Aperture's preview of a video is often a QuickTime reference movie: tracks
// that describe a film whose pictures are in another file, the original.
// Without that file it plays nothing.

// movieFacts are what an MP4's or a MOV's records say of it.
type movieFacts struct {
	width, height int // of its picture, 0 when it says none
	length        time.Duration
	// elsewhere: its pictures and sound are in another file.
	elsewhere bool
}

// movieOf reads the records of the movie at path; false for any other file.
// Its media are elsewhere when samples start past the file's end, and either
// all do or every one of its data references says they are not in this file
// (the flag of a dref's entry: ISO/IEC 14496-12, 8.7.2, and QuickTime's own
// alis). One whose samples lie in the file is a video whatever it says, and
// one that says nothing is, cut short or not.
func movieOf(path string) (movieFacts, bool) {
	file, err := os.Open(path)
	if err != nil {
		return movieFacts{}, false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return movieFacts{}, false
	}
	trak := mp4.BoxPath{mp4.BoxTypeMoov(), mp4.BoxTypeTrak()}
	in := func(types ...mp4.BoxType) mp4.BoxPath { return append(trak[:2:2], types...) }
	stbl := []mp4.BoxType{mp4.BoxTypeMdia(), mp4.BoxTypeMinf(), mp4.BoxTypeStbl()}
	boxes, err := mp4.ExtractBoxes(file, nil, []mp4.BoxPath{
		in(mp4.BoxTypeTkhd()),
		in(mp4.BoxTypeMdia(), mp4.BoxTypeMinf(), mp4.BoxTypeDinf(), mp4.BoxTypeDref()),
		in(append(stbl[:3:3], mp4.BoxTypeStco())...),
		in(append(stbl[:3:3], mp4.BoxTypeCo64())...),
	})
	if err != nil || len(boxes) == 0 {
		return movieFacts{}, false
	}
	m := movieFacts{length: VideoLength(path)}
	here, there, past, inside := false, false, false, false
	for _, b := range boxes {
		size := b.Size - b.HeaderSize
		if _, err := b.SeekToPayload(file); err != nil || size > maxMovieBox {
			return movieFacts{}, false
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(file, data); err != nil {
			return movieFacts{}, false
		}
		switch b.Type {
		case mp4.BoxTypeTkhd():
			// The size is its last two numbers, in 1/65536 of a px.
			if n := len(data); n >= 8 && m.width == 0 {
				m.width, m.height = int(binary.BigEndian.Uint32(data[n-8:])>>16), int(binary.BigEndian.Uint32(data[n-4:])>>16)
			}
		case mp4.BoxTypeDref():
			// Version, flags and a count, then each reference: its size, its
			// kind, its version and its flags.
			for at := 8; at+12 <= len(data); {
				if data[at+11]&mp4.UrlSelfContained != 0 {
					here = true
				} else {
					there = true
				}
				n := int(binary.BigEndian.Uint32(data[at:]))
				if n < 12 {
					break
				}
				at += n
			}
		default:
			wide := 4
			if b.Type == mp4.BoxTypeCo64() {
				wide = 8
			}
			for at := 8; at+wide <= len(data); at += wide {
				from := uint64(binary.BigEndian.Uint32(data[at:]))
				if wide == 8 {
					from = binary.BigEndian.Uint64(data[at:])
				}
				if from >= uint64(info.Size()) {
					past = true
				} else {
					inside = true
				}
			}
		}
	}
	m.elsewhere = past && (!inside || there && !here)
	return m, true
}

// maxMovieBox is the longest list of a movie read: hours of film are a few
// MB of it.
const maxMovieBox = 64 << 20

// filmOf is whether the video at path is the film the reference movie m of
// master describes: of its name, and of the size the app kept, or of m's
// frame and length, within the second an app may round.
func (m movieFacts) filmOf(path string, master apertureMaster) bool {
	if !strings.EqualFold(filepath.Base(path), master.name) {
		return false
	}
	if master.sized(sizeOf(path)) {
		return true
	}
	film, ok := movieOf(path)
	return ok && !film.elsewhere && m.width > 0 && film.width == m.width && film.height == m.height &&
		m.length > 0 && (film.length-m.length).Abs() <= time.Second
}

// missing are the names of the films, each once: an app's two libraries may
// both have known one, by the same name and size.
func missing(films []film) []string {
	var names []string
	said := map[apertureMaster]bool{}
	for _, f := range films {
		if !said[f.master] {
			said[f.master] = true
			names = append(names, filepath.Base(f.path))
		}
	}
	return names
}

// findFilms finds the films that an app's libraries have only a reference
// movie of: those of f's libraries among the photos of the library at root,
// of profile; and, for the videos of f, what the libraries that came in
// before say of them, whose files are kept (Folder.Kept).
func (p *pairs) findFilms(c *Catalog, f Folder, root, profile string) error {
	// One deleted is by its record alone: it is not missing.
	type recorded struct {
		Key
		path  string
		bytes int64
	}
	var photos []recorded
	here := originals{}
	if len(f.films) > 0 {
		if err := c.knownPhotos(profile, func(k Key, names []string, file string, bytes int64, _ time.Time) {
			if IsVideo(file) {
				for _, name := range names {
					here.add(len(photos), name)
				}
				photos = append(photos, recorded{k, filepath.Join(root, filepath.FromSlash(file)), bytes})
			}
		}); err != nil {
			return err
		}
	}
	var gone []film
	for _, film := range f.films {
		found := false
		for _, i := range here[film.master.name] {
			if o := photos[i]; film.master.sized(o.bytes) || film.facts.filmOf(o.path, film.master) {
				found = true
				p.films = append(p.films, libraryFilm{o.Key, film.path, film.says})
			}
		}
		if !found {
			gone = append(gone, film)
		}
	}
	p.missing = missing(gone)
	videos := map[string][]string{}
	for _, item := range f.Items {
		if name := strings.ToLower(filepath.Base(item.Path)); item.version == "" && IsVideo(name) {
			videos[name] = append(videos[name], item.Path)
		}
	}
	if len(videos) == 0 {
		return nil
	}
	databases, err := filepath.Glob(aperture3DB(filepath.Join(root, WorkDir, "metadata", "*", "*")))
	if err != nil {
		return err
	}
	for _, db := range databases {
		for _, film := range keptFilms(strings.TrimSuffix(db, aperture3DB("")), slices.Collect(maps.Keys(videos))) {
			for _, path := range videos[film.master.name] {
				if _, said := p.says[path]; !said && film.facts.filmOf(path, film.master) {
					p.says[path] = film.says
				}
			}
		}
	}
	return nil
}

// keptFilms are the films, of names (lower case), that the Aperture 3
// library whose files are kept at dir has a reference movie of. One whose
// records do not read has none.
func keptFilms(dir string, names []string) []film {
	list, err := json.Marshal(names)
	if err != nil {
		return nil
	}
	db, err := sql.Open("sqlite", catalogDSN(aperture3DB(dir), "mode=ro&immutable=1"))
	if err != nil {
		return nil
	}
	defer db.Close()
	// Most folders have none of them: its records are not read whole for it.
	var any bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM RKMaster WHERE lower(fileName) IN (SELECT value FROM json_each(?)))`, string(list)).Scan(&any); err != nil || !any {
		return nil
	}
	_, versions, err := readAperture3DB(dir)
	if err != nil {
		return nil
	}
	var films []film
	for id, v := range versions.known {
		if v.of.trashed || id != v.of.marks.version || !slices.Contains(names, v.of.name) {
			continue
		}
		movies, _ := filepath.Glob(filepath.Join(dir, "Previews", "*", "*", "*", "*", id, "*"))
		for _, path := range movies {
			if facts, ok := movieOf(path); ok && facts.elsewhere {
				p := aperture3Preview{path: path, of: v.of, marks: v.marks}
				films = append(films, film{facts, v.of.apertureMaster, path, p.item("", true)})
			}
		}
	}
	return films
}
