// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"howett.net/plist"
)

// describedSchema keeps what the app a photo came from knew of it beyond
// its picture and its marks: its title, caption and keywords, where it was
// taken, and the app's own adjustments with their settings. Each is kept
// as the app had it, so a photo imported once loses none of it, though
// the window shows only some of it today.
const describedSchema = `
CREATE TABLE described (
  photo       INTEGER PRIMARY KEY REFERENCES library_photos(id),
  title       TEXT NOT NULL DEFAULT '',
  caption     TEXT NOT NULL DEFAULT '',
  keywords    TEXT NOT NULL DEFAULT '', -- JSON array, '' none
  place       TEXT NOT NULL DEFAULT '', -- the app's names of where, smallest first
  latitude    REAL,
  longitude   REAL,
  fields      TEXT NOT NULL DEFAULT '', -- JSON object: every other field the app kept (IPTC), '' none
  adjustments TEXT NOT NULL DEFAULT '' -- JSON array of Adjustment, '' none
);
CREATE TRIGGER described_forgotten AFTER DELETE ON library_photos BEGIN
  DELETE FROM described WHERE photo = OLD.id;
END;
`

// Described is what an app knew of a photo beyond its picture and its
// marks; what the window shows of it in JSON.
type Described struct {
	Title    string   `json:"title,omitempty"`
	Caption  string   `json:"caption,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
	// Place: the app's names of where it was taken, smallest first.
	Place string `json:"place,omitempty"`
	// Latitude and Longitude in degrees, nil when not known.
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
	// Fields: every other field the app kept, by its name.
	Fields map[string]any `json:"-"`
	// Adjustments: the app's edits of its picture, in the app's order.
	Adjustments []Adjustment `json:"-"`
	// Applied, of a photo about to come in: its edit draws its
	// adjustments; when false and it has some (Unapplied), it comes in as
	// its file is. Not kept: the adjustments are, to be drawn later.
	Applied bool `json:"-"`
}

// Adjustment is one of an app's edits of a picture, with its settings as
// the app kept them.
type Adjustment struct {
	Name   string         `json:"name"`
	On     bool           `json:"on"`
	Inputs map[string]any `json:"inputs,omitempty"`
}

// Empty is whether d says nothing.
func (d Described) Empty() bool {
	return d.Title == "" && d.Caption == "" && len(d.Keywords) == 0 && d.Place == "" &&
		d.Latitude == nil && d.Longitude == nil && len(d.Fields) == 0 && len(d.Adjustments) == 0
}

// Unapplied is whether the app changed the picture in a way the photo's
// edit does not draw: an adjustment on that changes it, other than
// decoding a raw file, which this library does its own way.
func (d Described) Unapplied() bool {
	if d.Applied {
		return false
	}
	for _, a := range d.Adjustments {
		if a.On && !rawDecoding[a.Name] && !a.idle() {
			return true
		}
	}
	return false
}

// input is the number a kept for key: 0 when it has none, NaN when it is
// not a number.
func (a Adjustment) input(key string) float64 {
	switch n := a.Inputs[key].(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case uint64:
		return float64(n)
	case int64:
		return float64(n)
	case nil:
		return 0
	}
	return math.NaN()
}

// idle is whether a changes nothing: an exposure of 0 EV that neither
// recovers, brightens nor sets the black point.
func (a Adjustment) idle() bool {
	if a.Name != "RKExposureOperation" {
		return false
	}
	return a.input("inputEV") == 0 && !a.exposesMore()
}

// exposesMore is whether a, an exposure, does more than its EV: what no
// edit draws as Aperture does.
func (a Adjustment) exposesMore() bool {
	for _, key := range []string{"inputRecoveryEV", "inputBrightness", "inputBias"} {
		if a.input(key) != 0 {
			return true
		}
	}
	return false
}

// addIPTC adds to d the IPTC field key, as an Apple app kept it: its
// title, its caption, the keywords written into the file that d lacks, and
// any other field by its name.
func (d *Described) addIPTC(key string, v any) {
	text, _ := v.(string)
	switch key {
	case "ObjectName":
		d.Title = text
	case "Caption/Abstract":
		d.Caption = text
	case "Keywords":
		for _, k := range strings.Split(text, ",") {
			if k = strings.TrimSpace(k); k != "" && !slices.Contains(d.Keywords, k) {
				d.Keywords = append(d.Keywords, k)
			}
		}
	default:
		if d.Fields == nil {
			d.Fields = map[string]any{}
		}
		d.Fields[key] = v
	}
}

// rawDecoding are the adjustments that only develop a raw file.
var rawDecoding = map[string]bool{"RKRawDecodeOperation": true}

// noteDescribed keeps d for the photo k, unless it has one already: the
// first app's word stands.
func (c *Catalog) noteDescribed(k Key, d *Described) error {
	if d == nil || d.Empty() {
		return nil
	}
	text := func(v any, empty bool) (string, error) {
		if empty {
			return "", nil
		}
		data, err := json.Marshal(v)
		return string(data), err
	}
	keywords, err := text(d.Keywords, len(d.Keywords) == 0)
	if err != nil {
		return err
	}
	fields, err := text(d.Fields, len(d.Fields) == 0)
	if err != nil {
		return err
	}
	adjustments, err := text(d.Adjustments, len(d.Adjustments) == 0)
	if err != nil {
		return err
	}
	_, err = c.db.Exec(`INSERT OR IGNORE INTO described (photo, title, caption, keywords, place, latitude, longitude, fields, adjustments)
		SELECT id, ?, ?, ?, ?, ?, ?, ?, ? FROM library_photos WHERE hash = ? AND profile = ?`,
		d.Title, d.Caption, keywords, d.Place, d.Latitude, d.Longitude, fields, adjustments, k.Hash, k.Profile)
	return err
}

// DescribedOf is what the app the photo k came from knew of it; the zero
// one when nothing.
func (c *Catalog) DescribedOf(k Key) (Described, error) {
	var d Described
	if kept, err := hasTable(c.db, "described"); err != nil || !kept {
		return d, err
	}
	var keywords, fields, adjustments string
	var lat, lon sql.NullFloat64
	err := c.db.QueryRow(`SELECT d.title, d.caption, d.keywords, d.place, d.latitude, d.longitude, d.fields, d.adjustments
		FROM described d JOIN library_photos l ON l.id = d.photo WHERE l.hash = ? AND l.profile = ?`, k.Hash, k.Profile).
		Scan(&d.Title, &d.Caption, &keywords, &d.Place, &lat, &lon, &fields, &adjustments)
	if err == sql.ErrNoRows {
		return Described{}, nil
	}
	if err != nil {
		return d, err
	}
	if lat.Valid && lon.Valid {
		d.Latitude, d.Longitude = &lat.Float64, &lon.Float64
	}
	for _, f := range []struct {
		text string
		to   any
	}{{keywords, &d.Keywords}, {fields, &d.Fields}, {adjustments, &d.Adjustments}} {
		if f.text != "" {
			if err := json.Unmarshal([]byte(f.text), f.to); err != nil {
				return d, err
			}
		}
	}
	return d, nil
}

// carryDescribed gives the photo into what the app knew of the preview
// from, when it has nothing of its own.
func carryDescribed(tx *sql.Tx, from, into Key) error {
	_, err := tx.Exec(`INSERT OR IGNORE INTO described
		SELECT (SELECT id FROM library_photos WHERE hash = ?1 AND profile = ?2), title, caption, keywords, place, latitude, longitude, fields, adjustments
		FROM described WHERE photo = (SELECT id FROM library_photos WHERE hash = ?3 AND profile = ?4)`,
		into.Hash, into.Profile, from.Hash, from.Profile)
	return err
}

// archived is an object of an NSKeyedArchiver's archive, as Apple's apps
// keep their settings: read with its references followed, as JSON can
// hold it. A dictionary is a map, an array a list, a colour its
// components as written; anything else as it is.
type archived struct {
	objects []any
}

// unarchive reads data, an archive, to its root object.
func unarchive(data []byte) (archived, map[string]any, bool) {
	var archive struct {
		Objects []any                `plist:"$objects"`
		Top     map[string]plist.UID `plist:"$top"`
	}
	if _, err := plist.Unmarshal(data, &archive); err != nil {
		return archived{}, nil, false
	}
	a := archived{archive.Objects}
	root, ok := a.value(archive.Top["root"], 0).(map[string]any)
	return a, root, ok
}

// value is v with its references followed, depth deep at most: an
// archive is a graph, and may loop.
func (a archived) value(v any, depth int) any {
	if depth > 16 {
		return nil
	}
	if u, ok := v.(plist.UID); ok {
		if int(u) >= len(a.objects) {
			return nil
		}
		v = a.objects[u]
	}
	switch o := v.(type) {
	case string:
		if o == "$null" {
			return nil
		}
		return o
	case map[string]any:
		if keys, ok := o["NS.keys"].([]any); ok {
			values, _ := o["NS.objects"].([]any)
			out := map[string]any{}
			for i := range min(len(keys), len(values)) {
				if k, ok := a.value(keys[i], depth+1).(string); ok {
					out[k] = a.value(values[i], depth+1)
				}
			}
			return out
		}
		if items, ok := o["NS.objects"].([]any); ok {
			out := make([]any, len(items))
			for i, item := range items {
				out[i] = a.value(item, depth+1)
			}
			return out
		}
		if s, ok := o["NS.string"]; ok {
			return a.value(s, depth+1)
		}
		out := map[string]any{}
		for k, item := range o {
			if k == "$class" {
				continue
			}
			if b, ok := item.([]byte); ok && (k == "NSRGB" || k == "NSWhite" || k == "NSCMYK") {
				out[k] = string(bytes.TrimRight(b, "\x00")) // a colour's components, as text
				continue
			}
			out[k] = a.value(item, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(o))
		for i, item := range o {
			out[i] = a.value(item, depth+1)
		}
		return out
	}
	return v
}

// giveWords gives photos, of a list, the words their apps said of them:
// read in one pass over the few described, joined by SQLite, not a query
// per photo.
func (c *Catalog) giveWords(photos []Photo) error {
	kept, err := hasTable(c.db, "described")
	if err != nil || !kept {
		return err
	}
	rows, err := c.db.Query(`SELECT l.hash, l.profile, trim(d.title || ' ' || d.caption || ' ' || d.place || ' ' ||
			coalesce((SELECT group_concat(value, ' ') FROM json_each(nullif(d.keywords, ''))), ''))
		FROM described d JOIN library_photos l ON l.id = d.photo
		WHERE d.title <> '' OR d.caption <> '' OR d.keywords <> '' OR d.place <> ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	of := map[Key]string{}
	for rows.Next() {
		var k Key
		var words string
		if err := rows.Scan(&k.Hash, &k.Profile, &words); err != nil {
			return err
		}
		of[k] = words
	}
	if err := rows.Err(); err != nil || len(of) == 0 {
		return err
	}
	for i := range photos {
		photos[i].Words = of[photos[i].Key()]
	}
	return nil
}
