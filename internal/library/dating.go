// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Where the photos of a group whose camera wrote no date take theirs from,
// each its own: what Asked.Dating holds, or a date for them all
// (givenLayouts).
const (
	DateFromName   = "name"   // the date in the file's name
	DateFromSaved  = "saved"  // when the file was last written
	DateFromFolder = "folder" // the date in the folder's name, or its year
	DateFromNone   = "none"   // they stay undated
)

// givenLayouts are how a date for them all is written: a clock, as the
// window sends it, or a day.
var givenLayouts = []string{time.RFC3339, time.DateOnly}

// GroupDating is what a group's photos with no camera's date can take
// theirs from, and what they take.
type GroupDating struct {
	Undated int `json:"undated"`
	// From is one of the options', DateFromNone or a date given.
	From    string         `json:"from"`
	Options []DatingOption `json:"options"`
}

// DatingOption is a source that dates some of them: how many, and their
// first and last day. Year: only the year is known.
type DatingOption struct {
	From   string    `json:"from"`
	Photos int       `json:"photos"`
	First  time.Time `json:"first"`
	Last   time.Time `json:"last"`
	Year   bool      `json:"year,omitempty"`
}

// BadDatingError is a source of dates that is none of them.
type BadDatingError struct{ From string }

func (e BadDatingError) Error() string { return fmt.Sprintf("%q is no source of dates", e.From) }

// dating is a group's photos with no camera's date and, by source, the date
// each takes from it.
type dating struct {
	undated  []string
	by       map[string]map[string]Capture
	proposed string
}

// datingSources are in the order they are proposed and shown.
var datingSources = []string{DateFromName, DateFromSaved, DateFromFolder}

// datingsOf are the datings of the groups of f with photos of no camera's
// date. dateOf is what a file says of its own date (fileDate). An app's
// library dates its photos itself; a project's pictures are no photos.
func datingsOf(f Folder, groups []Group, dateOf func(path string) (time.Time, DateSource, bool)) map[string]dating {
	all := map[string]dating{}
	for _, g := range groups {
		if !g.Kind.In() || g.Mark != "" {
			continue
		}
		d := dating{by: map[string]map[string]Capture{}}
		add := func(from, p string, when time.Time, source DateSource) {
			if d.by[from] == nil {
				d.by[from] = map[string]Capture{}
			}
			d.by[from][p] = Capture{When: when, Source: source}
		}
		folder, folderSource, inFolder := folderDate(path.Join(filepath.Base(f.Root), g.Folder))
		days := map[string]bool{}
		for _, p := range g.Paths {
			when, source, ok := dateOf(p)
			if ok && source.Guessed() == "" {
				continue
			}
			d.undated = append(d.undated, p)
			if ok {
				add(DateFromName, p, when, source)
			}
			if info, err := os.Stat(p); err == nil {
				saved := asClock(info.ModTime().In(time.Local))
				add(DateFromSaved, p, saved, FromSaved)
				days[saved.Format(time.DateOnly)] = true
			}
			if inFolder {
				add(DateFromFolder, p, folder, folderSource)
			}
		}
		if len(d.undated) == 0 {
			continue
		}
		d.proposed = DateFromNone
		for _, from := range datingSources {
			// Files all saved on one day were likely copied that day. Under
			// DCIM only a name's: a card's copy, with no look before, does
			// not read it once more for the rest (Import).
			if from == DateFromSaved && len(days) < 2 || from != DateFromName && underDCIM(g.Folder) {
				continue
			}
			if d.by[from] != nil {
				d.proposed = from
				break
			}
		}
		all[g.Folder] = d
	}
	return all
}

// from is what group's photos take their dates from, as asked or proposed.
func (d dating) from(group string, asked map[string]string) string {
	if from, ok := asked[group]; ok {
		return from
	}
	return d.proposed
}

// undatedAs are the dates of the photos with no camera's date, as asked,
// else as proposed, by path. A date for all of a group goes in given, where
// one given to a photo by its name stands.
func undatedAs(datings map[string]dating, asked map[string]string, given map[string]time.Time) (map[string]Capture, error) {
	for group := range asked {
		if _, ok := datings[group]; !ok {
			return nil, UnknownGroupError{Folder: group}
		}
	}
	captures := map[string]Capture{}
	for group, d := range datings {
		from := d.from(group, asked)
		if from != DateFromNone && !slices.Contains(datingSources, from) {
			var when time.Time
			var err error
			for _, layout := range givenLayouts {
				if when, err = time.Parse(layout, from); err == nil {
					break
				}
			}
			if err != nil {
				return nil, BadDatingError{from}
			}
			for _, p := range d.undated {
				if _, ok := given[p]; !ok {
					given[p] = when
				}
			}
			continue
		}
		for _, p := range d.undated {
			c, ok := d.by[from][p]
			if !ok {
				// Its name's date, left out by the person, is not taken later
				// (DateByName).
				c = Capture{Source: NoDate}
				if _, named := d.by[DateFromName][p]; named {
					c.Source = LeftUndated
				}
			}
			captures[p] = c
		}
	}
	return captures, nil
}

// said is d as the plan says it.
func (d dating) said(group string, asked map[string]string) *GroupDating {
	out := &GroupDating{Undated: len(d.undated), From: d.from(group, asked), Options: []DatingOption{}}
	for _, from := range datingSources {
		if len(d.by[from]) == 0 {
			continue
		}
		o := DatingOption{From: from, Photos: len(d.by[from])}
		for _, c := range d.by[from] {
			if o.First.IsZero() || c.When.Before(o.First) {
				o.First = c.When
			}
			if c.When.After(o.Last) {
				o.Last = c.When
			}
			o.Year = c.Source.yearOnly()
		}
		out.Options = append(out.Options, o)
	}
	return out
}

// folderDays are a whole date in a folder's name, wherever it is in it:
// "20140217 ipod", "2014-02-17", "17.02.2014". The day is first only
// between dots: 03-04-2014 is two days, by who writes it.
var folderDays = []*regexp.Regexp{
	regexp.MustCompile(`(?:^|\D)(?P<y>(?:18|19|20)\d{2})(?P<m>\d{2})(?P<d>\d{2})(?:\D|$)`),
	regexp.MustCompile(`(?:^|\D)(?P<y>(?:18|19|20)\d{2})[-_. ](?P<m>\d{2})[-_. ](?P<d>\d{2})(?:\D|$)`),
	regexp.MustCompile(`(?:^|\D)(?P<d>\d{2})\.(?P<m>\d{2})\.(?P<y>(?:18|19|20)\d{2})(?:\D|$)`),
}

var folderYear = regexp.MustCompile(`^(?:18|19|20)\d{2}$`)

// folderDate is the date the folders of rel say, the nearest to the photo
// first: a day, or a year when a folder's whole name is one. Older than
// cameras that date their files too: a scan's folder says when it was.
func folderDate(rel string) (time.Time, DateSource, bool) {
	parts := strings.Split(rel, "/")
	for _, name := range slices.Backward(parts) {
		for _, re := range folderDays {
			m := re.FindStringSubmatch(name)
			if m == nil {
				continue
			}
			field := func(group string) int {
				v, _ := strconv.Atoi(m[re.SubexpIndex(group)])
				return v
			}
			y, mo, d := field("y"), field("m"), field("d")
			when := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
			if int(when.Month()) == mo && when.Day() == d && notAhead(when) {
				return when, FromFolderDay, true
			}
		}
		if folderYear.MatchString(name) {
			y, _ := strconv.Atoi(name)
			if when := time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC); notAhead(when) {
				return when, FromFolderYear, true
			}
		}
	}
	return time.Time{}, NoDate, false
}
